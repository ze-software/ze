package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The subjects of a process stay for its life, so the tests of this file share
// two, and each starts without an object.
const probeOwner = "sdk-probe-owner"

const (
	probeUp metrics.State = iota
	probeNotConfigured
	probeUnreadable
)

var (
	probeSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
		Target: "sdkprobe", About: "reach", Labels: []string{"sdkprobe"}, Owner: probeOwner,
		States: []string{probeUp: "up", probeNotConfigured: "not-configured", probeUnreadable: "unreadable"},
		Numbers: []metrics.NumberDeclaration{
			{Type: "bytes_total", Kind: metrics.NumberRawTotal, Details: []metrics.DetailDeclaration{{Label: "direction", Options: []string{"in", "out"}}}},
			{Type: "delay", Kind: metrics.NumberGauge},
		},
	})
	emptySubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
		Target: "daemon", About: "sdk-probes", Owner: probeOwner, States: []string{"present", "unreadable"},
	})
	paris = metrics.ObjectName{"paris"}
	lyon  = metrics.ObjectName{"lyon"}
)

// probeEngine keeps what a publisher sends.
type probeEngine struct {
	sent   []rpc.MetricsPublishInput
	answer rpc.MetricsPublishOutput
	err    error
}

func (e *probeEngine) call(_ context.Context, _ string, params any) (json.RawMessage, error) {
	in, ok := params.(*rpc.MetricsPublishInput)
	if !ok {
		return nil, errors.New("not a metrics publish")
	}
	if e.err != nil {
		return nil, e.err
	}
	if err := rpc.ValidateMetricsPublish(in); err != nil {
		return nil, err
	}
	e.sent = append(e.sent, *in)
	return json.Marshal(e.answer)
}

// flush publishes, and answers the one message of the flush, or none.
func (e *probeEngine) flush(t *testing.T, m *MetricsPublisher) rpc.MetricsPublishInput {
	t.Helper()
	e.sent = nil
	require.NoError(t, m.publish(t.Context(), e.call, true))
	require.LessOrEqual(t, len(e.sent), 1)
	if len(e.sent) == 0 {
		return rpc.MetricsPublishInput{}
	}
	return e.sent[0]
}

func probePublisher(t *testing.T) (*MetricsPublisher, *probeEngine) {
	t.Helper()
	t.Cleanup(func() { metrics.RemoveSubjectObjects(probeOwner) })
	m := NewMetricsPublisher()
	require.True(t, m.PublishSubjects(probeOwner))
	return m, &probeEngine{}
}

func onProbes(names ...metrics.ObjectName) []metrics.ObjectUse {
	objects := make([]metrics.ObjectUse, 0, len(names))
	for _, name := range names {
		objects = append(objects, metrics.ObjectUse{Name: name, Use: metrics.UseOn})
	}
	return objects
}

func bytesOf(t *testing.T, name metrics.ObjectName) metrics.RawTotal {
	t.Helper()
	total, ok := probeSubject.RawTotalOf(name, "bytes_total", "in")
	require.True(t, ok)
	return total
}

func reach(values []string, value float64) rpc.MetricUpdate {
	return rpc.MetricUpdate{Name: "ze_sdkprobe_state", About: "reach", Values: values, Value: value}
}

func reachBytes(direction string, value float64) rpc.MetricUpdate {
	return rpc.MetricUpdate{Name: "ze_sdkprobe_bytes_total", About: "reach", Values: []string{"paris", direction}, Value: value}
}

// VALIDATES: the publisher sends a new object whole, its state first, then only
// what differs, and "complete" once, in the flush of the first Reconcile. A
// subject with no object is in it. A flush that the daemon did not take is sent
// again, with "complete".
// PREVENTS: an object without its zeros, a daemon that waits for ever for
// "complete", and a state that is lost with one failed request.
//
// MUTATION: set publishedSubject.complete in collectSubjects and not in settle,
// or skip a subject without an object.
func TestPublisherSendsTheSubjectsOfItsProcess(t *testing.T) {
	m, engine := probePublisher(t)
	probeSubject.Extend(onProbes(paris))
	first := engine.flush(t, m)
	require.Len(t, first.Declare, 4)
	assert.Equal(t, rpc.MetricStateVec, first.Declare[0].Kind)
	assert.Equal(t, []string{"up", "not-configured", "unreadable"}, first.Declare[0].States)
	assert.Equal(t, rpc.MetricCounterVec, first.Declare[1].Kind)
	assert.Equal(t, []string{"sdkprobe", "direction"}, first.Declare[1].Labels)
	assert.Equal(t, []rpc.MetricUpdate{
		reach([]string{"paris"}, float64(probeUnreadable)), reachBytes("in", 0), reachBytes("out", 0),
		{Name: "ze_sdkprobe_delay", About: "reach", Values: []string{"paris"}},
	}, first.Update)
	assert.Empty(t, first.Complete, "the owner has not given its objects yet")

	assert.Equal(t, rpc.MetricsPublishInput{}, engine.flush(t, m), "nothing changed")

	probeSubject.Reconcile(onProbes(paris))
	emptySubject.Reconcile(nil)
	probeSubject.SetState(paris, probeUp)
	engine.err = errors.New("the connection is slow")
	require.Error(t, m.publish(t.Context(), engine.call, true))
	engine.err = nil
	second := engine.flush(t, m)
	assert.Empty(t, second.Declare)
	assert.Equal(t, []rpc.MetricUpdate{reach([]string{"paris"}, float64(probeUp))}, second.Update)
	assert.ElementsMatch(t, []rpc.MetricSubject{{Target: "sdkprobe", About: "reach"}, {Target: "daemon", About: "sdk-probes"}}, second.Complete)
	assert.Equal(t, rpc.MetricsPublishInput{}, engine.flush(t, m), "complete is said once")
}

// VALIDATES: AC-29 from a plugin in its own process: a raw total is sent as the
// increase, and never as the count of the kernel. It is sent again whole when the
// daemon did not take it.
// PREVENTS: a counter in the daemon that jumps to the count of the kernel.
//
// MUTATION: send ObjectReading.Numbers in place of the difference in
// collectNumber.
func TestRawTotalCountsWhatWasGained(t *testing.T) {
	m, engine := probePublisher(t)
	probeSubject.Reconcile(onProbes(paris))
	total := bytesOf(t, paris)
	total.Read(10_000)
	assert.Contains(t, engine.flush(t, m).Update, reachBytes("in", 0), "Ze has counted nothing yet")

	total.Read(10_500)
	assert.Equal(t, []rpc.MetricUpdate{reachBytes("in", 500)}, engine.flush(t, m).Update)

	total.Read(10_700)
	engine.err = errors.New("the connection is slow")
	require.Error(t, m.publish(t.Context(), engine.call, true))
	engine.err = nil
	total.Read(30) // The kernel began again at 0.
	assert.Equal(t, []rpc.MetricUpdate{reachBytes("in", 230)}, engine.flush(t, m).Update)
}

// VALIDATES: an object that leaves is deleted once, one that comes back under its
// name is another object, and one that no longer uses the subject sends its state
// alone.
// PREVENTS: an object that stays in the daemon, and a counter that goes on from
// the one before it in the same process.
//
// MUTATION: compare no life in collectLeft, or keep the numbers in
// releaseNumbers.
func TestPublisherFollowsTheObjects(t *testing.T) {
	m, engine := probePublisher(t)
	probeSubject.Reconcile(onProbes(paris, lyon))
	engine.flush(t, m)
	require.Equal(t, 8, m.series)

	probeSubject.Reconcile(onProbes(paris))
	gone := engine.flush(t, m)
	assert.Equal(t, []rpc.MetricSeries{{Name: "ze_sdkprobe_state", About: "reach", Values: []string{"lyon"}}}, gone.Delete)
	assert.Empty(t, gone.Update)
	assert.Equal(t, rpc.MetricsPublishInput{}, engine.flush(t, m))
	assert.Equal(t, 4, m.series)

	probeSubject.Reconcile(nil)
	probeSubject.Reconcile(onProbes(paris))
	again := engine.flush(t, m)
	assert.Equal(t, []rpc.MetricSeries{{Name: "ze_sdkprobe_state", About: "reach", Values: []string{"paris"}}}, again.Delete)
	assert.Len(t, again.Update, 4)

	probeSubject.Reconcile([]metrics.ObjectUse{{Name: paris, Use: metrics.UseOff}})
	off := engine.flush(t, m)
	assert.Equal(t, []rpc.MetricUpdate{reach([]string{"paris"}, float64(probeNotConfigured))}, off.Update)
	assert.Equal(t, 1, m.series)
	assert.Equal(t, len("paris"), m.octets)

	probeSubject.Reconcile(onProbes(paris))
	assert.Len(t, engine.flush(t, m).Update, 4, "the numbers begin again at 0")
}

// VALIDATES: at the limit the publisher sends no new series, says so once, and
// still sends the changes of what it has.
// PREVENTS: a request that the daemon refuses item by item at each flush.
//
// MUTATION: let takeSeries count past rpc.MetricsSeriesMax.
func TestPublisherKeepsTheSeriesLimit(t *testing.T) {
	m, engine := probePublisher(t)
	m.series = rpc.MetricsSeriesMax - 4
	probeSubject.Reconcile(onProbes(paris))
	assert.Len(t, engine.flush(t, m).Update, 4)
	require.Equal(t, rpc.MetricsSeriesMax, m.series)

	probeSubject.Reconcile(onProbes(paris, lyon))
	probeSubject.SetState(paris, probeUp)
	assert.Equal(t, []rpc.MetricUpdate{reach([]string{"paris"}, float64(probeUp))}, engine.flush(t, m).Update)

	m.series -= 4
	assert.Len(t, engine.flush(t, m).Update, 4, "room came back")
}

// VALIDATES: a flush that needs several requests names a subject in the last one.
// PREVENTS: a daemon that drops the objects of the requests that are still to
// come.
//
// MUTATION: put the subjects that are complete into the first chunk.
func TestCompleteComesWithTheLastRequest(t *testing.T) {
	long := make([]byte, 4<<20)
	for i := range long {
		long[i] = 'x'
	}
	in := &rpc.MetricsPublishInput{Complete: []rpc.MetricSubject{{Target: "sdkprobe", About: "reach"}}}
	for range 5 {
		in.Update = append(in.Update, rpc.MetricUpdate{Name: "ze_sdkprobe_state", About: "reach", Values: []string{string(long)}})
	}
	chunks, err := metricsPublishChunks(in, nil)
	require.NoError(t, err)
	require.Greater(t, len(chunks), 1)
	updates := 0
	for i, chunk := range chunks {
		updates += chunk[2]
		if i < len(chunks)-1 {
			assert.Zero(t, chunk[3], "request %d", i)
		}
	}
	assert.Equal(t, 5, updates)
	assert.Equal(t, 1, chunks[len(chunks)-1][3])
}

var outsideRuns int

// VALIDATES: a plugin outside Ze declares a subject under its own name, and the
// publisher that it gets by that sends it. A wrong owner is an answer and no
// panic.
// PREVENTS: a subject that nobody sends, with no word about it.
//
// MUTATION: drop PublishSubjects from DeclareSubject.
func TestPluginOutsideZeDeclaresASubject(t *testing.T) {
	outsideRuns++ // A subject stays for the life of the process, and the test can run twice.
	name := "sdk-outside-" + strconv.Itoa(outsideRuns)
	p := &Plugin{name: name}
	declaration := SubjectDeclaration{Target: "sdkprobe", About: name, Labels: []string{"sdkprobe"}, States: []string{"up", "unreadable"}}
	wrong := declaration
	wrong.Owner = "another"
	_, err := p.DeclareSubject(wrong)
	require.ErrorContains(t, err, "another")

	subject, err := p.DeclareSubject(declaration)
	require.NoError(t, err)
	subject.Reconcile([]ObjectUse{{Name: ObjectName{"paris"}, Use: UseOn}})
	engine := &probeEngine{}
	in := engine.flush(t, p.metricsPublisher())
	require.Len(t, in.Declare, 1)
	assert.Equal(t, name, in.Declare[0].About)
	assert.Equal(t, []rpc.MetricSubject{{Target: "sdkprobe", About: name}}, in.Complete)
}
