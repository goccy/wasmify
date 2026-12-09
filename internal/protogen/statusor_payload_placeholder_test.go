package protogen

import (
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// A status-or-value wrapper's response field is typed by the wrapper's
// payload. When the payload names a class the spec does not declare (here
// through a std::optional, which no message stands for), the proto must
// still declare a message of that name, or it does not compile.
func TestGenerateProto_StatusOrPayloadOfUndeclaredClassIsDeclared(t *testing.T) {
	src := "mylib/registry.h"
	spec := &apispec.APISpec{
		Namespace: "mylib",
		Classes: []apispec.Class{
			{
				Name:                 "Registry",
				QualName:             "mylib::Registry",
				Namespace:            "mylib",
				IsHandle:             true,
				HasPublicDefaultCtor: true,
				HasPublicDtor:        true,
				Methods: []apispec.Function{
					{
						Name:     "GetHandlers",
						QualName: "mylib::Registry::GetHandlers",
						ReturnType: apispec.TypeRef{
							Kind:     apispec.TypeValue,
							Name:     "absl::StatusOr<std::optional<Handlers>>",
							QualType: "absl::StatusOr<std::optional<Handlers>>",
						},
						SourceFile: src,
					},
				},
				SourceFile: src,
			},
		},
	}
	cfg := BridgeConfig{
		ExternalTypes: []string{"absl::StatusOr"},
		ErrorTypes: map[string]string{
			"absl::StatusOr": `if (!{result}.ok()) { _pw.write_error(std::string({result}.status().message())); }`,
		},
	}

	output := GenerateProtoWithConfig(spec, "mylib", cfg)

	if err := ValidateProto(output, "mylib"); err != nil {
		t.Fatalf("generated proto does not compile: %v\n%s", err, output)
	}
	field := responseResultType(t, output, "RegistryGetHandlersResponse")
	if !strings.Contains(output, "message "+field+" {") {
		t.Fatalf("response field type %q is not declared as a message:\n%s", field, output)
	}
}

// A payload that is a proto scalar needs no declaration, and must not get a
// placeholder message that would shadow the scalar's name.
func TestGenerateProto_StatusOrScalarPayloadDeclaresNoMessage(t *testing.T) {
	src := "mylib/registry.h"
	spec := &apispec.APISpec{
		Namespace: "mylib",
		Classes: []apispec.Class{
			{
				Name:                 "Registry",
				QualName:             "mylib::Registry",
				Namespace:            "mylib",
				IsHandle:             true,
				HasPublicDefaultCtor: true,
				HasPublicDtor:        true,
				Methods: []apispec.Function{
					{
						Name:     "IsReady",
						QualName: "mylib::Registry::IsReady",
						ReturnType: apispec.TypeRef{
							Kind:     apispec.TypeValue,
							Name:     "absl::StatusOr<bool>",
							QualType: "absl::StatusOr<bool>",
						},
						SourceFile: src,
					},
				},
				SourceFile: src,
			},
		},
	}
	cfg := BridgeConfig{
		ExternalTypes: []string{"absl::StatusOr"},
		ErrorTypes: map[string]string{
			"absl::StatusOr": `if (!{result}.ok()) { _pw.write_error(std::string({result}.status().message())); }`,
		},
	}

	output := GenerateProtoWithConfig(spec, "mylib", cfg)

	if err := ValidateProto(output, "mylib"); err != nil {
		t.Fatalf("generated proto does not compile: %v\n%s", err, output)
	}
	if got := responseResultType(t, output, "RegistryIsReadyResponse"); got != "bool" {
		t.Fatalf("result field type = %q, want bool", got)
	}
	if strings.Contains(output, "message bool {") {
		t.Fatalf("a placeholder message shadows the scalar bool:\n%s", output)
	}
}

// responseResultType returns the type of the `result` field of the named
// response message in a generated proto.
func responseResultType(t *testing.T, proto, message string) string {
	t.Helper()
	_, body, ok := strings.Cut(proto, "message "+message+" {\n")
	if !ok {
		t.Fatalf("message %s not found:\n%s", message, proto)
	}
	body, _, _ = strings.Cut(body, "}")
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "result" {
			return fields[0]
		}
	}
	t.Fatalf("message %s has no result field:\n%s", message, body)
	return ""
}
