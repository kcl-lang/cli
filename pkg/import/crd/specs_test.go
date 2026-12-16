package crd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// setTempDir makes the temporary files go to a new directory, and returns it.
func setTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	return dir
}

// writeCrd writes a CRD to dir/name, whose schema has the string attribute
// field in each version.
func writeCrd(t *testing.T, dir, name, group, kind, field string, versions ...string) string {
	t.Helper()
	var content strings.Builder
	fmt.Fprintf(&content, `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: %[2]ss.%[1]s
spec:
  group: %[1]s
  scope: Namespaced
  names: {kind: %[3]s, plural: %[2]ss, singular: %[2]s}
  versions:
`, group, strings.ToLower(kind), kind)
	for _, version := range versions {
		fmt.Fprintf(&content, `  - name: %s
    served: true
    storage: false
    schema:
      openAPIV3Schema: {type: object, properties: {%s: {type: string}}}
`, version, field)
	}
	path := filepath.Join(dir, name)
	assert.NoError(t, os.WriteFile(path, []byte(content.String()), 0644))
	return path
}

// specSummary is the files of a spec and the names of its definitions.
type specSummary struct {
	files       []string
	definitions []string
}

// summarize reads the specs from their files.
func summarize(t *testing.T, specs []*Spec) []specSummary {
	t.Helper()
	var summaries []specSummary
	for _, spec := range specs {
		stored := &Spec{Path: spec.Path}
		assert.NoError(t, stored.load())
		summary := specSummary{}
		for _, file := range spec.Files {
			summary.files = append(summary.files, filepath.Base(file))
		}
		for name := range stored.definitions {
			summary.definitions = append(summary.definitions, name)
		}
		slices.Sort(summary.definitions)
		summaries = append(summaries, summary)
	}
	return summaries
}

func TestGetSpecs(t *testing.T) {
	dir := t.TempDir()
	widgetA := writeCrd(t, dir, "widget_a.yaml", "a.com", "Widget", "a", "v1")
	widgetB := writeCrd(t, dir, "widget_b.yaml", "b.com", "Widget", "b", "v1", "v2")
	widgetC := writeCrd(t, dir, "widget_c.yaml", "c.com", "Widget", "c", "v2")
	widgetAlpha := writeCrd(t, dir, "widget_alpha.yaml", "a.com", "Widget", "a", "v1alpha1")
	lowerCase := writeCrd(t, dir, "widget_lower.yaml", "d.com", "widget", "d", "v1")
	gadget := writeCrd(t, dir, "gadget.yaml", "a.com", "Gadget", "a", "v1")
	empty := filepath.Join(dir, "empty.yaml")
	assert.NoError(t, os.WriteFile(empty, []byte("# No CRD\n"), 0644))

	tests := []struct {
		name     string
		files    []string
		expected []specSummary
	}{
		{
			name:  "other kinds and versions",
			files: []string{widgetA, gadget, widgetAlpha},
			expected: []specSummary{
				{[]string{"widget_a.yaml"}, []string{"a.com.v1.Widget"}},
				{[]string{"gadget.yaml"}, []string{"a.com.v1.Gadget"}},
				{[]string{"widget_alpha.yaml"}, []string{"a.com.v1alpha1.Widget"}},
			},
		},
		{
			name:  "same kind and version",
			files: []string{widgetA, gadget, widgetB},
			expected: []specSummary{
				{[]string{"gadget.yaml"}, []string{"a.com.v1.Gadget"}},
				{[]string{"widget_a.yaml", "widget_b.yaml"}, []string{"a.com.v1.Widget", "b.com.v1.Widget", "b.com.v2.Widget"}},
			},
		},
		{
			// The first two files only clash with the last one.
			name:  "file that clashes with several files",
			files: []string{widgetA, widgetC, widgetB},
			expected: []specSummary{
				{
					[]string{"widget_a.yaml", "widget_c.yaml", "widget_b.yaml"},
					[]string{"a.com.v1.Widget", "b.com.v1.Widget", "b.com.v2.Widget", "c.com.v2.Widget"},
				},
			},
		},
		{
			name:  "kinds that only differ in case",
			files: []string{widgetA, lowerCase},
			expected: []specSummary{
				{[]string{"widget_a.yaml", "widget_lower.yaml"}, []string{"a.com.v1.Widget", "d.com.v1.widget"}},
			},
		},
		{
			name:     "no CRD",
			files:    []string{empty},
			expected: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := setTempDir(t)
			specs, err := GetSpecs(tc.files)
			assert.NoError(t, err)
			assert.Equal(t, tc.expected, summarize(t, specs))

			for _, spec := range specs {
				spec.Remove()
			}
			entries, err := os.ReadDir(tempDir)
			assert.NoError(t, err)
			assert.Empty(t, entries, "the temporary files are not removed")
		})
	}
}

// When two files have the same CRD, the last one wins, as in a single file.
func TestGetSpecsSameCrd(t *testing.T) {
	setTempDir(t)
	dir := t.TempDir()
	first := writeCrd(t, dir, "first.yaml", "a.com", "Widget", "first", "v1")
	last := writeCrd(t, dir, "last.yaml", "a.com", "Widget", "last", "v1")

	specs, err := GetSpecs([]string{first, last})
	assert.NoError(t, err)
	assert.Equal(t, []specSummary{{[]string{"first.yaml", "last.yaml"}, []string{"a.com.v1.Widget"}}}, summarize(t, specs))
	assert.Contains(t, string(specs[0].definitions["a.com.v1.Widget"]), `"last"`)
	assert.NotContains(t, string(specs[0].definitions["a.com.v1.Widget"]), `"first"`)
}

func TestGetSpecsInvalidFile(t *testing.T) {
	setTempDir(t)
	dir := t.TempDir()
	widget := writeCrd(t, dir, "widget.yaml", "a.com", "Widget", "a", "v1")
	gadget := writeCrd(t, dir, "gadget.yaml", "a.com", "Gadget", "a", "v1")
	invalid := filepath.Join(dir, "invalid.yaml")
	assert.NoError(t, os.WriteFile(invalid, []byte("apiVersion: v1\nkind: ConfigMap\n"), 0644))

	specs, err := GetSpecs([]string{widget, invalid, gadget})
	assert.ErrorContains(t, err, invalid)
	assert.Equal(t, []specSummary{
		{[]string{"widget.yaml"}, []string{"a.com.v1.Widget"}},
		{[]string{"gadget.yaml"}, []string{"a.com.v1.Gadget"}},
	}, summarize(t, specs))
}
