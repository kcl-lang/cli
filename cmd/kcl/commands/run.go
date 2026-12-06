// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"github.com/spf13/cobra"
	"kcl-lang.io/cli/pkg/options"
)

const (
	runDesc = `This command runs the kcl code and displays the output. 'kcl run' takes multiple input for arguments.

For example, 'kcl run path/to/kcl.k' will run the file named path/to/kcl.k 

Remote OCI and Git packages are kept in the module cache and reused by later runs
of the same reference. Use '--no_cache' or set KPM_RUN_NO_CACHE=1 to download them
again, e.g. when a Git branch has new commits or an OCI tag has been pushed again.
`
	runExample = `  # Run the current package
  kcl run

  # Run a single file and output YAML
  kcl run path/to/kcl.k

  # Run a single file and output JSON
  kcl run path/to/kcl.k --format json

  # Run a single file and output TOML
  kcl run path/to/kcl.k --format toml

  # Run a single file and output XML
  kcl run path/to/kcl.k --format xml

  # Run a single file, output YAML to a file and write a Source Map v3 file
  # that maps the YAML output back to the KCL source
  kcl run path/to/kcl.k -o path/to/output.yaml --sourcemap path/to/output.yaml.map

  # Run multiple files
  kcl run path/to/kcl1.k path/to/kcl2.k

  # Run OCI modules
  kcl run oci://ghcr.io/kcl-lang/helloworld --tag 0.1.0

  # Run remote Git repo
  kcl run git://github.com/kcl-lang/flask-demo-kcl-manifests --commit ade147b

  # Run OCI modules by flag
  kcl run --oci https://ghcr.io/kcl-lang/helloworld --tag 0.1.0

  # Run remote module from Git with branch repo by flag
  kcl run --git https://github.com/kcl-lang/flask-demo-kcl-manifests --branch main

  # Run remote module from Git with branch repo by flag, downloading it again instead of using the cache
  kcl run --git https://github.com/kcl-lang/flask-demo-kcl-manifests --branch main --no_cache

  # Run remote module from Git with branch repo by flag with ssh url
  kcl run --git ssh://github.com/kcl-lang/flask-demo-kcl-manifests --branch main
 
  # Run OCI submodule by flag
  kcl run subhelloworld --oci https://ghcr.io/kcl-lang/helloworld --tag 0.1.4

  # Run OCI submodule with version by flag
  kcl run subhelloworld:0.0.1 --oci https://ghcr.io/kcl-lang/helloworld --tag 0.1.4

  # Run Git submodule by flag
  kcl run cc --git https://github.com/kcl-lang/flask-demo-kcl-manifests --commit 8308200

  # Run Git submodule by flag
  kcl run cc:0.0.1 --git https://github.com/kcl-lang/flask-demo-kcl-manifests --commit 8308200`
)

// NewRunCmd returns the run command.
func NewRunCmd() *cobra.Command {
	o := options.NewRunOptions()
	cmd := &cobra.Command{
		Use:     "run",
		Short:   "Run KCL codes.",
		Long:    runDesc,
		Example: runExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			// executeRunCmd builds this command without the root hook, so
			// the runtime check has to run here as well.
			if err := ensureRuntime(cmd); err != nil {
				return err
			}
			if err := o.Complete(args); err != nil {
				return err
			}
			if err := o.Validate(); err != nil {
				return err
			}
			return o.Run()
		},
		Aliases:      []string{"r"},
		SilenceUsage: true,
	}

	appendLangFlags(o, cmd.Flags())
	// Only 'kcl run' writes the YAML output that a source map describes, so
	// the flag is not one of the lang flags shared with 'kcl lint'.
	cmd.Flags().StringVarP(&o.SourcemapOutput, "sourcemap", "m", "",
		"Specify the file path of a Source Map v3 that maps the YAML output back to the KCL source (yaml format only)")

	return cmd
}
