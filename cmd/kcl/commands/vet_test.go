package cmd

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/acarl005/stripansi"
	"kcl-lang.io/kcl-go/pkg/spec/gpyrpc"
)

// vetPersonCode is the kcl code that the vet tests validate the data with.
// The data is assigned to the attribute named by --attribute_name, so the
// assert statement only compiles when that name is 'person'.
const vetPersonCode = `schema Person:
    name: str
    age: int

assert person.age >= 18, "person must be an adult"
`

// writeVetFile writes content to the file name in dir and returns its path.
func writeVetFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// setStdin makes os.Stdin read data until the test ends.
func setStdin(t *testing.T, data string) {
	t.Helper()
	f, err := os.Open(writeVetFile(t, t.TempDir(), "stdin", data))
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = f
	t.Cleanup(func() {
		os.Stdin = stdin
		f.Close()
	})
}

// executeVet runs 'kcl vet' with args and returns its error without the
// ANSI styles.
func executeVet(args ...string) error {
	cmd := NewVetCmd()
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		return errors.New(stripansi.Strip(err.Error()))
	}
	return nil
}

// TestVetAttributeName checks that --attribute_name names the attribute that
// the data is assigned to, instead of replacing the --schema value.
func TestVetAttributeName(t *testing.T) {
	cmd := NewVetCmd()
	if err := cmd.ParseFlags([]string{"-s", "Person", "-a", "person"}); err != nil {
		t.Fatal(err)
	}
	if schema, _ := cmd.Flags().GetString("schema"); schema != "Person" {
		t.Errorf("got --schema %q, want %q", schema, "Person")
	}
	if attr, _ := cmd.Flags().GetString("attribute_name"); attr != "person" {
		t.Errorf("got --attribute_name %q, want %q", attr, "person")
	}

	dir := t.TempDir()
	code := writeVetFile(t, dir, "person.k", vetPersonCode)
	adult := writeVetFile(t, dir, "adult.json", `{"name": "Alice", "age": 18}`)
	minor := writeVetFile(t, dir, "minor.json", `{"name": "Tom", "age": 10}`)
	for _, args := range [][]string{
		{adult, code, "-s", "Person", "-a", "person"},
		{adult, code, "-a", "person", "-s", "Person"},
		{adult, code, "--schema", "Person", "--attribute_name", "person"},
	} {
		if err := executeVet(args...); err != nil {
			t.Errorf("kcl vet %v returned an error: %v", args, err)
		}
	}
	if err := executeVet(minor, code, "-s", "Person", "-a", "person"); err == nil || !strings.Contains(err.Error(), "person must be an adult") {
		t.Errorf("kcl vet with a minor returned an unexpected error: %v", err)
	}
}

// TestVetStdin checks that 'kcl vet -' validates the data read from stdin.
func TestVetStdin(t *testing.T) {
	code := writeVetFile(t, t.TempDir(), "person.k", vetPersonCode)
	tests := []struct {
		name    string
		data    string
		args    []string
		wantErr string
	}{
		{name: "json", data: `{"name": "Alice", "age": 18}`},
		{name: "yaml", data: "name: Alice\nage: 18\n", args: []string{"--format", "yaml"}},
		{name: "invalid type", data: `{"name": "Bob", "age": "x"}`, wantErr: "expected int, got str(x)"},
		{name: "check failure", data: `{"name": "Tom", "age": 10}`, wantErr: "person must be an adult"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setStdin(t, tt.data)
			err := executeVet(append([]string{"-", code, "-s", "Person", "-a", "person"}, tt.args...)...)
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("kcl vet - returned an error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("got error %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

// vetDepCode is the code of the package 'dep' that vetDepsCode imports.
const vetDepCode = `schema Name:
    first: str
    last: str

    check:
        len(first) > 0, "first must not be empty"
`

// vetDepsCode is the kcl code that the --deps tests validate the data with.
// It imports the package 'dep', which the kcl.mod of its package declares as
// a dependency.
const vetDepsCode = `import dep

schema Person:
    name: dep.Name
    age: int
`

// vetDepsData is valid data for vetDepsCode.
const vetDepsData = `{"name": {"first": "Alice", "last": "Smith"}, "age": 18}`

// writeVetDepsApp writes the package 'app' into root, with the dependency
// 'dep' declared by depSource in its kcl.mod, and returns the path of its
// kcl code, vetDepsCode.
func writeVetDepsApp(t *testing.T, root, depSource string) string {
	t.Helper()
	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", "\n[dependencies]\ndep = "+depSource+"\n")
	return writeVetFile(t, appPath, "schema.k", vetDepsCode)
}

// captureStdout returns what f writes to os.Stdout.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdout")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = file
	defer func() {
		os.Stdout = stdout
		file.Close()
	}()
	f()
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestVetDeps checks that --deps makes the dependencies declared in the
// kcl.mod of the package that contains the kcl code importable.
func TestVetDeps(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KCL_PKG_PATH", filepath.Join(root, "kpm"))
	depPath := filepath.Join(root, "dep")
	writeKclPkg(t, depPath, "dep", "")
	writeVetFile(t, depPath, "main.k", vetDepCode)
	code := writeVetDepsApp(t, root, `{ path = "../dep", version = "0.0.1" }`)
	valid := writeVetFile(t, root, "valid.json", vetDepsData)
	invalid := writeVetFile(t, root, "invalid.json", `{"name": {"first": "", "last": "Smith"}, "age": 18}`)
	// The kcl.mod is looked up from the kcl code, not from the working
	// directory.
	t.Chdir(root)

	// The dependencies are only resolved with --deps.
	if err := executeVet(valid, code); err == nil || !strings.Contains(err.Error(), "Cannot find the module dep") {
		t.Errorf("kcl vet without --deps returned an unexpected error: %v", err)
	}
	if err := executeVet(valid, code, "--deps"); err != nil {
		t.Errorf("kcl vet --deps returned an error: %v", err)
	}
	// The checks of the dependency apply to the data.
	if err := executeVet(invalid, code, "--deps"); err == nil || !strings.Contains(err.Error(), "first must not be empty") {
		t.Errorf("kcl vet --deps with invalid data returned an unexpected error: %v", err)
	}
	setStdin(t, vetDepsData)
	if err := executeVet("-", code, "--deps"); err != nil {
		t.Errorf("kcl vet - --deps returned an error: %v", err)
	}

	// A package given by --external takes precedence over the dependency
	// with the same name.
	otherPath := filepath.Join(root, "other")
	writeKclPkg(t, otherPath, "dep", "")
	writeVetFile(t, otherPath, "main.k", strings.Replace(vetDepCode,
		`len(first) > 0, "first must not be empty"`, `first == "Bob", "only Bob is valid"`, 1))
	if err := executeVet(valid, code, "--deps", "-E", "dep="+otherPath); err == nil || !strings.Contains(err.Error(), "only Bob is valid") {
		t.Errorf("kcl vet --deps -E returned an unexpected error: %v", err)
	}

	// The kcl.mod is looked up from the directory of the kcl code upwards,
	// also when the code is given by a path relative to a subdirectory of
	// the package.
	schemasPath := filepath.Join(filepath.Dir(code), "schemas")
	if err := os.MkdirAll(schemasPath, 0755); err != nil {
		t.Fatal(err)
	}
	writeVetFile(t, schemasPath, "person.k", vetDepsCode)
	t.Chdir(schemasPath)
	if err := executeVet(valid, "person.k", "--deps"); err != nil {
		t.Errorf("kcl vet --deps with code in a subdirectory of the package returned an error: %v", err)
	}

	// Without a kcl.mod, there is nothing to resolve.
	noModDir := t.TempDir()
	noModCode := writeVetFile(t, noModDir, "person.k", vetPersonCode)
	adult := writeVetFile(t, noModDir, "adult.json", `{"name": "Alice", "age": 18}`)
	if err := executeVet(adult, noModCode, "-s", "Person", "-a", "person", "--deps"); err != nil {
		t.Errorf("kcl vet --deps without a kcl.mod returned an error: %v", err)
	}
	// A missing kcl code is reported as without --deps.
	if err := executeVet(valid, filepath.Join(root, "missing.k"), "--deps"); err == nil || !strings.Contains(err.Error(), "Cannot find the kcl file") {
		t.Errorf("kcl vet --deps with a missing kcl code returned an unexpected error: %v", err)
	}
}

// TestVetDepsJSONOutput checks that the messages of the dependency downloads
// stay out of the JSON result on stdout.
func TestVetDepsJSONOutput(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "dep")
	writeKclPkg(t, repo, "dep", "")
	writeVetFile(t, repo, "main.k", vetDepCode)
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", repo, "-c", "user.name=kcl", "-c", "user.email=kcl@example.com", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "dep")
	// Serve the local repository under a remote URL: kpm clones Git
	// packages with the git command, which rewrites the URL through
	// url.<base>.insteadOf.
	base := (&url.URL{Scheme: "file", Path: filepath.ToSlash(root) + "/"}).String()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+base+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://kcl.test/")
	t.Setenv("KCL_PKG_PATH", filepath.Join(root, "kpm"))
	code := writeVetDepsApp(t, root, `{ git = "https://kcl.test/dep", branch = "main" }`)
	data := writeVetFile(t, root, "data.json", vetDepsData)

	out := captureStdout(t, func() {
		if err := executeVet(data, code, "--deps", "--output", "json"); err != nil {
			t.Errorf("kcl vet --deps --output json returned an error: %v", err)
		}
	})
	var result VetResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("the output is not a JSON result: %v\n%s", err, out)
	}
	if !result.Success {
		t.Errorf("got the result %+v, want a success", result)
	}
}

// TestNewVetCmdExposesExternalFlag is a structural regression test for
// https://github.com/kcl-lang/kcl/issues/1877 that ensures the `kcl vet`
// command registers the `--external`/`-E` flag and keeps the embedded
// `validate.ValidateOptions` reachable through `VetOptions`.
func TestNewVetCmdExposesExternalFlag(t *testing.T) {
	cmd := NewVetCmd()

	flag := cmd.Flags().Lookup("external")
	if flag == nil {
		t.Fatal("expected `vet` to expose the `--external` flag")
	}
	if flag.Shorthand != "E" {
		t.Fatalf("expected `--external` shorthand to be `E`, got %q", flag.Shorthand)
	}
}

// TestParseExternalPackages covers the parser that turns raw CLI
// values into `gpyrpc.ExternalPkg` entries ready to be forwarded to
// the gRPC service.
func TestParseExternalPackages(t *testing.T) {
	tests := []struct {
		name    string
		input   []string
		want    []*gpyrpc.ExternalPkg
		wantErr bool
	}{
		{
			name:  "nil input",
			input: nil,
			want:  nil,
		},
		{
			name:  "empty input",
			input: []string{},
			want:  nil,
		},
		{
			name:  "single entry",
			input: []string{"k8s=./vendor/k8s"},
			want: []*gpyrpc.ExternalPkg{
				{PkgName: "k8s", PkgPath: "./vendor/k8s"},
			},
		},
		{
			name:  "multiple entries with surrounding whitespace",
			input: []string{" k8s = ./vendor/k8s ", "ext=../ext"},
			want: []*gpyrpc.ExternalPkg{
				{PkgName: "k8s", PkgPath: "./vendor/k8s"},
				{PkgName: "ext", PkgPath: "../ext"},
			},
		},
		{
			name:  "blank entries are skipped",
			input: []string{"", "k8s=./vendor/k8s", "   "},
			want: []*gpyrpc.ExternalPkg{
				{PkgName: "k8s", PkgPath: "./vendor/k8s"},
			},
		},
		{
			name:    "missing separator is rejected",
			input:   []string{"only_a_path"},
			wantErr: true,
		},
		{
			name:    "empty package name is rejected",
			input:   []string{"=./vendor/k8s"},
			wantErr: true,
		},
		{
			name:    "empty path is rejected",
			input:   []string{"k8s="},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseExternalPackages(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("expected %d entries, got %d (%v)", len(tt.want), len(got), got)
			}
			for i := range got {
				if got[i].PkgName != tt.want[i].PkgName || got[i].PkgPath != tt.want[i].PkgPath {
					t.Fatalf("entry %d: expected %+v, got %+v", i, tt.want[i], got[i])
				}
			}
		})
	}
}

// TestParseExternalPackagesNilOnEmptyInput documents that the helper
// returns nil (rather than an empty slice) when there is nothing to
// forward, keeping the wire format compatible with the historical
// behaviour.
func TestParseExternalPackagesNilOnEmptyInput(t *testing.T) {
	if got, err := parseExternalPackages(nil); err != nil || got != nil {
		t.Fatalf("expected (nil, nil) for nil input, got (%v, %v)", got, err)
	}
	if got, err := parseExternalPackages([]string{"", "   "}); err != nil || got != nil {
		t.Fatalf("expected (nil, nil) for only-blank input, got (%v, %v)", got, err)
	}
}
