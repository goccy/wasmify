package buildjson

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// MarkTransientSteps flags captured compile/link/archive steps that the
// captured build ran as a probe and then threw away — the classic case is a
// configure-style feature test (autoconf, or a Perl Makefile.PL compiling
// tmp$$.c) whose temp source and output are unlinked as soon as the probe
// answers. Such a step can never be replayed (its inputs are gone with it)
// and contributes nothing to the final artifacts, so it is marked wasm_skip
// and `wasmify wasm-build` ignores it deterministically instead of failing
// on the vanished file.
//
// A step is marked when all three hold:
//
//   - its output file does not exist on disk;
//   - it cannot be replayed: one of its inputs neither exists on disk nor is
//     the output of a step that can itself be replayed;
//   - no surviving later step consumes its output.
//
// A missing output alone says nothing. A capture taken from a build
// system's action graph (Bazel's aquery) lists every action of the
// dependency graph, while building a library runs only the actions that
// library's own outputs need: the objects and archives of its dependencies
// were never written. Their sources are all present, so wasm-build compiles
// them from source like any other step.
//
// Steps are scanned in reverse so that a chain of transient steps (compile
// tmp.o, then link tmp.o into a probe executable) unwinds: once the probe
// link is marked, nothing consumes tmp.o any more and its compile step is
// marked too. Steps already carrying wasm_skip are left untouched. Marked
// steps are reported to progress (one line each) so a capture that silently
// drops a step the developer expected to survive is visible in the log.
//
// Call this after the capture finished, while the build tree still reflects
// the capture's end state; statting the tree at any later time would judge
// files the developer cleaned up manually.
func MarkTransientSteps(steps []BuildStep, progress io.Writer) {
	replays := replayableSteps(steps)

	// consumed holds the resolved output paths that some surviving later
	// step reads. Built incrementally during the reverse scan: when we visit
	// step i, consumed already reflects exactly the steps after i.
	consumed := make(map[string]bool)

	addInputs := func(s BuildStep) {
		for _, in := range s.InputFiles {
			consumed[resolveStepPath(s.WorkDir, in)] = true
		}
	}

	for i := len(steps) - 1; i >= 0; i-- {
		s := &steps[i]
		// Only compile/link/archive steps replay in wasm-build; anything
		// else (and anything already skipped) neither survives nor keeps
		// another step's output alive.
		if !replaysInWasmBuild(*s) {
			continue
		}
		if s.OutputFile != "" && !replays[i] {
			out := resolveStepPath(s.WorkDir, s.OutputFile)
			if !fileExists(out) && !consumed[out] {
				s.WasmSkip = true
				s.WasmSkipReason = "transient probe artifact: inputs and output deleted by the captured build, output consumed by no other step"
				if progress != nil {
					_, _ = fmt.Fprintf(progress, "[generate-build] step %d (%s %s): output %s and its inputs were deleted by the build; marking wasm_skip (probe/scratch artifact)\n",
						s.ID, s.Type, filepath.Base(s.Executable), s.OutputFile)
				}
				continue
			}
		}
		addInputs(*s)
	}
}

// replaysInWasmBuild reports whether wasm-build replays the step: a
// compile, link or archive step that carries no wasm_skip.
func replaysInWasmBuild(s BuildStep) bool {
	if s.WasmSkip {
		return false
	}
	return s.Type == StepCompile || s.Type == StepLink || s.Type == StepArchive
}

// replayableSteps reports, per step, whether wasm-build can replay it from
// what the capture left behind: every input either exists on disk or is the
// output of a step that can itself be replayed. Steps wasm-build does not
// replay are never replayable, so they keep no dependent step alive.
func replayableSteps(steps []BuildStep) []bool {
	// producer maps a resolved output path to the last step writing it,
	// which is the one whose result a later reader sees.
	producer := make(map[string]int, len(steps))
	for i, s := range steps {
		if s.OutputFile != "" && replaysInWasmBuild(s) {
			producer[resolveStepPath(s.WorkDir, s.OutputFile)] = i
		}
	}

	const (
		unknown = iota
		visiting
		yes
		no
	)
	verdict := make([]int, len(steps))
	var replayable func(i int) bool
	replayable = func(i int) bool {
		switch verdict[i] {
		case yes:
			return true
		case no, visiting:
			// visiting: the step reads, through other steps, a file only
			// it produces. Nothing on disk breaks the cycle, so no replay
			// order can start it.
			return false
		}
		verdict[i] = visiting
		result := yes
		if !replaysInWasmBuild(steps[i]) {
			result = no
		}
		for _, in := range steps[i].InputFiles {
			if result == no {
				break
			}
			path := resolveStepPath(steps[i].WorkDir, in)
			if fileExists(path) {
				continue
			}
			p, ok := producer[path]
			if !ok || p == i || !replayable(p) {
				result = no
			}
		}
		verdict[i] = result
		return result == yes
	}

	out := make([]bool, len(steps))
	for i := range steps {
		out[i] = replayable(i)
	}
	return out
}

// fileExists reports whether path names an existing file. An error other
// than "does not exist" (a permission problem, say) counts as existing: the
// file was not shown to be deleted.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
}

// resolveStepPath resolves a path recorded in a build step against the
// step's working directory, cleaning it for map-key comparison.
func resolveStepPath(workDir, p string) string {
	if !filepath.IsAbs(p) && workDir != "" {
		p = filepath.Join(workDir, p)
	}
	return filepath.Clean(p)
}
