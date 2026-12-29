package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func sumHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// isolateUploadDir keeps a test out of the upload directory that
// PAIRFOB_UPLOAD_DIR may name outside the test run.
func isolateUploadDir(t *testing.T) {
	t.Helper()
	t.Setenv(UploadDirEnv, filepath.Join(t.TempDir(), "uploads"))
}

func TestAttachmentFilename(t *testing.T) {
	cases := map[string]string{
		"image/png": "attachment.png", "IMAGE/JPEG": "attachment.jpg", "image/webp": "attachment.webp",
		"audio/mp4": "attachment.m4a", "audio/webm": "attachment.webm",
	}
	for mime, want := range cases {
		if got, ok := AttachmentFilename(mime); !ok || got != want {
			t.Errorf("AttachmentFilename(%q) = %q, %v; want %q", mime, got, ok, want)
		}
	}
	for _, mime := range []string{"text/plain", "image/gif", "image/svg+xml", "application/pdf", ""} {
		if _, ok := AttachmentFilename(mime); ok {
			t.Errorf("AttachmentFilename(%q) accepted", mime)
		}
	}
}

func TestUploadV2RejectsTypeAndSizeInStore(t *testing.T) {
	isolateUploadDir(t)
	root := t.TempDir()
	if _, err := BeginAttachment(root, "text/plain", 1); !errors.Is(err, ErrAttachType) {
		t.Fatalf("text/plain err=%v, want ErrAttachType", err)
	}
	if _, err := BeginAttachment(root, "image/png", AttachMaxFileBytes+1); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize err=%v, want ErrTooLarge", err)
	}
	base, _ := AttachBase(root)
	if _, err := os.Stat(base); err == nil {
		t.Fatalf("base %s created for a rejected upload", base)
	}
}

func TestUploadV2CommitPublishesIntoNewDirectory(t *testing.T) {
	isolateUploadDir(t)
	root := t.TempDir()
	data := []byte("png bytes")
	st, err := BeginAttachment(root, "image/png", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WriteAt(0, data[:4]); err != nil {
		t.Fatal(err)
	}
	// Replayed and skipped offsets conflict and write nothing.
	for _, offset := range []int64{0, 6} {
		if err := st.WriteAt(offset, data[4:]); !errors.Is(err, ErrConflict) {
			t.Fatalf("offset %d err=%v, want ErrConflict", offset, err)
		}
	}
	if st.Wrote() != 4 {
		t.Fatalf("wrote=%d after rejected writes", st.Wrote())
	}
	if _, err := st.Commit(sumHex(data)); !errors.Is(err, ErrConflict) {
		t.Fatalf("early commit err=%v, want ErrConflict", err)
	}
	if err := st.WriteAt(4, data[4:]); err != nil {
		t.Fatal(err)
	}
	rel, err := st.Commit(sumHex(data))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := AttachBase(root)
	got, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel)))
	if err != nil || string(got) != string(data) {
		t.Fatalf("published file = %q, %v", got, err)
	}
	if filepath.Base(rel) != "attachment.png" || filepath.Dir(rel) == "." {
		t.Fatalf("rel=%q", rel)
	}
	entries, _ := os.ReadDir(filepath.Join(base, filepath.Dir(rel)))
	if len(entries) != 1 {
		t.Fatalf("directory has %d entries, want 1", len(entries))
	}
}

func TestUploadV2RejectsChecksumAndLeavesNothing(t *testing.T) {
	isolateUploadDir(t)
	root := t.TempDir()
	st, err := BeginAttachment(root, "image/jpeg", 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WriteAt(0, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Commit(sumHex([]byte("xyz"))); !errors.Is(err, ErrChecksum) {
		t.Fatalf("err=%v, want ErrChecksum", err)
	}
	base, _ := AttachBase(root)
	entries, _ := os.ReadDir(base)
	if len(entries) != 0 {
		t.Fatalf("base holds %d entries after a rejected commit", len(entries))
	}
}

func TestAttachAbortRemovesStaging(t *testing.T) {
	isolateUploadDir(t)
	root := t.TempDir()
	st, err := BeginAttachment(root, "image/webp", 10)
	if err != nil {
		t.Fatal(err)
	}
	st.Abort()
	st.Abort()
	base, _ := AttachBase(root)
	if entries, _ := os.ReadDir(base); len(entries) != 0 {
		t.Fatalf("base holds %d entries after abort", len(entries))
	}
}
