// Package api validates request and event bodies against the JSON Schema contract in
// schema/ (copied into api/schema by tools/schema-gen so it can be embedded).
package api

import (
	"bytes"
	"cmp"
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schema
var schemaFS embed.FS

const baseURL = "https://extroverted.airstate.dev/schema/"

// Validator holds every compiled schema, keyed by its path under schema/ (e.g. "api/room-create.req.json").
type Validator struct {
	schemas map[string]*jsonschema.Schema
}

func NewValidator() (*Validator, error) {
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	var paths []string
	err := fs.WalkDir(schemaFS, "schema", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := schemaFS.ReadFile(path)
		if err != nil {
			return err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		rel := strings.TrimPrefix(path, "schema/")
		if err := compiler.AddResource(baseURL+rel, doc); err != nil {
			return err
		}
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	v := &Validator{schemas: map[string]*jsonschema.Schema{}}
	for _, rel := range paths {
		schema, err := compiler.Compile(baseURL + rel)
		if err != nil {
			return nil, fmt.Errorf("compile %s: %w", rel, err)
		}
		v.schemas[rel] = schema
	}
	return v, nil
}

// Problem is one schema violation, addressed by JSON pointer like Ajv's instancePath.
type Problem struct {
	Pointer string `json:"pointer"`
	Keyword string `json:"keyword"`
}

// Validate checks raw JSON against the schema at rel. A nil slice means valid.
func (v *Validator) Validate(rel string, raw []byte) ([]Problem, error) {
	schema, ok := v.schemas[rel]
	if !ok {
		return nil, fmt.Errorf("unknown schema %q", rel)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return []Problem{{Pointer: "", Keyword: "json"}}, nil
	}
	err = schema.Validate(doc)
	if err == nil {
		return nil, nil
	}
	verr, ok := err.(*jsonschema.ValidationError)
	if !ok {
		return nil, err
	}
	var problems []Problem
	collect(verr, &problems)
	// The validator's cause order varies between runs; clients and tests get a stable one.
	slices.SortFunc(problems, func(a, b Problem) int {
		return cmp.Or(strings.Compare(a.Pointer, b.Pointer), strings.Compare(a.Keyword, b.Keyword))
	})
	return problems, nil
}

// collect keeps the leaf causes: the specific keyword that failed at the deepest location.
func collect(err *jsonschema.ValidationError, out *[]Problem) {
	if len(err.Causes) == 0 {
		pointer := ""
		for _, token := range err.InstanceLocation {
			pointer += "/" + strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
		}
		keyword := ""
		if path := err.ErrorKind.KeywordPath(); len(path) > 0 {
			keyword = path[len(path)-1]
		}
		*out = append(*out, Problem{Pointer: pointer, Keyword: keyword})
		return
	}
	for _, cause := range err.Causes {
		collect(cause, out)
	}
}
