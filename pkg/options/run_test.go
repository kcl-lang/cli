package options

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
	"kcl-lang.io/kcl-go/pkg/spec/gpyrpc"
)

func TestRunOptions_Run(t *testing.T) {
	options := NewRunOptions()
	options.Entries = []string{"./testdata/run/kubernetes.k"}

	// test yaml output
	var buf1 bytes.Buffer
	options.Writer = &buf1
	options.Format = Yaml
	options.SortKeys = true

	err := options.Run()
	if err != nil {
		t.Errorf("RunOptions.Run() failed: %v", err)
	}

	expectedOutput := `apiVersion: apps/v1
kind: Deployment
metadata:
  labels:
    app: nginx
  name: nginx
spec:
  replicas: 3
  selector:
    matchLabels:
      app: nginx
  template:
    metadata:
      labels:
        app: nginx
    spec:
      containers:
      - image: nginx:1.14.2
        name: nginx
        ports:
        - containerPort: 80
`

	if got := buf1.String(); got != expectedOutput {
		t.Errorf("\nexpected: %s\ngot: %s", expectedOutput, got)
	}

	// test json output
	var buf2 bytes.Buffer
	options.Writer = &buf2
	options.Format = Json
	options.SortKeys = true

	err = options.Run()
	if err != nil {
		t.Errorf("RunOptions.Run() failed: %v", err)
	}

	expectedOutput = `{
    "apiVersion": "apps/v1",
    "kind": "Deployment",
    "metadata": {
        "labels": {
            "app": "nginx"
        },
        "name": "nginx"
    },
    "spec": {
        "replicas": 3,
        "selector": {
            "matchLabels": {
                "app": "nginx"
            }
        },
        "template": {
            "metadata": {
                "labels": {
                    "app": "nginx"
                }
            },
            "spec": {
                "containers": [
                    {
                        "image": "nginx:1.14.2",
                        "name": "nginx",
                        "ports": [
                            {
                                "containerPort": 80
                            }
                        ]
                    }
                ]
            }
        }
    }
}
`

	if got := buf2.String(); got != expectedOutput {
		t.Errorf("\nexpected: %s\ngot: %s", expectedOutput, got)
	}
}

func TestRunOptions_Complete(t *testing.T) {
	options := NewRunOptions()
	args := []string{"./testdata/run_opt/file1.k", "./testdata/run_opt/file2.k", "./testdata/run_opt/file3.k"}

	err := options.Complete(args)
	if err != nil {
		t.Errorf("RunOptions.Complete() failed: %v", err)
	}

	expectedEntries := []string{"./testdata/run_opt/file1.k", "./testdata/run_opt/file2.k", "./testdata/run_opt/file3.k"}

	if len(options.Entries) != len(expectedEntries) {
		t.Fatalf("unexpected number of entries:\nexpected: %d\ngot: %d", len(expectedEntries), len(options.Entries))
	}

	for i := range options.Entries {
		if options.Entries[i] != expectedEntries[i] {
			t.Errorf("unexpected entry at index %d:\nexpected: %s\ngot: %s", i, expectedEntries[i], options.Entries[i])
		}
	}
}

func TestRunOptions_CompletePathArgs(t *testing.T) {
	// An arg written as a path is an entry even when it does not exist, so
	// that it is reported as a missing file instead of being taken for a
	// package name.
	for _, arg := range []string{
		"not_exist.k",
		"./not_exist.k",
		"path/to/not_exist.k",
		"path/to/not_exist_dir",
		"not_exist.tar",
		"not_exist.tgz",
	} {
		options := NewRunOptions()
		err := options.Complete([]string{arg})
		assert.NilError(t, err)
		assert.DeepEqual(t, options.Entries, []string{arg})
		assert.Assert(t, options.ModSpec == nil, "arg %q is taken for a package name", arg)
	}
}

func TestRunOptions_CompleteModSpec(t *testing.T) {
	tests := []struct {
		arg         string
		wantName    string
		wantVersion string
	}{
		{arg: "subhelloworld", wantName: "subhelloworld"},
		{arg: "subhelloworld:0.0.1", wantName: "subhelloworld", wantVersion: "0.0.1"},
	}
	for _, tt := range tests {
		options := NewRunOptions()
		options.Oci = "oci://ghcr.io/kcl-lang/helloworld"
		err := options.Complete([]string{tt.arg})
		assert.NilError(t, err)
		assert.DeepEqual(t, options.Entries, []string{"oci://ghcr.io/kcl-lang/helloworld"})
		assert.Assert(t, options.ModSpec != nil, "arg %q is not taken for a package name", tt.arg)
		assert.Equal(t, options.ModSpec.Name, tt.wantName)
		assert.Equal(t, options.ModSpec.Version, tt.wantVersion)
		assert.NilError(t, options.Validate())
	}
}

func TestRunOptions_ValidateModSpecWithoutModule(t *testing.T) {
	for _, arg := range []string{"not_exist_dir", "helloworld:0.1.0"} {
		options := NewRunOptions()
		err := options.Complete([]string{arg})
		assert.NilError(t, err)
		err = options.Validate()
		assert.Error(t, err, fmt.Sprintf("cannot find the file or directory '%s', and a package name requires a module given by a URL, --oci or --git", arg))
	}
}

func TestRunOptions_RunNotExistFile(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("testdata", "not_exist.k"))
	assert.NilError(t, err)

	options := NewRunOptions()
	err = options.Complete([]string{"./testdata/not_exist.k"})
	assert.NilError(t, err)
	assert.NilError(t, options.Validate())
	err = options.Run()
	assert.ErrorContains(t, err, "Cannot find the kcl file, please check the file path "+path)
}

func TestRunOptions_Validate(t *testing.T) {
	options := NewRunOptions()
	options.Format = "invalid_format"

	err := options.Validate()
	if err == nil {
		t.Errorf("RunOptions.Validate() did not return an error")
	} else {
		expectedError := "invalid output format, expected [json yaml toml xml], got invalid_format"
		if err.Error() != expectedError {
			t.Errorf("unexpected error message:\nexpected: %s\ngot: %s", expectedError, err.Error())
		}
	}
}

func TestRunOptions_ValidateSourcemapFormat(t *testing.T) {
	// The source map indexes the lines of the YAML output, so it cannot be
	// requested for another output format.
	for _, format := range []string{Json, Toml, Xml, "JSON"} {
		options := NewRunOptions()
		options.Format = format
		options.SourcemapOutput = "main.map"
		err := options.Validate()
		assert.Error(t, err, fmt.Sprintf("cannot specify a source map with the %s output format, the source map only maps the yaml output", format))
	}
	for _, format := range []string{Yaml, "YAML", ""} {
		options := NewRunOptions()
		options.Format = format
		options.SourcemapOutput = "main.map"
		assert.NilError(t, options.Validate())
	}
}

func TestRunOptions_RunSourcemap(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "main.k")
	assert.NilError(t, os.WriteFile(entry, []byte(`schema Service:
    port: int

name = "app"
labels = {
    tier = "web"
}
service = Service {port = 80}
`), 0644))
	output := filepath.Join(dir, "main.yaml")
	sourcemap := filepath.Join(dir, "main.yaml.map")

	options := NewRunOptions()
	options.Entries = []string{entry}
	options.Output = output
	options.SourcemapOutput = sourcemap
	assert.NilError(t, options.Validate())
	assert.NilError(t, options.Run())

	// The YAML output is unchanged.
	yaml, err := os.ReadFile(output)
	assert.NilError(t, err)
	assert.Equal(t, string(yaml), "name: app\nlabels:\n  tier: web\nservice:\n  port: 80\n")

	// The source map maps the top-level keys of the YAML output to main.k.
	content, err := os.ReadFile(sourcemap)
	assert.NilError(t, err)
	var doc struct {
		Version int      `json:"version"`
		File    string   `json:"file"`
		Sources []string `json:"sources"`
		Names   []string `json:"names"`
	}
	assert.NilError(t, json.Unmarshal(content, &doc))
	assert.Equal(t, doc.Version, 3)
	assert.Equal(t, doc.File, sourcemap)
	assert.DeepEqual(t, doc.Names, []string{"name", "labels", "service"})
	assert.Equal(t, len(doc.Sources), 1)
	// The runtime records the real path of the source, e.g. /private/var on
	// macOS for a temp dir under /var.
	wantSource, err := filepath.EvalSymlinks(entry)
	assert.NilError(t, err)
	gotSource, err := filepath.EvalSymlinks(doc.Sources[0])
	assert.NilError(t, err)
	assert.Equal(t, gotSource, wantSource)
}

func TestRunOptions_RunSourcemapOnError(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "main.k")
	assert.NilError(t, os.WriteFile(entry, []byte("a = undefined_var\n"), 0644))
	sourcemap := filepath.Join(dir, "main.yaml.map")

	options := NewRunOptions()
	options.Entries = []string{entry}
	options.Writer = &bytes.Buffer{}
	options.SourcemapOutput = sourcemap
	assert.ErrorContains(t, options.Run(), "name 'undefined_var' is not defined")

	// No source map is written for a failed run.
	_, err := os.Stat(sourcemap)
	assert.Assert(t, os.IsNotExist(err), "unexpected source map: %v", err)
}

// xmlAttributesCode decorates attributes of nested schema instances with
// `@info(type="attr")`.
const xmlAttributesCode = `schema TextView:
    @info(type="attr")
    "android:id": str
    @info(type="attr")
    "android:text": str
    hint: str

schema LinearLayout:
    @info(type="attr")
    "android:orientation": str = "vertical"
    views: [TextView]

layout = LinearLayout {
    views = [
        TextView {"android:id" = "@+id/name", "android:text" = "Name", hint = "Enter your name"}
        TextView {"android:id" = "@+id/mail", "android:text" = "Mail & <more>", hint = "Enter your mail"}
    ]
}
`

const xmlAttributesOutput = `<?xml version="1.0" encoding="UTF-8"?>
<root><layout android:orientation="vertical"><views>` +
	`<item android:id="@+id/name" android:text="Name"><hint>Enter your name</hint></item>` +
	`<item android:id="@+id/mail" android:text="Mail &amp; &lt;more&gt;"><hint>Enter your mail</hint></item>` +
	`</views></layout></root>
`

func TestRunOptions_RunXmlAttributes(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "main.k")
	assert.NilError(t, os.WriteFile(entry, []byte(xmlAttributesCode), 0644))

	// The attributes decorated with @info(type="attr") become attributes of
	// the element of their schema instance, whatever the case of the format.
	for _, format := range []string{Xml, "XML"} {
		var buf bytes.Buffer
		options := NewRunOptions()
		options.Entries = []string{entry}
		options.Writer = &buf
		options.Format = format
		assert.NilError(t, options.Run())
		assert.Equal(t, buf.String(), xmlAttributesOutput, "format %s", format)
	}

	// The marker that lists them is only requested for the XML output.
	for _, format := range []string{Yaml, Json, Toml} {
		var buf bytes.Buffer
		options := NewRunOptions()
		options.Entries = []string{entry}
		options.Writer = &buf
		options.Format = format
		assert.NilError(t, options.Run())
		assert.Assert(t, !strings.Contains(buf.String(), "__kcl_info_meta__"), "format %s:\n%s", format, buf.String())
		assert.Assert(t, strings.Contains(buf.String(), "android:orientation"), "format %s:\n%s", format, buf.String())
	}
}

func TestRunOptions_RunXmlAttributesPkg(t *testing.T) {
	// kpm merges the options of the CLI with the ones of kcl.mod and
	// kcl.yaml, which must keep the request for the marker.
	dir := t.TempDir()
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "kcl.mod"), []byte(`[package]
name = "layout"
edition = "v0.11.0"
version = "0.0.1"
`), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "kcl.yaml"), []byte(`kcl_cli_configs:
  file:
    - main.k
  disable_none: true
`), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "main.k"), []byte(xmlAttributesCode), 0644))
	output := filepath.Join(dir, "layout.xml")

	options := NewRunOptions()
	options.Entries = []string{dir}
	options.Output = output
	options.Format = Xml
	assert.NilError(t, options.Run())

	content, err := os.ReadFile(output)
	assert.NilError(t, err)
	assert.Equal(t, string(content), xmlAttributesOutput)
}

func TestRunOptions_RunFormatKeyOrder(t *testing.T) {
	dir := t.TempDir()
	stream := filepath.Join(dir, "stream.k")
	assert.NilError(t, os.WriteFile(stream, []byte(`import manifests

manifests.yaml_stream([
    {zeta = 1, alpha = 2, mid = {y = 1, b = 2}}
    {zeta = 3, alpha = 4}
])
`), 0644))
	single := filepath.Join(dir, "single.k")
	assert.NilError(t, os.WriteFile(single, []byte(`config = {name = "app", replicas = 3, image = "nginx", port = 80}
`), 0644))

	// The TOML and XML outputs keep the key order of the YAML output, which
	// --sort_keys sorts. The runtime does not sort the documents of a YAML
	// stream, so the converters sort them.
	tests := []struct {
		entry    string
		format   string
		sortKeys bool
		want     string
	}{
		{stream, Toml, false, `zeta = 1
alpha = 2

[mid]
  y = 1
  b = 2

# --- Document separator ---

zeta = 3
alpha = 4
`},
		{stream, Toml, true, `alpha = 2
zeta = 1

[mid]
  b = 2
  y = 1

# --- Document separator ---

alpha = 4
zeta = 3
`},
		{stream, Xml, false, `<?xml version="1.0" encoding="UTF-8"?>
<results>
  <root><zeta>1</zeta><alpha>2</alpha><mid><y>1</y><b>2</b></mid></root>
  <root><zeta>3</zeta><alpha>4</alpha></root>
</results>
`},
		{stream, Xml, true, `<?xml version="1.0" encoding="UTF-8"?>
<results>
  <root><alpha>2</alpha><mid><b>2</b><y>1</y></mid><zeta>1</zeta></root>
  <root><alpha>4</alpha><zeta>3</zeta></root>
</results>
`},
		{single, Xml, false, `<?xml version="1.0" encoding="UTF-8"?>
<root><config><name>app</name><replicas>3</replicas><image>nginx</image><port>80</port></config></root>
`},
		{single, Xml, true, `<?xml version="1.0" encoding="UTF-8"?>
<root><config><image>nginx</image><name>app</name><port>80</port><replicas>3</replicas></config></root>
`},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		options := NewRunOptions()
		options.Entries = []string{tt.entry}
		options.Writer = &buf
		options.Format = tt.format
		options.SortKeys = tt.sortKeys
		assert.NilError(t, options.Run())
		assert.Equal(t, buf.String(), tt.want, "%s --format %s --sort_keys=%v", filepath.Base(tt.entry), tt.format, tt.sortKeys)
	}
}

func TestRunPkg(t *testing.T) {
	var buf bytes.Buffer
	options := NewRunOptions()
	options.Entries = []string{"./testdata/run_pkg"}
	options.Writer = &buf

	err := options.Run()
	assert.Equal(t, err, nil)
	resStr := strings.ReplaceAll(buf.String(), "\r\n", "")
	resStr = strings.ReplaceAll(resStr, "\n", "")

	assert.Equal(t, resStr, "The_first_kcl_program: Hello World!")
}

func TestRunOptions_RunNoCache(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	writeKclPkg(t, repo, "remote_pkg", "")
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", repo, "-c", "user.name=kcl", "-c", "user.email=kcl@example.com", "-c", "commit.gpgsign=false"}, args...)
		out, err := exec.Command("git", args...).CombinedOutput()
		assert.NilError(t, err, string(out))
	}
	commit := func(code string) {
		t.Helper()
		assert.NilError(t, os.WriteFile(filepath.Join(repo, "main.k"), []byte(code), 0644))
		git("add", "-A")
		git("commit", "-q", "-m", code)
	}
	git("init", "-q", "-b", "main")
	commit("message = \"v1\"\n")

	// Serve the local repository under a remote URL: kpm clones Git
	// packages with the git command, which rewrites the URL through
	// url.<base>.insteadOf.
	base := (&url.URL{Scheme: "file", Path: filepath.ToSlash(root) + "/"}).String()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+base+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://kcl.test/")
	// Keep the package cache away from the user's, and use the default
	// cache behaviour whatever the environment says.
	t.Setenv("KCL_PKG_PATH", filepath.Join(root, "kpm"))
	t.Setenv("KPM_RUN_NO_CACHE", "")

	run := func(noCache bool) string {
		t.Helper()
		var buf bytes.Buffer
		options := NewRunOptions()
		options.Git = "https://kcl.test/repo"
		options.Branch = "main"
		options.NoCache = noCache
		options.Quiet = true
		options.Writer = &buf
		assert.NilError(t, options.Complete(nil))
		assert.NilError(t, options.Validate())
		assert.NilError(t, options.Run())
		return buf.String()
	}

	assert.Equal(t, run(false), "message: v1\n")
	commit("message = \"v2\"\n")
	// A run of the same branch reuses the package cached by the first run...
	assert.Equal(t, run(false), "message: v1\n")
	// ...unless the cache is skipped.
	assert.Equal(t, run(true), "message: v2\n")
}

func TestLoadAllDepsFrom(t *testing.T) {
	root := t.TempDir()
	writeKclPkg(t, filepath.Join(root, "helper"), "helper", "")
	writeKclPkg(t, filepath.Join(root, "assertions"), "assertions", "")
	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", `
[dependencies]
helper = { path = "../helper" }

[dev_dependencies]
assertions = { path = "../assertions" }
`)

	// The dev dependencies are left out by default, as `kcl run` does.
	o, err := LoadDepsFrom(appPath, true)
	assert.NilError(t, err)
	assert.DeepEqual(t, externalPkgNames(o.ExternalPkgs), []string{"helper"})

	// `kcl test` resolves the dev dependencies as well.
	o, err = LoadAllDepsFrom(appPath, true, true)
	assert.NilError(t, err)
	assert.DeepEqual(t, externalPkgNames(o.ExternalPkgs), []string{"assertions", "helper"})
	for _, p := range o.ExternalPkgs {
		assert.Equal(t, p.PkgPath, filepath.Join(root, p.PkgName))
	}
}

// writeKclPkg writes a KCL package named name into dir, with the given
// kcl.mod sections appended to its [package] section.
func writeKclPkg(t *testing.T, dir, name, sections string) {
	t.Helper()
	assert.NilError(t, os.MkdirAll(dir, 0755))
	mod := fmt.Sprintf("[package]\nname = %q\nedition = \"v0.11.0\"\nversion = \"0.0.1\"\n%s", name, sections)
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "kcl.mod"), []byte(mod), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "main.k"), []byte("a = 1\n"), 0644))
}

// externalPkgNames returns the sorted names of the external packages.
func externalPkgNames(pkgs []*gpyrpc.ExternalPkg) []string {
	names := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		names = append(names, p.PkgName)
	}
	sort.Strings(names)
	return names
}
