package daemon

import (
	"encoding/json"
	"fmt"
	"os"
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
	for _, line := range phoneDiagLines(logs.String()) {
		if !strings.HasPrefix(line, "phone diag rejected ") {
			t.Fatalf("a record of a rejected batch was logged: %q", line)
		}
	}
	logs.Reset()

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

func TestReportConnectionDiagnosticsLogsRejection(t *testing.T) {
	// covers: A2
	logs := captureLog(t)
	_, client := runtimeRPCClient(t, runtime.NewFake())
	at := time.Now().UnixMilli()
	good := map[string]any{"at": at, "event": "session_open"}
	tooMany := make([]any, 201)
	for i := range tooMany {
		tooMany[i] = good
	}
	cases := []struct {
		name    string
		params  map[string]any
		records int
		reason  string
	}{
		{"records missing", map[string]any{}, 0, "bad_params"},
		{"unknown param", map[string]any{"records": []any{good}, "private": "secret"}, 1, "bad_params"},
		{"too many", map[string]any{"records": tooMany}, 201, "too_many"},
		{"record not an object", map[string]any{"records": []any{good, "secret"}}, 2, "invalid_record"},
		{"at out of range", map[string]any{"records": []any{map[string]any{"at": 1, "event": "secret"}}}, 1, "invalid_at"},
		{"bad field", map[string]any{"records": []any{good, map[string]any{"at": at, "event": "session_open", "code": "secret text"}}}, 2, "invalid_code"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			logs.Reset()
			if _, err := client.RPC("ReportConnectionDiagnostics", c.params); err == nil {
				t.Fatal("the report was accepted")
			}
			want := fmt.Sprintf("phone diag rejected device=%s records=%d reason=%s", client.DeviceID, c.records, c.reason)
			if got := phoneDiagLines(logs.String()); len(got) != 1 || got[0] != want {
				t.Fatalf("log lines = %q, want [%q]", got, want)
			}
			if strings.Contains(logs.String(), "secret") {
				t.Fatalf("record content was logged: %q", logs.String())
			}
		})
	}
}

// The PWA's test produces this file from its real records and report path.
func TestReportConnectionDiagnosticsAcceptsPhoneFixture(t *testing.T) {
	// covers: A1
	logs := captureLog(t)
	_, client := runtimeRPCClient(t, runtime.NewFake())
	raw, err := os.ReadFile("testdata/connection-diagnostics-report.json")
	if err != nil {
		t.Fatal(err)
	}
	var params struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(raw, &params); err != nil || len(params.Records) == 0 {
		t.Fatalf("sample: %d records, err %v", len(params.Records), err)
	}
	// Only the times move: the computer accepts recent records.
	start := time.Now().Add(-time.Hour).UnixMilli()
	for i, record := range params.Records {
		record["at"] = start + int64(i)
	}
	if _, err := client.RPC("ReportConnectionDiagnostics", map[string]any{"records": params.Records}); err != nil {
		t.Fatal(err)
	}
	lines := phoneDiagLines(logs.String())
	if len(lines) != len(params.Records) {
		t.Fatalf("logged %d lines for %d records: %q", len(lines), len(params.Records), lines)
	}
	for i, line := range lines {
		prefix := "phone diag device=" + client.DeviceID + " at="
		event := fmt.Sprintf(" event=%s", params.Records[i]["event"])
		if !strings.HasPrefix(line, prefix) || !strings.Contains(line, event) {
			t.Errorf("line %d = %q, want %s...%s", i, line, prefix, event)
		}
		// Every field the phone sends is one the computer writes.
		for key := range params.Records[i] {
			if !strings.Contains(line, " "+key+"=") {
				t.Errorf("line %d = %q, missing %s", i, line, key)
			}
		}
	}
}
