// Copyright The KCL Authors. All rights reserved.

// Package coverage prepares the line coverage that 'kcl test --coverage'
// collects for the report and writes it as an LCOV tracefile.
package coverage

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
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
	for filename, file := range report.Files {
		if !generatedMainFile.MatchString(filepath.Base(filename)) {
			files[filename] = file
		}
	}
	return newReport(files)
}

// Merge returns the coverage of two test runs together, as the KCL test tool
// merges the coverage of the packages that it tests in one run: the hits of a
// line are added up, and a line is covered or executable when it is in either
// of the reports. A nil report has no coverage, and the result of merging two
// nil reports is nil.
func Merge(a, b *kcl.TestCoverageReport) *kcl.TestCoverageReport {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	files := make(map[string]kcl.FileCoverage, len(a.Files)+len(b.Files))
	maps.Copy(files, a.Files)
	for filename, file := range b.Files {
		if other, ok := files[filename]; ok {
			file = mergeFile(other, file)
		}
		files[filename] = file
	}
	return newReport(files)
}

// mergeFile returns the coverage of a file in two test runs together.
func mergeFile(a, b kcl.FileCoverage) kcl.FileCoverage {
	hits := make(map[uint64]uint64, len(a.LineHits))
	maps.Copy(hits, a.LineHits)
	for line, count := range b.LineHits {
		hits[line] += count
	}
	return kcl.FileCoverage{
		Filename:        a.Filename,
		CoveredLines:    mergeLines(a.CoveredLines, b.CoveredLines),
		ExecutableLines: mergeLines(a.ExecutableLines, b.ExecutableLines),
		LineHits:        hits,
	}
}

// mergeLines returns the lines that are in a or b, in ascending order.
func mergeLines(a, b []uint64) []uint64 {
	lines := slices.Concat(a, b)
	slices.Sort(lines)
	return slices.Compact(lines)
}

// newReport returns the report for the coverage of the files, with the summary
// computed from them.
func newReport(files map[string]kcl.FileCoverage) *kcl.TestCoverageReport {
	var summary kcl.CoverageSummary
	for _, file := range files {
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
