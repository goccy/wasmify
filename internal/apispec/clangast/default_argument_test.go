package clangast

import "testing"

// clang marks a parameter that has a default argument with "init":
//
//	void f(int a, int b = 3);
//	struct S { S(int a = 0); };
func TestParseRecordsDefaultArguments(t *testing.T) {
	const header = "test.h"
	loc := &Loc{File: header}
	root := &Node{Kind: "TranslationUnitDecl", Inner: []Node{
		{
			Kind: "FunctionDecl", Name: "f", Loc: loc, Type: &Type{QualType: "void (int, int)"},
			Inner: []Node{
				{Kind: "ParmVarDecl", Name: "a", Type: &Type{QualType: "int"}},
				{Kind: "ParmVarDecl", Name: "b", Type: &Type{QualType: "int"}, Init: "c"},
			},
		},
		{
			Kind: "CXXRecordDecl", Name: "S", TagUsed: "struct", Loc: loc, DefinitionData: &DefData{},
			Inner: []Node{{
				Kind: "CXXConstructorDecl", Name: "S", Type: &Type{QualType: "void (int)"},
				Inner: []Node{{Kind: "ParmVarDecl", Name: "a", Type: &Type{QualType: "int"}, Init: "c"}},
			}},
		},
	}}

	spec := Parse(root, header)

	if len(spec.Functions) != 1 || len(spec.Functions[0].Params) != 2 {
		t.Fatalf("functions = %+v", spec.Functions)
	}
	if p := spec.Functions[0].Params; p[0].HasDefault || !p[1].HasDefault {
		t.Errorf("f: has_default = %v, %v; want false, true", p[0].HasDefault, p[1].HasDefault)
	}
	if len(spec.Classes) != 1 || len(spec.Classes[0].Methods) != 1 || len(spec.Classes[0].Methods[0].Params) != 1 {
		t.Fatalf("classes = %+v", spec.Classes)
	}
	if !spec.Classes[0].Methods[0].Params[0].HasDefault {
		t.Errorf("S::S: the defaulted parameter is not marked")
	}
}
