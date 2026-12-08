// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"kcl-lang.io/cli/pkg/plugin"
)

const (
	pluginListDesc = `This command lists the plugins in the directories of the PATH environment
variable, in the order that they are searched.

A warning is printed for each plugin that is never run: a plugin that is not
executable, a plugin that has the same name as one found before it, and a
plugin whose name is taken by a built-in command, e.g. 'kcl-run'. The command
fails when there is a warning or when no plugin is found.
`
	pluginListExample = `  # List all the plugins
  kcl plugin list

  # List the file names of all the plugins, without their directories
  kcl plugin list --name-only`
)

// NewPluginListCmd returns the plugin list command.
func NewPluginListCmd(pluginHandler *plugin.DefaultPluginHandler) *cobra.Command {
	var nameOnly bool
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "list the plugins in PATH",
		Long:    pluginListDesc,
		Example: pluginListExample,
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return listPlugins(c, pluginHandler, nameOnly)
		},
		SilenceUsage: true,
	}

	cmd.Flags().BoolVar(&nameOnly, "name-only", false, "print the file names of the plugins without their directories")

	return cmd
}

// listPlugins prints the plugins that the pluginHandler finds in PATH to the
// output of cmd, and the warnings about them to its error output.
func listPlugins(cmd *cobra.Command, pluginHandler *plugin.DefaultPluginHandler, nameOnly bool) error {
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()

	plugins, errs := pluginHandler.ListPlugins()
	for _, err := range errs {
		fmt.Fprintf(errOut, "warning: %v\n", err)
	}
	if len(plugins) == 0 {
		return fmt.Errorf("unable to find any kcl plugins in your PATH")
	}

	fmt.Fprintf(out, "The following compatible plugins are available:\n\n")
	warnings := 0
	for _, path := range plugins {
		if nameOnly {
			fmt.Fprintln(out, filepath.Base(path))
		} else {
			fmt.Fprintln(out, path)
		}
		for _, err := range verifyPlugin(cmd.Root(), pluginHandler, path) {
			fmt.Fprintf(errOut, "  - warning: %v\n", err)
			warnings++
		}
	}

	switch warnings {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("one plugin warning was found")
	default:
		return fmt.Errorf("%d plugin warnings were found", warnings)
	}
}

// verifyPlugin returns the reasons why the plugin at path is never run.
func verifyPlugin(root *cobra.Command, pluginHandler *plugin.DefaultPluginHandler, path string) []error {
	var errs []error
	if err := pluginHandler.VerifyPlugin(path); err != nil {
		errs = append(errs, err)
	}
	// bootstrapCmdPlugin only looks for a plugin when root does not find a
	// command for the arguments, so e.g. 'kcl run' never runs kcl-run, and
	// 'kcl mod foo' never runs kcl-mod-foo.
	args := strings.Split(pluginHandler.PluginName(path), "-")
	if c, _, err := root.Find(args); err == nil {
		errs = append(errs, fmt.Errorf("%s is overshadowed by the existing command: %q", path, c.CommandPath()))
	}
	return errs
}
