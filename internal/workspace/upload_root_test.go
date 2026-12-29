package workspace

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// covers: A1
func TestUploadRootRejectsSymlink(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "uploads")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv(UploadDirEnv, link)

	st, err := BeginAttachment(t.TempDir(), "image/png", 1)
	if err == nil {
		st.Abort()
		t.Error("upload through a symlinked upload root was accepted")
	}
	if names := dirNames(t, target); len(names) != 0 {
		t.Fatalf("link target gained %v", names)
	}
}

// snapshot records every file below dir with its content.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// covers: A2
func TestUploadRejectsNestedSymlink(t *testing.T) {
	data := []byte("png bytes")

	// The group directory is replaced by a link, either out of the upload
	// root or to another directory inside it.
	for name, inside := range map[string]bool{"group dir leads outside": false, "group dir leads inside": true} {
		t.Run(name, func(t *testing.T) {
			top, pane := t.TempDir(), t.TempDir()
			t.Setenv(UploadDirEnv, top)
			base, err := AttachBase(pane)
			if err != nil {
				t.Fatal(err)
			}
			target := t.TempDir()
			link := target
			if inside {
				target, link = filepath.Join(top, "other"), "other"
				if err := os.Mkdir(target, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(link, base); err != nil {
				t.Fatal(err)
			}
			st, err := BeginAttachment(pane, "image/png", int64(len(data)))
			if err == nil {
				st.Abort()
				t.Error("upload through a symlinked group directory was accepted")
			}
			if names := dirNames(t, target); len(names) != 0 {
				t.Fatalf("link target gained %v", names)
			}
		})
	}

	// The single upload directory is replaced by a link between Begin and Commit.
	t.Run("upload dir", func(t *testing.T) {
		pane := t.TempDir()
		t.Setenv(UploadDirEnv, t.TempDir())
		st, err := BeginAttachment(pane, "image/png", int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Abort()
		if err := st.WriteAt(0, data); err != nil {
			t.Fatal(err)
		}
		base, err := AttachBase(pane)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(base, "other")
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, attachPartName), []byte("someone else"), 0o600); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(base, st.Dir())
		if err := os.Rename(dir, dir+"-moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("other", dir); err != nil {
			t.Fatal(err)
		}
		before := snapshot(t, target)
		if _, err := st.Commit(sumHex(data)); err == nil {
			t.Error("commit through a symlinked upload directory was accepted")
		}
		if after := snapshot(t, target); !maps.Equal(before, after) {
			t.Fatalf("link target changed: %v -> %v", before, after)
		}
	})
}

func uploadOnce(t *testing.T, top string) {
	t.Helper()
	t.Setenv(UploadDirEnv, top)
	pane, data := t.TempDir(), []byte("png bytes")
	st, err := BeginAttachment(pane, "image/png", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Abort()
	if err := st.WriteAt(0, data); err != nil {
		t.Fatal(err)
	}
	rel, err := st.Commit(sumHex(data))
	if err != nil {
		t.Fatal(err)
	}
	base, err := AttachBase(pane)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel))); err != nil || string(got) != string(data) {
		t.Fatalf("published file = %q, %v", got, err)
	}
}

func wantPrivate(t *testing.T, dir string) {
	t.Helper()
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("upload root = %v, %v; want a 0700 directory", info, err)
	}
}

func TestUploadRootCreatedPrivate(t *testing.T) {
	top := filepath.Join(t.TempDir(), "nested", "uploads")
	uploadOnce(t, top)
	wantPrivate(t, top)
}

// covers: A4
func TestUploadRootTightensMode(t *testing.T) {
	top := t.TempDir()
	if err := os.Chmod(top, 0o777); err != nil {
		t.Fatal(err)
	}
	uploadOnce(t, top)
	wantPrivate(t, top)
}

func TestUploadRootAllowsSymlinkParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "tmp")
	if err := os.Symlink(t.TempDir(), parent); err != nil {
		t.Fatal(err)
	}
	top := filepath.Join(parent, "uploads")
	uploadOnce(t, top)
	wantPrivate(t, top)
}

// covers: A7
func TestUploadRootRejectsForeignOwner(t *testing.T) {
	info, err := os.Lstat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := checkOwner(info, os.Getuid()); err != nil {
		t.Fatalf("own directory rejected: %v", err)
	}
	if err := checkOwner(info, os.Getuid()+1); err == nil {
		t.Fatal("directory of another user accepted")
	}
}
