// Design: docs/architecture/fleet-config.md -- device-side fleet metric sample source collector tests.
// Related: fleet_sample_sources.go -- FleetSampleCollector, SampleSourceBackend.

package hub

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/fleet"
)

type fleetSnapshotResponse struct {
	plugin.DataMarker
	fleet.SourceSnapshot
}

type fakeSampleSourceBackend struct {
	names    []string
	handlers map[string]func(ctx context.Context) (*plugin.Response, error)
	calls    map[string]*atomic.Int32
}

func newFakeSampleSourceBackend() *fakeSampleSourceBackend {
	return &fakeSampleSourceBackend{
		handlers: make(map[string]func(ctx context.Context) (*plugin.Response, error)),
		calls:    make(map[string]*atomic.Int32),
	}
}

func (b *fakeSampleSourceBackend) add(cmdName string, fn func(ctx context.Context) (*plugin.Response, error)) *atomic.Int32 {
	b.names = append(b.names, cmdName)
	if fn != nil {
		b.handlers[cmdName] = fn
	}
	c, ok := b.calls[cmdName]
	if !ok {
		c = &atomic.Int32{}
		b.calls[cmdName] = c
	}
	return c
}

func (b *fakeSampleSourceBackend) SampleSourceCommandNames() []string {
	return append([]string(nil), b.names...)
}

func (b *fakeSampleSourceBackend) DispatchInternalSampleSource(ctx context.Context, cmdLine string) (*plugin.Response, error) {
	if c, ok := b.calls[cmdLine]; ok {
		c.Add(1)
	}
	fn, ok := b.handlers[cmdLine]
	if !ok {
		return nil, errors.New("unknown sample source command")
	}
	return fn(ctx)
}

// TestDiscoverFleetSampleSourcesParsingAndDedup proves valid source commands
// are parsed, deduplicated, and sorted while invalid/multi-token/leading-hyphen
// suffixes are ignored.
//
// VALIDATES: owner token validation, deduplication, and deterministic sorting.
// PREVENTS: invalid suffixes being dispatched or duplicate owners invoked twice.
func TestDiscoverFleetSampleSourcesParsingAndDedup(t *testing.T) {
	t.Parallel()

	b := newFakeSampleSourceBackend()
	b.add("show fleet source host", nil)
	b.add("show fleet source iface", nil)
	b.add("show fleet source iface", nil) // duplicate builtin+plugin pair
	b.add("show fleet source bgp-rib", nil)
	// Non-matching or malformed suffixes MUST be ignored.
	b.add("show fleet source", nil)
	b.add("show fleet source host extra", nil)
	b.add("show fleet source -bad", nil)
	b.add("show fleet source bad-", nil)
	b.add("show fleet source bad_char", nil)
	b.add("show fleet", nil)

	owners := discoverFleetSampleSources(b)
	assert.Equal(t, []string{"bgp-rib", "host", "iface"}, owners)
}

// TestCollectFleetSampleReportCanonicalOrdering proves that the collector
// gathers readings from multiple owners, deduplicates duplicate command names
// so each owner is invoked once per tick, and emits readings in canonical
// vocabulary order regardless of source response order.
//
// VALIDATES: AC-1 multi-owner collection, deduplication, and canonical order.
// PREVENTS: duplicate invocation of deduplicated owners or unordered output.
func TestCollectFleetSampleReportCanonicalOrdering(t *testing.T) {
	t.Parallel()

	b := newFakeSampleSourceBackend()
	b.add("show fleet source host", func(context.Context) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, fleetSnapshotResponse{
			SourceSnapshot: fleet.SourceSnapshot{
				Owner: fleet.SampleOwnerHost,
				Readings: []fleet.SourceReading{
					{Figure: fleet.FigureUptime, Unit: fleet.SampleUnitSeconds, Value: 3600},
					{Figure: fleet.FigureCPUUsed, Unit: fleet.SampleUnitPercent, Value: 42.5},
				},
			},
		}), nil
	})
	ifaceCalls := b.add("show fleet source iface", func(context.Context) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(
			`{"owner":"iface","readings":[{"figure":"interfaces-up","unit":"count","value":4},{"figure":"traffic-in","unit":"bps","value":125000}]}`,
		)), nil
	})
	// Simulate duplicate command name from builtin proxy + running plugin.
	b.add("show fleet source iface", nil)

	ribCalls := b.add("show fleet source bgp-rib", func(context.Context) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(
			`{"owner":"bgp-rib","readings":[{"figure":"routes-held","unit":"count","value":9123}]}`,
		)), nil
	})

	now := time.Date(2026, 11, 26, 12, 30, 0, 0, time.UTC)
	report, err := CollectFleetSampleReport(t.Context(), b, now)
	require.NoError(t, err)

	assert.Equal(t, int32(1), ifaceCalls.Load(), "deduplicated owner must be called once per tick")
	assert.Equal(t, int32(1), ribCalls.Load())
	assert.Equal(t, fleet.SampleSchemaVersion, report.SchemaVersion)
	assert.Equal(t, "2026-11-26T12:30:00Z", report.DeviceTime)

	// Samples MUST be in canonical vocabulary order regardless of owner/response order.
	assert.Equal(t, []fleet.SampleReading{
		{Figure: fleet.FigureCPUUsed, Value: 42.5},
		{Figure: fleet.FigureUptime, Value: 3600},
		{Figure: fleet.FigureInterfacesUp, Value: 4},
		{Figure: fleet.FigureTrafficIn, Value: 125000},
		{Figure: fleet.FigureRoutesHeld, Value: 9123},
	}, report.Samples)
}

// TestCollectFleetSampleReportAdditiveSubscribers verifies that l2tp and pppoe
// contributions sum into subscriber-sessions when both exist, preserve a lone
// configured owner (including a measured zero), and omit the figure when
// neither owner is registered.
//
// VALIDATES: AC-1, AC-11 additive subscriber-sessions merge and absence rules.
// PREVENTS: one subscriber owner overwriting the other or synthesizing zero
// when neither L2TP nor PPPoE is present.
func TestCollectFleetSampleReportAdditiveSubscribers(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 26, 12, 31, 0, 0, time.UTC)

	t.Run("both l2tp and pppoe present are summed", func(t *testing.T) {
		t.Parallel()
		b := newFakeSampleSourceBackend()
		b.add("show fleet source l2tp", func(context.Context) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"l2tp","readings":[{"figure":"subscriber-sessions","unit":"count","value":12}]}`)), nil
		})
		b.add("show fleet source pppoe", func(context.Context) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"pppoe","readings":[{"figure":"subscriber-sessions","unit":"count","value":30}]}`)), nil
		})

		rep, err := CollectFleetSampleReport(t.Context(), b, now)
		require.NoError(t, err)
		assert.Equal(t, []fleet.SampleReading{
			{Figure: fleet.FigureSubscriberSessions, Value: 42},
		}, rep.Samples)
	})

	t.Run("only l2tp present keeps measured zero", func(t *testing.T) {
		t.Parallel()
		b := newFakeSampleSourceBackend()
		b.add("show fleet source l2tp", func(context.Context) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"l2tp","readings":[{"figure":"subscriber-sessions","unit":"count","value":0}]}`)), nil
		})

		rep, err := CollectFleetSampleReport(t.Context(), b, now)
		require.NoError(t, err)
		assert.Equal(t, []fleet.SampleReading{
			{Figure: fleet.FigureSubscriberSessions, Value: 0},
		}, rep.Samples)
	})

	t.Run("neither l2tp nor pppoe registered omits subscriber-sessions", func(t *testing.T) {
		t.Parallel()
		b := newFakeSampleSourceBackend()
		b.add("show fleet source host", func(context.Context) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"host","readings":[{"figure":"load-1m","unit":"number","value":0.5}]}`)), nil
		})

		rep, err := CollectFleetSampleReport(t.Context(), b, now)
		require.NoError(t, err)
		assert.Equal(t, []fleet.SampleReading{
			{Figure: fleet.FigureLoad1m, Value: 0.5},
		}, rep.Samples)
	})
}

// TestCollectFleetSampleReportDropsMalformedFailedAndTimedOut proves that
// malformed, failing, unauthorized-owner, wrong-unit, out-of-domain, and
// timed-out sources are cleanly skipped without synthesizing zero values and
// without disrupting healthy sources.
//
// VALIDATES: AC-11, AC-13 per-source isolation, validation, and timeout bounds.
// PREVENTS: a broken or hung producer stalling sampling or injecting bad data.
func TestCollectFleetSampleReportDropsMalformedFailedAndTimedOut(t *testing.T) {
	t.Parallel()

	b := newFakeSampleSourceBackend()
	// Healthy host source.
	b.add("show fleet source host", func(context.Context) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"host","readings":[{"figure":"memory-used","unit":"bytes","value":1024}]}`)), nil
	})
	// Malformed: wrong unit + wrong owner figure.
	b.add("show fleet source iface", func(context.Context) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"iface","readings":[{"figure":"interfaces-up","unit":"bytes","value":3}]}`)), nil
	})
	// Malformed: mismatched owner field.
	b.add("show fleet source bgp-peer", func(context.Context) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"host","readings":[{"figure":"cpu-used","unit":"percent","value":10}]}`)), nil
	})
	// Failing source (error response).
	b.add("show fleet source l2tp", func(context.Context) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusError, Error: "l2tp unavailable"}, errors.New("l2tp unavailable")
	})
	// Out-of-domain value (negative count).
	b.add("show fleet source pppoe", func(context.Context) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"pppoe","readings":[{"figure":"subscriber-sessions","unit":"count","value":-1}]}`)), nil
	})
	// Timed-out source (hangs until per-source deadline expires).
	b.add("show fleet source bgp-rib", func(ctx context.Context) (*plugin.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})

	collector := NewFleetSampleCollector(b)
	collector.SetPerSourceTimeout(40 * time.Millisecond)

	now := time.Date(2026, 11, 26, 12, 32, 0, 0, time.UTC)
	report, err := collector.Collect(t.Context(), now)
	require.NoError(t, err)

	// Only the healthy host reading is present; none of the failed/malformed/timed-out sources synthesized zeros.
	assert.Equal(t, []fleet.SampleReading{
		{Figure: fleet.FigureMemoryUsed, Value: 1024},
	}, report.Samples)
}

// TestMergeSourceSnapshotsRejectsDuplicateNonAdditiveOwnership proves that two
// distinct owners cannot claim the same non-additive figure, and a single owner
// cannot emit the same additive figure twice.
//
// VALIDATES: ownership uniqueness guard in mergeSourceSnapshots.
// PREVENTS: non-additive figures being silently overwritten or summed.
func TestMergeSourceSnapshotsRejectsDuplicateNonAdditiveOwnership(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 26, 12, 33, 0, 0, time.UTC)

	t.Run("duplicate non-additive figure across two owners is rejected", func(t *testing.T) {
		t.Parallel()
		rep, err := mergeSourceSnapshots([]*fleet.SourceSnapshot{
			{
				Owner: fleet.SampleOwnerHost,
				Readings: []fleet.SourceReading{
					{Figure: fleet.FigureCPUUsed, Unit: fleet.SampleUnitPercent, Value: 20},
				},
			},
			{
				Owner: fleet.SampleOwnerIface,
				Readings: []fleet.SourceReading{
					{Figure: fleet.FigureCPUUsed, Unit: fleet.SampleUnitPercent, Value: 30},
				},
			},
		}, now)
		require.ErrorIs(t, err, errDuplicateSampleFigureOwner)
		assert.Empty(t, rep.Samples)
	})

	t.Run("duplicate additive figure from same owner is rejected", func(t *testing.T) {
		t.Parallel()
		rep, err := mergeSourceSnapshots([]*fleet.SourceSnapshot{
			{
				Owner: fleet.SampleOwnerL2TP,
				Readings: []fleet.SourceReading{
					{Figure: fleet.FigureSubscriberSessions, Unit: fleet.SampleUnitCount, Value: 5},
				},
			},
			{
				Owner: fleet.SampleOwnerL2TP,
				Readings: []fleet.SourceReading{
					{Figure: fleet.FigureSubscriberSessions, Unit: fleet.SampleUnitCount, Value: 6},
				},
			},
		}, now)
		require.ErrorIs(t, err, errDuplicateSampleFigureOwner)
		assert.Empty(t, rep.Samples)
	})

	t.Run("oversized and unknown-field snapshots rejected before merge", func(t *testing.T) {
		t.Parallel()
		oversized := []byte(`{"owner":"host","readings":[],"pad":"` + strings.Repeat("x", fleet.SampleReportBodyMax) + `"}`)
		_, err := decodeAndValidateSourceSnapshot(fleet.SampleOwnerHost, oversized)
		require.ErrorIs(t, err, errFleetSampleSnapshotTooLarge)

		unknownField := []byte(`{"owner":"host","readings":[],"extra":1}`)
		_, err = decodeAndValidateSourceSnapshot(fleet.SampleOwnerHost, unknownField)
		require.Error(t, err)
	})
}
