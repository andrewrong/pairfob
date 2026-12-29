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
	old := mkUpload(t, top, "aaaaaaaaaaaaaaaa", "00000000000000000000000000000001")
	fresh := mkUpload(t, top, "aaaaaaaaaaaaaaaa", "00000000000000000000000000000002")
	busy := mkUpload(t, top, "bbbbbbbbbbbbbbbb", "00000000000000000000000000000003")
	setAge(t, old, now, 25*time.Hour)
	setAge(t, fresh, now, 23*time.Hour)
	setAge(t, busy, now, 30*time.Hour)

	removed, failed, err := SweepUploads(top, now, 24*time.Hour, func(dir string) bool { return dir == busy })
	if err != nil || removed != 1 || len(failed) != 0 {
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
	if !exists(filepath.Join(hash, "link")) {
		t.Fatal("symlink entry was removed")
	}
}

func TestUploadRetentionMissingDir(t *testing.T) {
	removed, failed, err := SweepUploads(filepath.Join(t.TempDir(), "none"), time.Now(), time.Hour, func(string) bool { return false })
	if err != nil || removed != 0 || len(failed) != 0 {
		t.Fatalf("removed=%d failed=%v", removed, failed)
	}
}

// covers: A3
func TestSweepOnlyRemovesOwnUploadDirs(t *testing.T) {
	top, outside := t.TempDir(), t.TempDir()
	const group = "aaaaaaaaaaaaaaaa"
	const id = "0123456789abcdef0123456789abcdef"
	own := mkUpload(t, top, group, id)
	now := time.Now().Add(72 * time.Hour)

	kept := []string{
		mkUpload(t, top, group, "notes"),
		mkUpload(t, top, group, "FEDCBA9876543210FEDCBA9876543210"),
		mkUpload(t, top, "photos", id),
		mkUpload(t, top, "aaaaaaaaaaaaaaaaaaaa", id),
		mkUpload(t, outside, group, id),
	}
	file := filepath.Join(top, group, "11111111111111111111111111111111")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	groupLink := filepath.Join(top, "bbbbbbbbbbbbbbbb")
	idLink := filepath.Join(top, group, "22222222222222222222222222222222")
	insideLink := filepath.Join(top, "cccccccccccccccc")
	for link, target := range map[string]string{groupLink: filepath.Join(outside, group), idLink: outside, insideLink: "photos"} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}

	removed, failed, err := SweepUploads(top, now, 24*time.Hour, func(string) bool { return false })
	if err != nil || removed != 1 || len(failed) != 0 {
		t.Fatalf("removed=%d failed=%v err=%v", removed, failed, err)
	}
	if exists(own) {
		t.Fatal("expired upload survived")
	}
	for _, p := range append(kept, file, groupLink, idLink, insideLink) {
		if !exists(p) {
			t.Errorf("%s was deleted", p)
		}
	}
}

// covers: A3
func TestSweepRejectsSymlinkRoot(t *testing.T) {
	target := t.TempDir()
	upload := mkUpload(t, target, "aaaaaaaaaaaaaaaa", "0123456789abcdef0123456789abcdef")
	link := filepath.Join(t.TempDir(), "uploads")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	removed, _, err := SweepUploads(link, time.Now().Add(72*time.Hour), 24*time.Hour, func(string) bool { return false })
	if err == nil || removed != 0 || !exists(upload) {
		t.Fatalf("removed=%d err=%v upload kept=%v", removed, err, exists(upload))
	}
}
