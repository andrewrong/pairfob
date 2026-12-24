package daemon

import (
	"strings"
	"testing"
	"time"

	"pairfob/internal/runtime"
)

func phoneDiagLines(logged string) []string {
	var lines []string
	for _, line := range strings.Split(logged, "\n") {
		if strings.HasPrefix(line, "phone diag ") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestReportConnectionDiagnosticsLogsRecords(t *testing.T) {
	// covers: A1
	logs := captureLog(t)
	_, client := runtimeRPCClient(t, runtime.NewFake())
	// The computer accepts only recent records, so the times are relative to now.
	first := time.Now().Add(-time.Hour).Truncate(time.Second).Add(7 * time.Millisecond)
	second := first.Add(time.Second)

	raw, err := client.RPC("ReportConnectionDiagnostics", map[string]any{"records": []any{
		map[string]any{
			"at": first.UnixMilli(), "event": "transport_closed", "ws_code": 1006, "ws_clean": false,
			"route_id": "0123456789abcdef0123456789abcdef", "pwa_asset": "index-AbCd1234.js", "buffered_bytes": 0,
		},
		map[string]any{
			"at": second.UnixMilli(), "event": "page_load", "nav_type": "back_forward", "browser": "chrome_ios",
			"standalone": false, "hidden": true,
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "{}" {
		t.Fatalf("result = %s, want {}", raw)
	}
	const layout = "2006-01-02T15:04:05.000Z07:00"
	prefix := "phone diag device=" + client.DeviceID + " at="
	want := []string{
		prefix + first.UTC().Format(layout) + " buffered_bytes=0 event=transport_closed pwa_asset=index-AbCd1234.js route_id=0123456789abcdef0123456789abcdef ws_clean=false ws_code=1006",
		prefix + second.UTC().Format(layout) + " browser=chrome_ios event=page_load hidden=true nav_type=back_forward standalone=false",
	}
	if got := phoneDiagLines(logs.String()); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("log lines\n got: %q\nwant: %q", got, want)
	}
}

func TestReportConnectionDiagnosticsRejectsBadRecords(t *testing.T) {
	// covers: A2
	logs := captureLog(t)
	_, client := runtimeRPCClient(t, runtime.NewFake())
	now := time.Now()
	good := map[string]any{"at": now.UnixMilli(), "event": "session_open"}
	with := func(key string, value any) []any {
		bad := map[string]any{"at": now.UnixMilli(), "event": "session_open"}
		bad[key] = value
		return []any{good, bad}
	}
	tooMany := make([]any, 201)
	for i := range tooMany {
		tooMany[i] = good
	}
	cases := map[string]any{
		"records missing":       nil,
		"201 records":           tooMany,
		"record not an object":  []any{good, "session_open"},
		"record null":           []any{good, nil},
		"at missing":            []any{good, map[string]any{"event": "session_open"}},
		"at not a number":       with("at", "now"),
		"at older than 25h":     with("at", now.Add(-25*time.Hour-time.Minute).UnixMilli()),
		"at beyond 60s ahead":   with("at", now.Add(3*time.Minute).UnixMilli()),
		"string with space":     with("reason", "secret text"),
		"string uppercase":      with("code", "Timeout"),
		"string too long":       with("event", strings.Repeat("a", 41)),
		"string empty":          with("transport", ""),
		"string not a string":   with("browser", 1),
		"string null":           with("nav_type", nil),
		"asset is a URL":        with("pwa_asset", "https://example.invalid/index-AbCd1234.js"),
		"route id not hex":      with("route_id", "../../private"),
		"number negative":       with("ws_code", -1),
		"number fractional":     with("elapsed_ms", 1.5),
		"number as string":      with("pending_rpcs", "3"),
		"boolean as string":     with("hidden", "true"),
		"boolean as number":     with("standalone", 0),
		"line break in a token": with("ice_state", "failed\nphone"),
	}
	for name, records := range cases {
		_, err := client.RPC("ReportConnectionDiagnostics", map[string]any{"records": records})
		if err == nil || !strings.Contains(err.Error(), "invalid_argument") {
			t.Errorf("%s: err = %v, want invalid_argument", name, err)
		}
	}
	if got := phoneDiagLines(logs.String()); len(got) != 0 {
		t.Fatalf("a rejected batch was logged: %q", got[:1])
	}

	// The bounds themselves are accepted.
	full := make([]any, 200)
	for i := range full {
		full[i] = map[string]any{"at": now.Add(-24 * time.Hour).UnixMilli(), "event": strings.Repeat("a", 40)}
	}
	if _, err := client.RPC("ReportConnectionDiagnostics", map[string]any{"records": full}); err != nil {
		t.Fatal(err)
	}
	if got := phoneDiagLines(logs.String()); len(got) != 200 {
		t.Fatalf("logged %d lines, want 200", len(got))
	}
}

func TestReportConnectionDiagnosticsDropsUnknownFields(t *testing.T) {
	// covers: A2
	// covers: A7
	logs := captureLog(t)
	_, client := runtimeRPCClient(t, runtime.NewFake())
	at := time.Now().Truncate(time.Second)

	if _, err := client.RPC("ReportConnectionDiagnostics", map[string]any{"records": []any{map[string]any{
		"at": at.UnixMilli(), "event": "session_open",
		"device": "dev_spoofed000", "device_id": "dev_spoofed000", "message": "private text",
		"url": "https://example.invalid/p", "user_agent": "Mozilla/5.0 (private)", "payload": map[string]any{"text": "private"},
	}}}); err != nil {
		t.Fatal(err)
	}
	want := "phone diag device=" + client.DeviceID + " at=" + at.UTC().Format("2006-01-02T15:04:05.000Z07:00") + " event=session_open"
	if got := phoneDiagLines(logs.String()); len(got) != 1 || got[0] != want {
		t.Fatalf("log lines = %q, want [%q]", got, want)
	}
}
