package protogen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec/clangast"
)

// errorWrapperHeader declares a StatusOr-like wrapper and methods returning
// it over the payload shapes the generator must agree with the parser on.
const errorWrapperHeader = `#pragma once
#include <memory>
#include <string>
#include <string_view>
#include <vector>

namespace mylib {
class Status {
 public:
  bool ok() const;
  std::string message() const;
};
template <typename T>
class StatusOr {
 public:
  bool ok() const;
  const Status& status() const;
  T& operator*();
  const T& operator*() const;
};
class Widget {
 public:
  Widget();
  int id() const;
};
class Holder {
 public:
  Holder();
  mylib::StatusOr<std::vector<Widget>> Many();
  mylib::StatusOr<std::vector<Widget>*> ManyPtr();
  mylib::StatusOr<std::vector<const char*>> Names();
  mylib::StatusOr<std::vector<int>::size_type> Count();
  mylib::StatusOr<std::vector<std::vector<Widget>>> Nested();
  mylib::StatusOr<std::vector<std::string_view>> Views();
  mylib::StatusOr<const std::vector<Widget>> ConstMany();
  const mylib::StatusOr<std::vector<Widget>>& Cached() const;
  mylib::StatusOr<std::vector<Widget>>* Shared();
};
}  // namespace mylib
`

// TestGenerateBridge_ErrorWrapperPayloads_RealClang parses errorWrapperHeader
// with clang and the real parser, generates the bridge and proto, and
// compiles the bridge: each payload shape must produce code that compiles
// and a wire shape the proto agrees with.
func TestGenerateBridge_ErrorWrapperPayloads_RealClang(t *testing.T) {
	clang, err := exec.LookPath("clang++")
	if err != nil {
		t.Skip("clang++ not found")
	}
	dir := t.TempDir()
	header := filepath.Join(dir, "widget.h")
	if err := os.WriteFile(header, []byte(errorWrapperHeader), 0o644); err != nil {
		t.Fatal(err)
	}
	flags := []string{"-std=c++20"}
	reader, cleanup, err := clangast.DumpASTStream(clang, header, flags)
	if err != nil {
		t.Fatalf("clang: %v", err)
	}
	spec, err := clangast.ParseStreamMulti(reader, []string{header})
	if waitErr := cleanup(); err == nil {
		err = waitErr
	}
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	clangast.PostProcessEnumTypes(spec)
	clangast.PostProcessHandleClasses(spec)
	clangast.PostProcessQualifyShortNames(spec)

	cfg := BridgeConfig{
		ExternalTypes: []string{"mylib::StatusOr"},
		ErrorTypes: map[string]string{
			"mylib::StatusOr": `if (!{result}.ok()) { _pw.write_error(std::string({result}.status().message())); }`,
		},
	}
	proto := GenerateProtoWithConfig(spec, "mylib", cfg)
	bridge := GenerateBridgeWithConfig(spec, "mylib", dir, cfg)

	for method, want := range map[string]string{
		"HolderManyResponse":      "repeated Widget result = 1 [(wasmify.wasm_owned_result) = true];",
		"HolderManyPtrResponse":   "repeated Widget result = 1;",
		"HolderNamesResponse":     "repeated string result = 1;",
		"HolderViewsResponse":     "repeated string result = 1;",
		"HolderConstManyResponse": "repeated Widget result = 1 [(wasmify.wasm_owned_result) = true];",
		"HolderCachedResponse":    "repeated Widget result = 1;",
		"HolderSharedResponse":    "repeated Widget result = 1;",
	} {
		if !strings.Contains(proto, "message "+method+" {") {
			t.Errorf("%s: method not generated; rpcs:\n%s", method, rpcLines(proto))
			continue
		}
		if msg := extractMessage(t, proto, method); !strings.Contains(msg, want) {
			t.Errorf("%s: want %q:\n%s", method, want, msg)
		}
	}
	if msg := extractMessage(t, proto, "HolderCountResponse"); strings.Contains(msg, "repeated") {
		t.Errorf("std::vector<int>::size_type is not a vector:\n%s", msg)
	}

	src := filepath.Join(dir, "api_bridge.cc")
	if err := os.WriteFile(src, []byte(bridge), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(clang, "-std=c++20", "-fsyntax-only", "-Wno-unknown-attributes", "-I", dir, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bridge does not compile: %v\n%s", err, out)
	}
}

func rpcLines(proto string) string {
	var out []string
	for _, l := range strings.Split(proto, "\n") {
		if strings.Contains(l, "rpc ") {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return strings.Join(out, "\n")
}
