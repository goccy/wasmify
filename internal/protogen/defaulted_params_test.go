package protogen

import (
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// defaultedParamsSpec describes:
//
//	class Arg {
//	 public:
//	  Arg(int kind, int n = -1, std::optional<Mods> mods = std::nullopt);
//	  Arg(std::optional<Mods> mods, int n);
//	  int width(int base, std::optional<Mods> mods = std::nullopt) const;
//	  virtual int resolve(int base, std::optional<Mods> mods = std::nullopt);
//	};
//
// `Mods` is not a class of the spec, so the bridge cannot pass a
// std::optional<Mods>.
func defaultedParamsSpec() *apispec.APISpec {
	const src = "lib/arg.h"
	intType := apispec.TypeRef{Kind: apispec.TypePrimitive, Name: "int", QualType: "int"}
	mods := apispec.TypeRef{Kind: apispec.TypeValue, Name: "std::optional<Mods>", QualType: "std::optional<Mods>"}
	self := apispec.TypeRef{Kind: apispec.TypeHandle, Name: "lib::Arg", IsPointer: true}
	return &apispec.APISpec{
		Namespace: "lib",
		Classes: []apispec.Class{{
			Name: "Arg", QualName: "lib::Arg", Namespace: "lib",
			IsHandle: true, HasPublicDtor: true, SourceFile: src,
			Methods: []apispec.Function{
				{
					Name: "Arg", QualName: "lib::Arg::Arg", IsConstructor: true, Access: "public", SourceFile: src,
					ReturnType: self,
					Params: []apispec.Param{
						{Name: "kind", Type: intType},
						{Name: "n", Type: intType, HasDefault: true},
						{Name: "mods", Type: mods, HasDefault: true},
					},
				},
				{
					// The unbridgeable parameter is required here.
					Name: "Arg", QualName: "lib::Arg::Arg", IsConstructor: true, Access: "public", SourceFile: src,
					ReturnType: self,
					Params: []apispec.Param{
						{Name: "mods", Type: mods},
						{Name: "n", Type: intType},
					},
				},
				{
					Name: "width", QualName: "lib::Arg::width", IsConst: true, Access: "public", SourceFile: src,
					ReturnType: intType,
					Params: []apispec.Param{
						{Name: "base", Type: intType},
						{Name: "mods", Type: mods, HasDefault: true},
					},
				},
				{
					Name: "resolve", QualName: "lib::Arg::resolve", IsVirtual: true, Access: "public", SourceFile: src,
					ReturnType: intType,
					Params: []apispec.Param{
						{Name: "base", Type: intType},
						{Name: "mods", Type: mods, HasDefault: true},
					},
				},
			},
		}},
	}
}

// A trailing parameter with a default argument and a type the bridge cannot
// pass is left to its default, so the function stays in the API. The
// bridgeable defaulted parameter before it is still passed.
func TestGenerate_UnbridgeableDefaultedTrailingParamIsOmitted(t *testing.T) {
	proto := GenerateProtoWithConfig(defaultedParamsSpec(), "lib", DefaultBridgeConfig())
	if err := ValidateProto(proto, "lib"); err != nil {
		t.Fatalf("generated proto does not compile: %v\n%s", err, proto)
	}
	if got := messageFields(t, proto, "ArgNewRequest"); got != "int32 kind;int32 n;" {
		t.Errorf("constructor request fields = %q, want kind and n only", got)
	}
	if got := messageFields(t, proto, "ArgWidthRequest"); got != "Arg handle;int32 base;" {
		t.Errorf("method request fields = %q, want the receiver and base only", got)
	}
	// The constructor that requires the unbridgeable parameter, and the
	// virtual method, which keeps its full signature, are not exported.
	for _, absent := range []string{"rpc New2(", "rpc Resolve("} {
		if strings.Contains(proto, absent) {
			t.Errorf("proto exports %q:\n%s", absent, proto)
		}
	}

	bridge := GenerateBridgeWithConfig(defaultedParamsSpec(), "lib", "", DefaultBridgeConfig())
	for _, want := range []string{"new lib::Arg(kind, n)", "->width(base)"} {
		if !strings.Contains(bridge, want) {
			t.Errorf("bridge does not call %q:\n%s", want, bridge)
		}
	}
}

// The trim is the same when both generators see one spec, as gen-proto
// passes it, and when it is applied twice.
func TestOmitUnbridgeableDefaultedParams_Idempotent(t *testing.T) {
	spec := defaultedParamsSpec()
	first := GenerateProtoWithConfig(spec, "lib", DefaultBridgeConfig())
	_ = GenerateBridgeWithConfig(spec, "lib", "", DefaultBridgeConfig())
	second := GenerateProtoWithConfig(spec, "lib", DefaultBridgeConfig())
	if first != second {
		t.Fatalf("proto changed after the spec went through the generators once")
	}
	if n := len(spec.Classes[0].Methods[3].Params); n != 2 {
		t.Fatalf("virtual method has %d parameters, want its full signature of 2", n)
	}
}

// messageFields returns the fields of a proto message as "type name;" pairs,
// leaving out options and the trailing error field.
func messageFields(t *testing.T, proto, message string) string {
	t.Helper()
	_, body, ok := strings.Cut(proto, "message "+message+" {\n")
	if !ok {
		t.Fatalf("message %s not found:\n%s", message, proto)
	}
	body, _, _ = strings.Cut(body, "\n}")
	var out strings.Builder
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] == "option" || fields[1] == "error" {
			continue
		}
		out.WriteString(fields[0] + " " + fields[1] + ";")
	}
	return out.String()
}
