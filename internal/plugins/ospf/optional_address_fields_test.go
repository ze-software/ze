// Design: docs/architecture/cli/output-and-pipes.md -- nested address fields
// Related: te_show.go, sr_snapshot.go, spf_explain_view.go

package ospf

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: AC-1, SPF and segment routing expose prefixes but no host
// addresses for reverse DNS or origin lookups.
// PREVENTS: help offering an operation that can never decorate a value.
func TestOSPFStage4PrefixOnlyPipes(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	for _, cmd := range []string{cmdShowSPF, cmdShowIPv6SPF, cmdShowSegmentRouting, cmdShowIPv6SegmentRouting} {
		operations := command.PipeOperationsForCommand(cmd)
		for _, name := range []string{"resolve", "origin"} {
			t.Run(cmd+" | "+name, func(t *testing.T) {
				for _, op := range operations {
					if op.Name == name {
						t.Errorf("help offers | %s without a host address", name)
					}
				}
				line, err := command.ReadDispatchLine(cmd + " | " + name)
				if err != nil {
					t.Fatal(err)
				}
				err = line.ResidualRefusal()
				if err == nil {
					t.Fatalf("accepted | %s without a host address", name)
				}
				want := name + " cannot apply here: no field of this command's answer is declared to hold an IP address"
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q does not contain %q", err, want)
				}
			})
		}
	}
}

// Check nested addresses and prefixes in a populated answer alongside
// the bare, filtered or empty answer under test.
func assertOSPFStage4Payload(t *testing.T, cmd string, raw []byte) {
	t.Helper()
	var optional []string
	var populated []byte
	switch cmd {
	case cmdShowTEDatabase:
		optional = []string{"address", "local-addresses", "remote-addresses", "remote-asbr-ipv4", "remote-asbr-ipv6"}
		populated = stage4DatabaseAddresses(t, cmd)
	case cmdShowDatabase:
		optional = []string{"router-address", "local-addresses", "remote-addresses", "remote-asbr-ipv4", "remote-asbr-ipv6", "prefix"}
		populated = stage4DatabaseAddresses(t, cmd)
	case cmdShowSegmentRouting, cmdShowIPv6SegmentRouting:
		populated = stage4SegmentAddresses(t, cmd)
		assertStage4SegmentPrefix(t, cmd, populated)
	case cmdShowSPF:
		eng := rfc3623PendingEngine(t)
		eng.spf.Run()
		populated = execOSPFStage4JSON(t, eng, nil, nil, cmd, []sdk.PipeOperation{{Name: ospfPipeRecursive}})
		assertStage4SPFPrefixes(t, populated, rfc3623PendingRoute.String())
	case cmdShowIPv6SPF:
		synctest.Test(t, func(t *testing.T) {
			set := twoAFViewSet(t)
			populated = execOSPFStage4JSON(t, set.engines[afIPv6Unicast], nil, set, cmd, []sdk.PipeOperation{{Name: ospfPipeRecursive}})
		})
		assertStage4SPFPrefixes(t, populated, twoAFRouteIPv4, twoAFRouteIPv6)
	case cmdShowRIBProvider:
		optional = []string{"backup"}
		var err error
		populated, err = json.Marshal(ribProviderAnswer(ospfRibTestSources(), &ribProviderQuery{fastReroute: true}))
		if err != nil {
			t.Fatal(err)
		}
	default:
		commandtest.AssertCommandPayloadContract(t, cmd, raw)
		return
	}
	for _, problem := range commandtest.CheckCommandPayloadVariants(cmd, optional, populated, raw) {
		t.Errorf("%s payload contract violation: %s", cmd, problem)
	}
}

func assertStage4SPFPrefixes(t *testing.T, raw []byte, want ...string) {
	t.Helper()
	var answer struct {
		Explain []struct {
			Prefixes []struct {
				Prefix string `json:"prefix"`
			} `json:"prefixes"`
		} `json:"explain"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, view := range answer.Explain {
		for _, entry := range view.Prefixes {
			got = append(got, entry.Prefix)
		}
	}
	for _, prefix := range want {
		if !slices.Contains(got, prefix) {
			t.Errorf("SPF explanation prefixes %v do not include %s", got, prefix)
		}
	}
}

func assertStage4SegmentPrefix(t *testing.T, cmd string, raw []byte) {
	t.Helper()
	type segmentView struct {
		PrefixSIDs []struct {
			Prefix string `json:"prefix"`
		} `json:"prefix-sids"`
	}
	var view segmentView
	want := "192.0.2.111/32"
	if cmd == cmdShowIPv6SegmentRouting {
		var answer struct {
			Instances []segmentView `json:"instances"`
		}
		if err := json.Unmarshal(raw, &answer); err != nil {
			t.Fatal(err)
		}
		if len(answer.Instances) != 1 {
			t.Fatalf("got %d segment routing instances, want 1", len(answer.Instances))
		}
		view = answer.Instances[0]
		want = "2001:db8::111/128"
	} else if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if len(view.PrefixSIDs) != 1 {
		t.Fatalf("got %d prefix SIDs, want 1", len(view.PrefixSIDs))
	}
	if got := view.PrefixSIDs[0].Prefix; got != want {
		t.Errorf("prefix SID = %q, want %q", got, want)
	}
}

func stage4SegmentAddresses(t *testing.T, cmd string) []byte {
	t.Helper()
	router := types.RouterID{192, 0, 2, 111}
	t.Cleanup(func() { srWire.set(router, sr.SRConfig{}) })
	srWire.set(router, sr.SRConfig{Enabled: true, Prefixes: []sr.PrefixSIDConfig{{
		Prefix: netip.MustParsePrefix("192.0.2.111/32"), Index: 1,
	}}})
	srWire.setV6(router, sr.SRConfig{Enabled: true, Prefixes: []sr.PrefixSIDConfig{{
		Prefix: netip.MustParsePrefix("2001:db8::111/128"), Index: 2,
	}}})
	eng := &engine{cfg: ospfConfig{RouterID: router}}
	return execOSPFStage4JSON(t, eng, nil, newV6EngineSet(), cmd, nil)
}

func stage4DatabaseAddresses(t *testing.T, cmd string) []byte {
	t.Helper()
	eng, router := newRedistEngine(t, teCfgJSON)
	addr := packet.TELSA{IsRouterAddress: true, RouterAddress: [4]byte{192, 0, 2, 1}}.Encode()
	interAS := packet.TELSA{IsLink: true, Link: packet.TELink{
		HasLinkType: true, LinkType: packet.TELinkTypePointToPoint,
		HasRemoteAS: true, RemoteAS: 65001,
		HasRemoteASBRv4: true, RemoteASBRv4: [4]byte{203, 0, 113, 9},
		HasRemoteASBRv6: true, RemoteASBRv6: netip.MustParseAddr("2001:db8::9").As16(),
	}}.Encode()
	for _, lsa := range []struct {
		kind uint8
		id   uint32
		body []byte
	}{
		{packet.TEOpaqueType, 0, addr},
		{packet.TEOpaqueType, 1, teLinkBody(t)},
		{packet.InterAsTEOpaqueType, 2, interAS},
	} {
		if cmd == cmdShowTEDatabase {
			eng.teOnReceive(teReceived(OpaqueScopeArea, lsa.kind, lsa.id, router, lsa.body, true, false))
		} else {
			originateOpaque(t, eng, router, lsa.kind, lsa.id, lsa.body)
		}
	}
	if cmd == cmdShowTEDatabase {
		return execOSPFStage4JSON(t, eng, nil, nil, cmd, nil)
	}
	prefix := packet.EncodeExtPrefixLSA(packet.ExtPrefixLSA{Prefixes: []packet.ExtPrefixTLV{{
		RouteType: packet.ExtRouteTypeIntraArea, PrefixLength: 24, AddressPrefix: [4]byte{192, 0, 2, 0},
	}}})
	originateOpaque(t, eng, router, packet.ExtPrefixOpaqueType, 3, prefix)
	return execOSPFStage4JSON(t, eng, nil, nil, cmd, []sdk.PipeOperation{
		{Name: ospfPipeLimit, Args: []string{ospfLimitKeyType, dbTypeOpaqueArea}},
	})
}
