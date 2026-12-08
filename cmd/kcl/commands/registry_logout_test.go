package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLogoutCmdRemovesCredentialProvider(t *testing.T) {
	registry, _ := newFakeRegistry(t)
	newFakeGCEMetadata(t)
	configDir := t.TempDir()

	login := NewRegistryLoginCmd(newRegistryTestClient(t, configDir, nil))
	login.SetArgs([]string{registry, "--provider", "gcp"})
	assert.NoError(t, login.Execute())
	assert.Equal(t, "gcp", loggedInProvider(t, configDir, registry))

	var buf bytes.Buffer
	logout := NewRegistryLogoutCmd(newRegistryTestClient(t, configDir, &buf))
	logout.SetArgs([]string{registry})
	assert.NoError(t, logout.Execute())
	assert.Contains(t, buf.String(), "Logout Succeeded")

	// kpm no longer gets a token from the provider, and has no credential left.
	assert.Equal(t, "", loggedInProvider(t, configDir, registry))
	username, password := resolveCredential(t, configDir, registry)
	assert.Equal(t, "", username)
	assert.Equal(t, "", password)
}
