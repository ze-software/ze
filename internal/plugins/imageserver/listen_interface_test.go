// Design: docs/architecture/provisioning/image-server.md -- an enabled image server names its interfaces

package imageserver

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const listenInterfaceFix = "set service image-server listen-interface <interface>"

// noInterfaceRefusal is what the refusal must say: what is wrong, that
// allow-from is no replacement, that several interfaces can be named, and the
// command.
var noInterfaceRefusal = []string{
	"service image-server is enabled and names no listen-interface",
	"allow-from does not replace this",
	"Several interfaces can be named",
	listenInterfaceFix,
}

// refusalCase is one image-server block, as the config file and as the
// section the engine delivers for it. want is empty when it is accepted.
type refusalCase struct {
	name    string
	file    string
	section string
	want    []string
}

// refusalCases holds every refusal of verifyConfig a config file can reach.
// The schema's parser refuses a bad rescue-auth or reformat before it.
func refusalCases() []refusalCase {
	return []refusalCase{
		{
			name:    "no interface",
			file:    "enabled true; image-directory /srv/a;",
			section: `"enabled":"true","image-directory":"/srv/a"`,
			want:    noInterfaceRefusal,
		},
		{
			name:    "no interface with allow-from",
			file:    "enabled true; image-directory /srv/a; allow-from [ 192.0.2.0/24 ];",
			section: `"enabled":"true","image-directory":"/srv/a","allow-from":["192.0.2.0/24"]`,
			want:    noInterfaceRefusal,
		},
		{
			name:    "no directory",
			file:    "enabled true; listen-interface eth0;",
			section: `"enabled":"true","listen-interface":["eth0"]`,
			want: []string{
				"at least one of image-directory or boot-directory is required",
				"fix: set service image-server image-directory <directory>",
			},
		},
		{
			name:    "empty interface name",
			file:    `enabled true; image-directory /srv/a; listen-interface "";`,
			section: `"enabled":"true","image-directory":"/srv/a","listen-interface":[""]`,
			want:    noInterfaceRefusal,
		},
		{
			name:    "user name without a hash",
			file:    "enabled true; listen-interface eth0; image-directory /srv/a; ssh-username admin;",
			section: `"enabled":"true","listen-interface":["eth0"],"image-directory":"/srv/a","ssh-username":"admin"`,
			want: []string{
				"ssh-username and ssh-password-hash must both be set",
				"`ze passwd` prints the hash",
				"fix: set service image-server ssh-password-hash <hash>",
			},
		},
		{
			name:    "hash without a user name",
			file:    "enabled true; listen-interface eth0; image-directory /srv/a; ssh-password-hash secret;",
			section: `"enabled":"true","listen-interface":["eth0"],"image-directory":"/srv/a","ssh-password-hash":"secret"`,
			want: []string{
				"ssh-username and ssh-password-hash must both be set",
				"fix: set service image-server ssh-username <name>",
			},
		},
		{
			name:    "hash that is not bcrypt",
			file:    "enabled true; listen-interface eth0; image-directory /srv/a; ssh-username admin; ssh-password-hash secret;",
			section: `"enabled":"true","listen-interface":["eth0"],"image-directory":"/srv/a","ssh-username":"admin","ssh-password-hash":"secret"`,
			want: []string{
				"ssh-password-hash is not a valid bcrypt hash",
				"`ze passwd` prints the hash",
				"fix: set service image-server ssh-password-hash <hash>",
			},
		},
		{
			name:    "one interface",
			file:    "enabled true; image-directory /srv/a; listen-interface eth0;",
			section: `"enabled":"true","image-directory":"/srv/a","listen-interface":["eth0"]`,
		},
		{
			name:    "two interfaces",
			file:    "enabled true; image-directory /srv/a; listen-interface eth0; listen-interface eth1;",
			section: `"enabled":"true","image-directory":"/srv/a","listen-interface":["eth0","eth1"]`,
		},
		{
			name:    "disabled",
			file:    "enabled false; image-directory /srv/a;",
			section: `"enabled":"false","image-directory":"/srv/a"`,
		},
	}
}

func imageServerFile(leaves string) string {
	return "service { image-server { " + leaves + " } }"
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

// TestImageServerRefusals proves the verdict on each block, and that one place
// reports it. The config read, which a validate, a commit and a reload run,
// refuses it. The static verifier, which runs beside that read and prints its
// own answer, stays silent. The plugin's own transaction refuses it too, so
// nothing the engine delivers makes it bind.
func TestImageServerRefusals(t *testing.T) {
	for _, tc := range refusalCases() {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ze.conf")
			_, readErr := config.ReadConfig(imageServerFile(tc.file), path, nil)
			checkRefusal(t, "config read", readErr, tc.want)

			sections := []sdk.ConfigSection{{
				Root: configRootService,
				Data: `{"service":{"image-server":{` + tc.section + `}}}`,
			}}
			if err := verifyImageConfig(sections); err != nil {
				t.Errorf("static verifier answered %q, which prints beside the tree validator's answer", err)
			}
			_, _, installErr := parseImageSections(sections)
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

// TestStartLeavesOutRefusedImageServer proves the start keeps the daemon on
// each refusal: reading the file for a start answers no error, drops the
// image-server block and records why, so the plugin never sees it.
func TestStartLeavesOutRefusedImageServer(t *testing.T) {
	for _, tc := range refusalCases() {
		if len(tc.want) == 0 {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ze.conf")
			res, err := config.ReadConfigForStart(imageServerFile(tc.file), path, nil)
			if err != nil {
				t.Fatalf("start refused the whole config: %v", err)
			}
			if len(res.ExcludedBlocks) != 1 {
				t.Fatalf("excluded blocks = %v, want the image-server block alone", res.ExcludedBlocks)
			}
			if got := res.ExcludedBlocks[0].Path; got != configPathImageServer {
				t.Errorf("excluded block = %q, want %q", got, configPathImageServer)
			}
			checkRefusal(t, "start", res.ExcludedBlocks[0].Cause, tc.want)
			if res.Tree.GetContainerPath(configPathImageServer) != nil {
				t.Error("the refused image-server block is still in the tree the daemon starts with")
			}
		})
	}
}

// TestStartLeavesOutImageServerWithBadAccessList names an address group that no
// policy defines, which the plugin's reader refuses and the tree validator
// leaves unanswered.
//
// VALIDATES: the start leaves out this block alone and gives the refusal once,
// so the plugin's Stage 2 configure never meets it.
// PREVENTS: an access list stopping the whole daemon, or its refusal printed
// twice in the startup report.
// MUTATION: return readErr from validateImageServerTree, and the refusal is
// there twice.
func TestStartLeavesOutImageServerWithBadAccessList(t *testing.T) {
	sections := []sdk.ConfigSection{{
		Root: configRootService,
		Data: `{"service":{"image-server":{"enabled":"true","image-directory":"/srv/a","listen-interface":["eth0"],"allow-from":["@missing"]}}}`,
	}}
	if _, _, err := readImageSections(sections); err == nil {
		t.Fatal("the plugin's reader accepts the access list, so this test proves nothing")
	}

	file := imageServerFile("enabled true; image-directory /srv/a; listen-interface eth0; allow-from [ @missing ];")
	res, err := config.ReadConfigForStart(file, filepath.Join(t.TempDir(), "ze.conf"), nil)
	if err != nil {
		t.Fatalf("start refused the whole config: %v", err)
	}
	if len(res.ExcludedBlocks) != 1 {
		t.Fatalf("excluded blocks = %v, want the image-server block alone", res.ExcludedBlocks)
	}
	if got := res.ExcludedBlocks[0].Path; got != configPathImageServer {
		t.Errorf("excluded block = %q, want %q", got, configPathImageServer)
	}
	cause := res.ExcludedBlocks[0].Cause.Error()
	if got := strings.Count(cause, "allow-from names @missing"); got != 1 {
		t.Errorf("the start names the missing group %d times, want once: %q", got, cause)
	}
	if res.Tree.GetContainerPath(configPathImageServer) != nil {
		t.Error("the refused image-server block is still in the tree the daemon starts with")
	}

	// The reference walk reports the missing group. An answer from the tree
	// validator too would print it twice.
	tree, err := config.ParseTreeForValidation(file)
	if err != nil {
		t.Fatalf("parse the config: %v", err)
	}
	if err := validateImageServerTree(tree); err != nil {
		t.Errorf("the tree validator reports what the reference walk reports: %v", err)
	}
}
