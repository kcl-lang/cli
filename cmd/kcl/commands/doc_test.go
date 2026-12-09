// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"kcl-lang.io/kcl-go/pkg/tools/gen"
)

// writeDocTestPkg writes a KCL package with schemas in the root package and in
// the api/v1, internal and internal/sub packages, and returns its root. The
// schema App refers to schemas of internal through an attribute, a union, a
// dict and a list.
func writeDocTestPkg(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "demo")
	writeKclPkg(t, root, "demo", "")
	files := map[string]string{
		"root.k": `schema Root:
    name: str
`,
		"api/v1/app.k": `import internal

schema App:
    name: str
    helper?: internal.Helper
    backend?: internal.Local | internal.Remote
    tags?: {str:internal.Tag}
    items?: [internal.Item]
`,
		"internal/types.k": `schema Helper:
    enabled: bool = True

schema Local:
    path: str

schema Remote:
    url: str

schema Tag:
    value: str

schema Item:
    count: int

schema Unused:
    x: int
`,
		"internal/sub/deep.k": `schema Deep:
    x: int
`,
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		assert.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
		assert.NoError(t, os.WriteFile(path, []byte(content), 0644))
	}
	return root
}

// runDocGenerate runs 'kcl doc generate' for the package at root with the
// args, writing the documents under target.
func runDocGenerate(root, target string, args ...string) error {
	cmd := NewDocGenerateCmd()
	cmd.SetArgs(append([]string{"--file-path", root, "--target", target}, args...))
	return cmd.Execute()
}

// generatedJSONSchemas returns the sorted IDs of the schemas that have a JSON
// Schema document under target.
func generatedJSONSchemas(t *testing.T, target string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(target, "docs"))
	assert.NoError(t, err)
	ids := []string{}
	for _, entry := range entries {
		ids = append(ids, strings.TrimSuffix(entry.Name(), ".schema.json"))
	}
	sort.Strings(ids)
	return ids
}

func TestDocGenerateInclude(t *testing.T) {
	root := writeDocTestPkg(t)
	appAndRefs := []string{"api.v1.App", "internal.Helper", "internal.Item", "internal.Local", "internal.Remote", "internal.Tag"}
	internal := []string{"internal.Helper", "internal.Item", "internal.Local", "internal.Remote", "internal.Tag", "internal.Unused"}
	all := append(append([]string{"Root"}, appAndRefs...), "internal.Unused", "internal.sub.Deep")
	sort.Strings(all)

	cases := []struct {
		name     string
		includes []string
		want     []string
	}{
		{"no include", nil, all},
		// The schemas of internal that App refers to are included, the
		// others are not.
		{"recursive", []string{"api/..."}, appAndRefs},
		{"package", []string{"internal"}, internal},
		{"package and subdirectories", []string{"internal/..."}, append(internal, "internal.sub.Deep")},
		{"root package", []string{"."}, []string{"Root"}},
		{"root package and subdirectories", []string{"./..."}, all},
		{"several", []string{"./api/v1", "internal/sub/"}, append(appAndRefs, "internal.sub.Deep")},
		{"absolute", []string{filepath.Join(root, "internal", "sub")}, []string{"internal.sub.Deep"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			target := t.TempDir()
			args := []string{"--format", "json-schema"}
			for _, include := range c.includes {
				args = append(args, "--include", include)
			}
			assert.NoError(t, runDocGenerate(root, target, args...))
			assert.Equal(t, c.want, generatedJSONSchemas(t, target))
		})
	}

	// The other formats are filtered as well.
	target := t.TempDir()
	assert.NoError(t, runDocGenerate(root, target, "--include", "internal"))
	doc, err := os.ReadFile(filepath.Join(target, "docs", "demo.md"))
	assert.NoError(t, err)
	assert.Contains(t, string(doc), "### Unused")
	assert.NotContains(t, string(doc), "### App")
	assert.NotContains(t, string(doc), "### Deep")
}

func TestDocGenerateIncludeErrors(t *testing.T) {
	root := writeDocTestPkg(t)
	cases := []struct {
		include string
		err     string
	}{
		{"missing", "invalid include path 'missing'"},
		{"root.k", "invalid include path 'root.k': " + filepath.Join(root, "root.k") + " is not a directory"},
		{"..", "invalid include path '..': " + filepath.Dir(root) + " is not inside the KCL package root " + root},
		{"../demo/../..", "is not inside the KCL package root"},
		// api has no schema of its own, they are in api/v1.
		{"api", "no schemas found in the packages selected by the include paths 'api', use 'api/...' to also include the packages in the subdirectories"},
	}
	for _, c := range cases {
		t.Run(c.include, func(t *testing.T) {
			target := t.TempDir()
			// The documents generated before are kept when an include path
			// is invalid.
			existing := filepath.Join(target, "docs", "demo.md")
			assert.NoError(t, os.MkdirAll(filepath.Dir(existing), 0755))
			assert.NoError(t, os.WriteFile(existing, []byte("# demo\n"), 0644))

			err := runDocGenerate(root, target, "--include", c.include)
			if assert.Error(t, err) {
				assert.Contains(t, err.Error(), c.err)
			}
			if c.include != "api" {
				assert.FileExists(t, existing)
			}
		})
	}

	// A package root that does not exist is reported as such, not as an
	// invalid include path.
	err := runDocGenerate(filepath.Join(root, "missing"), t.TempDir(), "--include", "api")
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "invalid file path(")
	}
}

func TestFilterDocSpec(t *testing.T) {
	schema := func(pkg string, properties map[string]*gen.KclOpenAPIType) *gen.KclOpenAPIType {
		return &gen.KclOpenAPIType{
			Type:       gen.Object,
			Properties: properties,
			KclExtensions: &gen.KclExtensions{
				XKclModelType: &gen.XKclModelType{Import: &gen.KclModelImportInfo{Package: pkg}},
			},
		}
	}
	ref := func(id string) *gen.KclOpenAPIType {
		return &gen.KclOpenAPIType{Ref: gen.SchemaId2Ref(id)}
	}
	spec := &gen.SwaggerV2Spec{
		Swagger: "2.0",
		Info:    gen.SpecInfo{Title: "demo"},
		Definitions: map[string]*gen.KclOpenAPIType{
			"api.App": schema("api", map[string]*gen.KclOpenAPIType{
				"key": {
					Type:                 gen.Object,
					AdditionalProperties: &gen.KclOpenAPIType{Type: gen.String},
					KclExtensions:        &gen.KclExtensions{XKclDictKeyType: ref("lib.Key")},
				},
				"union": {
					Type:          gen.Object,
					KclExtensions: &gen.KclExtensions{XKclUnionTypes: []*gen.KclOpenAPIType{{Type: gen.String}, ref("lib.Member")}},
				},
				"func": {
					Type: gen.Object,
					KclExtensions: &gen.KclExtensions{XKclFunctionType: &gen.XKclFunctionType{
						Params:   []*gen.KclOpenAPIType{ref("lib.Param")},
						ReturnTy: ref("lib.Return"),
					}},
				},
				// A schema of a dependency is not in the spec.
				"dep": ref("k8s.Deployment"),
			}),
			"lib.Key":    schema("lib", nil),
			"lib.Member": schema("lib", map[string]*gen.KclOpenAPIType{"next": {Type: gen.Array, Items: ref("lib.Item")}}),
			"lib.Item":   schema("lib", map[string]*gen.KclOpenAPIType{"back": ref("lib.Member")}),
			"lib.Param":  schema("lib", nil),
			"lib.Return": schema("lib", nil),
			"lib.Unused": schema("lib", nil),
		},
	}

	filtered, err := filterDocSpec(spec, []docInclude{{path: "api", pkg: "api"}})
	assert.NoError(t, err)
	ids := []string{}
	for id, schema := range filtered.Definitions {
		assert.NotNil(t, schema, id)
		ids = append(ids, id)
	}
	sort.Strings(ids)
	assert.Equal(t, []string{"api.App", "lib.Item", "lib.Key", "lib.Member", "lib.Param", "lib.Return"}, ids)
	assert.Equal(t, spec.Info, filtered.Info)
	// The spec is not modified.
	assert.Len(t, spec.Definitions, 7)

	_, err = filterDocSpec(spec, []docInclude{{path: "other/...", pkg: "other", recursive: true}})
	assert.EqualError(t, err, "no schemas found in the packages selected by the include paths 'other/...'")
}
