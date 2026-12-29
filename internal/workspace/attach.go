// Screenshot and voice-recording storage. An upload is staged as a hidden
// part file inside a fresh `<uuid>/` directory under the attachment base
// (`os.TempDir()/pairfob-attachments/<16 hex of sha256(canonical root)>`) and
// renamed to its controlled name once size and SHA-256 are verified. All file
// operations go through an os.Root on the base, so no name can escape it. The
// client-supplied file name never becomes a path component.
package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	// AttachChunkBytes is the largest decoded chunk accepted per write.
	AttachChunkBytes   = 131072
	AttachMaxFileBytes = 20 << 20 // 20 MiB per file

	attachTempDirName = "pairfob-attachments"
	attachPartName    = ".part"
)

var (
	// ErrAttachType is returned for a MIME type that is not an image or recording.
	ErrAttachType = errors.New("attachment type is not allowed")
	// ErrChecksum is returned when the received bytes do not match the declared SHA-256.
	ErrChecksum = errors.New("attachment sha256 does not match")
)

// attachExt maps the accepted MIME types to a controlled extension: images
// for screenshots and the audio containers the voice recorder produces.
var attachExt = map[string]string{
	"image/jpeg":  ".jpg",
	"image/png":   ".png",
	"image/webp":  ".webp",
	"audio/mp4":   ".m4a",
	"audio/x-m4a": ".m4a",
	"audio/webm":  ".webm",
	"audio/ogg":   ".ogg",
	"audio/mpeg":  ".mp3",
	"audio/wav":   ".wav",
}

// AttachmentFilename returns the controlled data basename for a MIME type and
// false when the type is not accepted.
func AttachmentFilename(mime string) (string, bool) {
	ext, ok := attachExt[strings.ToLower(strings.TrimSpace(mime))]
	if !ok {
		return "", false
	}
	return "attachment" + ext, true
}

// AttachBase returns the absolute attachment base directory for a pane root.
// Panes sharing one canonical root share one base. Pure path computation.
func AttachBase(root string) (string, error) {
	canon, err := canonicalRoot(root)
	if err != nil {
		return "", err
	}
	top, err := UploadDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(canon))
	return filepath.Join(top, hex.EncodeToString(sum[:])[:16]), nil
}

// UploadDirEnv names the variable that relocates the upload directory.
const UploadDirEnv = "PAIRFOB_UPLOAD_DIR"

// DefaultUploadDir is the upload directory when UploadDirEnv is unset.
func DefaultUploadDir() string {
	return filepath.Join(os.TempDir(), attachTempDirName)
}

// UploadDir returns the directory holding all uploads: $PAIRFOB_UPLOAD_DIR
// (which must be absolute) or the default under os.TempDir().
func UploadDir() (string, error) {
	dir := os.Getenv(UploadDirEnv)
	if dir == "" {
		return DefaultUploadDir(), nil
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%s must be an absolute path, got %q", UploadDirEnv, dir)
	}
	return filepath.Clean(dir), nil
}

// AttachStage is one in-progress upload. Writes must arrive in order.
type AttachStage struct {
	mu    sync.Mutex
	root  *os.Root // the attachment base
	base  string
	info  fs.FileInfo // the upload directory as it was created
	dir   string
	name  string
	file  *os.File
	hash  hash.Hash
	size  int64
	wrote int64
	done  bool
}

// BeginAttachment creates the staging directory for a file of the given size
// under the attachment base of root.
func BeginAttachment(root, mime string, size int64) (*AttachStage, error) {
	name, ok := AttachmentFilename(mime)
	if !ok {
		return nil, ErrAttachType
	}
	if size < 0 || size > AttachMaxFileBytes {
		return nil, ErrTooLarge
	}
	base, err := AttachBase(root)
	if err != nil {
		return nil, err
	}
	top, err := OpenUploadRoot(filepath.Dir(base), true)
	if err != nil {
		return nil, err
	}
	defer top.Close()
	hashName := filepath.Base(base)
	if err := top.Mkdir(hashName, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("create attachment base: %w", err)
	}
	rt, err := openSubDir(top, hashName)
	if err != nil {
		return nil, err
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		_ = rt.Close()
		return nil, fmt.Errorf("allocate attachment id: %w", err)
	}
	dir := hex.EncodeToString(raw[:])
	if err := rt.Mkdir(dir, 0o700); err != nil {
		_ = rt.Close()
		return nil, fmt.Errorf("create attachment directory: %w", err)
	}
	file, info, err := createPart(rt, dir)
	if err != nil {
		_ = rt.RemoveAll(dir)
		_ = rt.Close()
		return nil, err
	}
	return &AttachStage{root: rt, base: base, info: info, dir: dir, name: name, file: file, hash: sha256.New(), size: size}, nil
}

// createPart creates the part file in the upload directory dir and returns
// it with the identity of that directory.
func createPart(group *os.Root, dir string) (*os.File, fs.FileInfo, error) {
	rt, err := openSubDir(group, dir)
	if err != nil {
		return nil, nil, err
	}
	defer rt.Close()
	info, err := rt.Stat(".")
	if err != nil {
		return nil, nil, fmt.Errorf("stat attachment directory: %w", err)
	}
	file, err := rt.OpenFile(attachPartName, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("create attachment file: %w", err)
	}
	return file, info, nil
}

// Wrote reports the bytes received so far.
func (st *AttachStage) Wrote() int64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.wrote
}

// WriteAt appends data. offset must equal the bytes already received, so a
// replayed or skipped chunk fails with ErrConflict and writes nothing.
func (st *AttachStage) WriteAt(offset int64, data []byte) error {
	if len(data) > AttachChunkBytes {
		return ErrTooLarge
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.done {
		return ErrConflict
	}
	if offset != st.wrote {
		return ErrConflict
	}
	if st.wrote+int64(len(data)) > st.size {
		return ErrInvalidRange
	}
	if _, err := st.file.WriteAt(data, offset); err != nil {
		return fmt.Errorf("write attachment: %w", err)
	}
	st.hash.Write(data)
	st.wrote += int64(len(data))
	return nil
}

// Commit verifies size and SHA-256 and renames the part file to its final
// name. It returns the slash-relative path below the attachment base. A
// checksum mismatch removes the staged file.
func (st *AttachStage) Commit(sha256hex string) (string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.done {
		return "", ErrConflict
	}
	if st.wrote != st.size {
		return "", ErrConflict
	}
	if hex.EncodeToString(st.hash.Sum(nil)) != sha256hex {
		st.discardLocked()
		return "", ErrChecksum
	}
	if err := st.file.Close(); err != nil {
		st.discardLocked()
		return "", fmt.Errorf("close attachment: %w", err)
	}
	if err := st.publishLocked(); err != nil {
		st.discardLocked()
		return "", err
	}
	st.done = true
	_ = st.root.Close()
	return st.dir + "/" + st.name, nil
}

// publishLocked renames the part file, after checking that the path a reader
// will follow still leads through real directories to the one written.
func (st *AttachStage) publishLocked() error {
	rt, err := openUploadDir(st.base, st.dir)
	if err != nil {
		return err
	}
	defer rt.Close()
	if err := sameDir(rt, st.info); err != nil {
		return err
	}
	if err := rt.Rename(attachPartName, st.name); err != nil {
		return fmt.Errorf("publish attachment: %w", err)
	}
	return nil
}

// Abort removes everything the stage created. Safe after Commit (a no-op).
func (st *AttachStage) Abort() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.discardLocked()
}

func (st *AttachStage) discardLocked() {
	if st.done {
		return
	}
	st.done = true
	_ = st.file.Close()
	_ = st.root.RemoveAll(st.dir)
	_ = st.root.Close()
}

// Dir returns the staging directory name (the `<uuid>` component) of the upload.
func (st *AttachStage) Dir() string { return st.dir }
