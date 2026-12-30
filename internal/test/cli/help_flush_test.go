// Design: docs/architecture/testing/runner-architecture.md -- forwarded flag help and handler exit status.
package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/test/mock/cymru"
	"github.com/ze-software/ze/internal/test/mock/irr"
	"github.com/ze-software/ze/internal/test/mock/peeringdb"
	"github.com/ze-software/ze/internal/test/mock/radius"
	"github.com/ze-software/ze/internal/test/mock/rpki"
	"github.com/ze-software/ze/internal/test/mock/rtr"
	"github.com/ze-software/ze/internal/test/mock/tacacs"
)

type flagHandlerCase struct {
	name      string
	run       func([]string) int
	validFlag string
	header    string
	tail      string
}

// TestHarnessFlagHandlersReturn proves each handler gives control back to its
// caller. A child that exits directly from flag.Parse can give the right exit
// code and print the right page, but it cannot write the return marker.
func TestHarnessFlagHandlersReturn(t *testing.T) {
	cases := []flagHandlerCase{
		{"peeringdb", peeringdb.Run, "--port=0", "Usage: le mock peeringdb", "n counting the requests served for that ASN\n"},
		{"radius", radius.Run, "--port=0", "Usage of le mock radius:", "credential: name:pass[:profile1,profile2] (repeatable)\n"},
		{"irr", irr.Run, "--port=0", "Usage: le mock irr", "one line each, so a test can count them\n"},
		{"rpki", rpki.Run, "--port=0", "Usage: le mock rpki", "ASN for Valid VRPs (octet % 3 == 0) (default 65001)\n"},
		{"cymru", cymru.Run, "--port=0", "Usage: le mock cymru", "DNS zone to answer under (e.g. asn.cymru.com or asn.example.test) (default \"asn.cymru.com\")\n"},
		{"rtr", rtr.Run, "--port=0", "Usage: le mock rtr", "prefix,maxlen,asn lines (64 KiB maximum)\n"},
		{"tacacs", tacacs.Run, "--port=0", "Usage: le mock tacacs", "credential: name:pass[:privlvl] (repeatable, priv-lvl default 15)\n"},
		{"syslog", CmdSyslog, "--port=0", "Usage of syslog:", "timeout for pattern matching (default 30s)\n"},
		{"l2tp", CmdL2tpScale, "--tunnels=1", "Usage: le test scale l2tp", "number of tunnels (default 10)\n"},
		{"editor", CmdEditor, "--verbose=true", "Usage: le test editor", "List only the tests -p commit runs\n"},
		{"web", CmdWeb, "--verbose=true", "Usage: le test web", "List only the tests -p nav runs\n"},
		{"exabgp", CmdExabgp, "--port=0", "Usage: le test exabgp", "le test exabgp api --dut exabgp api-fast\n"},
		{"bgp", func(args []string) int { return CmdBgp(append([]string{"encode"}, args...)) }, "--port=0", "Usage of encode:", "verbose output\n"},
		{"peer", CmdPeer, "--port=0", "Usage: le test peer", "--inject-asn 65100 --inject-dwell 60s\n"},
		{"vpp", CmdVpp, "--port=0", "Usage of le test vpp:", "verbose output\n"},
	}
	const markerEnv = "ZE_TEST_HARNESS_FLAG_RETURN_MARKER"
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if path := os.Getenv(markerEnv); path != "" {
				checkFlagHandler(t, tc)
				if err := os.WriteFile(path, []byte("returned"), 0o600); err != nil {
					t.Fatal(err)
				}
				return
			}
			path := filepath.Join(t.TempDir(), "return")
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHarnessFlagHandlersReturn$/^"+tc.name+"$")
			cmd.Env = append(os.Environ(), markerEnv+"="+path)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("handler child: %v\n%s", err, output)
			}
			if marker, err := os.ReadFile(path); err != nil || string(marker) != "returned" {
				t.Fatalf("handler exited before returning to its caller: %v\n%s", err, output)
			}
		})
	}
}

func checkFlagHandler(t *testing.T, tc flagHandlerCase) {
	t.Helper()
	invoke := func(wantCode int, args ...string) string {
		t.Helper()
		var code int
		stderr := captureStderr(t, func() { code = tc.run(args) })
		if code != wantCode {
			t.Fatalf("%v returned %d, want %d\nstderr: %s", args, code, wantCode, stderr)
		}
		return stderr
	}
	help := invoke(0, tc.validFlag, "--help")
	if !strings.HasPrefix(help, tc.header) || strings.Count(help, tc.header) != 1 || !strings.HasSuffix(help, tc.tail) {
		t.Fatalf("incomplete parser help, want beginning %q and ending %q:\n%s", tc.header, tc.tail, help)
	}
	if leading := invoke(0, "--help"); leading != help {
		t.Fatalf("leading help differs from parser help:\n%s", leading)
	}
	const unknown = "flag provided but not defined: -definitely-unknown\n"
	if got := invoke(2, "--definitely-unknown"); got != unknown+help {
		t.Fatalf("unknown-flag output differs from diagnostic plus help:\n%s", got)
	}
	flagName, _, _ := strings.Cut(tc.validFlag, "=")
	got := invoke(2, flagName+"=not-valid")
	line, rest, _ := strings.Cut(got, "\n")
	if !strings.HasPrefix(line, "invalid ") || !strings.Contains(line, `"not-valid"`) ||
		!strings.Contains(line, strings.TrimPrefix(flagName, "-")+":") || rest != help {
		t.Fatalf("malformed flag did not print its diagnostic followed by full help:\n%s", got)
	}

	switch tc.name {
	case "peer":
		if got := invoke(1, "--ttl=256"); got != "error: --ttl 256 out of range 0..255\n" {
			t.Fatalf("semantic refusal: %q", got)
		}
	case "vpp":
		if got := invoke(0, "help"); !strings.HasPrefix(got, "Usage: le test vpp") || !strings.HasSuffix(got, "le test vpp --start 4\n") {
			t.Fatalf("positional help: %q", got)
		}
	}
}
