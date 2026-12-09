package protogen

import (
	"slices"
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// trampolineHierarchy installs the class tables for:
//
//	class Base {
//	 public:
//	  virtual int a() = 0;
//	  virtual int b();
//	  virtual int d() = 0;
//	 protected:
//	  virtual int p() = 0;
//	  virtual int q() = 0;
//	};
//	class Mid : public Base {
//	 public:
//	  int a() final;
//	  virtual int c() = 0;
//	 protected:
//	  int p() override;
//	};
//
// and returns Base and Mid.
func trampolineHierarchy(t *testing.T) (base, mid *apispec.Class) {
	t.Helper()
	intType := apispec.TypeRef{Kind: apispec.TypePrimitive, Name: "int", QualType: "int"}
	method := func(class, name, access string, virtual, pure, final bool) apispec.Function {
		return apispec.Function{
			Name: name, QualName: class + "::" + name, Access: access,
			IsVirtual: virtual, IsPureVirtual: pure, IsFinal: final,
			ReturnType: intType,
		}
	}
	base = &apispec.Class{
		Name: "Base", QualName: "lib::Base", Namespace: "lib",
		IsHandle: true, IsAbstract: true, HasPublicDefaultCtor: true, HasPublicDtor: true,
		Methods: []apispec.Function{
			method("lib::Base", "a", "public", true, true, false),
			method("lib::Base", "b", "public", true, false, false),
			method("lib::Base", "d", "public", true, true, false),
			method("lib::Base", "p", "protected", true, true, false),
			method("lib::Base", "q", "protected", true, true, false),
		},
	}
	mid = &apispec.Class{
		Name: "Mid", QualName: "lib::Mid", Namespace: "lib",
		Parent: "lib::Base", Parents: []string{"lib::Base"},
		IsHandle: true, IsAbstract: true, HasPublicDefaultCtor: true, HasPublicDtor: true,
		Methods: []apispec.Function{
			// `final` and `override` carry no virtual flag of their own.
			method("lib::Mid", "a", "public", false, false, true),
			method("lib::Mid", "c", "public", true, true, false),
			method("lib::Mid", "p", "protected", false, false, false),
		},
	}

	prevByQual, prevQual, prevNoCtor, prevCfg := classByQualName, classQualNames, classNoDefaultCtor, bridgeConfig
	classByQualName = map[string]*apispec.Class{"lib::Base": base, "lib::Mid": mid}
	classQualNames = map[string]string{"Base": "lib::Base", "Mid": "lib::Mid"}
	classNoDefaultCtor = map[string]bool{}
	bridgeConfig = DefaultBridgeConfig()
	t.Cleanup(func() {
		classByQualName, classQualNames, classNoDefaultCtor, bridgeConfig = prevByQual, prevQual, prevNoCtor, prevCfg
	})
	return base, mid
}

func trampolineMethodNames(c *apispec.Class) []string {
	var names []string
	for _, m := range collectTrampolineMethods(c) {
		names = append(names, m.Name)
	}
	return names
}

// A protected pure virtual must be overridden like a public one, or the
// trampoline stays abstract and cannot be instantiated.
func TestCollectTrampolineMethods_NonPublicPureVirtualIsOverridden(t *testing.T) {
	base, _ := trampolineHierarchy(t)

	got := trampolineMethodNames(base)

	if want := []string{"a", "b", "d", "p", "q"}; !slices.Equal(got, want) {
		t.Fatalf("trampoline methods of Base = %v, want %v", got, want)
	}
	if !isCallbackCandidateForBridge(base) {
		t.Fatal("abstract class with a protected pure virtual is not a callback candidate")
	}
}

// A subclass may not override a method its base declared `final`, and a
// pure virtual the base already implemented (non-publicly here) is not the
// subclass's to provide. The pure virtual the base left open still is.
func TestCollectTrampolineMethods_FinalAndImplementedSlotsAreClosed(t *testing.T) {
	_, mid := trampolineHierarchy(t)

	got := trampolineMethodNames(mid)

	if want := []string{"b", "c", "d", "q"}; !slices.Equal(got, want) {
		t.Fatalf("trampoline methods of Mid = %v, want %v", got, want)
	}

	var b strings.Builder
	writeCallbackTrampoline(&b, mid)
	out := b.String()
	for _, closed := range []string{" a(", " p("} {
		if strings.Contains(out, closed) {
			t.Errorf("trampoline overrides closed slot %q:\n%s", closed, out)
		}
	}
}

// A callback that returns a class by value hands back a handle to the
// object; the trampoline returns a copy of it, not the handle cast to the
// class type.
func TestTrampolineResultRead_HandleByValueCopiesTheObject(t *testing.T) {
	prevQual, prevCfg := classQualNames, bridgeConfig
	classQualNames = map[string]string{"Range": "lib::Range"}
	bridgeConfig = DefaultBridgeConfig()
	defer func() { classQualNames, bridgeConfig = prevQual, prevCfg }()

	for _, tt := range []struct {
		name string
		ret  apispec.TypeRef
		want string
	}{
		{"by value", apispec.TypeRef{Kind: apispec.TypeHandle, Name: "lib::Range", QualType: "lib::Range"},
			"if (_ptr == 0) __builtin_trap();\n    return *reinterpret_cast<const lib::Range*>(_ptr);\n"},
		{"pointer", apispec.TypeRef{Kind: apispec.TypeHandle, Name: "lib::Range", QualType: "const lib::Range *", IsPointer: true, IsConst: true},
			"return reinterpret_cast<const lib::Range*>(_ptr);\n"},
		{"reference", apispec.TypeRef{Kind: apispec.TypeHandle, Name: "lib::Range", QualType: "const lib::Range &", IsRef: true, IsConst: true},
			"return *reinterpret_cast<const lib::Range*>(_ptr);\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			writeTrampolineResultRead(&b, tt.ret, "    ")
			if out := b.String(); !strings.HasSuffix(out, "    "+tt.want) {
				t.Fatalf("result read does not end with %q:\n%s", tt.want, out)
			}
		})
	}
}
