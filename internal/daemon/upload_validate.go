package daemon

import (
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"pairfob/internal/workspace"
)

const (
	// uploadMaxNameUnits bounds the display name in UTF-16 code units, the
	// unit the PWA parser measures.
	uploadMaxNameUnits = 255
	uploadMaxMIMEUnits = 128
)

var (
	// uploadIDPattern matches a client-generated lowercase UUID.
	uploadIDPattern     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	uploadSHA256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	uploadMIMEPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]{0,63}/[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]{0,63}$`)
)

func utf16Units(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}

// validDisplayName bounds the client-supplied file name. It is display data
// only and never becomes a path component.
func validDisplayName(v string) bool {
	if v == "" || !utf8.ValidString(v) {
		return false
	}
	if strings.IndexFunc(v, func(r rune) bool { return r <= 0x1f || r == 0x7f }) >= 0 {
		return false
	}
	return utf16Units(v) <= uploadMaxNameUnits
}

// validMime accepts only the image and recording types the store can name.
func validMime(v string) bool {
	if v == "" || !utf8.ValidString(v) || utf16Units(v) > uploadMaxMIMEUnits || !uploadMIMEPattern.MatchString(v) {
		return false
	}
	_, ok := workspace.AttachmentFilename(v)
	return ok
}

// decodeUploadData decodes canonical standard base64 bounded to one chunk.
func decodeUploadData(s string) ([]byte, error) {
	if strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return nil, errors.New("whitespace in base64")
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(data) > workspace.AttachChunkBytes {
		return nil, errors.New("chunk too large")
	}
	return data, nil
}
