// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/acarl005/stripansi"
	"github.com/spf13/cobra"
	"kcl-lang.io/cli/pkg/coverage"
	"kcl-lang.io/cli/pkg/options"
	kcl "kcl-lang.io/kcl-go"
	"kcl-lang.io/kcl-go/pkg/tools/testing"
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

  # Test and evaluate each package once for all of its test cases
  kcl test ./... --eval-once`
)

// NewTestCmd returns the test command.
func NewTestCmd() *cobra.Command {
	o := new(kcl.TestOptions)
	runOpts := options.NewRunOptions()
	var coverProfile string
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
			return test(o, runOpts, coverProfile)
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
	flags.BoolVar(&o.EvalOnce, "eval-once", false,
		"Evaluate each package once and run all of its test cases in that evaluation, instead of evaluating the package again for every case. The cases share the values of the package.")
	appendRunnerFlags(runOpts, flags)

	return cmd
}

func test(o *kcl.TestOptions, runOpts *options.RunOptions, coverProfile string) error {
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
	result, err := kcl.Test(
		o,
		*options.CompileOptionFromCli(runOpts).Option,
		*depsOpt,
	)
	if err != nil {
		if runOpts.NoStyle {
			err = errors.New(stripansi.Strip(err.Error()))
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
