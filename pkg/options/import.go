// Copyright The KCL Authors. All rights reserved.

package options

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kcl-lang.io/cli/pkg/fs"
	"kcl-lang.io/cli/pkg/import/crd"
	"kcl-lang.io/kcl-go/pkg/tools/gen"
	"kcl-lang.io/kcl-openapi/pkg/swagger/generator"
)

type ImportOptions struct {
	Mode           string
	Files          []string
	Output         string
	Force          bool
	SkipValidation bool
	ModelPackage   string
	Recursive      bool
	// DataIdentifier, when non-empty, assigns the imported data to this
	// top-level KCL name: `myData = { ... }` for a document, and the list
	// of the documents for a YAML stream of several documents. Only
	// meaningful for data (json, yaml and toml modes, and the files that the
	// auto mode converts as data); schemas are generated as without it,
	// because they are `schema Foo: ...` declarations rather than data.
	DataIdentifier string
}

// NewImportOptions returns a new instance of ImportOptions with default values.
func NewImportOptions() *ImportOptions {
	return &ImportOptions{
		Mode: Auto,
	}
}

// Run runs the kcl import command with options.
func (o *ImportOptions) Run() error {
	opts := &gen.GenKclOptions{}
	mode := strings.ToLower(o.Mode)

	// Process input files, fetching URLs to temp files if needed
	processedFiles := make([]string, 0, len(o.Files))
	tempFiles := []string{}

	for _, f := range o.Files {
		if fs.IsURL(f) {
			// Fetch URL content to temp file
			tempPath, err := fs.GenTempFileFromURL(f)
			if err != nil {
				for _, tf := range tempFiles {
					os.Remove(tf)
				}
				return err
			}
			tempFiles = append(tempFiles, tempPath)
			processedFiles = append(processedFiles, tempPath)
		} else {
			processedFiles = append(processedFiles, f)
		}
	}

	// Ensure temp files are cleaned up when function returns
	defer func() {
		for _, tf := range tempFiles {
			os.Remove(tf)
		}
	}()

	files, err := fs.ExpandInputFiles(processedFiles, o.Recursive)
	if err != nil {
		return err
	}
	switch mode {
	case Json:
		opts.Mode = gen.ModeJson
	case Yaml:
		opts.Mode = gen.ModeYaml
	case Toml:
		opts.Mode = gen.ModeToml
	case GoStruct:
		opts.Mode = gen.ModeGoStruct
	case JsonSchema:
		opts.Mode = gen.ModeJsonSchema
	case TerraformSchema:
		opts.Mode = gen.ModeTerraformSchema
	case Auto:
		opts.Mode = gen.ModeAuto
	case OpenAPI:
		var errs []error
		for _, p := range files {
			if err := o.generateModels(p, !o.SkipValidation); err != nil {
				errs = append(errs, fmt.Errorf("failed to import %s: %w", p, err))
			}
		}
		return errors.Join(errs...)
	case Crd:
		return o.importCrds(files)
	default:
		return fmt.Errorf("invalid mode: %s", o.Mode)
	}

	if o.Output == "-" {
		for _, p := range files {
			if err := o.writeGenKcl(os.Stdout, p, opts); err != nil {
				return err
			}
		}
	} else {
		for _, p := range files {
			outputFile := o.Output
			if outputFile == "" {
				filenameWithExtension := filepath.Base(p)
				filename := strings.TrimSuffix(filenameWithExtension, filepath.Ext(filenameWithExtension))
				outputFile = fmt.Sprintf("%s.k", filename)
			}
			if _, err := os.Stat(outputFile); err == nil && !o.Force {
				return fmt.Errorf("output file already exist, use --force to overwrite: %s", outputFile)
			}
			// Generate the code before the output file is created, so that a
			// file that cannot be converted leaves no empty output file.
			var code bytes.Buffer
			if err := o.writeGenKcl(&code, p, opts); err != nil {
				return err
			}
			if err := os.WriteFile(outputFile, code.Bytes(), 0644); err != nil {
				return fmt.Errorf("failed to create output file: %s", outputFile)
			}
		}
	}
	return nil
}

// importCrds generates the KCL models of the CRD files and groups them by API
// version. A file that can't be converted doesn't keep the others from being
// imported.
func (o *ImportOptions) importCrds(files []string) error {
	specs, err := crd.GetSpecs(files)
	errs := []error{err}
	imported := 0
	for _, spec := range specs {
		// Do not validate the spec, because it is generated from the CRDs.
		if err := o.generateModels(spec.Path, false); err != nil {
			errs = append(errs, fmt.Errorf("failed to import %s: %w", strings.Join(spec.Files, ", "), err))
		} else {
			imported++
		}
		spec.Remove()
	}
	if imported > 0 {
		errs = append(errs, crd.GroupByKclFiles(o.modelsTarget(), o.ModelPackage))
	} else if len(specs) == 0 && err == nil {
		errs = append(errs, fmt.Errorf("no CRD found in %s", strings.Join(o.Files, ", ")))
	}
	return errors.Join(errs...)
}

// generateModels generates the KCL models of the OpenAPI spec file.
func (o *ImportOptions) generateModels(spec string, validate bool) error {
	opts := &generator.GenOpts{
		Spec:         spec,
		Target:       o.modelsTarget(),
		ValidateSpec: validate,
		ModelPackage: o.ModelPackage,
	}
	// Set default configurations
	if err := opts.EnsureDefaults(); err != nil {
		return err
	}
	return generator.Generate(opts)
}

// modelsTarget returns the directory that the package of the models is
// generated in.
func (o *ImportOptions) modelsTarget() string {
	if o.Output != "" {
		return o.Output
	}
	return "."
}

const (
	// yamlStreamImport, yamlStreamItems and yamlStreamOutput are the lines
	// of the code that gen.GenKcl generates for a YAML stream of several
	// documents, which assigns the documents to 'items' and writes them out
	// as a YAML stream.
	yamlStreamImport = "import manifests\n"
	yamlStreamItems  = "items = "
	yamlStreamOutput = "manifests.yaml_stream(items)\n"
)

// writeGenKcl generates the KCL code for the input file and writes it to w.
// With DataIdentifier, the data of a JSON, YAML or TOML file is assigned to
// that name, so that other KCL files can refer to it, see assignData. The
// schema modes (jsonschema, gostruct, ...) and the files that the auto mode
// converts to schemas, e.g. a JSON Schema next to a data file, are left as
// they are, because their code declares schemas rather than data.
func (o *ImportOptions) writeGenKcl(w io.Writer, input string, opts *gen.GenKclOptions) error {
	mode := strings.ToLower(o.Mode)
	if o.DataIdentifier == "" || (mode != Json && mode != Yaml && mode != Toml && mode != Auto) {
		return gen.GenKcl(w, input, nil, opts)
	}
	var buf bytes.Buffer
	if err := gen.GenKcl(&buf, input, nil, opts); err != nil {
		return err
	}
	code, ok := assignData(buf.String(), o.DataIdentifier)
	if !ok && mode != Auto {
		return fmt.Errorf("kcl import: data literal not found in generated source")
	}
	_, err := io.WriteString(w, code)
	return err
}

// assignData assigns the data of code, the KCL code that gen.GenKcl generates
// for a data file, to name, and reports whether code has data to assign. The
// code of a document is a config expression, '{ ... }', which becomes
// 'name = { ... }' with the same indentation. The code of a YAML stream of
// several documents assigns the list of the documents to 'items' and writes
// them out with manifests.yaml_stream(items). Then the list is assigned to
// name instead, and the stream is not written: a module that calls
// manifests.yaml_stream replaces the output of every program that imports it,
// so the data could not be referred to from other KCL files. Code without data,
// e.g. schemas, is returned unchanged.
//
// Only the first lines of code after the docstring at the top are looked at,
// because the lines of a multi-line string, of the data or of the default
// value of a schema attribute, can start in the first column.
func assignData(code, name string) (string, bool) {
	lines := strings.SplitAfter(code, "\n")
	i := skipBlankLines(lines, skipDocstring(lines, 0))
	switch {
	case i < len(lines) && strings.HasPrefix(lines[i], "{"):
		lines[i] = name + " = " + lines[i]
		return strings.Join(lines, ""), true
	case i < len(lines) && lines[i] == yamlStreamImport && strings.HasSuffix(code, "\n"+yamlStreamOutput):
		j := skipBlankLines(lines, i+1)
		if j == len(lines) || !strings.HasPrefix(lines[j], yamlStreamItems) {
			return code, false
		}
		lines[j] = name + " = " + strings.TrimPrefix(lines[j], yamlStreamItems)
		// Drop the import and the call, which is the last line and is
		// followed by the empty string after the last newline.
		lines = append(lines[:i], lines[i+1:len(lines)-2]...)
		return strings.Join(lines, ""), true
	}
	return code, false
}

// skipDocstring returns the index of the line after the docstring that starts
// on line i, or i if no docstring starts there.
func skipDocstring(lines []string, i int) int {
	if i >= len(lines) || lines[i] != `"""`+"\n" {
		return i
	}
	for j := i + 1; j < len(lines); j++ {
		if lines[j] == `"""`+"\n" {
			return j + 1
		}
	}
	return i
}

// skipBlankLines returns the index of the first line from line i on that is
// not blank.
func skipBlankLines(lines []string, i int) int {
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	return i
}
