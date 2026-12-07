package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"kcl-lang.io/kpm/pkg/client"
	"kcl-lang.io/kpm/pkg/env"
	pkg "kcl-lang.io/kpm/pkg/package"
	"kcl-lang.io/kpm/pkg/reporter"
)

const (
	modAddDesc = `This command adds new dependency
`
	modAddExample = `  # Add the module dependency named "k8s" from the default OCI registry
  kcl mod add k8s

  # Add the module dependency named "k8s" with the version "1.28" from the default OCI registry
  kcl mod add k8s:1.28

  # Add the module dependency from the GitHub by git url
  kcl mod add git://github.com/kcl-lang/konfig --tag v0.4.0

  # Add the module dependency from the OCI Registry by oci url
  kcl mod add oci://ghcr.io/kcl-lang/helloworld --tag 0.1.0

  # Add the module dependency from the local file system by file url
  kcl mod add /path/to/another_module

  # Add the module dependency named "difflib" under [dev_dependencies], so that it
  # is only resolved by "kcl test" and not by "kcl run"
  kcl mod add difflib --dev

  # Add the module dependency from the GitHub by the tag flag
  kcl mod add --git https://github.com/kcl-lang/konfig --tag v0.4.0

  # Add the sub module dependency named "helloworld" from the Git repo by the tag flag
  kcl mod add helloworld --git https://github.com/kcl-lang/modules --tag v0.1.0

  # Add the sub module dependency named "helloworld" from the Git repo by the tag flag with ssh url
  kcl mod add helloworld --git ssh://github.com/kcl-lang/modules --tag v0.1.0

  # Add the sub module dependency named "cc" with version "0.0.1" from the Git repo by the commit flag with ssh url
  kcl mod add cc:0.0.1 --git https://github.com/kcl-lang/flask-demo-kcl-manifests --commit 8308200

  # Add the module dependency from the OCI registry named "" by the tag flag
  kcl mod add --oci https://ghcr.io/kcl-lang/helloworld --tag 0.1.0
 
  # Add the sub module dependency named "subhelloworld" from the OCI registry by the tag flag
  kcl mod add subhelloworld --oci https://ghcr.io/kcl-lang/helloworld --tag 0.1.4

  # Add the sub module dependency named "subhelloworld" with version "0.0.1" from the OCI registry by the tag flag
  kcl mod add subhelloworld:0.0.1 --oci https://ghcr.io/kcl-lang/helloworld --tag 0.1.4

  # Add a host-less OCI dependency: registry resolved at runtime from KPM_REG / DefaultOciRegistry.
  # Allows the same source to deploy to different registry accounts (e.g. multi-account AWS ECR or
  # air-gapped environments) by changing only the KPM_REG environment variable.
  #   export KPM_REG=123456789012.dkr.ecr.eu-west-1.amazonaws.com
  kcl mod add --oci myorg/kcl-templates/utils --tag 0.2.0`
)

// NewModAddCmd returns the mod add command.
func NewModAddCmd(cli *client.KpmClient) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "add",
		Short:   "add new dependency",
		Long:    modAddDesc,
		Example: modAddExample,
		RunE: func(_ *cobra.Command, args []string) error {
			return ModAdd(cli, args)
		},
		SilenceUsage: true,
	}

	cmd.Flags().StringVar(&git, "git", "", "git repository url")
	cmd.Flags().StringVar(&oci, "oci", "", "oci repository url")
	cmd.Flags().StringVar(&tag, "tag", "", "git or oci repository tag")
	cmd.Flags().StringVar(&commit, "commit", "", "git repository commit")
	cmd.Flags().StringVar(&branch, "branch", "", "git repository branch")
	cmd.Flags().StringVar(&path, "path", "", "filesystem path to local dependency to add")
	cmd.Flags().StringVar(&rename, "rename", "", "rename the dependency")
	cmd.Flags().BoolVar(&dev, "dev", false, "add the dependency under [dev_dependencies] in kcl.mod; only resolved by 'kcl test'")
	cmd.Flags().BoolVar(&noSumCheck, "no_sum_check", false, "do not check the checksum of the package and update kcl.mod.lock")
	cmd.Flags().BoolVar(&insecureSkipTLSverify, "insecure-skip-tls-verify", false, "skip tls certificate checks for the KCL module download")

	return cmd
}

func ModAdd(cli *client.KpmClient, args []string) error {
	// acquire the lock of the package cache.
	err := cli.AcquirePackageCacheLock()
	if err != nil {
		return err
	}

	defer func() {
		// release the lock of the package cache after the function returns.
		releaseErr := cli.ReleasePackageCacheLock()
		if releaseErr != nil && err == nil {
			err = releaseErr
		}
	}()

	cli.SetInsecureSkipTLSverify(insecureSkipTLSverify)
	cli.SetNoSumCheck(noSumCheck)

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

	err = kclPkg.ValidateKpmHome(globalPkgPath)
	if err != (*reporter.KpmEvent)(nil) {
		return err
	}

	source, err := ParseSourceFromArgs(cli, args)
	if err != nil {
		return err
	}

	if source.Local != nil {
		absAddPath, err := filepath.Abs(source.Local.Path)
		if err != nil {
			return reporter.NewErrorEvent(reporter.Bug, err, "internal bugs, please contact us to fix it.")
		}
		if absAddPath == kclPkg.HomePath {
			return reporter.NewErrorEvent(
				reporter.AddItselfAsDep,
				fmt.Errorf("cannot add '%s' as a dependency to itself", kclPkg.GetPkgName()),
			)
		}
	}

	err = cli.Add(
		client.WithAddKclPkg(kclPkg),
		client.WithAddSource(source),
		client.WithIsDevDep(dev),
	)
	if err != nil {
		return err
	}
	return nil
}
