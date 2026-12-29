package daemon

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const otherRecording = "someone else's recording"

// The three directory levels above a recording, as steps up from its path.
var recordingParents = map[string]int{"upload dir": 1, "group dir": 2, "upload root": 3}

// prepareSwap builds a tree holding a file of the same name at the same place
// as path below the directory levels above it, and returns that file and a
// function replacing that directory with a symlink to the tree. The function
// may run outside the test goroutine.
func prepareSwap(t *testing.T, path string, levels int) (other string, swap func()) {
	t.Helper()
	dir := path
	for range levels {
		dir = filepath.Dir(dir)
	}
	target := t.TempDir()
	below, err := filepath.Rel(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	other = filepath.Join(target, below)
	if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte(otherRecording), 0o600); err != nil {
		t.Fatal(err)
	}
	return other, func() {
		if err := os.Rename(dir, dir+"-moved"); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(target, dir); err != nil {
			t.Error(err)
		}
	}
}

func wantUntouched(t *testing.T, path string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != otherRecording {
		t.Fatalf("file in the link target = %q, %v; want it unchanged", got, err)
	}
}

// covers: A1
func TestTranscribeRejectsSymlinkedParent(t *testing.T) {
	for name, levels := range recordingParents {
		t.Run(name, func(t *testing.T) {
			transcribeEnv(t)
			fake := newFakeTypeless(t, "x", http.StatusOK)
			_, _, _, client := uploadFixture(t)
			uuid, committed := uploadAudio(t, client, 20, "audio/webm", []byte("audio"))
			path, _ := committed["path"].(string)
			other, swap := prepareSwap(t, path, levels)
			swap()

			if _, err := transcribeRPC(client, uuid); err == nil || err.Error() != "transcribe_failed" {
				t.Errorf("err=%v, want transcribe_failed", err)
			}
			if fake.count() != 0 {
				t.Errorf("typeless was called %d times", fake.count())
			}
			wantUntouched(t, other)
		})
	}
}

// covers: A2
func TestTranscribeCleanupIgnoresSwappedDir(t *testing.T) {
	for name, levels := range recordingParents {
		t.Run(name, func(t *testing.T) {
			transcribeEnv(t)
			fake := newFakeTypeless(t, "x", http.StatusOK)
			_, _, _, client := uploadFixture(t)
			uuid, committed := uploadAudio(t, client, 21, "audio/webm", []byte("audio"))
			path, _ := committed["path"].(string)
			other, swap := prepareSwap(t, path, levels)
			fake.during = swap

			if result, err := transcribeRPC(client, uuid); err != nil || result["text"] != "x" {
				t.Fatalf("result=%v err=%v", result, err)
			}
			wantUntouched(t, other)
		})
	}
}

func TestTranscribeRemovesOwnRecording(t *testing.T) {
	transcribeEnv(t)
	fake := newFakeTypeless(t, "hello", http.StatusOK)
	_, _, _, client := uploadFixture(t)
	uuid, committed := uploadAudio(t, client, 22, "audio/webm", []byte("audio"))
	path, _ := committed["path"].(string)

	if result, err := transcribeRPC(client, uuid); err != nil || result["text"] != "hello" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	if fake.count() != 1 || string(fake.call(0).file) != "audio" {
		t.Fatalf("typeless calls = %d", fake.count())
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("recording still present: %v", err)
	}
}
