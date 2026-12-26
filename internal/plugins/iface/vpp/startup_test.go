// Design: docs/features/interfaces.md -- VPP plugins the tunnel kinds load

package ifacevpp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/tunnel_types"
	"go.fd.io/govpp/binapi/vxlan"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vxlanPluginBlock = "  plugin vxlan_plugin.so {\n    enable\n  }\n"
	grePluginBlock   = "  plugin gre_plugin.so {\n    enable\n  }\n"
)

func tunnelConfig(backend, kind, leaves, entry string) string {
	return "interface { backend " + backend + "; tunnel t0 { " + entry + " encapsulation { " + kind +
		" { local { ip 192.0.2.1; } remote { ip 198.51.100.1; } " + leaves + " } } } }"
}

// ifaceStartupConf renders the startup.conf of a VPP that Ze starts for one
// interface block, through the config delivery the VPP plugin receives. An
// empty input renders the config that has no interface block at all.
func ifaceStartupConf(t *testing.T, input string) string {
	t.Helper()
	sections := []sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}
	if input != "" {
		tree := parseIfaceRoleTree(t, input)
		data, err := json.Marshal(map[string]any{"interface": tree.GetContainer("interface").ToPluginMap()})
		if err != nil {
			t.Fatal(err)
		}
		sections = append(sections, sdk.ConfigSection{Root: "interface", Data: string(data)})
	}
	settings, err := vppcomp.ParseConfigSections(sections)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := vppcomp.GenerateStartupConf(&out, settings, vppcomp.CPUInventory{}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// requireTunnelPlugin checks that conf is the feature-free file plus exactly
// block, or the feature-free file itself when block is empty.
func requireTunnelPlugin(t *testing.T, conf, block string) {
	t.Helper()
	rest := conf
	if block != "" {
		if count := strings.Count(conf, block); count != 1 {
			t.Fatalf("%q appears %d times, want once:\n%s", block, count, conf)
		}
		rest = strings.Replace(conf, block, "", 1)
	}
	if plain := ifaceStartupConf(t, ""); rest != plain {
		t.Fatalf("startup.conf differs from the feature-free one by more than %q:\n%s\nfeature-free:\n%s", block, conf, plain)
	}
}

// VALIDATES: AC-11, a vxlan tunnel on VPP loads the VXLAN plugin and only it.
// PREVENTS: a vxlan tunnel that a VPP Ze started cannot create.
func TestVXLANConfigEnablesVXLANPlugin(t *testing.T) {
	requireTunnelPlugin(t, ifaceStartupConf(t, tunnelConfig("vpp", "vxlan", "vni 100;", "")), vxlanPluginBlock)
}

// VALIDATES: AC-11, a gre and a gretap tunnel on VPP load the GRE plugin and
// only it.
// PREVENTS: a gretap tunnel left without the plugin that serves both kinds.
func TestGREConfigEnablesGREPlugin(t *testing.T) {
	for _, kind := range []string{"gre", "gretap"} {
		t.Run(kind, func(t *testing.T) {
			requireTunnelPlugin(t, ifaceStartupConf(t, tunnelConfig("vpp", kind, "", "")), grePluginBlock)
		})
	}
}

// VALIDATES: AC-11's control, a config with no vxlan or gre tunnel for VPP to
// create writes the file it wrote before either plugin was declared.
// PREVENTS: a VPP plugin loaded for a kernel tunnel, for an ipip tunnel, which
// VPP's core serves, or for a tunnel the operator disabled.
func TestOtherTunnelsEnableNoPlugin(t *testing.T) {
	for name, input := range map[string]string{
		"kernel vxlan":  tunnelConfig("kernel", "vxlan", "vni 100;", ""),
		"kernel gre":    tunnelConfig("kernel", "gre", "", ""),
		"vpp ipip":      tunnelConfig("vpp", "ipip", "", ""),
		"disabled gre":  tunnelConfig("vpp", "gre", "", "disable;"),
		"no tunnel":     "interface { backend vpp; }",
		"vpp dummy":     "interface { backend vpp; dummy dummy0 { } }",
		"default vxlan": strings.Replace(tunnelConfig("vpp", "vxlan", "vni 100;", ""), "backend vpp; ", "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			requireTunnelPlugin(t, ifaceStartupConf(t, input), "")
		})
	}
}

// The checks answer for the plugins this package declared, and a socket that
// does not answer is a warning: it does not show which plugins are loaded.
//
// VALIDATES: AC-12, each check runs only for a config that needs its plugin.
// PREVENTS: a declared plugin that `ze doctor` never asks about.
func TestTunnelPluginDoctorChecks(t *testing.T) {
	const vppBlock = "vpp { enabled true; external true; api-socket /nonexistent/ze-vpp/api.sock; } "
	vxlanTunnel, greTunnel := tunnelConfig("vpp", "vxlan", "vni 100;", ""), tunnelConfig("vpp", "gre", "", "")
	for _, tc := range []struct{ name, code, used, unused string }{
		{name: "vpp-startup-vxlan-tunnel", code: codeDoctorVPPVXLANPlugin, used: vxlanTunnel, unused: greTunnel},
		{name: "vpp-startup-gre-tunnel", code: codeDoctorVPPGREPlugin, used: greTunnel, unused: vxlanTunnel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if diagnostic.Lookup(tc.code) == nil {
				t.Fatalf("%s has no explanation for `ze show diagnostic`", tc.code)
			}
			checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig)
			index := slices.IndexFunc(checks, func(check diagnostic.DoctorCheck) bool { return check.Name == tc.name })
			if index < 0 {
				t.Fatalf("no doctor check %s", tc.name)
			}
			findings := checks[index].Check(diagnostic.DoctorCheckContext{Tree: parseIfaceRoleTree(t, vppBlock+tc.used)})
			if len(findings) != 1 {
				t.Fatalf("findings=%+v, want one", findings)
			}
			if findings[0].Code != tc.code {
				t.Fatalf("code=%s, want %s", findings[0].Code, tc.code)
			}
			if findings[0].Severity != diagnostic.SeverityWarning {
				t.Fatalf("an unreachable VPP is reported as %s", findings[0].Severity)
			}
			findings = checks[index].Check(diagnostic.DoctorCheckContext{Tree: parseIfaceRoleTree(t, vppBlock+tc.unused)})
			if len(findings) != 0 {
				t.Fatalf("a config that needs no such plugin is reported: %+v", findings)
			}
		})
	}
}

// absentPluginChannel is a VPP that holds no message of the listed dumps, which
// is what GoVPP reports for a plugin that is not loaded.
type absentPluginChannel struct {
	progChannel
	absent map[string]bool
}

func (c *absentPluginChannel) SendMultiRequest(message api.Message) api.MultiRequestCtx {
	if c.absent[message.GetMessageName()] {
		return failedDump{err: fmt.Errorf("unable to process request: %w",
			&adapter.UnknownMsgError{MsgName: message.GetMessageName(), MsgCrc: message.GetCrcString()})}
	}
	return c.progChannel.SendMultiRequest(message)
}

type failedDump struct{ err error }

func (d failedDump) ReceiveReply(api.Message) (bool, error) { return false, d.err }

// Only the plugins of the configured tunnel kinds are loaded, so the readback
// of a tunnel meets dumps of kinds whose plugin is absent.
//
// VALIDATES: AC-11, the applied tunnel is read back.
// PREVENTS: a vxlan or ipip tunnel that applies and cannot be read, because the
// GRE dump that comes first is an unknown message.
func TestTunnelReadbackWithoutOtherKindsPlugin(t *testing.T) {
	local, err := ip_types.ParseAddress("192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	remote, err := ip_types.ParseAddress("198.51.100.1")
	if err != nil {
		t.Fatal(err)
	}
	greDump, vxlanDump := (*gre.GreTunnelDump)(nil).GetMessageName(), (*vxlan.VxlanTunnelV2Dump)(nil).GetMessageName()
	newBackend := func(absent ...string) *vppBackendImpl {
		channel := &absentPluginChannel{absent: make(map[string]bool)}
		channel.swDetails = []interfaces.SwInterfaceDetails{
			{SwIfIndex: 12, InterfaceName: "ipip0"},
			{SwIfIndex: 13, InterfaceName: "vxlan_tunnel0", Tag: madeTagPrefix + "vxlan0"},
			{SwIfIndex: 14, InterfaceName: "loop0"},
		}
		channel.ipipDetails = []ipip.IpipTunnelDetails{{Tunnel: ipip.IpipTunnel{
			SwIfIndex: 12, Mode: tunnel_types.TUNNEL_API_MODE_P2P, Src: local, Dst: remote}}}
		channel.vxlanDetails = []vxlan.VxlanTunnelV2Details{{SwIfIndex: 13, SrcAddress: local, DstAddress: remote, Vni: 100}}
		for _, name := range absent {
			channel.absent[name] = true
		}
		b := &vppBackendImpl{ch: channel, backendState: &backendState{names: newNameMap()}}
		b.populate.Do(func() {})
		b.names.Add("ipip0", 12, "ipip0")
		b.names.Add("vxlan0", 13, "vxlan_tunnel0")
		b.recordMade("vxlan0")
		b.names.Add("loop0", 14, "loop0")
		return b
	}
	ends := iface.TunnelInfo{Local: netip.MustParseAddr("192.0.2.1"), Remote: netip.MustParseAddr("198.51.100.1")}

	vxlanWant := ends
	vxlanWant.Kind, vxlanWant.VNI = iface.TunnelKindVxlan, 100
	if got, err := newBackend(greDump).GetTunnelInfo("vxlan0"); err != nil || got != vxlanWant {
		t.Fatalf("vxlan without the GRE plugin = %+v, %v; want %+v", got, err, vxlanWant)
	}
	ipipWant := ends
	ipipWant.Kind = iface.TunnelKindIPIP
	if got, err := newBackend(greDump, vxlanDump).GetTunnelInfo("ipip0"); err != nil || got != ipipWant {
		t.Fatalf("ipip without either plugin = %+v, %v; want %+v", got, err, ipipWant)
	}
	if _, err := newBackend(greDump, vxlanDump).GetTunnelInfo("loop0"); err == nil {
		t.Fatal("an interface that is no tunnel was read back as one")
	}

	// Any other dump failure still says nothing about the tunnel.
	want := errors.New("connection closed")
	broken := &vppBackendImpl{ch: brokenDumpChannel{err: want}, backendState: &backendState{names: newNameMap()}}
	broken.populate.Do(func() {})
	broken.names.Add("vxlan0", 13, "vxlan_tunnel0")
	if _, err := broken.GetTunnelInfo("vxlan0"); !errors.Is(err, want) {
		t.Fatalf("a failed dump answered %v, want %v", err, want)
	}
}

type brokenDumpChannel struct {
	api.Channel
	err error
}

func (c brokenDumpChannel) SendMultiRequest(api.Message) api.MultiRequestCtx {
	return failedDump{err: c.err}
}
