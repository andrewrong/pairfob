package runtime

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxHerdrTerminalFrameBytes = 4 << 20

// A child that fails before its first frame gets this long to exit, so its exit
// status and complete stderr can be read. Together they stay within 500ms.
const (
	herdrTerminalExitWait = 400 * time.Millisecond
	herdrTerminalIOWait   = 100 * time.Millisecond
)

type herdrTerminal struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	events    chan TerminalEvent
	done      chan struct{}
	closeOnce sync.Once
	writeMu   sync.Mutex
}

// herdrFirst is the child's answer to an open: a frame, or why there is none.
type herdrFirst struct {
	event   TerminalEvent
	failure *TerminalOpenError // set without Err when there is no frame
}

type herdrTerminalRecord struct {
	Type     string `json:"type"`
	Sequence uint64 `json:"seq"`
	Encoding string `json:"encoding"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Full     bool   `json:"full"`
	Bytes    string `json:"bytes"`
	Reason   string `json:"reason"`
}

func (h *Herdr) OpenTerminal(ctx context.Context, open TerminalOpen) (TerminalController, error) {
	if !validResourceID.MatchString(open.PaneID) || !ValidTerminalSize(open.Cols, open.Rows) {
		return nil, invalidFault("terminal.open", "invalid terminal target or size")
	}
	binary, err := h.resolveBinary()
	if err != nil {
		return nil, spawnFailure(err, err)
	}
	args := make([]string, 0, 12)
	if open.Session.Name != "" {
		if !validSessionName.MatchString(open.Session.Name) {
			return nil, invalidFault("terminal.open", "invalid session name")
		}
		args = append(args, "--session", open.Session.Name)
	}
	args = append(args, "terminal", "session", "control", open.PaneID)
	if open.Takeover {
		args = append(args, "--takeover")
	}
	args = append(args, "--cols", strconv.Itoa(open.Cols), "--rows", strconv.Itoa(open.Rows))

	cmd := exec.Command(binary, args...)
	cmd.Env = herdrEnvironment()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, spawnFailure(terminalOpenFault(err.Error(), err), err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, spawnFailure(terminalOpenFault(err.Error(), err), err)
	}
	stderr := &boundedText{remaining: 4096}
	cmd.Stderr = stderr
	cmd.WaitDelay = herdrTerminalIOWait
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, spawnFailure(terminalOpenFault(err.Error(), err), err)
	}
	if open.Started != nil {
		open.Started()
	}
	controller := &herdrTerminal{
		cmd: cmd, stdin: stdin, events: make(chan TerminalEvent, 16), done: make(chan struct{}),
	}
	first := make(chan herdrFirst, 1)
	go controller.read(stdout, first, stderr)

	select {
	case answer := <-first:
		if answer.failure == nil {
			controller.events <- answer.event
			return controller, nil
		}
		_ = controller.Close()
		reason := "terminal bridge closed before its first frame"
		closed := answer.event.Closed
		if closed.Reason != "" {
			reason = closed.Reason
		}
		answer.failure.Err = terminalOpenFault(reason, closed.Err)
		return nil, answer.failure
	case <-ctx.Done():
		_ = controller.Close()
		return nil, &TerminalOpenError{Stage: StageFirstFrame, Reason: ReasonTimeout, Err: &Fault{Code: CodeTimeout, Operation: "terminal.open", Outcome: OutcomeNotApplied, Retry: RetryUserOnly, SafeMessage: "terminal bridge did not become ready", Cause: ctx.Err()}}
	}
}

func (t *herdrTerminal) Events() <-chan TerminalEvent { return t.events }

func (t *herdrTerminal) Input(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	return t.command("terminal.input", map[string]any{"type": "terminal.input", "bytes": base64.StdEncoding.EncodeToString(data)})
}

func (t *herdrTerminal) Resize(size TerminalResize) error {
	if !ValidTerminalSize(size.Cols, size.Rows) || size.CellWidthPX < 0 || size.CellHeightPX < 0 || size.CellWidthPX > 4096 || size.CellHeightPX > 4096 {
		return invalidFault("terminal.resize", "invalid terminal size")
	}
	return t.command("terminal.resize", map[string]any{
		"type": "terminal.resize", "cols": size.Cols, "rows": size.Rows,
		"cell_width_px": size.CellWidthPX, "cell_height_px": size.CellHeightPX,
	})
}

func (t *herdrTerminal) Scroll(scroll TerminalScroll) error {
	if (scroll.Direction != "up" && scroll.Direction != "down") || scroll.Lines < 1 || scroll.Lines > 160 ||
		(scroll.Source != "wheel" && scroll.Source != "page_key") || scroll.Modifiers < 0 || scroll.Modifiers > 255 {
		return invalidFault("terminal.scroll", "invalid terminal scroll")
	}
	command := map[string]any{
		"type": "terminal.scroll", "direction": scroll.Direction, "lines": scroll.Lines,
		"source": scroll.Source, "modifiers": scroll.Modifiers,
	}
	if scroll.Column != nil {
		command["column"] = *scroll.Column
	}
	if scroll.Row != nil {
		command["row"] = *scroll.Row
	}
	return t.command("terminal.scroll", command)
}

func (t *herdrTerminal) command(operation string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	select {
	case <-t.done:
		return terminalCommandFault(operation, errors.New("terminal bridge is closed"))
	default:
	}
	_, err = t.stdin.Write(append(raw, '\n'))
	if err != nil {
		return terminalCommandFault(operation, err)
	}
	return nil
}

func (t *herdrTerminal) Close() error {
	var closeErr error
	t.closeOnce.Do(func() {
		_ = t.command("terminal.close", map[string]any{"type": "terminal.release"})
		closeErr = t.stdin.Close()
		select {
		case <-t.done:
		case <-time.After(500 * time.Millisecond):
		}
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Kill()
		}
	})
	return closeErr
}

func (t *herdrTerminal) read(stdout io.Reader, first chan<- herdrFirst, stderr *boundedText) {
	defer close(t.events)
	defer close(t.done)
	defer func() { _ = t.cmd.Wait() }()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 8<<20)
	firstPending := true
	// emit passes on a record; reason classifies it when it ends an open.
	emit := func(event TerminalEvent, reason TerminalOpenReason) {
		if !firstPending {
			t.events <- event
			return
		}
		firstPending = false
		answer := herdrFirst{event: event}
		if event.Frame == nil {
			answer.failure = t.reap(reason, event.Closed.Reason, stderr)
		}
		first <- answer
	}
	for scanner.Scan() {
		var record herdrTerminalRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			emit(TerminalEvent{Closed: &TerminalClosed{Reason: "Herdr terminal bridge returned invalid JSON", Err: err}}, ReasonBadRecord)
			return
		}
		switch record.Type {
		case "terminal.frame":
			if record.Sequence == 0 || record.Encoding != "ansi" || !ValidTerminalSize(record.Width, record.Height) {
				emit(TerminalEvent{Closed: &TerminalClosed{Reason: "Herdr terminal frame metadata is invalid"}}, ReasonBadRecord)
				return
			}
			data, err := base64.StdEncoding.DecodeString(record.Bytes)
			if err != nil || len(data) > maxHerdrTerminalFrameBytes || base64.StdEncoding.EncodeToString(data) != record.Bytes {
				emit(TerminalEvent{Closed: &TerminalClosed{Reason: "Herdr terminal frame is invalid or too large", Err: err}}, ReasonBadRecord)
				return
			}
			emit(TerminalEvent{Frame: &TerminalFrame{
				Sequence: record.Sequence, Width: record.Width, Height: record.Height, Full: record.Full, Data: data,
			}}, "")
		case "terminal.closed":
			emit(TerminalEvent{Closed: &TerminalClosed{Reason: record.Reason}}, ReasonClosedRecord)
			return
		default:
			emit(TerminalEvent{Closed: &TerminalClosed{Reason: "Herdr terminal bridge returned an unknown record"}}, ReasonBadRecord)
			return
		}
	}
	err := scanner.Err()
	// Before the first frame, wait for the child so that its stderr is complete.
	var failure *TerminalOpenError
	if firstPending {
		unexplained := ReasonExited
		if err != nil {
			unexplained = ReasonBadRecord
		}
		failure = t.reap(unexplained, "", stderr)
	}
	reason := strings.TrimSpace(stderr.String())
	if reason == "" {
		reason = "Herdr terminal bridge closed"
	}
	event := TerminalEvent{Closed: &TerminalClosed{Reason: reason, Err: err}}
	if firstPending {
		first <- herdrFirst{event: event, failure: failure}
	} else {
		t.events <- event
	}
}

// reap ends a child that gave no frame and describes the failure. Only the
// read goroutine calls it, after it has finished reading stdout.
func (t *herdrTerminal) reap(reason TerminalOpenReason, record string, stderr *boundedText) *TerminalOpenError {
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		_ = t.cmd.Wait() // the outcome is read from ProcessState
	}()
	select {
	case <-exited:
	case <-time.After(herdrTerminalExitWait):
		_ = t.cmd.Process.Kill()
		<-exited
	}
	failure := &TerminalOpenError{Stage: StageFirstFrame, Reason: herdrTextReason(record+"\n"+stderr.String(), reason)}
	// ExitCode is negative for a child ended by a signal, including ours.
	if state := t.cmd.ProcessState; state != nil && state.ExitCode() >= 0 {
		failure.ExitCode, failure.Exited = state.ExitCode(), true
	}
	return failure
}

// herdrTextReason recognises a few Herdr messages; anything else keeps the
// reason given by how the child ended. The text itself goes no further.
func herdrTextReason(text string, otherwise TerminalOpenReason) TerminalOpenReason {
	lower := strings.ToLower(text)
	has := func(part string) bool { return strings.Contains(lower, part) }
	switch {
	case has("lost connection to server") || has("connect") && has("socket"):
		return ReasonServerConnection
	case has("pane not found") || has("pane_not_found") || has("terminal not found"):
		return ReasonPaneMissing
	case has("already attached"):
		return ReasonAlreadyAttached
	}
	return otherwise
}

// spawnFailure describes an open that never got a running child. reply is the
// error the caller answers with; cause decides the reason.
func spawnFailure(reply, cause error) error {
	reason := ReasonSpawn
	switch {
	case errors.Is(cause, errHerdrNotFound) || errors.Is(cause, fs.ErrNotExist):
		reason = ReasonBinaryMissing
	case errors.Is(cause, errHerdrNotExecutable) || errors.Is(cause, fs.ErrPermission):
		reason = ReasonNotExecutable
	}
	return &TerminalOpenError{Stage: StageSpawn, Reason: reason, Err: reply}
}

func terminalOpenFault(message string, cause error) error {
	lower := strings.ToLower(message)
	code := CodeOffline
	switch {
	case strings.Contains(lower, "not found"):
		code = CodeNotFound
	case strings.Contains(lower, "owner") || strings.Contains(lower, "attach") || strings.Contains(lower, "control") || strings.Contains(lower, "read in progress"):
		code = CodeConflict
	case strings.Contains(lower, "unsupported") || strings.Contains(lower, "unknown"):
		code = CodeUnsupported
	}
	return &Fault{Code: code, Operation: "terminal.open", Outcome: OutcomeNotApplied, Retry: RetryUserOnly, SafeMessage: message, Cause: cause}
}

func terminalCommandFault(operation string, cause error) error {
	return &Fault{
		Code: CodeOffline, Operation: operation, Outcome: OutcomeUnknown,
		Retry: RetryUserOnly, SafeMessage: "terminal bridge closed before the command was acknowledged", Cause: cause,
	}
}

type boundedText struct {
	mu        sync.Mutex
	text      strings.Builder
	remaining int
}

func (w *boundedText) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	if w.remaining > 0 {
		part := p
		if len(part) > w.remaining {
			part = part[:w.remaining]
		}
		_, _ = w.text.Write(part)
		w.remaining -= len(part)
	}
	return n, nil
}

func (w *boundedText) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text.String()
}
