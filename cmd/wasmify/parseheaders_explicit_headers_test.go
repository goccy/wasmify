package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/wasmify/internal/apispec"
	"github.com/goccy/wasmify/internal/state"
)

// batchRecorder is a runBatchClang stand-in that records each batch and
// the ExternalTypes allow-list in effect when it was parsed.
type batchRecorder struct {
	batches [][]string
	allowed [][]string
	records []map[string]string
}

func (r *batchRecorder) handler(_ string, _ string, batch []string, _ []string) (*apispec.APISpec, error) {
	r.batches = append(r.batches, append([]string(nil), batch...))
	r.allowed = append(r.allowed, append([]string(nil), runBatchAllowedExternalClasses...))
	r.records = append(r.records, maps.Clone(runBatchRecords))
	spec := &apispec.APISpec{}
	for _, h := range batch {
		name := "from_" + sanitize(filepath.Base(h))
		spec.Functions = append(spec.Functions, apispec.Function{
			Name:       name,
			QualName:   name,
			ReturnType: apispec.TypeRef{Kind: apispec.TypePrimitive, Name: "int"},
		})
	}
	return spec, nil
}

func (f *fixture) installBatchRecorder() *batchRecorder {
	f.t.Helper()
	f.installStub(&clangStub{})
	r := &batchRecorder{}
	runBatchClang = r.handler
	return r
}

func (f *fixture) setExternalTypes(types ...string) {
	f.t.Helper()
	s, err := state.Load(f.root)
	if err != nil {
		f.t.Fatalf("load wasmify.json: %v", err)
	}
	s.Bridge = &state.BridgeConfig{ExternalTypes: types}
	if err := state.Save(f.root, s); err != nil {
		f.t.Fatalf("save wasmify.json: %v", err)
	}
}

func TestParseHeaders_MultipleExplicitHeaders_ParsedTogether(t *testing.T) {
	f := newFixture(t, []string{"a.h", "b.h", "c.h"}, nil, [][]int{{0}, {1}, {2}})
	rec := f.installBatchRecorder()

	// Relative, as typed on the command line: the umbrella header lives in
	// a temp dir, so they must reach it as absolute paths.
	if stderr, err := f.runParseHeaders("--header", "a.h", "--header", "b.h"); err != nil {
		t.Fatalf("parse-headers: %v\nstderr:\n%s", err, stderr)
	}

	// filepath.Abs resolves against the real cwd, which differs from
	// t.TempDir() where the temp dir sits behind a symlink (macOS /var).
	root, err := filepath.EvalSymlinks(f.root)
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	want := [][]string{{filepath.Join(root, "a.h"), filepath.Join(root, "b.h")}}
	if !slices.EqualFunc(rec.batches, want, slices.Equal) {
		t.Errorf("batches = %v, want %v", rec.batches, want)
	}
	spec, err := apispec.Load(f.root)
	if err != nil {
		t.Fatalf("load api-spec: %v", err)
	}
	if len(spec.Functions) != 2 {
		t.Errorf("api-spec has %d functions, want 2: %+v", len(spec.Functions), spec.Functions)
	}
}

func TestParseHeaders_ExplicitHeaders_ApplyExternalTypes(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"one header", []string{"--header", "a.h"}},
		{"two headers", []string{"--header", "a.h", "--header", "b.h"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, []string{"a.h", "b.h"}, nil, [][]int{{0, 1}})
			f.setExternalTypes("ext::Thing")
			rec := f.installBatchRecorder()

			if stderr, err := f.runParseHeaders(tc.args...); err != nil {
				t.Fatalf("parse-headers: %v\nstderr:\n%s", err, stderr)
			}
			if len(rec.allowed) == 0 {
				t.Fatal("no batch was parsed")
			}
			for i, allowed := range rec.allowed {
				if !slices.Equal(allowed, []string{"ext::Thing"}) {
					t.Errorf("batch %d parsed with allowed external classes %v, want [ext::Thing]", i, allowed)
				}
			}
		})
	}
}

func TestParseHeaders_ExplicitHeaderDroppedByMerge_Errors(t *testing.T) {
	f := newFixture(t, []string{"a.h", "b.h"}, nil, [][]int{{0, 1}})
	f.installBatchRecorder()
	// What the umbrella merge does with a header that does not compile
	// on its own: leaves it out of every batch.
	mergeCompatibleGroupsFn = func(_ string, groups [][]string, _ []string) [][]string {
		var out [][]string
		for _, g := range groups {
			var kept []string
			for _, h := range g {
				if filepath.Base(h) != "b.h" {
					kept = append(kept, h)
				}
			}
			out = append(out, kept)
		}
		return out
	}

	stderr, err := f.runParseHeaders("--header", "a.h", "--header", "b.h")
	if err == nil {
		t.Fatalf("parse-headers succeeded without b.h; want an error naming it\nstderr:\n%s", stderr)
	}
	if !strings.Contains(err.Error(), "flags: b.h") {
		t.Errorf("error %q does not name b.h as typed", err)
	}
}

func TestParseHeaders_ExplicitHeaders_KeepDiscoveryCache(t *testing.T) {
	f := newFixture(t, []string{"a.h", "b.h", "c.h"}, nil, [][]int{{0}, {1}, {2}})
	f.installBatchRecorder()

	if stderr, err := f.runParseHeaders(); err != nil {
		t.Fatalf("discovery run: %v\nstderr:\n%s", err, stderr)
	}
	if stderr, err := f.runParseHeaders("--header", "a.h", "--header", "b.h"); err != nil {
		t.Fatalf("--header run: %v\nstderr:\n%s", err, stderr)
	}
	stderr, err := f.runParseHeaders()
	if err != nil {
		t.Fatalf("second discovery run: %v\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "group cache hit") {
		t.Errorf("second discovery run missed the group cache\nstderr:\n%s", stderr)
	}
	if hit, miss := parseCacheStats(t, stderr); hit != 3 || miss != 0 {
		t.Errorf("second discovery run: batch cache %d hit, %d miss; want 3 hit, 0 miss", hit, miss)
	}
}

// batchCacheFiles counts the batch cache files anywhere under the data dir.
func (f *fixture) batchCacheFiles() int {
	f.t.Helper()
	n := 0
	err := filepath.WalkDir(f.dataDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasPrefix(d.Name(), "batch-") {
			n++
		}
		return nil
	})
	if err != nil {
		f.t.Fatalf("walk data dir: %v", err)
	}
	return n
}

func TestParseHeaders_ExplicitHeaders_PruneTheirOwnCache(t *testing.T) {
	f := newFixture(t, []string{"a.h", "b.h"}, nil, [][]int{{0, 1}})
	f.installBatchRecorder()

	for i := range 3 {
		if err := os.WriteFile(f.headers["a.h"], []byte(fmt.Sprintf("int a%d(void);\n", i)), 0o644); err != nil {
			t.Fatalf("edit a.h: %v", err)
		}
		if stderr, err := f.runParseHeaders("--header", "a.h", "--header", "b.h"); err != nil {
			t.Fatalf("run %d: %v\nstderr:\n%s", i, err, stderr)
		}
	}
	if n := f.batchCacheFiles(); n != 1 {
		t.Errorf("%d batch cache files after three --header runs over one batch, want 1", n)
	}
}

func TestParseHeaders_ExplicitHeadersForce_KeepDiscoveryCache(t *testing.T) {
	f := newFixture(t, []string{"a.h", "b.h", "c.h"}, nil, [][]int{{0}, {1}, {2}})
	f.installBatchRecorder()

	if stderr, err := f.runParseHeaders(); err != nil {
		t.Fatalf("discovery run: %v\nstderr:\n%s", err, stderr)
	}
	if stderr, err := f.runParseHeaders("--force", "--header", "a.h", "--header", "b.h"); err != nil {
		t.Fatalf("--header --force run: %v\nstderr:\n%s", err, stderr)
	}
	stderr, err := f.runParseHeaders()
	if err != nil {
		t.Fatalf("second discovery run: %v\nstderr:\n%s", err, stderr)
	}
	if hit, miss := parseCacheStats(t, stderr); hit != 3 || miss != 0 {
		t.Errorf("second discovery run: batch cache %d hit, %d miss; want 3 hit, 0 miss", hit, miss)
	}
}

func TestParseHeaders_ExplicitHeaderDroppedOnStaleGroupRetry_Errors(t *testing.T) {
	f := newFixture(t, []string{"a.h", "b.h"}, nil, [][]int{{0, 1}})
	f.installBatchRecorder()
	if stderr, err := f.runParseHeaders("--header", "a.h", "--header", "b.h"); err != nil {
		t.Fatalf("first run: %v\nstderr:\n%s", err, stderr)
	}

	// b.h is edited so that it no longer compiles: the cached group fails
	// to parse, and the recomputed merge leaves b.h out.
	if err := os.WriteFile(f.headers["b.h"], []byte("broken\n"), 0o644); err != nil {
		t.Fatalf("edit b.h: %v", err)
	}
	failed := false
	runBatchClang = func(_ string, _ string, batch []string, _ []string) (*apispec.APISpec, error) {
		if !failed {
			failed = true
			return nil, errors.New("clang failed")
		}
		return &apispec.APISpec{Functions: []apispec.Function{{Name: "a", QualName: "a"}}}, nil
	}
	mergeCompatibleGroupsFn = func(_ string, groups [][]string, _ []string) [][]string {
		return [][]string{{groups[0][0]}}
	}

	stderr, err := f.runParseHeaders("--header", "a.h", "--header", "b.h")
	if err == nil || !strings.Contains(err.Error(), "b.h") {
		t.Fatalf("err = %v, want an error naming b.h\nstderr:\n%s", err, stderr)
	}
}

func TestParseHeaders_ExplicitHeaderMissing_Errors(t *testing.T) {
	f := newFixture(t, []string{"a.h"}, nil, [][]int{{0}})
	f.installBatchRecorder()

	_, err := f.runParseHeaders("--header", "a.h", "--header", "nope.h")
	if err == nil || !strings.Contains(err.Error(), "nope.h") || strings.Contains(err.Error(), "does not compile") {
		t.Fatalf("err = %v, want a missing-file error naming nope.h", err)
	}
}

func TestParseHeaders_ExplicitHeaderIsDirectory_Errors(t *testing.T) {
	f := newFixture(t, []string{"a.h"}, nil, [][]int{{0}})
	f.installBatchRecorder()
	if err := os.Mkdir(filepath.Join(f.root, "include"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	_, err := f.runParseHeaders("--header", "a.h", "--header", "include")
	if err == nil || !strings.Contains(err.Error(), "include") || strings.Contains(err.Error(), "does not compile") {
		t.Fatalf("err = %v, want an error naming the directory include", err)
	}
}

// TestParseHeaders_ExplicitHeaders_RealClang runs the real merge and parser
// over two --headers, which the stubbed tests above cannot cover: both
// headers' declarations are kept and record the paths as typed, as one
// --header does, rather than the absolute paths the umbrella needs.
func TestParseHeaders_ExplicitHeaders_RealClang(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang not found")
	}
	f := newFixture(t, []string{"a.h"}, nil, [][]int{{0}})
	f.writeHeader("inc/a.h", "#pragma once\nnamespace mylib { int A(int x); }\n")
	f.writeHeader("inc/b.h", "#pragma once\nnamespace mylib { int B(int x); }\n")

	if stderr, err := f.runParseHeaders("--header", "inc/a.h", "--header", "inc/b.h"); err != nil {
		t.Fatalf("parse-headers: %v\nstderr:\n%s", err, stderr)
	}
	spec, err := apispec.Load(f.root)
	if err != nil {
		t.Fatalf("load api-spec: %v", err)
	}
	got := map[string]string{}
	for _, fn := range spec.Functions {
		got[fn.QualName] = fn.SourceFile
	}
	want := map[string]string{"mylib::A": "inc/a.h", "mylib::B": "inc/b.h"}
	if !maps.Equal(got, want) {
		t.Errorf("functions (qual name -> source_file) = %v, want %v", got, want)
	}
}

func (f *fixture) writeHeader(rel, body string) {
	f.t.Helper()
	path := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		f.t.Fatalf("write %s: %v", rel, err)
	}
}

func TestParseHeaders_ExplicitHeaders_RecordTypedPaths(t *testing.T) {
	f := newFixture(t, []string{"a.h"}, nil, [][]int{{0}})
	f.writeHeader("inc/b.h", "int b(void);\n")
	rec := f.installBatchRecorder()

	if stderr, err := f.runParseHeaders("--header", "a.h", "--header", "./inc/b.h"); err != nil {
		t.Fatalf("parse-headers: %v\nstderr:\n%s", err, stderr)
	}
	root, err := filepath.EvalSymlinks(f.root)
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	want := map[string]string{
		filepath.Join(root, "a.h"):     "a.h",
		filepath.Join(root, "inc/b.h"): "inc/b.h",
	}
	if len(rec.records) == 0 || !maps.Equal(rec.records[0], want) {
		t.Errorf("records = %v, want %v", rec.records, want)
	}
}
