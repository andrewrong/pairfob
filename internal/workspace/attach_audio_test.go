package workspace

import "testing"

// covers: A5
func TestAttachmentFilenameAudio(t *testing.T) {
	cases := map[string]string{
		"audio/mp4":   "attachment.m4a",
		"audio/x-m4a": "attachment.m4a",
		"audio/webm":  "attachment.webm",
		"audio/ogg":   "attachment.ogg",
		"audio/mpeg":  "attachment.mp3",
		"audio/wav":   "attachment.wav",
		"AUDIO/WEBM":  "attachment.webm",
	}
	for mime, want := range cases {
		t.Run(mime, func(t *testing.T) {
			if got := AttachmentFilename(mime); got != want {
				t.Fatalf("AttachmentFilename(%q) = %q, want %q", mime, got, want)
			}
		})
	}
}
