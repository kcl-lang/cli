package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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

// coverageLibCode is a lambda with three branches. coverageTestCode runs two
// of them, so line 6 of lib.k is the only line of the package left out.
const (
	coverageLibCode = `grade = lambda score: int -> str {
    result = "C"
    if score >= 90:
        result = "A"
    elif score >= 50:
        result = "B"
    result
}
`
	coverageTestCode = `test_grade_a = lambda {
    assert grade(95) == "A"
}

test_grade_c = lambda {
    assert grade(10) == "C"
}
`
)

// writeCoverageTestPkg writes a KCL package with main.k and lib.k into dir,
// and lib_test.k with testCode unless it is empty. It returns dir.
func writeCoverageTestPkg(t *testing.T, dir, testCode string) string {
	t.Helper()
	writeKclPkg(t, dir, "app", "")
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "lib.k"), []byte(coverageLibCode), 0644))
	if testCode != "" {
		assert.NoError(t, os.WriteFile(filepath.Join(dir, "lib_test.k"), []byte(testCode), 0644))
	}
	return dir
}

// executeTestCmd runs 'kcl test' with args and returns its stdout and error.
func executeTestCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var err error
	out := captureStdout(t, func() {
		cmd := NewTestCmd()
		cmd.SetArgs(args)
		err = cmd.Execute()
	})
	return out, err
}

func TestTestCmdCoverage(t *testing.T) {
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), coverageTestCode))

	out, err := executeTestCmd(t)
	assert.NoError(t, err)
	assert.NotContains(t, out, "Coverage")

	out, err = executeTestCmd(t, "--coverage")
	assert.NoError(t, err)
	assert.Contains(t, out, "PASS: 2/2\nCoverage: 91.7% (11/12) lines\n")
	assert.Contains(t, out, "lib.k: 6/7 (85.7%)\n")
	assert.Contains(t, out, "lib_test.k: 4/4 (100.0%)\n")
	assert.Contains(t, out, "main.k: 1/1 (100.0%)\n")
	// The main file that the test tool generates to call the cases is not
	// a file of the package.
	assert.NotContains(t, out, "_kcl_test_")
}

func TestTestCmdCoverageAllPackages(t *testing.T) {
	appPath := writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), coverageTestCode)
	subPath := filepath.Join(appPath, "sub")
	assert.NoError(t, os.MkdirAll(subPath, 0755))
	assert.NoError(t, os.WriteFile(filepath.Join(subPath, "sub.k"), []byte("b = 2\n"), 0644))
	assert.NoError(t, os.WriteFile(filepath.Join(subPath, "sub_test.k"), []byte("test_b = lambda {\n    assert b == 2\n}\n"), 0644))
	t.Chdir(appPath)

	// The coverage of the packages is reported together, without the main
	// file that the test tool generates in each of them.
	out, err := executeTestCmd(t, "./...", "--coverage")
	assert.NoError(t, err)
	assert.Contains(t, out, "PASS: 3/3\nCoverage: 93.3% (14/15) lines\n")
	assert.Contains(t, out, "sub.k: 1/1 (100.0%)\n")
	assert.Contains(t, out, "sub_test.k: 2/2 (100.0%)\n")
	assert.NotContains(t, out, "_kcl_test_")
}

func TestTestCmdCoverprofile(t *testing.T) {
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), coverageTestCode))
	profile := filepath.Join(t.TempDir(), "coverage.lcov")

	// --coverprofile implies --coverage.
	out, err := executeTestCmd(t, "--coverprofile", profile)
	assert.NoError(t, err)
	assert.Contains(t, out, "Coverage: 91.7% (11/12) lines\n")

	data, err := os.ReadFile(profile)
	assert.NoError(t, err)
	lcov := string(data)
	assert.Equal(t, 3, strings.Count(lcov, "TN:\nSF:"))
	assert.Equal(t, 3, strings.Count(lcov, "end_of_record\n"))
	assert.Contains(t, lcov, "lib.k\nDA:1,2\nDA:2,2\nDA:3,2\nDA:4,1\nDA:5,1\nDA:6,0\nDA:7,2\nLF:7\nLH:6\nend_of_record\n")
	assert.Contains(t, lcov, "lib_test.k\nDA:1,2\nDA:2,1\nDA:5,2\nDA:6,1\nLF:4\nLH:4\nend_of_record\n")
	assert.Contains(t, lcov, "main.k\nDA:1,2\nLF:1\nLH:1\nend_of_record\n")
	assert.NotContains(t, lcov, "_kcl_test_")
	// The records are sorted by the file path.
	assert.Less(t, strings.Index(lcov, "lib.k\n"), strings.Index(lcov, "lib_test.k\n"))
	assert.Less(t, strings.Index(lcov, "lib_test.k\n"), strings.Index(lcov, "main.k\n"))
}

func TestTestCmdCoverprofileFailingTest(t *testing.T) {
	// The failing case runs line 6 of lib.k.
	testCode := coverageTestCode + `
test_grade_b = lambda {
    assert grade(60) == "A"
}
`
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), testCode))
	profile := filepath.Join(t.TempDir(), "coverage.lcov")

	out, err := executeTestCmd(t, "--coverprofile", profile)
	assert.Error(t, err)
	assert.Contains(t, out, "FAIL: 1/3\nCoverage: 100.0% (14/14) lines\n")

	// The profile is written although a test failed.
	data, err := os.ReadFile(profile)
	assert.NoError(t, err)
	assert.Contains(t, string(data), "lib.k\nDA:1,3\nDA:2,3\nDA:3,3\nDA:4,1\nDA:5,2\nDA:6,1\nDA:7,3\nLF:7\nLH:7\nend_of_record\n")
}

func TestTestCmdCoverprofileNoTestFiles(t *testing.T) {
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), ""))
	profile := filepath.Join(t.TempDir(), "coverage.lcov")
	assert.NoError(t, os.WriteFile(profile, []byte("TN:\nSF:/stale.k\nend_of_record\n"), 0644))

	out, err := executeTestCmd(t, "--coverprofile", profile)
	assert.NoError(t, err)
	assert.Equal(t, "no test files\n", out)

	// The profile of an earlier run is replaced by an empty one.
	data, err := os.ReadFile(profile)
	assert.NoError(t, err)
	assert.Empty(t, string(data))
}

func TestTestCmdCoverprofileWriteError(t *testing.T) {
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), coverageTestCode))
	profile := filepath.Join(t.TempDir(), "missing", "coverage.lcov")

	out, err := executeTestCmd(t, "--coverprofile", profile)
	assert.ErrorContains(t, err, "failed to write the coverage profile")
	// The results are reported before the profile is written.
	assert.Contains(t, out, "PASS: 2/2\n")
}

// evalOnceCounterCode has a schema instance at the top level and a lambda that
// changes the instance it gets in place.
const evalOnceCounterCode = `schema Counter:
    n: int = 0

counter = Counter {}

bump = lambda c: Counter {
    c.n = c.n + 1
    c
}
`

// writeEvalOnceTestPkg writes a KCL package into dir, with evalOnceCounterCode
// in main.k and testCode in main_test.k. It returns dir.
func writeEvalOnceTestPkg(t *testing.T, dir, testCode string) string {
	t.Helper()
	writeKclPkg(t, dir, "app", "")
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "main.k"), []byte(evalOnceCounterCode), 0644))
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "main_test.k"), []byte(testCode), 0644))
	return dir
}

func TestTestCmdEvalOnce(t *testing.T) {
	// Both cases change the top-level counter in place.
	testCode := `test_first_bump = lambda {
    assert bump(counter).n == 1, "n is {}".format(counter.n)
}

test_second_bump = lambda {
    assert bump(counter).n == 1, "n is {}".format(counter.n)
}
`
	t.Chdir(writeEvalOnceTestPkg(t, filepath.Join(t.TempDir(), "app"), testCode))

	// The package is evaluated again for each case, so each case gets a
	// counter of its own.
	out, err := executeTestCmd(t)
	assert.NoError(t, err)
	assert.Contains(t, out, "PASS: 2/2\n")

	// The package is evaluated once, so the second case sees the counter
	// that the first case changed.
	out, err = executeTestCmd(t, "--eval-once")
	assert.Error(t, err)
	assert.Contains(t, out, "test_first_bump: PASS")
	assert.Contains(t, out, "test_second_bump: FAIL")
	assert.Contains(t, out, "n is 2")
	assert.Contains(t, out, "PASS: 1/2\nFAIL: 1/2\n")
}

func TestTestCmdEvalOnceAfterFailedCase(t *testing.T) {
	// The first case changes the counter and then fails.
	testCode := `test_bump_then_fail = lambda {
    assert bump(counter).n == 1
    assert False, "fails after the bump"
}

test_counter_is_fresh = lambda {
    assert counter.n == 0, "n is {}".format(counter.n)
}
`
	t.Chdir(writeEvalOnceTestPkg(t, filepath.Join(t.TempDir(), "app"), testCode))

	// A case that fails hands the next case a freshly evaluated package, so
	// the results are the same as without --eval-once.
	for _, args := range [][]string{{}, {"--eval-once"}} {
		out, err := executeTestCmd(t, args...)
		assert.Error(t, err, args)
		assert.Contains(t, out, "test_bump_then_fail: FAIL", args)
		assert.Contains(t, out, "fails after the bump", args)
		assert.Contains(t, out, "test_counter_is_fresh: PASS", args)
		assert.Contains(t, out, "PASS: 1/2\nFAIL: 1/2\n", args)
	}
}

func TestTestCmdEvalOnceCoverage(t *testing.T) {
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), coverageTestCode))
	profile := filepath.Join(t.TempDir(), "coverage.lcov")
	evalOnceProfile := filepath.Join(t.TempDir(), "coverage.lcov")

	out, err := executeTestCmd(t, "--coverprofile", profile)
	assert.NoError(t, err)
	evalOnceOut, err := executeTestCmd(t, "--eval-once", "--coverprofile", evalOnceProfile)
	assert.NoError(t, err)

	// The coverage of an evaluation shared by the cases only differs in the
	// main file that the test tool generates to call them, which is left out
	// of the report and the profile. So both are the same as without
	// --eval-once.
	assert.Contains(t, evalOnceOut, "PASS: 2/2\nCoverage: 91.7% (11/12) lines\n")
	_, report, _ := strings.Cut(out, "\nCoverage: ")
	_, evalOnceReport, _ := strings.Cut(evalOnceOut, "\nCoverage: ")
	assert.Equal(t, report, evalOnceReport)

	lcov, err := os.ReadFile(profile)
	assert.NoError(t, err)
	evalOnceLcov, err := os.ReadFile(evalOnceProfile)
	assert.NoError(t, err)
	assert.Equal(t, string(lcov), string(evalOnceLcov))
	assert.NotContains(t, string(evalOnceLcov), "_kcl_test_")
}

// writeReportTestModule writes a module named app into dir, with a test case
// named test_same in the packages of dir, dir/a and dir/b/c. The one in b/c
// fails. The packages of a and b/c import the package lib, which has no test
// files. The names of the files in skipped start with '_', so '/...' does not
// select that directory. It returns dir.
func writeReportTestModule(t *testing.T, dir string) string {
	t.Helper()
	writeKclPkg(t, dir, "app", "")
	importLib := "import lib\n\nx = lib.double(1)\n"
	files := map[string]string{
		"main_test.k":          "test_same = lambda {\n    assert a == 1\n}\n",
		"lib/lib.k":            "double = lambda n: int -> int {\n    n * 2\n}\n",
		"a/a.k":                importLib,
		"a/a_test.k":           "test_same = lambda {\n    print(\"x is <2>\")\n    assert x == 2\n}\n",
		"b/c/c.k":              importLib,
		"b/c/c_test.k":         "test_same = lambda {\n    assert x == 3, \"x is {}\".format(x)\n}\n\ntest_other = lambda {\n    assert x == 2\n}\n",
		"skipped/_skip_test.k": "test_skipped = lambda {\n    assert False\n}\n",
	}
	for name, code := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		assert.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
		assert.NoError(t, os.WriteFile(path, []byte(code), 0644))
	}
	return dir
}

// testDuration matches the duration of a test case in the output of 'kcl test'
// and in a JUnit XML report, which are different in each run.
var testDuration = regexp.MustCompile(`\(\d+ms\)| time="[\d.]+"`)

// readJUnitReport returns the JUnit XML report at path without the durations.
func readJUnitReport(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	assert.NoError(t, err)
	return testDuration.ReplaceAllString(string(data), "")
}

func TestTestCmdJUnitFile(t *testing.T) {
	appPath := writeReportTestModule(t, filepath.Join(t.TempDir(), "app"))
	t.Chdir(appPath)
	report := filepath.Join(t.TempDir(), "report.xml")

	// The report is written although a test failed.
	out, err := executeTestCmd(t, "./...", "--junitfile", report)
	assert.Error(t, err)
	assert.Contains(t, out, "PASS: 3/4\nFAIL: 1/4\n")

	// The test cases that have the same name are told apart by the package.
	xml := readJUnitReport(t, report)
	assert.Contains(t, xml, `<testsuites tests="4" failures="1" errors="0">
  <testsuite name="app" tests="1" failures="0" errors="0">
    <testcase name="test_same" classname="app"></testcase>
  </testsuite>
  <testsuite name="app/a" tests="1" failures="0" errors="0">
    <testcase name="test_same" classname="app/a">
      <system-out>x is &lt;2&gt;&#xA;</system-out>
    </testcase>
  </testsuite>
  <testsuite name="app/b/c" tests="2" failures="1" errors="0">
    <testcase name="test_same" classname="app/b/c">
      <failure message="x is 2" type="EvaluationError">`)
	assert.Contains(t, xml, `</failure>
    </testcase>
    <testcase name="test_other" classname="app/b/c"></testcase>
  </testsuite>
</testsuites>
`)
	assert.NotContains(t, xml, "app/lib")
}

// TestTestCmdJUnitFileSameResults checks that 'kcl test' tests the same
// packages and prints the same results with and without a report.
func TestTestCmdJUnitFileSameResults(t *testing.T) {
	appPath := writeReportTestModule(t, filepath.Join(t.TempDir(), "app"))
	report := filepath.Join(t.TempDir(), "report.xml")

	// results returns the sorted lines of the output without the durations,
	// since the test tool doesn't sort the packages of a '/...' pattern.
	results := func(args ...string) ([]string, string) {
		out, err := executeTestCmd(t, args...)
		lines := strings.Split(testDuration.ReplaceAllString(out, ""), "\n")
		slices.Sort(lines)
		if err != nil {
			return lines, err.Error()
		}
		return lines, ""
	}
	for _, dir := range []string{".", "b", "b/c"} {
		t.Chdir(filepath.Join(appPath, filepath.FromSlash(dir)))
		for _, args := range [][]string{
			{},
			{"."},
			{"./..."},
			{"..."},
			{".."},
			{"../..."},
			{"a"},
			{"a/..."},
			{"./b"},
			{"b/c"},
			{"b.c"},
			{"b/c/..."},
			{"./b/..."},
			{"../a"},
			{appPath + "/b/..."},
			{"missing"},
			{"missing/..."},
			{"a", "./b/..."},
			{"./...", "--run", "same"},
			{"./...", "--fail-fast"},
			{"./...", "--coverage"},
			{"./...", "--coverage", "--eval-once"},
		} {
			want, wantErr := results(args...)
			got, gotErr := results(append(args, "--junitfile", report)...)
			assert.Equal(t, want, got, "kcl test %v in %s", args, dir)
			assert.Equal(t, wantErr, gotErr, "kcl test %v in %s", args, dir)
		}
	}
}

func TestTestCmdJUnitFileInvalidPackage(t *testing.T) {
	appPath := writeReportTestModule(t, filepath.Join(t.TempDir(), "app"))
	assert.NoError(t, os.WriteFile(filepath.Join(appPath, "a", "invalid.k"), []byte("y: int = \"s\"\n"), 0644))
	t.Chdir(appPath)
	report := filepath.Join(t.TempDir(), "report.xml")

	// The tests stop at the package, as they do without a report, and the
	// report has the results of the packages before it and the error.
	out, err := executeTestCmd(t, "./...", "--junitfile", report)
	assert.ErrorContains(t, err, "expected int, got str(s)")
	assert.Empty(t, out)
	xml := readJUnitReport(t, report)
	assert.Contains(t, xml, `<testsuites tests="2" failures="0" errors="1">`)
	assert.Contains(t, xml, `    <testcase name="test_same" classname="app"></testcase>`)
	assert.Contains(t, xml, `  <testsuite name="app/a" tests="1" failures="0" errors="1">
    <testcase name="app/a" classname="app/a">
      <error message="expected int, got str(s)" type="TypeError">`)
	assert.NotContains(t, xml, "app/b/c")
}

func TestTestCmdJUnitFileNoTestFiles(t *testing.T) {
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), ""))
	report := filepath.Join(t.TempDir(), "report.xml")
	assert.NoError(t, os.WriteFile(report, []byte("<testsuites tests=\"1\"></testsuites>\n"), 0644))

	out, err := executeTestCmd(t, "--junitfile", report)
	assert.NoError(t, err)
	assert.Equal(t, "no test files\n", out)
	// The report of an earlier run is replaced by an empty one.
	assert.Contains(t, readJUnitReport(t, report), `<testsuites tests="0" failures="0" errors="0"></testsuites>`)
}

func TestTestCmdJUnitFileWriteError(t *testing.T) {
	t.Chdir(writeCoverageTestPkg(t, filepath.Join(t.TempDir(), "app"), coverageTestCode))
	report := filepath.Join(t.TempDir(), "missing", "report.xml")

	out, err := executeTestCmd(t, "--junitfile", report)
	assert.ErrorContains(t, err, "failed to write the JUnit report")
	// The results are printed before the report is written.
	assert.Contains(t, out, "PASS: 2/2\n")
}
