package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"kcl-lang.io/kpm/pkg/client"
	"kcl-lang.io/kpm/pkg/env"
	pkg "kcl-lang.io/kpm/pkg/package"
	"kcl-lang.io/kpm/pkg/reporter"
	"kcl-lang.io/kpm/pkg/resolver"
)

const (
	modRemoveDesc = `This command removes dependencies from the current module.

A dependency is named by its key in kcl.mod, e.g. the new name given by
'kcl mod add --rename'. The dependencies are removed from kcl.mod, and
kcl.mod.lock keeps only the packages that the remaining dependencies still
need, so the packages that were only needed by the removed dependencies are
removed from it as well.
`
	modRemoveExample = `  # Remove the dependency named "k8s" from the current module
  kcl mod remove k8s

  # Remove several dependencies at once
  kcl mod remove k8s helloworld

  # Remove the dependency named "difflib" from [dev_dependencies]
  kcl mod remove difflib --dev`
)

// NewModRemoveCmd returns the mod remove command.
func NewModRemoveCmd(cli *client.KpmClient) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "remove",
		Short:   "remove dependencies",
		Long:    modRemoveDesc,
		Example: modRemoveExample,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return ModRemove(cli, args)
		},
		SilenceUsage: true,
	}

	cmd.Flags().BoolVar(&dev, "dev", false, "remove the dependencies from [dev_dependencies] in kcl.mod")
	cmd.Flags().BoolVar(&insecureSkipTLSverify, "insecure-skip-tls-verify", false, "skip tls certificate checks for the KCL module download")

	return cmd
}

// ModRemove removes the dependencies named by args from the kcl.mod and the
// kcl.mod.lock of the module in the current directory.
func ModRemove(cli *client.KpmClient, args []string) (err error) {
	cli.SetInsecureSkipTLSverify(insecureSkipTLSverify)
	// acquire the lock of the package cache.
	if err := cli.AcquirePackageCacheLock(); err != nil {
		return err
	}

	defer func() {
		// release the lock of the package cache after the function returns.
		releaseErr := cli.ReleasePackageCacheLock()
		if releaseErr != nil && err == nil {
			err = releaseErr
		}
	}()

	pwd, err := os.Getwd()
	if err != nil {
		return reporter.NewErrorEvent(reporter.Bug, err, "internal bugs, please contact us to fix it.")
	}

	globalPkgPath, err := env.GetAbsPkgPath()
	if err != nil {
		return err
	}

	kclPkg, err := pkg.LoadKclPkgWithOpts(
		pkg.WithPath(pwd),
		pkg.WithSettings(cli.GetSettings()),
	)
	if err != nil {
		return err
	}

	if kpmErr := kclPkg.ValidateKpmHome(globalPkgPath); kpmErr != nil {
		return kpmErr
	}

	names, err := removeModDeps(kclPkg, args, dev)
	if err != nil {
		return err
	}

	if err := pruneLockDeps(cli, kclPkg); err != nil {
		return err
	}

	// Write kcl.mod and kcl.mod.lock.
	if _, err := cli.Update(client.WithUpdatedKclPkg(kclPkg)); err != nil {
		return err
	}

	for _, name := range names {
		reporter.ReportMsgTo(fmt.Sprintf("remove dependency '%s' successfully", name), cli.GetLogWriter())
	}
	return nil
}

// removeModDeps removes the dependencies named by args from the
// [dependencies] of kcl.mod, or from its [dev_dependencies] when dev is true.
// Every name is checked before anything is removed, so that nothing changes
// when one of them is not a dependency. It returns the names without
// duplicates.
func removeModDeps(kclPkg *pkg.KclPkg, args []string, dev bool) ([]string, error) {
	section, otherSection := "dependencies", "dev_dependencies"
	modDeps, otherModDeps := &kclPkg.ModFile.Dependencies, &kclPkg.ModFile.DevDependencies
	hint := "use '--dev' to remove it"
	if dev {
		section, otherSection = otherSection, section
		modDeps, otherModDeps = otherModDeps, modDeps
		hint = "remove it without '--dev'"
	}

	var names []string
	seen := map[string]bool{}
	for _, name := range args {
		if seen[name] {
			continue
		}
		if !hasDep(modDeps, name) {
			if hasDep(otherModDeps, name) {
				return nil, fmt.Errorf("dependency '%s' is in [%s] of kcl.mod, %s", name, otherSection, hint)
			}
			return nil, fmt.Errorf("dependency '%s' not found in [%s] of kcl.mod", name, section)
		}
		seen[name] = true
		names = append(names, name)
	}

	for _, name := range names {
		modDeps.Deps.Delete(name)
	}
	return names, nil
}

// hasDep reports whether deps has a dependency named name.
func hasDep(deps *pkg.Dependencies, name string) bool {
	return deps.Deps != nil && deps.Deps.Has(name)
}

// pruneLockDeps removes from kcl.mod.lock the packages that the dependencies
// left in kcl.mod no longer need, directly or indirectly.
//
// Updating the module only adds and updates the entries of kcl.mod.lock, so
// without this the lock would keep the packages that were only needed by the
// removed dependencies. The dependency graph is resolved the same way as the
// update does it, from the module cache when the packages are there. The
// entries of the packages that are still needed are kept as they are, with
// their checksums.
func pruneLockDeps(cli *client.KpmClient, kclPkg *pkg.KclPkg) error {
	neededDeps, neededDevDeps := map[string]bool{}, map[string]bool{}
	depResolver := resolver.DepsResolver{
		DefaultCachePath:      cli.GetHomePath(),
		InsecureSkipTLSverify: insecureSkipTLSverify,
		Downloader:            cli.DepDownloader,
		Settings:              cli.GetSettings(),
		LogWriter:             cli.GetLogWriter(),
	}
	depResolver.ResolveFuncs = append(depResolver.ResolveFuncs, func(dep *pkg.Dependency, parentPkg *pkg.KclPkg) error {
		// The update locks a package under [dev_dependencies] when its
		// parent declares it there, and under [dependencies] otherwise.
		if hasDep(&parentPkg.ModFile.DevDependencies, dep.Name) {
			neededDevDeps[dep.Name] = true
		} else {
			neededDeps[dep.Name] = true
		}
		return nil
	})
	err := depResolver.Resolve(
		resolver.WithResolveKclMod(kclPkg),
		resolver.WithEnableCache(true),
		resolver.WithCachePath(cli.GetHomePath()),
	)
	if err != nil {
		return err
	}

	pruneDeps(&kclPkg.Dependencies, neededDeps)
	pruneDeps(&kclPkg.DevDependencies, neededDevDeps)
	return nil
}

// pruneDeps removes from deps the dependencies that are not needed.
func pruneDeps(deps *pkg.Dependencies, needed map[string]bool) {
	if deps.Deps == nil {
		return
	}
	for _, name := range deps.Deps.Keys() {
		if !needed[name] {
			deps.Deps.Delete(name)
		}
	}
}
