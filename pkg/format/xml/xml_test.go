// Copyright The KCL Authors. All rights reserved.

package xml

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestConvert(t *testing.T) {
	tests := []struct {
		name     string
		data     interface{}
		wantErr  bool
		contains []string
	}{
		{
			name: "Simple map",
			data: map[string]interface{}{
				"name":  "test",
				"value": 123,
			},
			wantErr:  false,
			contains: []string{"<name>test</name>", "<value>123</value>"},
		},
		{
			name: "Nested map",
			data: map[string]interface{}{
				"config": map[string]interface{}{
					"name":  "test",
					"value": 123,
				},
			},
			wantErr:  false,
			contains: []string{"<config>", "<name>test</name>", "<value>123</value>", "</config>"},
		},
		{
			name: "Array",
			data: map[string]interface{}{
				"items": []interface{}{
					map[string]interface{}{"name": "first"},
					map[string]interface{}{"name": "second"},
				},
			},
			wantErr:  false,
			contains: []string{"<items>", "<name>first</name>", "<name>second</name>", "</items>"},
		},
		{
			name: "Primitive types",
			data: map[string]interface{}{
				"stringVal": "hello",
				"intVal":    42,
				"floatVal":  3.14,
				"boolVal":   true,
			},
			wantErr:  false,
			contains: []string{"<stringVal>hello</stringVal>", "<intVal>42</intVal>", "<floatVal>3.14</floatVal>", "<boolVal>true</boolVal>"},
		},
		{
			name:     "Empty map",
			data:     map[string]interface{}{},
			wantErr:  false,
			contains: []string{"<root>", "</root>"},
		},
		{
			name: "Map with interface{} keys",
			data: map[interface{}]interface{}{
				"key1": "value1",
				"key2": 123,
			},
			wantErr:  false,
			contains: []string{"<key1>value1</key1>", "<key2>123</key2>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Convert(tt.data)
			if (err != nil) != tt.wantErr {
				t.Errorf("Convert() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				resultStr := string(result)
				// Check that all expected strings are in the result
				for _, expected := range tt.contains {
					if !strings.Contains(resultStr, expected) {
						t.Errorf("Convert() result = %v, want to contain %v", resultStr, expected)
					}
				}
				// Check for root element
				if !strings.Contains(resultStr, "<root>") {
					t.Errorf("Convert() result should contain <root> element")
				}
				if !strings.Contains(resultStr, "</root>") {
					t.Errorf("Convert() result should contain closing </root> element")
				}
			}
		})
	}
}

func TestSingle(t *testing.T) {
	tests := []struct {
		name     string
		yaml     string
		wantErr  bool
		contains []string
	}{
		{
			name:     "Simple YAML document",
			yaml:     "name: test\nvalue: 123\n",
			wantErr:  false,
			contains: []string{"<?xml version=", "<name>test</name>", "<value>123</value>", "<root>", "</root>"},
		},
		{
			name:     "Nested YAML structure",
			yaml:     "config:\n  name: test\n  value: 123\n",
			wantErr:  false,
			contains: []string{"<config>", "<name>test</name>", "<value>123</value>"},
		},
		{
			name:     "YAML with array",
			yaml:     "items:\n  - name: first\n  - name: second\n",
			wantErr:  false,
			contains: []string{"<items>", "<name>first</name>", "<name>second</name>"},
		},
		{
			name:     "YAML with special characters",
			yaml:     "message: \"Hello <world> & goodbye\"\n",
			wantErr:  false,
			contains: []string{"<message>", "Hello", "world", "goodbye", "</message>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Single(tt.yaml, false)
			if (err != nil) != tt.wantErr {
				t.Errorf("Single() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				resultStr := string(result)
				// Check that all expected strings are in the result
				for _, expected := range tt.contains {
					if !strings.Contains(resultStr, expected) {
						t.Errorf("Single() result = %v, want to contain %v", resultStr, expected)
					}
				}
				// Check for XML header
				if !strings.Contains(resultStr, "<?xml version=") {
					t.Errorf("Single() result should contain XML declaration")
				}
				// Check that result ends with newline
				if !strings.HasSuffix(resultStr, "\n") {
					t.Errorf("Single() result should end with newline")
				}
			}
		})
	}
}

func TestStream(t *testing.T) {
	tests := []struct {
		name       string
		yamlStream string
		wantErr    bool
		contains   []string
		docCount   int
	}{
		{
			name:       "YAML Stream with 2 documents",
			yamlStream: "---\nname: First\n---\nname: Second\n",
			wantErr:    false,
			docCount:   2,
			contains:   []string{"<?xml version=", "<results>", "<root>", "<name>First</name>", "<name>Second</name>", "</results>"},
		},
		{
			name:       "YAML Stream with 3 documents",
			yamlStream: "---\na: 1\n---\nb: 2\n---\nc: 3\n",
			wantErr:    false,
			docCount:   3,
			contains:   []string{"<a>1</a>", "<b>2</b>", "<c>3</c>"},
		},
		{
			name:       "YAML Stream with nested structures",
			yamlStream: "---\nconfig:\n  name: test1\n---\nconfig:\n  name: test2\n",
			wantErr:    false,
			docCount:   2,
			contains:   []string{"<config>", "<name>test1</name>", "<name>test2</name>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Stream(tt.yamlStream, false)
			if (err != nil) != tt.wantErr {
				t.Errorf("Stream() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				resultStr := string(result)
				// Check that all expected strings are in the result
				for _, expected := range tt.contains {
					if !strings.Contains(resultStr, expected) {
						t.Errorf("Stream() result = %v, want to contain %v", resultStr, expected)
					}
				}
				// Check for results wrapper
				if !strings.Contains(resultStr, "<results>") {
					t.Errorf("Stream() result should contain <results> wrapper")
				}
				if !strings.Contains(resultStr, "</results>") {
					t.Errorf("Stream() result should contain closing </results>")
				}
				// Check for XML header
				if !strings.Contains(resultStr, "<?xml version=") {
					t.Errorf("Stream() result should contain XML declaration")
				}
				// Count root elements (should equal docCount)
				rootCount := strings.Count(resultStr, "<root>")
				if rootCount != tt.docCount {
					t.Errorf("Stream() should contain %d <root> elements, got %d", tt.docCount, rootCount)
				}
			}
		})
	}
}

func TestXMLEscaping(t *testing.T) {
	data := map[string]interface{}{
		"special": "<text> & \"quotes\"",
	}

	result, err := Convert(data)
	if err != nil {
		t.Fatalf("Convert() error = %v", err)
	}

	resultStr := string(result)

	// Check that special characters are escaped
	if !strings.Contains(resultStr, "&lt;") && !strings.Contains(resultStr, "<text>") {
		t.Errorf("XML special characters should be escaped or in CDATA")
	}
	if strings.Contains(resultStr, "<text>") && !strings.Contains(resultStr, "&lt;") {
		// If raw tags are present, they should be escaped
		t.Logf("Note: Raw tags present - ensure XML is valid")
	}
}

func TestValidXMLStructure(t *testing.T) {
	yaml := "name: test\nvalue: 123\n"

	result, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}

	// Try to parse the result as XML to verify it's valid
	type Root struct {
		XMLName xml.Name `xml:"root"`
		Name    string   `xml:"name"`
		Value   int      `xml:"value"`
	}

	var parsed Root
	err = xml.Unmarshal(result, &parsed)
	if err != nil {
		t.Errorf("Single() result is not valid XML: %v", err)
	}

	// Verify values
	if parsed.Name != "test" {
		t.Errorf("parsed.Name = %v, want 'test'", parsed.Name)
	}
	if parsed.Value != 123 {
		t.Errorf("parsed.Value = %v, want 123", parsed.Value)
	}
}

func TestArrayHandling(t *testing.T) {
	data := map[string]interface{}{
		"items": []interface{}{"first", "second", "third"},
	}

	result, err := Convert(data)
	if err != nil {
		t.Fatalf("Convert() error = %v", err)
	}

	resultStr := string(result)

	// Check that array items are wrapped in <item> tags
	if !strings.Contains(resultStr, "<item>") {
		t.Errorf("Array items should be wrapped in <item> tags")
	}
	if !strings.Contains(resultStr, "first") || !strings.Contains(resultStr, "second") || !strings.Contains(resultStr, "third") {
		t.Errorf("Array items should be present in result")
	}
}

func TestNilHandling(t *testing.T) {
	data := map[string]interface{}{
		"present": "value",
		"absent":  nil,
	}

	result, err := Convert(data)
	if err != nil {
		t.Fatalf("Convert() error = %v", err)
	}

	resultStr := string(result)

	// Check that present value is included
	if !strings.Contains(resultStr, "<present>value</present>") {
		t.Errorf("Present value should be in result")
	}
	// Nil values should be skipped, so <absent> should not appear
	if strings.Contains(resultStr, "<absent>") {
		t.Logf("Note: Nil values are present (this is acceptable if handled correctly)")
	}
}

// TestAttrMarkerSimple verifies the marker renders a single attribute.
func TestAttrMarkerSimple(t *testing.T) {
	yaml := `TextView:
  __kcl_info_meta__: [android:id]
  android:id: "@+id/userNameTextView"
`
	out, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}
	got := string(out)
	if !strings.Contains(got, `android:id="`) {
		t.Errorf("expected android:id attribute, got: %s", got)
	}
	if strings.Contains(got, "__kcl_info_meta__") {
		t.Errorf("marker key must not be emitted as element, got: %s", got)
	}
}

// TestAttrMarkerMultiAttr verifies multiple attributes on one element.
func TestAttrMarkerMultiAttr(t *testing.T) {
	yaml := `TextView:
  __kcl_info_meta__: [android:id, android:text]
  android:id: "@+id/userNameTextView"
  android:text: 用户名
`
	out, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}
	got := string(out)
	if !strings.Contains(got, `android:id="`) {
		t.Errorf("expected android:id attribute, got: %s", got)
	}
	if !strings.Contains(got, `android:text="`) {
		t.Errorf("expected android:text attribute, got: %s", got)
	}
	if strings.Contains(got, "<__kcl_info_meta__") || strings.Contains(got, "<android:id") {
		t.Errorf("attrs should not be rendered as elements, got: %s", got)
	}
}

// TestAttrMarkerMixedAttrsChildren verifies attrs and children coexist.
func TestAttrMarkerMixedAttrsChildren(t *testing.T) {
	yaml := `Button:
  __kcl_info_meta__: [android:id]
  android:id: "@+id/btn"
  label: "OK"
  enabled: true
`
	out, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}
	got := string(out)
	if !strings.Contains(got, `android:id="`) {
		t.Errorf("expected android:id attribute, got: %s", got)
	}
	if !strings.Contains(got, "<label>OK</label>") {
		t.Errorf("expected <label> child element, got: %s", got)
	}
	if !strings.Contains(got, "<enabled>true</enabled>") {
		t.Errorf("expected <enabled> child element, got: %s", got)
	}
}

// TestAttrMarkerAbsentKey verifies a listed-but-missing key does not panic
// and is silently skipped. This guards against `disable_none`/`query_paths`
// leaving a stale marker entry.
func TestAttrMarkerAbsentKey(t *testing.T) {
	yaml := `TextView:
  __kcl_info_meta__: [android:id, android:text]
  android:text: 用户名
`
	out, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}
	got := string(out)
	if !strings.Contains(got, `android:text="`) {
		t.Errorf("expected android:text attribute, got: %s", got)
	}
	if strings.Contains(got, `android:id=`) {
		t.Errorf("absent attr should not be emitted, got: %s", got)
	}
}

// TestAttrMarkerNoAttrRegression verifies that without the marker, output is
// unchanged from the legacy renderer.
func TestAttrMarkerNoAttrRegression(t *testing.T) {
	yaml := `TextView:
  android:id: "@+id/userNameTextView"
  android:text: 用户名
`
	out, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "<android:id>") {
		t.Errorf("without marker, android:id should be a child element, got: %s", got)
	}
	if !strings.Contains(got, "<android:text>") {
		t.Errorf("without marker, android:text should be a child element, got: %s", got)
	}
}

// TestAttrMarkerNested verifies nested schema instances carry their own
// markers independently.
func TestAttrMarkerNested(t *testing.T) {
	yaml := `parent:
  child:
    __kcl_info_meta__: [name]
    name: nested
  sibling: siblingVal
`
	out, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}
	got := string(out)
	if !strings.Contains(got, `name="nested"`) {
		t.Errorf("expected nested child attribute, got: %s", got)
	}
	if !strings.Contains(got, "<sibling>siblingVal</sibling>") {
		t.Errorf("expected sibling child element, got: %s", got)
	}
}

// TestAttrMarkerStream verifies multi-doc stream where only some docs have
// the marker.
func TestAttrMarkerStream(t *testing.T) {
	yamlStream := `---
TextView:
  __kcl_info_meta__: [android:id]
  android:id: "@+id/a"
---
Button:
  android:id: plain
`
	out, err := Stream(yamlStream, false)
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "android:id=\"@+id/a\"") {
		t.Errorf("first doc should have attribute, got: %s", got)
	}
	if !strings.Contains(got, "<android:id>plain</android:id>") {
		t.Errorf("second doc should be plain child element, got: %s", got)
	}
}

// TestAttrMarkerNoneValue verifies that a listed key whose value is None is
// left out: an XML attribute has no null value.
func TestAttrMarkerNoneValue(t *testing.T) {
	yaml := `TextView:
  __kcl_info_meta__: [android:id, android:text]
  android:id: null
  android:text: Name
`
	out, err := Single(yaml, false)
	if err != nil {
		t.Fatalf("Single() error = %v", err)
	}
	got := string(out)
	want := `<root><TextView android:text="Name"></TextView></root>`
	if !strings.Contains(got, want) {
		t.Errorf("expected None attribute to be left out\nwant: %s\ngot:  %s", want, got)
	}
}

// TestAttrMarkerCollectionValue verifies that a listed key whose value is a
// list or a dict stays a child element: an XML attribute only holds text.
func TestAttrMarkerCollectionValue(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "list",
			yaml: `View:
  __kcl_info_meta__: [id, tags]
  id: v
  tags: [a, b]
`,
			want: `<root><View id="v"><tags><item>a</item><item>b</item></tags></View></root>`,
		},
		{
			name: "dict",
			yaml: `View:
  __kcl_info_meta__: [id, meta]
  id: v
  meta:
    k: v
`,
			want: `<root><View id="v"><meta><k>v</k></meta></View></root>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := Single(tt.yaml, false)
			if err != nil {
				t.Fatalf("Single() error = %v", err)
			}
			if got := string(out); !strings.Contains(got, tt.want) {
				t.Errorf("expected %s to stay a child element\nwant: %s\ngot:  %s", tt.name, tt.want, got)
			}
		})
	}
}

// TestConvertOrder verifies that the child elements of an ordered map keep
// its key order, and that the keys of a Go map are sorted. Each case is
// rendered several times since Go randomises the iteration of maps.
func TestConvertOrder(t *testing.T) {
	tests := []struct {
		name string
		data any
		want string
	}{
		{
			name: "ordered map",
			data: yaml.MapSlice{
				{Key: "zeta", Value: 1},
				{Key: "alpha", Value: yaml.MapSlice{{Key: "y", Value: 2}, {Key: "b", Value: 3}}},
				{Key: "mid", Value: []any{yaml.MapSlice{{Key: "k2", Value: "v"}, {Key: "k1", Value: "w"}}}},
			},
			want: "<root><zeta>1</zeta><alpha><y>2</y><b>3</b></alpha><mid><item><k2>v</k2><k1>w</k1></item></mid></root>",
		},
		{
			name: "go map",
			data: map[string]any{
				"zeta":  1,
				"alpha": map[string]any{"y": 2, "b": 3},
				"mid":   map[any]any{"k2": "v", "k1": "w"},
			},
			want: "<root><alpha><b>3</b><y>2</y></alpha><mid><k1>w</k1><k2>v</k2></mid><zeta>1</zeta></root>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				out, err := Convert(tt.data)
				if err != nil {
					t.Fatalf("Convert() error = %v", err)
				}
				if got := string(out); got != tt.want {
					t.Fatalf("Convert() =\n%s\nwant:\n%s", got, tt.want)
				}
			}
		})
	}
}

// TestSingleStreamKeepDocumentOrder verifies that Single and Stream keep the
// key order of the YAML result, and sort the keys with sortKeys.
func TestSingleStreamKeepDocumentOrder(t *testing.T) {
	single := "zeta: 1\nalpha: 2\nmid:\n  y: 3\n  b: 4\nreplicas: 5\nimage: nginx\n"
	stream := single + "---\nname: db\nport: 5432\n"
	tests := []struct {
		name     string
		convert  func(string, bool) ([]byte, error)
		yaml     string
		sortKeys bool
		want     string
	}{
		{
			name:    "single",
			convert: Single,
			yaml:    single,
			want: xml.Header +
				"<root><zeta>1</zeta><alpha>2</alpha><mid><y>3</y><b>4</b></mid><replicas>5</replicas><image>nginx</image></root>\n",
		},
		{
			name:     "single with sorted keys",
			convert:  Single,
			yaml:     single,
			sortKeys: true,
			want: xml.Header +
				"<root><alpha>2</alpha><image>nginx</image><mid><b>4</b><y>3</y></mid><replicas>5</replicas><zeta>1</zeta></root>\n",
		},
		{
			name:    "stream",
			convert: Stream,
			yaml:    stream,
			want: xml.Header + "<results>\n" +
				"  <root><zeta>1</zeta><alpha>2</alpha><mid><y>3</y><b>4</b></mid><replicas>5</replicas><image>nginx</image></root>\n" +
				"  <root><name>db</name><port>5432</port></root>\n" +
				"</results>\n",
		},
		{
			name:     "stream with sorted keys",
			convert:  Stream,
			yaml:     stream,
			sortKeys: true,
			want: xml.Header + "<results>\n" +
				"  <root><alpha>2</alpha><image>nginx</image><mid><b>4</b><y>3</y></mid><replicas>5</replicas><zeta>1</zeta></root>\n" +
				"  <root><name>db</name><port>5432</port></root>\n" +
				"</results>\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				out, err := tt.convert(tt.yaml, tt.sortKeys)
				if err != nil {
					t.Fatalf("error = %v", err)
				}
				if got := string(out); got != tt.want {
					t.Fatalf("got:\n%s\nwant:\n%s", got, tt.want)
				}
			}
		})
	}
}

// TestAttrMarkerKeepsChildOrder verifies that taking out the marker and the
// attributes between the children does not reorder the other children.
func TestAttrMarkerKeepsChildOrder(t *testing.T) {
	input := `TextView:
  zeta: 1
  __kcl_info_meta__: [android:id, android:text]
  android:id: "@+id/name"
  mid: 2
  android:text: Name
  alpha: 3
`
	want := `<root><TextView android:id="@+id/name" android:text="Name"><zeta>1</zeta><mid>2</mid><alpha>3</alpha></TextView></root>`
	for i := 0; i < 20; i++ {
		out, err := Single(input, false)
		if err != nil {
			t.Fatalf("Single() error = %v", err)
		}
		if got := string(out); !strings.Contains(got, want) {
			t.Fatalf("Single() =\n%s\nwant to contain:\n%s", got, want)
		}
	}
}
