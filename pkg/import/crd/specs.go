package crd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	crdGen "kcl-lang.io/kcl-openapi/pkg/kube_resource/generator"
)

// Spec is a temporary OpenAPI spec file generated from CRD files.
type Spec struct {
	// Files are the CRD files that the spec is generated from.
	Files []string
	// Path is the path of the spec file.
	Path string

	// definitions are the definitions of the spec, one for each version of a
	// CRD, by their name '<group>.<version>.<kind>'.
	definitions map[string]json.RawMessage
}

// GetSpecs generates the OpenAPI specs of the CRD files, which the caller has
// to remove. When some of the files can't be converted, it returns the specs
// of the others and the errors.
//
// The KCL schemas of a CRD are named after its kind and version, and the names
// only include its group when another CRD in the same spec has the same kind
// and version. So the files with such CRDs share a spec, or else the schemas
// of the last file would overwrite the ones of the other files. All the other
// files get their own spec, because the time to generate the schemas of a spec
// grows much faster than its size.
func GetSpecs(files []string) ([]*Spec, error) {
	var specs []*Spec
	var errs []error
	for _, file := range files {
		paths, err := crdGen.GetSpecs(&crdGen.GenOpts{Spec: file})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, path := range paths {
			spec := &Spec{Files: []string{file}, Path: path}
			if err := spec.load(); err != nil {
				spec.Remove()
				errs = append(errs, err)
				continue
			}
			specs = addSpec(specs, spec)
		}
	}
	for _, spec := range specs {
		if len(spec.Files) > 1 {
			if err := spec.store(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return specs, errors.Join(errs...)
}

// addSpec adds the spec to specs, merged with the ones that have a definition
// with the same kind and version.
func addSpec(specs []*Spec, spec *Spec) []*Spec {
	var merged *Spec
	var others []*Spec
	for _, s := range append(specs, spec) {
		switch {
		case s != spec && !s.overlaps(spec):
			others = append(others, s)
		case merged == nil:
			merged = s
		default:
			merged.merge(s)
		}
	}
	return append(others, merged)
}

// Remove removes the files of the spec.
func (s *Spec) Remove() {
	// The spec file is in a temporary directory of its own, next to the
	// k8s.json that its definitions refer to. Remove only these two files, so
	// that nothing else is lost if kcl-openapi chooses another directory.
	dir := filepath.Dir(s.Path)
	os.Remove(s.Path)
	os.Remove(filepath.Join(dir, "k8s.json"))
	os.Remove(dir)
}

// overlaps reports whether s and other have a definition with the same kind
// and version.
func (s *Spec) overlaps(other *Spec) bool {
	kinds := make(map[string]bool, len(s.definitions))
	for name := range s.definitions {
		kinds[versionAndKind(name)] = true
	}
	for name := range other.definitions {
		if kinds[versionAndKind(name)] {
			return true
		}
	}
	return false
}

// merge moves the files and the definitions of other to s.
func (s *Spec) merge(other *Spec) {
	s.Files = append(s.Files, other.Files...)
	for name, definition := range other.definitions {
		s.definitions[name] = definition
	}
	other.Remove()
}

// load reads the definitions from the spec file.
func (s *Spec) load() error {
	content, err := os.ReadFile(s.Path)
	if err != nil {
		return err
	}
	var doc struct {
		Definitions map[string]json.RawMessage `json:"definitions"`
	}
	if err := json.Unmarshal(content, &doc); err != nil {
		return err
	}
	s.definitions = doc.Definitions
	return nil
}

// store writes the definitions to the spec file. The other fields of the spec
// stay as they are.
func (s *Spec) store() error {
	content, err := os.ReadFile(s.Path)
	if err != nil {
		return err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(content, &doc); err != nil {
		return err
	}
	if doc["definitions"], err = json.Marshal(s.definitions); err != nil {
		return err
	}
	if content, err = json.Marshal(doc); err != nil {
		return err
	}
	return os.WriteFile(s.Path, content, 0600)
}

// versionAndKind returns the version and the kind of the definition named
// '<group>.<version>.<kind>' in lower case, as the files of schemas whose names
// only differ in case can have the same name.
func versionAndKind(name string) string {
	parts := strings.Split(strings.ToLower(name), ".")
	return strings.Join(parts[max(len(parts)-2, 0):], ".")
}
