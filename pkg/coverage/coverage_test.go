// Copyright The KCL Authors. All rights reserved.

package coverage

import (
	"bytes"
	"reflect"
	"testing"

	kcl "kcl-lang.io/kcl-go"
)

// testReport returns a report of a package with lib.k, lib_test.k and the
// main file that the test tool generated for the run, as the runtime gives it.
func testReport() *kcl.TestCoverageReport {
	return &kcl.TestCoverageReport{
		Files: map[string]kcl.FileCoverage{
			"/pkg/lib.k": {
				Filename:        "/pkg/lib.k",
				CoveredLines:    []uint64{1, 2, 3, 4, 5, 7},
				ExecutableLines: []uint64{1, 2, 3, 4, 5, 6, 7},
				LineHits:        map[uint64]uint64{1: 2, 2: 2, 3: 2, 4: 1, 5: 1, 7: 2},
			},
			"/pkg/lib_test.k": {
				Filename:        "/pkg/lib_test.k",
				CoveredLines:    []uint64{1, 2, 5, 6},
				ExecutableLines: []uint64{1, 2, 5, 6},
				LineHits:        map[uint64]uint64{1: 2, 2: 1, 5: 2, 6: 1},
			},
			"/pkg/_kcl_test_51971.k": {
				Filename:        "/pkg/_kcl_test_51971.k",
				CoveredLines:    []uint64{4, 6, 7},
				ExecutableLines: []uint64{4, 6, 7},
				LineHits:        map[uint64]uint64{4: 2, 6: 3, 7: 3},
			},
		},
		Summary: kcl.CoverageSummary{Covered: 13, Executable: 14, Percent: 100 * 13.0 / 14.0},
	}
}

func TestWithoutGeneratedFiles(t *testing.T) {
	report := testReport()
	got := WithoutGeneratedFiles(report)

	files := make([]string, 0, len(got.Files))
	for filename := range got.Files {
		files = append(files, filename)
	}
	if want := []string{"/pkg/lib.k", "/pkg/lib_test.k"}; !sameElements(files, want) {
		t.Errorf("files = %v, want %v", files, want)
	}
	if !reflect.DeepEqual(got.Files["/pkg/lib.k"], report.Files["/pkg/lib.k"]) {
		t.Errorf("lib.k = %+v, want it unchanged", got.Files["/pkg/lib.k"])
	}
	want := kcl.CoverageSummary{Covered: 10, Executable: 11, Percent: 100 * 10.0 / 11.0}
	if got.Summary != want {
		t.Errorf("summary = %+v, want %+v", got.Summary, want)
	}
	// The report of the runtime is not changed.
	if len(report.Files) != 3 || report.Summary.Covered != 13 {
		t.Errorf("the input report was changed: %+v", report)
	}
}

func TestWithoutGeneratedFilesKeepsPackageFiles(t *testing.T) {
	// Only the name the test tool gives to its main file is left out, not
	// the files of the package with a similar name.
	report := &kcl.TestCoverageReport{
		Files: map[string]kcl.FileCoverage{
			"/pkg/_kcl_test_helper.k":    {CoveredLines: []uint64{1}, ExecutableLines: []uint64{1}},
			"/pkg/_kcl_test.k":           {CoveredLines: []uint64{1}, ExecutableLines: []uint64{1, 2}},
			"/pkg/kcl_test_1.k":          {ExecutableLines: []uint64{1}},
			"/pkg/_kcl_test_1.k/main.k":  {CoveredLines: []uint64{1}, ExecutableLines: []uint64{1}},
			"/pkg/sub/_kcl_test_12345.k": {CoveredLines: []uint64{1}, ExecutableLines: []uint64{1}},
		},
	}
	got := WithoutGeneratedFiles(report)
	if _, ok := got.Files["/pkg/sub/_kcl_test_12345.k"]; ok || len(got.Files) != 4 {
		t.Errorf("files = %v, want all but /pkg/sub/_kcl_test_12345.k", got.Files)
	}
	want := kcl.CoverageSummary{Covered: 3, Executable: 5, Percent: 60}
	if got.Summary != want {
		t.Errorf("summary = %+v, want %+v", got.Summary, want)
	}
}

func TestWithoutGeneratedFilesEmpty(t *testing.T) {
	if got := WithoutGeneratedFiles(nil); got != nil {
		t.Errorf("WithoutGeneratedFiles(nil) = %+v, want nil", got)
	}
	// Without executable lines, the percentage is 0, not NaN.
	report := &kcl.TestCoverageReport{
		Files: map[string]kcl.FileCoverage{
			"/pkg/_kcl_test_1.k": {CoveredLines: []uint64{1}, ExecutableLines: []uint64{1}},
			"/pkg/schema.k":      {},
		},
	}
	got := WithoutGeneratedFiles(report)
	if len(got.Files) != 1 || got.Summary != (kcl.CoverageSummary{}) {
		t.Errorf("report = %+v, want only schema.k and an empty summary", got)
	}
}

func TestWriteLCOV(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteLCOV(&buf, WithoutGeneratedFiles(testReport())); err != nil {
		t.Fatal(err)
	}
	want := `TN:
SF:/pkg/lib.k
DA:1,2
DA:2,2
DA:3,2
DA:4,1
DA:5,1
DA:6,0
DA:7,2
LF:7
LH:6
end_of_record
TN:
SF:/pkg/lib_test.k
DA:1,2
DA:2,1
DA:5,2
DA:6,1
LF:4
LH:4
end_of_record
`
	if got := buf.String(); got != want {
		t.Errorf("WriteLCOV() =\n%s\nwant\n%s", got, want)
	}
}

func TestWriteLCOVFileWithoutExecutableLines(t *testing.T) {
	var buf bytes.Buffer
	report := &kcl.TestCoverageReport{
		Files: map[string]kcl.FileCoverage{"/pkg/schema.k": {}},
	}
	if err := WriteLCOV(&buf, report); err != nil {
		t.Fatal(err)
	}
	want := "TN:\nSF:/pkg/schema.k\nLF:0\nLH:0\nend_of_record\n"
	if got := buf.String(); got != want {
		t.Errorf("WriteLCOV() = %q, want %q", got, want)
	}
}

func TestWriteLCOVEmpty(t *testing.T) {
	for _, report := range []*kcl.TestCoverageReport{nil, {}} {
		var buf bytes.Buffer
		if err := WriteLCOV(&buf, report); err != nil {
			t.Fatal(err)
		}
		if buf.Len() != 0 {
			t.Errorf("WriteLCOV(%+v) = %q, want nothing", report, buf.String())
		}
	}
}

func sameElements(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	count := make(map[string]int, len(a))
	for _, s := range a {
		count[s]++
	}
	for _, s := range b {
		count[s]--
		if count[s] < 0 {
			return false
		}
	}
	return true
}

func TestMerge(t *testing.T) {
	a := &kcl.TestCoverageReport{Files: map[string]kcl.FileCoverage{
		"/app/lib.k": {
			Filename:        "/app/lib.k",
			CoveredLines:    []uint64{1, 3},
			ExecutableLines: []uint64{1, 2, 3},
			LineHits:        map[uint64]uint64{1: 2, 3: 1},
		},
		"/app/a.k": {Filename: "/app/a.k", CoveredLines: []uint64{1}, ExecutableLines: []uint64{1}, LineHits: map[uint64]uint64{1: 1}},
		// No line of the file ran, so it has no hits.
		"/app/idle.k": {Filename: "/app/idle.k", ExecutableLines: []uint64{1}},
	}}
	b := &kcl.TestCoverageReport{Files: map[string]kcl.FileCoverage{
		"/app/lib.k": {
			Filename:        "/app/lib.k",
			CoveredLines:    []uint64{1, 4},
			ExecutableLines: []uint64{1, 4},
			LineHits:        map[uint64]uint64{1: 3, 4: 1},
		},
		"/app/b.k":    {Filename: "/app/b.k", ExecutableLines: []uint64{1}},
		"/app/idle.k": {Filename: "/app/idle.k", CoveredLines: []uint64{1}, ExecutableLines: []uint64{1}, LineHits: map[uint64]uint64{1: 1}},
	}}
	want := &kcl.TestCoverageReport{
		Files: map[string]kcl.FileCoverage{
			"/app/lib.k": {
				Filename:        "/app/lib.k",
				CoveredLines:    []uint64{1, 3, 4},
				ExecutableLines: []uint64{1, 2, 3, 4},
				LineHits:        map[uint64]uint64{1: 5, 3: 1, 4: 1},
			},
			"/app/a.k":    a.Files["/app/a.k"],
			"/app/b.k":    b.Files["/app/b.k"],
			"/app/idle.k": b.Files["/app/idle.k"],
		},
		Summary: kcl.CoverageSummary{Covered: 5, Executable: 7, Percent: 100 * 5.0 / 7.0},
	}
	if got := Merge(a, b); !reflect.DeepEqual(got, want) {
		t.Errorf("Merge(a, b) = %+v, want %+v", got, want)
	}
	// The merged reports are not changed.
	if len(a.Files) != 3 || a.Files["/app/lib.k"].LineHits[1] != 2 || b.Files["/app/lib.k"].LineHits[1] != 3 {
		t.Errorf("the input reports were changed: %+v, %+v", a, b)
	}
}

func TestMergeNil(t *testing.T) {
	report := testReport()
	if got := Merge(nil, report); got != report {
		t.Errorf("Merge(nil, report) = %+v, want the report", got)
	}
	if got := Merge(report, nil); got != report {
		t.Errorf("Merge(report, nil) = %+v, want the report", got)
	}
	if got := Merge(nil, nil); got != nil {
		t.Errorf("Merge(nil, nil) = %+v, want nil", got)
	}
}
