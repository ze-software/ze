// Design: docs/architecture/provisioning/tftp-server.md -- an enabled TFTP server names its interfaces

package tftpserver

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

// noInterfaceRefusal is what the refusal must say: what is wrong, that several
// interfaces can be named, and the command.
var noInterfaceRefusal = []string{
	"service tftp-server is enabled and names no listen-interface",
	"Several interfaces can be named",
	"set service tftp-server listen-interface <interface>",
}

// refusalCase is one tftp-server block, as the config file and as the section
// the engine delivers for it. want is empty when it is accepted.
type refusalCase struct {
	name    string
	file    string
	section string
	want    []string
}

// refusalCases holds every refusal of verifyConfig.
func refusalCases() []refusalCase {
	return []refusalCase{
		{
			name:    "no interface",
			file:    "enabled true; root-directory /srv/a;",
			section: `"enabled":"true","root-directory":"/srv/a"`,
			want:    noInterfaceRefusal,
		},
		{
			name:    "no interface with allow-from",
			file:    "enabled true; root-directory /srv/a; allow-from [ 192.0.2.0/24 ];",
			section: `"enabled":"true","root-directory":"/srv/a","allow-from":["192.0.2.0/24"]`,
			want:    noInterfaceRefusal,
		},
		{
			name:    "no root directory",
			file:    "enabled true; listen-interface eth0;",
			section: `"enabled":"true","listen-interface":["eth0"]`,
			want: []string{
				"root-directory is required when enabled",
				"\nfix: set service tftp-server root-directory <directory>",
			},
		},
		{
			name:    "empty interface name",
			file:    `enabled true; root-directory /srv/a; listen-interface "";`,
			section: `"enabled":"true","root-directory":"/srv/a","listen-interface":[""]`,
			want:    noInterfaceRefusal,
		},
		{
			name:    "one interface",
			file:    "enabled true; root-directory /srv/a; listen-interface eth0;",
			section: `"enabled":"true","root-directory":"/srv/a","listen-interface":["eth0"]`,
		},
		{
			name:    "two interfaces",
			file:    "enabled true; root-directory /srv/a; listen-interface eth0; listen-interface eth1;",
			section: `"enabled":"true","root-directory":"/srv/a","listen-interface":["eth0","eth1"]`,
		},
		{
			name:    "disabled",
			file:    "enabled false; root-directory /srv/a;",
			section: `"enabled":"false","root-directory":"/srv/a"`,
		},
	}
}

func tftpServerFile(leaves string) string {
	return "service { tftp-server { " + leaves + " } }"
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

// TestTFTPServerRefusals proves the verdict on each block, and that one place
// reports it. The config read, which a validate, a commit and a reload run,
// refuses it. The static verifier, which runs beside that read and prints its
// own answer, stays silent. The plugin's own transaction refuses it too, so
// nothing the engine delivers makes it bind.
func TestTFTPServerRefusals(t *testing.T) {
	for _, tc := range refusalCases() {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ze.conf")
			_, readErr := config.ReadConfig(tftpServerFile(tc.file), path, nil)
			checkRefusal(t, "config read", readErr, tc.want)

			sections := []sdk.ConfigSection{{
				Root: configRootService,
				Data: `{"service":{"tftp-server":{` + tc.section + `}}}`,
			}}
			if err := verifyTFTPConfig(sections); err != nil {
				t.Errorf("static verifier answered %q, which prints beside the tree validator's answer", err)
			}
			_, _, installErr := parseTFTPSections(sections)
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

// TestStartLeavesOutRefusedTFTPServer proves the start keeps the daemon on
// each refusal: reading the file for a start answers no error, drops the
// tftp-server block and records why, so the plugin never sees it.
func TestStartLeavesOutRefusedTFTPServer(t *testing.T) {
	for _, tc := range refusalCases() {
		if len(tc.want) == 0 {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ze.conf")
			res, err := config.ReadConfigForStart(tftpServerFile(tc.file), path, nil)
			if err != nil {
				t.Fatalf("start refused the whole config: %v", err)
			}
			if len(res.ExcludedBlocks) != 1 {
				t.Fatalf("excluded blocks = %v, want the tftp-server block alone", res.ExcludedBlocks)
			}
			if got := res.ExcludedBlocks[0].Path; got != tftpServiceBlock {
				t.Errorf("excluded block = %q, want %q", got, tftpServiceBlock)
			}
			checkRefusal(t, "start", res.ExcludedBlocks[0].Cause, tc.want)
			if res.Tree.GetContainerPath(tftpServiceBlock) != nil {
				t.Error("the refused tftp-server block is still in the tree the daemon starts with")
			}
		})
	}
}

// TestStartLeavesOutTFTPServerWithBadAccessList names an address group that no
// policy defines, which the plugin's reader refuses and the tree validator
// leaves unanswered.
//
// VALIDATES: the start leaves out this block alone and gives the refusal once,
// so the plugin's Stage 2 configure never meets it.
// PREVENTS: an access list stopping the whole daemon, or its refusal printed
// twice in the startup report.
// MUTATION: return readErr from validateTFTPServerTree, and the refusal is there
// twice.
func TestStartLeavesOutTFTPServerWithBadAccessList(t *testing.T) {
	sections := []sdk.ConfigSection{{
		Root: configRootService,
		Data: `{"service":{"tftp-server":{"enabled":"true","root-directory":"/srv/a","listen-interface":["eth0"],"allow-from":["@missing"]}}}`,
	}}
	if _, _, err := readTFTPSections(sections); err == nil {
		t.Fatal("the plugin's reader accepts the access list, so this test proves nothing")
	}

	file := tftpServerFile("enabled true; root-directory /srv/a; listen-interface eth0; allow-from [ @missing ];")
	res, err := config.ReadConfigForStart(file, filepath.Join(t.TempDir(), "ze.conf"), nil)
	if err != nil {
		t.Fatalf("start refused the whole config: %v", err)
	}
	if len(res.ExcludedBlocks) != 1 {
		t.Fatalf("excluded blocks = %v, want the tftp-server block alone", res.ExcludedBlocks)
	}
	if got := res.ExcludedBlocks[0].Path; got != tftpServiceBlock {
		t.Errorf("excluded block = %q, want %q", got, tftpServiceBlock)
	}
	cause := res.ExcludedBlocks[0].Cause.Error()
	if got := strings.Count(cause, "allow-from names @missing"); got != 1 {
		t.Errorf("the start names the missing group %d times, want once: %q", got, cause)
	}
	if res.Tree.GetContainerPath(tftpServiceBlock) != nil {
		t.Error("the refused tftp-server block is still in the tree the daemon starts with")
	}

	// The reference walk reports the missing group. An answer from the tree
	// validator too would print it twice.
	tree, err := config.ParseTreeForValidation(file)
	if err != nil {
		t.Fatalf("parse the config: %v", err)
	}
	if err := validateTFTPServerTree(tree); err != nil {
		t.Errorf("the tree validator reports what the reference walk reports: %v", err)
	}
}

// TestNoInterfaceBindsNothing proves the plugin itself has no wildcard bind: an
// enabled config that names no interface, which the validators refuse before it
// gets here, opens no socket at boot or on a reload.
func TestNoInterfaceBindsNothing(t *testing.T) {
	for _, boot := range []bool{true, false} {
		_, srv, _ := newTestTFTPConfigTx(t)
		var bound []string
		tftpListen = func(device string) (*net.UDPConn, error) {
			bound = append(bound, device)
			return nil, errors.New("no socket was expected")
		}
		srv.boot = boot
		if err := srv.install(tftpConfig{Enabled: true, RootDirectory: t.TempDir(), MaxTransfers: 1}); err != nil {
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
