package protogen

import (
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

const ownedResultOption = "[(wasmify.wasm_owned_result) = true]"

// TestGenerateProto_OwnedResult pins which response fields carry
// wasm_owned_result: exactly those whose handles the bridge allocates for
// the call, so the Go wrapper frees them; a borrowed vector's elements live
// in the receiver and must not be freed.
func TestGenerateProto_OwnedResult(t *testing.T) {
	uniquePtrVector := apispec.TypeRef{
		Kind:      apispec.TypeVector,
		Name:      "std::vector<std::unique_ptr<mylib::Widget>>",
		QualType:  "std::vector<std::unique_ptr<mylib::Widget>> *",
		IsPointer: true,
		Inner:     &apispec.TypeRef{Kind: apispec.TypeHandle, Name: "std::unique_ptr<mylib::Widget>", QualType: "std::unique_ptr<mylib::Widget>"},
	}
	pointerVector := apispec.TypeRef{
		Kind:     apispec.TypeVector,
		Name:     "std::vector<mylib::Widget *>",
		QualType: "std::vector<mylib::Widget *>",
		Inner:    &apispec.TypeRef{Kind: apispec.TypeHandle, Name: "mylib::Widget", QualType: "mylib::Widget *", IsPointer: true},
	}
	spec := widgetSpec([]apispec.Function{
		{Name: "Children", ReturnType: widgetVector(false, false, "std::vector<mylib::Widget>")},
		{Name: "ChildrenRef", IsConst: true, ReturnType: widgetVector(true, true, "const std::vector<mylib::Widget> &")},
		{Name: "ChildPointers", ReturnType: pointerVector},
		{Name: "MakeMany", ReturnType: apispec.TypeRef{
			Kind:     apispec.TypeValue,
			Name:     "absl::StatusOr<std::vector<mylib::Widget>>",
			QualType: "absl::StatusOr<std::vector<mylib::Widget>>",
		}},
		{
			Name:       "ReleaseAll",
			ReturnType: apispec.TypeRef{Kind: apispec.TypeVoid, Name: "void"},
			Params:     []apispec.Param{{Name: "out", Type: uniquePtrVector}},
		},
	}, nil)
	output := GenerateProtoWithConfig(spec, "mylib", statusOrBridgeConfig)

	for _, tc := range []struct {
		message string
		field   string
		owned   bool
	}{
		{"WidgetChildrenResponse", "result = 1", true},
		{"WidgetChildrenRefResponse", "result = 1", false},
		{"WidgetChildPointersResponse", "result = 1", false},
		{"WidgetMakeManyResponse", "result = 1", true},
		{"WidgetReleaseAllResponse", "out = 1", true},
	} {
		msg := extractMessage(t, output, tc.message)
		var line string
		for _, l := range strings.Split(msg, "\n") {
			if strings.Contains(l, tc.field) {
				line = l
			}
		}
		if line == "" {
			t.Errorf("%s has no %q field:\n%s", tc.message, tc.field, msg)
			continue
		}
		if got := strings.Contains(line, ownedResultOption); got != tc.owned {
			t.Errorf("%s: %q owned = %v, want %v", tc.message, strings.TrimSpace(line), got, tc.owned)
		}
	}
}
