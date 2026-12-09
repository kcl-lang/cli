// Copyright The KCL Authors. All rights reserved.

// Package coverage prepares the line coverage that 'kcl test --coverage'
// collects for the report and writes it as an LCOV tracefile.
package coverage

import (
	"bufio"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"

	kcl "kcl-lang.io/kcl-go"
)

// generatedMainFile matches the name of the main file that the KCL test tool
// writes into each test package to call its test cases, e.g. _kcl_test_123.k,
// where the number is the ID of the process. The tool removes the file when
// the tests have run.
var generatedMainFile = regexp.MustCompile(`^_kcl_test_\d+\.k$`)

// WithoutGeneratedFiles returns the report without the main files that the
// KCL test tool generates to call the test cases, with the summary computed
// again from the remaining files. These files are not part of the package and
// are removed after the run, and as every line of them runs, they would raise
// the percentage. It returns nil for a nil report.
func WithoutGeneratedFiles(report *kcl.TestCoverageReport) *kcl.TestCoverageReport {
	if report == nil {
		return nil
	}
	files := make(map[string]kcl.FileCoverage, len(report.Files))
	var summary kcl.CoverageSummary
	for filename, file := range report.Files {
		if generatedMainFile.MatchString(filepath.Base(filename)) {
			continue
		}
		files[filename] = file
		summary.Covered += uint64(len(file.CoveredLines))
		summary.Executable += uint64(len(file.ExecutableLines))
	}
	if summary.Executable > 0 {
		summary.Percent = 100 * float64(summary.Covered) / float64(summary.Executable)
	}
	return &kcl.TestCoverageReport{
		Files:   files,
		Summary: summary,
	}
}

// WriteLCOV writes the report as an LCOV tracefile, the format that coverage
// services such as Codecov and Coveralls and the coverage views of editors
// read. There is one record per file, sorted by the file path. A record lists
// the hit count of every executable line of the file, followed by the number
// of executable lines and of the lines that were hit. A nil report or a report
// without files writes nothing.
func WriteLCOV(w io.Writer, report *kcl.TestCoverageReport) error {
	bw := bufio.NewWriter(w)
	if report != nil {
		filenames := make([]string, 0, len(report.Files))
		for filename := range report.Files {
			filenames = append(filenames, filename)
		}
		sort.Strings(filenames)
		for _, filename := range filenames {
			file := report.Files[filename]
			fmt.Fprintln(bw, "TN:")
			fmt.Fprintf(bw, "SF:%s\n", filename)
			hit := 0
			for _, line := range file.ExecutableLines {
				count := file.LineHits[line]
				if count > 0 {
					hit++
				}
				fmt.Fprintf(bw, "DA:%d,%d\n", line, count)
			}
			fmt.Fprintf(bw, "LF:%d\n", len(file.ExecutableLines))
			fmt.Fprintf(bw, "LH:%d\n", hit)
			fmt.Fprintln(bw, "end_of_record")
		}
	}
	return bw.Flush()
}
