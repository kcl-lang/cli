package cmd

import (
	"bytes"
	"fmt"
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
