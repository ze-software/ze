package testdeployment

// The VPP interface proof, driven as functions.
//
// Goal: pin the parts of the run that the argv comparison beside the script
// (internal/le/test/deployment/vppiface_test.go) cannot reach. These parts are the
// scenario table's own invariants, the container and daemon arguments and the
// rule that a probe uses to produce an answer. Method: call each builder and
// read what it answers, with no Docker and no container anywhere.

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// VALIDATES: a scenario whose run was interrupted ends at once with the
// interruption as its error, never a FAIL. Method: a canceled root and a Docker
// fixture that refuses every exec under it, as dockerd does after a Ctrl-C.
// PREVENTS: awaitFeature polling a VPP nobody can query until ScenarioWait ran
// out, then answering "not observed", a FAIL verdict for a feature the run never
// finished probing (vpp-iface on the ze Colima profile, 2026-10-21: a FAIL
// 24 s after one Ctrl-C).
func TestAnInterruptedScenarioEndsWithTheInterruption(t *testing.T) {
	v := fixtureVPPIface(t)
	v.ScenarioWait = 3 * time.Second
	v.Docker = interoplab.NewFixtureDocker(&argvRecorder{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v.ctx = ctx

	started := time.Now()
	_, matched, err := v.awaitFeature("ze-vpp-iface-test", &vppScenarios[0])
	elapsed := time.Since(started)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("awaitFeature answered error %v, want the interruption (context.Canceled)", err)
	}
	if matched {
		t.Fatal("awaitFeature reported the feature seen on a run nobody could query")
	}
	if elapsed >= scenarioPoll {
		t.Fatalf("awaitFeature took %s after the interruption, want under one poll (%s)", elapsed, scenarioPoll)
	}
}

// fixtureVPPIface answers a run over a checkout carrying the one file the build
// tags derive from.
func fixtureVPPIface(t *testing.T) *vppIface {
	t.Helper()

	tree := t.TempDir()
	manifest := "ze_bgp internal/component/bgp\nze_vpp internal/component/vpp\nze_web internal/component/web\n"
	if err := os.WriteFile(filepath.Join(tree, "feature-gates.txt"), []byte(manifest), 0o600); err != nil {
		t.Fatalf("write the fixture manifest: %v", err)
	}

	return &vppIface{
		Tree: tree, Image: VPPImage, Platform: VPPPlatform, Goarch: VPPGoarch,
		SocketWait: VPPSocketWait, ScenarioWait: VPPScenarioWait, Progress: io.Discard,
	}
}

// VALIDATES: the shared table declares seven features and the standalone table
// declares three interface features, each with unique names, required fields,
// and non-overlapping configuration files.
// PREVENTS: a new scenario added with a field left empty, which would probe
// nothing and pass on the first poll.
func TestEveryScenarioNamesAFileAProbeAndANeedle(t *testing.T) {
	if len(vppScenarios) != 7 {
		t.Fatalf("the shared table holds %d scenarios, want 7", len(vppScenarios))
	}
	if len(standaloneScenarios) != 3 {
		t.Fatalf("the standalone table holds %d scenarios, want 3", len(standaloneScenarios))
	}

	files := map[string]bool{}
	seenFeatures := map[string]bool{}
	for i := range vppScenarios {
		one := &vppScenarios[i]
		switch {
		case one.feature == "":
			t.Errorf("scenario %d has no feature name", i)
		case one.file == "":
			t.Errorf("scenario %q writes no configuration file", one.feature)
		case one.config == "":
			t.Errorf("scenario %q has an empty configuration", one.feature)
		case one.probe == "":
			t.Errorf("scenario %q puts no query to VPP", one.feature)
		case len(one.needles) == 0:
			t.Errorf("scenario %q looks for nothing in VPP's answer", one.feature)
		case one.provenDetail == "" || one.missingDetail == "":
			t.Errorf("scenario %q has no sentence for one of its two outcomes", one.feature)
		}
		if seenFeatures[one.feature] {
			t.Errorf("duplicate scenario feature %q", one.feature)
		}
		seenFeatures[one.feature] = true
		if files[one.file] {
			t.Errorf("two scenarios write %q, so one overwrites the other", one.file)
		}
		files[one.file] = true

		if len(one.needsPlugins) > 0 && one.skipDetail == "" {
			t.Errorf("scenario %q is gated on a plugin and has no skip reason", one.feature)
		}
		if len(one.needsPlugins) == 0 && one.skipDetail != "" {
			t.Errorf("scenario %q carries a skip reason it can never print", one.feature)
		}
	}
	for i := range standaloneScenarios {
		one := &standaloneScenarios[i]
		switch {
		case one.feature == "":
			t.Errorf("standalone scenario %d has no feature name", i)
		case one.prove == nil:
			t.Errorf("standalone scenario %q has no proof function", one.feature)
		case one.proven == "" || one.missing == "":
			t.Errorf("standalone scenario %q has no sentence for one of its two outcomes", one.feature)
		}
		if seenFeatures[one.feature] {
			t.Errorf("duplicate scenario feature %q across shared and standalone tables", one.feature)
		}
		seenFeatures[one.feature] = true
	}
}

// VALIDATES: LCP is enabled in the two scenarios that prove something about its
// pairs and in no other, and each of them is gated on the plugin.
// PREVENTS: the failure the comment in vppifacescenarios.go names. When LCP is
// enabled, ze creates an lcp_itf_pair for every loopback. This fails the whole
// apply on a VPP build without linux_cp_plugin.so. Thus, a scenario that enables
// it without a plugin gate fails because of its own configuration.
func TestOnlyTheGatedScenarioEnablesLCP(t *testing.T) {
	for i := range vppScenarios {
		one := &vppScenarios[i]
		enabled := strings.Contains(one.config, "lcp { enabled true;")
		if enabled && !slices.Contains(one.needsPlugins, LinuxCPPlugin) {
			t.Errorf("scenario %q enables LCP without gating on the plugin", one.feature)
		}
		wanted := one.feature == "lcp-pair" || one.feature == "interface-delete"
		if enabled != wanted {
			t.Errorf("scenario %q enables LCP: %v, want %v", one.feature, enabled, wanted)
		}
	}
}

// VALIDATES: the container mounts the checkout at /src and the scratch directory
// at /run/vpp, runs with its grants on the named platform, and does not start
// the image's own entry point.
// PREVENTS: a rewrite that drops the TUN device, which VPP needs to create tap
// interfaces, and whose absence looks like a ze defect.
func TestTheVPPContainerMountsTheTreeAndTheScratch(t *testing.T) {
	run := fixtureVPPIface(t)
	work := filepath.Join(run.Tree, "tmp", "evidence", "vpp-iface-1")
	spec := run.containerSpec("ze-vpp-iface-1", work)
	if !spec.WritableNetSysctl {
		t.Error("the VPP container spec does not set WritableNetSysctl")
	}
	line := strings.Join(detachedArgv(t, spec), " ")

	for _, want := range []string{
		"--device /dev/net/tun", "--platform linux/amd64", "--entrypoint sleep",
		"--security-opt systempaths=unconfined",
		run.Tree + ":/src", work + ":/run/vpp", VPPImage,
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the container argv does not carry %q:\n%s", want, line)
		}
	}
}

// VALIDATES: ze is started with the `start` keyword in front of its
// configuration path.
// PREVENTS: the regression learned 1248 records. The CLI no longer supports the
// bare `ze <config>` launch form. Thus, a positional path now fails with
// "unknown command". This looks like a broken image instead of a wrong
// invocation.
// TestTheDaemonIsStartedWithTheStartKeyword validates that ze is started
// with `start` and the managed VPP environment variables.
func TestTheDaemonIsStartedWithTheStartKeyword(t *testing.T) {
	run := fixtureVPPIface(t)
	argv := execArgv(t, run.daemonExec("ze-vpp-iface-1", daemonRel(run.Goarch), "tunnel.conf"))

	line := strings.Join(argv, " ")
	if !strings.HasSuffix(line, "start /run/ze/tunnel.conf/ze.conf") {
		t.Errorf("the daemon argv does not end at its isolated explicit configuration:\n%s", line)
	}
	if !strings.Contains(line, "/src/tmp/evidence/bin/ze-linux-amd64") {
		t.Errorf("the daemon argv does not name the cross-compiled binary inside the mount:\n%s", line)
	}
	for _, wantEnv := range []string{
		"ZE_CONFIG_DIR=/run/ze/tunnel.conf",
		"ZE_BACKUP_DIRECTORY=/run/ze/backups",
		"ZE_FOLDER=/var/lib/ze-vpp-folder",
	} {
		if !strings.Contains(line, wantEnv) {
			t.Errorf("the daemon argv does not select %q:\n%s", wantEnv, line)
		}
	}
	if strings.Contains(line, "ZE_TEST_VPP_SYSTEMD") {
		t.Errorf("the daemon argv unexpectedly contains removed test-only env ZE_TEST_VPP_SYSTEMD:\n%s", line)
	}
}

// VALIDATES: a query's words reach vppctl as separate arguments, behind the CLI
// socket the startup configuration creates.
// PREVENTS: a query passed as one string, which vppctl reads as an unknown
// command and answers with an error that the old matching rule then accepted as
// evidence.
func TestAQueryReachesVppctlAsWords(t *testing.T) {
	argv := vppctlArgs("show gre tunnel")
	want := []string{"vppctl", "-s", vppCLISock, "show", "gre", "tunnel"}
	if len(argv) != len(want) {
		t.Fatalf("the query argv is %v, want %v", argv, want)
	}
	for i := range want {
		if argv[i] != want[i] {
			t.Errorf("word %d is %q, want %q", i, argv[i], want[i])
		}
	}
}

// VALIDATES: the scratch directory holds VPP's startup file and every scenario's
// configuration in a separate directory for its database tree.
// PREVENTS: a scenario whose configuration was never written, which starts ze on
// a path that does not exist and reports the feature as absent.
func TestTheScratchDirectoryHoldsEveryConfiguration(t *testing.T) {
	run := fixtureVPPIface(t)
	work := t.TempDir()
	if err := run.writeScratch(work); err != nil {
		t.Fatalf("write the scratch directory: %v", err)
	}

	body, err := os.ReadFile(filepath.Join(work, "startup.conf")) //nolint:gosec // a path this test made
	if err != nil {
		t.Fatalf("read the VPP startup file: %v", err)
	}
	if !strings.Contains(string(body), "cli-listen /run/vpp/cli.sock") {
		t.Errorf("the startup file does not create the CLI socket the queries use:\n%s", body)
	}
	if vppCLISock != "/run/vpp/cli.sock" {
		t.Errorf("vppCLISock = %q, want /run/vpp/cli.sock", vppCLISock)
	}
	if vppManagedCLISock != "/run/ze-vpp/cli.sock" {
		t.Errorf("vppManagedCLISock = %q, want /run/ze-vpp/cli.sock", vppManagedCLISock)
	}
	for name, cfg := range map[string]string{"vppBase": vppBase, "vppBaseLCP": vppBaseLCP} {
		if !strings.Contains(cfg, "api-socket /run/vpp/api.sock;") {
			t.Errorf("%s must target external /run/vpp/api.sock:\n%s", name, cfg)
		}
	}
	for name, cfg := range map[string]string{"vppManagedBase": vppManagedBase, "vppManagedBaseLCP": vppManagedBaseLCP} {
		if !strings.Contains(cfg, "api-socket "+vppManagedAPISock+";") {
			t.Errorf("%s must target managed %s:\n%s", name, vppManagedAPISock, cfg)
		}
	}

	for i := range vppScenarios {
		one := &vppScenarios[i]
		wantExt := one.feature == "ze-restart"
		if one.legacyExternal != wantExt {
			t.Errorf("%s legacyExternal = %t, want %t", one.feature, one.legacyExternal, wantExt)
		}
		wantSock := vppManagedAPISock
		if wantExt {
			wantSock = "/run/vpp/api.sock"
		}
		if !strings.Contains(one.config, "api-socket "+wantSock+";") {
			t.Errorf("%s config missing api-socket %s:\n%s", one.feature, wantSock, one.config)
		}
		written, err := os.ReadFile(filepath.Join(work, "ze", one.file, "ze.conf")) //nolint:gosec // a path this test made
		if err != nil {
			t.Errorf("read %s: %v", one.file, err)
			continue
		}
		if string(written) != one.config {
			t.Errorf("%s does not carry the scenario's configuration", one.file)
		}
	}

	if info, err := os.Stat(filepath.Join(work, "ze")); err != nil || !info.IsDir() {
		t.Errorf("the daemon's configuration directory was not made: %v", err)
	}
}

// VALIDATES: a needle is matched without regard to case.
// PREVENTS: a probe that misses because VPP capitalised a heading. Every needle
// is a VPP object name or a port number, and the case of the surrounding text
// varies between releases.
func TestANeedleIsMatchedWithoutRegardToCase(t *testing.T) {
	cases := []struct {
		text    string
		needles []string
		want    bool
	}{
		{"Rx     mdst0", []string{"rx", "both"}, true},
		{"BOTH   mdst0", []string{"rx", "both"}, true},
		{"span table is empty", []string{"rx", "both"}, false},
		{"", []string{"rx"}, false},
		{"anything", nil, false},
	}
	for _, one := range cases {
		if got := containsAny(one.text, one.needles); got != one.want {
			t.Errorf("containsAny(%q, %v) = %v, want %v", one.text, one.needles, got, one.want)
		}
	}
}

// VALIDATES: evidence is bounded at the same tail every other answer in this
// package is bounded by.
// PREVENTS: a VPP interface listing of unbounded length reaching a JSON
// document, where the lines that explain a failure are the last ones anyway.
func TestEvidenceIsBoundedAtTheSharedTail(t *testing.T) {
	var builder strings.Builder
	for i := range LogTailLines * 3 {
		builder.WriteString("line ")
		builder.WriteByte(byte('0' + i%10))
		builder.WriteByte('\n')
	}

	lines := tailLines(builder.String())
	if len(lines) != LogTailLines {
		t.Fatalf("a long answer produced %d lines, want %d", len(lines), LogTailLines)
	}
	if tailLines("") != nil {
		t.Error("an empty answer produced lines")
	}
	if got := tailLines("one\ntwo\n"); len(got) != 2 || got[1] != "two" {
		t.Errorf("a short answer produced %v, want the two lines it holds", got)
	}
}

// VALIDATES: VPPInterfaceFeatures derives from both the shared and standalone
// interface scenario slices, selectVPPIfaceScenarios routes vlan-qos-reload,
// interface-delete, mpls-tap-reuse, and rsvpte-transit-swap cleanly, unknown
// names return an opererr listing all valid scenarios, and standalone
// containers never request --privileged or SYS_ADMIN.
// PREVENTS: promoted standalone proofs disappearing from feature reporting or
// scenario selection.
func TestVPPIfaceSelectionIncludesStandaloneProofs(t *testing.T) {
	features := VPPInterfaceFeatures()
	if want := len(vppScenarios) + len(standaloneScenarios); len(features) != want {
		t.Fatalf("VPPInterfaceFeatures returned %d features (%v), want %d", len(features), features, want)
	}
	for _, want := range []string{"vlan-qos-reload", "interface-delete", "mpls-tap-reuse", "rsvpte-transit-swap"} {
		if !slices.Contains(features, want) {
			t.Errorf("VPPInterfaceFeatures missing %q: %v", want, features)
		}
	}

	selected, err := selectVPPIfaceScenarios("vlan-qos-reload,interface-delete,mpls-tap-reuse")
	if err != nil {
		t.Fatalf("selectVPPIfaceScenarios: %v", err)
	}
	if len(selected.shared) != 1 || selected.shared[0].feature != "interface-delete" {
		t.Fatalf("shared selection = %v, want [interface-delete]", selected.shared)
	}
	if len(selected.standalone) != 2 || selected.standalone[0].feature != "vlan-qos-reload" || selected.standalone[1].feature != "mpls-tap-reuse" {
		t.Fatalf("standalone selection = %v, want [vlan-qos-reload mpls-tap-reuse]", selected.standalone)
	}
	if len(selected.bgp) != 0 {
		t.Fatalf("bgp selection = %d, want 0", len(selected.bgp))
	}

	onlyQoS, err := selectVPPIfaceScenarios("vlan-qos-reload")
	if err != nil {
		t.Fatalf("select vlan-qos-reload: %v", err)
	}
	if len(onlyQoS.shared) != 0 || len(onlyQoS.standalone) != 1 || onlyQoS.standalone[0].feature != "vlan-qos-reload" || len(onlyQoS.bgp) != 0 {
		t.Fatalf("vlan-qos-reload selection unexpected: shared=%d standalone=%d bgp=%d",
			len(onlyQoS.shared), len(onlyQoS.standalone), len(onlyQoS.bgp))
	}

	onlyMPLS, err := selectVPPIfaceScenarios("mpls-tap-reuse")
	if err != nil {
		t.Fatalf("select mpls-tap-reuse: %v", err)
	}
	if len(onlyMPLS.shared) != 0 || len(onlyMPLS.standalone) != 1 || onlyMPLS.standalone[0].feature != "mpls-tap-reuse" || len(onlyMPLS.bgp) != 0 {
		t.Fatalf("mpls-tap-reuse selection unexpected: shared=%d standalone=%d bgp=%d",
			len(onlyMPLS.shared), len(onlyMPLS.standalone), len(onlyMPLS.bgp))
	}

	onlyRSVPTE, err := selectVPPIfaceScenarios("rsvpte-transit-swap")
	if err != nil {
		t.Fatalf("select rsvpte-transit-swap: %v", err)
	}
	if len(onlyRSVPTE.shared) != 0 || len(onlyRSVPTE.standalone) != 1 || onlyRSVPTE.standalone[0].feature != "rsvpte-transit-swap" || len(onlyRSVPTE.bgp) != 0 {
		t.Fatalf("rsvpte-transit-swap selection unexpected: shared=%d standalone=%d bgp=%d",
			len(onlyRSVPTE.shared), len(onlyRSVPTE.standalone), len(onlyRSVPTE.bgp))
	}

	_, err = selectVPPIfaceScenarios("no-such-scenario")
	if err == nil {
		t.Fatal("unknown scenario name was accepted")
	}
	for _, want := range []string{"no-such-scenario", "vlan-qos-reload", "interface-delete", "mpls-tap-reuse", "rsvpte-transit-swap"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("unknown scenario refusal missing %q: %v", want, err)
		}
	}

	run := fixtureVPPIface(t)
	for i := range standaloneScenarios {
		one := &standaloneScenarios[i]
		lab := newStandaloneLab(run, one, filepath.Join(run.Tree, "tmp", one.feature))
		plan := lab.plan(func(context.Context, *interoplab.CheckContext) error { return nil })
		for _, peer := range plan.Peers {
			args := strings.Join(peer.Arguments, " ")
			if strings.Contains(args, "--privileged") {
				t.Errorf("%s: peer %s requests --privileged", one.feature, peer.Name)
			}
			if slices.Contains(peer.Capabilities, bgpCapabilitySysAdmin) {
				t.Errorf("%s: peer %s requests SYS_ADMIN", one.feature, peer.Name)
			}
		}
	}
}

// TestVPPReadyWaitExpandsDefaultAndPreservesOverride validates that default or
// zero ScenarioWait expands to vppManagedReadyWait while custom test overrides
// remain intact.
func TestVPPReadyWaitExpandsDefaultAndPreservesOverride(t *testing.T) {
	if got := (&vppIface{}).vppReadyWait(); got != vppManagedReadyWait {
		t.Fatalf("zero ScenarioWait: vppReadyWait() = %v, want %v", got, vppManagedReadyWait)
	}
	if got := (&vppIface{ScenarioWait: VPPScenarioWait}).vppReadyWait(); got != vppManagedReadyWait {
		t.Fatalf("default ScenarioWait: vppReadyWait() = %v, want %v", got, vppManagedReadyWait)
	}
	if got := (&vppIface{ScenarioWait: 3 * time.Second}).vppReadyWait(); got != 3*time.Second {
		t.Fatalf("custom ScenarioWait: vppReadyWait() = %v, want 3s", got)
	}
}
