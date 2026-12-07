package cmd

import (
	"path/filepath"

	"github.com/spf13/cobra"
	"kcl-lang.io/kpm/pkg/auth"
	"kcl-lang.io/kpm/pkg/client"
	"kcl-lang.io/kpm/pkg/reporter"
)

const (
	registryDesc = `This command manages the kcl registry
`
	registryExample = `  # Login the registry
  kcl registry login docker.io

  # Logout the registry
  kcl registry logout`
)

// credentialProviderFile is the file, next to the credentials file of kpm,
// that maps each registry to the credential provider it was logged in with.
// kpm reads it from the same place when it connects to a registry, see
// downloader.CredStore.Resolver.
const credentialProviderFile = "providers.json"

var (
	username          string
	password          string
	passwordFromStdin bool
	providerName      string
)

// NewModCmd returns the mod command.
func NewRegistryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "registry",
		Short:        "KCL registry management",
		Long:         registryDesc,
		Example:      registryExample,
		SilenceUsage: true,
		Aliases:      []string{"reg", "r"},
	}

	cmd.PersistentFlags().BoolVarP(&quiet, "quiet", "q", false, "Set the quiet mode (no output)")

	reporter.InitReporter()
	cli, err := client.NewKpmClient()
	if err != nil {
		panic(err)
	}
	if quiet {
		cli.SetLogWriter(nil)
	}

	cmd.AddCommand(NewRegistryLoginCmd(cli))
	cmd.AddCommand(NewRegistryLogoutCmd(cli))

	return cmd
}

// credentialProviderStore returns the store that maps each registry to the
// credential provider it was logged in with. When kpm connects to a registry
// that has a provider there, it gets a new credential from the provider
// instead of the one stored at login.
func credentialProviderStore(cli *client.KpmClient) *auth.ProviderStore {
	credentialsFile := cli.GetSettings().CredentialsFile
	return auth.OpenProviderStore(filepath.Join(filepath.Dir(credentialsFile), credentialProviderFile))
}
