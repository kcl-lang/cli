// Copyright The KCL Authors. All rights reserved.

package plugin

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// writePlugin writes a shell script at dir/name with the permission perm.
func writePlugin(t *testing.T, dir, name string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), perm); err != nil {
		t.Fatal(err)
	}
	// os.WriteFile applies the umask.
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("plugins are executable by their permission bits on Unix only")
	}
}

func TestListPlugins(t *testing.T) {
	skipOnWindows(t)
	root := t.TempDir()
	dir1, dir2 := filepath.Join(root, "dir1"), filepath.Join(root, "dir2")
	for _, dir := range []string{dir1, dir2, filepath.Join(dir1, "kcl-dir")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	writePlugin(t, dir1, "kcl-foo", 0755)
	writePlugin(t, dir1, "kcl-bar", 0644)
	writePlugin(t, dir1, "kcl", 0755)
	writePlugin(t, dir1, "kclfoo", 0755)
	writePlugin(t, dir1, "other-foo", 0755)
	writePlugin(t, dir2, "kcl-foo", 0755)
	writePlugin(t, dir2, "kcl-baz-qux", 0755)
	// A link to a directory is not a plugin, a broken link is listed.
	if err := os.Symlink(dir2, filepath.Join(dir1, "kcl-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"), filepath.Join(dir2, "kcl-broken")); err != nil {
		t.Fatal(err)
	}
	// dir2 is searched once although PATH also names it by a link and with
	// a trailing separator, and a missing directory is skipped silently.
	link2 := filepath.Join(root, "link2")
	if err := os.Symlink(dir2, link2); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", strings.Join([]string{
		dir1, filepath.Join(root, "missing"), dir2, link2, dir2 + string(filepath.Separator), dir1,
	}, string(filepath.ListSeparator)))

	plugins, errs := NewDefaultPluginHandler([]string{"kcl"}).ListPlugins()
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	want := []string{
		filepath.Join(dir1, "kcl-bar"),
		filepath.Join(dir1, "kcl-foo"),
		filepath.Join(dir2, "kcl-baz-qux"),
		filepath.Join(dir2, "kcl-broken"),
		filepath.Join(dir2, "kcl-foo"),
	}
	if !reflect.DeepEqual(plugins, want) {
		t.Errorf("got plugins %v, want %v", plugins, want)
	}
}

func TestListPluginsInCurrentDirectory(t *testing.T) {
	skipOnWindows(t)
	dir := t.TempDir()
	writePlugin(t, dir, "kcl-foo", 0755)
	t.Chdir(dir)
	// An empty entry of PATH stands for the current directory, the same as
	// for exec.LookPath.
	t.Setenv("PATH", string(filepath.ListSeparator)+filepath.Join(dir, "missing"))

	handler := NewDefaultPluginHandler([]string{"kcl"})
	plugins, errs := handler.ListPlugins()
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if want := []string{"kcl-foo"}; !reflect.DeepEqual(plugins, want) {
		t.Fatalf("got plugins %v, want %v", plugins, want)
	}
	if err := handler.VerifyPlugin(plugins[0]); err != nil {
		t.Errorf("unexpected warning: %v", err)
	}
}

func TestListPluginsUnreadableDirectory(t *testing.T) {
	skipOnWindows(t)
	dir := t.TempDir()
	notDir := writePlugin(t, dir, "file", 0644)
	writePlugin(t, dir, "kcl-foo", 0755)
	t.Setenv("PATH", notDir+string(filepath.ListSeparator)+dir)

	plugins, errs := NewDefaultPluginHandler([]string{"kcl"}).ListPlugins()
	if want := []string{filepath.Join(dir, "kcl-foo")}; !reflect.DeepEqual(plugins, want) {
		t.Errorf("got plugins %v, want %v", plugins, want)
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), `unable to read directory "`+notDir+`" from your PATH`) {
		t.Errorf("got errors %v, want one for %s", errs, notDir)
	}
}

func TestPluginName(t *testing.T) {
	handler := NewDefaultPluginHandler([]string{"kcl"})
	tests := map[string]string{
		"kcl-foo":                              "foo",
		"kcl-language-server":                  "language-server",
		"kcl-foo_bar":                          "foo_bar",
		filepath.Join("path", "to", "kcl-foo"): "foo",
	}
	// exec.LookPath only appends the executable extension on Windows.
	if runtime.GOOS == "windows" {
		tests["kcl-foo.exe"] = "foo"
	} else {
		tests["kcl-foo.exe"] = "foo.exe"
	}
	for path, want := range tests {
		if got := handler.PluginName(path); got != want {
			t.Errorf("PluginName(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestHasExecutableExt(t *testing.T) {
	tests := []struct {
		pathExt string
		ext     string
		want    bool
	}{
		{pathExt: "", ext: ".exe", want: true},
		{pathExt: "", ext: ".CMD", want: true},
		{pathExt: "", ext: ".ps1", want: false},
		{pathExt: "", ext: "", want: false},
		{pathExt: ".COM;.EXE;.PS1", ext: ".ps1", want: true},
		{pathExt: ".COM;.EXE;.PS1", ext: ".bat", want: false},
		{pathExt: "EXE;;", ext: ".exe", want: true},
		{pathExt: "EXE;;", ext: "", want: false},
	}
	for _, tt := range tests {
		t.Setenv("PATHEXT", tt.pathExt)
		if got := hasExecutableExt(tt.ext); got != tt.want {
			t.Errorf("hasExecutableExt(%q) with PATHEXT=%q = %v, want %v", tt.ext, tt.pathExt, got, tt.want)
		}
	}
}

func TestVerifyPlugin(t *testing.T) {
	skipOnWindows(t)
	root := t.TempDir()
	dir1, dir2 := filepath.Join(root, "dir1"), filepath.Join(root, "dir2")
	for _, dir := range []string{dir1, dir2} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	foo1 := writePlugin(t, dir1, "kcl-foo", 0755)
	foo2 := writePlugin(t, dir2, "kcl-foo", 0755)
	// exec.LookPath skips a file that is not executable, so the plugin
	// with the same name in a later directory is the one that runs.
	bar1 := writePlugin(t, dir1, "kcl-bar", 0644)
	bar2 := writePlugin(t, dir2, "kcl-bar", 0755)
	only := writePlugin(t, dir2, "kcl-only", 0644)
	broken := filepath.Join(dir2, "kcl-broken")
	if err := os.Symlink(filepath.Join(root, "missing"), broken); err != nil {
		t.Fatal(err)
	}
	// A link to a plugin is the plugin that it links to.
	if err := os.Symlink(foo1, filepath.Join(dir2, "kcl-link")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir1+string(filepath.ListSeparator)+dir2)

	handler := NewDefaultPluginHandler([]string{"kcl"})
	tests := []struct {
		path string
		want string
	}{
		{path: foo1},
		{path: foo2, want: foo2 + " is overshadowed by a similarly named plugin: " + foo1},
		{path: bar1, want: bar1 + " identified as a plugin, but it is not executable"},
		{path: bar2},
		{path: only, want: only + " identified as a plugin, but it is not executable"},
		{path: broken, want: "unable to identify " + broken + " as an executable file: no such file or directory"},
		{path: filepath.Join(dir2, "kcl-link")},
	}
	for _, tt := range tests {
		err := handler.VerifyPlugin(tt.path)
		if tt.want == "" {
			if err != nil {
				t.Errorf("VerifyPlugin(%s) returned an unexpected warning: %v", tt.path, err)
			}
			continue
		}
		if err == nil || err.Error() != tt.want {
			t.Errorf("VerifyPlugin(%s) = %v, want %s", tt.path, err, tt.want)
		}
	}
}
