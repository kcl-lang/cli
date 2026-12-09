// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"kcl-lang.io/kcl-go/pkg/tools/gen"
	"kcl-lang.io/kpm/pkg/api"
)

const (
	docDesc = `This command shows documentation for KCL modules or symbols.
`
	docExample = `  # Generate document for current package
  kcl doc generate`

	docGenDesc = `This command generates documents for KCL modules.

By default, the documents describe all the schemas of the module. With
'--include', they only describe the schemas of the selected packages and the
schemas that those refer to. A path selects the package in that directory,
relative to the KCL package root, and a path that ends with '/...' also selects
the packages in its subdirectories, e.g. 'api/...'.
`
	docGenExample = `  # Generate Markdown document for current package
  kcl doc generate

  # Generate Markdown document for current package and escape the HTML symbols | to \|, \n to <br>, etc.
  kcl doc generate --escape-html

  # Generate Html document for current package
  kcl doc generate --format html

  # Generate a JSON Schema document for each schema of current package
  kcl doc generate --format json-schema

  # Generate JSON Schema documents for the schemas in the api directory and its
  # subdirectories, and for the schemas that they refer to
  kcl doc generate --format json-schema --include api/...

  # Generate Markdown document for specific package
  kcl doc generate --file-path <package path>

  # Generate Markdown document for specific package to a <target directory>
  kcl doc generate --file-path <package path> --target <target directory>`
)

// NewDocCmd returns the doc command.
func NewDocCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "doc",
		Short:        "KCL document tool",
		Long:         docDesc,
		Example:      docExample,
		SilenceUsage: true,
		Aliases:      []string{"d"},
	}

	cmd.AddCommand(NewDocGenerateCmd())

	return cmd
}

// NewDocGenerateCmd returns the doc generate command.
func NewDocGenerateCmd() *cobra.Command {
	o := gen.GenOpts{}
	var includePaths []string
	cmd := &cobra.Command{
		Use:     "generate",
		Short:   "Generates documents from code and examples",
		Long:    docGenDesc,
		Example: docGenExample,
		RunE: func(*cobra.Command, []string) error {
			// Check the include paths first: ValidateComplete removes the
			// docs directory under the target directory.
			includes, err := resolveDocIncludes(o.Path, includePaths)
			if err != nil {
				return err
			}

			genContext, err := o.ValidateComplete()
			if err != nil {
				fmt.Println(fmt.Errorf("generate failed: %s", err))
				return err
			}

			pkg, err := api.GetKclPackage(genContext.PackagePath)
			if err != nil {
				return err
			}
			spec, err := pkg.ExportSwaggerV2Spec()
			if err != nil {
				return err
			}
			if len(includes) > 0 {
				spec, err = filterDocSpec(spec, includes)
				if err != nil {
					return err
				}
			}
			err = genContext.RenderSwaggerV2(spec)
			if err != nil {
				fmt.Println(fmt.Errorf("doc generate failed: %s", err))
				return err
			} else {
				fmt.Printf("doc generate complete and check generated docs in %s\n", genContext.Target)
				return nil
			}
		},
		Aliases:      []string{"gen", "g"},
		SilenceUsage: true,
	}

	cmd.Flags().StringVar(&o.Path, "file-path", "",
		`Relative or absolute path to the KCL package root when running kcl-doc command from
outside of the KCL package root directory.
If not specified, the current work directory will be used as the KCL package root.`)
	cmd.Flags().StringVar(&o.Format, "format", string(gen.Markdown),
		`The document format to generate. Supported values: md, html, openapi, json-schema (a <schema>.schema.json file for each schema).`)
	cmd.Flags().StringVar(&o.Target, "target", "",
		`If not specified, the current work directory will be used. A docs/ folder will be created under the target directory.`)
	cmd.Flags().StringVar(&o.TemplateDir, "template", "",
		`The template directory based on the KCL package root. If not specified, the built-in templates will be used.`)
	cmd.Flags().BoolVar(&o.IgnoreDeprecated, "ignore-deprecated", false,
		`Do not generate documentation for deprecated schemas.`)
	cmd.Flags().BoolVar(&o.EscapeHtml, "escape-html", false,
		`Whether to escape html symbols when the output format is markdown. Always scape when the output format is html. Default to false.`)
	cmd.Flags().StringArrayVar(&includePaths, "include", []string{},
		`Only generate documents for the schemas of the package in this directory, relative to the KCL package root, and for the schemas that they refer to. A path that ends with '/...' also includes the packages in its subdirectories. Can be repeated.`)

	return cmd
}

// docInclude selects the schemas of a package for 'kcl doc generate
// --include'. A package is named by the dotted path of its directory relative
// to the package root, e.g. 'api.v1' for 'api/v1', and the root package by "".
type docInclude struct {
	// path is the include path given on the command line.
	path string
	// pkg is the name of the selected package.
	pkg string
	// recursive selects the sub-packages of pkg as well.
	recursive bool
}

// selects reports whether the include selects the package named pkg.
func (i docInclude) selects(pkg string) bool {
	if pkg == i.pkg {
		return true
	}
	return i.recursive && (i.pkg == "" || strings.HasPrefix(pkg, i.pkg+"."))
}

// resolveDocIncludes resolves the include paths against the KCL package root
// at pkgPath, the current directory when it is empty. A path must name a
// directory inside the package root, optionally followed by '/...'.
//
// It returns no includes when the package root does not exist, and leaves the
// error to gen.GenOpts.ValidateComplete.
func resolveDocIncludes(pkgPath string, paths []string) ([]docInclude, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	root, err := filepath.Abs(pkgPath)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(root); err != nil {
		return nil, nil
	}
	includes := make([]docInclude, 0, len(paths))
	for _, path := range paths {
		dir, recursive := filepath.Clean(path), false
		if filepath.Base(dir) == "..." {
			dir, recursive = filepath.Dir(dir), true
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		info, err := os.Stat(dir)
		if err != nil {
			return nil, fmt.Errorf("invalid include path '%s': %w", path, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("invalid include path '%s': %s is not a directory", path, dir)
		}
		rel, err := filepath.Rel(root, dir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("invalid include path '%s': %s is not inside the KCL package root %s", path, dir, root)
		}
		pkg := ""
		if rel != "." {
			pkg = strings.ReplaceAll(filepath.ToSlash(rel), "/", ".")
		}
		includes = append(includes, docInclude{path: path, pkg: pkg, recursive: recursive})
	}
	return includes, nil
}

// filterDocSpec returns a copy of the spec with the schemas of the packages
// selected by the includes, and the schemas of the spec that those refer to,
// directly or through other schemas. It fails when the includes select no
// schema at all.
//
// gen.GenContext.RenderSwaggerV2 renders every schema of the spec. Only
// gen.GenContext.GenDoc applies gen.GenOpts.IncludePaths, and the command
// cannot use it because it does not resolve the dependencies of the package.
func filterDocSpec(spec *gen.SwaggerV2Spec, includes []docInclude) (*gen.SwaggerV2Spec, error) {
	keep := map[string]bool{}
	var pending []string
	for id, schema := range spec.Definitions {
		pkg, ok := docSchemaPackage(schema)
		if !ok {
			continue
		}
		for _, include := range includes {
			if include.selects(pkg) {
				keep[id] = true
				pending = append(pending, id)
				break
			}
		}
	}
	if len(keep) == 0 {
		return nil, noDocSchemaError(includes)
	}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		visitDocSchemaRefs(spec.Definitions[id], func(ref string) {
			// The schemas of the dependencies are not in the spec, so the
			// references to them are skipped.
			if _, ok := spec.Definitions[ref]; ok && !keep[ref] {
				keep[ref] = true
				pending = append(pending, ref)
			}
		})
	}
	filtered := *spec
	filtered.Definitions = make(map[string]*gen.KclOpenAPIType, len(keep))
	for id := range keep {
		filtered.Definitions[id] = spec.Definitions[id]
	}
	return &filtered, nil
}

// noDocSchemaError returns the error for includes that select no schema. A
// path without '/...' selects the package in that directory only, so the hint
// suggests the recursive form for the first such path.
func noDocSchemaError(includes []docInclude) error {
	paths := make([]string, len(includes))
	for i, include := range includes {
		paths[i] = "'" + include.path + "'"
	}
	msg := fmt.Sprintf("no schemas found in the packages selected by the include paths %s", strings.Join(paths, ", "))
	for _, include := range includes {
		if !include.recursive {
			recursive := filepath.ToSlash(filepath.Join(include.path, "..."))
			if recursive == "..." {
				recursive = "./..."
			}
			return fmt.Errorf("%s, use '%s' to also include the packages in the subdirectories", msg, recursive)
		}
	}
	return errors.New(msg)
}

// docSchemaPackage returns the name of the package of a schema in the spec.
func docSchemaPackage(schema *gen.KclOpenAPIType) (string, bool) {
	if schema == nil || schema.KclExtensions == nil || schema.XKclModelType == nil || schema.XKclModelType.Import == nil {
		return "", false
	}
	return schema.XKclModelType.Import.Package, true
}

// visitDocSchemaRefs calls visit with the ID of each schema that the type refers
// to, including through the attribute, list item, dict key and value, union
// member and function parameter and return types.
func visitDocSchemaRefs(t *gen.KclOpenAPIType, visit func(id string)) {
	if t == nil {
		return
	}
	if t.Ref != "" {
		visit(gen.Ref2SchemaId(t.Ref))
	}
	for _, property := range t.Properties {
		visitDocSchemaRefs(property, visit)
	}
	visitDocSchemaRefs(t.Items, visit)
	visitDocSchemaRefs(t.AdditionalProperties, visit)
	visitDocSchemaRefs(t.BaseSchema, visit)
	if t.KclExtensions == nil {
		return
	}
	for _, member := range t.XKclUnionTypes {
		visitDocSchemaRefs(member, visit)
	}
	visitDocSchemaRefs(t.XKclDictKeyType, visit)
	if t.XKclFunctionType != nil {
		for _, param := range t.XKclFunctionType.Params {
			visitDocSchemaRefs(param, visit)
		}
		visitDocSchemaRefs(t.XKclFunctionType.ReturnTy, visit)
	}
}
