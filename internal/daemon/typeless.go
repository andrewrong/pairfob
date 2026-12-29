package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	defaultTranscribeURL = "http://127.0.0.1:28113"
	transcribePath       = "/v1/audio/transcriptions"
	transcribeKeyName    = "TYPELESS_RS_API_KEY"
	transcribeTimeout    = 130 * time.Second
	transcribeMaxBody    = 1 << 20
)

var (
	errTranscribeBusy        = errors.New("transcription engine busy")
	errTranscribeUnavailable = errors.New("transcription endpoint unavailable")
	errTranscribeFailed      = errors.New("transcription failed")
)

// transcribeEndpoint returns the configured base URL, or "" when the feature
// is switched off (PAIRFOB_TRANSCRIBE_URL=off).
func transcribeEndpoint() string {
	v := strings.TrimSpace(os.Getenv("PAIRFOB_TRANSCRIBE_URL"))
	if strings.EqualFold(v, "off") {
		return ""
	}
	if v == "" {
		return defaultTranscribeURL
	}
	return strings.TrimRight(v, "/")
}

// transcribeAPIKey reads TYPELESS_RS_API_KEY from $KEEPER_SECRETS/pairfob.env
// and falls back to the environment variable when that file does not exist.
func transcribeAPIKey() string {
	if dir := os.Getenv("KEEPER_SECRETS"); dir != "" {
		data, err := os.ReadFile(filepath.Join(dir, "pairfob.env"))
		if err == nil {
			return envFileValue(string(data), transcribeKeyName)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return ""
		}
	}
	return strings.TrimSpace(os.Getenv(transcribeKeyName))
}

func envFileValue(content, name string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != name {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		return value
	}
	return ""
}

// transcribeFile posts the recording to the typeless endpoint and returns its
// text. Errors never include the API key.
// requestID goes out as X-Request-Id; status is the last HTTP status seen (0
// when no response arrived).
func transcribeFile(ctx context.Context, base, key string, dir *os.Root, name, requestID, traceparent string, sleep func(time.Duration)) (text string, status int, err error) {
	body, contentType, err := transcribeForm(dir, name)
	if err != nil {
		return "", 0, fmt.Errorf("%w: read recording", errTranscribeFailed)
	}
	// Wait before each retry after a 503 (engine busy); about 23s in total.
	backoff := [...]time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second}
	client := &http.Client{Timeout: transcribeTimeout}
	for attempt := 0; ; attempt++ {
		text, status, busy, err := transcribeOnce(ctx, client, base+transcribePath, key, requestID, traceparent, contentType, body)
		if !busy {
			return text, status, err
		}
		if attempt >= len(backoff) {
			return "", status, errTranscribeBusy
		}
		sleep(backoff[attempt])
	}
}

// openRecording opens name in dir only if it is itself a regular file: a
// symlink is not followed, and a FIFO does not block the open.
func openRecording(dir *os.Root, name string) (*os.File, error) {
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("recording is not a regular file")
	}
	file, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err == nil && !os.SameFile(info, opened) {
		err = fmt.Errorf("recording changed while it was opened")
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func transcribeForm(dir *os.Root, name string) ([]byte, string, error) {
	file, err := openRecording(dir, name)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		return nil, "", err
	}
	if _, err := io.Copy(part, file); err != nil {
		return nil, "", err
	}
	_ = w.WriteField("model", "default")
	_ = w.WriteField("language", "auto")
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

func transcribeOnce(ctx context.Context, client *http.Client, url, key, requestID, traceparent, contentType string, body []byte) (text string, status int, busy bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", 0, false, errTranscribeUnavailable
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Request-Id", requestID)
	if traceparent != "" {
		req.Header.Set("traceparent", traceparent)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, false, errTranscribeUnavailable
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, transcribeMaxBody))
	if resp.StatusCode == http.StatusServiceUnavailable {
		return "", resp.StatusCode, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode, false, fmt.Errorf("%w: endpoint status %d", errTranscribeFailed, resp.StatusCode)
	}
	var out struct {
		Text *string `json:"text"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Text == nil {
		return "", resp.StatusCode, false, fmt.Errorf("%w: malformed response", errTranscribeFailed)
	}
	return *out.Text, resp.StatusCode, false, nil
}
