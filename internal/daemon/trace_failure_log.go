package daemon

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"log"
	"sync"
	"time"
)

const traceFailureLogInterval = 10 * time.Minute

type traceFailureKey struct{ pane, category string }

// traceFailureLog remembers when each pane and category was last logged.
type traceFailureLog struct {
	mu   sync.Mutex
	last map[traceFailureKey]time.Time
}

// due reports whether the failure should be logged now, at most once per
// interval, and if so records it.
func (l *traceFailureLog) due(key traceFailureKey, now time.Time, interval time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for old, at := range l.last {
		if now.Sub(at) >= interval {
			delete(l.last, old)
		}
	}
	if _, recent := l.last[key]; recent {
		return false
	}
	if l.last == nil {
		l.last = map[traceFailureKey]time.Time{}
	}
	l.last[key] = now
	return true
}

// logTraceFailure says why a chat read ended internal. The line holds the RPC,
// the pane id and a category from a closed list, never the error text, which
// can name a path or quote the transcript.
func (e *Engine) logTraceFailure(rpc, paneID string, err error) {
	key := traceFailureKey{pane: paneID, category: traceFailureCategory(err)}
	if e.traceFailures.due(key, e.traceNow(), traceFailureLogInterval) {
		log.Printf("pairfob: chat read failed rpc=%s pane=%s category=%s", rpc, key.pane, key.category)
	}
}

func traceFailureCategory(err error) string {
	if errors.Is(err, bufio.ErrTooLong) {
		return "line_too_long"
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return "read"
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		switch pathErr.Op {
		case "open", "openat":
			return "open"
		case "read", "readat", "seek", "stat":
			return "read"
		}
	}
	return "other"
}
