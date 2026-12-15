package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mkUpload(t *testing.T, top, hash, id string) string {
	t.Helper()
	dir := filepath.Join(top, hash, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "attachment.png"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func setAge(t *testing.T, dir string, now time.Time, age time.Duration) {
	t.Helper()
	at := now.Add(-age)
	if err := os.Chtimes(dir, at, at); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestUploadRetentionRemovesOnlyExpired(t *testing.T) {
	// covers: A2
	top := t.TempDir()
	now := time.Now()
	old := mkUpload(t, top, "aaaaaaaaaaaaaaaa", "old")
	fresh := mkUpload(t, top, "aaaaaaaaaaaaaaaa", "fresh")
	busy := mkUpload(t, top, "bbbbbbbbbbbbbbbb", "busy")
	setAge(t, old, now, 25*time.Hour)
	setAge(t, fresh, now, 23*time.Hour)
	setAge(t, busy, now, 30*time.Hour)

	removed, failed := SweepUploads(top, now, 24*time.Hour, func(dir string) bool { return dir == busy })
	if removed != 1 || len(failed) != 0 {
		t.Fatalf("removed=%d failed=%v", removed, failed)
	}
	if exists(old) || !exists(fresh) || !exists(busy) {
		t.Fatalf("old=%v fresh=%v busy=%v", exists(old), exists(fresh), exists(busy))
	}
	if !exists(top) || !exists(filepath.Join(top, "aaaaaaaaaaaaaaaa")) {
		t.Fatal("upload dir or hash dir removed")
	}
}

func TestUploadRetentionStaysInside(t *testing.T) {
	// covers: A3
	top := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash := filepath.Join(top, "aaaaaaaaaaaaaaaa")
	if err := os.MkdirAll(hash, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(hash, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(top, "hashlink")); err != nil {
		t.Fatal(err)
	}
	SweepUploads(top, time.Now().Add(72*time.Hour), 24*time.Hour, func(string) bool { return false })
	if !exists(secret) {
		t.Fatal("file outside the upload dir was deleted")
	}
	if exists(filepath.Join(hash, "link")) {
		t.Fatal("expired symlink entry should be unlinked itself")
	}
}

func TestUploadRetentionMissingDir(t *testing.T) {
	removed, failed := SweepUploads(filepath.Join(t.TempDir(), "none"), time.Now(), time.Hour, func(string) bool { return false })
	if removed != 0 || len(failed) != 0 {
		t.Fatalf("removed=%d failed=%v", removed, failed)
	}
}
