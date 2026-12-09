package protogen

import (
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// A null handle passed where the callee reads a default-constructible class
// (by value or by const reference) stands for a default-constructed object
// instead of being dereferenced. Every other shape keeps its expression: a
// mutable reference or a pointer has no default object to offer, and a
// class without a default constructor cannot be made up.
func TestHandleArgExpr_NullHandleIsDefaultObject(t *testing.T) {
	prevByQual, prevQual, prevNoCtor, prevAbs := classByQualName, classQualNames, classNoDefaultCtor, classAbstract
	classByQualName = map[string]*apispec.Class{
		"lib::Options":  {QualName: "lib::Options", HasPublicDefaultCtor: true},
		"lib::Relation": {QualName: "lib::Relation"},
		"lib::Iface":    {QualName: "lib::Iface", HasPublicDefaultCtor: true, IsAbstract: true},
	}
	classQualNames = map[string]string{"Options": "lib::Options", "Relation": "lib::Relation", "Iface": "lib::Iface"}
	classNoDefaultCtor = map[string]bool{"lib::Relation": true}
	classAbstract = map[string]bool{"lib::Iface": true}
	defer func() {
		classByQualName, classQualNames, classNoDefaultCtor, classAbstract = prevByQual, prevQual, prevNoCtor, prevAbs
	}()

	param := func(qual string, isRef, isPtr bool) apispec.Param {
		return apispec.Param{Name: "o", Type: apispec.TypeRef{Kind: apispec.TypeHandle, QualType: qual, IsRef: isRef, IsPointer: isPtr}}
	}
	for _, tt := range []struct {
		name      string
		p         apispec.Param
		castType  string
		constQual string
		want      string
	}{
		{"const reference", param("const lib::Options &", true, false), "lib::Options", "const ",
			"(o != 0 ? *reinterpret_cast<const lib::Options*>(o) : wasmify_default_object<lib::Options>())"},
		{"by value", param("lib::Options", false, false), "lib::Options", "",
			"(o != 0 ? std::move(*reinterpret_cast<lib::Options*>(o)) : lib::Options())"},
		{"mutable reference", param("lib::Options &", true, false), "lib::Options", "",
			"*reinterpret_cast<lib::Options*>(o)"},
		{"pointer", param("const lib::Options *", false, true), "lib::Options", "const ",
			"reinterpret_cast<const lib::Options*>(o)"},
		{"rvalue reference", param("lib::Options &&", true, false), "lib::Options", "",
			"std::move(*reinterpret_cast<lib::Options*>(o))"},
		{"no default constructor", param("const lib::Relation &", true, false), "lib::Relation", "const ",
			"*reinterpret_cast<const lib::Relation*>(o)"},
		{"abstract class", param("const lib::Iface &", true, false), "lib::Iface", "const ",
			"*reinterpret_cast<const lib::Iface*>(o)"},
		{"class outside the spec", param("const ext::Thing &", true, false), "ext::Thing", "const ",
			"*reinterpret_cast<const ext::Thing*>(o)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := handleArgExpr(tt.p, "o", tt.castType, tt.constQual); got != tt.want {
				t.Errorf("handleArgExpr:\n got  %s\n want %s", got, tt.want)
			}
		})
	}
}
