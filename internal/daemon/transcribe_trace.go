package daemon

import (
	"encoding/hex"
	"errors"
	"time"
)

// transcribeTrace is what one TranscribeAudio call measured. Only short,
// whitelisted values leave it: never text, paths, ids or URLs.
type transcribeTrace struct {
	timing                    *clientTiming
	started, reqStart, reqEnd time.Time
	requestID                 string
	ids                       transcribeIDs
	status                    int
	bytes                     int64
	mime                      string
	chars                     int
	err                       error
}

func errorKind(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, errTranscribeBusy):
		return "busy"
	case errors.Is(err, errTranscribeUnavailable):
		return "timeout"
	default:
		return "http"
	}
}

// transcribeIDs are the span ids fixed before the request goes out, so the
// traceparent header matches the exported typeless.request span. The zero
// value means trace export is off.
type transcribeIDs struct {
	trace, root, req []byte
}

func (e *Engine) newTranscribeIDs() transcribeIDs {
	e.otlpOnce.Do(func() { e.otlp = newOTLPExporter() })
	if e.otlp == nil {
		return transcribeIDs{}
	}
	return transcribeIDs{trace: randomBytes(16), root: randomBytes(8), req: randomBytes(8)}
}

func (i transcribeIDs) traceparent() string {
	if i.trace == nil {
		return ""
	}
	return "00-" + hex.EncodeToString(i.trace) + "-" + hex.EncodeToString(i.req) + "-01"
}

func (e *Engine) exportTranscribeTrace(tr transcribeTrace) {
	e.otlpOnce.Do(func() { e.otlp = newOTLPExporter() })
	if e.otlp == nil {
		return
	}
	e.otlp.export(buildTranscribeSpans(tr, time.Now()))
}

func buildTranscribeSpans(tr transcribeTrace, end time.Time) []otlpSpan {
	root := otlpSpan{
		traceID: tr.ids.trace, spanID: tr.ids.root, name: "voice.transcribe",
		startNs: uint64(tr.started.UnixNano()), endNs: uint64(end.UnixNano()),
		failed: tr.err != nil,
		attrs: []otlpAttr{
			intAttr("audio.bytes", tr.bytes), strAttr("audio.mime", tr.mime),
			intAttr("result.chars", int64(tr.chars)), strAttr("error.kind", errorKind(tr.err)),
			strAttr("request.id", tr.requestID),
		},
	}
	spans := []otlpSpan{root}
	if tr.timing != nil {
		// The phone's own durations are laid back-to-back ending where the
		// daemon started handling the call: record, then upload.
		upload := time.Duration(*tr.timing.UploadMS) * time.Millisecond
		record := time.Duration(*tr.timing.RecordMS) * time.Millisecond
		uploadStart := tr.started.Add(-upload)
		recordStart := uploadStart.Add(-record)
		spans = append(spans,
			childSpan(root, "phone.record", recordStart, uploadStart, nil),
			childSpan(root, "phone.upload", uploadStart, tr.started, nil))
		spans[0].startNs = uint64(recordStart.UnixNano())
	}
	req := childSpan(root, "typeless.request", tr.reqStart, tr.reqEnd, []otlpAttr{
		intAttr("http.status_code", int64(tr.status)), strAttr("request.id", tr.requestID),
	})
	req.spanID = tr.ids.req
	req.failed = tr.err != nil
	return append(spans, req)
}

func childSpan(parent otlpSpan, name string, start, end time.Time, attrs []otlpAttr) otlpSpan {
	return otlpSpan{
		traceID: parent.traceID, spanID: randomBytes(8), parentID: parent.spanID, name: name,
		startNs: uint64(start.UnixNano()), endNs: uint64(end.UnixNano()), attrs: attrs,
	}
}
