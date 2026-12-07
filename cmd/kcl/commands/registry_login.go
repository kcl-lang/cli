package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"kcl-lang.io/kpm/pkg/auth"
	"kcl-lang.io/kpm/pkg/client"
	"kcl-lang.io/kpm/pkg/reporter"
	"kcl-lang.io/kpm/pkg/utils"
)

const (
	registryLoginDesc = `This command can be used to login to a registry.

By default, the registry is logged in with a username and a password or an
identity token (the 'basic' credential provider). With '--provider', the
credential is obtained from a credential provider instead, and no username or
password is needed:

  gcp    the access token of the service account of the GCE instance or the
         GKE pod (Workload Identity), from the GCE metadata server. It logs
         in to Google Artifact Registry and Container Registry.

The provider is recorded for the registry, so that the commands that download or
push packages get a new credential from it when they connect to the registry,
as a token obtained at login expires. A later login with the 'basic' provider
or 'kcl registry logout' removes the record.
`
	registryLoginExample = `  # Login the docker hub
  kcl registry login docker.io

  # Login the GitHub container registry
  kcl registry login ghcr.io

  # Login a localhost registry
  kcl registry login https://localhost:5001

  # Login the Google Artifact Registry from a GKE pod with Workload Identity
  kcl registry login us-docker.pkg.dev --provider gcp
`
)

// NewRegistryLoginCmd returns the registry login command.
func NewRegistryLoginCmd(cli *client.KpmClient) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "login",
		Short:   "login to a registry",
		Long:    registryLoginDesc,
		Example: registryLoginExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			registry := args[0]

			provider, err := auth.ByName(providerName)
			if err != nil {
				return fmt.Errorf("invalid credential provider '%s', expected one of: %s",
					providerName, strings.Join(auth.KnownProviders(), ", "))
			}
			username, password, err := loginCredential(cmd.Context(), provider, registry)
			if err != nil {
				return err
			}
			cli.SetInsecureSkipTLSverify(insecureSkipTLSverify)
			err = cli.LoginOci(registry, username, password)
			if err != nil {
				return err
			}
			err = recordCredentialProvider(cli, registry, provider)
			if err != nil {
				return err
			}
			reporter.ReportMsgTo("Login Succeeded", cli.GetLogWriter())
			return nil
		},
		// One positional argument that is the registry name.
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
	}

	cmd.Flags().StringVarP(&username, "username", "u", "", "registry username")
	cmd.Flags().StringVarP(&password, "password", "p", "", "registry password or identity token")
	cmd.Flags().BoolVar(&passwordFromStdin, "password-stdin", false, "password from stdin")
	cmd.Flags().BoolVar(&insecureSkipTLSverify, "insecure-skip-tls-verify", false, "skip tls verification")
	cmd.Flags().StringVar(&providerName, "provider", "basic",
		fmt.Sprintf("credential provider, one of: %s", strings.Join(auth.KnownProviders(), ", ")))
	_ = cmd.RegisterFlagCompletionFunc("provider",
		cobra.FixedCompletions(auth.KnownProviders(), cobra.ShellCompDirectiveNoFileComp))
	return cmd
}

// isBasicProvider reports whether the provider logs in with the username and
// the password given on the command line.
func isBasicProvider(provider auth.Provider) bool {
	_, ok := provider.(*auth.BasicProvider)
	return ok
}

// loginCredential returns the username and the password to login the registry
// with. The basic provider takes them from the flags, the standard input or a
// prompt, and any other provider obtains them for the registry.
func loginCredential(ctx context.Context, provider auth.Provider, registry string) (string, string, error) {
	if isBasicProvider(provider) {
		return utils.GetUsernamePassword(username, password, passwordFromStdin)
	}
	if username != "" || password != "" || passwordFromStdin {
		return "", "", fmt.Errorf("cannot use --username, --password or --password-stdin with the '%s' credential provider, which provides the credential", provider.Name())
	}
	credential, err := provider.Credential(ctx, registry)
	if err != nil {
		return "", "", fmt.Errorf("failed to get the credential of '%s' from the '%s' credential provider: %w", registry, provider.Name(), err)
	}
	return credential.Username, credential.Password, nil
}

// recordCredentialProvider records that the registry is logged in with the
// provider, so that kpm gets a new credential from the provider when it
// connects to the registry. A login with the basic provider removes the
// provider of an earlier login instead, so that kpm uses the username and the
// password stored by this login.
func recordCredentialProvider(cli *client.KpmClient, registry string, provider auth.Provider) error {
	store := credentialProviderStore(cli)
	var err error
	if isBasicProvider(provider) {
		err = store.Delete(registry)
	} else {
		err = store.Set(registry, provider.Name())
	}
	if err != nil {
		return fmt.Errorf("failed to record the credential provider of '%s': %w", registry, err)
	}
	return nil
}
