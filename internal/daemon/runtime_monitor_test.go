package daemon

import (
	"context"
	"sync"
	"testing"
	"time"

	"pairfob/internal/runtime"
)

type monitorTestStream struct {
	events chan runtime.Event
	done   chan struct{}
	once   sync.Once
}

func newMonitorTestStream() *monitorTestStream {
	return &monitorTestStream{events: make(chan runtime.Event, 16), done: make(chan struct{})}
}
func (s *monitorTestStream) Events() <-chan runtime.Event { return s.events }
func (s *monitorTestStream) Done() <-chan struct{}        { return s.done }
func (s *monitorTestStream) Err() error                   { return nil }
func (s *monitorTestStream) Close() error {
	s.once.Do(func() {
		close(s.done)
		close(s.events)
	})
	return nil
}

type monitorSubscribeCall struct {
	session runtime.SessionRef
	panes   []string
	stream  *monitorTestStream
	at      time.Time
}

type monitorTestRuntime struct {
	*runtime.Fake
	mu               sync.Mutex
	observes         map[string]int
	subscribeCh      chan monitorSubscribeCall
	unsupported      bool
	closeImmediately bool
	observeErr       error
	snapshot         *runtime.Snapshot
}

func newMonitorTestRuntime() *monitorTestRuntime {
	return &monitorTestRuntime{
		Fake: runtime.NewFake(), observes: map[string]int{}, subscribeCh: make(chan monitorSubscribeCall, 32),
	}
}

func (r *monitorTestRuntime) Observe(ctx context.Context, session runtime.SessionRef, query runtime.Query) (runtime.View, error) {
	if _, ok := query.(runtime.SnapshotQuery); ok {
		r.mu.Lock()
		r.observes[session.Name]++
		err, snapshot := r.observeErr, r.snapshot
		r.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if snapshot != nil {
			copy := *snapshot
			copy.Panes = append([]runtime.Pane(nil), snapshot.Panes...)
			return runtime.SnapshotView{Snapshot: copy}, nil
		}
	}
	return r.Fake.Observe(ctx, session, query)
}

func (r *monitorTestRuntime) setSnapshot(snapshot runtime.Snapshot) {
	r.mu.Lock()
	r.snapshot = &snapshot
	r.mu.Unlock()
}

func (r *monitorTestRuntime) SubscribeEvents(_ context.Context, session runtime.SessionRef, subscription runtime.EventSubscription) (runtime.EventStream, error) {
	if r.unsupported {
		return nil, &runtime.Fault{Code: runtime.CodeUnsupported, Outcome: runtime.OutcomeNotApplied, Retry: runtime.RetryNever}
	}
	stream := newMonitorTestStream()
	if r.closeImmediately {
		_ = stream.Close()
	}
	r.subscribeCh <- monitorSubscribeCall{
		session: session, panes: append([]string(nil), subscription.PaneIDs...), stream: stream, at: time.Now(),
	}
	return stream, nil
}

func (r *monitorTestRuntime) observeCount(session string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.observes[session]
}

func waitMonitorCall(t *testing.T, calls <-chan monitorSubscribeCall, predicate func(monitorSubscribeCall) bool) monitorSubscribeCall {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case call := <-calls:
			if predicate(call) {
				return call
			}
		case <-deadline:
			t.Fatal("timed out waiting for runtime subscription")
		}
	}
}

func TestRuntimeMonitorSubscribesMembershipAcceleratesAndReconnects(t *testing.T) {
	rt := newMonitorTestRuntime()
	engine := NewEngine(nil, nil, rt)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		engine.MonitorPush(stop, time.Second)
		close(done)
	}()

	first := waitMonitorCall(t, rt.subscribeCh, func(call monitorSubscribeCall) bool {
		return call.session.Name == "" && len(call.panes) == 0
	})
	second := waitMonitorCall(t, rt.subscribeCh, func(call monitorSubscribeCall) bool {
		return call.session.Name == "" && len(call.panes) == 1 && call.panes[0] == "w0:p1"
	})
	select {
	case <-first.stream.Done():
	case <-time.After(time.Second):
		t.Fatal("membership refresh did not replace structural-only stream")
	}
	before := rt.observeCount("")
	second.stream.events <- runtime.Event{Kind: runtime.EventAgentStatus, PaneID: "w0:p1", AgentStatus: "working"}
	deadline := time.Now().Add(500 * time.Millisecond)
	for rt.observeCount("") == before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rt.observeCount("") == before {
		t.Fatal("status event did not accelerate authoritative snapshot refresh")
	}
	_ = second.stream.Close()
	third := waitMonitorCall(t, rt.subscribeCh, func(call monitorSubscribeCall) bool {
		return call.session.Name == "" && len(call.panes) == 1
	})
	if third.stream == second.stream {
		t.Fatal("closed stream was not reconnected")
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("monitor did not stop")
	}
}

func TestRuntimeMonitorBacksOffAfterStreamEOF(t *testing.T) {
	rt := newMonitorTestRuntime()
	rt.closeImmediately = true
	engine := NewEngine(nil, nil, rt)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		engine.MonitorPush(stop, 40*time.Millisecond)
		close(done)
	}()
	_ = waitMonitorCall(t, rt.subscribeCh, func(call monitorSubscribeCall) bool { return len(call.panes) == 0 })
	second := waitMonitorCall(t, rt.subscribeCh, func(call monitorSubscribeCall) bool { return len(call.panes) == 1 })
	third := waitMonitorCall(t, rt.subscribeCh, func(call monitorSubscribeCall) bool { return len(call.panes) == 1 })
	close(stop)
	<-done
	if elapsed := third.at.Sub(second.at); elapsed < 30*time.Millisecond {
		t.Fatalf("stream EOF caused a busy reconnect loop: %v", elapsed)
	}
}

func TestRuntimeMonitorUnsupportedFallsBackToPolling(t *testing.T) {
	rt := newMonitorTestRuntime()
	rt.unsupported = true
	engine := NewEngine(nil, nil, rt)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		engine.MonitorPush(stop, 10*time.Millisecond)
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for rt.observeCount("") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(stop)
	<-done
	if rt.observeCount("") < 2 {
		t.Fatalf("unsupported subscription did not poll: observes=%d", rt.observeCount(""))
	}
}

func TestNamedRuntimeFailureDoesNotEmitDefaultAvailability(t *testing.T) {
	rt := newMonitorTestRuntime()
	rt.observeErr = &runtime.Fault{Code: runtime.CodeOffline, Outcome: runtime.OutcomeNotApplied, Retry: runtime.RetryReadSafe}
	engine := NewEngine(nil, nil, rt)
	var namedPokes []string
	namedState := sessionMonitorState{panes: map[string]monitoredPane{}}
	engine.reconcileRuntimeSession(context.Background(), runtime.NamedSession("alpha"), &namedState, func(reason, _ string) {
		namedPokes = append(namedPokes, reason)
	})
	if len(namedPokes) != 0 {
		t.Fatalf("named runtime emitted default availability: %v", namedPokes)
	}
	var defaultPokes []string
	defaultState := sessionMonitorState{panes: map[string]monitoredPane{}}
	engine.reconcileRuntimeSession(context.Background(), runtime.DefaultSession(), &defaultState, func(reason, _ string) {
		defaultPokes = append(defaultPokes, reason)
	})
	if len(defaultPokes) != 1 || defaultPokes[0] != "herdr_offline" {
		t.Fatalf("default availability pokes=%v", defaultPokes)
	}
}

func TestRuntimeMonitorLeasesNamedSessionIndependently(t *testing.T) {
	rt := newMonitorTestRuntime()
	engine := NewEngine(nil, nil, rt)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		engine.MonitorPush(stop, time.Second)
		close(done)
	}()
	name := "alpha"
	if _, err := engine.snapshot(&name); err != nil {
		t.Fatal(err)
	}
	call := waitMonitorCall(t, rt.subscribeCh, func(call monitorSubscribeCall) bool { return call.session.Name == name })
	if call.session.Name != name {
		t.Fatalf("named subscription crossed identity: %+v", call.session)
	}
	close(stop)
	<-done
}

func TestRuntimeEventOnlyPokesAndNewSnapshotPokes(t *testing.T) {
	// covers: A1
	rt := newMonitorTestRuntime()
	sequence := uint64(1)
	pane := rt.Fake.Snap.Panes[0]
	pane.AgentStatus, pane.AgentInstanceID, pane.StateChangeSeq = "done", "old-instance", &sequence
	engine := NewEngine(nil, nil, rt)
	monitorState := sessionMonitorState{panes: map[string]monitoredPane{
		"w0:p1": {status: "done", instanceID: "old-instance", stateChangeSeq: copyUint64(&sequence), pane: pane},
	}}
	var pokes []string
	emit := func(reason, paneID string) { pokes = append(pokes, reason+"/"+paneID) }
	engine.applyRuntimeEvent(runtime.Event{Kind: runtime.EventAgentStatus, PaneID: "w0:p1", AgentStatus: "working"}, emit)
	if monitorState.panes["w0:p1"].status != "done" || len(pokes) != 1 || pokes[0] != "agent_status/w0:p1" {
		t.Fatalf("unversioned event changed authority: state=%+v pokes=%v", monitorState.panes["w0:p1"], pokes)
	}
	pokes = nil
	sequence = 2
	pane.StateChangeSeq = &sequence
	rt.setSnapshot(runtime.Snapshot{Panes: []runtime.Pane{pane}})
	engine.reconcileRuntimeSession(context.Background(), runtime.DefaultSession(), &monitorState, emit)
	if len(pokes) != 2 || pokes[0] != "herdr_online/" || pokes[1] != "agent_status/"+pane.PaneID {
		t.Fatalf("first observation did not poke online + new sequence: %v", pokes)
	}
	engine.reconcileRuntimeSession(context.Background(), runtime.DefaultSession(), &monitorState, emit)
	if len(pokes) != 2 {
		t.Fatalf("unchanged snapshot poked again: %v", pokes)
	}
}

func TestObservedPaneChangeIncludesRichFacts(t *testing.T) {
	seq1, seq2 := uint64(1), uint64(2)
	ready := true
	base := monitoredPane{status: "done", instanceID: "instance", stateChangeSeq: &seq1, interactiveReady: &ready}
	changed := base
	changed.stateChangeSeq = &seq2
	if !observedPaneChanged(base, changed) {
		t.Fatal("new completion sequence was not observable")
	}
	changed = base
	changed.instanceID = "replacement"
	if !observedPaneChanged(base, changed) {
		t.Fatal("occupant replacement was not observable")
	}
}
