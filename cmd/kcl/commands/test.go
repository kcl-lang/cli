// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/acarl005/stripansi"
	"github.com/spf13/cobra"
	"kcl-lang.io/cli/pkg/coverage"
	"kcl-lang.io/cli/pkg/junit"
	"kcl-lang.io/cli/pkg/options"
	kcl "kcl-lang.io/kcl-go"
	"kcl-lang.io/kcl-go/pkg/tools/testing"
	"kcl-lang.io/kcl-go/pkg/utils"
)

const (
	testDesc = `This command automates testing the packages named by the import paths.

'KCL test' re-compiles each package along with any files with names matching
the file pattern "*_test.k". These additional files can contain test functions
that starts with "test_*".

Besides the [dependencies] of kcl.mod, the test files can import the packages
declared under [dev_dependencies], e.g., added by 'kcl mod add <package> --dev'.

With '--coverage', the lines of the packages that the tests run are recorded,
and the results are followed by the percentage of the executable lines that
were covered, in total and for each file. '--coverprofile <file>' also writes
the coverage to the file as an LCOV tracefile, which coverage services such as
Codecov and Coveralls and the coverage views of editors read.

With '--junitfile <file>', the results are also written to the file as a JUnit
XML report, which CI services such as GitLab and Jenkins read to show the test
cases that failed. The report has a testsuite for each package that has test
cases. A package that cannot be tested, e.g. because of a syntax error, stops
the tests as it does without the flag, and is reported as an error.

By default, each package is evaluated again for every test case. With
'--eval-once', each package is evaluated once and all of its test cases run in
that evaluation, which saves the time of evaluating expensive top-level values
for every case. The cases then share the values of the package: a case that
passes after changing one in place, e.g. an attribute of a schema instance it
got as a lambda argument, changes what the cases after it see. A case that
fails hands the next case a freshly evaluated package. The duration of a case
then leaves out the evaluation of the package.
`
	testExample = `  # Test whole current package recursively
  kcl test ./...

  # Test package named 'pkg'
  kcl test pkg

  # Test with the fail fast mode.
  kcl test ./... --fail-fast

  # Test with the regex expression filter 'test_func'
  kcl test ./... --run test_func

  # Test and print the line coverage
  kcl test ./... --coverage

  # Test and write the line coverage to an LCOV tracefile
  kcl test ./... --coverprofile coverage.lcov

  # Test and write the results to a JUnit XML report
  kcl test ./... --junitfile report.xml

  # Test and evaluate each package once for all of its test cases
  kcl test ./... --eval-once`
)

// NewTestCmd returns the test command.
func NewTestCmd() *cobra.Command {
	o := new(kcl.TestOptions)
	runOpts := options.NewRunOptions()
	var coverProfile, junitFile string
	cmd := &cobra.Command{
		Use:     "test",
		Short:   "KCL test tool",
		Long:    testDesc,
		Example: testExample,
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = append(args, ".")
			}
			o.PkgList = args
			// The profile is written from the coverage of the run, so
			// --coverprofile implies --coverage.
			if coverProfile != "" {
				o.Coverage = true
			}
			return test(o, runOpts, coverProfile, junitFile)
		},
		SilenceErrors: true,
		SilenceUsage:  true,
		Aliases:       []string{"t"},
	}

	flags := cmd.Flags()
	flags.BoolVar(&o.FailFast, "fail-fast", false,
		"Exist when meet the first fail test case in the test process.")
	flags.StringVar(&o.RunRegRxp, "run", "",
		"If specified, only run tests containing this string in their names.")
	flags.BoolVar(&o.Coverage, "coverage", false,
		"Record the lines that the tests run and print the line coverage after the test results.")
	flags.StringVar(&coverProfile, "coverprofile", "",
		"Write the line coverage to this file as an LCOV tracefile. Implies --coverage.")
	flags.StringVar(&junitFile, "junitfile", "",
		"Write the test results to this file as a JUnit XML report.")
	flags.BoolVar(&o.EvalOnce, "eval-once", false,
		"Evaluate each package once and run all of its test cases in that evaluation, instead of evaluating the package again for every case. The cases share the values of the package.")
	appendRunnerFlags(runOpts, flags)

	return cmd
}

func test(o *kcl.TestOptions, runOpts *options.RunOptions, coverProfile, junitFile string) error {
	pwd, err := os.Getwd()
	if err != nil {
		return err
	}
	// Test files may import the packages declared under [dev_dependencies]
	// in kcl.mod, so resolve them along with the regular dependencies.
	depsOpt, err := options.LoadAllDepsFrom(pwd, runOpts.Quiet, true)
	if err != nil {
		return err
	}
	compileOpt := *options.CompileOptionFromCli(runOpts).Option
	var result kcl.TestResult
	var packages []junit.Package
	if junitFile == "" {
		result, err = kcl.Test(o, compileOpt, *depsOpt)
	} else {
		result, packages, err = testByPackage(o, pwd, compileOpt, *depsOpt)
	}
	if err != nil {
		if runOpts.NoStyle {
			err = errors.New(stripansi.Strip(err.Error()))
		}
		// The report shows which package stopped the tests.
		if junitFile != "" {
			err = errors.Join(err, writeJUnitReport(junitFile, packages))
		}
		return err
	}
	// The coverage counts the main file that the test tool generates in each
	// package to call the test cases. It is not a file of the package, so it
	// is left out of the report and the profile.
	result.Coverage = coverage.WithoutGeneratedFiles(result.Coverage)
	if len(result.Info) == 0 {
		fmt.Println("no test files")
	} else {
		reporter := testing.DefaultReporter(os.Stdout)
		err := reporter.Report(&result)
		if err != nil {
			return err
		}
	}
	// Write the profile when a test fails too, as 'go test -coverprofile'
	// does, and when there are no test files, so that the profile of an
	// earlier run is replaced rather than taken for the profile of this run.
	if coverProfile != "" {
		if err := writeCoverProfile(coverProfile, result.Coverage); err != nil {
			return err
		}
	}
	// Like the profile, the report is written when a test fails too, and when
	// there are no test files.
	if junitFile != "" {
		if err := writeJUnitReport(junitFile, packages); err != nil {
			return err
		}
	}
	for _, info := range result.Info {
		if info.ErrMessage != "" && !info.Skip() {
			return errors.New("")
		}
	}
	return nil
}

// writeCoverProfile writes the coverage report to path as an LCOV tracefile.
func writeCoverProfile(path string, report *kcl.TestCoverageReport) error {
	var buf bytes.Buffer
	if err := coverage.WriteLCOV(&buf, report); err != nil {
		return err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		return fmt.Errorf("failed to write the coverage profile: %w", err)
	}
	return nil
}

// testByPackage tests the packages selected by o.PkgList one by one, because
// the results of kcl.Test don't tell which package a test case belongs to. It
// returns the results of all the packages together, as kcl.Test does, and the
// result of each package that has test cases. It stops at the first package
// that cannot be tested, which is the last of the returned packages.
func testByPackage(o *kcl.TestOptions, pwd string, opts ...kcl.Option) (kcl.TestResult, []junit.Package, error) {
	var result kcl.TestResult
	var packages []junit.Package
	for _, pattern := range o.PkgList {
		for _, dir := range testPackageDirs(pwd, pattern) {
			pkgOpts := *o
			pkgOpts.PkgList = []string{dir}
			pkgResult, err := kcl.Test(&pkgOpts, opts...)
			if err == nil && len(pkgResult.Info) == 0 {
				continue
			}
			packages = append(packages, junit.Package{
				Name:  testPackageName(pwd, dir),
				Cases: pkgResult.Info,
				Err:   err,
			})
			if err != nil {
				return result, packages, err
			}
			result.Info = append(result.Info, pkgResult.Info...)
			result.Coverage = coverage.Merge(result.Coverage, pkgResult.Coverage)
		}
	}
	return result, packages, nil
}

// testPackageDirs returns the directories of the packages that a pattern such
// as 'pkg' or './...' selects from the directory pwd. It resolves the pattern
// as the KCL test tool does, see get_pkg_list in the kcl-driver crate, so that
// the same packages are tested with and without a report:
//
//   - './pkg' is relative to pwd, and so is 'a.pkg', which names 'a/pkg'.
//   - 'a/pkg' is relative to the root of the module that contains pwd.
//   - '<path>/...' selects all the directories under the path that have KCL
//     files whose names don't start with '_'.
//   - A path that ends with '.', except '.' itself, selects nothing.
func testPackageDirs(pwd, pattern string) []string {
	root, recursive := strings.CutSuffix(pattern, "/...")
	if !recursive {
		root, recursive = strings.CutSuffix(pattern, `\...`)
	}
	if root == "" || root != "." && strings.HasSuffix(root, ".") {
		return nil
	}
	if !filepath.IsAbs(root) {
		base := pwd
		if !strings.HasPrefix(root, ".") {
			if !strings.ContainsAny(root, `/\`) {
				root = strings.ReplaceAll(root, ".", "/")
			} else if modRoot, err := utils.FindPkgRoot(pwd); err == nil {
				base = modRoot
			}
		}
		root = filepath.Join(base, root)
	}
	if !recursive {
		return []string{root}
	}
	dirs := map[string]bool{}
	// Like the test tool, skip what cannot be read.
	_ = fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".k") && !strings.HasPrefix(d.Name(), "_") {
			dirs[filepath.Join(root, filepath.Dir(path))] = true
		}
		return nil
	})
	return slices.Sorted(maps.Keys(dirs))
}

// testPackageName returns the name of the package in dir for the report: its
// path from the parent of the directory pwd, e.g. 'app/sub' for the package in
// 'sub' when pwd is '/path/to/app'. So the name is different for each package
// and does not depend on where the module is checked out.
func testPackageName(pwd, dir string) string {
	name, err := filepath.Rel(filepath.Dir(pwd), dir)
	if err != nil {
		name = dir
	}
	return filepath.ToSlash(name)
}

// writeJUnitReport writes the results of the packages to path as a JUnit XML
// report.
func writeJUnitReport(path string, packages []junit.Package) error {
	var buf bytes.Buffer
	if err := junit.Write(&buf, packages); err != nil {
		return err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		return fmt.Errorf("failed to write the JUnit report: %w", err)
	}
	return nil
}
