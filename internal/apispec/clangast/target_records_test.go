package clangast

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
)

// recordsAST declares one function, mylib::Helper, in the file clang
// reported as nodeFile.
func recordsAST(nodeFile string) string {
	return fmt.Sprintf(`{
		"kind": "TranslationUnitDecl",
		"inner": [{
			"kind": "NamespaceDecl",
			"name": "mylib",
			"loc": {"file": %q},
			"inner": [{
				"kind": "FunctionDecl",
				"name": "Helper",
				"loc": {"file": %q},
				"type": {"qualType": "int ()"}
			}]
		}]
	}`, nodeFile, nodeFile)
}

func parseWithRecord(t *testing.T, nodeFile, target, record string) *apispec.APISpec {
	t.Helper()
	spec, err := ParseStreamWithOptions(strings.NewReader(recordsAST(nodeFile)), []string{target}, ParseOptions{
		Records: map[string]string{target: record},
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return spec
}

func TestParseStream_TargetRecord_NonCanonicalSpelling(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	helper := writeHeader(t, dir, "helper.h")

	// What clang reports for helper.h first reached through
	// extra/more.h's `#include "../helper.h"`.
	spec := parseWithRecord(t, filepath.Join(dir, "extra")+"/../helper.h", helper, "helper.h")

	if len(spec.Functions) != 1 {
		t.Fatalf("functions = %+v, want mylib::Helper", spec.Functions)
	}
	if got := spec.Functions[0].SourceFile; got != "helper.h" {
		t.Errorf("SourceFile = %q, want the record %q", got, "helper.h")
	}
}

func TestParseStream_TargetRecord_SymlinkedSpelling(t *testing.T) {
	dir := t.TempDir()
	helper := writeHeader(t, dir, "real/helper.h")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filepath.Dir(helper), link); err != nil {
		t.Fatal(err)
	}

	spec := parseWithRecord(t, filepath.Join(link, "helper.h"), helper, "inc/helper.h")

	if len(spec.Functions) != 1 || spec.Functions[0].SourceFile != "inc/helper.h" {
		t.Errorf("functions = %+v, want mylib::Helper recorded as inc/helper.h", spec.Functions)
	}
}

func TestParseStream_TargetWithoutRecord_KeepsReportedPath(t *testing.T) {
	spec := parseWithRecord(t, "/src/mylib/helper.h", "/src/mylib/helper.h", "")

	if len(spec.Functions) != 1 || spec.Functions[0].SourceFile != "/src/mylib/helper.h" {
		t.Errorf("functions = %+v, want mylib::Helper with the reported path", spec.Functions)
	}
}

func TestParseStream_RecordOutsideHeaderFiles_IsNotATarget(t *testing.T) {
	spec, err := ParseStreamWithOptions(strings.NewReader(recordsAST("/src/mylib/other.h")), []string{"/src/mylib/a.h"}, ParseOptions{
		Records: map[string]string{
			"/src/mylib/a.h":     "a.h",
			"/src/mylib/other.h": "other.h",
		},
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(spec.Functions) != 0 {
		t.Errorf("functions = %+v, want none: other.h is not in this batch", spec.Functions)
	}
}

// writeHeader creates a header under dir and returns its path.
func writeHeader(t *testing.T, dir, rel string) string {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("int Helper();\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A Bazel execroot reaches the project's sources through symlinks, so its
// spelling of a recorded header resolves to the header itself.
func TestParseStream_TargetRecord_ExecrootSpelling(t *testing.T) {
	dir := t.TempDir()
	foo := writeHeader(t, dir, "project/mylib/public/foo.h")
	execroot := filepath.Join(dir, "execroot/_main")
	if err := os.MkdirAll(execroot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "project/mylib"), filepath.Join(execroot, "mylib")); err != nil {
		t.Fatal(err)
	}

	spec := parseWithRecord(t, filepath.Join(execroot, "mylib/public/foo.h"), foo, "upstream/mylib/public/foo.h")

	if len(spec.Functions) != 1 || spec.Functions[0].SourceFile != "upstream/mylib/public/foo.h" {
		t.Errorf("functions = %+v, want mylib::Helper recorded as upstream/mylib/public/foo.h", spec.Functions)
	}
}

// A recorded header is matched by its file, not by the suffix match: a
// dependency's header that only shares the last path components is not it,
// and must not be recorded under its name.
func TestParseStream_TargetRecord_SameSuffixElsewhere_IsNotTheTarget(t *testing.T) {
	dir := t.TempDir()
	custom := writeHeader(t, dir, "cfg/src/util.h")
	dep := writeHeader(t, dir, "external/dep/src/util.h")

	spec := parseWithRecord(t, dep, custom, "src/util.h")

	if len(spec.Functions) != 0 {
		t.Errorf("functions = %+v, want none: %s is not the recorded %s", spec.Functions, dep, custom)
	}
}

// A header without a record keeps the suffix match, which pairs a Bazel
// execroot spelling with the project's when no symlink joins them.
func TestParseStream_TargetWithoutRecord_ExecrootSpelling(t *testing.T) {
	spec := parseWithRecord(t, "/bazel/execroot/_main/mylib/public/foo.h", "/project/mylib/public/foo.h", "")

	if len(spec.Functions) != 1 {
		t.Errorf("functions = %+v, want mylib::Helper", spec.Functions)
	}
}
