package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTestCmdResolvesDevDependencies(t *testing.T) {
	root := t.TempDir()
	assertionsPath := filepath.Join(root, "assertions")
	writeKclPkg(t, assertionsPath, "assertions", "")
	equalCode := `equal = lambda actual: any, expected: any -> bool {
    actual == expected
}
`
	assert.NoError(t, os.WriteFile(filepath.Join(assertionsPath, "equal.k"), []byte(equalCode), 0644))

	appPath := filepath.Join(root, "app")
	writeKclPkg(t, appPath, "app", `
[dev_dependencies]
assertions = { path = "../assertions" }
`)
	testCode := `import assertions

test_a = lambda {
    assert assertions.equal(a, 1)
}
`
	assert.NoError(t, os.WriteFile(filepath.Join(appPath, "main_test.k"), []byte(testCode), 0644))
	t.Chdir(appPath)

	// The test file imports a package that is only declared under
	// [dev_dependencies], so it must be resolved for `kcl test`.
	cmd := NewTestCmd()
	cmd.SetArgs([]string{})
	assert.NoError(t, cmd.Execute())
}
