package clangast

import (
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// TestClassifyType_TemplatePayload pins that a class template's first type
// argument is classified into Inner, so a generator reads a wrapper's
// payload (absl::StatusOr<T> and the like) as a classified type rather than
// re-parsing its spelling.
func TestClassifyType_TemplatePayload(t *testing.T) {
	p := newParser(nil)
	for _, tc := range []struct {
		spelling  string
		kind      apispec.TypeKind
		inner     apispec.TypeKind
		innerPtr  bool
		innerElem apispec.TypeKind // Inner.Inner, for a vector payload
	}{
		{"absl::StatusOr<std::vector<mylib::W>>", apispec.TypeValue, apispec.TypeVector, false, apispec.TypeValue},
		{"absl::StatusOr<std::vector<mylib::W> *>", apispec.TypeValue, apispec.TypeVector, true, apispec.TypeValue},
		{"absl::StatusOr<std::vector<const char *>>", apispec.TypeValue, apispec.TypeVector, false, apispec.TypeString},
		{"absl::StatusOr<std::vector<std::string_view>>", apispec.TypeValue, apispec.TypeVector, false, apispec.TypeString},
		{"absl::StatusOr<std::vector<std::vector<mylib::W>>>", apispec.TypeValue, apispec.TypeVector, false, apispec.TypeVector},
		{"absl::StatusOr<const std::vector<mylib::W>>", apispec.TypeValue, apispec.TypeVector, false, apispec.TypeValue},
		{"absl::StatusOr<std::vector<int>::size_type>", apispec.TypeValue, apispec.TypeValue, false, ""},
		{"const absl::StatusOr<std::vector<mylib::W>> &", apispec.TypeHandle, apispec.TypeVector, false, apispec.TypeValue},
		{"absl::StatusOr<std::map<int, mylib::W>>", apispec.TypeValue, apispec.TypeValue, false, ""},
	} {
		got := p.classifyType(tc.spelling)
		if got.Kind != tc.kind {
			t.Errorf("%s: kind %s, want %s", tc.spelling, got.Kind, tc.kind)
		}
		if got.Inner == nil {
			t.Errorf("%s: no Inner", tc.spelling)
			continue
		}
		if got.Inner.Kind != tc.inner || got.Inner.IsPointer != tc.innerPtr {
			t.Errorf("%s: Inner %+v, want kind %s pointer %v", tc.spelling, *got.Inner, tc.inner, tc.innerPtr)
		}
		if tc.innerElem != "" && (got.Inner.Inner == nil || got.Inner.Inner.Kind != tc.innerElem) {
			t.Errorf("%s: payload element %+v, want kind %s", tc.spelling, got.Inner.Inner, tc.innerElem)
		}
	}
}

// A member type of a vector names that member, not a vector.
func TestClassifyType_VectorMemberTypeIsNotAVector(t *testing.T) {
	p := newParser(nil)
	if got := p.classifyType("std::vector<int>::size_type"); got.Kind == apispec.TypeVector {
		t.Errorf("std::vector<int>::size_type classified as %+v", got)
	}
}

// A non-type template argument (`std::bitset<64>`) is no type to classify.
func TestClassifyType_NonTypeTemplateArgument_NoInner(t *testing.T) {
	p := newParser(nil)
	for _, spelling := range []string{"std::bitset<64>", "Flags<true>", "Fixed<-1, int>", "Buf<sizeof(int)>"} {
		if got := p.classifyType(spelling); got.Inner != nil {
			t.Errorf("%s: Inner %+v, want none", spelling, *got.Inner)
		}
	}
}

// A vector's element is its first argument, not its allocator too.
func TestClassifyType_VectorWithAllocator_ElementOnly(t *testing.T) {
	p := newParser(nil)
	got := p.classifyType("std::vector<mylib::W, std::allocator<mylib::W>>")
	if got.Kind != apispec.TypeVector || got.Inner == nil || got.Inner.Name != "mylib::W" {
		t.Errorf("element %+v, want mylib::W", got.Inner)
	}
}
