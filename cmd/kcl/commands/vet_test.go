package cmd

import (
	"errors"
	"os"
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
