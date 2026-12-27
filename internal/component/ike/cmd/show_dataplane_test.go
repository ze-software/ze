// VALIDATES: the three `show vpn ipsec dataplane` handlers -- their registration,
// the JSON keys they emit, the one-direction drift comparison, and the rule that
// a dataplane that cannot be read is an ERROR and never an empty table.
// PREVENTS: a dump rendering "no SAs installed" when the truth is that nobody
// asked the kernel.
//
// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- kernel dataplane read surface
// Related: show_dataplane.go -- the handlers these tests drive

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestShowDataplaneRegistered is the wiring test: the three dataplane wire
// methods must reach a non-nil handler through the same registration path the
// CLI dispatches on. A command that is not here is unreachable however complete
// its body is.
func TestShowDataplaneRegistered(t *testing.T) {
	for _, wire := range []string{
		"ze-ike:show-vpn-ipsec-dataplane-sa",
		"ze-ike:show-vpn-ipsec-dataplane-policy",
		"ze-ike:show-vpn-ipsec-dataplane-drift",
	} {
		t.Run(wire, func(t *testing.T) {
			var found bool
			for _, r := range plugindispatch.AllBuiltinRPCs() {
				if r.WireMethod == wire {
					require.NotNil(t, r.Handler, "%s handler must not be nil", wire)
					found = true
				}
			}
			require.True(t, found, "%s not registered via pluginserver.RegisterRPCs", wire)
		})
	}
}

// fakeDataplane is a dataplane whose reads are scripted. It exists so the
// handlers can be driven without a kernel and without CAP_NET_ADMIN.
type fakeDataplane struct {
	sas      []dataplane.SAInfo
	policies []dataplane.PolicyInfo
	saErr    error
	polErr   error
	onSAD    func()
}

func (f *fakeDataplane) RequiresForwardPolicy() bool     { return false }
func (f *fakeDataplane) RequiresPolicyInterface() bool   { return false }
func (f *fakeDataplane) SetPolicyInterface(string) error { return nil }

func (f *fakeDataplane) InstallSA(dataplane.SAParams) error          { return nil }
func (f *fakeDataplane) RemoveSA(uint32, net.IP, uint8) error        { return nil }
func (f *fakeDataplane) InstallPolicy(dataplane.SPParams) error      { return nil }
func (f *fakeDataplane) RemovePolicyParams(dataplane.SPParams) error { return nil }
func (f *fakeDataplane) Close() error                                { return nil }

func (f *fakeDataplane) RemovePolicy(*net.IPNet, *net.IPNet, dataplane.SADir) error { return nil }

func (f *fakeDataplane) ListSAs(uint32) ([]dataplane.SAInfo, error) {
	if f.onSAD != nil {
		f.onSAD()
	}
	return f.sas, f.saErr
}

func (f *fakeDataplane) ListPolicies() ([]dataplane.PolicyInfo, error) {
	return f.policies, f.polErr
}

var fakeBackendSeq int

// useDataplane makes fake the active backend for one test.
func useDataplane(t *testing.T, fake *fakeDataplane) {
	t.Helper()
	fakeBackendSeq++
	name := "test-fake-" + strconv.Itoa(fakeBackendSeq)
	require.NoError(t, dataplane.Register(name, func() (dataplane.Dataplane, error) { return fake, nil }))
	require.NoError(t, dataplane.Load(name))
	t.Cleanup(func() { _ = dataplane.CloseBackend() })
}

// noDataplane clears the active backend for one test.
func noDataplane(t *testing.T) {
	t.Helper()
	require.NoError(t, dataplane.CloseBackend())
}

// usePeerInfo scripts the engine-belief half of the drift comparison.
func usePeerInfo(t *testing.T, peers map[string]engine.PeerInfo) {
	t.Helper()
	// A map value is not addressable, so the identity fields are filled in on a
	// copy and written back. The range is over the keys alone, which keeps the
	// 248-byte copy of PeerInfo inside the body where the write-back needs it.
	for name := range peers {
		info := peers[name]
		if info.ChildInID.SPI == 0 {
			info.ChildInID = dataplane.IdentityOf(info.ChildInSPI, nil, 0, info.ChildIfID)
		}
		if info.ChildOutID.SPI == 0 {
			info.ChildOutID = dataplane.IdentityOf(info.ChildOutSPI, nil, 0, info.ChildIfID)
		}
		peers[name] = info
	}
	old := observeDataplane
	observeDataplane = func() (engine.DataplaneSnapshot, error) {
		dp := dataplane.Get()
		if dp == nil {
			return engine.DataplaneSnapshot{Peers: peers}, dataplane.ErrNotRegistered
		}
		sas, err := dp.ListSAs(0)
		return engine.DataplaneSnapshot{Peers: peers, SAs: sas}, err
	}
	t.Cleanup(func() { observeDataplane = old })
}

func responseMap(t *testing.T, resp *plugin.Response) plugin.Map {
	t.Helper()
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "response data is %T, want plugin.Map", resp.Data)
	return m
}

func rowsOf(t *testing.T, resp *plugin.Response, key string) []map[string]any {
	t.Helper()
	rows, ok := responseMap(t, resp)[key].([]map[string]any)
	require.True(t, ok, "response has no %q rows", key)
	return rows
}

func TestShowDataplaneSARendersFields(t *testing.T) {
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{{
		SPI:               0xc0ffee,
		Src:               net.ParseIP("10.0.0.1"),
		Dst:               net.ParseIP("10.0.0.2"),
		IfID:              7,
		Proto:             50,
		Mode:              dataplane.ModeTunnel,
		ReqID:             42,
		Encryption:        "cbc(aes)",
		EncryptionKeyBits: 256,
		Integrity:         "hmac(sha256)",
		IntegrityKeyBits:  256,
		ReplayWindow:      64,
		BytesCurrent:      4096,
		PacketsCurrent:    12,
		BytesHard:         1 << 40,
		PacketsHard:       9000,
		AddedAt:           time.Unix(1700000000, 0).UTC(),
		UsedAt:            time.Unix(1700000500, 0).UTC(),
	}}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	rows := rowsOf(t, resp, "sas")
	require.Len(t, rows, 1)
	row := rows[0]

	// AC-1 names each of these. The keys are kebab-case to match the existing
	// `show vpn ipsec` style.
	require.Equal(t, uint32(0xc0ffee), row["spi"])
	require.Equal(t, "10.0.0.1", row["src"])
	require.Equal(t, "10.0.0.2", row["dst"])
	require.Equal(t, uint32(7), row["if-id"])
	require.Equal(t, "esp", row["proto"])
	require.Equal(t, "tunnel", row["mode"])
	require.Equal(t, uint32(42), row["reqid"])
	require.Equal(t, "cbc(aes)", row["encryption"])
	require.Equal(t, 256, row["encryption-keybits"])
	require.Equal(t, "hmac(sha256)", row["integrity"])
	require.Equal(t, 256, row["integrity-keybits"])
	require.Equal(t, uint32(64), row["replay-window"])
	require.Equal(t, uint64(4096), row["bytes"])
	require.Equal(t, uint64(12), row["packets"])
	require.Equal(t, uint64(1)<<40, row["bytes-hard"])
	require.Equal(t, uint64(9000), row["packets-hard"])
	require.Equal(t, "2023-11-14T22:13:20Z", row["added-at"])
	require.Equal(t, "2023-11-14T22:21:40Z", row["used-at"])
}

// TestShowDataplaneSARendersOptions pins the per-SA option keys: df-bit and
// dscp-map spelled as the config spells them (copy, clear, or the decimal DSCP),
// and icmp-error-check as a boolean, all from what the backend read back.
// Method: two SAs with opposite options through the handler, so a constant
// rendering or a swapped pair is red.
func TestShowDataplaneSARendersOptions(t *testing.T) {
	fixedZero, err := dataplane.FixedOuterDSCP(0)
	require.NoError(t, err)
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{
		{SPI: 100, OptionsRead: true, Options: dataplane.SAOptions{
			DF: dataplane.DFClear, OuterDSCP: fixedZero, ICMPErrorCheck: true,
		}},
		{SPI: 200, OptionsRead: true, Options: dataplane.SAOptions{
			DF: dataplane.DFCopy, OuterDSCP: dataplane.OuterDSCPCopy, ICMPErrorCheck: false,
		}},
	}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "sas")
	require.Len(t, rows, 2)

	require.Equal(t, true, rows[0]["options-known"])
	require.Equal(t, "clear", rows[0]["df-bit"])
	require.Equal(t, "0", rows[0]["dscp-map"])
	require.Equal(t, true, rows[0]["icmp-error-check"])

	require.Equal(t, true, rows[1]["options-known"])
	require.Equal(t, "copy", rows[1]["df-bit"])
	require.Equal(t, "copy", rows[1]["dscp-map"])
	require.Equal(t, false, rows[1]["icmp-error-check"])
}

// TestShowDataplaneSAOptionsUnknownWhenNotRead is the fail-closed half: a backend
// that did not read the options back leaves OptionsRead false. Copy and false are
// real treatments, so rendering them would report an unread SA as measured. The
// keys stay present and carry null, and options-known says why.
func TestShowDataplaneSAOptionsUnknownWhenNotRead(t *testing.T) {
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{{SPI: 100}}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "sas")
	require.Len(t, rows, 1)

	require.Equal(t, false, rows[0]["options-known"])
	for _, key := range []string{"df-bit", "dscp-map", "icmp-error-check"} {
		require.Contains(t, rows[0], key, "%s must still be present", key)
		require.Nil(t, rows[0][key], "%s must be null, never copy or false, when the options were not read", key)
	}
}

// TestShowDataplaneSAOptionsNullOnTheSideThatCannotCarryThem pins the direction
// rule: the ICMP error payload check rides on the inbound state only, and the DF and
// outer DSCP treatments on the outbound state only, so a direction the dataplane
// recorded (SAInfo.Dir) renders the other side's options null rather than as the
// false or copy zero value. With no recorded direction every option stays as read,
// because the side is not known. Method: the same read options on an inbound, an
// outbound and a direction-less SA, compared key by key.
func TestShowDataplaneSAOptionsNullOnTheSideThatCannotCarryThem(t *testing.T) {
	options := dataplane.SAOptions{DF: dataplane.DFCopy, OuterDSCP: dataplane.OuterDSCPCopy, ICMPErrorCheck: false}
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{
		{SPI: 100, Dir: dataplane.SADirIn, OptionsRead: true, Options: options},
		{SPI: 200, Dir: dataplane.SADirOut, OptionsRead: true, Options: options},
		{SPI: 300, OptionsRead: true, Options: options},
	}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "sas")
	require.Len(t, rows, 3)

	require.Equal(t, "in", rows[0]["direction"])
	require.Nil(t, rows[0]["df-bit"], "an inbound state encapsulates nothing, so it carries no DF treatment")
	require.Nil(t, rows[0]["dscp-map"], "an inbound state encapsulates nothing, so it carries no DSCP treatment")
	require.Equal(t, false, rows[0]["icmp-error-check"])

	require.Equal(t, "out", rows[1]["direction"])
	require.Equal(t, "copy", rows[1]["df-bit"])
	require.Equal(t, "copy", rows[1]["dscp-map"])
	require.Nil(t, rows[1]["icmp-error-check"], "an outbound state receives nothing, so it carries no ICMP check")

	require.Equal(t, "unknown", rows[2]["direction"])
	require.Equal(t, "copy", rows[2]["df-bit"])
	require.Equal(t, "copy", rows[2]["dscp-map"])
	require.Equal(t, false, rows[2]["icmp-error-check"])
}

func TestShowDataplaneSASelectsOneSPI(t *testing.T) {
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{
		{SPI: 100}, {SPI: 200}, {SPI: 300},
	}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeySPI, "200"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	rows := rowsOf(t, resp, "sas")
	require.Len(t, rows, 1)
	require.Equal(t, uint32(200), rows[0]["spi"])
}

// VALIDATES: AC-9 and AC-11 on `show vpn ipsec dataplane sa`: one word after
// the command is the value of its default selector `| limit spi`, written in
// the canonical spelling the ipsec-spi kind answers, and the old `spi <spi>`
// two-word spelling is refused naming the pipe form. Moved from the handler
// half of TestShowDataplaneSASelectsOneSPI, which refused the words as tokens.
// PREVENTS: a typed SPI reaching the handler as an open word, or `0200`
// selecting differently from `200`.
func TestShowDataplaneSADispatcherRewritesSPIShorthand(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show vpn ipsec dataplane sa 200", "show vpn ipsec dataplane sa | limit spi 200"},
		{"show vpn ipsec dataplane sa 0200", "show vpn ipsec dataplane sa | limit spi 200"},
		{"show vpn ipsec dataplane sa | limit spi 0200", "show vpn ipsec dataplane sa | limit spi 200"},
		{"show vpn ipsec dataplane sa 4294967295", "show vpn ipsec dataplane sa | limit spi 4294967295"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		require.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}

	_, err := command.CanonicalLine("show vpn ipsec dataplane sa spi 200")
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal is not an operator error: %v", err)
	require.Equal(t, fixDataplaneSAKindExample, refusal.Fix())
}

// fixDataplaneSAKindExample is the fix the dispatcher writes for a refused
// `show vpn ipsec dataplane sa` line: the pipe form carrying the ipsec-spi
// kind's example SPI (KindExample), so the fix runs when pasted.
const fixDataplaneSAKindExample = "show vpn ipsec dataplane sa | limit spi 256"

// requireSPIKindRefusal asserts that the dispatcher refuses line with the
// ipsec-spi kind's form as the why (RFC 4303 Section 2.1 and the valid range)
// and fixDataplaneSAKindExample as the pasteable correction.
func requireSPIKindRefusal(t *testing.T, line string) {
	t.Helper()
	_, err := command.CanonicalLine(line)
	require.Error(t, err, "%q must be refused", line)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
	require.Contains(t, refusal.Why(), "RFC 4303", "why of %q", line)
	require.Contains(t, refusal.Why(), "1..4294967295", "why of %q", line)
	require.Equal(t, fixDataplaneSAKindExample, refusal.Fix(), "fix of %q", line)
}

// TestShowDataplaneSARejectsSPIZero pins RFC 4303 Section 2.1: SPI 0 is reserved
// and never names an installed SA. Treating it as "every SPI" would make a typo
// look like a successful full dump. The ipsec-spi kind refuses it in the
// dispatcher, typed as a pipe value or as the one-word shorthand, so the
// handler never runs and no row is answered (AC-11; the handler refused it
// before the change).
func TestShowDataplaneSARejectsSPIZero(t *testing.T) {
	requireSPIKindRefusal(t, "show vpn ipsec dataplane sa | limit spi 0")
	requireSPIKindRefusal(t, "show vpn ipsec dataplane sa 0")
}

// TestShowDataplaneSARejectsSPIAboveRange pins the rest of the ipsec-spi form:
// a value over 32 bits, a sign, and a word that is not a decimal number are
// refused by the dispatcher with the form and a pasteable fix.
func TestShowDataplaneSARejectsSPIAboveRange(t *testing.T) {
	for _, raw := range []string{"4294967296", "-1", "+1", "not-a-number"} {
		requireSPIKindRefusal(t, "show vpn ipsec dataplane sa | limit spi "+raw)
	}
	requireSPIKindRefusal(t, "show vpn ipsec dataplane sa 4294967296")
}

// VALIDATES: the ipsec-spi kind's check accepts exactly what the handler's
// strconv.ParseUint(value, 10, 32) with a non-zero test accepted before the
// change, answering the value without leading zeros.
// PREVENTS: the kind and the handler's conversion disagreeing on a value.
func TestIPsecSPIKindCheck(t *testing.T) {
	for value, want := range map[string]string{
		"1": "1", "200": "200", "0200": "200", "4294967295": "4294967295",
	} {
		got, verdict, _ := checkIPsecSPI(value)
		require.Equal(t, command.ValueAccepted, verdict, "%q", value)
		require.Equal(t, want, got, "%q", value)
	}
	for _, value := range []string{"", "0", "00", "4294967296", "-1", "+1", " 1", "1 ", "0x10", "abc"} {
		got, verdict, _ := checkIPsecSPI(value)
		require.Equal(t, command.ValueMalformed, verdict, "%q", value)
		require.Empty(t, got, "%q", value)
	}
}

// VALIDATES: a `| limit spi` value that reached the handler without the
// ipsec-spi check is an internal fault, never a second operator refusal
// (no-layering, AC-11), and it answers no rows.
// PREVENTS: the handler judging the value the kind already judges.
func TestShowDataplaneSAUnjudgedSPIIsInternalFault(t *testing.T) {
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{{SPI: 100}}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeySPI, "0"}},
	}))
	require.Error(t, err)
	require.Nil(t, resp, "an internal fault must carry no rows")
	require.Contains(t, err.Error(), valueKindSPI)
}

func TestShowDataplaneSAAcceptsMaxSPI(t *testing.T) {
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{{SPI: ^uint32(0)}}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeySPI, "4294967295"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	rows := rowsOf(t, resp, "sas")
	require.Len(t, rows, 1)
	require.Equal(t, ^uint32(0), rows[0]["spi"])
}

// TestShowDataplaneUnsupportedBackendIsError is AC-6. A backend that cannot
// enumerate must say so. An empty table would read as "nothing is installed".
func TestShowDataplaneUnsupportedBackendIsError(t *testing.T) {
	useDataplane(t, &fakeDataplane{
		saErr:  dataplane.ErrNotSupported,
		polErr: dataplane.ErrNotSupported,
	})

	for name, handler := range map[string]func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error){
		"sa":     handleShowVPNIPsecDataplaneSA,
		"policy": handleShowVPNIPsecDataplanePolicy,
		"drift":  handleShowVPNIPsecDataplaneDrift,
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := handler(nil, commandtest.Args())
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "cannot enumerate")
			require.Nil(t, resp.Data, "an unsupported backend must not also return rows")
		})
	}
}

// TestShowDataplanePermissionErrorNamesCapability is AC-7's EPERM half. R-2:
// a permission failure reads like a bug unless the message names the capability.
func TestShowDataplanePermissionErrorNamesCapability(t *testing.T) {
	useDataplane(t, &fakeDataplane{saErr: syscall.EPERM, polErr: syscall.EPERM})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "CAP_NET_ADMIN")
	require.Nil(t, resp.Data)
}

// TestShowDataplaneNilBackendIsError is AC-7's other half.
func TestShowDataplaneNilBackendIsError(t *testing.T) {
	noDataplane(t)

	for name, handler := range map[string]func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error){
		"sa":     handleShowVPNIPsecDataplaneSA,
		"policy": handleShowVPNIPsecDataplanePolicy,
		"drift":  handleShowVPNIPsecDataplaneDrift,
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := handler(nil, commandtest.Args())
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "no ipsec dataplane backend is loaded")
			require.Nil(t, resp.Data)
		})
	}
}

func TestShowDataplanePolicyRendersFields(t *testing.T) {
	_, selector, err := net.ParseCIDR("192.168.1.0/24")
	require.NoError(t, err)
	_, remote, err := net.ParseCIDR("192.168.2.0/24")
	require.NoError(t, err)

	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{{
		Src:        selector,
		Dst:        remote,
		SrcPort:    dataplane.AnyPortMatch(),
		DstPort:    dataplane.ExactPortMatch(4500),
		Dir:        dataplane.SADirOut,
		UpperProto: 17,
		Priority:   1000,
		IfID:       3,
		TunnelSrc:  net.ParseIP("10.0.0.1"),
		TunnelDst:  net.ParseIP("10.0.0.2"),
		Mode:       dataplane.ModeTunnel,
		ReqID:      77,
		Owner:      "peer-alpha",
		OwnerKnown: true,
	}}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	rows := rowsOf(t, resp, "policies")
	require.Len(t, rows, 1)
	row := rows[0]

	require.Equal(t, "192.168.1.0/24", row["src"])
	require.Equal(t, "192.168.2.0/24", row["dst"])
	require.Equal(t, "any", row["src-port"])
	require.Equal(t, "4500", row["dst-port"])
	require.Equal(t, "out", row["direction"])
	require.Equal(t, uint8(17), row["upper-proto"])
	require.Equal(t, 1000, row["priority"])
	require.Equal(t, uint32(3), row["if-id"])
	require.Equal(t, "protect", row["action"])
	require.Equal(t, "tunnel", row["mode"])
	require.Equal(t, uint32(77), row["reqid"])
	require.Equal(t, "10.0.0.1", row["tunnel-src"])
	require.Equal(t, "10.0.0.2", row["tunnel-dst"])
	require.Equal(t, "peer-alpha", row["owner"])
	require.Equal(t, true, row["owner-known"])
}

// Partial masks must survive the handler and public renderers without becoming
// exact ports. Exact port zero must also remain distinct from a wildcard.
func TestShowDataplanePolicyPreservesPortMasks(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{
		{
			SrcPort: dataplane.PortMatch{Port: 0x1200, Mask: 0xff00},
			DstPort: dataplane.PortMatch{Port: 0x3401, Mask: 0x00f3},
			Dir:     dataplane.SADirOut,
		},
		{
			SrcPort: dataplane.ExactPortMatch(0),
			DstPort: dataplane.AnyPortMatch(),
			Dir:     dataplane.SADirOut,
		},
		{
			SrcPort: dataplane.PortMatch{Port: 500, Mask: 0},
			DstPort: dataplane.ExactPortMatch(4500),
			Dir:     dataplane.SADirOut,
		},
	}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	want := [][2]string{
		{"4608/0xff00", "13313/0x00f3"},
		{"0", "any"},
		{"any", "4500"},
	}
	rows := rowsOf(t, resp, "policies")
	require.Len(t, rows, len(want))
	for i, ports := range want {
		require.Equal(t, ports[0], rows[i]["src-port"], "policy %d source", i)
		require.Equal(t, ports[1], rows[i]["dst-port"], "policy %d destination", i)
	}

	payload, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	_, renderJSON, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec dataplane policy | json", "")
	require.Empty(t, errMsg)
	var publicRows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(renderJSON(string(payload))), &publicRows))
	require.Len(t, publicRows, len(want))
	for i, ports := range want {
		require.Equal(t, ports[0], publicRows[i]["src-port"], "public policy %d source", i)
		require.Equal(t, ports[1], publicRows[i]["dst-port"], "public policy %d destination", i)
	}

	_, renderTable, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec dataplane policy | table", "")
	require.Empty(t, errMsg)
	table := renderTable(string(payload))
	require.Contains(t, table, "4608/0xff00")
	require.Contains(t, table, "13313/0x00f3")
}

// TestShowDataplanePolicyUnknownOwnerSaysSo is the fail-closed rendering. A
// policy another daemon installed must not print as a blank cell that reads as
// "unowned" (ai/rules/evidence.md).
func TestShowDataplanePolicyUnknownOwnerSaysSo(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{{
		Dir:        dataplane.SADirIn,
		OwnerKnown: false,
	}}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "policies")
	require.Len(t, rows, 1)
	require.Equal(t, "unknown", rows[0]["owner"])
	require.Equal(t, false, rows[0]["owner-known"])
	// A wildcard selector is named, not printed as an empty span.
	require.Equal(t, "any", rows[0]["src"])
	require.Equal(t, "any", rows[0]["dst"])
}

// TestShowDataplanePolicyRendersICMPErrorReturn pins the icmp-error-return key: the
// RFC 4301 Section 6.2 return mapping as the backend read it back from the entry
// (PolicyInfo.ICMPErrorReturn). Method: two entries with opposite flags through the
// handler, so a constant rendering is red either way.
func TestShowDataplanePolicyRendersICMPErrorReturn(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{
		{Dir: dataplane.SADirOut, ICMPErrorReturn: true},
		{Dir: dataplane.SADirIn, ICMPErrorReturn: false},
	}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "policies")
	require.Len(t, rows, 2)
	byDir := map[any]any{rows[0]["direction"]: rows[0]["icmp-error-return"], rows[1]["direction"]: rows[1]["icmp-error-return"]}
	require.Equal(t, true, byDir["out"], "the outbound entry holds the return mapping")
	require.Equal(t, false, byDir["in"], "the inbound entry does not")
}

// TestShowDataplanePolicyRendersICMPErrorYield pins the icmp-error-yield key: whether a
// discard entry lets the RFC 4301 Section 6.2 inbound payload check pass it, as the
// backend read it back (PolicyInfo.ICMPErrorYield), apart from icmp-error-return.
// Method: the catch-all's discard with the flag and an operator discard without it
// through the handler, so a constant rendering, or one that copies icmp-error-return,
// is red.
func TestShowDataplanePolicyRendersICMPErrorYield(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{
		{Dir: dataplane.SADirIn, Action: dataplane.SPActionDiscard, Priority: dataplane.PriorityUnmatched, ICMPErrorYield: true},
		{Dir: dataplane.SADirIn, Action: dataplane.SPActionDiscard, Priority: 1000},
	}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "policies")
	require.Len(t, rows, 2)
	byPriority := map[any]map[string]any{rows[0]["priority"]: rows[0], rows[1]["priority"]: rows[1]}
	catchAll, operator := byPriority[int(dataplane.PriorityUnmatched)], byPriority[1000]
	require.NotNil(t, catchAll, "no row at the catch-all's priority: %v", rows)
	require.NotNil(t, operator, "no row at the operator entry's priority: %v", rows)
	require.Equal(t, true, catchAll["icmp-error-yield"], "the catch-all's inbound discard yields to the payload check")
	require.Equal(t, false, operator["icmp-error-yield"], "an operator discard does not")
	require.Equal(t, false, catchAll["icmp-error-return"], "a discard entry holds no return mapping")
	require.Equal(t, false, operator["icmp-error-return"], "a discard entry holds no return mapping")
}

// TestShowDataplanePolicyRendersICMPErrorPayload pins the icmp-error-payload key:
// whether a forward bypass lets a forwarded ICMP error that arrived on an SA be judged
// by the policy its payload selects (RFC 4301 Section 5.2, step 4), as the backend read
// it back (PolicyInfo.ICMPErrorPayload), apart from icmp-error-yield and
// icmp-error-return. Method: two forward bypasses through the handler, one with the
// flag and one without, neither carrying yield or return, so a constant rendering, or
// one that copies icmp-error-yield or icmp-error-return, is red.
func TestShowDataplanePolicyRendersICMPErrorPayload(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{
		{Dir: dataplane.SADirFwd, Action: dataplane.SPActionBypass, Priority: 1000, ICMPErrorPayload: true},
		{Dir: dataplane.SADirFwd, Action: dataplane.SPActionBypass, Priority: 2000},
	}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "policies")
	require.Len(t, rows, 2)
	byPriority := map[any]map[string]any{rows[0]["priority"]: rows[0], rows[1]["priority"]: rows[1]}
	gate, plain := byPriority[1000], byPriority[2000]
	require.NotNil(t, gate, "no row at the flagged bypass's priority: %v", rows)
	require.NotNil(t, plain, "no row at the plain bypass's priority: %v", rows)
	require.Equal(t, true, gate["icmp-error-payload"], "the flagged forward bypass lets the payload judge the error")
	require.Equal(t, false, plain["icmp-error-payload"], "a forward bypass without the flag does not")
	require.Equal(t, false, gate["icmp-error-yield"], "a bypass entry holds no discard yield")
	require.Equal(t, false, plain["icmp-error-yield"], "a bypass entry holds no discard yield")
	require.Equal(t, false, gate["icmp-error-return"], "a forward bypass holds no return mapping")
	require.Equal(t, false, plain["icmp-error-return"], "a forward bypass holds no return mapping")
}

func TestShowDataplanePolicyBypassRendersAsBypass(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{{
		Dir:    dataplane.SADirOut,
		Action: dataplane.SPActionBypass,
	}}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	rows := rowsOf(t, resp, "policies")
	require.Equal(t, "bypass", rows[0]["action"],
		"a bypass policy passes traffic in the clear; reporting it as protect would say the opposite")
}

// TestShowDataplanePolicyNamesSPDAndRole is AC-9 of spec-ipsec-spd-selection: every
// row names the SPD that holds it and the job Ze installed it for, beside its
// interface index, and every key the listing carried before is still there. A row Ze
// did not install reads role "unknown", never blank, and an if_id no bound interface
// has is named by its number rather than shown as the node-wide SPD. Method: a
// scripted dataplane returns one row per SPD kind and one foreign row, and the test
// reads the handler's rows and their public JSON rendering.
func TestShowDataplanePolicyNamesSPDAndRole(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{
		{Dir: dataplane.SADirOut, Action: dataplane.SPActionDiscard, Role: dataplane.PolicyRoleCatchAll},
		{Dir: dataplane.SADirFwd, Action: dataplane.SPActionBypass, IfIndex: 12, Role: dataplane.PolicyRoleInterfaceExemption},
		{Dir: dataplane.SADirIn, Action: dataplane.SPActionDiscard, IfID: 7, SPDInterface: "xfrm0", Role: dataplane.PolicyRoleInterfaceCatchAll},
		{Dir: dataplane.SADirOut, IfID: 7, SPDInterface: "xfrm0", Owner: "peer-a", OwnerKnown: true, Role: dataplane.PolicyRoleChildSA},
		{Dir: dataplane.SADirOut, IfID: 9},
	}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	rows := rowsOf(t, resp, "policies")
	want := []struct {
		spd, role string
		ifIndex   int
	}{
		{"node", "catch-all", 0},
		{"node", "interface-exemption", 12},
		{"xfrm0", "interface-catch-all", 0},
		{"xfrm0", "child-sa", 0},
		{"if-id 9", "unknown", 0},
	}
	require.Len(t, rows, len(want))
	existing := []string{
		"src", "dst", "src-port", "dst-port", "direction", "upper-proto", "priority",
		"if-id", "action", "mode", "reqid", "tunnel-src", "tunnel-dst", "owner", "owner-known",
	}
	for i, w := range want {
		require.Equal(t, w.spd, rows[i]["spd"], "row %d spd", i)
		require.Equal(t, w.role, rows[i]["role"], "row %d role", i)
		require.Equal(t, w.ifIndex, rows[i]["if-index"], "row %d if-index", i)
		for _, key := range existing {
			require.Contains(t, rows[i], key, "row %d lost the %q key", i, key)
		}
	}

	payload, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	_, renderJSON, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec dataplane policy | json", "")
	require.Empty(t, errMsg)
	var publicRows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(renderJSON(string(payload))), &publicRows))
	require.Len(t, publicRows, len(want))
	require.Equal(t, "unknown", publicRows[4]["role"], "a foreign row must read unknown, never blank")
	require.Equal(t, "if-id 9", publicRows[4]["spd"])
}

// TestShowDataplanePolicyNamesSocketRows proves AC-20: the per-socket rows the
// backend reads from the dump render with their own direction, SPD socket, and the
// role that tells Ze's ESP form reader from another process's override.
//
// VALIDATES: policyInfoToMap and policyDirName over PerSocket rows.
// PREVENTS: socket rows listed with direction unknown, or as node SPD entries.
func TestShowDataplanePolicyNamesSocketRows(t *testing.T) {
	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{
		{Dir: dataplane.SADirIn, Action: dataplane.SPActionBypass, Priority: dataplane.PriorityESPFormSocket, PerSocket: true, Role: dataplane.PolicyRoleESPFormSocket},
		{Dir: dataplane.SADirOut, Action: dataplane.SPActionBypass, PerSocket: true, Role: dataplane.PolicyRoleSocketOverride},
		{Dir: dataplane.SADirFwd, Action: dataplane.SPActionBypass, PerSocket: true, Role: dataplane.PolicyRoleSocketOverride},
	}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	rows := rowsOf(t, resp, "policies")
	want := []struct{ direction, role string }{
		{"in", "esp-form-socket"},
		{"out", "socket-override"},
		{"fwd", "socket-override"},
	}
	require.Len(t, rows, len(want))
	for i, w := range want {
		require.Equal(t, w.direction, rows[i]["direction"], "row %d direction", i)
		require.Equal(t, "socket", rows[i]["spd"], "row %d spd", i)
		require.Equal(t, w.role, rows[i]["role"], "row %d role", i)
	}
}

// TestDriftCleanReportsNothing is AC-4.
func TestDriftCleanReportsNothing(t *testing.T) {
	usePeerInfo(t, map[string]engine.PeerInfo{
		"peer-alpha": {PeerName: "peer-alpha", HasChild: true, ChildInSPI: 100, ChildOutSPI: 200},
	})

	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{{SPI: 100}, {SPI: 200}}})

	resp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	require.Empty(t, rowsOf(t, resp, "drift"))
}

// TestDriftReportsMissingSPI is AC-3: the engine believes an SPI the kernel does
// not hold, so the command names peer, SPI and direction, and exits non-zero.
func TestDriftReportsMissingSPI(t *testing.T) {
	usePeerInfo(t, map[string]engine.PeerInfo{
		"peer-alpha": {PeerName: "peer-alpha", HasChild: true, ChildInSPI: 100, ChildOutSPI: 200},
	})

	// The kernel holds the inbound SA only. The outbound one is gone.
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{{SPI: 100}}})

	resp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status,
		"drift must exit non-zero so a script can test it")
	require.Contains(t, resp.Error, "peer-alpha")
	require.Contains(t, resp.Error, "outbound")
	require.Contains(t, resp.Error, "200")
	require.NotContains(t, resp.Error, "inbound",
		"the inbound SA is present, so it is not drift")
}

// TestDriftSilentDuringRekeyWindow is R-3, and it is the reason the comparison
// runs in one direction only.
//
// RFC 7296 Section 2.8: the old and the new Child SA coexist until the old one
// is deleted. The kernel therefore holds SPIs the engine no longer names, and a
// set-EQUALITY comparison would report drift on every rekey.
func TestDriftSilentDuringRekeyWindow(t *testing.T) {
	usePeerInfo(t, map[string]engine.PeerInfo{
		"peer-alpha": {PeerName: "peer-alpha", HasChild: true, ChildInSPI: 300, ChildOutSPI: 400},
	})

	// Both the retired pair (100/200) and the replacement pair (300/400) are in
	// the kernel, which is what a rekey window looks like.
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{
		{SPI: 100}, {SPI: 200}, {SPI: 300}, {SPI: 400},
	}})

	resp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status,
		"a kernel that holds MORE than the engine expects is a rekey window, not drift")
	require.Empty(t, rowsOf(t, resp, "drift"))
}

// TestDriftIgnoresPeersWithNoChild keeps a peer whose IKE SA is up but whose
// Child SA has not been negotiated out of the report. It has no SPI to miss.
func TestDriftIgnoresPeersWithNoChild(t *testing.T) {
	usePeerInfo(t, map[string]engine.PeerInfo{
		"peer-alpha": {PeerName: "peer-alpha", HasChild: false, ChildInSPI: 100},
	})

	useDataplane(t, &fakeDataplane{sas: nil})

	resp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
}

// TestDriftNamesEveryDriftingPeer proves the message carries every finding, not
// just the first. The dispatcher discards Data on an error response, so a fact
// missing from the message is a fact the operator never sees.
func TestDriftNamesEveryDriftingPeer(t *testing.T) {
	usePeerInfo(t, map[string]engine.PeerInfo{
		"peer-alpha": {PeerName: "peer-alpha", HasChild: true, ChildInSPI: 100, ChildOutSPI: 200},
		"peer-beta":  {PeerName: "peer-beta", HasChild: true, ChildInSPI: 300, ChildOutSPI: 400},
	})

	useDataplane(t, &fakeDataplane{sas: nil})

	resp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	for _, want := range []string{"peer-alpha", "peer-beta", "100", "200", "300", "400"} {
		require.Contains(t, resp.Error, want)
	}
	require.Equal(t, 1, strings.Count(resp.Error, "ipsec dataplane drift"),
		"one summary line, then one clause per finding")
}

// TestSAToMapCarriesCounters is AC-8: the `show vpn ipsec` child-sa object
// reports the byte and packet counters its YANG description has advertised since
// 2026-06-03, sourced from the kernel SAD.
func TestSAToMapCarriesCounters(t *testing.T) {
	peers := map[string]engine.PeerInfo{
		"peer-alpha": {
			PeerName:    "peer-alpha",
			HasChild:    true,
			ChildInSPI:  100,
			ChildOutSPI: 200,
			ChildInID:   dataplane.IdentityOf(100, nil, 0, 0),
			ChildOutID:  dataplane.IdentityOf(200, nil, 0, 0),
		},
	}
	kernel := sadCounters{known: true, byID: map[dataplane.SAIdentity]dataplane.SAInfo{
		{SPI: 100}: {SPI: 100, BytesCurrent: 4096, PacketsCurrent: 12},
		{SPI: 200}: {SPI: 200, BytesCurrent: 8192, PacketsCurrent: 24},
	}}

	row := saToMap(&engine.SA{PeerName: "peer-alpha", State: engine.StateEstablished},
		time.Now(), peers, kernel)

	child, ok := row["child-sa"].(map[string]any)
	require.True(t, ok, "no child-sa object")
	require.Equal(t, uint64(4096), child["bytes-in"])
	require.Equal(t, uint64(12), child["packets-in"])
	require.Equal(t, uint64(8192), child["bytes-out"])
	require.Equal(t, uint64(24), child["packets-out"])
	require.Equal(t, true, child["counters-known"])
}

// TestSAToMapCountersUnknownWhenSADUnreadable is the fail-closed half of AC-8.
//
// The noop backend and an unprivileged process both leave the SAD unreadable.
// Reporting zero there would say the tunnel has carried no traffic, which is a
// wrong answer rather than a missing one (ai/rules/evidence.md). The keys stay
// present and carry null, and counters-known says why.
func TestSAToMapCountersUnknownWhenSADUnreadable(t *testing.T) {
	peers := map[string]engine.PeerInfo{
		"peer-alpha": {PeerName: "peer-alpha", HasChild: true, ChildInSPI: 100, ChildOutSPI: 200},
	}

	row := saToMap(&engine.SA{PeerName: "peer-alpha", State: engine.StateEstablished},
		time.Now(), peers, sadCounters{})

	child, ok := row["child-sa"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, false, child["counters-known"])
	for _, key := range []string{"bytes-in", "bytes-out", "packets-in", "packets-out"} {
		require.Contains(t, child, key, "%s must still be present", key)
		require.Nil(t, child[key], "%s must be null, never 0, when the SAD could not be read", key)
	}
}

// TestSAToMapCountersUnknownWhenSPIAbsent covers the drift case: the SAD was
// read, and it does not hold this child's SPI. The counters are unknown for that
// SA specifically, and zero would claim it carried nothing.
func TestSAToMapCountersUnknownWhenSPIAbsent(t *testing.T) {
	peers := map[string]engine.PeerInfo{
		"peer-alpha": {PeerName: "peer-alpha", HasChild: true, ChildInSPI: 100, ChildOutSPI: 200,
			ChildInID: dataplane.IdentityOf(100, nil, 0, 0), ChildOutID: dataplane.IdentityOf(200, nil, 0, 0)},
	}
	kernel := sadCounters{known: true, byID: map[dataplane.SAIdentity]dataplane.SAInfo{
		{SPI: 100}: {SPI: 100, BytesCurrent: 4096, PacketsCurrent: 12},
	}}

	row := saToMap(&engine.SA{PeerName: "peer-alpha", State: engine.StateEstablished},
		time.Now(), peers, kernel)

	child, ok := row["child-sa"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, uint64(4096), child["bytes-in"])
	require.Nil(t, child["bytes-out"], "the kernel does not hold the outbound SPI, so its counter is unknown")
	require.Nil(t, child["packets-out"])
	require.Equal(t, true, child["counters-known"],
		"the SAD WAS read; an SPI missing from it is drift, not an unread dataplane")
}

// TestReadSADCountersUnreadableIsNotKnown drives readSADCounters itself, which
// is where the dump error is classified.
//
// Without this the error arm is unreachable from a test: an unreadable SAD and a
// successfully-read empty SAD both produce no counters, so the two are
// indistinguishable downstream. They are NOT the same answer, and `known` is
// what keeps them apart.
func TestReadSADCountersUnreadableIsNotKnown(t *testing.T) {
	useDataplane(t, &fakeDataplane{saErr: dataplane.ErrNotSupported})
	_, counters := readSADCounters()
	require.False(t, counters.known,
		"a dump that failed must not be recorded as a successful read of an empty SAD")

	useDataplane(t, &fakeDataplane{sas: nil})
	_, counters = readSADCounters()
	require.True(t, counters.known,
		"a dump that succeeded and returned nothing IS a known, empty SAD")
}

func TestReadSADCountersNoBackendIsNotKnown(t *testing.T) {
	noDataplane(t)
	_, counters := readSADCounters()
	require.False(t, counters.known)
}

// TestDataplaneReadErrorKeepsCausesDistinct proves the three failure causes do
// not collapse into one message. An operator fixes each differently.
func TestDataplaneReadErrorKeepsCausesDistinct(t *testing.T) {
	unsupported := dataplaneReadError("SAD", dataplane.ErrNotSupported)
	perm := dataplaneReadError("SAD", syscall.EPERM)
	other := dataplaneReadError("SAD", errors.New("netlink socket closed"))

	require.Contains(t, unsupported.Error, "cannot enumerate")
	require.Contains(t, perm.Error, "CAP_NET_ADMIN")
	require.Contains(t, other.Error, "netlink socket closed")
	require.NotContains(t, other.Error, "CAP_NET_ADMIN")
	require.NotContains(t, unsupported.Error, "CAP_NET_ADMIN")
}

// TestDataplaneReadErrorNamesTheKernelAnswer proves a refused read is read by the
// kernel's errno, as engine.XFRMRequestCause classifies it: EPERM names the
// capability and its remedy, EACCES a security module and the journal command with
// no capability, EPROTONOSUPPORT a kernel without CONFIG_XFRM_USER, and any other
// answer neither.
//
// VALIDATES: dataplaneReadError's default branch over each class.
// PREVENTS: an EACCES, which a security module answers and no capability changes,
// reported as a missing CAP_NET_ADMIN.
func TestDataplaneReadErrorNamesTheKernelAnswer(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		contains []string
		absent   []string
	}{
		{"EPERM", fmt.Errorf("xfrm: state list: %w", syscall.EPERM), []string{"lacks CAP_NET_ADMIN", "to fix it: "}, []string{"security module", "CONFIG_XFRM_USER"}},
		{"EACCES", fmt.Errorf("xfrm: state list: %w", syscall.EACCES), []string{"security module", "journalctl", "then run the command again"}, []string{"CAP_NET_ADMIN"}},
		{"EPROTONOSUPPORT", fmt.Errorf("xfrm: state list: %w", syscall.EPROTONOSUPPORT), []string{"built without CONFIG_XFRM_USER", "boot a kernel"}, []string{"CAP_NET_ADMIN"}},
		{"EINVAL", fmt.Errorf("xfrm: state list: %w", syscall.EINVAL), []string{"the error is the only account", "remove the cause the error names, then run the command again"}, []string{"CAP_NET_ADMIN", "journalctl"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := dataplaneReadError("SAD", tc.err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "cannot read the SAD")
			require.Contains(t, resp.Error, tc.err.Error())
			for _, want := range tc.contains {
				require.Contains(t, resp.Error, want)
			}
			for _, other := range tc.absent {
				require.NotContains(t, resp.Error, other)
			}
		})
	}
}

// The same SPI on another destination must keep its own counters and cannot
// conceal deletion of the expected state.
func TestShowIPsecSameSPIKeepsCountersAndDriftSeparate(t *testing.T) {
	local := net.ParseIP("192.0.2.1")
	remote := net.ParseIP("192.0.2.2")
	other := net.ParseIP("192.0.2.3")
	usePeerInfo(t, map[string]engine.PeerInfo{
		"peer-alpha": {
			HasChild: true, ChildInSPI: 100, ChildOutSPI: 200, ChildIfID: 7,
			ChildInID:  dataplane.IdentityOf(100, local, dataplane.ProtoESP, 7),
			ChildOutID: dataplane.IdentityOf(200, remote, dataplane.ProtoESP, 7),
		},
	})
	table := engine.NewSATable()
	table.Insert(&engine.SA{PeerName: "peer-alpha", State: engine.StateEstablished})
	engine.SetActiveTableForTest(table)
	t.Cleanup(func() { engine.SetActiveTableForTest(nil) })
	fake := &fakeDataplane{sas: []dataplane.SAInfo{
		{SPI: 100, Dst: local.To4(), Proto: dataplane.ProtoESP, IfID: 7},
		{SPI: 200, Dst: remote.To4(), Proto: dataplane.ProtoESP, IfID: 7, BytesCurrent: 4096, PacketsCurrent: 12},
		{SPI: 200, Dst: other, Proto: dataplane.ProtoESP, IfID: 7, BytesCurrent: 8192, PacketsCurrent: 24},
	}}
	useDataplane(t, fake)
	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	child, ok := rowsOf(t, resp, "sas")[0]["child-sa"].(map[string]any)
	require.True(t, ok, "no child-sa object")
	require.Equal(t, uint64(4096), child["bytes-out"])
	require.Equal(t, uint64(12), child["packets-out"])
	require.Equal(t, uint64(0), child["bytes-in"], "a measured zero remains numeric")
	require.Equal(t, true, child["counters-known"])

	fake.sas = append(fake.sas[:1], fake.sas[2])
	resp, err = handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	child, ok = rowsOf(t, resp, "sas")[0]["child-sa"].(map[string]any)
	require.True(t, ok, "no child-sa object")
	require.Nil(t, child["bytes-out"])
	require.Nil(t, child["packets-out"])
	require.Equal(t, true, child["counters-known"], "the missing SA was observed")
	resp, err = handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "peer-alpha")
	require.Contains(t, resp.Error, "outbound")
	require.NotContains(t, resp.Error, "inbound")
}

// A roster publication inside ListSAs exercises the real engine observation
// guard through the CLI. Raw readback remains available during the transition.
func TestDriftRejectsGenerationChangeDuringDump(t *testing.T) {
	engine.SetActivePeersForTest(nil)
	t.Cleanup(func() { engine.SetActivePeersForTest(nil) })
	fake := &fakeDataplane{
		sas:   []dataplane.SAInfo{{SPI: 100, Proto: dataplane.ProtoESP}},
		onSAD: func() { engine.SetActivePeersForTest(nil) },
	}
	useDataplane(t, fake)
	resp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.NotContains(t, resp.Error, "ipsec dataplane drift:")
	_, counters := readSADCounters()
	require.False(t, counters.known)
	resp, err = handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	require.Equal(t, uint32(100), rowsOf(t, resp, "sas")[0]["spi"])
}

// TestShowDataplaneSARendersESN pins `esn` readback on `show vpn ipsec dataplane sa`
// across inbound and outbound ESN SAs and non-ESN SAs in raw maps, `| json`,
// `| text`, `| table`, `| select`, and `| limit spi`.
//
// VALIDATES: spec-ipsec-12-esn User Story 3 — SAInfo.ESN renders as boolean `esn`
// (true and false) in both structured JSON and text/table columns without breaking
// the command payload contract or pipe selectors.
// PREVENTS: dataplane ESN readback being dropped before reaching CLI output or
// defaulting to false when SAInfo.ESN is true.
func TestShowDataplaneSARendersESN(t *testing.T) {
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{
		{
			SPI:          100,
			Src:          net.ParseIP("192.0.2.2"),
			Dst:          net.ParseIP("192.0.2.1"),
			Proto:        dataplane.ProtoESP,
			Mode:         dataplane.ModeTunnel,
			Dir:          dataplane.SADirIn,
			Encryption:   "rfc4106(gcm(aes))",
			ReplayWindow: 64,
			ESN:          true,
		},
		{
			SPI:          200,
			Src:          net.ParseIP("192.0.2.1"),
			Dst:          net.ParseIP("192.0.2.2"),
			Proto:        dataplane.ProtoESP,
			Mode:         dataplane.ModeTunnel,
			Dir:          dataplane.SADirOut,
			Encryption:   "rfc4106(gcm(aes))",
			ReplayWindow: 0,
			ESN:          true,
		},
		{
			SPI:          300,
			Src:          net.ParseIP("192.0.2.3"),
			Dst:          net.ParseIP("192.0.2.1"),
			Proto:        dataplane.ProtoESP,
			Mode:         dataplane.ModeTunnel,
			Dir:          dataplane.SADirIn,
			Encryption:   "cbc(aes)",
			Integrity:    "hmac(sha256)",
			ReplayWindow: 64,
			ESN:          false,
		},
	}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	rows := rowsOf(t, resp, jsonKeySAs)
	require.Len(t, rows, 3)
	require.Equal(t, true, rows[0][jsonKeyESN], "inbound ESN SA must report esn=true")
	require.Equal(t, true, rows[1][jsonKeyESN], "outbound ESN SA with replay-window 0 must report esn=true")
	require.Equal(t, false, rows[2][jsonKeyESN], "non-ESN SA must report esn=false")

	payload, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVPNIPsecDataplaneSA, payload)

	// Verify `| json` pipe output carries exact boolean esn values.
	_, renderJSON, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec dataplane sa | json", "")
	require.Empty(t, errMsg)
	var jsonRows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(renderJSON(string(payload))), &jsonRows))
	require.Len(t, jsonRows, 3)
	require.Equal(t, true, jsonRows[0][jsonKeyESN])
	require.Equal(t, true, jsonRows[1][jsonKeyESN])
	require.Equal(t, false, jsonRows[2][jsonKeyESN])

	// Verify `| text` and `| table` render the declared esn column cleanly.
	_, renderText, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec dataplane sa | select spi esn | text", "")
	require.Empty(t, errMsg)
	textOut := renderText(string(payload))
	require.Contains(t, textOut, jsonKeyESN)
	require.Contains(t, textOut, "100")
	require.Contains(t, textOut, "200")
	require.Contains(t, textOut, "300")
	for _, wantPair := range []struct {
		spi string
		esn string
	}{
		{"100", "true"},
		{"200", "true"},
		{"300", "false"},
	} {
		var matched bool
		for line := range strings.SplitSeq(textOut, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[0] == wantPair.spi && fields[1] == wantPair.esn {
				matched = true
				break
			}
		}
		require.True(t, matched, "expected %s %s row in text output:\n%s", wantPair.spi, wantPair.esn, textOut)
	}

	_, renderTable, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec dataplane sa | table", "")
	require.Empty(t, errMsg)
	tableOut := renderTable(string(payload))
	require.Contains(t, tableOut, jsonKeyESN)
	require.Contains(t, tableOut, "true")
	require.Contains(t, tableOut, "false")

	// Verify `| limit spi` preserves esn=true and esn=false.
	for spi, wantESN := range map[string]bool{"200": true, "300": false} {
		filteredResp, filterErr := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeySPI, spi}},
		}))
		require.NoError(t, filterErr)
		require.Equal(t, plugin.StatusDone, filteredResp.Status)
		filteredRows := rowsOf(t, filteredResp, jsonKeySAs)
		require.Len(t, filteredRows, 1)
		require.Equal(t, wantESN, filteredRows[0][jsonKeyESN], "spi %s esn", spi)
	}
}
