// Copyright The KCL Authors. All rights reserved.

package options

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/acarl005/stripansi"
	"github.com/pkg/errors"
	jsonfmt "kcl-lang.io/cli/pkg/format/json"
	tomlfmt "kcl-lang.io/cli/pkg/format/toml"
	xmlfmt "kcl-lang.io/cli/pkg/format/xml"
	yamlfmt "kcl-lang.io/cli/pkg/format/yaml"
	"kcl-lang.io/cli/pkg/fs"
	"kcl-lang.io/kcl-go/pkg/kcl"
	"kcl-lang.io/kpm/pkg/client"
	"kcl-lang.io/kpm/pkg/constants"
	"kcl-lang.io/kpm/pkg/downloader"
	"kcl-lang.io/kpm/pkg/opt"
	pkg "kcl-lang.io/kpm/pkg/package"
	"kcl-lang.io/kpm/pkg/runner"
	"kcl-lang.io/kpm/pkg/utils"
)

const (
	DefaultSettingsFile = "kcl.yaml"
)

// RunOptions is a struct that holds the options for the run command.
type RunOptions struct {
	// Entries is the list of the kcl code entry including filepath, folder, OCI package, etc.
	Entries []string
	// Output is the result output filepath. Default is os.Stdout.
	Output string
	// SourcemapOutput is the filepath of the Source Map v3 document that maps
	// the YAML output back to the KCL source. Empty means no source map.
	SourcemapOutput string
	// Settings is the list of kcl setting files including all of the CLI config.
	Settings []string
	// Arguments is the list of top level dynamic arguments for the kcl option function, e.g., env="prod"
	Arguments []string
	// Overrides is the list of override paths and values, e.g., app.image="v2"
	Overrides []string
	// PathSelectors is the list of path selectors to select output result, e.g., a.b.c
	PathSelectors []string
	// ExternalPackages denotes the list of external packages, e.g., k8s=./vendor/k8s
	ExternalPackages []string
	// NoStyle denotes disabling the output information style and color.
	NoStyle bool
	// Quiet denotes disabling all the output information.
	Quiet bool
	// InsecureSkipTLSverify denotes skipping the TLS verification.
	InsecureSkipTLSverify bool
	// Vendor denotes running kcl in the vendor mode.
	Vendor bool
	// SortKeys denotes sorting the output result keys, e.g., `{b = 1, a = 2} => {a = 2, b = 1}`.
	SortKeys bool
	// ShowHidden denotes output the hidden attribute in the result.
	ShowHidden bool
	// DisableNone denotes running kcl and disable dumping None values.
	DisableNone bool
	// Debug denotes running kcl in debug mode.
	Debug bool
	// StrictRangeCheck performs the 32-bit strict numeric range checks on numbers.
	StrictRangeCheck bool
	// Git Url is the package url of the Git artifact.
	Git string
	// Oci Url is the package url of the OCI artifact.
	Oci string
	// Tag is the package tag of the OCI or Git artifact.
	Tag string
	// Commit is the package commit of the Git artifact.
	Commit string
	// Branch is the package branch of the Git artifact.
	Branch string
	// NoCache denotes downloading the remote (OCI or Git) package again
	// instead of reusing the copy cached by a previous run.
	NoCache bool
	// CompileOnly is used to check a local package and all of its dependencies for errors.
	CompileOnly bool
	// Format is the output type, e.g., Json, Yaml, Toml etc. Default is Yaml.
	Format string
	// ErrorFormat is the diagnostic output format, e.g., pretty, short, arcanist, sarif.
	ErrorFormat string
	// Writer is used to output the run result. Default is os.Stdout.
	Writer io.Writer
	// ModSpec is the module spec for the KCL module.
	ModSpec *downloader.ModSpec
	// Force is used to force push the package to the registry.
	Force bool
}

// NewRunOptions returns a new instance of RunOptions with default values.
func NewRunOptions() *RunOptions {
	return &RunOptions{
		Writer: os.Stdout,
		Format: Yaml,
	}
}

// Run runs the kcl run command with options.
func (o *RunOptions) Run() error {
	var result *kcl.KCLResultList
	var err error
	cli, err := client.NewKpmClient()
	if err != nil {
		return err
	}
	if o.Quiet {
		cli.SetLogWriter(nil)
	}
	cli.SetInsecureSkipTLSverify(o.InsecureSkipTLSverify)
	// Acquire the lock of the package cache.
	err = cli.AcquirePackageCacheLock()
	if err != nil {
		return err
	}
	defer func() {
		// release the lock of the package cache after the function returns.
		releaseErr := cli.ReleasePackageCacheLock()
		if releaseErr != nil && err == nil {
			err = releaseErr
		}
	}()
	// Generate temp entries from os.Stdin
	tempEntries := []string{}
	for i, entry := range o.Entries {
		if entry == "-" {
			entry, err := fs.GenTempFileFromStdin()
			if err != nil {
				return err
			}
			tempEntries = append(tempEntries, entry)
			o.Entries[i] = entry
		}
	}

	opts := []client.RunOption{
		client.WithRunSourceUrls(o.Entries),
		client.WithSettingFiles(o.Settings),
		client.WithArguments(o.Arguments),
		client.WithOverrides(o.Overrides, o.Debug),
		client.WithPathSelectors(o.PathSelectors),
		client.WithExternalPkgs(o.ExternalPackages),
		client.WithVendor(o.Vendor),
		client.WithSortKeys(o.SortKeys),
		client.WithShowHidden(o.ShowHidden),
		client.WithDisableNone(o.DisableNone),
		client.WithDebug(o.Debug),
		client.WithStrictRange(o.StrictRangeCheck),
		client.WithCompileOnly(o.CompileOnly),
		client.WithSourcemapOutput(o.SourcemapOutput),
		client.WithLogger(os.Stdout),
	}
	if o.ErrorFormat != "" {
		opts = append(opts, client.WithErrorFormat(o.ErrorFormat))
	}
	// Only opt out explicitly: without the flag, kpm caches remote packages
	// unless the KPM_RUN_NO_CACHE environment variable is set.
	if o.NoCache {
		opts = append(opts, client.WithRunNoCache())
	}
	// The XML output writes the schema attributes decorated with
	// `@info(type="attr")` as attributes of the element of their schema
	// instance, so ask the runtime to list them in the `__kcl_info_meta__`
	// marker of the instance. The other formats would print the marker.
	if strings.ToLower(o.Format) == Xml {
		opts = append(opts, withAttributeMetadata())
	}

	if o.ModSpec != nil {
		opts = append(opts, client.WithRunModSpec(o.ModSpec))
	}

	result, err = cli.Run(opts...)

	if err != nil {
		if o.NoStyle {
			err = errors.New(stripansi.Strip(err.Error()))
		}
		return err
	}
	// Remove temp entries
	for _, entry := range tempEntries {
		_ = os.Remove(entry)
	}
	if err := o.writeResult(result); err != nil {
		return err
	}
	return o.writeSourcemap(result)
}

// withAttributeMetadata asks the runtime to add the `__kcl_info_meta__`
// marker to the schema instances in the results, which lists the attributes
// of the instance decorated with `@info(type="attr")`. kpm has no run option
// for the flag, and keeps it when it merges the options of the CLI with the
// ones of kcl.mod and kcl.yaml.
func withAttributeMetadata() client.RunOption {
	return func(ro *client.RunOptions) error {
		if ro.Option == nil {
			ro.Option = kcl.NewOption()
		}
		ro.Merge(kcl.WithEmitAttributeMetadata(true))
		return nil
	}
}

// Complete completes the options based on the provided arguments.
func (o *RunOptions) Complete(args []string) error {
	if len(o.Git) != 0 {
		gitUrl, err := url.Parse(o.Git)
		if err != nil {
			return err
		}
		if gitUrl.Scheme == constants.HttpsScheme || gitUrl.Scheme == constants.HttpScheme {
			gitUrl.Scheme = constants.GitScheme
		}
		query := gitUrl.Query()
		if o.Tag != "" {
			query.Set("tag", o.Tag)
		}
		if o.Commit != "" {
			query.Set("commit", o.Commit)
		}
		if o.Branch != "" {
			query.Set("branch", o.Branch)
		}
		gitUrl.RawQuery = query.Encode()
		o.Entries = append(o.Entries, gitUrl.String())
	}

	if len(o.Oci) != 0 {
		ociUrl, err := url.Parse(o.Oci)
		if err != nil {
			return err
		}
		if ociUrl.Scheme == constants.HttpsScheme || ociUrl.Scheme == constants.HttpScheme {
			ociUrl.Scheme = constants.OciScheme
		}
		query := ociUrl.Query()
		if o.Tag != "" {
			query.Set("tag", o.Tag)
		}
		ociUrl.RawQuery = query.Encode()
		o.Entries = append(o.Entries, ociUrl.String())
	}

	for _, arg := range args {
		if arg == "-" {
			o.Entries = append(o.Entries, arg)
			continue
		}

		modSpec := downloader.ModSpec{}
		err := modSpec.FromString(arg)
		// If the arg is an existing file or directory, is written as a path or
		// is not a Mod Spec, parse it as other source. A path that does not
		// exist is still an entry, so that it is reported as a missing file
		// instead of being taken for a package name.
		if utils.DirExists(arg) || isPathArg(arg) || err != nil {
			argUrl, err := url.Parse(arg)
			if err != nil {
				return err
			}
			query := argUrl.Query()
			if o.Tag != "" {
				query.Set("tag", o.Tag)
			}
			if o.Commit != "" {
				query.Set("commit", o.Commit)
			}
			if o.Branch != "" {
				query.Set("branch", o.Branch)
			}
			argUrl.RawQuery = query.Encode()
			o.Entries = append(o.Entries, argUrl.String())
		} else {
			o.ModSpec = &modSpec
		}
	}
	return nil
}

// isPathArg reports whether the arg is written as a local path, i.e. it names
// a KCL file or a package tar, or it contains a path separator. A package
// name such as 'sub' or 'sub:0.0.1' is never written that way.
func isPathArg(arg string) bool {
	switch filepath.Ext(arg) {
	case constants.KFilePathSuffix, constants.TarPathSuffix, constants.TgzPathSuffix:
		return true
	}
	return strings.ContainsRune(arg, '/') || strings.ContainsRune(arg, filepath.Separator)
}

// Validate validates the options.
func (o *RunOptions) Validate() error {

	if len(o.Tag) != 0 || len(o.Commit) != 0 || len(o.Branch) != 0 {
		// Tag, commit, and branch are only valid with a single module.
		if len(o.Entries) > 1 {
			return fmt.Errorf("cannot specify tag, commit, or branch with multiple modules %s", o.Entries)
		}

		// Tag, commit, and branch must be specified with a module.
		if len(o.Entries) == 0 {
			return fmt.Errorf("cannot specify tag, commit, or branch without modules")
		}

		// Check that only one of tag, commit, or branch is specified
		specCount := 0
		if len(o.Tag) != 0 {
			specCount++
		}
		if len(o.Commit) != 0 {
			specCount++
		}
		if len(o.Branch) != 0 {
			specCount++
		}
		if specCount > 1 {
			return fmt.Errorf("only one of tag, commit, or branch can be specified")
		}
	}

	if len(o.Git) != 0 || len(o.Oci) != 0 {
		if len(o.Entries) > 1 {
			return fmt.Errorf("cannot specify multiple KCL modules %s", o.Entries)
		}
	}

	// A package name selects a package of the module given by an entry,
	// e.g. 'kcl run sub --oci <url>', so it cannot be used on its own.
	if o.ModSpec != nil && len(o.Entries) == 0 {
		spec := o.ModSpec.Name
		if o.ModSpec.Version != "" {
			spec += ":" + o.ModSpec.Version
		}
		return fmt.Errorf("cannot find the file or directory '%s', and a package name requires a module given by a URL, --oci or --git", spec)
	}

	if o.Format != "" && strings.ToLower(o.Format) != Json && strings.ToLower(o.Format) != Yaml && strings.ToLower(o.Format) != Toml && strings.ToLower(o.Format) != Xml {
		return fmt.Errorf("invalid output format, expected %v, got %v", []string{Json, Yaml, Toml, Xml}, o.Format)
	}
	// The source map indexes the lines of the YAML output, so it does not
	// match the output converted to another format.
	if o.SourcemapOutput != "" && o.Format != "" && strings.ToLower(o.Format) != Yaml {
		return fmt.Errorf("cannot specify a source map with the %s output format, the source map only maps the yaml output", o.Format)
	}
	for _, setting := range o.Settings {
		if _, err := os.Stat(setting); err != nil {
			return fmt.Errorf("failed to load '%s', no such file or directory", setting)
		}
	}
	return nil
}

func (o *RunOptions) writeResult(result *kcl.KCLResultList) error {
	if result == nil {
		return nil
	}

	yamlResult := result.GetRawYamlResult()
	// Check if the result is a YAML Stream (contains multiple documents separated by ---)
	isYAMLStream := yamlfmt.IsStream(yamlResult)

	var output []byte
	var err error

	if strings.ToLower(o.Format) == Json {
		if isYAMLStream {
			output, err = jsonfmt.Stream(yamlResult)
		} else {
			output, err = jsonfmt.Single(result)
		}
	} else if strings.ToLower(o.Format) == Toml {
		if isYAMLStream {
			output, err = tomlfmt.Stream(yamlResult, o.SortKeys)
		} else {
			output, err = tomlfmt.Single(yamlResult, o.SortKeys)
		}
	} else if strings.ToLower(o.Format) == Xml {
		if isYAMLStream {
			output, err = xmlfmt.Stream(yamlResult, o.SortKeys)
		} else {
			output, err = xmlfmt.Single(yamlResult, o.SortKeys)
		}
	} else {
		// Both considering the raw YAML format and the YAML stream format that contains the `---` separator.
		output = []byte(yamlResult + "\n")
	}

	if err != nil {
		return err
	}

	if o.Output == "" {
		_, err := o.Writer.Write(output)
		if err != nil {
			return err
		}
	} else {
		file, err := os.OpenFile(o.Output, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0744)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = file.Write(output)
		if err != nil {
			return err
		}
	}
	return nil
}

// writeSourcemap writes the Source Map v3 document that the runtime generated
// for the YAML output to the SourcemapOutput path. Nothing is written when the
// runtime generated no document, e.g. for a compile-only run.
func (o *RunOptions) writeSourcemap(result *kcl.KCLResultList) error {
	if o.SourcemapOutput == "" || result == nil {
		return nil
	}
	sourcemap := result.GetSourcemap()
	if sourcemap == "" {
		return nil
	}
	return os.WriteFile(o.SourcemapOutput, []byte(sourcemap), 0644)
}

// CompileOptionFromCli will parse the kcl options from the cli options.
func CompileOptionFromCli(o *RunOptions) *opt.CompileOptions {
	opts := opt.DefaultCompileOptions()

	// <input>
	opts.ExtendEntries(o.Entries)

	// --setting, -Y
	if len(o.Settings) != 0 {
		for _, sPath := range o.Settings {
			opts.Merge(kcl.WithSettings(sPath))
		}
		opts.SetHasSettingsYaml(true)
	} else if fs.FileExists(DefaultSettingsFile) {
		// If exists default kcl.yaml, load it.
		opts.Merge(kcl.WithSettings(DefaultSettingsFile))
		opts.SetHasSettingsYaml(true)
	}

	// --argument, -D
	if len(o.Arguments) != 0 {
		for _, arg := range o.Arguments {
			opts.Merge(kcl.WithOptions(arg))
		}
	}

	// --overrides, -O
	if len(o.Overrides) != 0 {
		opts.Merge(kcl.WithOverrides(o.Overrides...))
		if o.Debug {
			opts.PrintOverrideAst = true
		}
	}

	// --path_selector, -S
	if len(o.PathSelectors) != 0 {
		opts.Merge(kcl.WithSelectors(o.PathSelectors...))
	}

	// --debug, -d
	if o.Debug {
		opts.Debug = 1
	}

	// --disable_none, -n
	opts.Merge(kcl.WithDisableNone(o.DisableNone))

	// --external, -E
	opts.Merge(kcl.WithExternalPkgs(o.ExternalPackages...))

	// --sort_keys, -k
	opts.Merge(kcl.WithSortKeys(o.SortKeys))

	// --show_hidden, -H
	opts.Merge(kcl.WithShowHidden(o.ShowHidden))

	// --strict_range_check, -r
	opts.StrictRangeCheck = o.StrictRangeCheck

	// --error_format
	if o.ErrorFormat != "" {
		opts.Merge(kcl.WithErrorFormat(o.ErrorFormat))
	}

	opts.CompileOnly = o.CompileOnly

	// --vendor
	opts.SetVendor(o.Vendor)

	// Set logger to stdout to show the kcl values of the print function.
	opts.Merge(kcl.WithLogger(os.Stdout))

	return opts
}

// LoadDepsFrom parses the kcl external package option from a path.
// It will find `kcl.mod` recursively from the path, resolve deps
// in the `kcl.mod` and return the option. If not found, return the
// empty option.
//
// Only the `[dependencies]` of the `kcl.mod` are resolved. Use
// LoadAllDepsFrom to also resolve its `[dev_dependencies]`.
func LoadDepsFrom(path string, quiet bool) (*kcl.Option, error) {
	return LoadAllDepsFrom(path, quiet, false)
}

// LoadAllDepsFrom is like LoadDepsFrom, but when includeDevDeps is true it
// also resolves the `[dev_dependencies]` of the `kcl.mod`, i.e. the packages
// that are only imported by the test files of the package. A regular
// dependency wins over a dev dependency with the same name.
func LoadAllDepsFrom(path string, quiet, includeDevDeps bool) (*kcl.Option, error) {
	o := kcl.NewOption()
	entry, errEvent := runner.FindRunEntryFrom([]string{path})
	if errEvent != nil {
		return o, errEvent
	}
	if entry.IsLocalFileWithKclMod() {
		cli, err := client.NewKpmClient()
		if err != nil {
			return o, err
		}
		if quiet {
			cli.SetLogWriter(nil)
		}
		pkg, err := pkg.LoadKclPkg(entry.PackageSource())
		if err != nil {
			return o, err
		}
		depsMap, err := cli.ResolveAllDepsIntoMap(pkg, includeDevDeps)
		if err != nil {
			return o, err
		}
		for depName, depPath := range depsMap {
			o.Merge(kcl.WithExternalPkgs(fmt.Sprintf("%s=%s", depName, depPath)))
		}
	}
	return o, nil
}
