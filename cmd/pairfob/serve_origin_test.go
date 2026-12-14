package main

import (
	"errors"
	"strings"
	"testing"

	"pairfob/internal/pairingqr"
)

var tsDirect = "http://" + strings.Join([]string{"100", "64", "1", "2"}, ".") + ":18474"

func TestLoopbackListenerRequiresOrigin(t *testing.T) {
	// covers: A3
	endpoint := func() (string, error) { return tsDirect, nil }
	_, _, err := resolveOrigin("", "127.0.0.1:18474", endpoint)
	if err == nil || !strings.Contains(err.Error(), "PAIRFOB_ORIGIN") {
		t.Fatalf("err = %v, want error naming PAIRFOB_ORIGIN", err)
	}
	origin, listen, err := resolveOrigin("https://box.example.ts.net", "127.0.0.1:18474", endpoint)
	if err != nil || origin != "https://box.example.ts.net" || listen != "127.0.0.1:18474" {
		t.Fatalf("serve config = %q %q %v", origin, listen, err)
	}
	origin, listen, err = resolveOrigin("", "", endpoint)
	if err != nil || origin != tsDirect || listen != origin {
		t.Fatalf("direct config = %q %q %v", origin, listen, err)
	}
	if _, _, err := resolveOrigin("", "", func() (string, error) { return "", errors.New("no tailscale") }); err == nil {
		t.Fatal("endpoint error swallowed")
	}
}

func TestPairingLinkUsesServeOrigin(t *testing.T) {
	// covers: A4
	offer, err := pairingqr.NewTailnetOffer("https://box.example.ts.net", "d_0123456789abcdef0123", strings.Repeat("a", 32), "ABCD2345", strings.Repeat("b", 32), "fp")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(offer.URL, "https://box.example.ts.net/pair#") {
		t.Fatalf("pairing link = %q", offer.URL)
	}
}
