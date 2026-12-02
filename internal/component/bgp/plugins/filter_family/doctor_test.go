// Design: docs/architecture/doctor-and-health-checks.md -- doctor tests for bgp-filter-family.
// Related: doctor.go -- bgp-filter-family-instances Stage 1 runtime check (AC-41).
// Related: handler.go -- missing-instance transient event raise and coded Warn logs (AC-41).
// Related: register_doctor_codes.go -- codeDoctorBGPFilterFamilyNoInstance registration.

package filter_family

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type filterDoctorLogBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *filterDoctorLogBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *filterDoctorLogBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureFilterFamilyLogs(t *testing.T) *filterDoctorLogBuf {
	t.Helper()
	buf := &filterDoctorLogBuf{}
	l := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prev := logger
	logger = func() *slog.Logger { return l }
	t.Cleanup(func() { logger = prev })
	return buf
}

type filterTestPublisher struct {
	mu     sync.Mutex
	raises []sdk.Issue
}

func (p *filterTestPublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.raises = append(p.raises, issue)
	return nil
}

func (p *filterTestPublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

func (p *filterTestPublisher) snapshot() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]sdk.Issue(nil), p.raises...)
}

func resetFilterDoctorState(t *testing.T) {
	t.Helper()
	instancesByName.Store(nil)
	referencedFilters.Store(nil)
	filterIssues.Store(nil)
	missingFilterReports.reset()
	t.Cleanup(func() {
		instancesByName.Store(nil)
		referencedFilters.Store(nil)
		filterIssues.Store(nil)
		missingFilterReports.reset()
	})
}

// TestDoctorFilterFamilyCleanAndUnknownCheck proves declaration metadata,
// clean runtime response when healthy, and error response for unknown checks.
//
// VALIDATES: AC-41 check declaration and clean/unknown paths.
// PREVENTS: false positives when no missing references exist or silent acceptance of unknown check names.
func TestDoctorFilterFamilyCleanAndUnknownCheck(t *testing.T) {
	resetFilterDoctorState(t)

	meta := diagnostic.Lookup(codeDoctorBGPFilterFamilyNoInstance)
	require.NotNil(t, meta, "codeDoctorBGPFilterFamilyNoInstance must be registered")
	assert.Equal(t, codeDoctorBGPFilterFamilyNoInstance, meta.Code)

	decls := filterFamilyDoctorDeclarations()
	require.Len(t, decls, 1)
	assert.Equal(t, filterFamilyInstancesDoctorName, decls[0].Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, decls[0].Phase)
	assert.Equal(t, []string{codeDoctorBGPFilterFamilyNoInstance}, decls[0].Codes)

	findings, err := answerDoctorCheck(filterFamilyInstancesDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	_, err = answerDoctorCheck("bgp-filter-family-unknown")
	require.Error(t, err)
	assert.Contains(t, err.Error(), fixFilterFamilyShowDoctor)
}

// TestDoctorFilterFamilyRuntimeCheckReportsMissingChainRefs proves AC-41: the
// Stage 1 runtime check reports every family-filter referenced by global, group,
// or peer chains that instancesByName lacks, ignores defined filters and other
// filter types, and clears when a reload defines the missing instances.
//
// VALIDATES: AC-41 runtime check (filter_family/doctor.go, config.go, config_tx.go).
// PREVENTS: dangling family-filter references silently rejecting every route on a peer.
func TestDoctorFilterFamilyRuntimeCheckReportsMissingChainRefs(t *testing.T) {
	resetFilterDoctorState(t)

	tx := newFamilyConfigTx(acceptingNotifier())
	bgpSection := sdk.ConfigSection{
		Root: configRootBGP,
		Data: `{"bgp":{
			"filter":{"import":{"filters":["bgp-filter-family:Present","prefix-list:Other","BareOther"],"final":"accept"}},
			"peer":{"edge":{"filter":{"import":{"filters":["bgp-filter-family:MissingA"],"final":"accept"}}}},
			"group":{"ix":{
				"filter":{"export":{"filters":["family-filter:MissingB"],"final":"accept"}},
				"peer":{"p1":{"filter":{"export":{"filters":["bgp-filter-family:MissingA"],"final":"accept"}}}}
			}}
		}}`,
	}
	initial := append(familyFilterSection("Present"), bgpSection)
	require.NoError(t, tx.Configure(initial))

	findings, err := answerDoctorCheck(filterFamilyInstancesDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)

	assert.Equal(t, codeDoctorBGPFilterFamilyNoInstance, findings[0].Code)
	assert.Equal(t, filterFamilySeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "MissingA")
	assert.Contains(t, findings[0].Message, "peer edge (import)")
	assert.Contains(t, findings[0].Message, "peer p1 (export)")
	assert.Equal(t, fixShowFamilyFilter, findings[0].Fix)

	assert.Equal(t, codeDoctorBGPFilterFamilyNoInstance, findings[1].Code)
	assert.Equal(t, filterFamilySeverityError, findings[1].Severity)
	assert.Contains(t, findings[1].Message, "MissingB")
	assert.Contains(t, findings[1].Message, "group ix (export)")
	assert.Equal(t, fixShowFamilyFilter, findings[1].Fix)

	// Reload defining the missing instances clears every finding.
	repaired := append(familyFilterSection("Present", "MissingA", "MissingB"), bgpSection)
	require.NoError(t, tx.Verify(repaired))
	require.NoError(t, tx.Apply())

	findings, err = answerDoctorCheck(filterFamilyInstancesDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	// Rollback restores the previous state and findings return.
	require.NoError(t, tx.Rollback())
	findings, err = answerDoctorCheck(filterFamilyInstancesDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)
}

// TestDoctorFilterFamilyMissingInstanceRaisesEventAndLogsCode proves AC-41:
// evaluating a route before configure or against an unknown filter name rejects
// fail-closed, logs Warn carrying doctor-bgp-filter-family-no-instance, and
// raises a rate-limited transient error event through issuequeue.
//
// VALIDATES: AC-41 transient event raise (filter_family/handler.go).
// PREVENTS: missing family-filter instances rejecting routes without alerting show errors / show doctor.
func TestDoctorFilterFamilyMissingInstanceRaisesEventAndLogsCode(t *testing.T) {
	resetFilterDoctorState(t)

	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	prevNow := missingFilterReports.now
	missingFilterReports.now = func() time.Time { return now }
	t.Cleanup(func() { missingFilterReports.now = prevNow })

	logs := captureFilterFamilyLogs(t)
	pub := &filterTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	filterIssues.Store(q)

	// 1. Before configure (instancesByName == nil).
	out := handleFilterUpdate(&sdk.FilterUpdateInput{
		Filter:    "PreConfig",
		Peer:      "192.0.2.1",
		Direction: dirImport,
		Raw:       buildUpdate(mpFlowReachAttr(), nil),
	})
	assert.Equal(t, sdk.FilterReject, out.Action)
	q.Flush()

	issues := pub.snapshot()
	require.Len(t, issues, 1)
	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, codeDoctorBGPFilterFamilyNoInstance, issues[0].Code)
	assert.Equal(t, "PreConfig", issues[0].Subject)
	assert.Contains(t, issues[0].Message, "filter-update before configure")
	assert.Contains(t, issues[0].Message, "192.0.2.1")
	assert.Equal(t, fixShowFamilyFilter, issues[0].Fix)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPFilterFamilyNoInstance)

	// 2. After configure, unknown filter raises once per ReportRaiseWindow.
	setInstances(t, flowInstances())
	out = handleFilterUpdate(&sdk.FilterUpdateInput{
		Filter:    "Nope",
		Peer:      "192.0.2.2",
		Direction: dirImport,
		Raw:       buildUpdate(mpFlowReachAttr(), nil),
	})
	assert.Equal(t, sdk.FilterReject, out.Action)

	// Second call within window is rate-limited on the bus.
	out = handleFilterUpdate(&sdk.FilterUpdateInput{
		Filter:    "Nope",
		Peer:      "192.0.2.2",
		Direction: dirImport,
		Raw:       buildUpdate(mpFlowReachAttr(), nil),
	})
	assert.Equal(t, sdk.FilterReject, out.Action)
	q.Flush()

	issues = pub.snapshot()
	require.Len(t, issues, 2)
	assert.Equal(t, "Nope", issues[1].Subject)
	assert.Contains(t, issues[1].Message, "unknown family-filter")
	assert.Contains(t, logs.String(), "report=rate-limited")

	// Advancing past ReportRaiseWindow permits another event.
	now = now.Add(rpc.ReportRaiseWindow)
	out = handleFilterUpdate(&sdk.FilterUpdateInput{
		Filter:    "Nope",
		Peer:      "192.0.2.2",
		Direction: dirImport,
		Raw:       buildUpdate(mpFlowReachAttr(), nil),
	})
	assert.Equal(t, sdk.FilterReject, out.Action)
	q.Flush()
	assert.Len(t, pub.snapshot(), 3)

	// 3. Known filter raises no event.
	out = handleFilterUpdate(&sdk.FilterUpdateInput{
		Filter:    "NoFlow",
		Peer:      "192.0.2.2",
		Direction: dirImport,
		Raw:       buildUpdate(originAttr, []byte{24, 10, 0, 0}),
	})
	assert.Equal(t, sdk.FilterAccept, out.Action)
	q.Flush()
	assert.Len(t, pub.snapshot(), 3)
}
