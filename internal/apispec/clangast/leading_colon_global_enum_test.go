package clangast

import (
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// globalEnumSpec is the spec of a header declaring the enums and one
// function per return type spelling, before the post-passes.
func globalEnumSpec(enums []apispec.Enum, spellings ...string) *apispec.APISpec {
	spec := &apispec.APISpec{Enums: enums}
	p := newParser(nil)
	for _, spelling := range spellings {
		spec.Functions = append(spec.Functions, apispec.Function{
			Name: "f", Namespace: "mylib", QualName: "mylib::f", ReturnType: p.classifyType(spelling),
		})
	}
	PostProcessEnumTypes(spec)
	PostProcessHandleClasses(spec)
	PostProcessQualifyShortNames(spec)
	// The passes run once per batch and once on the merged spec.
	PostProcessEnumTypes(spec)
	return spec
}

func TestPostProcess_GlobalEnumSpelling(t *testing.T) {
	global := []apispec.Enum{
		{Name: "Code", QualName: "Status::Code"},
		{Name: "Kind", QualName: "Kind"},
	}
	namespaced := []apispec.Enum{
		{Name: "Code", Namespace: "mylib", QualName: "mylib::Status::Code"},
		{Name: "Kind", Namespace: "mylib", QualName: "mylib::Kind"},
	}
	both := append(append([]apispec.Enum{}, global...), namespaced...)
	tests := []struct {
		name     string
		enums    []apispec.Enum
		spelling string
		kind     apispec.TypeKind
		want     string
	}{
		{"nested enum of a global class", both, "::Status::Code", apispec.TypeEnum, "Status::Code"},
		{"nested enum of a namespace", both, "::mylib::Status::Code", apispec.TypeEnum, "mylib::Status::Code"},
		{"global enum", global, "::Kind", apispec.TypeEnum, "Kind"},
		{"global enum with a namespaced namesake", both, "::Kind", apispec.TypeEnum, "Kind"},
		{"enum of a namespace", both, "::mylib::Kind", apispec.TypeEnum, "mylib::Kind"},
		{"nested name only a namespace declares", namespaced, "::Status::Code", apispec.TypeValue, "Status::Code"},
		{"name only a namespace declares", namespaced, "::Kind", apispec.TypeValue, "::Kind"},
		{"shorthand of a namespace's nested enum", namespaced, "Status::Code", apispec.TypeEnum, "mylib::Status::Code"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := globalEnumSpec(tt.enums, tt.spelling).Functions[0].ReturnType
			if got.Kind != tt.kind || got.Name != tt.want {
				t.Errorf("%s is kind %v name %q, want kind %v name %q", tt.spelling, got.Kind, got.Name, tt.kind, tt.want)
			}
		})
	}
}

func TestClassifyType_GlobalTemplateKeepsItsColons(t *testing.T) {
	p := newParser(nil)
	if got := p.classifyType("::Outer< ::mylib::Inner>").Name; got != "::Outer< ::mylib::Inner>" {
		t.Errorf("global template is named %q; its argument's namespace does not qualify it", got)
	}
	if got := p.classifyType("::std::vector< ::mylib::Inner>"); got.Kind != apispec.TypeVector || got.Inner == nil || got.Inner.Name != "mylib::Inner" {
		t.Errorf("::std::vector is %+v, want a vector of mylib::Inner", got)
	}
}
