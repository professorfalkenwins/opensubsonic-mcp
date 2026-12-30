package mcpserver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

func schemaFor[T any](mods ...func(*jsonschema.Schema)) *jsonschema.Schema {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("jsonschema.For[%T]: %v", *new(T), err))
	}
	for _, mod := range mods {
		mod(s)
	}
	return s
}

func withFieldsSchema(prop, entity string, def, allow []string, alwaysIncluded string) func(*jsonschema.Schema) {
	return func(s *jsonschema.Schema) {
		p := s.Properties[prop]
		if p == nil || p.Items == nil {
			panic(fmt.Sprintf("schema property %q must be an array with items", prop))
		}
		sortedAllow := slices.Clone(allow)
		slices.Sort(sortedAllow)
		p.Items.Enum = toAnySlice(sortedAllow)
		p.MinItems = jsonschema.Ptr(1)

		var additional []string
		for _, f := range allow {
			if !slices.Contains(def, f) {
				additional = append(additional, f)
			}
		}
		if len(additional) == 0 {
			p.Description = fmt.Sprintf(
				"Selectable %s fields (%s always included; omit for full default): %s.",
				entity, alwaysIncluded, strings.Join(def, ", "),
			)
			return
		}
		p.Description = fmt.Sprintf(
			"Selectable %s fields (%s always included; omit for slim default). Default: %s. Additional: %s.",
			entity, alwaysIncluded, strings.Join(def, ", "), strings.Join(additional, ", "),
		)
	}
}

func withStringEnum(prop string, vals []string) func(*jsonschema.Schema) {
	return func(s *jsonschema.Schema) {
		p := s.Properties[prop]
		if p == nil {
			panic(fmt.Sprintf("schema property %q not found", prop))
		}
		p.Enum = toAnySlice(vals)
	}
}

func toAnySlice(vals []string) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		out[i] = v
	}
	return out
}
