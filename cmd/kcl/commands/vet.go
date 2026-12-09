// Copyright The KCL Authors. All rights reserved.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/acarl005/stripansi"
	"github.com/spf13/cobra"
	"kcl-lang.io/cli/pkg/fs"
	"kcl-lang.io/cli/pkg/options"
	"kcl-lang.io/kcl-go/pkg/kcl"
	"kcl-lang.io/kcl-go/pkg/spec/gpyrpc"
	"kcl-lang.io/kcl-go/pkg/tools/validate"
)

const (
	vetDesc = `This command validates the data file using the kcl code.

The kcl code can import the external packages given by '--external'. With
'--deps', it can also import the dependencies declared in the kcl.mod of its
package, which are resolved as 'kcl run' resolves them: the dependencies that
are not cached yet are downloaded, and kcl.mod.lock is updated.
`
	vetExample = `  # Validate the JSON data using the kcl code
  kcl vet data.json code.k

  # Validate the YAML data using the kcl code
  kcl vet data.yaml code.k --format yaml

  # Validate the JSON data using the kcl code with the schema name
  kcl vet data.json code.k -s Schema

  # Validate the JSON data read from stdin using the kcl code
  cat data.json | kcl vet - code.k

  # Validate the JSON data assigned to the attribute 'person', which the kcl
  # code can refer to, e.g. 'assert person.age >= 18'
  kcl vet data.json code.k -s Person -a person

  # Validate and output results as JSON for CI/CD integration
  kcl vet data.json code.k --output json

  # Validate against a schema that imports an external KCL package
  kcl vet data.yaml schema.k -E my_pkg=./vendor/my_pkg

  # Validate against a schema that imports the dependencies declared in the
  # kcl.mod of its package, e.g. k8s added by 'kcl mod add k8s'
  kcl vet data.yaml schema.k --deps`
)

// externalPackageEntryDelimiter is the separator used inside a single
// --external flag value to split the package name from its on-disk
// path, matching the convention used by `kcl run --external`.
const externalPackageEntryDelimiter = "="

// VetOptions holds the options for the vet command.
type VetOptions struct {
	validate.ValidateOptions
	// ExternalPackagesRaw holds the raw `--external`/`-E` flag values
	// collected from the command line, each formatted as
	// `<pkg_name>=<pkg_path>`. The slice is parsed into
	// `gpyrpc.ExternalPkg` entries at validation time so that
	// empty or malformed entries can be reported with a clear error
	// rather than being silently dropped. We intentionally do not
	// round-trip through `validate.ValidateOptions.ExternalPackages`
	// so this CLI stays buildable against any released version of
	// kcl-go that already ships the stable gRPC schema.
	ExternalPackagesRaw []string
	// Deps denotes resolving the dependencies declared in the kcl.mod of the
	// package that contains the kcl code, so that the code can import them.
	Deps bool
	// Output specifies the output format: "text" (default) or "json"
	Output string
}

// VetResult represents a structured validation result for JSON output.
type VetResult struct {
	Success  bool       `json:"success"`
	ErrCount int        `json:"errCount,omitempty"`
	Errors   []VetError `json:"errors,omitempty"`
	Message  string     `json:"message,omitempty"`
}

// VetError represents a single validation error in structured format.
type VetError struct {
	ErrorType   string       `json:"errorType,omitempty"`
	File        string       `json:"file,omitempty"`
	Line        int          `json:"line,omitempty"`
	Column      int          `json:"column,omitempty"`
	Message     string       `json:"message,omitempty"`
	CodeSnippet string       `json:"codeSnippet,omitempty"`
	Schema      *SchemaError `json:"schema,omitempty"`
}

// SchemaError represents schema-related error details.
type SchemaError struct {
	Filepath string `json:"filepath,omitempty"`
	Line     int    `json:"line,omitempty"`
	Column   int    `json:"column,omitempty"`
	Details  string `json:"details,omitempty"`
}

// NewVetCmd returns the vet command.
func NewVetCmd() *cobra.Command {
	o := VetOptions{}
	cmd := &cobra.Command{
		Use:     "vet",
		Short:   "KCL validation tool",
		Long:    vetDesc,
		Example: vetExample,
		RunE: func(_ *cobra.Command, args []string) error {
			dataFile := args[0]
			codeFile := args[1]
			return doValidate(dataFile, codeFile, &o)
		},
		SilenceUsage: true,
	}

	// Two positional arguments <data_file> <kcl_file>
	cmd.Args = cobra.ExactArgs(2)
	cmd.Flags().StringVarP(&o.Schema, "schema", "s", "",
		"Specify the validate schema.")
	cmd.Flags().StringVarP(&o.AttributeName, "attribute_name", "a", "",
		"Specify the validate config attribute name, i.e. the name of the attribute that the data is assigned to, which the kcl code can refer to.")
	cmd.Flags().StringVar(&o.Format, "format", "",
		"Specify the validate data format. e.g., yaml, json. Default is json")
	// StringArrayVar (not StringSlice) keeps the value of a single flag
	// occurrence intact, so paths containing commas are preserved. See
	// https://github.com/kcl-lang/cli/issues/232.
	cmd.Flags().StringArrayVarP(&o.ExternalPackagesRaw, "external", "E", []string{},
		"Specify the mapping of package name and path where the package is located, e.g. my_pkg=./vendor/my_pkg")
	cmd.Flags().BoolVar(&o.Deps, "deps", false,
		"Resolve the dependencies declared in the kcl.mod of the package that contains the kcl code, so that the code can import them. A package given by --external takes precedence over a dependency with the same name")
	cmd.Flags().StringVar(&o.Output, "output", "text",
		"Specify the output format. e.g., text, json. Default is text")

	return cmd
}

func doValidate(dataFile, codeFile string, o *VetOptions) error {
	externalPkgs, err := parseExternalPackages(o.ExternalPackagesRaw)
	if err != nil {
		return outputResult(o.Output, false, "", err)
	}
	if o.Deps {
		// Keep the messages of the dependency downloads out of the JSON
		// result, which is the only output on stdout.
		quiet := strings.ToLower(o.Output) == "json"
		externalPkgs, err = appendModDeps(codeFile, externalPkgs, quiet)
		if err != nil {
			return outputResult(o.Output, false, "", err)
		}
	}
	if dataFile == "-" {
		// Read data from stdin.
		input, err := io.ReadAll(os.Stdin)
		if err != nil {
			return outputResult(o.Output, false, "", err)
		}
		ok, errMsg, err := validateData("", string(input), codeFile, o, externalPkgs)
		if err != nil {
			return outputResult(o.Output, false, err.Error(), nil)
		}
		return outputResult(o.Output, ok, errMsg, nil)
	}
	// Read data from files.
	dataFiles, err := fs.ExpandInputFiles([]string{dataFile}, false)
	if err != nil {
		return outputResult(o.Output, false, "", err)
	}
	for _, dataFile := range dataFiles {
		ok, errMsg, err := validateData(dataFile, "", codeFile, o, externalPkgs)
		if err != nil {
			return outputResult(o.Output, false, "", err)
		}
		if !ok {
			return outputResult(o.Output, false, errMsg, nil)
		}
	}
	return outputResult(o.Output, true, "", nil)
}

// validateData validates the data against the kcl code in codeFile. The data
// is read from dataFile, or given by data when dataFile is empty, e.g. when it
// is read from stdin.
func validateData(dataFile, data, codeFile string, o *VetOptions, externalPkgs []*gpyrpc.ExternalPkg) (ok bool, errMsg string, err error) {
	svc := kcl.Service()
	resp, err := svc.ValidateCode(&gpyrpc.ValidateCodeArgs{
		Datafile:      dataFile,
		Data:          data,
		File:          codeFile,
		Schema:        o.Schema,
		AttributeName: o.AttributeName,
		Format:        o.Format,
		ExternalPkgs:  externalPkgs,
	})
	if err != nil {
		return false, "", err
	}
	return resp.Success, resp.ErrMessage, nil
}

// parseExternalPackages converts each `--external` flag value of the
// form `pkg_name=pkg_path` into a `gpyrpc.ExternalPkg` entry ready to
// be forwarded to `ValidateCodeArgs`. Empty entries are ignored so
// that users can append a trailing separator without tripping the
// parser, matching the historical behaviour of `kcl run --external`.
// Malformed entries — those missing the separator, the package name
// or the path — are rejected so the user gets a clear error instead
// of a confusing downstream message.
func parseExternalPackages(raw []string) ([]*gpyrpc.ExternalPkg, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]*gpyrpc.ExternalPkg, 0, len(raw))
	for _, entry := range raw {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		idx := strings.Index(entry, externalPackageEntryDelimiter)
		if idx <= 0 || idx == len(entry)-1 {
			return nil, fmt.Errorf(
				"invalid --external value %q, expected '<pkg_name>=<pkg_path>'",
				entry,
			)
		}
		out = append(out, &gpyrpc.ExternalPkg{
			PkgName: strings.TrimSpace(entry[:idx]),
			PkgPath: strings.TrimSpace(entry[idx+1:]),
		})
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// appendModDeps resolves the dependencies declared in the kcl.mod of the
// package that contains codeFile, the way 'kcl run' does, and appends them
// to externalPkgs. A package given by --external, i.e. already in
// externalPkgs, takes precedence over a dependency with the same name.
// Nothing is appended when no kcl.mod is found for codeFile, or when
// codeFile does not exist, which the validation reports.
func appendModDeps(codeFile string, externalPkgs []*gpyrpc.ExternalPkg, quiet bool) ([]*gpyrpc.ExternalPkg, error) {
	if !fs.FileExists(codeFile) {
		return externalPkgs, nil
	}
	// kpm does not look for the kcl.mod above the working directory when
	// the path is relative, e.g. for 'person.k' in a subdirectory of the
	// package, so look it up from the absolute path.
	codePath, err := filepath.Abs(codeFile)
	if err != nil {
		return nil, err
	}
	depsOpt, err := options.LoadDepsFrom(codePath, quiet)
	if err != nil {
		return nil, err
	}
	given := make(map[string]bool, len(externalPkgs))
	for _, pkg := range externalPkgs {
		given[pkg.PkgName] = true
	}
	for _, dep := range depsOpt.ExternalPkgs {
		if !given[dep.PkgName] {
			externalPkgs = append(externalPkgs, dep)
		}
	}
	return externalPkgs, nil
}

// outputResult outputs the validation result in the specified format.
func outputResult(outputFormat string, success bool, errMsg string, err error) error {
	if strings.ToLower(outputFormat) == "json" {
		return outputJSON(success, errMsg, err)
	}
	// Default text output
	return outputText(success, errMsg, err)
}

// outputText outputs the validation result in text format (original behavior).
func outputText(success bool, errMsg string, err error) error {
	if err != nil {
		return err
	}
	if errMsg != "" {
		return errors.New(errMsg)
	}
	if success {
		fmt.Println("Validate success!")
	}
	return nil
}

// outputJSON outputs the validation result in JSON format.
func outputJSON(success bool, errMsg string, err error) error {
	result := VetResult{
		Success: success,
	}

	if err != nil {
		result.Errors = []VetError{{
			ErrorType: "Error",
			Message:   stripansi.Strip(err.Error()),
		}}
		result.ErrCount = 1
	} else if errMsg != "" {
		// Strip ANSI codes from the error message before parsing
		cleanErrMsg := stripansi.Strip(errMsg)
		result.Errors = parseErrorMessage(cleanErrMsg)
		result.ErrCount = len(result.Errors)
	} else if success {
		result.Message = "Validate success!"
	}

	jsonOutput, jsonErr := json.MarshalIndent(result, "", "  ")
	if jsonErr != nil {
		return jsonErr
	}
	fmt.Println(string(jsonOutput))
	return nil
}

// parseErrorMessage attempts to parse the error message into structured errors.
// KCL error format example:
//
//	EvaluationError
//	 --> path/to/file.yaml:3:9
//	  |
//	3 | app_name: "test"
//	  |         ^ Instance check failed
func parseErrorMessage(errMsg string) []VetError {
	var vetErrors []VetError

	// Pattern to match error location: --> filepath:line:column
	locationPattern := regexp.MustCompile(`-->\s*([^:]+):(\d+):(\d+)`)
	// Pattern to match error type at the start
	// Pattern to match error type at the start
	errorTypePattern := regexp.MustCompile(`^(\w+Error|\w*Exception)`)
	// Pattern to match the error message after ^
	messagePattern := regexp.MustCompile(`\^\s*(.+)$`)
	// Pattern to match code snippet (line number | code)
	snippetPattern := regexp.MustCompile(`^\s*\d+\s*\|\s*(.+)$`)

	lines := strings.Split(errMsg, "\n")

	var currentError *VetError
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line == "|" {
			continue
		}

		// Check for error type
		if matches := errorTypePattern.FindStringSubmatch(line); matches != nil {
			if currentError != nil {
				vetErrors = append(vetErrors, *currentError)
			}
			currentError = &VetError{
				ErrorType: matches[1],
			}
			continue
		}

		// Check for location
		if matches := locationPattern.FindStringSubmatch(line); matches != nil {
			if currentError == nil {
				currentError = &VetError{}
			}
			currentError.File = matches[1]
			if lineNum, err := strconv.Atoi(matches[2]); err == nil {
				currentError.Line = lineNum
			}
			if colNum, err := strconv.Atoi(matches[3]); err == nil {
				currentError.Column = colNum
			}
			continue
		}

		// Check for error message (contains ^)
		if matches := messagePattern.FindStringSubmatch(line); matches != nil {
			if currentError != nil {
				currentError.Message = strings.TrimSpace(matches[1])
			}
			continue
		}

		// Check for code snippet
		if matches := snippetPattern.FindStringSubmatch(line); matches != nil {
			if currentError != nil && currentError.CodeSnippet == "" {
				currentError.CodeSnippet = strings.TrimSpace(matches[1])
			}
			continue
		}
	}

	// Don't forget the last error
	if currentError != nil {
		vetErrors = append(vetErrors, *currentError)
	}

	// If parsing failed, return the raw message as a single error
	if len(vetErrors) == 0 {
		vetErrors = append(vetErrors, VetError{
			Message: errMsg,
		})
	}

	return vetErrors
}
