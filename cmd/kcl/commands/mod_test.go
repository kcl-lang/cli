package cmd

import (
	"bytes"
	"fmt"
	"io"
	gohttp "net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"kcl-lang.io/kpm/pkg/client"
	pkg "kcl-lang.io/kpm/pkg/package"
)

func TestModCmdWithSkipTlsVerify(t *testing.T) {
	var buf bytes.Buffer

	mux := gohttp.NewServeMux()
	mux.HandleFunc("/", func(w gohttp.ResponseWriter, r *gohttp.Request) {
		buf.WriteString("Called Success\n")
		fmt.Fprintln(w, "Hello, client")
	})

	mux.HandleFunc("/subpath/tags/list", func(w gohttp.ResponseWriter, r *gohttp.Request) {
		buf.WriteString("Called Success\n")
		fmt.Fprintln(w, "Hello, client")
	})

	mux.HandleFunc("/subpath", func(w gohttp.ResponseWriter, r *gohttp.Request) {
		fmt.Fprintln(w, "Hello from subpath")
	})

	ts := httptest.NewTLSServer(mux)
	defer ts.Close()

	fmt.Printf("ts.URL: %v\n", ts.URL)
	turl, err := url.Parse(ts.URL)
	assert.Equal(t, err, nil)
	turl.Scheme = "oci"
	turl.Path = filepath.Join(turl.Path, "subpath")
	fmt.Printf("turl.String(): %v\n", turl.String())

	kpmcli, err := client.NewKpmClient()
	assert.Equal(t, err, nil)

	originalDir, err := os.Getwd()
	assert.NoError(t, err)
	testRootDir := filepath.Join(originalDir, "test_data")

	runTest := func(testDir string, testFunc func(), beforeTestFuncs []func()) {
		if testDir != "" {
			err = os.Chdir(filepath.Join(testRootDir, testDir))
			assert.NoError(t, err)
		}

		for _, beforeTestFunc := range beforeTestFuncs {
			beforeTestFunc()
		}

		testFunc()
		assert.Equal(t, buf.String(), "Called Success\n")
		buf.Reset()
		defer func() {
			err := os.Chdir(originalDir)
			assert.NoError(t, err)
		}()
	}

	genKclModWithDep := func(depUrl string) {
		fmt.Println("Executing extra function for test_mod_graph")
		kclModContent := fmt.Sprintf(`[package]
name = "test_mod"
edition = "v0.10.0"
version = "0.0.1"

[dependencies]
dep1 = { oci = "%s"}
	`, depUrl)
		err := os.WriteFile("kcl.mod", []byte(kclModContent), 0644)
		assert.NoError(t, err)
	}

	runTest("", func() {
		fmt.Println("test_mod_pull")
		cmd := NewModPullCmd(kpmcli)
		cmd.SetArgs([]string{turl.String(), "--insecure-skip-tls-verify"})
		_ = cmd.Execute()
	}, []func(){})

	runTest("test_mod_push", func() {
		fmt.Println("test_mod_push")
		cmd := NewModPushCmd(kpmcli)
		cmd.SetArgs([]string{turl.String(), "--insecure-skip-tls-verify"})
		_ = cmd.Execute()
	}, []func(){})

	runTest("test_mod_add", func() {
		fmt.Println("test_mod_add")
		cmd := NewModAddCmd(kpmcli)
		cmd.SetArgs([]string{turl.String(), "--insecure-skip-tls-verify"})
		_ = cmd.Execute()
	}, []func(){})

	runTest("test_mod_graph", func() {
		fmt.Println("test_mod_graph")
		cmd := NewModGraphCmd(kpmcli)
		cmd.SetArgs([]string{"--insecure-skip-tls-verify"})
		_ = cmd.Execute()
	}, []func(){
		func() { genKclModWithDep(turl.String()) },
	})

	runTest("test_mod_metadata", func() {
		fmt.Println("test_mod_metadata")
		cmd := NewModMetadataCmd(kpmcli)
		cmd.SetArgs([]string{"--update", "--insecure-skip-tls-verify"})
		_ = cmd.Execute()
	}, []func(){
		func() { genKclModWithDep(turl.String()) },
	})

	runTest("test_mod_update", func() {
		fmt.Println("test_mod_update")
		cmd := NewModUpdateCmd(kpmcli)
		cmd.SetArgs([]string{"--insecure-skip-tls-verify"})
		_ = cmd.Execute()
	}, []func(){
		func() { genKclModWithDep(turl.String()) },
	})
}

func TestModAddDevDependency(t *testing.T) {
	root := t.TempDir()
	writeKclPkg(t, filepath.Join(root, "helper"), "helper", "")
	writeKclPkg(t, filepath.Join(root, "assertions"), "assertions", "")
	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", "")
	t.Chdir(appPath)

	kpmcli, err := client.NewKpmClient()
	assert.NoError(t, err)

	// With --dev, the dependency is added under [dev_dependencies].
	cmd := NewModAddCmd(kpmcli)
	cmd.SetArgs([]string{"../assertions", "--dev"})
	assert.NoError(t, cmd.Execute())

	// Without --dev, the dependency is still added under [dependencies].
	cmd = NewModAddCmd(kpmcli)
	cmd.SetArgs([]string{"../helper"})
	assert.NoError(t, cmd.Execute())

	kclPkg, err := pkg.LoadKclPkgWithOpts(
		pkg.WithPath(appPath),
		pkg.WithSettings(kpmcli.GetSettings()),
	)
	assert.NoError(t, err)
	// kcl.mod
	assert.Equal(t, []string{"helper"}, kclPkg.ModFile.Dependencies.Deps.Keys())
	assert.Equal(t, []string{"assertions"}, kclPkg.ModFile.DevDependencies.Deps.Keys())
	// kcl.mod.lock
	assert.Equal(t, []string{"helper"}, kclPkg.Dependencies.Deps.Keys())
	assert.Equal(t, []string{"assertions"}, kclPkg.DevDependencies.Deps.Keys())
}

func TestModAddNoSumCheck(t *testing.T) {
	root := t.TempDir()
	writeKclPkg(t, filepath.Join(root, "helper"), "helper", "")
	writeKclPkg(t, filepath.Join(root, "assertions"), "assertions", "")
	writeKclPkg(t, filepath.Join(root, "difflib"), "difflib", "")
	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", "")
	t.Chdir(appPath)
	lockPath := filepath.Join(appPath, "kcl.mod.lock")

	kpmcli, err := client.NewKpmClient()
	assert.NoError(t, err)

	// With --no_sum_check, kcl.mod.lock is not created.
	cmd := NewModAddCmd(kpmcli)
	cmd.SetArgs([]string{"../helper", "--no_sum_check"})
	assert.NoError(t, cmd.Execute())
	assert.NoFileExists(t, lockPath)
	modFile, err := pkg.LoadModFile(appPath)
	assert.NoError(t, err)
	assert.Equal(t, []string{"helper"}, modFile.Dependencies.Deps.Keys())

	// Without it, kcl.mod.lock is written as before.
	cmd = NewModAddCmd(kpmcli)
	cmd.SetArgs([]string{"../assertions"})
	assert.NoError(t, cmd.Execute())
	kclPkg, err := pkg.LoadKclPkgWithOpts(
		pkg.WithPath(appPath),
		pkg.WithSettings(kpmcli.GetSettings()),
	)
	assert.NoError(t, err)
	assert.ElementsMatch(t, []string{"helper", "assertions"}, kclPkg.ModFile.Dependencies.Deps.Keys())
	assert.ElementsMatch(t, []string{"helper", "assertions"}, kclPkg.Dependencies.Deps.Keys())
	lockFile, err := os.ReadFile(lockPath)
	assert.NoError(t, err)

	// With --no_sum_check, an existing kcl.mod.lock is not updated either.
	cmd = NewModAddCmd(kpmcli)
	cmd.SetArgs([]string{"../difflib", "--no_sum_check"})
	assert.NoError(t, cmd.Execute())
	gotLockFile, err := os.ReadFile(lockPath)
	assert.NoError(t, err)
	assert.Equal(t, string(lockFile), string(gotLockFile))
	modFile, err = pkg.LoadModFile(appPath)
	assert.NoError(t, err)
	assert.ElementsMatch(t, []string{"helper", "assertions", "difflib"}, modFile.Dependencies.Deps.Keys())
}

// writeKclPkg writes a KCL package named name into dir, with the given
// kcl.mod sections appended to its [package] section.
func writeKclPkg(t *testing.T, dir, name, sections string) {
	t.Helper()
	assert.NoError(t, os.MkdirAll(dir, 0755))
	mod := fmt.Sprintf("[package]\nname = %q\nedition = \"v0.11.0\"\nversion = \"0.0.1\"\n%s", name, sections)
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "kcl.mod"), []byte(mod), 0644))
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "main.k"), []byte("a = 1\n"), 0644))
}

func TestModRemove(t *testing.T) {
	root := t.TempDir()
	// app depends on dep1, dep3 and helper. dep1 depends on dep2 and common,
	// and dep3 depends on common as well.
	writeKclPkg(t, filepath.Join(root, "dep2"), "dep2", "")
	writeKclPkg(t, filepath.Join(root, "common"), "common", "")
	writeKclPkg(t, filepath.Join(root, "helper"), "helper", "")
	writeKclPkg(t, filepath.Join(root, "dep1"), "dep1", `
[dependencies]
dep2 = { path = "../dep2", version = "0.0.1" }
common = { path = "../common", version = "0.0.1" }
`)
	writeKclPkg(t, filepath.Join(root, "dep3"), "dep3", `
[dependencies]
common = { path = "../common", version = "0.0.1" }
`)
	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", "")
	t.Chdir(appPath)

	kpmcli, err := client.NewKpmClient()
	assert.NoError(t, err)
	for _, dep := range []string{"../dep1", "../dep3", "../helper"} {
		cmd := NewModAddCmd(kpmcli)
		cmd.SetArgs([]string{dep})
		assert.NoError(t, cmd.Execute())
	}
	kclPkg := loadKclPkg(t, kpmcli, appPath)
	assert.ElementsMatch(t, []string{"common", "dep1", "dep2", "dep3", "helper"}, lockDepNames(kclPkg))

	// dep2 was only needed by dep1, so it leaves kcl.mod.lock with dep1.
	// common is still needed by dep3, so it stays.
	cmd := NewModRemoveCmd(kpmcli)
	cmd.SetArgs([]string{"dep1"})
	assert.NoError(t, cmd.Execute())

	kclPkg = loadKclPkg(t, kpmcli, appPath)
	assert.Equal(t, []string{"dep3", "helper"}, kclPkg.ModFile.Dependencies.Deps.Keys())
	assert.ElementsMatch(t, []string{"common", "dep3", "helper"}, lockDepNames(kclPkg))

	// Several dependencies are removed at once, and the lock is emptied with
	// the last of them.
	cmd = NewModRemoveCmd(kpmcli)
	cmd.SetArgs([]string{"dep3", "helper"})
	assert.NoError(t, cmd.Execute())

	kclPkg = loadKclPkg(t, kpmcli, appPath)
	assert.Empty(t, kclPkg.ModFile.Dependencies.Deps.Keys())
	assert.Empty(t, lockDepNames(kclPkg))
}

func TestModRemoveDevDependency(t *testing.T) {
	root := t.TempDir()
	writeKclPkg(t, filepath.Join(root, "helper"), "helper", "")
	writeKclPkg(t, filepath.Join(root, "difflib"), "difflib", "")
	writeKclPkg(t, filepath.Join(root, "assertions"), "assertions", `
[dependencies]
difflib = { path = "../difflib", version = "0.0.1" }
`)
	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", `
[dependencies]
helper = { path = "../helper", version = "0.0.1" }

[dev_dependencies]
assertions = { path = "../assertions", version = "0.0.1" }
`)
	t.Chdir(appPath)

	kpmcli, err := client.NewKpmClient()
	assert.NoError(t, err)
	// Write kcl.mod.lock.
	updateCmd := NewModUpdateCmd(kpmcli)
	updateCmd.SetArgs([]string{})
	assert.NoError(t, updateCmd.Execute())
	kclPkg := loadKclPkg(t, kpmcli, appPath)
	assert.ElementsMatch(t, []string{"assertions", "difflib", "helper"}, lockDepNames(kclPkg))

	cmd := NewModRemoveCmd(kpmcli)
	cmd.SetArgs([]string{"assertions", "--dev"})
	assert.NoError(t, cmd.Execute())

	kclPkg = loadKclPkg(t, kpmcli, appPath)
	// kcl.mod
	assert.Equal(t, []string{"helper"}, kclPkg.ModFile.Dependencies.Deps.Keys())
	assert.Empty(t, kclPkg.ModFile.DevDependencies.Deps.Keys())
	// kcl.mod.lock: difflib was only needed by assertions.
	assert.Equal(t, []string{"helper"}, lockDepNames(kclPkg))
}

func TestModRemoveIndirectlyNeededDependency(t *testing.T) {
	root := t.TempDir()
	writeKclPkg(t, filepath.Join(root, "common"), "common", "")
	writeKclPkg(t, filepath.Join(root, "dep3"), "dep3", `
[dependencies]
common = { path = "../common", version = "0.0.1" }
`)

	t.Run("dependency", func(t *testing.T) {
		appPath := filepath.Join(root, "app")
		writeKclPkg(t, appPath, "app", `
[dependencies]
common = { path = "../common", version = "0.0.1" }
dep3 = { path = "../dep3", version = "0.0.1" }
`)
		// The checksum stands for the one of a package from an OCI registry,
		// which could not be computed again without the registry.
		lock := `[dependencies]
  [dependencies.common]
    name = "common"
    full_name = "common_0.0.1"
    version = "0.0.1"
    sum = "c2hhMjU2"
  [dependencies.dep3]
    name = "dep3"
    full_name = "dep3_0.0.1"
    version = "0.0.1"
`
		assert.NoError(t, os.WriteFile(filepath.Join(appPath, "kcl.mod.lock"), []byte(lock), 0644))
		t.Chdir(appPath)

		kpmcli, err := client.NewKpmClient()
		assert.NoError(t, err)
		cmd := NewModRemoveCmd(kpmcli)
		cmd.SetArgs([]string{"common"})
		assert.NoError(t, cmd.Execute())

		// dep3 still needs common, so its entry stays in kcl.mod.lock as it was.
		kclPkg := loadKclPkg(t, kpmcli, appPath)
		assert.Equal(t, []string{"dep3"}, kclPkg.ModFile.Dependencies.Deps.Keys())
		assert.ElementsMatch(t, []string{"common", "dep3"}, lockDepNames(kclPkg))
		common, ok := kclPkg.Dependencies.Deps.Get("common")
		assert.True(t, ok)
		assert.Equal(t, "c2hhMjU2", common.Sum)
	})

	t.Run("dev dependency", func(t *testing.T) {
		appPath := filepath.Join(root, "dev_app")
		writeKclPkg(t, appPath, "dev_app", `
[dependencies]
dep3 = { path = "../dep3", version = "0.0.1" }

[dev_dependencies]
common = { path = "../common", version = "0.0.1" }
`)
		t.Chdir(appPath)

		kpmcli, err := client.NewKpmClient()
		assert.NoError(t, err)
		// Write kcl.mod.lock.
		updateCmd := NewModUpdateCmd(kpmcli)
		updateCmd.SetArgs([]string{})
		assert.NoError(t, updateCmd.Execute())
		kclPkg := loadKclPkg(t, kpmcli, appPath)
		assert.ElementsMatch(t, []string{"common", "dep3"}, kclPkg.Dependencies.Deps.Keys())
		assert.Equal(t, []string{"common"}, kclPkg.DevDependencies.Deps.Keys())

		cmd := NewModRemoveCmd(kpmcli)
		cmd.SetArgs([]string{"common", "--dev"})
		assert.NoError(t, cmd.Execute())

		// dep3 still needs common, but common is no longer a dev dependency.
		kclPkg = loadKclPkg(t, kpmcli, appPath)
		assert.Empty(t, kclPkg.ModFile.DevDependencies.Deps.Keys())
		assert.ElementsMatch(t, []string{"common", "dep3"}, kclPkg.Dependencies.Deps.Keys())
		assert.Empty(t, kclPkg.DevDependencies.Deps.Keys())
	})
}

func TestModRemoveInvalidDependency(t *testing.T) {
	root := t.TempDir()
	writeKclPkg(t, filepath.Join(root, "helper"), "helper", "")
	writeKclPkg(t, filepath.Join(root, "assertions"), "assertions", "")
	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", `
[dependencies]
helper = { path = "../helper", version = "0.0.1" }

[dev_dependencies]
assertions = { path = "../assertions", version = "0.0.1" }
`)
	t.Chdir(appPath)

	kpmcli, err := client.NewKpmClient()
	assert.NoError(t, err)
	// Write kcl.mod.lock.
	updateCmd := NewModUpdateCmd(kpmcli)
	updateCmd.SetArgs([]string{})
	assert.NoError(t, updateCmd.Execute())
	modFile, err := os.ReadFile("kcl.mod")
	assert.NoError(t, err)
	lockFile, err := os.ReadFile("kcl.mod.lock")
	assert.NoError(t, err)

	testCases := []struct {
		name string
		args []string
		err  string
	}{
		{
			name: "no dependency",
			args: []string{},
			err:  "requires at least 1 arg(s), only received 0",
		},
		{
			name: "unknown dependency",
			args: []string{"unknown"},
			err:  "dependency 'unknown' not found in [dependencies] of kcl.mod",
		},
		{
			name: "unknown dev dependency",
			args: []string{"unknown", "--dev"},
			err:  "dependency 'unknown' not found in [dev_dependencies] of kcl.mod",
		},
		{
			name: "dev dependency without --dev",
			args: []string{"assertions"},
			err:  "dependency 'assertions' is in [dev_dependencies] of kcl.mod, use '--dev' to remove it",
		},
		{
			name: "dependency with --dev",
			args: []string{"helper", "--dev"},
			err:  "dependency 'helper' is in [dependencies] of kcl.mod, remove it without '--dev'",
		},
		{
			// Nothing is removed when one of the dependencies is unknown.
			name: "known and unknown dependencies",
			args: []string{"helper", "unknown"},
			err:  "dependency 'unknown' not found in [dependencies] of kcl.mod",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := NewModRemoveCmd(kpmcli)
			cmd.SetArgs(tc.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			assert.EqualError(t, err, tc.err)

			gotModFile, err := os.ReadFile("kcl.mod")
			assert.NoError(t, err)
			assert.Equal(t, string(modFile), string(gotModFile))
			gotLockFile, err := os.ReadFile("kcl.mod.lock")
			assert.NoError(t, err)
			assert.Equal(t, string(lockFile), string(gotLockFile))
		})
	}
}

// loadKclPkg loads the KCL package in dir with its kcl.mod and kcl.mod.lock.
func loadKclPkg(t *testing.T, kpmcli *client.KpmClient, dir string) *pkg.KclPkg {
	t.Helper()
	kclPkg, err := pkg.LoadKclPkgWithOpts(
		pkg.WithPath(dir),
		pkg.WithSettings(kpmcli.GetSettings()),
	)
	assert.NoError(t, err)
	return kclPkg
}

// lockDepNames returns the names of the [dependencies] and the
// [dev_dependencies] of the kcl.mod.lock of kclPkg.
func lockDepNames(kclPkg *pkg.KclPkg) []string {
	return append(kclPkg.Dependencies.Deps.Keys(), kclPkg.DevDependencies.Deps.Keys()...)
}
