package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

// attachFiles lists every file below the attachment base of root.
func attachFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	_ = filepath.WalkDir(uploadBaseOf(t, root), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	return files
}

// covers: A3
func TestUploadV2RejectsDisallowedMime(t *testing.T) {
	for _, mime := range []string{"text/plain", "application/pdf", "application/octet-stream", "image/gif", "image/svg+xml"} {
		t.Run(mime, func(t *testing.T) {
			root, _, _, client := uploadFixture(t)
			data := []byte("not a screenshot")
			_, err := client.RPCTimeout("WorkspaceUploadBeginV2", map[string]any{
				"pane_id": "w0:p1", "upload_id": testUUID(700), "operation_id": "op_rejectmime000000001",
				"name": "x", "size": len(data), "sha256": optsChecksum(data), "mime": mime,
			}, testUploadTimeout)
			if err == nil || err.Error() != "invalid_argument" {
				t.Fatalf("begin %s err=%v, want invalid_argument", mime, err)
			}
			if files := attachFiles(t, root); len(files) != 0 {
				t.Fatalf("files left behind: %v", files)
			}
		})
	}
}

// covers: A3
func TestUploadV2RejectsShaMismatch(t *testing.T) {
	root, _, _, client := uploadFixture(t)
	data := []byte("\x89PNG real bytes")
	uuid := testUUID(702)
	_, err := client.RPCTimeout("WorkspaceUploadBeginV2", map[string]any{
		"pane_id": "w0:p1", "upload_id": uuid, "operation_id": "op_rejectsha000000001",
		"name": "a.png", "size": len(data), "sha256": optsChecksum([]byte("other")), "mime": "image/png",
	}, testUploadTimeout)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeV2(t, client, uuid, "op_rejectsha000000002", 0, data, "w0:p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := commitV2(t, client, uuid, "op_rejectsha000000003", "w0:p1"); err == nil {
		t.Fatal("commit with wrong sha256 succeeded")
	}
	if files := attachFiles(t, root); len(files) != 0 {
		t.Fatalf("files left behind: %v", files)
	}
}
