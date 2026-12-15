package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadV2RejectsOversize(t *testing.T) {
	root, _, _, client := uploadFixture(t)
	data := make([]byte, 20<<20+1)
	_, err := client.RPCTimeout("WorkspaceUploadBeginV2", map[string]any{
		"pane_id": "w0:p1", "upload_id": testUUID(701), "operation_id": "op_rejectsize00000001",
		"name": "big.png", "size": len(data), "sha256": optsChecksum(data), "mime": "image/png",
	}, testUploadTimeout)
	if err == nil || err.Error() != "too_large" {
		t.Fatalf("oversize begin err=%v, want too_large", err)
	}
	if files := attachFiles(t, root); len(files) != 0 {
		t.Fatalf("files left behind: %v", files)
	}
}

func TestUploadV2RejectsUnknownPane(t *testing.T) {
	root, _, _, client := uploadFixture(t)
	data := []byte("\x89PNG")
	_, err := client.RPCTimeout("WorkspaceUploadBeginV2", map[string]any{
		"pane_id": "w9:p9", "upload_id": testUUID(703), "operation_id": "op_rejectpane00000001",
		"name": "a.png", "size": len(data), "sha256": optsChecksum(data), "mime": "image/png",
	}, testUploadTimeout)
	if err == nil {
		t.Fatal("begin on unknown pane succeeded")
	}
	if files := attachFiles(t, root); len(files) != 0 {
		t.Fatalf("files left behind: %v", files)
	}
}

func TestUploadV2SequentialRejectsWrongOffset(t *testing.T) {
	root, _, _, client := uploadFixture(t)
	data := v2Pattern(300000)
	uuid := testUUID(704)
	beginV2(t, client, uuid, "op_seqbegin0000000001", "a.png", data, "image/png", "w0:p1")
	if _, err := writeV2(t, client, uuid, "op_seqwrite0000000001", 0, data[:131072], "w0:p1"); err != nil {
		t.Fatal(err)
	}
	// Skipping ahead and re-sending an old offset are both conflicts.
	for _, offset := range []int{0, 262144} {
		if _, err := writeV2(t, client, uuid, "op_seqwrite00000000"+string(rune('a'+offset/131072)), offset, data[offset:offset+1000], "w0:p1"); err == nil || err.Error() != "conflict" {
			t.Fatalf("write at offset %d err=%v, want conflict", offset, err)
		}
	}
	status, err := statusV2(t, client, uuid, "w0:p1")
	if err != nil {
		t.Fatal(err)
	}
	if status["offset"] != float64(131072) || status["state"] != "uploading" {
		t.Fatalf("status after rejected writes = %v", status)
	}
	_ = root
}

// A committed screenshot lands in a fresh directory under the attachment base
// and the reply keeps the path format phones already parse.
func TestUploadV2CommitPlacesImageInNewDirectory(t *testing.T) {
	root, _, _, client := uploadFixture(t)
	data := v2Pattern(200000)
	uuid := testUUID(705)
	beginV2(t, client, uuid, "op_cmtbegin0000000001", "shot.png", data, "image/png", "w0:p1")
	for i, off := range []int{0, 131072} {
		end := min(off+131072, len(data))
		if _, err := writeV2(t, client, uuid, "op_cmtwrite000000000"+string(rune('1'+i)), off, data[off:end], "w0:p1"); err != nil {
			t.Fatal(err)
		}
	}
	done, err := commitV2(t, client, uuid, "op_cmtcommit000000001", "w0:p1")
	if err != nil {
		t.Fatal(err)
	}
	path, _ := done["path"].(string)
	rel, _ := done["relative_path"].(string)
	base := uploadBaseOf(t, root)
	if path != filepath.Join(base, filepath.FromSlash(rel)) || filepath.Base(path) != "attachment.png" {
		t.Fatalf("path=%q rel=%q base=%q", path, rel, base)
	}
	dir := filepath.Dir(rel)
	if dir == "." || strings.Contains(dir, "/") {
		t.Fatalf("relative_path %q is not <dir>/attachment.png", rel)
	}
	if got := readPublishedV2(t, done); string(got) != string(data) {
		t.Fatal("published bytes differ")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("directory holds %d entries, want only the image", len(entries))
	}
}

func TestUploadV2CancelRemovesStagedFile(t *testing.T) {
	root, _, _, client := uploadFixture(t)
	data := v2Pattern(1000)
	uuid := testUUID(706)
	beginV2(t, client, uuid, "op_cncbegin0000000001", "a.png", data, "image/png", "w0:p1")
	if _, err := writeV2(t, client, uuid, "op_cncwrite0000000001", 0, data, "w0:p1"); err != nil {
		t.Fatal(err)
	}
	got, err := cancelV2(t, client, uuid, "op_cnccancel000000001", "w0:p1")
	if err != nil || got["state"] != "cancelled" {
		t.Fatalf("cancel = %v, %v", got, err)
	}
	if files := attachFiles(t, root); len(files) != 0 {
		t.Fatalf("files left after cancel: %v", files)
	}
	if _, err := writeV2(t, client, uuid, "op_cncwrite0000000002", 1000, data[:1], "w0:p1"); err == nil || err.Error() != "conflict" {
		t.Fatalf("write after cancel err=%v, want conflict", err)
	}
}

func TestUploadV1OpsAreUnknown(t *testing.T) {
	_, _, _, client := uploadFixture(t)
	for _, name := range []string{"Begin", "Write", "Status", "Commit", "Cancel"} {
		op := "WorkspaceUpload" + name
		if _, err := client.RPCTimeout(op, map[string]any{"pane_id": "w0:p1", "upload_id": testUUID(707)}, testUploadTimeout); err == nil || err.Error() != "unknown_op" {
			t.Fatalf("%s err=%v, want unknown_op", op, err)
		}
	}
}
