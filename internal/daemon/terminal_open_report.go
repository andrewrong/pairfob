package daemon

import (
	"context"
	"errors"
	"log"
	"strconv"
	"time"

	"pairfob/internal/runtime"
)

const (
	terminalOpenLogInterval = 10 * time.Second
	terminalVersionTimeout  = 900 * time.Millisecond // plus the runtime's 100ms of I/O grace
)

// Stages the daemon goes through around the runtime's own.
const (
	stageFindPane runtime.TerminalOpenStage = "find_pane"
	stageRegister runtime.TerminalOpenStage = "register"
	stageReply    runtime.TerminalOpenStage = "reply"
)

// terminalVersioner is a runtime that can say which program opens its terminals.
type terminalVersioner interface {
	TerminalProgramVersion(context.Context) string
}

// terminalOpenReport records one TerminalOpen: when each stage began and, if it
// failed, why. Only fixed words and numbers leave it.
type terminalOpenReport struct {
	e      *Engine
	paneID string
	stages []runtime.TerminalOpenStage
	starts []time.Time
}

func (e *Engine) newTerminalOpenReport(paneID string) *terminalOpenReport {
	r := &terminalOpenReport{e: e, paneID: paneID}
	r.enter(stageFindPane)
	return r
}

// enter ends the current stage and begins the next one.
func (r *terminalOpenReport) enter(stage runtime.TerminalOpenStage) {
	if len(r.stages) > 0 && r.stages[len(r.stages)-1] == stage {
		return
	}
	r.stages = append(r.stages, stage)
	r.starts = append(r.starts, r.e.traceNow())
}

func (r *terminalOpenReport) succeed() { r.export(r.e.traceNow(), nil) }

// fail ends the open in the current stage. err may carry the runtime's typed
// description; otherwise reason is used.
func (r *terminalOpenReport) fail(reason runtime.TerminalOpenReason, err error) {
	failure := &runtime.TerminalOpenError{Reason: reason}
	var typed *runtime.TerminalOpenError
	if errors.As(err, &typed) {
		failure = typed
		r.enter(typed.Stage)
	}
	end := r.e.traceNow()
	r.export(end, failure)
	r.log(end, failure)
}

// log writes one line in the background: asking for the program version must
// not hold up the answer to the phone.
func (r *terminalOpenReport) log(end time.Time, failure *runtime.TerminalOpenError) {
	key := traceFailureKey{pane: r.paneID, category: string(failure.Reason)}
	if !r.e.terminalOpenFailures.due(key, end, terminalOpenLogInterval) {
		return
	}
	exit := "none"
	if failure.Exited {
		exit = strconv.Itoa(failure.ExitCode)
	}
	stage := r.stages[len(r.stages)-1]
	elapsed := end.Sub(r.starts[0]).Milliseconds()
	versioner, _ := r.e.RT.(terminalVersioner)
	go func() {
		version := "unknown"
		if versioner != nil {
			ctx, cancel := context.WithTimeout(context.Background(), terminalVersionTimeout)
			defer cancel()
			version = versioner.TerminalProgramVersion(ctx)
		}
		log.Printf("pairfob: terminal open failed rpc=TerminalOpen pane=%s stage=%s reason=%s exit=%s elapsed_ms=%d herdr=%s",
			key.pane, stage, key.category, exit, elapsed, version)
	}()
}

// export queues the terminal.open span and one child per stage entered; the
// last child carries the failure.
func (r *terminalOpenReport) export(end time.Time, failure *runtime.TerminalOpenError) {
	r.e.otlpOnce.Do(func() { r.e.otlp = newOTLPExporter() })
	if r.e.otlp == nil {
		return
	}
	attrs := []otlpAttr{strAttr("error.kind", "none")}
	if failure != nil {
		attrs = []otlpAttr{strAttr("error.kind", string(failure.Reason))}
		if failure.Exited {
			attrs = append(attrs, intAttr("exit_code", int64(failure.ExitCode)))
		}
	}
	root := otlpSpan{
		traceID: randomBytes(16), spanID: randomBytes(8), name: "terminal.open",
		startNs: uint64(r.starts[0].UnixNano()), endNs: uint64(end.UnixNano()),
		attrs: attrs, failed: failure != nil,
	}
	spans := []otlpSpan{root}
	for i, stage := range r.stages {
		if i == len(r.stages)-1 {
			last := childSpan(root, string(stage), r.starts[i], end, nil)
			if failure != nil {
				last.attrs, last.failed = attrs, true
			}
			spans = append(spans, last)
			break
		}
		spans = append(spans, childSpan(root, string(stage), r.starts[i], r.starts[i+1], nil))
	}
	r.e.otlp.export(spans)
}

// findPaneReason classifies a failed snapshot read.
func findPaneReason(err error) runtime.TerminalOpenReason {
	fault, ok := runtime.AsFault(err)
	switch {
	case !ok:
		return runtime.ReasonOther
	case fault.Code == runtime.CodeTimeout:
		return runtime.ReasonTimeout
	case fault.Code == runtime.CodeOffline:
		return runtime.ReasonServerConnection
	case fault.Code == runtime.CodeNotFound:
		return runtime.ReasonPaneMissing
	}
	return runtime.ReasonOther
}
