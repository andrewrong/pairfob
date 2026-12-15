package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadDirHoldsCommittedFile(t *testing.T) {
	// covers: A1
	dir := t.TempDir()
	t.Setenv("PAIRFOB_UPLOAD_DIR", dir)
	data := []byte("png bytes")
	st, err := BeginAttachment(t.TempDir(), "image/png", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WriteAt(0, data); err != nil {
		t.Fatal(err)
	}
	rel, err := st.Commit(sumHex(data))
	if err != nil {
		t.Fatal(err)
	}
	base, err := AttachBase(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(base, dir+string(filepath.Separator)) {
		t.Fatalf("base %q not under %q", base, dir)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*", filepath.FromSlash(rel)))
	if len(matches) != 1 {
		t.Fatalf("committed file not found under upload dir, rel=%s", rel)
	}
	if got, _ := os.ReadFile(matches[0]); string(got) != string(data) {
		t.Fatalf("content = %q", got)
	}
}
