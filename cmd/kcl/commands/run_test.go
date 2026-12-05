package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewRunCmd(t *testing.T) {
	cmd := NewRunCmd()

	if cmd.Use != "run" {
		t.Errorf("unexpected command use: %s", cmd.Use)
	}

	if cmd.Short != "Run KCL codes." {
		t.Errorf("unexpected command short description: %s", cmd.Short)
	}

	if cmd.Long != runDesc {
		t.Errorf("unexpected command long description: %s", cmd.Long)
	}

	if cmd.Example != runExample {
		t.Errorf("unexpected command example: %s", cmd.Example)
	}

	if cmd.SilenceUsage != true {
		t.Errorf("unexpected SilenceUsage value: %v", cmd.SilenceUsage)
	}

	runE := cmd.RunE
	if runE == nil {
		t.Fatal("RunE function is nil")
	}

	args := []string{"../../../examples/kubernetes.k"}
	err := runE(cmd, args)
	if err != nil {
		t.Errorf("RunE function returned an error: %v", err)
	}

	// Use a new command for every run: the options of a command keep the
	// entries of its previous runs.
	for _, args := range [][]string{{"error.k"}, {"./error.k"}} {
		runCmd := NewRunCmd()
		err = runCmd.RunE(runCmd, args)
		if err == nil || !strings.Contains(err.Error(), "Cannot find the kcl file") {
			t.Errorf("RunE function returned an unexpected error for %v: %v", args, err)
		}
	}
}

func TestRunCmdSourcemap(t *testing.T) {
	for _, flag := range []string{"--sourcemap", "-m"} {
		dir := t.TempDir()
		sourcemap := filepath.Join(dir, "kubernetes.yaml.map")
		cmd := NewRunCmd()
		cmd.SetArgs([]string{"../../../examples/kubernetes.k", "-o", filepath.Join(dir, "kubernetes.yaml"), flag, sourcemap})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("kcl run %s returned an error: %v", flag, err)
		}
		content, err := os.ReadFile(sourcemap)
		if err != nil {
			t.Fatalf("kcl run %s did not write the source map: %v", flag, err)
		}
		if !strings.Contains(string(content), `"version":3`) || !strings.Contains(string(content), "kubernetes.k") {
			t.Errorf("kcl run %s wrote an unexpected source map: %s", flag, content)
		}
	}

	// The source map only maps the YAML output.
	dir := t.TempDir()
	sourcemap := filepath.Join(dir, "kubernetes.json.map")
	cmd := NewRunCmd()
	cmd.SetArgs([]string{"../../../examples/kubernetes.k", "--format", "json", "--sourcemap", sourcemap})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "cannot specify a source map with the json output format") {
		t.Errorf("kcl run --format json --sourcemap returned an unexpected error: %v", err)
	}
	if _, err := os.Stat(sourcemap); !os.IsNotExist(err) {
		t.Errorf("kcl run --format json --sourcemap wrote a source map: %v", err)
	}
}
