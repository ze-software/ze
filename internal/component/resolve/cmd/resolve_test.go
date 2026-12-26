package cmd

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/resolve"
)

// --- requireArg ---

// VALIDATES: requireArg returns the first argument when args is non-empty.
// PREVENTS: Argument parsing failing on valid single-arg input.
func TestRequireArg_Valid(t *testing.T) {
	val, errResp := requireArg([]string{"example.com"}, "hostname")
	assert.Nil(t, errResp)
	assert.Equal(t, "example.com", val)
}

// VALIDATES: requireArg returns error response when args is empty.
// PREVENTS: Missing argument silently succeeding with zero value.
func TestRequireArg_Empty(t *testing.T) {
	val, errResp := requireArg([]string{}, "hostname")
	require.NotNil(t, errResp)
	assert.Equal(t, plugin.StatusError, errResp.Status)
	assert.Contains(t, errResp.Error, "hostname")
	assert.Equal(t, "", val)
}

// VALIDATES: requireArg returns error response when args is nil.
// PREVENTS: Nil slice panic.
func TestRequireArg_Nil(t *testing.T) {
	val, errResp := requireArg(nil, "asn")
	require.NotNil(t, errResp)
	assert.Equal(t, plugin.StatusError, errResp.Status)
	assert.Contains(t, errResp.Error, "asn")
	assert.Equal(t, "", val)
}

// --- requireASN ---

// VALIDATES: requireASN parses valid uint32 ASN values.
// PREVENTS: Valid ASN strings being rejected.
func TestRequireASN_Valid(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want uint32
	}{
		{name: "small ASN", args: []string{"65001"}, want: 65001},
		{name: "zero ASN", args: []string{"0"}, want: 0},
		{name: "max uint32", args: []string{"4294967295"}, want: 4294967295},
		{name: "4-byte ASN", args: []string{"400000"}, want: 400000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asn, errResp := requireASN(tt.args)
			assert.Nil(t, errResp)
			assert.Equal(t, tt.want, asn)
		})
	}
}

// VALIDATES: requireASN returns error for non-numeric input.
// PREVENTS: Non-numeric ASN silently returning zero.
func TestRequireASN_NonNumeric(t *testing.T) {
	asn, errResp := requireASN([]string{"abc"})
	require.NotNil(t, errResp)
	assert.Equal(t, plugin.StatusError, errResp.Status)
	assert.Contains(t, errResp.Error, "invalid ASN")
	assert.Equal(t, uint32(0), asn)
}

// VALIDATES: requireASN returns error for empty args.
// PREVENTS: Missing ASN argument not producing an error.
func TestRequireASN_Empty(t *testing.T) {
	asn, errResp := requireASN([]string{})
	require.NotNil(t, errResp)
	assert.Equal(t, plugin.StatusError, errResp.Status)
	assert.Equal(t, uint32(0), asn)
}

// VALIDATES: requireASN returns error for values exceeding uint32 range.
// PREVENTS: Overflow on ASN larger than 4294967295.
func TestRequireASN_Overflow(t *testing.T) {
	asn, errResp := requireASN([]string{"4294967296"})
	require.NotNil(t, errResp)
	assert.Equal(t, plugin.StatusError, errResp.Status)
	assert.Contains(t, errResp.Error, "invalid ASN")
	assert.Equal(t, uint32(0), asn)
}

// --- errResponse ---

// VALIDATES: errResponse wraps message in StatusError response with nil error.
// PREVENTS: Error responses propagating Go errors that break dispatcher flow.
func TestErrResponse(t *testing.T) {
	resp, err := errResponse("something failed")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "something failed", resp.Error)
}

// --- dnsResult ---

// VALIDATES: dnsResult returns StatusDone with joined records on success.
// PREVENTS: Successful DNS resolution returning error status.
func TestDnsResult_Success(t *testing.T) {
	records := []string{"192.168.1.1", "192.168.1.2"}
	resp, err := dnsResult(records, nil)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, records, m["records"])
}

// VALIDATES: dnsResult returns StatusError when resolveErr is non-nil.
// PREVENTS: DNS resolution errors being swallowed.
func TestDnsResult_Error(t *testing.T) {
	resp, err := dnsResult(nil, errors.New("NXDOMAIN"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "NXDOMAIN", resp.Error)
}

// VALIDATES: dnsResult handles empty record list.
// PREVENTS: Empty DNS response causing panic.
func TestDnsResult_EmptyRecords(t *testing.T) {
	resp, err := dnsResult([]string{}, nil)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Empty(t, m["records"])
}

// VALIDATES: dnsResult handles single record.
// PREVENTS: Single-element join producing unexpected separators.
func TestDnsResult_SingleRecord(t *testing.T) {
	resp, err := dnsResult([]string{"10.0.0.1"}, nil)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	recs, _ := m["records"].([]string)
	assert.Equal(t, []string{"10.0.0.1"}, recs)
}

// --- Nil-resolver guard tests for all 9 handlers ---

// handlerEntry is a table entry for nil-resolver guard tests.
type handlerEntry struct {
	name    string
	handler func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error)
	args    []string // valid args that would succeed with a real resolver
	errMsg  string   // expected error message substring
}

func allHandlers() []handlerEntry {
	return []handlerEntry{
		{name: "dns-a", handler: handleDNSA, args: []string{"example.com"}, errMsg: "DNS resolver not available"},
		{name: "dns-aaaa", handler: handleDNSAAAA, args: []string{"example.com"}, errMsg: "DNS resolver not available"},
		{name: "dns-txt", handler: handleDNSTXT, args: []string{"example.com"}, errMsg: "DNS resolver not available"},
		{name: "dns-ptr", handler: handleDNSPTR, args: []string{"192.168.1.1"}, errMsg: "DNS resolver not available"},
		{name: "cymru-asn-name", handler: handleCymruASNName, args: []string{"65001"}, errMsg: "system asn-lookup zone is not set"},
		{name: "peeringdb-max-prefix", handler: handlePeeringDBMaxPrefix, args: []string{"65001"}, errMsg: "system peeringdb url and source-address are not set"},
		{name: "peeringdb-as-set", handler: handlePeeringDBASSet, args: []string{"65001"}, errMsg: "system peeringdb url and source-address are not set"},
		{name: "irr-expand", handler: handleIRRExpand, args: []string{"AS-SET"}, errMsg: "system irr server and source-address are not set"},
		{name: "irr-prefix", handler: handleIRRPrefix, args: []string{"AS-SET"}, errMsg: "system irr server and source-address are not set"},
	}
}

// VALIDATES: All handlers return error response when resolvers is nil.
// PREVENTS: Nil-pointer dereference when hub has not initialized resolvers.
func TestHandlers_NilResolvers(t *testing.T) {
	// Save and restore the package-level resolvers.
	saved := resolvers
	t.Cleanup(func() { resolvers = saved })

	SetResolvers(nil)

	for _, h := range allHandlers() {
		t.Run(h.name, func(t *testing.T) {
			resp, err := h.handler(nil, commandtest.Args(h.args...))
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, h.errMsg)
		})
	}
}

// VALIDATES: All handlers return error response when resolvers struct has nil fields.
// PREVENTS: Nil-pointer dereference on zero-value Resolvers with individual nil resolvers.
func TestHandlers_ZeroValueResolvers(t *testing.T) {
	saved := resolvers
	t.Cleanup(func() { resolvers = saved })

	SetResolvers(&resolve.Resolvers{})

	for _, h := range allHandlers() {
		t.Run(h.name, func(t *testing.T) {
			resp, err := h.handler(nil, commandtest.Args(h.args...))
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, h.errMsg)
		})
	}
}

// TestRequireASNReadsEveryNotation proves the shared ASN reader behind every
// `resolve` input takes the three RFC 5396 spellings. The method reads each
// spelling of one AS number and compares the value the handlers receive.
//
// VALIDATES: requireASN reads asplain, asdot and asdot+ (AC-1).
// PREVENTS: `resolve cymru asn-name 1.10` failing with "invalid ASN".
func TestRequireASNReadsEveryNotation(t *testing.T) {
	for _, tt := range []struct {
		spelling string
		want     uint32
	}{
		{"65546", 65546},   // asplain
		{"1.10", 65546},    // asdot
		{"0.65001", 65001}, // asdot+, which asdot writes as plain 65001
	} {
		got, errResp := requireASN([]string{tt.spelling})
		assert.Nil(t, errResp, tt.spelling)
		assert.Equal(t, tt.want, got, tt.spelling)
	}

	// A dotted token whose low field overflows names no AS number.
	_, errResp := requireASN([]string{"1.65536"})
	assert.NotNil(t, errResp)
}
