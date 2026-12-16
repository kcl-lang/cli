package cmd

import (
	"bytes"
	"fmt"
	gohttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// newFakeArtifactHub starts an Artifact Hub instance that finds the modules
// 'k8s' and 'long' out of 3 modules for the query 'k8s or "long name"', and no
// module for the other queries.
func newFakeArtifactHub(t *testing.T) string {
	t.Helper()
	ts := httptest.NewServer(gohttp.HandlerFunc(func(w gohttp.ResponseWriter, r *gohttp.Request) {
		if r.URL.Query().Get("ts_query_web") != `k8s or "long name"` {
			w.Header().Set("Pagination-Total-Count", "0")
			fmt.Fprint(w, `{"packages": []}`)
			return
		}
		w.Header().Set("Pagination-Total-Count", "3")
		if r.URL.Query().Get("offset") != "0" {
			fmt.Fprint(w, `{"packages": []}`)
			return
		}
		fmt.Fprint(w, `{"packages": [
			{
				"name": "k8s", "normalized_name": "k8s", "version": "1.36.0",
				"description": "Kubernetes <models>\n\u001b[31mfor  KCL ",
				"repository": {"name": "kcl-module", "url": "https://github.com/kcl-lang/modules"}
			},
			{
				"name": "long", "normalized_name": "long", "version": "0.0.1",
				"description": "`+strings.Repeat("配", 60)+`置",
				"repository": {"name": "other", "url": "https://example.com/other"}
			}
		]}`)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

// executeModSearch runs 'kcl mod search' with args and returns its output,
// error output and error.
func executeModSearch(args ...string) (string, string, error) {
	cmd := NewModSearchCmd()
	cmd.SilenceErrors = true
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

func TestModSearchText(t *testing.T) {
	endpoint := newFakeArtifactHub(t)

	out, errOut, err := executeModSearch("k8s", "or", `"long name"`, "--endpoint", endpoint, "--limit", "2")
	assert.NoError(t, err)
	assert.Equal(t, strings.Join([]string{
		"NAME  VERSION  " + pad("DESCRIPTION", 60) + "  URL",
		"k8s   1.36.0   " + pad("Kubernetes <models> [31mfor KCL", 60) + "  " + endpoint + "/packages/kcl/kcl-module/k8s",
		"long  0.0.1    " + strings.Repeat("配", 57) + "...  " + endpoint + "/packages/kcl/other/long",
		"",
	}, "\n"), out)
	assert.Equal(t, "2 of 3 modules are shown, use '--limit' to show more\n", errOut)
}

func pad(s string, width int) string {
	return fmt.Sprintf("%-*s", width, s)
}

func TestModSearchJSON(t *testing.T) {
	endpoint := newFakeArtifactHub(t)

	out, errOut, err := executeModSearch(`k8s or "long name"`, "--endpoint", endpoint, "--limit", "2", "--output", "json")
	assert.NoError(t, err)
	assert.Equal(t, `[
  {
    "name": "k8s",
    "version": "1.36.0",
    "description": "Kubernetes <models>\n\u001b[31mfor  KCL ",
    "url": "`+endpoint+`/packages/kcl/kcl-module/k8s",
    "repository": "https://github.com/kcl-lang/modules"
  },
  {
    "name": "long",
    "version": "0.0.1",
    "description": "`+strings.Repeat("配", 60)+`置",
    "url": "`+endpoint+`/packages/kcl/other/long",
    "repository": "https://example.com/other"
  }
]
`, out)
	assert.Equal(t, "2 of 3 modules are shown, use '--limit' to show more\n", errOut)
}

func TestModSearchQuiet(t *testing.T) {
	quiet = true
	defer func() { quiet = false }()

	out, errOut, err := executeModSearch(`k8s or "long name"`, "--endpoint", newFakeArtifactHub(t), "--limit", "2")
	assert.NoError(t, err)
	assert.Contains(t, out, "1.36.0")
	assert.Empty(t, errOut)
}

func TestModSearchNotFound(t *testing.T) {
	endpoint := newFakeArtifactHub(t)

	out, errOut, err := executeModSearch("nope", "--endpoint", endpoint)
	assert.NoError(t, err)
	assert.Equal(t, "no modules found\n", out)
	assert.Empty(t, errOut)

	out, errOut, err = executeModSearch("nope", "--endpoint", endpoint, "--output", "json")
	assert.NoError(t, err)
	assert.Equal(t, "[]\n", out)
	assert.Empty(t, errOut)
}

func TestModSearchInvalidFlags(t *testing.T) {
	for _, tc := range []struct {
		args     []string
		expected string
	}{
		{[]string{"k8s", "--limit", "0"}, "invalid limit '0', expected a positive number"},
		{[]string{"k8s", "--limit", "-1"}, "invalid limit '-1', expected a positive number"},
		{[]string{"k8s", "--output", "yaml"}, "invalid output format 'yaml', expected one of: text, json"},
		{[]string{"k8s", "--endpoint", "artifacthub.io"}, "invalid Artifact Hub endpoint 'artifacthub.io', expected an HTTP or HTTPS URL"},
	} {
		out, _, err := executeModSearch(tc.args...)
		assert.EqualError(t, err, tc.expected)
		assert.Empty(t, out)
	}
}
