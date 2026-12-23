// Design: docs/architecture/provisioning/dhcp-server.md -- an enabled DHCP server names its interfaces

package dhcpserver

import (
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const goodNetwork = "shared-network LAN { subnet 10.0.1.0/24 { range pool1 { start 10.0.1.100; stop 10.0.1.200; } } }"

// refusalCase is one dhcp-server block of a config file. want is empty when it
// is accepted.
type refusalCase struct {
	name string
	file string
	want []string
}

// refusalCases holds the missing interface and one refusal of each kind
// parseConfig makes below it: a range, a prefix and a static mapping.
func refusalCases() []refusalCase {
	return []refusalCase{
		{
			name: "no interface",
			file: "enabled true; " + goodNetwork,
			want: []string{
				"service dhcp-server is enabled and names no listen-interface",
				"Several interfaces can be named",
				"set service dhcp-server listen-interface <interface>",
			},
		},
		{
			name: "range outside its subnet",
			file: "enabled true; listen-interface eth1; " +
				"shared-network LAN { subnet 10.0.1.0/24 { range pool1 { start 10.0.1.100; stop 10.0.3.200; } } }",
			want: []string{errRangeStopOutsideSubnet.Error()},
		},
		{
			name: "IPv6 prefix",
			file: "enabled true; listen-interface eth1; shared-network LAN { subnet 2001:db8::/64 { lease-time 3600; } }",
			want: []string{"must be IPv4, this server does not speak DHCPv6"},
		},
		{
			name: "static mapping outside its subnet",
			file: "enabled true; listen-interface eth1; shared-network LAN { subnet 10.0.1.0/24 { " +
				"static-mapping printer { mac-address 02:00:00:00:00:01; ip-address 10.0.3.5; } } }",
			want: []string{errStaticIPOutsideSubnet.Error()},
		},
		{
			name: "one interface",
			file: "enabled true; listen-interface eth1; " + goodNetwork,
		},
		{
			name: "two interfaces",
			file: "enabled true; listen-interface eth1; listen-interface eth2; " + goodNetwork,
		},
		{
			name: "disabled",
			file: "enabled false; " + goodNetwork,
		},
	}
}

func dhcpServerFile(leaves string) string {
	return "service { dhcp-server { " + leaves + " } }"
}

// deliveredSections parses file and answers its tree and the service section
// the engine delivers to the plugin for it.
func deliveredSections(t *testing.T, file string) (*config.Tree, []sdk.ConfigSection) {
	t.Helper()
	tree, err := config.ParseTreeForValidation(file)
	if err != nil {
		t.Fatalf("parse the config: %v", err)
	}
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{configRootService})
	if err != nil {
		t.Fatalf("build the config section: %v", err)
	}
	return tree, sections
}

func checkRefusal(t *testing.T, where string, err error, want []string) {
	t.Helper()
	if len(want) == 0 {
		if err != nil {
			t.Errorf("%s refused: %v", where, err)
		}
		return
	}
	if err == nil {
		t.Errorf("%s accepted the config", where)
		return
	}
	for _, text := range want {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("%s refusal %q does not say %q", where, err, text)
		}
	}
}

// TestDHCPServerRefusals proves the verdict on each block, and that one place
// reports it. The config read, which a validate, a commit and a reload run,
// refuses it. The static verifier, which runs beside that read and prints its
// own answer, stays silent. The plugin's own transaction refuses it too, so
// nothing the engine delivers makes it bind.
func TestDHCPServerRefusals(t *testing.T) {
	for _, tc := range refusalCases() {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ze.conf")
			_, readErr := config.ReadConfig(dhcpServerFile(tc.file), path, nil)
			checkRefusal(t, "config read", readErr, tc.want)

			_, sections := deliveredSections(t, dhcpServerFile(tc.file))
			if err := verifyDHCPConfig(sections); err != nil {
				t.Errorf("static verifier answered %q, which prints beside the tree validator's answer", err)
			}
			_, _, installErr := parseDHCPSections(sections)
			checkRefusal(t, "plugin transaction", installErr, tc.want)

			if len(tc.want) == 0 {
				return
			}
			if !errors.Is(readErr, config.ErrCustomValidation) {
				t.Errorf("config read error %v is not ErrCustomValidation", readErr)
			}
			coded, ok := errors.AsType[*config.CodedError](readErr)
			if !ok {
				t.Fatalf("config read error %v carries no diagnostic code", readErr)
			}
			if coded.Code != diagnostic.CodeConfigPluginVerify {
				t.Errorf("code = %q, want %q", coded.Code, diagnostic.CodeConfigPluginVerify)
			}
		})
	}
}

// TestStartLeavesOutRefusedDHCPServer proves the start keeps the daemon on
// each refusal: reading the file for a start answers no error, drops the
// dhcp-server block and records why, so the plugin never sees it.
func TestStartLeavesOutRefusedDHCPServer(t *testing.T) {
	for _, tc := range refusalCases() {
		if len(tc.want) == 0 {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ze.conf")
			res, err := config.ReadConfigForStart(dhcpServerFile(tc.file), path, nil)
			if err != nil {
				t.Fatalf("start refused the whole config: %v", err)
			}
			if len(res.ExcludedBlocks) != 1 {
				t.Fatalf("excluded blocks = %v, want the dhcp-server block alone", res.ExcludedBlocks)
			}
			if got := res.ExcludedBlocks[0].Path; got != dhcpServiceBlock {
				t.Errorf("excluded block = %q, want %q", got, dhcpServiceBlock)
			}
			checkRefusal(t, "start", res.ExcludedBlocks[0].Cause, tc.want)
			if res.Tree.GetContainerPath(dhcpServiceBlock) != nil {
				t.Error("the refused dhcp-server block is still in the tree the daemon starts with")
			}
		})
	}
}

// TestNoInterfaceBindsNothing proves the plugin itself has no wildcard bind: an
// enabled config that names no interface, which the validators refuse before it
// gets here, opens no socket at boot or on a reload.
func TestNoInterfaceBindsNothing(t *testing.T) {
	for _, boot := range []bool{true, false} {
		_, srv, _ := newTestDHCPConfigTx(t)
		var bound []string
		dhcpListen = func(device string) (*net.UDPConn, error) {
			bound = append(bound, device)
			return nil, errors.New("no socket was expected")
		}
		srv.boot = boot
		if err := srv.install(serverConfig{Enabled: true}); err != nil {
			t.Fatalf("install boot=%v: %v", boot, err)
		}
		if len(bound) != 0 {
			t.Errorf("install boot=%v opened a socket on %q for a config that names no interface", boot, bound)
		}
		if len(srv.listeners) != 0 {
			t.Errorf("install boot=%v holds %d listeners, want none", boot, len(srv.listeners))
		}
	}
}
