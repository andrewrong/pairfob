package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	otlpEndpointEnv = "PAIRFOB_OTLP_TRACES_ENDPOINT"
	otlpQueueMax    = 64
	otlpPostTimeout = 5 * time.Second
)

// otlpAttr is one span attribute: a short string or an integer.
type otlpAttr struct {
	key string
	str string
	num int64
	isI bool
}

func strAttr(k, v string) otlpAttr { return otlpAttr{key: k, str: v} }
func intAttr(k string, v int64) otlpAttr {
	return otlpAttr{key: k, num: v, isI: true}
}

type otlpSpan struct {
	traceID, spanID, parentID []byte
	name                      string
	startNs, endNs            uint64
	attrs                     []otlpAttr
	failed                    bool
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func newRequestID() string { return hex.EncodeToString(randomBytes(16)) }

// --- minimal protobuf encoding ---

func pbVarint(b []byte, v uint64) []byte { return binary.AppendUvarint(b, v) }

func pbLen(b []byte, num int, payload []byte) []byte {
	b = pbVarint(b, uint64(num)<<3|2)
	b = pbVarint(b, uint64(len(payload)))
	return append(b, payload...)
}

func pbFixed64(b []byte, num int, v uint64) []byte {
	b = pbVarint(b, uint64(num)<<3|1)
	return binary.LittleEndian.AppendUint64(b, v)
}

func encodeAttr(a otlpAttr) []byte {
	var val []byte
	if a.isI {
		val = pbVarint(pbVarint(nil, 3<<3), uint64(a.num))
	} else {
		val = pbLen(nil, 1, []byte(a.str))
	}
	return pbLen(pbLen(nil, 1, []byte(a.key)), 2, val)
}

func encodeSpan(s otlpSpan) []byte {
	b := pbLen(nil, 1, s.traceID)
	b = pbLen(b, 2, s.spanID)
	if len(s.parentID) > 0 {
		b = pbLen(b, 4, s.parentID)
	}
	b = pbLen(b, 5, []byte(s.name))
	b = pbVarint(b, 6<<3)
	b = pbVarint(b, 1) // SPAN_KIND_INTERNAL
	b = pbFixed64(b, 7, s.startNs)
	b = pbFixed64(b, 8, s.endNs)
	for _, a := range s.attrs {
		b = pbLen(b, 9, encodeAttr(a))
	}
	code := uint64(1) // STATUS_CODE_OK
	if s.failed {
		code = 2
	}
	status := pbVarint(pbVarint(nil, 3<<3), code)
	return pbLen(b, 15, status)
}

// encodeTraces builds an ExportTraceServiceRequest for the spans.
func encodeTraces(spans []otlpSpan) []byte {
	var scope []byte
	scope = pbLen(scope, 1, pbLen(nil, 1, []byte("pairfob")))
	for _, s := range spans {
		scope = pbLen(scope, 2, encodeSpan(s))
	}
	res := pbLen(nil, 1, encodeAttr(strAttr("service.name", "pairfob")))
	rs := pbLen(nil, 1, res)
	rs = pbLen(rs, 2, scope)
	return pbLen(nil, 1, rs)
}

// otlpExporter ships finished spans asynchronously. A worker goroutine exists
// only while spans are queued; a disabled exporter never starts one.
type otlpExporter struct {
	url    string
	client *http.Client

	mu      sync.Mutex
	queue   [][]otlpSpan
	running bool
}

// newOTLPExporter returns nil when the endpoint variable is unset or empty.
func newOTLPExporter() *otlpExporter {
	url := strings.TrimSpace(os.Getenv(otlpEndpointEnv))
	if url == "" {
		return nil
	}
	return &otlpExporter{url: url, client: &http.Client{Timeout: otlpPostTimeout}}
}

// export queues one trace; it never blocks and drops it when the queue is full.
func (x *otlpExporter) export(spans []otlpSpan) {
	if x == nil || len(spans) == 0 {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.queue) >= otlpQueueMax {
		return
	}
	x.queue = append(x.queue, spans)
	if !x.running {
		x.running = true
		go x.drain()
	}
}

func (x *otlpExporter) drain() {
	for {
		x.mu.Lock()
		batch := x.queue
		x.queue = nil
		if len(batch) == 0 {
			x.running = false
			x.mu.Unlock()
			return
		}
		x.mu.Unlock()
		var all []otlpSpan
		for _, spans := range batch {
			all = append(all, spans...)
		}
		if err := x.post(encodeTraces(all)); err != nil {
			log.Printf("otlp export failed: %v", err)
		}
	}
}

func (x *otlpExporter) post(body []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), otlpPostTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, x.url, bytes.NewReader(body))
	if err != nil {
		return errOTLPRequest
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	resp, err := x.client.Do(req)
	if err != nil {
		return errOTLPUnreachable
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		return errOTLPRejected
	}
	return nil
}

// Errors carry no URL or body so the single log line stays free of content.
var (
	errOTLPRequest     = otlpError("bad endpoint")
	errOTLPUnreachable = otlpError("endpoint unreachable")
	errOTLPRejected    = otlpError("endpoint rejected the export")
)

type otlpError string

func (e otlpError) Error() string { return string(e) }
