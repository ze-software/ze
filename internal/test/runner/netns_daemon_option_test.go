// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (daemon=root, netns-conntrack)
// Related: record_parse_option.go -- parseDaemonKey, parseOptionNetnsConntrack, applyNetnsDaemonCapsGate

package runner

import (
	"runtime"
	"strings"
	"testing"
)

// VALIDATES: option=needs-linux:daemon=root marks a record whose ze keeps the
// runner's credential in per-test netns mode, on every host, and refuses a
// value it does not know or a lacks-caps= list beside it.
// PREVENTS: test/plugin/privilege-drop-*.ci running in a per-test namespace with
// ze already dropped to ZE_TEST_UID, where privilege.Drop answers nil for a
// non-root caller and the drop the test proves never happens.
func TestNeedsLinuxDaemonRootIsReadOnEveryHost(t *testing.T) {
	plain := parseNeedsLinux(t, "option=needs-linux:caps=net-admin")
	if plain.NetnsRootDaemon {
		t.Error("a record that declared no daemon= keeps ze at the runner's credential")
	}
	root := parseNeedsLinux(t, "option=needs-linux:caps=net-admin:daemon=root")
	if !root.NetnsRootDaemon {
		t.Error("daemon=root did not mark the record NetnsRootDaemon")
	}
	if !root.NeedsLinux {
		t.Error("daemon=root lost the needs-linux mark")
	}
}

func TestNeedsLinuxDaemonKeyRefusals(t *testing.T) {
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"option=needs-linux:daemon=sshd", []string{`daemon="sshd"`, "daemon=root"}},
		{"option=needs-linux:daemon=", []string{"daemon"}},
		{"option=needs-linux:lacks-caps=net-bind:daemon=root", []string{"daemon=root contradicts lacks-caps=net-bind"}},
	} {
		et := &EncodingTests{}
		err := et.parseLine(newRecord("daemon-key-bad"), "test/plugin/fake.ci", tc.line)
		if err == nil {
			t.Errorf("%q was accepted on %s", tc.line, runtime.GOOS)
			continue
		}
		for _, want := range tc.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%q: error %q does not name %q", tc.line, err, want)
			}
		}
	}
}

// VALIDATES: in netns mode the caps= gate judges a daemon=root record by the
// runner's own probe, and still judges every other record by the dropped
// daemon's grant.
// PREVENTS: test/plugin/storage-ntp-restart.ci (caps=sys-time, ze started as
// root by its fixture) being skipped for a grant its daemon never runs under.
func TestNetnsModeGateLetsARootDaemonKeepTheRunnersCapabilities(t *testing.T) {
	if runtime.GOOS != goosLinux {
		t.Skip("the caps= gate runs only on Linux; off Linux needs-linux skips before it")
	}
	withNetns(t, true)
	withCaps(t, true)

	dropped := parseNeedsLinux(t, "option=needs-linux:caps=sys-time")
	if !strings.Contains(dropped.SkipReason, "cap_sys_time") {
		t.Errorf("a dropped daemon needing cap_sys_time was admitted: SkipReason=%q", dropped.SkipReason)
	}
	root := parseNeedsLinux(t, "option=needs-linux:caps=sys-time:daemon=root")
	if root.SkipReason != "" {
		t.Errorf("a daemon=root record whose runner holds cap_sys_time was skipped: %q", root.SkipReason)
	}

	withCaps(t, false)
	absent := parseNeedsLinux(t, "option=needs-linux:caps=sys-time:daemon=root")
	if !strings.Contains(absent.SkipReason, "this process does not hold the capability") {
		t.Errorf("a daemon=root record whose runner lacks the capability was admitted: SkipReason=%q", absent.SkipReason)
	}
}

// VALIDATES: option=netns-conntrack marks the record for namespace conntrack
// provisioning, takes no key, and leaves every other record unmarked.
// PREVENTS: test/plugin/ddos-detect-characterize.ci and
// ddos-incident-confidence.ci running in a fresh namespace that tracks no flow,
// so the recent-flow ring stays empty and characterization never narrows.
func TestNetnsConntrackOptionMarksTheRecord(t *testing.T) {
	et := &EncodingTests{}
	r := newRecord("netns-conntrack")
	if err := et.parseLine(r, "test/plugin/fake.ci", "option=netns-conntrack"); err != nil {
		t.Fatalf("parseLine: %v", err)
	}
	if !r.NetnsConntrack {
		t.Error("option=netns-conntrack did not mark the record")
	}
	if newRecord("plain").NetnsConntrack {
		t.Error("a fresh record asks for conntrack provisioning")
	}
	if err := et.parseLine(newRecord("netns-conntrack-key"), "test/plugin/fake.ci", "option=netns-conntrack:value=1"); err == nil {
		t.Error("option=netns-conntrack accepted a key it does not read")
	}
}
