// Design: docs/architecture/doctor-and-health-checks.md -- reverse DNS pipe failure reporting and rate limiting.
// Related: pipe_resolve.go -- ReverseLookup, CodeDoctorResolvePTRFailed.

package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"iter"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type stubPTRResolver struct {
	records []string
	err     error
}

func (s stubPTRResolver) ResolvePTR(string) ([]string, error) {
	return s.records, s.err
}

func countReportErrorsByCode(code string) (int, *report.Issue) {
	errs := report.Errors(0)
	var count int
	var first *report.Issue
	for i := range errs {
		if errs[i].Code == code {
			count++
			if first == nil {
				issue := errs[i]
				first = &issue
			}
		}
	}
	return count, first
}

// TestReverseLookupFailureWarnsAndRaisesDoctorEventOnce verifies that a DNS
// resolver error in ReverseLookup keeps returning "" for upstream rows, logs a
// coded Warn and raises a report-bus event at most once per 1-minute window,
// and stays silent on NXDOMAIN (nil, nil) or success.
//
// VALIDATES: AC-2 -- ReverseLookup reports DNS failures via doctor-resolve-ptr-failed once per minute.
// PREVENTS: DNS resolver outages hiding behind a Debug log or flooding logs on large | resolve tables.
func TestReverseLookupFailureWarnsAndRaisesDoctorEventOnce(t *testing.T) {
	assert.Equal(t, "doctor-resolve-ptr-failed", CodeDoctorResolvePTRFailed)

	t.Run("resolver failure warns and raises once per minute", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		origLog := resolveLog
		var buf bytes.Buffer
		resolveLog = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		t.Cleanup(func() { resolveLog = origLog })

		SetPTRResolver(stubPTRResolver{err: errors.New("no DNS server configured")})
		t.Cleanup(func() { SetPTRResolver(nil) })

		assert.Empty(t, ReverseLookup("192.0.2.10"))
		assert.Empty(t, ReverseLookup("192.0.2.11"))
		assert.Empty(t, ReverseLookup("192.0.2.12"))

		logged := buf.String()
		assert.Contains(t, logged, "level=WARN")
		assert.Equal(t, 1, strings.Count(logged, "level=WARN"), "expected rate-limited single Warn per minute, got:\n"+logged)
		assert.Contains(t, logged, "code=doctor-resolve-ptr-failed")
		assert.Contains(t, logged, `fix="ze show system dns"`)
		assert.Contains(t, logged, "no DNS server configured")

		count, issue := countReportErrorsByCode(CodeDoctorResolvePTRFailed)
		require.Equal(t, 1, count)
		require.NotNil(t, issue)
		assert.Equal(t, "ze show system dns", issue.Fix)
		assert.NotEmpty(t, issue.Message)
	})

	t.Run("nxdomain stays silent", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		origLog := resolveLog
		var buf bytes.Buffer
		resolveLog = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		t.Cleanup(func() { resolveLog = origLog })

		SetPTRResolver(stubPTRResolver{records: nil, err: nil})
		t.Cleanup(func() { SetPTRResolver(nil) })

		assert.Empty(t, ReverseLookup("192.0.2.20"))
		assert.Empty(t, buf.String())
		count, _ := countReportErrorsByCode(CodeDoctorResolvePTRFailed)
		assert.Zero(t, count)
	})

	t.Run("successful lookup returns trimmed name silently", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		origLog := resolveLog
		var buf bytes.Buffer
		resolveLog = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		t.Cleanup(func() { resolveLog = origLog })

		SetPTRResolver(stubPTRResolver{records: []string{"router1.example.net."}})
		t.Cleanup(func() { SetPTRResolver(nil) })

		assert.Equal(t, "router1.example.net", ReverseLookup("192.0.2.30"))
		assert.Empty(t, buf.String())
		count, _ := countReportErrorsByCode(CodeDoctorResolvePTRFailed)
		assert.Zero(t, count)
	})
}

// TestPipeResolveRefusesWithoutDNSClient verifies AC-16: when neither a
// PTRResolver nor a network.DNSClient is registered, ReverseLookupErr returns a
// structured *opererr.Error refusal and `| resolve` refuses both one-shot
// ApplyPipes and streaming applyPipesRecords with the reason and fix without
// consulting net.DefaultResolver.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-16.
// PREVENTS: `| resolve` silently falling back to Go's default resolver.
func TestPipeResolveRefusesWithoutDNSClient(t *testing.T) {
	SetPTRResolver(nil)
	t.Cleanup(func() { SetPTRResolver(nil) })
	restoreDNS := network.RegisterDNSClient(nil)
	t.Cleanup(restoreDNS)

	t.Run("ReverseLookupErr returns structured opererr refusal", func(t *testing.T) {
		name, err := ReverseLookupErr("192.0.2.99")
		assert.Empty(t, name)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T (%v)", err, err)
		assert.Contains(t, opErr.Why(), "DNS servers")
		assert.Contains(t, opErr.Fix(), "set system name-server")
	})

	t.Run("ApplyPipes refuses | resolve with reason and fix", func(t *testing.T) {
		payload := `[{"address":"192.0.2.99"}]`
		ops := []pipeOp{{kind: pipeResolve, addressFields: []string{"address"}}}
		out, msg := ApplyPipes(payload, ops, nil, nil)
		assert.Empty(t, out)
		require.NotEmpty(t, msg)
		assert.Contains(t, msg, "Ze asks only the DNS servers")
		assert.Contains(t, msg, "fix: set system name-server")
	})

	t.Run("applyPipesRecords refuses before pulling records", func(t *testing.T) {
		ResetShapesForTest()
		ResetAddressFieldsForTest()
		t.Cleanup(ResetShapesForTest)
		t.Cleanup(ResetAddressFieldsForTest)
		RegisterShape([]string{"show test"}, ShapeTab)
		RegisterAddressFields([]string{"show test"}, "address")

		pulled := false
		rows := iter.Seq[rpc.Record](func(yield func(rpc.Record) bool) {
			pulled = true
			yield(rpc.Record{Item: json.RawMessage(`{"address":"192.0.2.99"}`)})
		})
		records, _, msg := applyPipesRecords("show test | resolve", []string{"address"}, rows)
		assert.Nil(t, records)
		assert.False(t, pulled, "unconfigured | resolve must refuse before pulling any record")
		require.NotEmpty(t, msg)
		assert.Contains(t, msg, "Ze asks only the DNS servers")
		assert.Contains(t, msg, "fix: set system name-server")
	})

	t.Run("uses registered network.DNSClient when PTRResolver is nil", func(t *testing.T) {
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if qtype == network.DNSTypePTR && name == "99.2.0.192.in-addr.arpa." {
				return []string{"edge99.example.test."}, 60, "NOERROR", nil
			}
			return nil, 0, "NOERROR", nil
		}))
		t.Cleanup(restore)

		name, err := ReverseLookupErr("192.0.2.99")
		require.NoError(t, err)
		assert.Equal(t, "edge99.example.test", name)
	})

	t.Run("ResolveAvailabilityChecker refuses zero-server PTRResolver", func(t *testing.T) {
		stub := &checkingPTRResolver{
			checkErr: network.NoServerError("reverse lookup", network.NoServerSpec{
				Reason: network.NoServerNoneConfiguredOrLearned,
			}),
			names: map[string][]string{"192.0.2.99": {"edge99.example.test."}},
		}
		SetPTRResolver(stub)
		t.Cleanup(func() { SetPTRResolver(nil) })

		payload := `[{"address":"192.0.2.99"}]`
		ops := []pipeOp{{kind: pipeResolve, addressFields: []string{"address"}}}
		out, msg := ApplyPipes(payload, ops, nil, nil)
		assert.Empty(t, out)
		assert.Contains(t, msg, "Ze asks only the DNS servers")
		assert.Contains(t, msg, "fix: set system name-server")

		stub.checkErr = nil
		out, msg = ApplyPipes(payload, ops, nil, nil)
		assert.Empty(t, msg)
		assert.Contains(t, out, "edge99.example.test")
	})
}

type checkingPTRResolver struct {
	checkErr error
	names    map[string][]string
}

func (c *checkingPTRResolver) CheckResolve() error {
	return c.checkErr
}

func (c *checkingPTRResolver) ResolvePTR(addr string) ([]string, error) {
	return c.names[addr], nil
}

func TestStandalonePipeNeedsDNS(t *testing.T) {
	tests := []struct {
		operators string
		wantDNS   bool
		wantErr   bool
	}{
		{operators: "resolve", wantDNS: true},
		{operators: "resolve | json compact", wantDNS: true},
		{operators: "json compact | resolve", wantDNS: true},
		{operators: "json compact", wantDNS: false},
		{operators: "nosuchop", wantDNS: false, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.operators, func(t *testing.T) {
			_, needsDNS, errMsg := ProcessStandalonePipesCheckedWithOptions(tt.operators, RenderOptions{})
			if tt.wantErr {
				assert.NotEmpty(t, errMsg)
			} else {
				assert.Empty(t, errMsg)
			}
			assert.Equal(t, tt.wantDNS, needsDNS)
		})
	}
}
