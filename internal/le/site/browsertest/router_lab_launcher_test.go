//go:build routerlab

// Design: docs/architecture/third_party/unkernel.md -- the launcher downloads, verifies and starts Ze in the guest
// Related: router_lab_boot_test.go -- the inputs, the local nightly site, the page and the guest consoles

package browsertest

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fullArm64Archive is the preview's unstripped arm64 archive, published beside
// the lab archive under this name (third_party/unkernel/nightly.py,
// ZE_ARCHIVES), which the guest never downloads.
const fullArm64Archive = "ze-linux-arm64.tar.gz"

// okLine matches a line the Startup log marks [ OK ], with its UTC time,
// whose message starts with message, read literally.
func okLine(message string) *regexp.Regexp {
	return regexp.MustCompile(`\[ OK \] \[\d\d:\d\d:\d\d UTC\] ` + regexp.QuoteMeta(message))
}

// requireDownloaded checks that the Startup log shows each file the launcher
// downloads with its address, its size as the site holds it (in bytes, and in
// megabytes rounded up to hundredths as the start card shows it) and its duration,
// that each was requested once (whole, never resumed), and that both archives
// passed their checksum check.
func requireDownloaded(t *testing.T, run *labRun, log string) {
	t.Helper()
	for _, name := range run.launcher.downloads() {
		info, err := os.Stat(filepath.Join(run.root, run.launcher.directory, name))
		if err != nil {
			t.Fatal(err)
		}
		line := regexp.MustCompile(`\[ OK \] \[\d\d:\d\d:\d\d UTC\] Downloaded ` + regexp.QuoteMeta(name) +
			` from ` + regexp.QuoteMeta(run.launcher.url(name)) + `: ` + regexp.QuoteMeta(formatMB(hundredthsMB(info.Size()))) +
			` \(` + strconv.FormatInt(info.Size(), 10) + ` bytes\) in \d+\.\d\d s\.`)
		if !line.MatchString(log) {
			t.Errorf("the Startup log does not show %s downloaded from %s with its %d bytes as %s, rounded up as the start card rounds it, and its duration\n%s",
				name, run.launcher.url(name), info.Size(), formatMB(hundredthsMB(info.Size())), log)
		}
		if requested := run.site.count(run.launcher.path(name)); requested != 1 {
			t.Errorf("the guest asked the site for %s %d times, want once: whole, never resumed", name, requested)
		}
	}
	for _, archive := range []string{run.launcher.zeArchive, run.launcher.configArchive} {
		if !okLine("Verified " + archive + ": its SHA-256 matches " + run.launcher.checksums + ".").MatchString(log) {
			t.Errorf("the Startup log does not show %s passing its checksum check\n%s", archive, log)
		}
	}
}

// requireNoRouter checks that the start ended with the launcher's failure and
// that neither router started.
func requireNoRouter(t *testing.T, run *labRun, log string) {
	t.Helper()
	if status := run.status(t); !strings.Contains(status, "Router startup ended with exit code 1.") {
		t.Errorf("the status %q does not say the router startup ended with the launcher's exit code 1", status)
	}
	if strings.Contains(log, "is ready.") {
		t.Errorf("a router reported ready after the launcher failed\n%s", log)
	}
	if disabled := run.read(t, `String(document.querySelector('[data-console="ze1"]').disabled && `+
		`document.querySelector('[data-console="ze2"]').disabled)`); disabled != "true" {
		t.Error("a router's CLI can be selected after the launcher failed")
	}
}

// VALIDATES: AC-4, AC-14 and Wiring Test row 6. The page, served with COOP
// same-origin and COEP require-corp, imports the SDK as build-browser.mjs
// writes it and boots the image of a real lab build, both from a second
// origin answering only access-control-allow-origin: *, as the nightly site
// does. Inside the guest, ze-lab start downloads SHA256SUMS and both archives
// from the nightly host name once each, the Ze archive being the lab's
// stripped ze-linux-arm64-lab.tar.gz, which publish-ze wrote from the preview
// bundle; it never asks for the full ze-linux-arm64.tar.gz the site also
// holds. It verifies both archives, unpacks the stripped Ze
// and the configs and reports the version and commit of the preview build the
// site was assembled from, in that order, then starts Ze1 and Ze2, whose BGP
// session reaches Established. The page runs cross-origin isolated, the
// kernel worker's entry module comes from the site, and the page throws no
// uncaught exception.
// PREVENTS: a lab that boots only with its SDK on the website's own origin, a
// download that is resumed or fetched twice, a router started before its
// binary was checked, and a Startup log that hides where Ze came from.
func TestRouterLabLauncherDownloadsNightly(t *testing.T) {
	run := newLabRun(t, guestAnswerPlain, nil)
	run.requireStarted(t, "#router-lab-start")
	log := run.startupLog(t)
	if isolated := run.read(t, `String(crossOriginIsolated)`); isolated != "true" {
		t.Errorf("the page under COOP and COEP is not cross-origin isolated (crossOriginIsolated is %s)", isolated)
	}
	if !okLine("Linux booted with 1 vCPU and 384 MiB of RAM.").MatchString(log) {
		t.Errorf("the Startup log does not show Linux booted with its vCPU and RAM\n%s", log)
	}
	buildDirectory := "/router-lab/" + run.lab.BuildDirectory + "/"
	for _, path := range []string{
		"/router-lab/" + run.lab.SDK.Entry, "/router-lab/" + run.lab.Image.Path, buildDirectory + "web/web-worker-entry.mjs",
	} {
		if !strings.HasPrefix(path, buildDirectory) {
			t.Fatalf("router-lab/build.json names %s outside its build directory %s", path, buildDirectory)
		}
		if run.site.count(path) == 0 {
			t.Errorf("the page never asked the nightly site for %s", path)
		}
	}
	requireDownloaded(t, run, log)
	// The site holds the full arm64 archive beside the lab's, so the guest
	// could ask for it; it never does (AC-4).
	if _, err := os.Stat(filepath.Join(run.root, run.launcher.directory, fullArm64Archive)); err != nil {
		t.Fatalf("the assembled nightly site holds no %s, so its absence from the guest's requests proves nothing: %v", fullArm64Archive, err)
	}
	if requested := run.site.count(run.launcher.path(fullArm64Archive)); requested != 0 {
		t.Errorf("the guest asked the site for the full %s %d times; it downloads only the lab archive %s", fullArm64Archive, requested, run.launcher.zeArchive)
	}
	if len(run.ze.Commit) < 12 {
		t.Fatalf("ze/build.json names the commit %q", run.ze.Commit)
	}
	// The line names the version, the build date and the commit once:
	// "Ze version: ze nightly-26.51.40 (built <date>), commit <12 hex>".
	version := regexp.MustCompile(`\[ OK \] \[\d\d:\d\d:\d\d UTC\] Ze version: ze ` + regexp.QuoteMeta(run.ze.Version) +
		` \(built [^)\n]+\), commit ` + run.ze.Commit[:12] + `\n`)
	if !version.MatchString(log) {
		t.Errorf("the Startup log does not show Ze version %s and commit %s\n%s", run.ze.Version, run.ze.Commit[:12], log)
	}
	// Download, verify, unpack, start: each step's first line comes after
	// the one before.
	previous, previousIndex := "", -1
	for _, step := range []string{
		"Downloaded " + run.launcher.checksums + " ", "Verified " + run.launcher.zeArchive + ":", "Unpacked /usr/bin/ze",
		"Ze version: ", "Ze1 is ready.", "Ze2 is ready.",
	} {
		index := strings.Index(log, step)
		if index <= previousIndex {
			t.Fatalf("the Startup log shows %q at %d, not after %q at %d\n%s", step, index, previous, previousIndex, log)
		}
		previous, previousIndex = step, index
	}
	run.requireEstablished(t)
	if thrown := run.uncaught(); len(thrown) > 0 {
		t.Errorf("the page threw uncaught exceptions: %v", thrown)
	}
}

// VALIDATES: AC-5. The site serves ze-linux-arm64-lab.tar.gz with one byte
// changed and SHA256SUMS as published. The launcher downloads all three
// files, refuses the archive by its checksum, names the archive, the digest
// SHA256SUMS lists and the one it received, says that pressing Start lab
// again downloads it again, unpacks nothing and starts no router.
// PREVENTS: running an unverified binary, and a refusal that does not say
// which digest was expected and which arrived.
func TestRouterLabLauncherRefusesBadChecksum(t *testing.T) {
	var expected, received string
	run := newLabRun(t, guestAnswerPlain, func(root string, launcher launcherSite) {
		archive := filepath.Join(root, launcher.directory, launcher.zeArchive)
		content, err := os.ReadFile(archive)
		if err != nil {
			t.Fatal(err)
		}
		content[len(content)/2] ^= 0xff
		if err := os.WriteFile(archive, content, 0o644); err != nil { //nolint:gosec // G306: a site file the test server reads
			t.Fatal(err)
		}
		digest := sha256.Sum256(content)
		received = hex.EncodeToString(digest[:])
		checksums, err := os.ReadFile(filepath.Join(root, launcher.directory, launcher.checksums))
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.SplitSeq(string(checksums), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[1] == launcher.zeArchive {
				expected = fields[0]
			}
		}
		if expected == "" {
			t.Fatalf("%s lists no SHA-256 for %s", launcher.checksums, launcher.zeArchive)
		}
	})
	if expected == received {
		t.Fatal("changing a byte of the archive left its SHA-256 as SHA256SUMS lists it")
	}
	if run.startup(t, "#router-lab-start") {
		t.Fatal("both routers started from an archive that fails its checksum")
	}
	log := run.startupLog(t)
	for _, message := range []string{
		run.launcher.zeArchive + " failed its checksum check, so nothing was unpacked and no router was started.",
		"Expected SHA-256 (from " + run.launcher.url(run.launcher.checksums) + "): " + expected,
		"Received SHA-256: " + received,
		"Press Start lab again to download it again.",
	} {
		if !strings.Contains(log, message) {
			t.Errorf("the Startup log does not say %q\n%s", message, log)
		}
	}
	if strings.Contains(log, "Unpacked ") || strings.Contains(log, "Ze version: ") {
		t.Errorf("the launcher unpacked or ran Ze from an archive that failed its checksum\n%s", log)
	}
	requireNoRouter(t, run, log)
}

// VALIDATES: AC-19 and Wiring Test row 7. The local nightly site answers each
// file the guest downloads with Content-Encoding: gzip, the encoded
// Content-Length, access-control-allow-origin: * and no
// Access-Control-Expose-Headers, as Pages may. Each is answered encoded
// exactly once; the guest receives it decoded and whole, so the Startup log
// shows each file's decoded size, both archives pass their checksum check,
// and Ze2's BGP session with Ze1 reaches Established.
// PREVENTS: a file cut to the encoded length, which a guest that trusts the
// Content-Length the browser shows for a cross-origin answer would receive.
// Without the framing hunk of sdk-guest-network.patch, the launcher refuses
// the archive with the AC-5 message and this test fails.
func TestRouterLabDownloadsACompressedArchive(t *testing.T) {
	run := newLabRun(t, guestAnswerGzip, nil)
	run.requireStarted(t, "#router-lab-start")
	for _, name := range run.launcher.downloads() {
		if encoded := run.site.encodedCount(run.launcher.path(name)); encoded != 1 {
			t.Errorf("the site answered %s gzip-encoded %d times, want once", name, encoded)
		}
	}
	requireDownloaded(t, run, run.startupLog(t))
	run.requireEstablished(t)
}

// VALIDATES: AC-8. With both routers ready, the Linux shell resolves a name
// the page does not map and connects to an address it does not route: the
// lookup fails with BusyBox wget's "bad address" and the connection with
// "Connection refused", each within one second of guest time. The mapped
// host name still answers, so the failures are the page's refusals and not
// a dead network.
// PREVENTS: a guest that waits on the SDK's wisp handshake timer before an
// unmapped name fails, and a lab that reaches any destination but the
// nightly site.
func TestRouterLabRefusesUnmappedNames(t *testing.T) {
	run := newLabRun(t, guestAnswerPlain, nil)
	run.requireStarted(t, "#router-lab-start")
	run.openConsole(t, "shell")
	checksums := run.launcher.path(run.launcher.checksums)
	before := run.site.count(checksums)
	probes := run.probeGuest(t, [][2]string{
		{"NAME", "http://unmapped.invalid/"},
		{"ADDR", "http://192.0.2.1/"},
		{"MAPPED", run.launcher.url(run.launcher.checksums)},
	})
	for _, refused := range []struct{ name, kind string }{{"NAME", "notfound"}, {"ADDR", "refused"}} {
		probe := probes[refused.name]
		if probe.exitCode == 0 || probe.kind != refused.kind {
			t.Errorf("probe %s: wget exited %d with a %s failure, want a %s failure\nconsole:\n%s",
				refused.name, probe.exitCode, probe.kind, refused.kind, run.console())
		}
		if probe.hundredths < 0 || probe.hundredths >= 100 {
			t.Errorf("probe %s took %d hundredths of a second, want under one second", refused.name, probe.hundredths)
		}
	}
	if mapped := probes["MAPPED"]; mapped.exitCode != 0 {
		t.Errorf("the mapped host name did not answer the guest: wget exited %d\nconsole:\n%s", mapped.exitCode, run.console())
	}
	if after := run.site.count(checksums); after != before+1 {
		t.Errorf("the site saw %d requests for %s from the mapped probe, want 1", after-before, checksums)
	}
}

// VALIDATES: AC-9 and A-4. A lab started from the nightly site, its net
// device attached, is paused and saved in the browser; after a reload the
// page offers Resume, and Resume restores it: the launcher reports the Ze it
// already downloaded and the guest downloads nothing, both routers report
// ready, each CLI reconnects and shows its BGP session with the other router
// Established, and the net device still reaches the nightly site.
// PREVENTS: a pause that fails with the net device attached, a resume that
// downloads Ze again, and a resumed guest that lost its network.
func TestRouterLabPauseResumeWithNetwork(t *testing.T) {
	run := newLabRun(t, guestAnswerPlain, nil)
	run.requireStarted(t, "#router-lab-start")
	run.poll(t, "Pause lab being offered", `!document.querySelector('#router-lab-pause').hidden`, time.Minute)
	run.click(t, "#router-lab-pause")
	run.poll(t, "the lab saving its paused VM",
		statusText+` === 'Lab paused.' && !document.querySelector('#router-lab-resume').hidden`, 5*time.Minute)
	run.load(t)
	if hidden := run.read(t, `String(document.querySelector('#router-lab-resume').hidden)`); hidden != "false" {
		t.Fatal("Resume lab is not offered after a reload of the page that paused the lab")
	}
	before := run.site.requested()
	run.requireStarted(t, "#router-lab-resume")
	log := run.startupLog(t)
	if !okLine("Linux resumed with ").MatchString(log) {
		t.Errorf("the Startup log does not show Linux resumed\n%s", log)
	}
	if !okLine("Ze is already downloaded and verified").MatchString(log) {
		t.Errorf("the resumed launcher did not report the Ze it downloaded before the pause\n%s", log)
	}
	after := run.site.requested()
	for _, name := range run.launcher.downloads() {
		if path := run.launcher.path(name); after[path] != before[path] {
			t.Errorf("the resumed guest downloaded %s %d more times, want none", name, after[path]-before[path])
		}
	}
	// Each CLI is asked for its peer's name and state alone. The whole peer
	// row is one JSON line that wraps past the rows the CLI's output pane
	// shows, so its "state" key never reached the screen. The peer names are
	// the ones the lab configs give (third_party/unkernel/nightly.py,
	// LAB_ROUTERS).
	for _, router := range []struct{ view, peer string }{{"ze1", "Ze2"}, {"ze2", "Ze1"}} {
		run.openConsole(t, router.view)
		run.typeLine(t, "show bgp peer | select name state | json compact")
		run.awaitText(t, router.view+"'s CLI after the resume",
			`{"name":"`+router.peer+`","state":"established"}`, bgpTimeout)
	}
	run.openConsole(t, "shell")
	checksums := run.launcher.path(run.launcher.checksums)
	sent := run.site.count(checksums)
	if probe := run.probeGuest(t, [][2]string{{"NET", run.launcher.url(run.launcher.checksums)}})["NET"]; probe.exitCode != 0 {
		t.Errorf("the resumed guest could not reach the nightly site: wget exited %d\nconsole:\n%s", probe.exitCode, run.console())
	}
	if run.site.count(checksums) != sent+1 {
		t.Errorf("the resumed guest's download of %s never reached the site", checksums)
	}
}

// VALIDATES: AC-6. The site stops answering the three files the guest
// downloads while it still serves the page's descriptors, the SDK and the
// image. Within 60 seconds of the guest's first download reaching the site,
// the launcher prints the address it tried, wget's error and the fix (open
// the address in a browser tab, then press Start lab again), and no router
// starts.
// PREVENTS: a start that hangs on a silent site, and a failure that does not
// say which address to check.
func TestRouterLabLauncherReportsUnreachableNightly(t *testing.T) {
	run := newLabRun(t, guestAnswerSilent, nil)
	if run.startup(t, "#router-lab-start") {
		t.Fatal("both routers started from a site that never answered the guest")
	}
	failed := time.Now()
	first, asked := run.site.firstGuestRequest()
	if !asked {
		t.Fatalf("the guest never asked the site for a download\n%s", run.diagnosis())
	}
	if took := failed.Sub(first); took > time.Minute {
		t.Errorf("the launcher reported the silent site %s after its first download reached it, want within 60 s", took.Round(time.Second))
	}
	log := run.startupLog(t)
	address := run.launcher.url(run.launcher.checksums)
	for _, message := range []string{
		"Ze could not be downloaded from " + address + ".",
		"Open " + address + " in a browser tab. When it loads, press Start lab again.",
	} {
		if !strings.Contains(log, message) {
			t.Errorf("the Startup log does not say %q\n%s", message, log)
		}
	}
	if !regexp.MustCompile(`Error: \S`).MatchString(log) {
		t.Errorf("the Startup log does not give wget's error\n%s", log)
	}
	if strings.Contains(log, "Downloaded ") {
		t.Errorf("the launcher reported a download from a site that never answered\n%s", log)
	}
	requireNoRouter(t, run, log)
}
