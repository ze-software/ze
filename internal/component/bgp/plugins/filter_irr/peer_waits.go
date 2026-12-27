// Design: docs/architecture/bgp/filter-irr.md -- the notice that a waiting peer has its lists
// Related: readiness.go -- answerPeerReady, which records the peers it tells to wait
// Related: state.go -- publishLocked, which wakes the worker

package filter_irr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// peerWaitsMax bounds the waiting peers the worker remembers. A peer past it
	// still waits and still starts: the engine asks about it every 10 seconds. It is
	// only not named when its lists are stored.
	peerWaitsMax = 16384
	// peerAnswerKept is how long a wait answer is remembered after its question. A
	// member of a listen range can leave while it waits, and `show doctor` reports it
	// until a notice names it. Its list is still fetched for as long (memberUnusedMax).
	peerAnswerKept = memberUnusedMax
	// peerWaitKept is how long a peer counts as waiting after its last question. The
	// engine repeats the question every 10 seconds while the peer waits, so one it
	// asks no more about is gone, or up.
	peerWaitKept = time.Minute
	// fetchReportInterval is how often the worker reads `show irr` while a peer waits.
	// It is under the engine's 10 seconds, so each answer has a new report.
	fetchReportInterval = 5 * time.Second
	// fetchReportMin keeps a burst of publishes from reading `show irr` each time.
	fetchReportMin = time.Second
	// waitCommandTimeout bounds each engine call of the worker.
	waitCommandTimeout = 5 * time.Second
	// noticePeersMax bounds the peers one notice names.
	noticePeersMax = 512

	cmdShowFetches = "show irr"

	// The values of `show irr` the worker reads (internal/plugins/irr/command.go).
	fetchRowFailing = "failing"
	fetchRowPending = "pending"
	fetchRowCleared = "cleared"
	fetchNextManual = "manual"
)

// fetchOutcome is what the irr plugin's last fetch of one AS-SET with nothing stored
// came to.
type fetchOutcome uint8

const (
	// fetchUnknown: the report does not name the set. The zero value on purpose, so
	// that a set missing from the report reads so.
	fetchUnknown fetchOutcome = iota
	// fetchUnderWay: the server has not answered yet.
	fetchUnderWay
	// fetchFailed: the server did not answer, or the store refused what it answered.
	fetchFailed
	// fetchEmpty: the server answered, with nothing the store keeps.
	fetchEmpty
	// fetchCleared: `clear irr` removed the list, and nothing fetches it.
	fetchCleared
)

// fetchReport is what `show irr` said of the AS-SETs with nothing stored.
type fetchReport struct {
	server string
	sets   map[string]fetchOutcome
	readAt time.Time
}

// waitEngine is the part of the engine the worker reaches. The production
// implementation is sdkWaitEngine.
type waitEngine interface {
	// announce sends bgp:peer-readiness-changed.
	announce(ctx context.Context, peers []string) error
	// fetches reads what the irr plugin's fetches came to.
	fetches(ctx context.Context) (fetchReport, error)
}

// askedPeer is the last question about a peer that was told to wait.
type askedPeer struct {
	question peerQuestion
	askedAt  time.Time
	// seq tells this question from a later one about the same peer.
	seq uint64
}

// peerWaits holds the peers the filter told to wait, and tells the engine to ask again
// about each one once its lists are stored. The engine asks about a waiting peer by
// itself every 10 seconds, so a lost notice costs it that delay. A peer answered ready
// is not remembered: the engine asks about it once more before its session is
// Established.
//
// Lifecycle: newPeerWaits builds it, and run is its one long-lived worker, which
// returns when its context is canceled. Every other method but pass is safe for
// concurrent use, and none of them blocks on the engine. It is nil in tests that ask
// no question, where every method does nothing.
type peerWaits struct {
	plug   *irrPlugin
	inst   *irrInstanceState
	engine waitEngine
	// wake has depth 1: a burst of publishes collapses into one pass.
	wake chan struct{}
	// onPoke notifies the shared coordinator loop when set.
	onPoke func()

	mu    sync.Mutex
	asked map[string]askedPeer
	// recorded counts the questions, and gives each its seq.
	recorded uint64
	report   fetchReport
	// unread is true since a read of the report failed, so one outage logs once.
	unread bool
}

func newPeerWaits(plug *irrPlugin, engine waitEngine) *peerWaits {
	return newPeerWaitsForInstance(plug, nil, engine)
}

func newPeerWaitsForInstance(plug *irrPlugin, inst *irrInstanceState, engine waitEngine) *peerWaits {
	return &peerWaits{
		plug:   plug,
		inst:   inst,
		engine: engine,
		wake:   make(chan struct{}, 1),
		asked:  make(map[string]askedPeer),
	}
}

func (w *peerWaits) instance() *irrInstanceState {
	if w.inst != nil {
		return w.inst
	}
	return &w.plug.irrInstanceState
}

// poke asks the worker for a pass. It never blocks and takes no lock, so a publisher
// calls it under plug.mu.
func (w *peerWaits) poke() {
	if w == nil {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
	if w.onPoke != nil {
		w.onPoke()
	}
}

func (w *peerWaits) drainWake() {
	if w == nil {
		return
	}
	select {
	case <-w.wake:
	default:
	}
}

// record remembers that peer was told to wait, unless there is no room for one more.
// The caller MUST call poke after it: the pass names the peer if its lists were stored
// meanwhile, and drops the old records.
func (w *peerWaits) record(peer string, question peerQuestion) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, known := w.asked[peer]; !known && len(w.asked) >= peerWaitsMax {
		return
	}
	w.recorded++
	w.asked[peer] = askedPeer{question: question, askedAt: time.Now(), seq: w.recorded}
}

// forget drops what record remembers about peer, which was just answered ready.
func (w *peerWaits) forget(peer string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.asked, peer)
}

// run is the worker. It returns when ctx is canceled: the loop has no other end, by
// design, as it lives as long as the filter.
func (w *peerWaits) run(ctx context.Context) {
	again := time.NewTimer(fetchReportInterval)
	again.Stop()
	defer again.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-again.C:
		}
		if w.pass(ctx) {
			again.Reset(fetchReportInterval)
		}
	}
}

// pass names the peers whose lists are stored, then reads what the fetches of the
// others came to. It reports whether a peer still waits. Only the worker calls it.
func (w *peerWaits) pass(ctx context.Context) bool {
	completed, waiting := w.settle()
	for peers := range slices.Chunk(completed, noticePeersMax) {
		w.announce(ctx, peers)
	}
	if !waiting {
		return false
	}
	w.readReport(ctx)
	return true
}

// settle drops and answers, sorted, the peers that have nothing more to wait for, and
// reports whether one that waits is left.
func (w *peerWaits) settle() (completed []string, waiting bool) {
	return w.drop(w.judge())
}

// judge answers the peers that have nothing more to wait for, each with the seq of the
// question it judged, and drops the old records. It judges with no lock held:
// readinessOf takes the restore gate, under which a publisher runs.
func (w *peerWaits) judge() map[string]uint64 {
	w.mu.Lock()
	peers := make(map[string]askedPeer, len(w.asked))
	for peer, entry := range w.asked {
		if time.Since(entry.askedAt) > peerAnswerKept {
			delete(w.asked, peer)
			continue
		}
		peers[peer] = entry
	}
	w.mu.Unlock()

	judged := make(map[string]uint64)
	inst := w.instance()
	for peer, entry := range peers {
		if w.plug.readinessOfInInstance(inst, &entry.question).starts() {
			judged[peer] = entry.seq
		}
	}
	return judged
}

// drop is the second half of settle. A peer asked about again since judge keeps its
// new question, which nothing judged yet: answerPeerReady wakes the worker for it.
func (w *peerWaits) drop(judged map[string]uint64) (completed []string, waiting bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for peer, seq := range judged {
		if w.asked[peer].seq != seq {
			continue
		}
		delete(w.asked, peer)
		completed = append(completed, peer)
	}
	slices.Sort(completed)
	for _, entry := range w.asked {
		if time.Since(entry.askedAt) <= peerWaitKept {
			waiting = true
			break
		}
	}
	return completed, waiting
}

func (w *peerWaits) announce(ctx context.Context, peers []string) {
	call, cancel := context.WithTimeout(ctx, waitCommandTimeout)
	defer cancel()
	if err := w.engine.announce(call, peers); err != nil {
		logger().Warn("irr: ze was not told that the prefix lists some peers wait for are stored",
			"peers", len(peers), "error", err, "code", codeIRRListMissing,
			"effect", "a waiting peer starts at the next question, at most 10 seconds later, and `show doctor` can go on reporting a listen-range member that left while it waited",
			"fix", fixShowBGPPeerList)
	}
}

func (w *peerWaits) readReport(ctx context.Context) {
	w.mu.Lock()
	fresh := time.Since(w.report.readAt) < fetchReportMin
	w.mu.Unlock()
	if fresh {
		return
	}
	call, cancel := context.WithTimeout(ctx, waitCommandTimeout)
	defer cancel()
	report, err := w.engine.fetches(call)
	if err != nil {
		report = fetchReport{}
	}
	report.readAt = time.Now()
	w.mu.Lock()
	first := err != nil && !w.unread
	w.report, w.unread = report, err != nil
	w.mu.Unlock()
	if first {
		logger().Warn("irr: ze cannot read what the IRR server answered for the peers that wait for a prefix list",
			"error", err, "code", codeIRRListMissing,
			"effect", "`show bgp peer` says which list is missing, and not why", "fix", "ze "+cmdShowFetches)
	}
}

// describeFetch writes what the IRR server did about asSet, as last reported.
func (w *peerWaits) describeFetch(b *textbuf.Buffer, asSet string) {
	var server string
	var outcome fetchOutcome
	if w != nil {
		w.mu.Lock()
		server, outcome = w.report.server, w.report.sets[asSet]
		w.mu.Unlock()
	}
	switch outcome {
	case fetchUnderWay:
		b.Str("the IRR server ").Str(server).Str(" has not answered yet")
	case fetchFailed:
		b.Str("the IRR server ").Str(server).Str(" did not answer, or ze could not store its answer, and ze asks again within a minute")
	case fetchEmpty:
		b.Str("the IRR server ").Str(server).Str(" answered with no prefix list that ze can store")
	case fetchCleared:
		b.Str("`clear irr` removed it, and ze does not fetch it again by itself")
	case fetchUnknown:
		b.Str("ze has asked for it, and has no result yet")
	}
}

// sdkWaitEngine reaches the engine through the plugin's own connection.
type sdkWaitEngine struct {
	commands        dispatchEngine
	events          eventEmitter
	networkInstance string
}

// eventEmitter sends one bus message. The production value is the SDK's *sdk.Plugin.
type eventEmitter interface {
	EmitEvent(ctx context.Context, namespace, eventType, direction, peerAddress, event string) (int, error)
}

type instanceEventEmitter interface {
	EmitEventInInstance(ctx context.Context, networkInstance, namespace, eventType, direction, peerAddress, event string) (int, error)
}

func (e sdkWaitEngine) announce(ctx context.Context, peers []string) error {
	payload, err := json.Marshal(bgpevents.PeerReadinessChanged{Peers: peers})
	if err != nil {
		return err
	}
	if e.networkInstance != "" {
		if inst, ok := e.events.(instanceEventEmitter); ok {
			_, err = inst.EmitEventInInstance(ctx, e.networkInstance, bgpevents.Namespace, bgpevents.EventPeerReadinessChanged, "", "", string(payload))
			return err
		}
	}
	_, err = e.events.EmitEvent(ctx, bgpevents.Namespace, bgpevents.EventPeerReadinessChanged, "", "", string(payload))
	return err
}

func (e sdkWaitEngine) fetches(ctx context.Context) (fetchReport, error) {
	data, err := e.commands.show(ctx, cmdShowFetches)
	if err != nil {
		return fetchReport{}, err
	}
	return reportOf(data, time.Now())
}

var errFetchReportShape = errors.New("show irr answered no list of datasets")

// reportOf reads a `show irr` answer. The irr plugin writes no dataset for a server
// that did not answer or answered nothing, so the row's status and its next refresh
// are what tells the two apart: after an answer it waits a whole interval, or for
// `update irr` with refresh-interval 0.
func reportOf(data json.RawMessage, now time.Time) (fetchReport, error) {
	var answer struct {
		Server   string `json:"server"`
		Datasets []struct {
			ASSet       string `json:"as-set"`
			Status      string `json:"status"`
			NextRefresh string `json:"next-refresh"`
		} `json:"datasets"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return fetchReport{}, fmt.Errorf("show irr answer: %w", err)
	}
	if answer.Datasets == nil {
		return fetchReport{}, errFetchReportShape
	}
	report := fetchReport{server: answer.Server, sets: make(map[string]fetchOutcome)}
	for i := range answer.Datasets {
		row := &answer.Datasets[i]
		switch row.Status {
		case fetchRowFailing:
			report.sets[row.ASSet] = fetchFailed
		case fetchRowCleared:
			report.sets[row.ASSet] = fetchCleared
		case fetchRowPending:
			report.sets[row.ASSet] = pendingOutcome(row.NextRefresh, now)
		}
	}
	return report, nil
}

// pendingOutcome tells a set the server has answered nothing for from one it has not
// answered about yet, which is due at once.
func pendingOutcome(next string, now time.Time) fetchOutcome {
	if next == fetchNextManual {
		return fetchEmpty
	}
	due, err := time.Parse(time.RFC3339, next)
	// refuse-by-default: guards reportOf -- a next refresh that is no time says nothing about an answer, so the set reads as not answered yet
	if err != nil {
		return fetchUnderWay
	}
	if due.After(now) {
		return fetchEmpty
	}
	return fetchUnderWay
}
