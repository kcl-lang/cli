// Copyright The KCL Authors. All rights reserved.

// Package junit writes the results of 'kcl test' as a JUnit XML report.
package junit

import (
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/acarl005/stripansi"
	kcl "kcl-lang.io/kcl-go"
)

// Package is the result of testing a KCL package.
type Package struct {
	// Name identifies the package in the report.
	Name string
	// Cases holds the results of the test cases of the package.
	Cases []kcl.TestCaseInfo
	// Err is the error that kept the test cases from running, e.g. a syntax
	// error in the package. It is nil when they ran, even if some failed.
	Err error
}

type testSuites struct {
	XMLName  xml.Name    `xml:"testsuites"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Errors   int         `xml:"errors,attr"`
	Time     string      `xml:"time,attr"`
	Suites   []testSuite `xml:"testsuite"`
}

type testSuite struct {
	Name     string     `xml:"name,attr"`
	Tests    int        `xml:"tests,attr"`
	Failures int        `xml:"failures,attr"`
	Errors   int        `xml:"errors,attr"`
	Time     string     `xml:"time,attr"`
	Cases    []testCase `xml:"testcase"`
}

type testCase struct {
	Name      string   `xml:"name,attr"`
	ClassName string   `xml:"classname,attr"`
	Time      string   `xml:"time,attr"`
	Error     *problem `xml:"error"`
	Failure   *problem `xml:"failure"`
	SystemOut string   `xml:"system-out,omitempty"`
}

// problem describes why a test case failed or could not run.
type problem struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr,omitempty"`
	Text    string `xml:",chardata"`
}

// Write writes the results of the packages as a JUnit XML report, with a
// testsuite for each package in the given order. The class name of a test case
// is the name of its package, because the tools that read the report identify
// a test case by its class name and its name, and packages can have test cases
// with the same name.
//
// A package with an Err is reported as a test case named after the package
// with an error, since the report has no other place for it.
func Write(w io.Writer, packages []Package) error {
	var report testSuites
	var total uint64
	for _, pkg := range packages {
		suite := testSuite{Name: pkg.Name}
		var duration uint64
		for _, info := range pkg.Cases {
			c := testCase{
				Name:      info.Name,
				ClassName: pkg.Name,
				Time:      seconds(info.Duration),
				SystemOut: stripansi.Strip(info.LogMessage),
			}
			if info.Fail() {
				c.Failure = newProblem(info.ErrMessage)
				suite.Failures++
			}
			suite.Cases = append(suite.Cases, c)
			duration += info.Duration
		}
		if pkg.Err != nil {
			suite.Cases = append(suite.Cases, testCase{
				Name:      pkg.Name,
				ClassName: pkg.Name,
				Time:      seconds(0),
				Error:     newProblem(pkg.Err.Error()),
			})
			suite.Errors++
		}
		suite.Tests = len(suite.Cases)
		suite.Time = seconds(duration)

		report.Tests += suite.Tests
		report.Failures += suite.Failures
		report.Errors += suite.Errors
		total += duration
		report.Suites = append(report.Suites, suite)
	}
	report.Time = seconds(total)

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	encoder := xml.NewEncoder(w)
	encoder.Indent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

// seconds formats a duration in microseconds, the unit of the durations of the
// test cases, in seconds, the unit of the report. The JUnit schema of Jenkins
// allows up to three decimals.
func seconds(microseconds uint64) string {
	return strconv.FormatFloat(float64(microseconds)/1e6, 'f', 3, 64)
}

var (
	// errorType matches the first line of an error of the runtime, e.g.
	// 'EvaluationError' or 'error[E2L23]: CompileError'.
	errorType = regexp.MustCompile(`^(?:error\[\w+\]: )?(\w+)\n`)
	// errorMessage matches the message below a line of code in an error of
	// the runtime, e.g. '  |         ^ Instance check failed'.
	errorMessage = regexp.MustCompile(`(?m)^ *\| +(?:\^ )?(\S.*)$`)
)

// newProblem returns the problem for an error of the runtime. The text is the
// whole error, without the escape codes of the terminal colors, which XML
// cannot hold. The message, which the tools that read the report show first,
// is made of the messages in the error, without the code around them and
// without the repeated ones, e.g. of a syntax error, which is reported twice.
func newProblem(err string) *problem {
	text := strings.TrimSpace(stripansi.Strip(err))
	p := &problem{Text: text}
	if match := errorType.FindStringSubmatch(text); match != nil {
		p.Type = match[1]
	}
	var messages []string
	for _, match := range errorMessage.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(messages, match[1]) {
			messages = append(messages, match[1])
		}
	}
	p.Message = strings.Join(messages, "; ")
	if p.Message == "" {
		// An assertion without a message only has the line of code.
		p.Message, _, _ = strings.Cut(text, "\n")
	}
	return p
}
