// Copyright The KCL Authors. All rights reserved.

package junit

import (
	"bytes"
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	kcl "kcl-lang.io/kcl-go"
)

// assertError and checkError are errors of the runtime for a failed assertion
// and a failed schema check. checkError has the colors of the terminal.
const (
	assertError = `EvaluationError
 --> /app/sub/sub_test.k:2:1
  |
2 |     assert a < 2, "a is <2>"
  |  a is <2>
  |

`
	checkError = "EvaluationError\n" +
		" \x1b[1;38;5;12m-->\x1b[0m /app/main_test.k:9:9\n" +
		"\x1b[1;38;5;12m  |\x1b[0m\n" +
		"\x1b[1;38;5;12m9 |\x1b[0m     p = P {n = -1}\n" +
		"\x1b[1;38;5;12m  |\x1b[0m\x1b[1;38;5;9m         ^\x1b[0m \x1b[1;38;5;9mInstance check failed\x1b[0m\n" +
		"\x1b[1;38;5;12m  |\x1b[0m\n\n" +
		" \x1b[1;38;5;12m-->\x1b[0m /app/main.k:5:1\n" +
		"\x1b[1;38;5;12m  |\x1b[0m\n" +
		"\x1b[1;38;5;12m5 |\x1b[0m         n > 0\n" +
		"\x1b[1;38;5;12m  |\x1b[0m\x1b[1;38;5;9m \x1b[0m \x1b[1;38;5;9mCheck failed on the condition\x1b[0m\n" +
		"\x1b[1;38;5;12m  |\x1b[0m\n\n"
)

func TestWrite(t *testing.T) {
	packages := []Package{
		{
			Name: "app",
			Cases: []kcl.TestCaseInfo{
				{Name: "test_same", Duration: 1500, LogMessage: "a & \x1b[31mb\x1b[0m"},
			},
		},
		{
			Name: "app/sub",
			Cases: []kcl.TestCaseInfo{
				{Name: "test_same", Duration: 20000, ErrMessage: assertError},
				{Name: "test_other", Duration: 1000000},
			},
		},
		{Name: "app/bad", Err: errors.New("error[E2G22]: TypeError\n --> /app/bad/bad.k:1:1\n  |\n1 | a: int = \"s\"\n  | ^ expected int, got str(s)\n  |\n")},
	}
	var buf bytes.Buffer
	if err := Write(&buf, packages); err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<testsuites tests="4" failures="1" errors="1" time="1.022">
  <testsuite name="app" tests="1" failures="0" errors="0" time="0.002">
    <testcase name="test_same" classname="app" time="0.002">
      <system-out>a &amp; b</system-out>
    </testcase>
  </testsuite>
  <testsuite name="app/sub" tests="2" failures="1" errors="0" time="1.020">
    <testcase name="test_same" classname="app/sub" time="0.020">
      <failure message="a is &lt;2&gt;" type="EvaluationError">EvaluationError&#xA; --&gt; /app/sub/sub_test.k:2:1&#xA;  |&#xA;2 |     assert a &lt; 2, &#34;a is &lt;2&gt;&#34;&#xA;  |  a is &lt;2&gt;&#xA;  |</failure>
    </testcase>
    <testcase name="test_other" classname="app/sub" time="1.000"></testcase>
  </testsuite>
  <testsuite name="app/bad" tests="1" failures="0" errors="1" time="0.000">
    <testcase name="app/bad" classname="app/bad" time="0.000">
      <error message="expected int, got str(s)" type="TypeError">error[E2G22]: TypeError&#xA; --&gt; /app/bad/bad.k:1:1&#xA;  |&#xA;1 | a: int = &#34;s&#34;&#xA;  | ^ expected int, got str(s)&#xA;  |</error>
    </testcase>
  </testsuite>
</testsuites>
`
	if got := buf.String(); got != want {
		t.Errorf("report =\n%s\nwant\n%s", got, want)
	}
}

func TestWriteNoPackages(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, nil); err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<testsuites tests="0" failures="0" errors="0" time="0.000"></testsuites>
`
	if got := buf.String(); got != want {
		t.Errorf("report = %q, want %q", got, want)
	}
}

// TestWriteControlCharacters checks that the report can be read when a test
// case prints characters that XML does not allow.
func TestWriteControlCharacters(t *testing.T) {
	var buf bytes.Buffer
	err := Write(&buf, []Package{{Name: "app", Cases: []kcl.TestCaseInfo{
		{Name: "test_a", LogMessage: "bell \x07, invalid \xff, é\n"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var report testSuites
	if err := xml.Unmarshal(buf.Bytes(), &report); err != nil {
		t.Fatalf("the report is not valid XML: %v\n%s", err, buf.String())
	}
	if got, want := report.Suites[0].Cases[0].SystemOut, "bell �, invalid �, é\n"; got != want {
		t.Errorf("system-out = %q, want %q", got, want)
	}
}

func TestNewProblem(t *testing.T) {
	tests := []struct {
		name, err        string
		message, errType string
	}{
		{
			name:    "assertion with a message",
			err:     assertError,
			message: "a is <2>",
			errType: "EvaluationError",
		},
		{
			name:    "assertion without a message",
			err:     "EvaluationError\n --> /app/main_test.k:2:1\n  |\n2 |     assert a == 2\n  | \n  |\n\n",
			message: "EvaluationError",
			errType: "EvaluationError",
		},
		{
			name:    "schema check",
			err:     checkError,
			message: "Instance check failed; Check failed on the condition",
			errType: "EvaluationError",
		},
		{
			name:    "repeated syntax error",
			err:     strings.Repeat("error[E1001]: InvalidSyntax\n --> /app/main.k:1:4\n  |\n1 | a = \n  |    ^ unexpected newline\n  |\n\n", 2),
			message: "unexpected newline",
			errType: "InvalidSyntax",
		},
		{
			name:    "error without a location",
			err:     "cannot read the package",
			message: "cannot read the package",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newProblem(tt.err)
			if p.Message != tt.message {
				t.Errorf("message = %q, want %q", p.Message, tt.message)
			}
			if p.Type != tt.errType {
				t.Errorf("type = %q, want %q", p.Type, tt.errType)
			}
			if strings.Contains(p.Text, "\x1b") {
				t.Errorf("text has escape codes: %q", p.Text)
			}
		})
	}
}
