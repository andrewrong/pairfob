package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openFailure(t *testing.T, ctx context.Context, binary string) *TerminalOpenError {
	t.Helper()
	herdr := NewHerdr("/unused.sock")
	herdr.TerminalBinary = binary
	_, err := herdr.OpenTerminal(ctx, TerminalOpen{PaneID: "w0:p1", Cols: 80, Rows: 24})
	var failure *TerminalOpenError
	if !errors.As(err, &failure) {
		t.Fatalf("error = %v (%T), want *TerminalOpenError", err, err)
	}
	return failure
}

// covers: A1
func TestHerdrTerminalOpenServerConnection(t *testing.T) {
	sample, err := filepath.Abs("testdata/herdr-control-stderr.fake.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"lost connection": "cat '" + sample + "' >&2\nexit 1\n",
		// Stdout ends well before the reason is written and the process exits.
		"late stderr":    "exec 1>&-\nsleep 0.1\ncat '" + sample + "' >&2\nexit 1\n",
		"socket refused": "echo 'herdr: failed to connect to socket: Connection refused' >&2\nexit 1\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			got := openFailure(t, context.Background(), writeTerminalFixture(t, body))
			if got.Stage != StageFirstFrame || got.Reason != ReasonServerConnection || !got.Exited || got.ExitCode != 1 {
				t.Fatalf("failure = stage %s reason %s exit %d/%v", got.Stage, got.Reason, got.ExitCode, got.Exited)
			}
			if fault, ok := AsFault(got); !ok || fault.Code != CodeOffline {
				t.Fatalf("fault = %+v", fault)
			}
		})
	}
}

// covers: A1
func TestHerdrTerminalOpenExitReason(t *testing.T) {
	notExecutable := filepath.Join(t.TempDir(), "herdr")
	if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := func(body string) string { return writeTerminalFixture(t, body) }
	cases := []struct {
		name   string
		binary string
		stage  TerminalOpenStage
		reason TerminalOpenReason
		exit   int // -1: no exit code
	}{
		{"silent exit", script("exit 3\n"), StageFirstFrame, ReasonExited, 3},
		{"unknown stderr", script("echo 'something odd' >&2\nexit 2\n"), StageFirstFrame, ReasonExited, 2},
		{"pane missing", script("echo 'herdr: pane not found' >&2\nexit 1\n"), StageFirstFrame, ReasonPaneMissing, 1},
		{"already attached", script("echo 'herdr: terminal already attached' >&2\nexit 1\n"), StageFirstFrame, ReasonAlreadyAttached, 1},
		{"closed record", script(`echo '{"type":"terminal.closed","reason":"gone"}'` + "\nexit 4\n"), StageFirstFrame, ReasonClosedRecord, 4},
		{"bad record", script("echo 'not json'\nexit 0\n"), StageFirstFrame, ReasonBadRecord, 0},
		{"still running", script("echo 'not json'\nexec sleep 30\n"), StageFirstFrame, ReasonBadRecord, -1},
		{"missing", filepath.Join(t.TempDir(), "absent"), StageSpawn, ReasonBinaryMissing, -1},
		{"not executable", notExecutable, StageSpawn, ReasonNotExecutable, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			got := openFailure(t, ctx, tc.binary)
			exit := -1
			if got.Exited {
				exit = got.ExitCode
			}
			if got.Stage != tc.stage || got.Reason != tc.reason || exit != tc.exit {
				t.Fatalf("failure = stage %s reason %s exit %d", got.Stage, got.Reason, exit)
			}
		})
	}
}

// covers: A2
func TestHerdrTerminalOpenTimeoutReason(t *testing.T) {
	binary := writeTerminalFixture(t, "echo 'herdr: lost connection to server' >&2\nexec sleep 30\n")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	got := openFailure(t, ctx, binary)
	if got.Stage != StageFirstFrame || got.Reason != ReasonTimeout || got.Exited {
		t.Fatalf("failure = stage %s reason %s exit %d/%v", got.Stage, got.Reason, got.ExitCode, got.Exited)
	}
	if fault, ok := AsFault(got); !ok || fault.Code != CodeTimeout || !errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("fault = %+v", fault)
	}
}
