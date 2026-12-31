package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// covers: A1
func TestHerdrTerminalDropsEmptySocketVariable(t *testing.T) {
	sample, err := filepath.Abs(filepath.Join("testdata", "herdr-empty-socket-stderr.fake.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"HERDR_SOCKET_PATH", "HERDR_CLIENT_SOCKET_PATH", "XDG_CONFIG_HOME"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "")
			// Like Herdr, the fixture fails when the variable is present but empty.
			herdr := NewHerdr("/unused.sock")
			herdr.TerminalBinary = writeTerminalFixture(t, `
if [ "${`+key+`+set}" = set ] && [ -z "$`+key+`" ]; then
  cat '`+sample+`' >&2
  exit 1
fi
printf '%s\n' '{"type":"terminal.frame","seq":1,"encoding":"ansi","width":80,"height":24,"full":true,"bytes":"b2s="}'
while IFS= read -r line; do
  case "$line" in *terminal.release*) exit 0 ;; esac
done
`)
			controller, err := herdr.OpenTerminal(context.Background(), TerminalOpen{PaneID: "w0:p1", Cols: 80, Rows: 24})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = controller.Close() })
			if first := <-controller.Events(); first.Frame == nil || string(first.Frame.Data) != "ok" {
				t.Fatalf("first event = %+v", first)
			}
		})
	}
}

func TestHerdrTerminalKeepsSetSocketVariable(t *testing.T) {
	want := map[string]string{
		"HERDR_SOCKET_PATH":        "/tmp/pairfob-test/api.sock",
		"HERDR_CLIENT_SOCKET_PATH": "/tmp/pairfob-test/client = custom.sock",
		"XDG_CONFIG_HOME":          "/tmp/pairfob-test/config",
	}
	for key, value := range want {
		t.Setenv(key, value)
	}
	logPath := filepath.Join(t.TempDir(), "environment.log")
	t.Setenv("PAIRFOB_TERMINAL_TEST_LOG", logPath)
	herdr := NewHerdr("/unused.sock")
	herdr.TerminalBinary = writeTerminalFixture(t, `
printf '%s\n%s\n%s\n' "$HERDR_SOCKET_PATH" "$HERDR_CLIENT_SOCKET_PATH" "$XDG_CONFIG_HOME" > "$PAIRFOB_TERMINAL_TEST_LOG"
printf '%s\n' '{"type":"terminal.frame","seq":1,"encoding":"ansi","width":80,"height":24,"full":true,"bytes":"b2s="}'
while IFS= read -r line; do
  case "$line" in *terminal.release*) exit 0 ;; esac
done
`)
	controller, err := herdr.OpenTerminal(context.Background(), TerminalOpen{PaneID: "w0:p1", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	got, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	expected := want["HERDR_SOCKET_PATH"] + "\n" + want["HERDR_CLIENT_SOCKET_PATH"] + "\n" + want["XDG_CONFIG_HOME"] + "\n"
	if string(got) != expected {
		t.Fatalf("child environment = %q want %q", got, expected)
	}
}

// covers: A3
func TestHerdrBootstrapDropsEmptySocketVariable(t *testing.T) {
	keys := []string{"HERDR_SOCKET_PATH", "HERDR_CLIENT_SOCKET_PATH", "XDG_CONFIG_HOME"}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, "environment.log")
	t.Setenv("HERDR_BOOTSTRAP_TEST_LOG", logPath)
	binary := writeTerminalFixture(t, `
printf '%s\n' "${HERDR_SOCKET_PATH-unset}" "${HERDR_CLIENT_SOCKET_PATH-unset}" "${XDG_CONFIG_HOME-unset}" > "$HERDR_BOOTSTRAP_TEST_LOG"
`)

	// The detached launcher is called directly: on Linux the persistent one
	// would ask the real systemd first.
	exited, err := launchDetachedHerdrServer(binary, dir)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("detached launcher was not reaped")
	}
	got, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "unset\nunset\nunset\n" {
		t.Fatalf("server environment for %v = %q", keys, got)
	}
}
