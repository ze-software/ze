// VALIDATES: spec-fleet-ui-9 AC-1 (push), AC-18 (push), AC-23, AC-30, AC-32 --
// non-blocking push queueing, queue-time exemption from 120s clock, writer attribution,
// empty-account refusal, version evaluation rules, push failure outcomes, and
// newer-write protection during in-flight pushes.
// PREVENTS: config commits blocking on task storage, stale ACKs closing newer writes,
// or queued healthy devices timing out behind stalled devices.

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type dynamicConfigReader struct {
	mu      sync.RWMutex
	configs map[string][]byte
	errs    map[string]error
}

func newDynamicConfigReader(initial map[string][]byte) *dynamicConfigReader {
	cp := make(map[string][]byte, len(initial))
	for k, v := range initial {
		cp[k] = append([]byte(nil), v...)
	}
	return &dynamicConfigReader{
		configs: cp,
		errs:    make(map[string]error),
	}
}

func (r *dynamicConfigReader) Read(name string) ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := r.errs[name]; err != nil {
		return nil, err
	}
	b, ok := r.configs[name]
	if !ok {
		return nil, ErrClientConfigNotFound
	}
	return append([]byte(nil), b...), nil
}

func (r *dynamicConfigReader) Set(name, text string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.errs, name)
	data := []byte(text)
	r.configs[name] = data
	return fleet.VersionHash(data)
}

func (r *dynamicConfigReader) SetErr(name string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errs[name] = err
}

func newPushTestServer(t *testing.T, clk *sim.FakeClock, clients []string, initial map[string][]byte) (*ManagedServer, *dynamicConfigReader) {
	t.Helper()
	reader := newDynamicConfigReader(initial)
	clientMap := make(map[string]string, len(clients))
	for _, c := range clients {
		clientMap[c] = testClientSecret
	}
	srv, err := NewManagedServer(ManagedServerConfig{
		Authority:  newTestCA(t),
		Clock:      clk,
		Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: clientMap}},
		ReadConfig: reader.Read,
	})
	require.NoError(t, err)
	return srv, reader
}

func findOnlyPushTarget(t *testing.T, s *ManagedTaskStore, device string) (FleetTask, *FleetTaskTarget) {
	t.Helper()
	tasks := s.ListTasks().Tasks
	for i := range tasks {
		task := &tasks[i]
		if !task.IsPush {
			continue
		}
		if idx, ok := task.lookupTargetIndex(device); ok {
			return *task, task.Targets[idx]
		}
	}
	t.Fatalf("no push target found for %q", device)
	return FleetTask{}, nil
}

func expectOneConfigChanged(ctx context.Context, mc *rpc.MuxConn, out chan<- string) {
	req, ok := <-mc.Requests()
	if !ok {
		return
	}
	var ch fleet.ConfigChanged
	_ = json.Unmarshal(req.Params, &ch)
	_ = mc.SendResult(ctx, req.ID, fleet.ManagedReply{})
	out <- ch.Version
}

func runCommitAsync(
	t *testing.T,
	srv *ManagedServer,
	reader *dynamicConfigReader,
	mem storage.Storage,
	done chan<- string,
) {
	ver, cErr := srv.CommitDeviceConfig(testClientName, "alice", "web", func() (string, error) {
		v := reader.Set(testClientName, "system { host-name v2 }\n")
		require.NoError(t, mem.WriteFile(ClientConfigKey(testClientName), []byte("system { host-name v2 }\n"), 0o600))
		return v, nil
	})
	require.NoError(t, cErr)
	done <- ver
}

// VALIDATES: spec-fleet-ui-9 -- commit and push notification never block on task
// store lock or task storage failures/blocks.
func TestPushIsQueuedBeforeTheTask(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	taskStore := newTaskFailStore()
	mem := storage.CreateMemory()
	reader := newDynamicConfigReader(map[string][]byte{
		testClientName: []byte("system { host-name v1 }\n"),
	})
	srv, err := NewManagedServer(ManagedServerConfig{
		Authority:  newTestCA(t),
		Clock:      clk,
		Store:      mem,
		Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: map[string]string{testClientName: testClientSecret}}},
		ReadConfig: reader.Read,
	})
	require.NoError(t, err)

	// Override srv.tasks with a store-backed task store whose storage blocks on every write.
	blockedTasks, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       taskStore,
		Now:         clk.Now,
		BatchWindow: 5 * time.Millisecond,
	})
	require.NoError(t, err)
	srv.tasks = blockedTasks
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)

	addr := srv.Addrs()[0].String()
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	_ = fetch(t, mc, "")

	// Track config-changed RPC arrival while tasks.mu is held.
	rpcReceived := make(chan string, 1)
	go expectOneConfigChanged(t.Context(), mc, rpcReceived)

	// Block both tasks.mu AND task store writes.
	taskStore.setFailWrite(func(string) error { return errors.New("blocked store") })
	srv.tasks.mu.Lock()
	locked := true
	defer func() {
		if locked {
			srv.tasks.mu.Unlock()
		}
	}()

	commitDone := make(chan string, 1)
	go runCommitAsync(t, srv, reader, mem, commitDone)

	var wantVer string
	select {
	case wantVer = <-commitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("CommitDeviceConfig blocked while tasks.mu held")
	}

	select {
	case gotVer := <-rpcReceived:
		require.Equal(t, fleet.VersionHash([]byte("system { host-name v2 }\n")), gotVer)
	case <-time.After(2 * time.Second):
		t.Fatal("config-changed RPC did not leave while tasks.mu held")
	}
	_ = wantVer

	// Unlock tasks.mu and flush; task records the target as not saved because store refuses.
	srv.tasks.mu.Unlock()
	locked = false
	_ = srv.FlushPushTasks(t.Context())

	task, target := findOnlyPushTarget(t, srv.tasks, testClientName)
	require.Equal(t, "alice", target.Writer)
	require.True(t, task.NotSaved)
}

// VALIDATES: spec-fleet-ui-9 AC-30 -- 60 silent devices + 1 healthy device against 4
// workers: queued silent devices stay Pending past 120s without failing, healthy one
// finishes Succeeded first, and 120s runs only after notice is taken.
func TestQueuedDeviceIsNeverFailed(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	names := make([]string, 0, 61)
	initCfg := make(map[string][]byte, 61)
	for i := range 60 {
		n := "silent-" + strconv.Itoa(i)
		names = append(names, n)
		initCfg[n] = []byte("v1")
	}
	names = append(names, "healthy")
	initCfg["healthy"] = []byte("v1")

	srv, reader := newPushTestServer(t, clk, names, initCfg)
	srv.ctx, srv.cancel = context.WithCancel(t.Context())
	t.Cleanup(func() { srv.cancel() })

	conns := make(map[string]*rpc.MuxConn, 61)
	for _, n := range names {
		mc := newPipedMuxConn(t)
		conns[n] = mc
		require.NoError(t, srv.admitDevice(n, netip.MustParseAddr("192.0.2.10"), mc))
	}
	srv.recordSessionHeard("healthy", conns["healthy"])

	// Write all 60 silent devices first, then healthy device.
	for i := range 60 {
		n := "silent-" + strconv.Itoa(i)
		v := reader.Set(n, "v2-"+n)
		srv.MarkManagedConfigChanged(n)
		srv.NotifyConfigChanged(n)
		srv.recordConfigWriteNotice(n)
		_ = v
	}
	reader.Set("healthy", "v2-healthy")
	srv.MarkManagedConfigChanged("healthy")
	srv.NotifyConfigChanged("healthy")
	srv.recordConfigWriteNotice("healthy")
	srv.drainPushTaskQueue()

	// Workers 0..2 pick healthy ahead of all 60 silent devices!
	picked0, _, ok := srv.takePendingForWorkerWithTime(0)
	require.True(t, ok)
	require.Equal(t, "healthy", picked0)
	srv.enqueuePushTaskEvent(&pushTaskEvent{
		kind:    pushEventNoticeOutcome,
		outcome: PushNoticeOutcomeEvent{Device: "healthy", NoticeVersion: reader.Set("healthy", "v2-healthy"), TakenAt: clk.Now().UTC(), OK: true},
	})
	srv.recordDevicePushAnswer("healthy", PushAnswerEvent{
		Device:  "healthy",
		OK:      true,
		Version: reader.Set("healthy", "v2-healthy"),
		At:      clk.Now().UTC(),
	})

	// Take only first silent device on worker 3; leave silent-1..59 queued in pending!
	picked3, taken3, ok := srv.takePendingForWorkerWithTime(3)
	require.True(t, ok)
	require.Equal(t, "silent-0", picked3)
	srv.enqueuePushTaskEvent(&pushTaskEvent{
		kind:    pushEventNoticeOutcome,
		outcome: PushNoticeOutcomeEvent{Device: "silent-0", NoticeVersion: fleet.VersionHash([]byte("v2-silent-0")), TakenAt: taken3, OK: true},
	})
	srv.drainPushTaskQueue()

	// Advance clock by 140s:
	// - silent-0 was taken (Running at t0) -> times out Failed ("no answer from the device")!
	// - silent-1..59 are still queued (Pending) -> NEVER fail past 120s!
	clk.Add(140 * time.Second)
	srv.tasks.TickPushTasks(clk.Now().UTC())

	_, tHealthy := findOnlyPushTarget(t, srv.tasks, "healthy")
	require.Equal(t, TaskTargetSucceeded, tHealthy.State)
	_, tSilent0 := findOnlyPushTarget(t, srv.tasks, "silent-0")
	require.Equal(t, TaskTargetFailed, tSilent0.State)
	require.Equal(t, "no answer from the device", tSilent0.Reason)
	for i := 1; i < 60; i++ {
		_, ti := findOnlyPushTarget(t, srv.tasks, "silent-"+strconv.Itoa(i))
		require.Equal(t, TaskTargetPending, ti.State)
	}

	// Second and tenth write on silent-1 while queued keep ONE target for latest version.
	for step := 2; step <= 10; step++ {
		v := reader.Set("silent-1", "v"+strconv.Itoa(step))
		srv.MarkManagedConfigChanged("silent-1")
		srv.NotifyConfigChanged("silent-1")
		srv.recordConfigWriteNotice("silent-1")
		srv.drainPushTaskQueue()
		_, t1 := findOnlyPushTarget(t, srv.tasks, "silent-1")
		require.Equal(t, TaskTargetPending, t1.State)
		require.Equal(t, v, t1.WantedVersion)
	}
}

// VALIDATES: spec-fleet-ui-9 AC-32 -- CommitDeviceConfig writer attribution, empty account
// refusal, concurrent writers with independent marks, and hub fallback when replaced or unclaimed.
func TestCommitEntryPointRefusesEmptyAccount(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, _ := newPushTestServer(t, clk, []string{"edge-01"}, map[string][]byte{"edge-01": []byte("v1")})
	mc := &rpc.MuxConn{}
	require.NoError(t, srv.admitDevice("edge-01", netip.MustParseAddr("192.0.2.1"), mc))

	called := false
	_, err := srv.CommitDeviceConfig("edge-01", "", "cli", func() (string, error) {
		called = true
		return "v2", nil
	})
	require.Error(t, err)
	require.False(t, called)
	srv.mu.Lock()
	require.Empty(t, srv.writerMarks)
	require.Empty(t, srv.pendingOrder)
	srv.mu.Unlock()
	require.Empty(t, srv.tasks.ListTasks().Tasks)
}

func TestPushWriterIsTheActor(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, reader := newPushTestServer(t, clk, []string{"edge-01", "edge-02"}, map[string][]byte{
		"edge-01": []byte("v1"),
		"edge-02": []byte("v1"),
	})
	require.NoError(t, srv.admitDevice("edge-01", netip.MustParseAddr("192.0.2.1"), &rpc.MuxConn{}))
	require.NoError(t, srv.admitDevice("edge-02", netip.MustParseAddr("192.0.2.2"), &rpc.MuxConn{}))

	// 1. Committed by alice -> target writer is alice.
	_, err := srv.CommitDeviceConfig("edge-01", "alice", "web", func() (string, error) {
		v := reader.Set("edge-01", "v2-alice")
		srv.MarkManagedConfigChanged("edge-01")
		srv.NotifyConfigChanged("edge-01")
		srv.recordConfigWriteNotice("edge-01")
		return v, nil
	})
	require.NoError(t, err)
	srv.drainPushTaskQueue()
	_, t1 := findOnlyPushTarget(t, srv.tasks, "edge-01")
	require.Equal(t, "alice", t1.Writer)

	// 2. Replaced while queued by an un-marked hub write -> writer becomes "" ("the hub").
	reader.Set("edge-01", "v3-hub")
	srv.MarkManagedConfigChanged("edge-01")
	srv.NotifyConfigChanged("edge-01")
	srv.recordConfigWriteNotice("edge-01")
	srv.drainPushTaskQueue()
	_, t1After := findOnlyPushTarget(t, srv.tasks, "edge-01")
	require.Equal(t, "", t1After.Writer)

	// 3. Concurrent writers on edge-02: first writer (bob) returning must NOT clear second writer's (carol) mark.
	bobEntered := make(chan struct{})
	releaseBob := make(chan struct{})
	bobDone := make(chan struct{})
	var wg sync.WaitGroup
	var errBob, errCarol error
	wg.Go(func() {
		defer close(bobDone)
		_, errBob = srv.CommitDeviceConfig("edge-02", "bob", "web", func() (string, error) {
			close(bobEntered)
			<-releaseBob
			return "", errors.New("bob aborted")
		})
	})
	<-bobEntered

	carolEntered := make(chan struct{})
	releaseCarol := make(chan struct{})
	wg.Go(func() {
		_, errCarol = srv.CommitDeviceConfig("edge-02", "carol", "web", func() (string, error) {
			close(carolEntered)
			<-releaseCarol
			v := reader.Set("edge-02", "v2-carol")
			srv.MarkManagedConfigChanged("edge-02")
			srv.NotifyConfigChanged("edge-02")
			srv.recordConfigWriteNotice("edge-02")
			return v, nil
		})
	})
	<-carolEntered

	// Bob returns with an error BEFORE Carol; Carol's mark MUST still remain and attribute v2-carol to carol!
	close(releaseBob)
	<-bobDone
	close(releaseCarol)
	wg.Wait()
	require.Error(t, errBob)
	require.NoError(t, errCarol)

	srv.drainPushTaskQueue()
	_, t2 := findOnlyPushTarget(t, srv.tasks, "edge-02")
	require.Equal(t, "carol", t2.Writer)
}

// VALIDATES: spec-fleet-ui-9 AC-23 -- every row of "Which version an answer is about".
func TestConfigPushVersionRule(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, reader := newPushTestServer(t, clk, []string{"edge-01", "edge-02", "edge-03", "edge-04"}, map[string][]byte{
		"edge-01": []byte("v0"),
		"edge-02": []byte("v0"),
		"edge-03": []byte("v0"),
		"edge-04": []byte("v0"),
	})
	for _, n := range []string{"edge-01", "edge-02", "edge-03", "edge-04"} {
		require.NoError(t, srv.admitDevice(n, netip.MustParseAddr("192.0.2.1"), &rpc.MuxConn{}))
	}
	hubVer := func(name string) (string, bool, error) {
		b, err := reader.Read(name)
		if err != nil {
			return "", false, err
		}
		return fleet.VersionHash(b), true, nil
	}

	// Row: write v1, device answers v1 while v2 is written -> ack v1 does NOT succeed v2;
	// v2 refusal ends target Failed with v2's refusal.
	v1 := reader.Set("edge-01", "v1")
	require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{Device: "edge-01", Version: v1, VersionKnown: true, Connected: true, WriteAt: clk.Now()}, PushDeviceFact{}, hubVer))
	clk.Add(time.Second)
	v2 := reader.Set("edge-01", "v2")
	require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{Device: "edge-01", Version: v2, VersionKnown: true, Connected: true, WriteAt: clk.Now()}, PushDeviceFact{}, hubVer))
	// Ack v1 arrives: hub now serves v2, NOT v1 -> stays open!
	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{Device: "edge-01", OK: true, Version: v1, At: clk.Now()}, hubVer))
	_, t1 := findOnlyPushTarget(t, srv.tasks, "edge-01")
	require.Equal(t, v2, t1.WantedVersion)
	require.Equal(t, TaskTargetPending, t1.State)
	// Refusal for v2 arrives -> Failed with v2 refusal!
	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{Device: "edge-01", OK: false, Version: v2, Reason: "bad bgp asn", At: clk.Now()}, hubVer))
	_, t1 = findOnlyPushTarget(t, srv.tasks, "edge-01")
	require.Equal(t, TaskTargetFailed, t1.State)
	require.Equal(t, "bad bgp asn", t1.Reason)

	// Row: config-fetch "current" when not holding succeeds; when holding stays open!
	vA := reader.Set("edge-02", "vA")
	clk.Add(time.Second)
	require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{Device: "edge-02", Version: vA, VersionKnown: true, Connected: true, WriteAt: clk.Now()}, PushDeviceFact{}, hubVer))
	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{Device: "edge-02", IsCurrent: true, Holding: true, Version: vA, At: clk.Now()}, hubVer))
	_, t2 := findOnlyPushTarget(t, srv.tasks, "edge-02")
	require.True(t, t2.State.IsActive())
	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{Device: "edge-02", IsCurrent: true, Holding: false, Version: vA, At: clk.Now()}, hubVer))
	_, t2 = findOnlyPushTarget(t, srv.tasks, "edge-02")
	require.Equal(t, TaskTargetSucceeded, t2.State)
	require.Equal(t, "the device already runs this version", t2.Reason)

	// Row: refuseUncompared (no version) keeps words and becomes timeout reason;
	// answer from BEFORE write is ignored; answer already in record when target opens is applied.
	clk.Add(time.Second)
	preWriteAt := clk.Now()
	vB := reader.Set("edge-03", "vB")
	clk.Add(time.Second)
	writeAt := clk.Now()
	require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{Device: "edge-03", Version: vB, VersionKnown: true, Connected: true, WriteAt: writeAt}, PushDeviceFact{
		LastNoticeSentAt: writeAt,
		LastAnswer:       &managedPushAnswer{ok: true, version: vB, at: preWriteAt}, // pre-write: MUST be ignored!
	}, hubVer))
	_, t3 := findOnlyPushTarget(t, srv.tasks, "edge-03")
	require.Equal(t, TaskTargetRunning, t3.State)
	// Uncompared refusal arrives after writeAt: keeps words until 120s timeout.
	clk.Add(time.Second)
	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{Device: "edge-03", Uncompared: true, Reason: "local read err", At: clk.Now()}, hubVer))
	clk.Add(FleetPushAnswerTimeout)
	srv.tasks.TickPushTasks(clk.Now())
	_, t3 = findOnlyPushTarget(t, srv.tasks, "edge-03")
	require.Equal(t, TaskTargetFailed, t3.State)
	require.Equal(t, "local read err", t3.Reason)

	// Row: NotifyConfigChanged alone (e.g. sampling interval) opens NO push target.
	tasksBefore := len(srv.tasks.ListTasks().Tasks)
	srv.NotifyConfigChanged("edge-04")
	srv.drainPushTaskQueue()
	require.Len(t, srv.tasks.ListTasks().Tasks, tasksBefore)
}

// VALIDATES: spec-fleet-ui-9 -- every row of "How a push can fail", reload device
// removal -> Skipped, and "A push that fails after a newer write".
func TestConfigPushFailureRows(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, _ := newPushTestServer(t, clk, []string{"d1", "d2", "d3", "d4"}, map[string][]byte{
		"d1": []byte("v1"), "d2": []byte("v1"), "d3": []byte("v1"), "d4": []byte("v1"),
	})

	for i, d := range []string{"d1", "d2", "d3", "d4"} {
		wAt := t0.Add(time.Duration(i+1) * time.Second)
		require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{
			Device: d, Version: "v1", VersionKnown: true, Connected: true, WriteAt: wAt,
		}, PushDeviceFact{}, nil))
	}

	// d1: BuildConfigChanged failed -> Failed with notifyDropped wording (session stays open).
	require.NoError(t, srv.tasks.ApplyPushNoticeOutcome(PushNoticeOutcomeEvent{
		Device: "d1", TakenAt: t0.Add(1 * time.Second), NotifyDroppedCause: "building the notification failed: io error",
	}))
	_, td1 := findOnlyPushTarget(t, srv.tasks, "d1")
	require.Equal(t, TaskTargetFailed, td1.State)
	require.Contains(t, td1.Reason, "the device was not told: it takes this version at its next fetch")

	// d2: timeout & close ok -> Failed with reconnect wording; close err includes both causes.
	require.NoError(t, srv.tasks.ApplyPushNoticeOutcome(PushNoticeOutcomeEvent{
		Device: "d2", TakenAt: t0.Add(2 * time.Second), SendErr: "context deadline exceeded", CloseErr: "close refused",
	}))
	_, td2 := findOnlyPushTarget(t, srv.tasks, "d2")
	require.Equal(t, TaskTargetFailed, td2.State)
	require.Contains(t, td2.Reason, "context deadline exceeded")
	require.Contains(t, td2.Reason, "close refused")

	// d3: newer write at t0+10s while old notice was taken at t0+3s!
	require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{
		Device: "d3", Version: "v2", VersionKnown: true, Connected: true, WriteAt: t0.Add(10 * time.Second),
	}, PushDeviceFact{}, nil))
	// Old notice taken at t0+3s fails to build notice -> stays Pending!
	require.NoError(t, srv.tasks.ApplyPushNoticeOutcome(PushNoticeOutcomeEvent{
		Device: "d3", TakenAt: t0.Add(3 * time.Second), NotifyDroppedCause: "read err",
	}))
	_, td3 := findOnlyPushTarget(t, srv.tasks, "d3")
	require.Equal(t, TaskTargetPending, td3.State)
	// Old notice taken at t0+4s times out & closes conn -> becomes Waiting (never Failed for old version!).
	require.NoError(t, srv.tasks.ApplyPushNoticeOutcome(PushNoticeOutcomeEvent{
		Device: "d3", TakenAt: t0.Add(4 * time.Second), SendErr: "deadline exceeded",
	}))
	_, td3 = findOnlyPushTarget(t, srv.tasks, "d3")
	require.Equal(t, TaskTargetWaiting, td3.State)

	// d4: removed at reload -> Skipped ("removed from this hub").
	srv.tasks.ApplyPushReloadRemoved(map[string]bool{"d1": true, "d2": true, "d3": true}, t0.Add(20*time.Second))
	_, td4 := findOnlyPushTarget(t, srv.tasks, "d4")
	require.Equal(t, TaskTargetSkipped, td4.State)
	require.Equal(t, "removed from this hub", td4.Reason)
	_ = atomic.Int64{}
}
