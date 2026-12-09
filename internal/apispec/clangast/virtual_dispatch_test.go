package clangast

import "testing"

// The AST below is what clang reports for:
//
//	class Mid : public Base {
//	 public:
//	  int a() final;
//	  void helper();
//	 protected:
//	  virtual int p() = 0;
//	  int q() override;
//	  void hidden();
//	 private:
//	  int r() final;
//	};
//
// A method spelled `final` or `override` carries no "virtual" flag, only an
// attribute node.
func TestParseRecordsVirtualDispatchOfNonPublicMethods(t *testing.T) {
	const header = "test.h"
	loc := &Loc{File: header}
	method := func(name string, pure bool, attrs ...string) Node {
		n := Node{Kind: "CXXMethodDecl", Name: name, Type: &Type{QualType: "int ()"}, IsPure: pure, IsVirtual: pure}
		for _, a := range attrs {
			n.Inner = append(n.Inner, Node{Kind: a})
		}
		return n
	}
	root := &Node{
		Kind: "TranslationUnitDecl",
		Inner: []Node{{
			Kind:           "CXXRecordDecl",
			Name:           "Mid",
			TagUsed:        "class",
			Loc:            loc,
			DefinitionData: &DefData{},
			Inner: []Node{
				{Kind: "AccessSpecDecl", Access: "public"},
				method("a", false, "FinalAttr"),
				method("helper", false),
				{Kind: "AccessSpecDecl", Access: "protected"},
				method("p", true),
				method("q", false, "OverrideAttr"),
				method("hidden", false),
				{Kind: "AccessSpecDecl", Access: "private"},
				method("r", false, "FinalAttr"),
			},
		}},
	}

	spec := Parse(root, header)
	if len(spec.Classes) != 1 {
		t.Fatalf("expected 1 class, got %d", len(spec.Classes))
	}

	type recorded struct {
		access        string
		final, isPure bool
	}
	got := map[string]recorded{}
	for _, m := range spec.Classes[0].Methods {
		got[m.Name] = recorded{m.Access, m.IsFinal, m.IsPureVirtual}
	}
	want := map[string]recorded{
		"a":      {"public", true, false},
		"helper": {"public", false, false},
		// Non-public, but each decides what a subclass must override.
		"p": {"protected", false, true},
		"q": {"protected", false, false},
		"r": {"private", true, false},
		// "hidden" is non-public and plain: not part of the API.
	}
	if len(got) != len(want) {
		t.Fatalf("recorded methods = %+v, want %+v", got, want)
	}
	for name, w := range want {
		if g, ok := got[name]; !ok || g != w {
			t.Errorf("method %s = %+v (recorded=%v), want %+v", name, g, ok, w)
		}
	}
}
