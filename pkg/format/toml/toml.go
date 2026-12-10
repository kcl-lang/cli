// Copyright The KCL Authors. All rights reserved.

package toml

import (
	"bytes"
	"fmt"

	"github.com/goccy/go-yaml"
	yamlformat "kcl-lang.io/cli/pkg/format/yaml"
	"kcl-lang.io/kcl-go/pkg/3rdparty/toml"
	"kcl-lang.io/kcl-go/pkg/tools/gen"
)

// Single converts a single KCL result to TOML format.
func Single(yamlResult string, sortKeys bool) ([]byte, error) {
	var out []byte
	var err error
	if sortKeys {
		yamlData := make(map[string]any)
		if err := yaml.UnmarshalWithOptions([]byte(yamlResult), &yamlData); err != nil {
			return nil, err
		}
		out, err = toml.Marshal(&yamlData)
	} else {
		yamlData := &yaml.MapSlice{}
		if err := yaml.UnmarshalWithOptions([]byte(yamlResult), yamlData, yaml.UseOrderedMap()); err != nil {
			return nil, err
		}
		out, err = gen.MarshalTOML(yamlData)
	}
	if err != nil {
		return nil, err
	}
	return []byte(string(out) + "\n"), nil
}

// Stream converts a YAML Stream to TOML format with document separators.
// Without sortKeys, the keys of each document keep their order in the YAML Stream.
func Stream(yamlResult string, sortKeys bool) ([]byte, error) {
	// Decode the documents as ordered maps to keep their key order, or as Go
	// maps, whose keys toml.Marshal sorts.
	var opts []yaml.DecodeOption
	if !sortKeys {
		opts = append(opts, yaml.UseOrderedMap())
	}
	docs, err := yamlformat.ParseStream(yamlResult, opts...)
	if err != nil {
		return nil, err
	}

	var out bytes.Buffer
	for i, doc := range docs {
		var tomlData []byte
		switch data := doc.(type) {
		case map[string]any:
			tomlData, err = toml.Marshal(&data)
		case yaml.MapSlice:
			tomlData, err = gen.MarshalTOML(&data)
		default:
			return nil, fmt.Errorf("document %d is not a map", i+1)
		}
		if err != nil {
			return nil, err
		}
		out.Write(tomlData)
		if i < len(docs)-1 {
			out.WriteString("\n# --- Document separator ---\n\n")
		}
	}
	return out.Bytes(), nil
}
