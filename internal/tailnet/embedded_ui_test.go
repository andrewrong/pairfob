package tailnet

import (
	"io/fs"
	"os"
	"testing"
)

type uiVerdict int

const (
	uiOK uiVerdict = iota
	uiSkip
	uiFail
)

// embeddedUIVerdict decides what a test needing the built PWA does.
func embeddedUIVerdict(present bool, requireEnv string) uiVerdict {
	switch {
	case present:
		return uiOK
	case requireEnv == "1":
		return uiFail
	default:
		return uiSkip
	}
}

// requireEmbeddedUI skips (or fails under PAIRFOB_REQUIRE_EMBEDDED_UI=1) when
// the PWA was not embedded by scripts/embed-pwa.sh.
func requireEmbeddedUI(t *testing.T) {
	t.Helper()
	_, err := fs.Stat(uiFiles, "ui/generated/index.html")
	switch embeddedUIVerdict(err == nil, os.Getenv("PAIRFOB_REQUIRE_EMBEDDED_UI")) {
	case uiFail:
		t.Fatal("embedded PWA missing and PAIRFOB_REQUIRE_EMBEDDED_UI=1; run scripts/embed-pwa.sh")
	case uiSkip:
		t.Skip("embedded PWA missing; run scripts/embed-pwa.sh to enable")
	}
}

// covers: A4
func TestEmbeddedUIVerdict(t *testing.T) {
	cases := []struct {
		name    string
		present bool
		env     string
		want    uiVerdict
	}{
		{"present", true, "", uiOK},
		{"present required", true, "1", uiOK},
		{"missing skips", false, "", uiSkip},
		{"missing with 0 skips", false, "0", uiSkip},
		{"missing required fails", false, "1", uiFail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := embeddedUIVerdict(c.present, c.env); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}
