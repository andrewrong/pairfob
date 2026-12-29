package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUploadRetentionKeepsInProgressUpload(t *testing.T) {
	// covers: A2
	root, _, engine, client := uploadFixture(t)
	t.Setenv("TMPDIR", t.TempDir()) // the sweep also visits the default directory
	data := v2Pattern(1000)
	beginV2(t, client, testUUID(801), "op_retbegin00000000001", "a.png", data, "image/png", "w0:p1")
	base := uploadBaseOf(t, root)

	expired := filepath.Join(base, "0123456789abcdef0123456789abcdef")
	if err := os.MkdirAll(expired, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	if err := os.Chtimes(expired, old, old); err != nil {
		t.Fatal(err)
	}
	staged, _ := filepath.Glob(filepath.Join(base, "*", ".part"))
	if len(staged) != 1 {
		t.Fatalf("staged files = %v", staged)
	}
	stageDir := filepath.Dir(staged[0])
	if err := os.Chtimes(stageDir, old, old); err != nil {
		t.Fatal(err)
	}

	engine.SweepUploads(now)

	if _, err := os.Stat(expired); err == nil {
		t.Fatal("expired upload directory survived the sweep")
	}
	if _, err := os.Stat(staged[0]); err != nil {
		t.Fatalf("in-progress upload was removed: %v", err)
	}
}

func TestUploadRetentionCleansLegacyDirWhenRelocated(t *testing.T) {
	// covers: A2
	_, _, engine, _ := uploadFixture(t)
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("PAIRFOB_UPLOAD_DIR", t.TempDir())
	legacy := filepath.Join(os.TempDir(), "pairfob-attachments", "aaaaaaaaaaaaaaaa", "0123456789abcdef0123456789abcdef")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(legacy, old, old); err != nil {
		t.Fatal(err)
	}
	engine.SweepUploads(time.Now())
	if _, err := os.Stat(legacy); err == nil {
		t.Fatal("legacy upload directory survived")
	}
}
