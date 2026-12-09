package clangast

import "testing"

// A constructor whose parameters all have default arguments is the default
// constructor. clang reports `defaultCtor.exists` for the class either way,
// so its access has to be read from the declaration:
//
//	class Content {
//	 private:
//	  explicit Content(long value = 0, int extended = 0);
//	};
//	class Open {
//	 public:
//	  Open(int n = 0);
//	};
func TestParseDefaultConstructorWithDefaultedParameters(t *testing.T) {
	const header = "test.h"
	loc := &Loc{File: header}
	class := func(name, access string) Node {
		return Node{
			Kind: "CXXRecordDecl", Name: name, TagUsed: "class", Loc: loc,
			DefinitionData: &DefData{DefaultCtor: &CtorInfo{Exists: true, UserProvided: true}},
			Inner: []Node{
				{Kind: "AccessSpecDecl", Access: access},
				{
					Kind: "CXXConstructorDecl", Name: name, Type: &Type{QualType: "void (long, int)"},
					Inner: []Node{
						{Kind: "ParmVarDecl", Name: "value", Type: &Type{QualType: "long"}, Init: "c"},
						{Kind: "ParmVarDecl", Name: "extended", Type: &Type{QualType: "int"}, Init: "c"},
					},
				},
			},
		}
	}
	root := &Node{Kind: "TranslationUnitDecl", Inner: []Node{class("Content", "private"), class("Open", "public")}}

	spec := Parse(root, header)

	got := map[string]bool{}
	for _, c := range spec.Classes {
		got[c.Name] = c.HasPublicDefaultCtor
	}
	if got["Content"] {
		t.Errorf("Content: the private all-defaulted constructor counts as a public default constructor")
	}
	if !got["Open"] {
		t.Errorf("Open: the public all-defaulted constructor is not seen as the default constructor")
	}
}
