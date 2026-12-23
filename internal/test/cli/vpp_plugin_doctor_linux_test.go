//go:build linux && ze_vpp

// Design: docs/architecture/doctor-and-health-checks.md -- doctor checks of the VPP plugins a config needs
// Related: cmd_vpp_stub.go -- the GoVPP socket stub whose message table stands for the loaded plugins

// The stub's message table holds every binding this binary links, and the
// firewall and interface backends link only in a ze_vpp build. Ze's VPP client
// identifies the process behind the socket, which only Linux can answer.

package cli

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// Each registered check runs its production path: a GoVPP client asks a VPP on
// the configured socket for its message table. The table of a VPP whose plugin
// is not loaded lacks that plugin's messages, and nothing else.
//
// VALIDATES: AC-12, a running VPP without the plugin is reported by plugin,
// feature and fix, and a VPP with it is not reported.
// PREVENTS: a missing plugin that shows only as an unknown message at apply.
func TestDoctorReportsMissingVPPPlugin(t *testing.T) {
	const endpoints = " { local { ip 192.0.2.1; } remote { ip 198.51.100.1; } "
	for _, tc := range []struct{ feature, plugin, code, config string }{
		{feature: "firewall-acl", plugin: "acl_plugin.so", code: "doctor-vpp-acl-plugin",
			config: `firewall { backend vpp; table wan { family ip; chain input { type filter; hook input; priority 0; policy accept; } } }`},
		{feature: "firewall-nat", plugin: "nat_plugin.so", code: "doctor-vpp-nat-plugin",
			config: `firewall { backend vpp; table nat { family ip; chain post { type nat; hook postrouting; priority 100; policy accept; term masq { then { masquerade { } } } } } }`},
		{feature: "vxlan-tunnel", plugin: "vxlan_plugin.so", code: "doctor-vpp-vxlan-plugin",
			config: `interface { backend vpp; tunnel t0 { encapsulation { vxlan` + endpoints + `vni 100; } } } }`},
		{feature: "gre-tunnel", plugin: "gre_plugin.so", code: "doctor-vpp-gre-plugin",
			config: `interface { backend vpp; tunnel t0 { encapsulation { gre` + endpoints + `} } } }`},
		{feature: "firewall-limit", plugin: "policer_plugin.so", code: "doctor-vpp-firewall-policer-plugin",
			config: `firewall { backend vpp; table edge { family ip; chain input { type filter; hook input; priority 0; policy drop; term slow { then { limit-rate { rate 125kbytes/second; } accept; } } } } }`},
		{feature: "traffic-policer", plugin: "policer_plugin.so", code: "doctor-vpp-traffic-policer-plugin",
			config: `traffic { control { backend vpp; } }`},
	} {
		t.Run(tc.feature, func(t *testing.T) {
			check := vppDoctorCheck(t, "vpp-startup-"+tc.feature)
			loaded := diagnostic.DoctorCheckContext{Tree: parseVPPDoctorTree(t, serveVPPWithout(t, nil), tc.config)}
			// Without pidfs no VPP client connects on this kernel, and every
			// answer below would be about the kernel.
			if findings := vppDoctorCheck(t, "vpp-process-peer").Check(loaded); len(findings) != 0 {
				t.Skipf("this kernel cannot identify a socket peer: %s", findings[0].Message)
			}

			if findings := check.Check(loaded); len(findings) != 0 {
				t.Fatalf("a VPP with the plugin loaded is reported: %+v", findings)
			}

			missingSocket := serveVPPWithout(t, vppFeatureMessages(t, tc.feature))
			findings := check.Check(diagnostic.DoctorCheckContext{Tree: parseVPPDoctorTree(t, missingSocket, tc.config)})
			if len(findings) != 1 {
				t.Fatalf("a VPP without the plugin: findings=%+v, want one", findings)
			}
			finding := findings[0]
			if finding.Code != tc.code {
				t.Fatalf("code=%s, want %s", finding.Code, tc.code)
			}
			if finding.Severity != diagnostic.SeverityError {
				t.Fatalf("severity=%s, want an error: %s", finding.Severity, finding.Message)
			}
			if !strings.Contains(finding.Message, tc.plugin+", needed by "+tc.feature+",") {
				t.Fatalf("the finding does not name the plugin and the feature: %s", finding.Message)
			}
			if finding.Fix != "ze show diagnostic "+tc.code {
				t.Fatalf("fix=%q", finding.Fix)
			}

			unused := diagnostic.DoctorCheckContext{Tree: parseVPPDoctorTree(t, missingSocket, "")}
			if findings := check.Check(unused); len(findings) != 0 {
				t.Fatalf("a config that does not use the plugin is reported: %+v", findings)
			}
		})
	}
}

func vppDoctorCheck(t *testing.T, name string) diagnostic.DoctorCheck {
	t.Helper()
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("no doctor check %s is registered", name)
	return diagnostic.DoctorCheck{}
}

func vppFeatureMessages(t *testing.T, name string) []string {
	t.Helper()
	features := vppcomp.RegisteredStartupFeatures()
	index := slices.IndexFunc(features, func(feature vppcomp.StartupFeatureAPI) bool { return feature.Name == name })
	if index < 0 {
		t.Fatalf("%s is not a registered startup feature", name)
	}
	return features[index].Messages
}

func parseVPPDoctorTree(t *testing.T, socket, block string) *config.Tree {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := config.NewParser(schema).Parse("vpp { enabled true; external true; api-socket " + socket + "; } " + block)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// serveVPPWithout serves a VPP API socket whose message table lacks the named
// messages, and answers its path. The directory is short because a Unix socket
// path holds about 100 bytes and t.TempDir carries the test's name.
func serveVPPWithout(t *testing.T, absent []string) string {
	t.Helper()
	directory, err := os.MkdirTemp("", "zevpp") //nolint:usetesting // the socket path must stay short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(directory) }) //nolint:errcheck // test cleanup
	state, err := newVPPStubState(filepath.Join(directory, "stub.jsonl"), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range absent {
		message, held := state.messages[name]
		if !held {
			t.Fatalf("the stub does not hold %s, so removing it proves nothing", name)
		}
		delete(state.names, message.id)
		delete(state.messages, name)
	}
	socket := filepath.Join(directory, "api.sock")
	listener, err := net.Listen("unix", socket) //nolint:noctx // closed by the test cleanup
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		// One client at a time, until the cleanup closes the listener.
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			_ = serveVPPClient(state, connection)
			_ = connection.Close()
		}
	}()
	t.Cleanup(func() {
		listener.Close() //nolint:errcheck // test cleanup
		<-served
		state.log.Close() //nolint:errcheck // test cleanup
	})
	return socket
}
