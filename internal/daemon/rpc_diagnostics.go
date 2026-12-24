package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxDiagnosticRecords = 200
	maxDiagnosticAge     = 25 * time.Hour
	maxDiagnosticSkew    = time.Minute
	// Largest integer a JavaScript number holds exactly.
	maxDiagnosticNumber  = 1<<53 - 1
	diagnosticTimeLayout = "2006-01-02T15:04:05.000Z07:00"
)

// The patterns admit no spaces, line breaks or free text, so a value can be
// written to the log as it is.
var (
	diagnosticToken = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	diagnosticAsset = regexp.MustCompile(`^index-[A-Za-z0-9_-]{8,32}\.js$`)
	diagnosticRoute = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

// diagnosticFields is every field, besides at, that may reach the log. The
// names match ConnectionDiagnostic in the PWA.
var diagnosticFields = map[string]func(any) (string, bool){
	"event":               diagnosticString(diagnosticToken),
	"reason":              diagnosticString(diagnosticToken),
	"transport":           diagnosticString(diagnosticToken),
	"code":                diagnosticString(diagnosticToken),
	"ice_state":           diagnosticString(diagnosticToken),
	"peer_state":          diagnosticString(diagnosticToken),
	"channel_state":       diagnosticString(diagnosticToken),
	"nav_type":            diagnosticString(diagnosticToken),
	"browser":             diagnosticString(diagnosticToken),
	"pwa_asset":           diagnosticString(diagnosticAsset),
	"route_id":            diagnosticString(diagnosticRoute),
	"buffered_bytes":      diagnosticCount,
	"ws_code":             diagnosticCount,
	"pending_rpcs":        diagnosticCount,
	"pong_wait_ms":        diagnosticCount,
	"connect_id":          diagnosticCount,
	"elapsed_ms":          diagnosticCount,
	"recovery_id":         diagnosticCount,
	"recovery_elapsed_ms": diagnosticCount,
	"hidden":              diagnosticBool,
	"ws_clean":            diagnosticBool,
	"standalone":          diagnosticBool,
}

func diagnosticString(pattern *regexp.Regexp) func(any) (string, bool) {
	return func(value any) (string, bool) {
		text, ok := value.(string)
		return text, ok && pattern.MatchString(text)
	}
}

func diagnosticCount(value any) (string, bool) {
	n, ok := value.(float64)
	if !ok || n < 0 || n > maxDiagnosticNumber || n != math.Trunc(n) {
		return "", false
	}
	return strconv.FormatInt(int64(n), 10), true
}

func diagnosticBool(value any) (string, bool) {
	b, ok := value.(bool)
	return strconv.FormatBool(b), ok
}

// diagnosticLine validates one record and renders it without the device:
// the time first, then the known fields sorted by key. Unknown fields are
// dropped so that a newer phone page keeps working.
func diagnosticLine(raw json.RawMessage, now time.Time) (string, error) {
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil || record == nil {
		return "", errors.New("invalid record")
	}
	ms, ok := record["at"].(float64)
	if !ok || ms < float64(now.Add(-maxDiagnosticAge).UnixMilli()) || ms > float64(now.Add(maxDiagnosticSkew).UnixMilli()) {
		return "", errors.New("invalid at")
	}
	var fields []string
	for key, value := range record {
		format, known := diagnosticFields[key]
		if !known {
			continue
		}
		text, ok := format(value)
		if !ok {
			return "", fmt.Errorf("invalid %s", key)
		}
		fields = append(fields, key+"="+text)
	}
	slices.Sort(fields)
	at := "at=" + time.UnixMilli(int64(ms)).UTC().Format(diagnosticTimeLayout)
	return strings.Join(append([]string{at}, fields...), " "), nil
}

// rpcReportConnectionDiagnostics writes the phone's content-free connection
// records into the computer's log. One bad record rejects the whole batch. The
// device is the established session's; nothing in the params can name it.
func (e *Engine) rpcReportConnectionDiagnostics(s *sess, id string, params json.RawMessage) {
	var p struct {
		Records []json.RawMessage `json:"records"`
	}
	bad := badParams(params, &p) || p.Records == nil
	// reason is one of a fixed set of words: the log never carries what was sent.
	reject := func(reason string) {
		log.Printf("phone diag rejected device=%s records=%d reason=%s", s.deviceID, len(p.Records), reason)
		e.replyErr(s, id, "invalid_argument", "invalid diagnostics params: "+reason)
	}
	if bad {
		reject("bad_params")
		return
	}
	if len(p.Records) > maxDiagnosticRecords {
		reject("too_many")
		return
	}
	now := time.Now()
	lines := make([]string, len(p.Records))
	for i, raw := range p.Records {
		line, err := diagnosticLine(raw, now)
		if err != nil {
			// "invalid at", "invalid <known field>" or "invalid record".
			reject(strings.ReplaceAll(err.Error(), " ", "_"))
			return
		}
		lines[i] = line
	}
	for _, line := range lines {
		log.Printf("phone diag device=%s %s", s.deviceID, line)
	}
	e.reply(s, id, struct{}{})
}
