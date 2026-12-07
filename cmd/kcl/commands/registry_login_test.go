package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	gohttp "net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"kcl-lang.io/kpm/pkg/auth"
	"kcl-lang.io/kpm/pkg/client"
)

func TestLoginCmdWithSkipTlsVerify(t *testing.T) {
	var buf bytes.Buffer

	mux := gohttp.NewServeMux()
	mux.HandleFunc("/", func(w gohttp.ResponseWriter, r *gohttp.Request) {
		buf.WriteString("Called Success\n")
		fmt.Fprintln(w, "Hello, client")
	})

	ts := httptest.NewTLSServer(mux)
	defer ts.Close()

	fmt.Printf("ts.URL: %v\n", ts.URL)
	turl, err := url.Parse(ts.URL)
	assert.Equal(t, err, nil)
	turl.Path = filepath.Join(turl.Path, "subpath")
	fmt.Printf("turl.String(): %v\n", turl.String())

	cli, err := client.NewKpmClient()
	assert.Equal(t, err, nil)
	cmd := NewRegistryLoginCmd(cli)
	cmd.SetArgs([]string{turl.String(), "--username=test-user", "--password=test-pass", "--insecure-skip-tls-verify"})
	err = cmd.Execute()
	assert.NoError(t, err)
	assert.Equal(t, buf.String(), "Called Success\nCalled Success\n")
}

// newFakeRegistry starts an OCI registry that accepts the username 'test' with
// the password '1234', and the GCP access tokens of newFakeGCEMetadata. It
// returns the host of the registry and the number of requests it received.
func newFakeRegistry(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	ts := httptest.NewServer(gohttp.HandlerFunc(func(w gohttp.ResponseWriter, r *gohttp.Request) {
		requests.Add(1)
		username, password, ok := r.BasicAuth()
		if ok && (username == "test" && password == "1234" ||
			username == "oauth2accesstoken" && strings.HasPrefix(password, "ya29.")) {
			w.WriteHeader(gohttp.StatusOK)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
		w.WriteHeader(gohttp.StatusUnauthorized)
	}))
	t.Cleanup(ts.Close)
	u, err := url.Parse(ts.URL)
	assert.NoError(t, err)
	return u.Host, &requests
}

// newFakeGCEMetadata points the gcp credential provider at a GCE metadata
// server that returns a new access token, ya29.token-<n>, for each request.
func newFakeGCEMetadata(t *testing.T) {
	t.Helper()
	var tokens atomic.Int32
	mux := gohttp.NewServeMux()
	mux.HandleFunc("/computeMetadata/v1/instance/id", func(w gohttp.ResponseWriter, r *gohttp.Request) {
		w.Header().Set("Metadata-Flavor", "Google")
		fmt.Fprint(w, "fake-instance")
	})
	mux.HandleFunc("/computeMetadata/v1/instance/service-accounts/default/token", func(w gohttp.ResponseWriter, r *gohttp.Request) {
		w.Header().Set("Metadata-Flavor", "Google")
		fmt.Fprintf(w, `{"access_token":"ya29.token-%d","expires_in":3599,"token_type":"Bearer"}`, tokens.Add(1))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	u, err := url.Parse(ts.URL)
	assert.NoError(t, err)
	t.Setenv("GCE_METADATA_HOST", u.Host)
}

// newRegistryTestClient returns a kpm client that keeps its credentials in
// configDir instead of the kpm home, and connects to registries over plain
// HTTP.
func newRegistryTestClient(t *testing.T, configDir string, logWriter io.Writer) *client.KpmClient {
	t.Helper()
	cli, err := client.NewKpmClient()
	assert.NoError(t, err)
	settings := cli.GetSettings()
	settings.CredentialsFile = filepath.Join(configDir, "config.json")
	plainHTTP := true
	settings.Conf.DefaultOciPlainHttp = &plainHTTP
	cli.SetLogWriter(logWriter)
	return cli
}

// resolveCredential returns the username and the password that kpm uses when
// it connects to the registry with the credentials in configDir.
func resolveCredential(t *testing.T, configDir, registry string) (string, string) {
	t.Helper()
	credentialFunc, err := newRegistryTestClient(t, configDir, nil).CredentialFunc()
	assert.NoError(t, err)
	credential, err := credentialFunc(context.Background(), registry)
	assert.NoError(t, err)
	return credential.Username, credential.Password
}

// loggedInProvider returns the credential provider that the registry is
// logged in with according to the provider store of kpm in configDir.
func loggedInProvider(t *testing.T, configDir, registry string) string {
	t.Helper()
	provider, err := auth.OpenProviderStore(filepath.Join(configDir, "providers.json")).Get(registry)
	assert.NoError(t, err)
	return provider
}

func TestLoginCmdWithCredentialProvider(t *testing.T) {
	registry, _ := newFakeRegistry(t)
	newFakeGCEMetadata(t)
	configDir := t.TempDir()

	login := func(args ...string) (string, error) {
		var buf bytes.Buffer
		cmd := NewRegistryLoginCmd(newRegistryTestClient(t, configDir, &buf))
		cmd.SetArgs(append([]string{registry}, args...))
		err := cmd.Execute()
		return buf.String(), err
	}

	// A login with a username and a password records no provider.
	out, err := login("-u", "test", "-p", "1234")
	assert.NoError(t, err)
	assert.Contains(t, out, "Login Succeeded")
	assert.NoFileExists(t, filepath.Join(configDir, "providers.json"))
	username, password := resolveCredential(t, configDir, registry)
	assert.Equal(t, "test", username)
	assert.Equal(t, "1234", password)

	// The gcp provider logs in with the access token of the GCE metadata server
	// and is recorded for the registry.
	out, err = login("--provider", "gcp")
	assert.NoError(t, err)
	assert.Contains(t, out, "Login Succeeded")
	assert.Equal(t, "gcp", loggedInProvider(t, configDir, registry))
	stored, err := newRegistryTestClient(t, configDir, nil).GetCredentials(registry)
	assert.NoError(t, err)
	assert.Equal(t, "oauth2accesstoken", stored.Username)
	assert.Equal(t, "ya29.token-1", stored.Password)
	// kpm gets a new token from the provider instead of the one of the login.
	username, password = resolveCredential(t, configDir, registry)
	assert.Equal(t, "oauth2accesstoken", username)
	assert.Equal(t, "ya29.token-2", password)

	// A failed login changes nothing.
	_, err = login("-u", "test", "-p", "wrong")
	assert.Error(t, err)
	assert.Equal(t, "gcp", loggedInProvider(t, configDir, registry))

	// A login with a username and a password drops the provider, so that kpm
	// uses them instead of getting a token from the provider.
	out, err = login("-u", "test", "-p", "1234")
	assert.NoError(t, err)
	assert.Contains(t, out, "Login Succeeded")
	assert.Equal(t, "", loggedInProvider(t, configDir, registry))
	username, password = resolveCredential(t, configDir, registry)
	assert.Equal(t, "test", username)
	assert.Equal(t, "1234", password)

	// The basic provider can also be named.
	_, err = login("--provider", "gcp")
	assert.NoError(t, err)
	assert.Equal(t, "gcp", loggedInProvider(t, configDir, registry))
	_, err = login("--provider", "basic", "-u", "test", "-p", "1234")
	assert.NoError(t, err)
	assert.Equal(t, "", loggedInProvider(t, configDir, registry))
}

func TestLoginCmdWithInvalidCredentialProvider(t *testing.T) {
	registry, requests := newFakeRegistry(t)

	notOnGCE := httptest.NewServer(gohttp.NotFoundHandler())
	defer notOnGCE.Close()
	notOnGCEURL, err := url.Parse(notOnGCE.URL)
	assert.NoError(t, err)
	t.Setenv("GCE_METADATA_HOST", notOnGCEURL.Host)

	cases := []struct {
		args []string
		err  string
	}{
		{
			args: []string{"--provider", "aws"},
			err:  "invalid credential provider 'aws', expected one of: basic, gcp",
		},
		{
			args: []string{"--provider", "gcp", "-u", "test"},
			err:  "cannot use --username, --password or --password-stdin with the 'gcp' credential provider, which provides the credential",
		},
		{
			args: []string{"--provider", "gcp", "-u", "test", "-p", "1234"},
			err:  "cannot use --username, --password or --password-stdin with the 'gcp' credential provider, which provides the credential",
		},
		{
			args: []string{"--provider", "gcp", "--password-stdin"},
			err:  "cannot use --username, --password or --password-stdin with the 'gcp' credential provider, which provides the credential",
		},
		{
			args: []string{"--provider", "gcp"},
			err:  fmt.Sprintf("failed to get the credential of '%s' from the 'gcp' credential provider: kpm auth: not running on GCE/GKE", registry),
		},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			configDir := t.TempDir()
			cmd := NewRegistryLoginCmd(newRegistryTestClient(t, configDir, nil))
			cmd.SetArgs(append([]string{registry}, c.args...))
			err := cmd.Execute()
			if assert.Error(t, err) {
				assert.Contains(t, err.Error(), c.err)
			}
			// Nothing is logged in or recorded.
			entries, err := os.ReadDir(configDir)
			assert.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
	assert.Zero(t, requests.Load(), "the registry must not be contacted")
}
