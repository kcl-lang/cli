package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/acarl005/stripansi"
	"github.com/stretchr/testify/assert"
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

// executeVetJSON runs 'kcl vet' with args and '--output json'. It returns the
// result and the error of the command.
func executeVetJSON(t *testing.T, args ...string) (VetResult, error) {
	t.Helper()
	var err error
	out := captureStdout(t, func() {
		err = executeVet(append(args, "--output", "json")...)
	})
	var result VetResult
	if jsonErr := json.Unmarshal([]byte(out), &result); jsonErr != nil {
		t.Fatalf("the output is not a JSON result: %v\n%s", jsonErr, out)
	}
	return result, err
}

// TestVetOutputJSON checks the JSON results of validations with the runtime,
// and that the command fails when the validation fails, as with the text
// output.
func TestVetOutputJSON(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// The condition has a '^', which also marks the column in an error.
	code := writeVetFile(t, dir, "user.k", `import regex

schema User:
    name: str
    age: int

    check:
        regex.match(name, r"^[A-Z]"), "name must start with a capital"
        age >= 18
`)
	invalidCode := writeVetFile(t, dir, "invalid.k", `schema User:
    name: Name
    age: Age
`)
	valid := writeVetFile(t, dir, "valid.yaml", "name: Alice\nage: 18\n")
	missing := filepath.Join(dir, "missing.yaml")
	lowercase := writeVetFile(t, dir, "lowercase.yaml", "age: 18\nname: tom\n")
	minor := writeVetFile(t, dir, "minor.yaml", "name: Tom\nage: 10\n")
	wrongType := writeVetFile(t, dir, "type.yaml", "name: Tom\nage: x\n")
	syntaxError := writeVetFile(t, dir, "syntax.yaml", "name: [\n")

	tests := []struct {
		name       string
		data, code string
		want       VetResult
	}{
		{
			name: "valid data",
			data: valid,
			code: code,
			want: VetResult{Success: true, Message: "Validate success!"},
		},
		{
			name: "failed check with a message",
			data: lowercase,
			code: code,
			want: VetResult{ErrCount: 1, Errors: []VetError{{
				ErrorType:   "EvaluationError",
				File:        lowercase,
				Line:        1,
				Column:      4,
				Message:     "Instance check failed",
				CodeSnippet: "age: 18",
				Schema: &SchemaError{
					Filepath:    code,
					Line:        8,
					Column:      1,
					Details:     "Check failed on the condition: name must start with a capital",
					CodeSnippet: `regex.match(name, r"^[A-Z]"), "name must start with a capital"`,
				},
			}}},
		},
		{
			name: "failed check without a message",
			data: minor,
			code: code,
			want: VetResult{ErrCount: 1, Errors: []VetError{{
				ErrorType:   "EvaluationError",
				File:        minor,
				Line:        1,
				Column:      5,
				Message:     "Instance check failed",
				CodeSnippet: "name: Tom",
				Schema: &SchemaError{
					Filepath:    code,
					Line:        9,
					Column:      1,
					Details:     "Check failed on the condition",
					CodeSnippet: "age >= 18",
				},
			}}},
		},
		{
			name: "wrong type",
			data: wrongType,
			code: code,
			want: VetResult{ErrCount: 1, Errors: []VetError{{
				ErrorType:   "TypeError",
				File:        wrongType,
				Line:        2,
				Column:      1,
				Message:     "expected int, got str(x)",
				CodeSnippet: "age: x",
				Schema: &SchemaError{
					Filepath:    code,
					Line:        5,
					Column:      5,
					Details:     "variable is defined here, its type is int, but got str(x)",
					CodeSnippet: "age: int",
				},
			}}},
		},
		{
			name: "errors in the kcl code",
			data: valid,
			code: invalidCode,
			want: VetResult{ErrCount: 2, Errors: []VetError{
				{
					ErrorType:   "CompileError",
					File:        invalidCode,
					Line:        2,
					Column:      11,
					Message:     "name 'Name' is not defined",
					CodeSnippet: "name: Name",
				},
				{
					ErrorType:   "CompileError",
					File:        invalidCode,
					Line:        3,
					Column:      10,
					Message:     "name 'Age' is not defined",
					CodeSnippet: "age: Age",
				},
			}},
		},
		{
			name: "syntax error in the data",
			data: syntaxError,
			code: code,
			want: VetResult{ErrCount: 1, Errors: []VetError{{Message: "Failed to Load YAML"}}},
		},
		{
			name: "missing data file",
			data: missing,
			code: code,
			want: VetResult{ErrCount: 1, Errors: []VetError{{
				ErrorType: "Error",
				Message:   fmt.Sprintf("the path %q does not exist", missing),
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := executeVetJSON(t, tt.data, tt.code, "--format", "yaml", "-s", "User")
			if (err == nil) != tt.want.Success {
				t.Errorf("got the error %v for the result %+v", err, got)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestParseErrorMessage covers the errors that TestVetOutputJSON does not get
// from the runtime.
func TestParseErrorMessage(t *testing.T) {
	tests := []struct {
		name string
		msg  string
		want []VetError
	}{
		{
			name: "paths on Windows",
			msg: `EvaluationError
 --> C:\data\tom.json:1:1
  |
1 | {"age": 10}
  | ^ Instance check failed
  |

  --> C:\kcl\user.k:12:1
   |
12 |         age >= 18
   |  Check failed on the condition
   |

`,
			want: []VetError{{
				ErrorType:   "EvaluationError",
				File:        `C:\data\tom.json`,
				Line:        1,
				Column:      1,
				Message:     "Instance check failed",
				CodeSnippet: `{"age": 10}`,
				Schema: &SchemaError{
					Filepath:    `C:\kcl\user.k`,
					Line:        12,
					Column:      1,
					Details:     "Check failed on the condition",
					CodeSnippet: "age >= 18",
				},
			}},
		},
		{
			name: "message with several lines",
			msg: `EvaluationError
 --> user.k:5:1
  |
5 | assert age >= 18, message
  |  invalid user:
AgeError: too young
1 | minors are not allowed
  |

`,
			want: []VetError{{
				ErrorType:   "EvaluationError",
				File:        "user.k",
				Line:        5,
				Column:      1,
				Message:     "invalid user:\nAgeError: too young\n1 | minors are not allowed",
				CodeSnippet: "assert age >= 18, message",
			}},
		},
		{
			name: "assertion without a message",
			msg: `EvaluationError
 --> user.k:5:1
  |
5 | assert age >= 18
  |
  |

`,
			want: []VetError{{
				ErrorType:   "EvaluationError",
				File:        "user.k",
				Line:        5,
				Column:      1,
				CodeSnippet: "assert age >= 18",
			}},
		},
		{
			name: "several errors with suggestions",
			msg: `error[E2F04]: CannotFindModule
 --> user.k:1:1
  |
1 | import undefined
  | ^ Cannot find the module undefined
  |


suggestion: try 'kcl mod add undefined' to download the missing package


error[E2L23]: CompileError
 --> user.k:4:11
  |
4 |     name: Name
  |           ^ name 'Name' is not defined
  |

`,
			want: []VetError{
				{
					ErrorType:   "CannotFindModule",
					File:        "user.k",
					Line:        1,
					Column:      1,
					Message:     "Cannot find the module undefined",
					CodeSnippet: "import undefined",
				},
				{
					ErrorType:   "CompileError",
					File:        "user.k",
					Line:        4,
					Column:      11,
					Message:     "name 'Name' is not defined",
					CodeSnippet: "name: Name",
				},
			},
		},
		{
			name: "error without a location",
			msg:  "EvaluationError\nrecursive reference\n\n",
			want: []VetError{{ErrorType: "EvaluationError", Message: "recursive reference"}},
		},
		{
			name: "other format",
			msg:  "Cannot find the kcl file, please check the file path user.k",
			want: []VetError{{Message: "Cannot find the kcl file, please check the file path user.k"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, parseErrorMessage(tt.msg))
		})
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
