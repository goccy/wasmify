package clangast

import (
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// protoc writes an opaque declaration of every enum at the top of a
// generated header, ahead of the definition:
//
//	enum Kind : int;
//	...
//	enum Kind : int { KIND_A = 0, KIND_B = 1 };
//
// Both are EnumDecl nodes of the same enum. The enumerators must survive,
// in either order of the two declarations and at namespace or class scope.
func TestParseOpaqueEnumDeclarationKeepsEnumerators(t *testing.T) {
	const header = "test.pb.h"
	loc := &Loc{File: header}
	opaque := Node{Kind: "EnumDecl", Name: "Kind", Loc: loc, FixedUnderlying: &Type{QualType: "int"}}
	definition := Node{
		Kind: "EnumDecl", Name: "Kind", Loc: loc, FixedUnderlying: &Type{QualType: "int"},
		Inner: []Node{
			{Kind: "EnumConstantDecl", Name: "KIND_A"},
			{Kind: "EnumConstantDecl", Name: "KIND_B"},
		},
	}

	for _, tt := range []struct {
		name  string
		decls []Node
	}{
		{"opaque declaration first", []Node{opaque, definition}},
		{"definition first", []Node{definition, opaque}},
	} {
		t.Run(tt.name+", namespace scope", func(t *testing.T) {
			root := &Node{Kind: "TranslationUnitDecl", Inner: []Node{
				{Kind: "NamespaceDecl", Name: "lib", Loc: loc, Inner: tt.decls},
			}}
			assertSingleEnumWithValues(t, Parse(root, header), "lib::Kind")
		})
		t.Run(tt.name+", class scope", func(t *testing.T) {
			members := append([]Node{{Kind: "AccessSpecDecl", Access: "public"}}, tt.decls...)
			root := &Node{Kind: "TranslationUnitDecl", Inner: []Node{{
				Kind: "CXXRecordDecl", Name: "Holder", TagUsed: "class", Loc: loc,
				DefinitionData: &DefData{}, Inner: members,
			}}}
			assertSingleEnumWithValues(t, Parse(root, header), "Holder::Kind")
		})
	}
}

func assertSingleEnumWithValues(t *testing.T, spec *apispec.APISpec, qualName string) {
	t.Helper()
	var found []apispec.Enum
	for _, e := range spec.Enums {
		if e.QualName == qualName {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		t.Fatalf("enum %s recorded %d times, want once: %+v", qualName, len(found), spec.Enums)
	}
	values := found[0].Values
	if len(values) != 2 || values[0].Name != "KIND_A" || values[1].Name != "KIND_B" {
		t.Fatalf("enum %s values = %+v, want KIND_A, KIND_B", qualName, values)
	}
}
