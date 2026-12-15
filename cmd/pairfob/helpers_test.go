package main

import (
	"net/http"
	"os"
)

// releaseFixture serves a VERSION/SHA256SUMS/artifact layout for install tests.
func releaseFixture(name, version string, payload []byte) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/VERSION", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(version + "\n")) })
	mux.HandleFunc("/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(sha256Hex(payload) + "  " + name + "\n"))
	})
	mux.HandleFunc("/"+name, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(payload) })
	return mux
}

// writeExecutable atomically replaces dest with an executable holding payload.
func writeExecutable(dest string, payload []byte) error {
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	return os.Chmod(dest, 0o755)
}
