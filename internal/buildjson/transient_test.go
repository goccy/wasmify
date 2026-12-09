package buildjson

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The scenario mirrors a Perl Makefile.PL feature probe captured mid-build:
// tmp.c is compiled and linked, the probe answers, and the temp files are
// unlinked — while the real objects and archives survive on disk.
func TestMarkTransientSteps(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("real.c")
	write("real.o")
	write("libreal.a")

	steps := []BuildStep{
		{ID: 1, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"real.c"}, OutputFile: "real.o"},
		{ID: 2, Type: StepArchive, Executable: "ar", WorkDir: dir,
			InputFiles: []string{"real.o"}, OutputFile: "libreal.a"},
		// Probe: compile tmp.o then link the probe executable; both files
		// were deleted by the build before the capture ended.
		{ID: 3, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"tmp123.c"}, OutputFile: "tmp123.o"},
		{ID: 4, Type: StepLink, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"tmp123.o"}, OutputFile: "tmp123"},
	}

	var log bytes.Buffer
	MarkTransientSteps(steps, &log)

	if steps[0].WasmSkip || steps[1].WasmSkip {
		t.Fatalf("surviving steps were marked: compile=%v archive=%v",
			steps[0].WasmSkip, steps[1].WasmSkip)
	}
	if !steps[3].WasmSkip {
		t.Fatalf("probe link (deleted output) was not marked")
	}
	// The probe link no longer consumes tmp123.o, so its compile step must
	// unwind too.
	if !steps[2].WasmSkip {
		t.Fatalf("probe compile (deleted output, only consumed by a transient link) was not marked")
	}
	if got := strings.Count(log.String(), "wasm_skip"); got != 2 {
		t.Fatalf("progress lines = %d, want 2:\n%s", got, log.String())
	}
}

// A deleted output that a surviving later step still consumes must NOT be
// marked: replay order rebuilds it, and skipping it would corrupt the chain.
func TestMarkTransientStepsKeepsConsumedIntermediates(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "final"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	steps := []BuildStep{
		// mid.o was deleted after linking (a build that cleans objects),
		// but the surviving link consumes it.
		{ID: 1, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"mid.c"}, OutputFile: "mid.o"},
		{ID: 2, Type: StepLink, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"mid.o"}, OutputFile: "final"},
	}

	MarkTransientSteps(steps, nil)

	if steps[0].WasmSkip {
		t.Fatalf("intermediate consumed by a surviving link was marked transient")
	}
	if steps[1].WasmSkip {
		t.Fatalf("surviving final link was marked transient")
	}
}

// Steps already skipped by the developer must stay skipped and must not keep
// other deleted outputs alive.
func TestMarkTransientStepsIgnoresPreskipped(t *testing.T) {
	dir := t.TempDir()

	steps := []BuildStep{
		{ID: 1, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"gone.c"}, OutputFile: "gone.o"},
		{ID: 2, Type: StepLink, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"gone.o"}, OutputFile: "gone",
			WasmSkip: true, WasmSkipReason: "developer decision"},
	}

	MarkTransientSteps(steps, nil)

	if steps[1].WasmSkipReason != "developer decision" {
		t.Fatalf("pre-existing skip reason was overwritten: %q", steps[1].WasmSkipReason)
	}
	// The pre-skipped link consumes nothing, so gone.o is transient.
	if !steps[0].WasmSkip {
		t.Fatalf("deleted output consumed only by a pre-skipped step was not marked")
	}
}

// A capture taken from a build system's action graph lists every action of
// the dependency graph, but building library `a` writes only a's own
// outputs: the objects and archive of its dependency `b` were never
// written. b's sources are present, so its steps replay and must survive.
func TestMarkTransientStepsKeepsUnbuiltDependencySteps(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.cc", "b.cc", "a.o", "liba.a"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	steps := []BuildStep{
		{ID: 1, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"b.cc"}, OutputFile: "b.o"},
		{ID: 2, Type: StepArchive, Executable: "ar", WorkDir: dir,
			InputFiles: []string{"b.o"}, OutputFile: "libb.a"},
		{ID: 3, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"a.cc"}, OutputFile: "a.o"},
		// a's archive holds only a's own objects, so no surviving step
		// consumes libb.a or b.o.
		{ID: 4, Type: StepArchive, Executable: "ar", WorkDir: dir,
			InputFiles: []string{"a.o"}, OutputFile: "liba.a"},
	}

	var log bytes.Buffer
	MarkTransientSteps(steps, &log)

	for _, s := range steps {
		if s.WasmSkip {
			t.Errorf("step %d (%s -> %s) was marked: %s", s.ID, s.Type, s.OutputFile, s.WasmSkipReason)
		}
	}
	if log.Len() != 0 {
		t.Errorf("progress output for a capture with nothing to mark:\n%s", log.String())
	}
}

// The steps of an action graph need not be listed in dependency order: an
// archive listed before the compile that produces its member still replays.
func TestMarkTransientStepsKeepsUnbuiltStepsListedOutOfOrder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.cc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	steps := []BuildStep{
		{ID: 1, Type: StepArchive, Executable: "ar", WorkDir: dir,
			InputFiles: []string{"b.o"}, OutputFile: "libb.a"},
		{ID: 2, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"b.cc"}, OutputFile: "b.o"},
	}

	MarkTransientSteps(steps, nil)

	if steps[0].WasmSkip || steps[1].WasmSkip {
		t.Fatalf("replayable steps were marked: archive=%v compile=%v",
			steps[0].WasmSkip, steps[1].WasmSkip)
	}
}

// A probe next to never-built dependency steps is still dropped: its source
// is gone, while the dependency's source is present.
func TestMarkTransientStepsMarksProbeAmongUnbuiltSteps(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.cc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	steps := []BuildStep{
		{ID: 1, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"b.cc"}, OutputFile: "b.o"},
		{ID: 2, Type: StepCompile, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"tmp123.c"}, OutputFile: "tmp123.o"},
		{ID: 3, Type: StepLink, Executable: "clang", WorkDir: dir,
			InputFiles: []string{"tmp123.o"}, OutputFile: "tmp123"},
	}

	MarkTransientSteps(steps, nil)

	if steps[0].WasmSkip {
		t.Errorf("never-built step with its source present was marked")
	}
	if !steps[1].WasmSkip || !steps[2].WasmSkip {
		t.Errorf("probe steps were not marked: compile=%v link=%v", steps[1].WasmSkip, steps[2].WasmSkip)
	}
}
