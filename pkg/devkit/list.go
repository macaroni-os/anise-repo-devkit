/*
Copyright © 2020-2026 Macaroni OS Linux
See AUTHORS and LICENSE for the license details and contributors.
*/
package devkit

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/geaaru/pkgs-checker/pkg/gentoo"
	specs "github.com/macaroni-os/anise-repo-devkit/pkg/specs"

	"github.com/macaroni-os/anise/anise-build/pkg/v2/solver"
	anise_config "github.com/macaroni-os/anise/pkg/config"
	. "github.com/macaroni-os/anise/pkg/logger"
	anise_pkg "github.com/macaroni-os/anise/pkg/package"
	anise_render "github.com/macaroni-os/anise/pkg/v2/render"
)

type RepoList struct {
	*RepoKnife

	TemplatesDirs []string
	DefaultValues []string
}

func NewRepoList(s *specs.AniseRDConfig,
	backend, path string, opts map[string]string) (*RepoList, error) {

	knife, err := NewRepoKnife(s, backend, path, opts)
	if err != nil {
		return nil, err
	}

	ans := &RepoList{
		RepoKnife: knife,
	}

	return ans, nil
}

func (c *RepoList) ListPkgsAvailable() ([]*anise_pkg.DefaultPackage, error) {
	ans := []*anise_pkg.DefaultPackage{}

	err := c.RepoKnife.Analyze()
	if err != nil {
		return nil, err
	}

	for _, art := range c.MetaMap {
		ans = append(ans, art.CompileSpec.Package)
	}

	return ans, nil
}

func (c *RepoList) ListPkgsMissing() ([]*anise_pkg.DefaultPackage, error) {
	ans := []*anise_pkg.DefaultPackage{}
	mPkgs := make(map[string]bool, 0)

	err := c.RepoKnife.Analyze()
	if err != nil {
		return nil, err
	}

	// Creating map with available packages
	for _, art := range c.MetaMap {
		mPkgs[art.CompileSpec.Package.HumanReadableString()] = true
		DebugC(fmt.Sprintf("Find %s",
			art.CompileSpec.Package.HumanReadableString()))
	}

	for _, tree := range c.ForestGuard.GetTrees() {

		for pkg, versions := range tree.Map {

			for idx := range versions {
				p := fmt.Sprintf("%s-%s", pkg, versions[idx].Version)
				DebugC(fmt.Sprintf("Checking %s...", p))

				if _, ok := mPkgs[p]; !ok {

					gpkg, _ := gentoo.ParsePackageStr(p)

					runtimeOpts := solver.NewRuntimeSolverOpts()
					runtimeOpts.NoDeps = true
					s := solver.NewRuntimeSolver(anise_config.AniseCfg, runtimeOpts)
					// Setup the forest guard for the solver
					s.SetForestGuard(c.ForestGuard)

					selector := &anise_pkg.DefaultPackage{
						Name:     gpkg.Name,
						Category: gpkg.Category,
						Version:  versions[idx].Version,
					}
					pack, err := s.ResolvePackage(selector)
					if err != nil {
						return ans, fmt.Errorf("error on resolve package %s: %s",
							selector.HumanReadableString(), err.Error())
					}

					rpackage := pack.Artifacts[0].GetPackage()

					if c.Specs.List.ToIgnore(rpackage) {
						Debug("Ignoring package %s", p)
						continue
					} else {
						ans = append(ans, rpackage)
					}
				}

			}

		}

	}

	return ans, nil
}

func (c *RepoList) ListPkgsMissingByDeps(treePaths []string, withResolve bool) ([]*anise_pkg.DefaultPackage, error) {
	list, err := c.ListPkgsMissing()
	if err != nil || len(list) == 0 || !withResolve {
		return list, err
	}

	rEngine := anise_render.NewRenderEngine(anise_config.AniseCfg)
	templatesDirs := c.TemplatesDirs
	if len(templatesDirs) == 0 {
		templatesDirs = []string{"templates"}
		for _, treePath := range treePaths {
			templatesDirs = append(templatesDirs, filepath.Join(treePath, "templates"))
		}
	}
	err = rEngine.LoadTemplates(templatesDirs)
	if err != nil {
		return nil, fmt.Errorf("error on load render templates: %w", err)
	}
	err = rEngine.LoadDefaultValues(c.DefaultValues)
	if err != nil {
		return nil, fmt.Errorf("error on load render default values: %w", err)
	}

	buildOpts := solver.NewBuildSolverOpts()
	s := solver.NewBuildSolver(anise_config.AniseCfg, buildOpts)
	s.SetForestGuard(c.ForestGuard)
	s.SetRenderEngine(rEngine)

	// The missing packages come from tree maps. Use a fixed order for
	// the selectors passed to the solver.
	sort.Slice(list, func(i, j int) bool {
		return list[i].HumanReadableString() < list[j].HumanReadableString()
	})

	plan, err := s.Resolve(&list)
	if err != nil {
		return nil, err
	}

	// Keep the runtime definitions of the missing packages in build plan order.
	mMissings := make(map[string]*anise_pkg.DefaultPackage, len(list))
	for _, p := range list {
		mMissings[p.HumanReadableString()] = p
	}

	ans := []*anise_pkg.DefaultPackage{}
	for _, art := range plan.Artifacts {
		if p, present := mMissings[art.GetPackage().HumanReadableString()]; present {
			ans = append(ans, p)
		}
	}

	return ans, nil
}
