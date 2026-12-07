package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"kcl-lang.io/kpm/pkg/client"
	"kcl-lang.io/kpm/pkg/reporter"
)

const (
	registryLogoutDesc = `This command can be used to logout from the current registry.

It also removes the record of the credential provider that the registry was
logged in with (see 'kcl registry login --help'), so that the commands no
longer get credentials for the registry from the provider.
`
	registryLogoutExample = `  # Logout the registry
  kcl registry logout docker.io
`
)

// NewRegistryLogoutCmd returns the registry logout command.
func NewRegistryLogoutCmd(cli *client.KpmClient) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "logout",
		Short:   "logout from a registry",
		Long:    registryLogoutDesc,
		Example: registryLogoutExample,
		RunE: func(_ *cobra.Command, args []string) error {
			registry := args[0]
			err := cli.LogoutOci(registry)
			if err != nil {
				return err
			}
			err = credentialProviderStore(cli).Delete(registry)
			if err != nil {
				return fmt.Errorf("failed to remove the credential provider of '%s': %w", registry, err)
			}
			reporter.ReportMsgTo("Logout Succeeded", cli.GetLogWriter())
			return nil
		},
		// One positional argument that is the registry name.
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
	}

	return cmd
}
