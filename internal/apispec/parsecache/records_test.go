package parsecache

import (
	"os"
	"path/filepath"
	"testing"
)

func TestComputeBatchDigestWithRecords(t *testing.T) {
	h := filepath.Join(t.TempDir(), "a.h")
	if err := os.WriteFile(h, []byte("int a();\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	batch := []string{h}
	digest := func(records map[string]string) string {
		t.Helper()
		d, err := ComputeBatchDigestWithRecords(batch, records, nil, "v1")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}

	plain, err := ComputeBatchDigest(batch, nil, "v1")
	if err != nil {
		t.Fatal(err)
	}
	// No records: the digest an auto-discovery run has always used, so its
	// cache survives.
	if got := digest(nil); got != plain {
		t.Errorf("digest without records = %s, want ComputeBatchDigest's %s", got, plain)
	}
	// The cached spec carries the recorded names, so they key the batch.
	if digest(map[string]string{h: "a.h"}) == digest(map[string]string{h: "inc/a.h"}) {
		t.Error("digest does not change with the recorded name")
	}
	if digest(map[string]string{h: "a.h"}) == plain {
		t.Error("digest with a record equals the one without")
	}
}
