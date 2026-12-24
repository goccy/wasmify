package protogen

import (
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// A virtual method keeps the bare name when the class also has non-virtual
// overloads of it, whatever their parameter counts: the name is the one a
// callback implementation has to provide.
func TestDisambiguateMethodNames_VirtualOverloadKeepsBareName(t *testing.T) {
	str := apispec.TypeRef{Kind: apispec.TypeString, Name: "std::string", QualType: "const std::string &"}
	opts := apispec.TypeRef{Kind: apispec.TypeHandle, Name: "lib::Options", QualType: "const lib::Options &"}
	methods := []apispec.Function{
		// Fewer parameters, but non-virtual: a convenience overload.
		{Name: "Find", QualName: "lib::Catalog::Find", Params: []apispec.Param{{Name: "path", Type: str}}},
		{Name: "Find", QualName: "lib::Catalog::Find", IsVirtual: true,
			Params: []apispec.Param{{Name: "path", Type: str}, {Name: "options", Type: opts}}},
		// Among non-virtual overloads the fewest parameters still wins.
		{Name: "Add", QualName: "lib::Catalog::Add", Params: []apispec.Param{{Name: "a", Type: str}, {Name: "b", Type: str}}},
		{Name: "Add", QualName: "lib::Catalog::Add", Params: []apispec.Param{{Name: "a", Type: str}}},
	}

	got := disambiguateMethodNames(methods)

	names := map[string]string{}
	for i, m := range got {
		key := methods[i].Name
		if methods[i].IsVirtual {
			key += "/virtual"
		}
		key += "/" + string(rune('0'+len(methods[i].Params)))
		names[key] = m.Name
	}
	want := map[string]string{
		"Find/virtual/2": "Find",
		"Find/1":         "Find2",
		"Add/1":          "Add",
		"Add/2":          "Add2",
	}
	for key, w := range want {
		if names[key] != w {
			t.Errorf("%s is named %q, want %q (all: %v)", key, names[key], w, names)
		}
	}
}
