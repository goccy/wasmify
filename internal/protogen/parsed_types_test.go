package protogen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
	"github.com/goccy/wasmify/internal/apispec/clangast"
)

// parsedReturnType is the TypeRef the parser makes of a method of the
// handle class mylib::Widget returning spelling, from the AST clang emits
// for it (a method's type is its function type spelled as written), so a
// test exercises the generator on parser output rather than a hand-built
// TypeRef.
func parsedReturnType(t *testing.T, spelling string) apispec.TypeRef {
	t.Helper()
	ast := fmt.Sprintf(`{
		"kind": "TranslationUnitDecl",
		"inner": [{
			"kind": "NamespaceDecl",
			"name": "mylib",
			"loc": {"file": "/src/widget.h"},
			"inner": [{
				"kind": "CXXRecordDecl",
				"name": "Widget",
				"loc": {"file": "/src/widget.h"},
				"tagUsed": "class",
				"definitionData": {},
				"inner": [
					{"kind": "AccessSpecDecl", "access": "public"},
					{"kind": "CXXMethodDecl", "name": "M", "type": {"qualType": %q}}
				]
			}]
		}]
	}`, spelling+" ()")
	spec, err := clangast.ParseStream(strings.NewReader(ast), "/src/widget.h")
	if err != nil {
		t.Fatalf("parse %s: %v", spelling, err)
	}
	for _, c := range spec.Classes {
		for _, m := range c.Methods {
			if m.Name == "M" {
				return m.ReturnType
			}
		}
	}
	t.Fatalf("parse %s: no method in %+v", spelling, spec.Classes)
	return apispec.TypeRef{}
}
