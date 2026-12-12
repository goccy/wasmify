package protogen

import (
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// widgetSpec is a handle class mylib::Widget with the given methods and
// fields, enough for the bridge and proto generators to emit them.
func widgetSpec(methods []apispec.Function, fields []apispec.Field) *apispec.APISpec {
	src := "mylib/widget.h"
	for i := range methods {
		methods[i].QualName = "mylib::Widget::" + methods[i].Name
		methods[i].SourceFile = src
	}
	return &apispec.APISpec{
		Namespace: "mylib",
		Classes: []apispec.Class{{
			Name:                 "Widget",
			QualName:             "mylib::Widget",
			Namespace:            "mylib",
			IsHandle:             true,
			HasPublicDefaultCtor: true,
			HasPublicDtor:        true,
			Methods:              methods,
			Fields:               fields,
			SourceFile:           src,
		}},
	}
}

func widgetVector(isConst, isRef bool, qualType string) apispec.TypeRef {
	return apispec.TypeRef{
		Kind:     apispec.TypeVector,
		Name:     "std::vector<mylib::Widget>",
		QualType: qualType,
		IsConst:  isConst,
		IsRef:    isRef,
		Inner:    &apispec.TypeRef{Kind: apispec.TypeHandle, Name: "mylib::Widget", QualType: "mylib::Widget"},
	}
}

var statusOrBridgeConfig = BridgeConfig{
	ExternalTypes: []string{"absl::StatusOr"},
	ErrorTypes: map[string]string{
		"absl::StatusOr": `if (!{result}.ok()) { _pw.write_error(std::string({result}.status().message())); }`,
	},
}

// methodBody returns the dispatch body the bridge emits for the method,
// from the comment naming it up to the next export.
func methodBody(t *testing.T, bridge, method string) string {
	t.Helper()
	marker := "// " + method
	start := strings.Index(bridge, marker)
	if start < 0 {
		t.Fatalf("bridge has no body for %s:\n%s", method, bridge)
	}
	rest := bridge[start+len(marker):]
	if end := strings.Index(rest, "\nWASM_EXPORT"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func TestGenerateBridge_VectorOfHandlesByValue_HeapCopiesElements(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "Children",
		ReturnType: widgetVector(false, false, "std::vector<mylib::Widget>"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", BridgeConfig{}), "Children")

	// _result is a local: the address of one of its elements dangles
	// once the dispatch function returns.
	if strings.Contains(body, "&_elem") {
		t.Errorf("by-value vector return writes element addresses of the local:\n%s", body)
	}
	if !strings.Contains(body, "new auto(std::move(_elem))") {
		t.Errorf("by-value vector return does not heap-allocate each element:\n%s", body)
	}
}

func TestGenerateBridge_VectorOfHandlesByConstRef_BorrowsElements(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "Children",
		IsConst:    true,
		ReturnType: widgetVector(true, true, "const std::vector<mylib::Widget> &"),
	}}, []apispec.Field{{
		Name: "kids",
		Type: widgetVector(false, false, "std::vector<mylib::Widget>"),
	}})
	bridge := GenerateBridgeWithConfig(spec, "mylib", "", BridgeConfig{})

	// The elements live in the object, so the handles borrow them.
	for _, name := range []string{"Children", "GetKids"} {
		body := methodBody(t, bridge, name)
		if !strings.Contains(body, "reinterpret_cast<uint64_t>(&_elem)") {
			t.Errorf("%s: handles to an object's elements should borrow them:\n%s", name, body)
		}
	}
}

func TestGenerateBridge_StatusOrVectorOfHandles_HeapCopiesElements(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "MakeMany",
		ReturnType: parsedReturnType(t, "absl::StatusOr<std::vector<mylib::Widget>>"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", statusOrBridgeConfig), "MakeMany")

	if strings.Contains(body, "new auto(std::move(*_result))") {
		t.Errorf("StatusOr<vector<T>> writes the whole vector as one T handle:\n%s", body)
	}
	if !strings.Contains(body, "for (auto& _elem : (*_result))") ||
		!strings.Contains(body, "new auto(std::move(_elem))") {
		t.Errorf("StatusOr<vector<T>> does not heap-allocate each element on success:\n%s", body)
	}
}

func TestGenerateProto_StatusOrVectorOfHandles_Repeated(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "MakeMany",
		ReturnType: parsedReturnType(t, "absl::StatusOr<std::vector<mylib::Widget>>"),
	}}, nil)
	output := GenerateProtoWithConfig(spec, "mylib", statusOrBridgeConfig)

	resp := extractMessage(t, output, "WidgetMakeManyResponse")
	if !strings.Contains(resp, "repeated Widget result = 1") {
		t.Errorf("StatusOr<vector<Widget>> should be repeated Widget; got:\n%s", resp)
	}
}

func uniqueWidgetVector(isConst, isRef bool, qualType string) apispec.TypeRef {
	return apispec.TypeRef{
		Kind:     apispec.TypeVector,
		Name:     "std::vector<std::unique_ptr<mylib::Widget>>",
		QualType: qualType,
		IsConst:  isConst,
		IsRef:    isRef,
		Inner: &apispec.TypeRef{
			Kind:     apispec.TypeHandle,
			Name:     "std::unique_ptr<mylib::Widget>",
			QualType: "std::unique_ptr<mylib::Widget>",
		},
	}
}

func TestGenerateBridge_VectorOfUniquePtrByValue_ReleasesElements(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "TakeChildren",
		ReturnType: uniqueWidgetVector(false, false, "std::vector<std::unique_ptr<mylib::Widget>>"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", BridgeConfig{}), "TakeChildren")

	// The local's unique_ptrs delete their objects when it dies.
	if strings.Contains(body, "_elem.get()") {
		t.Errorf("by-value vector<unique_ptr> return borrows from the local:\n%s", body)
	}
	if !strings.Contains(body, "_elem.release()") {
		t.Errorf("by-value vector<unique_ptr> return does not release each element:\n%s", body)
	}
}

func TestGenerateBridge_VectorOfUniquePtrByConstRef_BorrowsElements(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "Children",
		IsConst:    true,
		ReturnType: uniqueWidgetVector(true, true, "const std::vector<std::unique_ptr<mylib::Widget>> &"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", BridgeConfig{}), "Children")

	if !strings.Contains(body, "_elem.get()") || strings.Contains(body, "_elem.release()") {
		t.Errorf("const-ref vector<unique_ptr> return should borrow via get():\n%s", body)
	}
}

func TestGenerateBridge_StatusOrVectorOfUniquePtr_ReleasesElements(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "MakeMany",
		ReturnType: parsedReturnType(t, "absl::StatusOr<std::vector<std::unique_ptr<mylib::Widget>>>"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", statusOrBridgeConfig), "MakeMany")

	if !strings.Contains(body, "for (auto& _elem : (*_result))") || !strings.Contains(body, "_elem.release()") {
		t.Errorf("StatusOr<vector<unique_ptr<T>>> does not release each element on success:\n%s", body)
	}
}

func TestGenerateBridge_StatusOrVectorByConstRef_BorrowsElements(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "Cached",
		IsConst:    true,
		ReturnType: parsedReturnType(t, "const absl::StatusOr<std::vector<mylib::Widget>> &"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", statusOrBridgeConfig), "Cached")

	// The wrapper outlives the call, so its elements are borrowed.
	if !strings.Contains(body, "reinterpret_cast<uint64_t>(&_elem)") {
		t.Errorf("const-ref StatusOr<vector<T>> should borrow its elements:\n%s", body)
	}
}

func TestTrampolineReturnSupported_StatusOrVectorUnsupported(t *testing.T) {
	prev := bridgeConfig
	bridgeConfig = statusOrBridgeConfig
	defer func() { bridgeConfig = prev }()

	ret := parsedReturnType(t, "absl::StatusOr<std::vector<mylib::Widget>>")
	// The trampoline reads one handle, but the callback response
	// carries the vector as a repeated field.
	if trampolineReturnSupported(ret) {
		t.Errorf("StatusOr<vector<T>> trampoline return should be unsupported")
	}
	single := parsedReturnType(t, "absl::StatusOr<mylib::Widget>")
	if !trampolineReturnSupported(single) {
		t.Errorf("StatusOr<T> trampoline return should stay supported")
	}
}

// A by-value vector of a class with a deleted operator new cannot move its
// elements to the heap; the method is left out instead of breaking the
// whole bridge's compile.
func TestGenerate_VectorOfNoNewClassByValue_MethodSkipped(t *testing.T) {
	spec := widgetSpec([]apispec.Function{
		{Name: "Arenas", ReturnType: apispec.TypeRef{
			Kind:     apispec.TypeVector,
			Name:     "std::vector<mylib::Arena>",
			QualType: "std::vector<mylib::Arena>",
			Inner:    &apispec.TypeRef{Kind: apispec.TypeHandle, Name: "mylib::Arena", QualType: "mylib::Arena"},
		}},
		{Name: "FillArenas", ReturnType: apispec.TypeRef{Kind: apispec.TypeVoid, Name: "void"}, Params: []apispec.Param{{
			Name: "out",
			Type: apispec.TypeRef{
				Kind:      apispec.TypeVector,
				Name:      "std::vector<mylib::Arena>",
				QualType:  "std::vector<mylib::Arena> *",
				IsPointer: true,
				Inner:     &apispec.TypeRef{Kind: apispec.TypeHandle, Name: "mylib::Arena", QualType: "mylib::Arena"},
			},
		}}},
		{Name: "ArenasRef", IsConst: true, ReturnType: apispec.TypeRef{
			Kind:     apispec.TypeVector,
			Name:     "std::vector<mylib::Arena>",
			QualType: "const std::vector<mylib::Arena> &",
			IsConst:  true,
			IsRef:    true,
			Inner:    &apispec.TypeRef{Kind: apispec.TypeHandle, Name: "mylib::Arena", QualType: "mylib::Arena"},
		}},
	}, nil)
	spec.Classes = append(spec.Classes, apispec.Class{
		Name:                  "Arena",
		QualName:              "mylib::Arena",
		Namespace:             "mylib",
		IsHandle:              true,
		HasPublicDtor:         true,
		HasDeletedOperatorNew: true,
		SourceFile:            "mylib/widget.h",
	})

	bridge := GenerateBridgeWithConfig(spec, "mylib", "", BridgeConfig{})
	proto := GenerateProtoWithConfig(spec, "mylib", BridgeConfig{})
	for _, name := range []string{"Arenas", "FillArenas"} {
		if strings.Contains(bridge, "// "+name+"\n") || strings.Contains(proto, "rpc "+name+"(") {
			t.Errorf("%s (a by-value vector of a no-new class, returned or output) is generated", name)
		}
	}
	// Borrowing needs no allocation.
	if !strings.Contains(bridge, "// ArenasRef\n") || !strings.Contains(proto, "rpc ArenasRef(") {
		t.Errorf("ArenasRef (const& vector) is not generated")
	}
}

// A vector payload the writer cannot serialise comes back as a line
// comment; the else branch must not end on that line.
func TestGenerateBridge_StatusOrNestedVector_ClosesElseBranch(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "Nested",
		ReturnType: parsedReturnType(t, "absl::StatusOr<std::vector<std::vector<mylib::Widget>>>"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", statusOrBridgeConfig), "Nested")
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "//") && strings.Contains(line[strings.Index(line, "//"):], "}") {
			t.Errorf("a closing brace is commented out: %q", line)
		}
	}
}

// The parser classifies a class template's first argument into Inner for
// every template; only a vector's (or an ErrorTypes wrapper's vector
// payload's) elements are on the wire, so only they need a message.
func TestCollectReferencedHandleTypes_OnlyVectorElements(t *testing.T) {
	optional := apispec.TypeRef{
		Kind: apispec.TypeValue, Name: "mylib::Opt", QualType: "mylib::Opt",
		Inner: &apispec.TypeRef{Kind: apispec.TypeValue, Name: "mylib::Hidden", QualType: "mylib::Hidden"},
	}
	vector := apispec.TypeRef{
		Kind: apispec.TypeVector, Name: "std::vector<mylib::Shown>", QualType: "std::vector<mylib::Shown>",
		Inner: &apispec.TypeRef{Kind: apispec.TypeValue, Name: "mylib::Shown", QualType: "mylib::Shown"},
	}
	refs := collectReferencedHandleTypes(&apispec.APISpec{}, []apispec.Function{
		{Name: "A", ReturnType: optional},
		{Name: "B", ReturnType: vector},
	})
	if refs["Hidden"] {
		t.Errorf("a non-vector template's payload is collected: %v", refs)
	}
	if !refs["Shown"] {
		t.Errorf("a vector's element is not collected: %v", refs)
	}
}

// The call body binds a pointer to the wrapper as a pointer; the error
// pattern and the payload must go through it.
func TestGenerateBridge_StatusOrVectorByPointer_DerefsWrapper(t *testing.T) {
	spec := widgetSpec([]apispec.Function{{
		Name:       "Shared",
		ReturnType: parsedReturnType(t, "absl::StatusOr<std::vector<mylib::Widget>> *"),
	}}, nil)
	body := methodBody(t, GenerateBridgeWithConfig(spec, "mylib", "", statusOrBridgeConfig), "Shared")

	if strings.Contains(body, "_result.ok()") || !strings.Contains(body, "(*_result).ok()") {
		t.Errorf("the error pattern does not dereference the wrapper pointer:\n%s", body)
	}
	if !strings.Contains(body, "if (_result) {") {
		t.Errorf("a null wrapper pointer is dereferenced:\n%s", body)
	}
}
