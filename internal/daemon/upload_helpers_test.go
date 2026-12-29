package daemon

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pairfob/internal/phone"
	"pairfob/internal/runtime"
	"pairfob/internal/workspace"
)

const testUploadTimeout = 15 * time.Second

func uploadFixture(t *testing.T) (string, *runtime.Fake, *Engine, *phone.Client) {
	t.Helper()
	// A directory of its own, whatever PAIRFOB_UPLOAD_DIR says outside. It is
	// one level down so that a test can swap it without touching t's own.
	t.Setenv(workspace.UploadDirEnv, filepath.Join(t.TempDir(), "uploads"))
	root, fake := workspaceRPCFixture(t)
	engine, client := runtimeRPCClient(t, fake)
	return root, fake, engine, client
}

func testUUID(n int) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
}

func optsChecksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// uploadBaseOf returns the attachment base of a pane root.
func uploadBaseOf(t *testing.T, root string) string {
	t.Helper()
	base, err := workspace.AttachBase(root)
	if err != nil {
		t.Fatalf("attach base: %v", err)
	}
	return base
}

func v2Pattern(n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(i*131 + 17)
	}
	return out
}

func beginV2(t *testing.T, client *phone.Client, uuid, op, name string, data []byte, mime, pane string) map[string]any {
	t.Helper()
	raw, err := client.RPCTimeout("WorkspaceUploadBeginV2", map[string]any{
		"pane_id": pane, "upload_id": uuid, "operation_id": op,
		"name": name, "size": len(data), "sha256": optsChecksum(data), "mime": mime,
	}, testUploadTimeout)
	if err != nil {
		t.Fatalf("begin v2 err=%v", err)
	}
	return decodeResult(t, raw)
}

func writeV2(t *testing.T, client *phone.Client, uuid, op string, offset int, data []byte, pane string) (map[string]any, error) {
	t.Helper()
	raw, err := client.RPCTimeout("WorkspaceUploadWriteV2", map[string]any{
		"pane_id": pane, "upload_id": uuid, "operation_id": op,
		"offset": offset, "data_b64": base64.StdEncoding.EncodeToString(data),
	}, testUploadTimeout)
	if err != nil {
		return nil, err
	}
	return decodeResult(t, raw), nil
}

func statusV2(t *testing.T, client *phone.Client, uuid, pane string) (map[string]any, error) {
	t.Helper()
	raw, err := client.RPCTimeout("WorkspaceUploadStatusV2", map[string]any{
		"pane_id": pane, "upload_id": uuid,
	}, testUploadTimeout)
	if err != nil {
		return nil, err
	}
	return decodeResult(t, raw), nil
}

func commitV2(t *testing.T, client *phone.Client, uuid, op, pane string) (map[string]any, error) {
	t.Helper()
	raw, err := client.RPCTimeout("WorkspaceUploadCommitV2", map[string]any{
		"pane_id": pane, "upload_id": uuid, "operation_id": op,
	}, testUploadTimeout)
	if err != nil {
		return nil, err
	}
	return decodeResult(t, raw), nil
}

func cancelV2(t *testing.T, client *phone.Client, uuid, op, pane string) (map[string]any, error) {
	t.Helper()
	raw, err := client.RPCTimeout("WorkspaceUploadCancelV2", map[string]any{
		"pane_id": pane, "upload_id": uuid, "operation_id": op,
	}, testUploadTimeout)
	if err != nil {
		return nil, err
	}
	return decodeResult(t, raw), nil
}

// readPublishedV2 reads the committed file from its absolute path so the
// test asserts the exact published bytes.
func readPublishedV2(t *testing.T, committed map[string]any) []byte {
	t.Helper()
	path, _ := committed["path"].(string)
	if path == "" {
		t.Fatalf("committed result missing path: %v", committed)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read published v2 file: %v", err)
	}
	return data
}
