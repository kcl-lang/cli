// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"kcl-lang.io/cli/pkg/plugin"
)

// executePluginList runs 'kcl plugin list' with args under a root command
// that also has a 'run' command with the alias 'r' and a 'mod' command with a
// subcommand, and returns its output, error output and error.
func executePluginList(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	root := &cobra.Command{Use: "kcl", SilenceErrors: true, SilenceUsage: true}
	mod := &cobra.Command{Use: "mod"}
	mod.AddCommand(&cobra.Command{Use: "add", Run: func(*cobra.Command, []string) {}})
	root.AddCommand(
		&cobra.Command{Use: "run", Aliases: []string{"r"}, Run: func(*cobra.Command, []string) {}},
		mod,
		NewPluginCmd(plugin.NewDefaultPluginHandler([]string{"kcl"})),
	)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"plugin", "list"}, args...))
	err := root.Execute()
	return out.String(), errOut.String(), err
}

// writeTestPlugin writes a shell script at dir/name with the permission perm.
func writeTestPlugin(t *testing.T, dir, name string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPluginList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("plugins are executable by their permission bits on Unix only")
	}
	dir1, dir2 := t.TempDir(), t.TempDir()
	foo1 := writeTestPlugin(t, dir1, "kcl-foo", 0755)
	server := writeTestPlugin(t, dir1, "kcl-language-server", 0755)
	writeTestPlugin(t, dir1, "not-a-plugin", 0755)
	t.Setenv("PATH", dir1)

	stdout, stderr, err := executePluginList(t)
	if err != nil {
		t.Fatalf("kcl plugin list returned an error: %v", err)
	}
	if want := "The following compatible plugins are available:\n\n" + foo1 + "\n" + server + "\n"; stdout != want {
		t.Errorf("got stdout %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("got stderr %q, want none", stderr)
	}

	stdout, _, err = executePluginList(t, "--name-only")
	if err != nil {
		t.Fatalf("kcl plugin list --name-only returned an error: %v", err)
	}
	if want := "The following compatible plugins are available:\n\nkcl-foo\nkcl-language-server\n"; stdout != want {
		t.Errorf("got stdout %q, want %q", stdout, want)
	}

	// The plugins that are never run are listed with a warning each.
	foo2 := writeTestPlugin(t, dir2, "kcl-foo", 0755)
	bar := writeTestPlugin(t, dir2, "kcl-bar", 0644)
	run := writeTestPlugin(t, dir2, "kcl-run", 0755)
	alias := writeTestPlugin(t, dir2, "kcl-r", 0755)
	modFoo := writeTestPlugin(t, dir2, "kcl-mod-foo", 0755)
	help := writeTestPlugin(t, dir2, "kcl-help", 0755)
	t.Setenv("PATH", dir1+string(filepath.ListSeparator)+dir2)

	stdout, stderr, err = executePluginList(t)
	if err == nil || err.Error() != "6 plugin warnings were found" {
		t.Errorf("got error %v, want 6 plugin warnings", err)
	}
	wantStdout := "The following compatible plugins are available:\n\n" + strings.Join([]string{
		foo1, server, bar, foo2, help, modFoo, alias, run,
	}, "\n") + "\n"
	if stdout != wantStdout {
		t.Errorf("got stdout %q, want %q", stdout, wantStdout)
	}
	wantStderr := strings.Join([]string{
		"  - warning: " + bar + " identified as a plugin, but it is not executable",
		"  - warning: " + foo2 + " is overshadowed by a similarly named plugin: " + foo1,
		"  - warning: " + help + ` is overshadowed by the existing command: "kcl help"`,
		"  - warning: " + modFoo + ` is overshadowed by the existing command: "kcl mod"`,
		"  - warning: " + alias + ` is overshadowed by the existing command: "kcl run"`,
		"  - warning: " + run + ` is overshadowed by the existing command: "kcl run"`,
	}, "\n") + "\n"
	if stderr != wantStderr {
		t.Errorf("got stderr %q, want %q", stderr, wantStderr)
	}

	// A plugin that is never run for two reasons has a warning for each.
	dir3, dir4 := t.TempDir(), t.TempDir()
	run3 := writeTestPlugin(t, dir3, "kcl-run", 0755)
	run4 := writeTestPlugin(t, dir4, "kcl-run", 0755)
	t.Setenv("PATH", dir3+string(filepath.ListSeparator)+dir4)

	_, stderr, err = executePluginList(t)
	if err == nil || err.Error() != "3 plugin warnings were found" {
		t.Errorf("got error %v, want 3 plugin warnings", err)
	}
	wantStderr = strings.Join([]string{
		"  - warning: " + run3 + ` is overshadowed by the existing command: "kcl run"`,
		"  - warning: " + run4 + " is overshadowed by a similarly named plugin: " + run3,
		"  - warning: " + run4 + ` is overshadowed by the existing command: "kcl run"`,
	}, "\n") + "\n"
	if stderr != wantStderr {
		t.Errorf("got stderr %q, want %q", stderr, wantStderr)
	}

	t.Setenv("PATH", dir3)
	if _, _, err = executePluginList(t); err == nil || err.Error() != "one plugin warning was found" {
		t.Errorf("got error %v, want one plugin warning", err)
	}
}

func TestPluginListNoPlugins(t *testing.T) {
	t.Setenv("PATH", t.TempDir()+string(filepath.ListSeparator)+filepath.Join(t.TempDir(), "missing"))

	stdout, stderr, err := executePluginList(t)
	if err == nil || err.Error() != "unable to find any kcl plugins in your PATH" {
		t.Errorf("got error %v, want no plugins found", err)
	}
	if stdout != "" || stderr != "" {
		t.Errorf("got stdout %q and stderr %q, want none", stdout, stderr)
	}

	if _, _, err := executePluginList(t, "foo"); err == nil || !strings.Contains(err.Error(), `unknown command "foo"`) {
		t.Errorf("kcl plugin list foo returned an unexpected error: %v", err)
	}
}
