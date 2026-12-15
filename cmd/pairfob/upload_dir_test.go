package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadDirMustBeAbsolute(t *testing.T) {
	// covers: A4
	t.Setenv("PAIRFOB_UPLOAD_DIR", "relative/dir")
	err := prepareUploadDir()
	if err == nil || !strings.Contains(err.Error(), "PAIRFOB_UPLOAD_DIR") {
		t.Fatalf("err = %v, want error naming PAIRFOB_UPLOAD_DIR", err)
	}
}

func TestUploadDirCreatedPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "uploads")
	t.Setenv("PAIRFOB_UPLOAD_DIR", dir)
	if err := prepareUploadDir(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("stat = %v, %v", info, err)
	}
}
