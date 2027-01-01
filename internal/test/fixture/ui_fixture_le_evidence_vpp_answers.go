// Design: docs/contributing/running-commands.md -- le VPP evidence answers functional fixture

package fixture

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	testdeployment "github.com/ze-software/ze/internal/le/test/deployment"
	"github.com/ze-software/ze/internal/test/vppcleartext"
)

func init() {
	Register("ui/le-evidence-vpp-answers", uiDriver(leEvidenceVPPAnswers))
}

type uiLeEvidenceVppAnswersCommandResult struct {
	stdout string
	stderr string
	code   int
}

type leOptions struct {
	record  string
	cmdline string
	total   string
}

func leEvidenceVPPAnswers(ctx context.Context) error {
	// The le child reads the checkout out of its own environment, so this
	// fixture only holds it to the variable being set: an unset one sends the
	// evidence run at whatever tree the temporary directory sits under.
	repo := os.Getenv("ZE_REPO_ROOT")
	if repo == "" {
		return errors.New("ZE_REPO_ROOT is not set")
	}
	work, _, err := temporaryLEFixtureWorkspace("le-evidence-vpp-answers-")
	if err != nil {
		return fmt.Errorf("create fixture working directory: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup

	goTool, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("find go tool: %w", err)
	}

	binary, err := nativeLEBinary()
	if err != nil {
		return err
	}

	fixtureRoot := filepath.Join(work, "fixture")
	if err := os.MkdirAll(fixtureRoot, 0o750); err != nil {
		return fmt.Errorf("create fixture checkout: %w", err)
	}
	for _, rel := range []string{pathGokrazyKernel, pathKernelBuilder, pathKernelBuilderPackage, fileGoMod, "internal/core", appliance.VPPBundlePatchesRel} {
		if err := copyFixtureTree(filepath.Join(repo, filepath.FromSlash(rel)), filepath.Join(fixtureRoot, filepath.FromSlash(rel))); err != nil {
			return fmt.Errorf("copy fixture %s: %w", rel, err)
		}
	}
	if err := os.WriteFile(filepath.Join(fixtureRoot, "feature-gates.txt"), []byte("ze_bgp internal/component/bgp\nze_vpp internal/component/vpp\n"), 0o600); err != nil {
		return fmt.Errorf("write fixture feature manifest: %w", err)
	}
	cacheHome := filepath.Join(work, "cache")
	hostArch := archAMD64
	if runtime.GOARCH == archARM64 {
		hostArch = archARM64
	}
	if err := seedCachedRuntimeKernel(fixtureRoot, cacheHome, hostArch); err != nil {
		return err
	}
	// The proofs run the amd64 VPP that ZE_VPP_DOCKER_GOARCH names below.
	vppArchive, err := seedCachedVPPBundle(fixtureRoot, cacheHome, archAMD64)
	if err != nil {
		return err
	}

	stubs := filepath.Join(work, "stubs")
	if err := os.MkdirAll(stubs, 0o750); err != nil {
		return fmt.Errorf("create stand-in directory: %w", err)
	}
	helperFile := filepath.Join(work, "vpp-evidence-helper.go")
	if err := os.WriteFile(helperFile, []byte(vppEvidenceHelperSource), 0o600); err != nil {
		return fmt.Errorf("write stand-in helper source: %w", err)
	}
	proofsFile := filepath.Join(work, "vpp-evidence-proofs.go")
	if err := os.WriteFile(proofsFile, []byte(vppEvidenceProofsSource), 0o600); err != nil {
		return fmt.Errorf("write stand-in proofs source: %w", err)
	}
	var buildOut, buildErr bytes.Buffer
	firstStub := filepath.Join(stubs, "docker")
	helperBuild := exec.CommandContext(ctx, goTool, "build", "-o", firstStub, helperFile, proofsFile) //nolint:gosec // the fixture chooses the program and its arguments
	helperBuild.Dir = work
	helperBuild.Env = overlayEnv(os.Environ(), map[string]string{envCGOEnabled: "0"})
	helperBuild.Stdout = &buildOut
	helperBuild.Stderr = &buildErr
	buildOut.Reset()
	buildErr.Reset()
	if err := helperBuild.Run(); err != nil {
		return fmt.Errorf("compile VPP command stand-ins: %w\n%s", err, buildErr.String())
	}
	helperBytes, err := os.ReadFile(firstStub) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read compiled stand-in: %w", err)
	}
	for _, name := range []string{"go", "qemu-system-x86_64", programQEMUAArch64, "sshpass", "mkfs.ext4", "debugfs"} {
		if err := os.WriteFile(filepath.Join(stubs, name), helperBytes, 0o755); err != nil { //nolint:gosec // the fixture writes an executable stand-in, so it needs the execute bit
			return fmt.Errorf("install %s stand-in: %w", name, err)
		}
	}
	if err := os.Chmod(firstStub, 0o755); err != nil { //nolint:gosec // the fixture writes an executable stand-in, so it needs the execute bit
		return fmt.Errorf("make docker stand-in executable: %w", err)
	}

	// The hugepage proof refuses to boot an arm64 appliance without aarch64 UEFI
	// firmware, and answers SKIP rather than an error when the file is absent
	// (errAarch64Firmware, internal/le/test/qemu/boot.go). Every other tool this run
	// needs already has a stand-in above, so the firmware gets one too: without
	// it the proof never reaches its assertions on an arm64 host, and the report
	// carries no `cmdline` because nothing was asked of a kernel.
	firmware := filepath.Join(work, "edk2-aarch64-code.fd")
	if err := os.WriteFile(firmware, []byte("ui fixture firmware"), 0o600); err != nil {
		return fmt.Errorf("write aarch64 firmware stand-in: %w", err)
	}

	runLE := func(args []string, options leOptions) uiLeEvidenceVppAnswersCommandResult {
		record := options.record
		if record == "" {
			record = filepath.Join(work, "docker-argv")
		}
		cmdline := options.cmdline
		if cmdline == "" {
			cmdline = "default_hugepagesz=2M hugepagesz=2M hugepages=64"
		}
		total := options.total
		if total == "" {
			total = "64"
		}
		var firstSPI, secondSPI textbuf.Buffer
		env := overlayEnv(os.Environ(), map[string]string{
			envPath:                  stubs + string(os.PathListSeparator) + os.Getenv("PATH"),
			envRepoRoot:              fixtureRoot,
			"XDG_CACHE_HOME":         cacheHome,
			"ZE_RECORD_DOCKER":       record,
			"ZE_VPP_WORK":            filepath.Join(work, "vpp-work"),
			"ZE_VPP_STATE":           filepath.Join(work, "vpp-state-"+filepath.Base(record)),
			"ZE_VPP_DOCKER_IMAGE":    "ligato/vpp-base:26.06-release",
			"ZE_VPP_DOCKER_PLATFORM": "linux/amd64",
			"ZE_VPP_DOCKER_GOARCH":   archAMD64,
			// The Docker stub answers for the scenarios that share one VPP, and
			// cannot play the containers of a standalone or BGP scenario.
			"ZE_VPP_IFACE_SCENARIO":  strings.Join(testdeployment.VPPSharedInterfaceFeatures(), ","),
			"ZE_VPP_STUB_SA1_SPI":    firstSPI.Uint32(vppcleartext.SPI).String(),
			"ZE_VPP_STUB_SA2_SPI":    secondSPI.Uint32(vppcleartext.UDPEncapSPI).String(),
			"ZE_VPP_HP_KEEP":         "1",
			"ZE_VPP_HP_SSH_PORT":     "34122",
			"ZE_VPP_HP_AARCH64_BIOS": firmware,
			"ZE_HP_CMDLINE":          cmdline,
			"ZE_HP_TOTAL":            total,
		})
		cmd := exec.CommandContext(ctx, binary, expandAreaArgv(args)...) //nolint:gosec // the fixture chooses the program and its arguments
		cmd.Dir = work
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
				code = exitErr.ExitCode()
			} else {
				code = -1
			}
		}
		return uiLeEvidenceVppAnswersCommandResult{stdout: stdout.String(), stderr: stderr.String(), code: code}
	}

	usage := runLE([]string{flagHelp}, leOptions{})
	page := usage.stdout + usage.stderr
	for _, name := range []string{areaDeployment, areaQEMU} {
		if !strings.Contains(page, name) {
			return fmt.Errorf("le --help does not list the %s command", name)
		}
	}

	for _, test := range []struct{ area, action string }{
		{areaDeployment, actionVPPIfaceTest},
		{areaQEMU, actionVPPHugepagesTest},
	} {
		listing := runLE([]string{test.area}, leOptions{})
		if listing.code != 0 {
			return fmt.Errorf("le %s exited %d", test.area, listing.code)
		}
		if !strings.Contains(listing.stdout, test.action) {
			return fmt.Errorf("le %s does not list %s: %q", test.area, test.action, listing.stdout)
		}
		if !strings.Contains(listing.stdout, "checks") {
			return fmt.Errorf("le %s does not mark %s read-only", test.area, test.action)
		}
	}

	ifaceRecord := filepath.Join(work, "iface-argv")
	proof := runLE([]string{areaDeployment, actionVPPIfaceTest, "|", renderJSON}, leOptions{record: ifaceRecord})
	if proof.code != 0 {
		return fmt.Errorf("the VPP interface proof exited %d:\nstdout: %s\nstderr: %s", proof.code,
			uiLeEvidenceVppAnswersTail(proof.stdout, 2400), uiLeEvidenceVppAnswersTail(proof.stderr, 800))
	}
	var iface map[string]any
	if err := json.Unmarshal([]byte(proof.stdout), &iface); err != nil {
		return fmt.Errorf("decode VPP interface proof: %w; output %q", err, proof.stdout)
	}
	for _, key := range []string{fieldImage, fieldContainer, "vpp-version", sectionPlugins, "scenarios", fieldPassed} {
		if _, ok := iface[key]; !ok {
			return fmt.Errorf("the proof answered no %q key: %v", key, uiLeEvidenceVppAnswersSortedKeys(iface))
		}
	}
	if passed, ok := iface["passed"].(bool); !ok || !passed {
		return errors.New("the proof did not reach a pass")
	}
	ifaceScenarios, ok := iface["scenarios"].([]any)
	if !ok {
		return fmt.Errorf("the proof scenarios have unexpected type %T", iface["scenarios"])
	}
	// The expected features come from the shared scenario table the stub runs,
	// so a new shared row is judged here without a second, hand-written copy.
	wantFeatures := testdeployment.VPPSharedInterfaceFeatures()
	ranFeatures := make([]string, 0, len(ifaceScenarios))
	for _, raw := range ifaceScenarios {
		one, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("the proof returned a non-object scenario: %T", raw)
		}
		if one["outcome"] != verdictPass {
			return fmt.Errorf("scenario %v answered %v: %v", one["feature"], one["outcome"], one["detail"])
		}
		feature, ok := one["feature"].(string)
		if !ok {
			return fmt.Errorf("the proof returned a scenario with no feature name: %v", one)
		}
		ranFeatures = append(ranFeatures, feature)
	}
	if !slices.Equal(ranFeatures, wantFeatures) {
		return fmt.Errorf("the proof ran features %v, want %v", ranFeatures, wantFeatures)
	}
	plugins, ok := iface["plugins"].([]any)
	if !ok {
		return fmt.Errorf("the proof plugins have unexpected type %T", iface["plugins"])
	}
	if wantPlugins := testdeployment.VPPReportedPlugins(); len(plugins) != len(wantPlugins) {
		return fmt.Errorf("the proof reported %d plugins, want %d: %v", len(plugins), len(wantPlugins), wantPlugins)
	}
	ifaceCalls, err := uiLeEvidenceVppAnswersRecorded(ifaceRecord)
	if err != nil {
		return err
	}
	if containsCall(ifaceCalls, "--privileged") {
		return fmt.Errorf("the container runs --privileged:\n%s", strings.Join(ifaceCalls, "\n"))
	}
	if !containsCall(ifaceCalls, "--cap-add NET_ADMIN --device /dev/net/tun --device /dev/vhost-net") {
		return fmt.Errorf("the container lacks NET_ADMIN, /dev/net/tun and /dev/vhost-net:\n%s", strings.Join(ifaceCalls, "\n"))
	}
	for _, owed := range []string{"start " + zeRunDirConfig("tunnel.conf"), "show gre tunnel", "start " + zeRunDirConfig("wg.conf"), "show wireguard interface"} {
		if !containsCall(ifaceCalls, owed) {
			return fmt.Errorf("the proof never made a call carrying %q:\n%s", owed, strings.Join(ifaceCalls, "\n"))
		}
	}

	// The proof reads the plugins from the manifest inside the bundle. A bundle that
	// cannot be read MUST stop the run: read as a VPP without plugins, it would turn
	// into skipped scenarios and a pass.
	if err := os.Rename(vppArchive, vppArchive+".whole"); err != nil {
		return fmt.Errorf("set the VPP bundle aside: %w", err)
	}
	if err := os.WriteFile(vppArchive, []byte("not an archive"), 0o600); err != nil {
		return fmt.Errorf("damage the VPP bundle: %w", err)
	}
	brokenRecord := filepath.Join(work, "iface-broken")
	broken := runLE([]string{areaDeployment, actionVPPIfaceTest}, leOptions{record: brokenRecord})
	if err := os.Rename(vppArchive+".whole", vppArchive); err != nil {
		return fmt.Errorf("put the VPP bundle back: %w", err)
	}
	if broken.code != 1 {
		return fmt.Errorf("a VPP bundle that cannot be read exited %d, want 1", broken.code)
	}
	// Each earlier failure of the run exits 1 without a start of Ze too. So the
	// refusal has to name this damaged bundle, and the calls have to show that the
	// run had its container by then.
	for _, owed := range []string{filepath.Dir(vppArchive), "incomplete or invalid"} {
		if !strings.Contains(broken.stderr, owed) {
			return fmt.Errorf("the refusal of a damaged VPP bundle does not say %q: %q", owed, uiLeEvidenceVppAnswersTail(broken.stderr, 1600))
		}
	}
	brokenCalls, err := uiLeEvidenceVppAnswersRecorded(brokenRecord)
	if err != nil {
		return err
	}
	if fault := vppContainerFault(brokenCalls, "ze-vpp-iface-"); fault != "" {
		return fmt.Errorf("the run on a damaged VPP bundle %s:\n%s", fault, strings.Join(brokenCalls, "\n"))
	}
	if starts := vppDaemonStarts(brokenCalls); len(starts) != 0 {
		return fmt.Errorf("ze was started on a VPP bundle that cannot be read: %v", starts)
	}
	// The control: the proof above, which differs in its whole bundle and in the JSON
	// rendering alone, had its one container and did start Ze in it.
	if fault := vppContainerFault(ifaceCalls, "ze-vpp-iface-"); fault != "" {
		return fmt.Errorf("the VPP interface proof %s:\n%s", fault, uiLeEvidenceVppAnswersTally(ifaceCalls))
	}
	if len(vppDaemonStarts(ifaceCalls)) == 0 {
		return errors.New("the VPP interface proof started no Ze on the whole bundle, so the damaged one proves nothing")
	}

	vppRecord := filepath.Join(work, "vpp-evidence-argv")
	evidence := runLE([]string{areaDeployment, actionVPPTest, "|", renderJSON}, leOptions{record: vppRecord})
	if evidence.code != 0 {
		return fmt.Errorf("the VPP deployment proof exited %d:\nstdout: %s\nstderr: %s", evidence.code,
			uiLeEvidenceVppAnswersTail(evidence.stdout, 2400), uiLeEvidenceVppAnswersTail(evidence.stderr, 800))
	}
	var vpp map[string]any
	if err := json.Unmarshal([]byte(evidence.stdout), &vpp); err != nil {
		return fmt.Errorf("decode VPP deployment proof: %w; output %q", err, evidence.stdout)
	}
	for _, key := range []string{fieldImage, fieldContainer, "vpp-version", argInterface, "scenarios", fieldPassed} {
		if _, ok := vpp[key]; !ok {
			return fmt.Errorf("the VPP deployment proof answered no %q: %v", key, uiLeEvidenceVppAnswersSortedKeys(vpp))
		}
	}
	if passed, ok := vpp["passed"].(bool); !ok || !passed {
		return errors.New("the VPP deployment proof did not pass")
	}
	vppScenarios, ok := vpp["scenarios"].([]any)
	if !ok {
		return fmt.Errorf("the VPP deployment scenarios have unexpected type %T", vpp["scenarios"])
	}
	// vppProofRows is the fixture's own list. A default scenario that disappears
	// leaves its row without a report, and a new one is a report that has no row.
	rows := vppProofRows()
	for i := range rows {
		if i >= len(vppScenarios) {
			return fmt.Errorf("the VPP deployment proof did not run scenario %q: it ran %d of the %d in vppProofRows", rows[i].scenario, len(vppScenarios), len(rows))
		}
		one, ok := vppScenarios[i].(map[string]any)
		if !ok {
			return fmt.Errorf("the VPP deployment proof returned a non-object scenario: %T", vppScenarios[i])
		}
		if one["scenario"] != rows[i].scenario {
			return fmt.Errorf("the VPP deployment proof ran %v where scenario %q is due", one["scenario"], rows[i].scenario)
		}
		checks, ok := one["checks"].([]any)
		if !ok {
			return fmt.Errorf("VPP scenario %q returned non-list checks", rows[i].scenario)
		}
		if len(checks) != rows[i].checks {
			return fmt.Errorf("VPP scenario %q returned %d checks, want %d", rows[i].scenario, len(checks), rows[i].checks)
		}
		if one["verdict"] != verdictPass {
			return fmt.Errorf("VPP scenario %q answered %v", rows[i].scenario, one["verdict"])
		}
	}
	if len(vppScenarios) != len(rows) {
		return fmt.Errorf("the VPP deployment proof also ran %v, which has no row in vppProofRows: play it in the Docker stand-in and add its row", vppScenarios[len(rows):])
	}
	vppCalls, err := uiLeEvidenceVppAnswersRecorded(vppRecord)
	if err != nil {
		return err
	}
	if containsCall(vppCalls, "kernel-capabilities") {
		return fmt.Errorf("the VPP deployment proof unexpectedly probed host kernel-capabilities:\n%s", uiLeEvidenceVppAnswersTally(vppCalls))
	}
	if fault := vppContainerFault(vppCalls, "ze-vpp-evidence-"); fault != "" {
		return fmt.Errorf("the VPP deployment proof %s:\n%s", fault, uiLeEvidenceVppAnswersTally(vppCalls))
	}
	if fault := vppProofCallFault(vppCalls, rows); fault != "" {
		return fmt.Errorf("the VPP deployment proof %s", fault)
	}
	for _, owed := range []string{
		"-test.run ^TestVPPIPsecNumbersProbe$ -test.v -vpp-ipsec-numbers",
		"TestVPPRealDataplaneInstalls",
		"TestVPPRealCleartextProbe",
		"show ip fib 10.20.0.0/24",
		"show mpls fib table 0",
		"show mpls forwarding | json",
		"show ip fib 10.28.0.0/24",
		"show ip fib 10.29.0.0/24",
		"show ip fib 10.29.1.0/24",
		"show ip fib table 7 10.31.0.0/24",
		"show ip fib table 1001 10.31.1.0/24",
		"show classify tables",
		"show acl-plugin acl",
		"TestVPPRealReadbackProbe",
		"TestVPPRealCleartextCatchAllProbe",
		"show nat44 static mappings",
		"-vpp-nat44-mode icmp-sniffer",
		"-vpp-fwwait-mode bgp-flowspec",
		"-vpp-fwwait-sessions 100",
		"show ospf interface | json",
		"-vpp-fwwait-rate-kind fragments",
		"show feature verbose",
		"show vpp | telemetry | json",
		"/dev/tcp/127.0.0.1/9100",
	} {
		if !containsCall(vppCalls, owed) {
			return fmt.Errorf("the VPP deployment proof made no call carrying %q", owed)
		}
	}

	evidenceYAML := runLE([]string{areaDeployment, actionVPPTest, "|", renderYAML}, leOptions{record: filepath.Join(work, "vpp-evidence-yaml-argv")})
	if evidenceYAML.code != 0 {
		return fmt.Errorf("the YAML VPP deployment proof exited %d", evidenceYAML.code)
	}
	if !strings.Contains(evidenceYAML.stdout, "scenarios:") || !strings.Contains(evidenceYAML.stdout, "passed: true") {
		return fmt.Errorf("the YAML renderer omitted the structured report: %q", head(evidenceYAML.stdout, 300))
	}

	evidenceTable := runLE([]string{areaDeployment, actionVPPTest, "|", renderTable}, leOptions{record: filepath.Join(work, "vpp-evidence-table-argv")})
	if evidenceTable.code != 0 {
		return fmt.Errorf("the table VPP deployment proof exited %d", evidenceTable.code)
	}
	for _, heading := range []string{"scenario", "verdict", fieldChecks} {
		if !strings.Contains(evidenceTable.stdout, heading) {
			return fmt.Errorf("the VPP table has no %q scenario column: %q", heading, head(evidenceTable.stdout, 500))
		}
	}
	for i := range rows {
		if !strings.Contains(evidenceTable.stdout, rows[i].scenario) {
			return fmt.Errorf("the VPP table omitted scenario %q: %q", rows[i].scenario, head(evidenceTable.stdout, 500))
		}
	}

	boot := runLE([]string{areaQEMU, actionVPPHugepagesTest, "|", renderJSON}, leOptions{})
	if boot.code != 0 {
		return fmt.Errorf("the hugepage proof exited %d: %s", boot.code, uiLeEvidenceVppAnswersTail(boot.stderr, 800))
	}
	var verdict map[string]any
	if err := json.Unmarshal([]byte(boot.stdout), &verdict); err != nil {
		return fmt.Errorf("decode hugepage proof: %w; output %q", err, boot.stdout)
	}
	for _, key := range []string{"verdict", "arch", "accelerator", "page-token", "pages", "memory-mib", "cmdline", "hugepages-total"} {
		if _, ok := verdict[key]; !ok {
			return fmt.Errorf("the proof answered no %q key: %v", key, uiLeEvidenceVppAnswersSortedKeys(verdict))
		}
	}
	if verdict["verdict"] != verdictPass {
		return fmt.Errorf("the proof answered %v", verdict["verdict"])
	}
	if verdict["pages"] != float64(64) {
		return fmt.Errorf("the proof asked for %v pages, want 64", verdict["pages"])
	}
	if verdict["hugepages-total"] != float64(64) {
		return fmt.Errorf("the kernel reserved %v, want 64", verdict["hugepages-total"])
	}

	partial := runLE([]string{areaQEMU, actionVPPHugepagesTest}, leOptions{cmdline: "default_hugepagesz=2M hugepages=64"})
	if partial.code != 1 {
		return fmt.Errorf("a cmdline with no standalone hugepagesz exited %d, want 1", partial.code)
	}

	none := runLE([]string{areaQEMU, actionVPPHugepagesTest}, leOptions{total: "0"})
	if none.code != 1 {
		return fmt.Errorf("a kernel that reserved no pages exited %d, want 1", none.code)
	}
	if !strings.Contains(none.stdout, "hugepages-total=0") {
		return fmt.Errorf("the failure does not name the kernel answer: %q", none.stdout)
	}

	for _, rendering := range []struct {
		args   []string
		needle string
	}{
		{[]string{areaDeployment, actionVPPIfaceTest, "|", renderYAML}, "passed:"},
		{[]string{areaQEMU, actionVPPHugepagesTest, "|", renderYAML}, "verdict:"},
	} {
		out := runLE(rendering.args, leOptions{record: filepath.Join(work, "render-argv")})
		if !strings.Contains(out.stdout, rendering.needle) {
			return fmt.Errorf("le %s did not render the payload: %q", strings.Join(rendering.args, " "), head(out.stdout, 200))
		}
	}

	missing := runLE([]string{areaQEMU, "no-such-action"}, leOptions{})
	if missing.code != 2 {
		return fmt.Errorf("an unknown action exited %d, want 2", missing.code)
	}
	extra := runLE([]string{areaDeployment, actionVPPIfaceTest, "somewhere"}, leOptions{})
	if extra.code != 2 {
		return fmt.Errorf("a value after an action exited %d, want 2", extra.code)
	}

	fmt.Println("OK")
	return nil
}

// seedCachedRuntimeKernel populates a stub runtime kernel entry under cacheHome
// at the exact cache key `vpp-hugepages` checks via CachedRuntimeKernelTree, so
// the fixture does not depend on the host having a warm runtime kernel cache.
func seedCachedRuntimeKernel(fixtureRoot, cacheHome, arch string) error {
	restore := setFixtureEnv("XDG_CACHE_HOME", cacheHome)
	defer restore()

	_, err := appliance.CachedRuntimeKernelTree(fixtureRoot, arch, func(string) string { return "stub" })
	if err == nil {
		return nil
	}
	const marker = " is not in the cache at "
	_, rest, ok := strings.Cut(err.Error(), marker)
	if !ok {
		return fmt.Errorf("resolve runtime kernel cache path: %w", err)
	}
	entry := rest
	if before, _, cut := strings.Cut(entry, ", nor at "); cut {
		entry = before
	}
	if before, _, cut := strings.Cut(entry, "\n"); cut {
		entry = before
	}
	entry = strings.TrimSpace(entry)
	if !strings.HasPrefix(entry, cacheHome+string(os.PathSeparator)) {
		return fmt.Errorf("unexpected runtime kernel cache path %q outside %q", entry, cacheHome)
	}
	if err := os.MkdirAll(entry, 0o750); err != nil {
		return fmt.Errorf("create runtime kernel cache dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(entry, "vmlinuz"), []byte("stub kernel"), 0o600); err != nil {
		return fmt.Errorf("write stub runtime kernel: %w", err)
	}
	if _, err := appliance.CachedRuntimeKernelTree(fixtureRoot, arch, func(string) string { return "stub" }); err != nil {
		return fmt.Errorf("verify seeded runtime kernel cache: %w", err)
	}
	return nil
}

// seedCachedVPPBundle publishes a stub VPP bundle for arch under cacheHome, at the
// key that the proofs compute from the VPP patches of fixtureRoot, and answers the
// path of its archive. Its manifest names the plugins that the interface proof
// reports, and the Docker stub answers for the VPP itself.
func seedCachedVPPBundle(fixtureRoot, cacheHome, arch string) (string, error) {
	restore := setFixtureEnv("XDG_CACHE_HOME", cacheHome)
	defer restore()

	key, err := appliance.VPPBundleCacheKey(fixtureRoot, arch, appliance.VPPBundlePlatformDefault)
	if err != nil {
		return "", fmt.Errorf("compute the VPP bundle cache key: %w", err)
	}
	entry, err := appliance.PublishVPPBundle(appliance.EntryForKey(key), func(staging string) error {
		return writeStubVPPBundle(key, staging)
	})
	if err != nil {
		return "", fmt.Errorf("seed the VPP bundle cache: %w", err)
	}
	return entry.ArchivePath, nil
}

// writeStubVPPBundle writes the archive, its manifest and the sources folder of a
// VPP bundle with the identity of key into dir.
func writeStubVPPBundle(key appliance.VPPBundleKey, dir string) error {
	manifest := programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          actionVPPTest,
		Version:       key.Version,
		SourceCommit:  key.Commit,
		PatchDigest:   key.PatchDigest,
		Arch:          key.Arch,
		Platform:      key.Platform,
		Entry:         vppBundleStubEntryRel,
		PluginDir:     vppStubPluginDir,
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	add := func(name string, body []byte) error {
		if err := writer.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))}); err != nil {
			return err
		}
		_, err := writer.Write(body)
		return err
	}
	plugins := testdeployment.VPPReportedPlugins()
	paths := make([]string, 0, 1+len(plugins))
	paths = append(paths, vppBundleStubEntryRel)
	for _, plugin := range plugins {
		paths = append(paths, vppStubPluginDir+"/"+plugin)
	}
	for _, path := range paths {
		body := []byte("stub " + path)
		digest := sha256.Sum256(body)
		manifest.Files = append(manifest.Files, programbundle.ManifestFile{
			Path: path, Type: programbundle.EntryTypeFile, Mode: 0o755,
			Size: int64(len(body)), SHA256: hex.EncodeToString(digest[:]),
		})
		if err := add(path, body); err != nil {
			return err
		}
	}
	manifestBytes, err := json.Marshal(&manifest)
	if err != nil {
		return err
	}
	if err := add(appliance.VPPBundleManifestName, manifestBytes); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		return err
	}
	compressed := encoder.EncodeAll(archive.Bytes(), nil)
	if err := encoder.Close(); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, appliance.VPPBundleArchiveName), compressed, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, appliance.VPPBundleManifestName), manifestBytes, 0o600); err != nil {
		return err
	}
	return os.MkdirAll(filepath.Join(dir, appliance.VPPBundleSourcesDir), 0o750)
}

// expandAreaArgv splits a leading multi-word le area constant ("test deployment",
// "test qemu") into separate argv words so LookupLocalData matches the registered
// command path segment by segment.
func expandAreaArgv(args []string) []string {
	if len(args) == 0 {
		return args
	}
	switch args[0] {
	case areaDeployment, areaQEMU:
		words := strings.Fields(args[0])
		out := make([]string, 0, len(words)+len(args)-1)
		out = append(out, words...)
		return append(out, args[1:]...)
	default:
		return args
	}
}

func overlayEnv(base []string, changes map[string]string) []string {
	out := make([]string, 0, len(base)+len(changes))
	for _, entry := range base {
		key := entry
		if before, _, found := strings.Cut(entry, "="); found {
			key = before
		}
		if _, replaced := changes[key]; !replaced {
			out = append(out, entry)
		}
	}
	keys := make([]string, 0, len(changes))
	for key := range changes {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		out = append(out, key+"="+changes[key])
	}
	return out
}

func uiLeEvidenceVppAnswersRecorded(path string) ([]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the fixture's own scratch file
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read recorded Docker calls: %w", err)
	}
	parts := bytes.Split(data, []byte{0x1e})
	calls := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) == 0 {
			continue
		}
		calls = append(calls, string(bytes.ReplaceAll(part, []byte{0x1f}, []byte(" "))))
	}
	return calls, nil
}

// uiLeEvidenceVppAnswersTally names each distinct recorded Docker call once,
// with how often the proof made it, in first-seen order, so a wrong call count
// shows which step repeated or appeared.
func uiLeEvidenceVppAnswersTally(calls []string) string {
	counts := make(map[string]int, len(calls))
	order := make([]string, 0, len(calls))
	for _, call := range calls {
		if counts[call] == 0 {
			order = append(order, call)
		}
		counts[call]++
	}
	var out strings.Builder
	for _, call := range order {
		out.WriteString(strconv.Itoa(counts[call]))
		out.WriteString(" x ")
		out.WriteString(head(call, 160))
		out.WriteString("\n")
	}
	return out.String()
}

func containsCall(calls []string, text string) bool {
	for _, call := range calls {
		if strings.Contains(call, text) {
			return true
		}
	}
	return false
}

func uiLeEvidenceVppAnswersSortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func head(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func uiLeEvidenceVppAnswersTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

const vppEvidenceHelperSource = `package main

import (
    "crypto/sha256"
    "fmt"
    "io"
    "net"
    "os"
    "path/filepath"
    "strings"
    "time"
)

func lcpStubMAC(machineID, ifaceName string) string {
    sum := sha256.Sum256([]byte("ze:vpp:loopback-mac:v1\x00" + machineID + "\x00" + ifaceName))
    mac := make(net.HardwareAddr, 6)
    copy(mac, sum[:6])
    mac[0] = (mac[0] | 0x02) &^ 0x01
    return mac.String()
}

func main() {
    switch filepath.Base(os.Args[0]) {
    case "docker":
        dockerMain()
    case "go":
        goMain()
    case "qemu-system-x86_64", "qemu-system-aarch64":
        fmt.Println("appliance booting")
        time.Sleep(30 * time.Second)
    case "sshpass":
        sshpassMain()
    case "mkfs.ext4", "debugfs":
        return
    default:
        hostMain()
    }
}

func record(args []string) {
    path := os.Getenv("ZE_RECORD_DOCKER")
    file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
    if err != nil {
        os.Exit(125)
    }
    defer file.Close()
    payload := strings.Join(args, string([]byte{0x1f})) + string([]byte{0x1e})
    if _, err := file.Write([]byte(payload)); err != nil {
        os.Exit(125)
    }
}

func workPath() string { return os.Getenv("ZE_VPP_WORK") }
func stateDir() string { return os.Getenv("ZE_VPP_STATE") }
func statePath(name string) string { return filepath.Join(stateDir(), name) }
func hasState(name string) bool { _, err := os.Stat(statePath(name)); return err == nil }
func setState(name string) { _ = os.WriteFile(statePath(name), nil, 0644) }
func clearState(name string) { _ = os.Remove(statePath(name)) }

func awaitState(name string) bool {
    for range 60 {
        if hasState(name) { return true }
        time.Sleep(50 * time.Millisecond)
    }
    return false
}

func awaitDaemon(name string) {
    for range 60 {
        if _, err := os.Stat(workPath() + "." + name); err == nil { return }
        time.Sleep(50 * time.Millisecond)
    }
}

func readWork() string {
    data, _ := os.ReadFile(workPath())
    return string(data)
}

func configHas(name, text string) bool {
    data, _ := os.ReadFile(filepath.Join(readWork(), "ze", name, "ze.conf"))
    return strings.Contains(string(data), text)
}

// deleteBody is the configuration the deletion scenario's daemon runs on: the
// last one it was reloaded with, else the one it started with, else none.
func deleteBody() string {
    if !hasState("delete-live") { return "" }
    path := filepath.Join(readWork(), "ze", "delete.conf", "ze.conf")
    if hasState("delete-reloaded") { path = statePath("reloaded.delete.conf") }
    data, _ := os.ReadFile(path)
    return string(data)
}

// Index 20 is gone0's, and added0 takes it once gone0 has released it.
func deleteInterfaces() string {
    body, out := deleteBody(), ""
    if strings.Contains(body, "dummy gone0") || strings.Contains(body, "dummy added0") { out += "loop5 20 up\ntap5 21 up\n" }
    if strings.Contains(body, "vlan-id 200") { out += "loop5.200 26 up\ntap5.200 27 up\n" }
    if strings.Contains(body, "vlan-id 201") { out += "loop5.201 28 up\ntap5.201 29 up\n" }
    if strings.Contains(body, "dummy kept0") { out += "loop6 22 up\ntap6 23 up\nloop7 24 up\ntap7 25 up\n" }
    return out
}

func deletePairs() string {
    body, out := deleteBody(), ""
    if strings.Contains(body, "dummy gone0") { out += "itf-pair: [1] loop5 tap5 gone0 5 type tap netns host\n" }
    if strings.Contains(body, "vlan-id 200") { out += "itf-pair: [4] loop5.200 tap5.200 gone0.200 9 type tap netns host\n" }
    if strings.Contains(body, "vlan-id 201") { out += "itf-pair: [5] loop5.201 tap5.201 gone0.201 10 type tap netns host\n" }
    if strings.Contains(body, "dummy added0") { out += "itf-pair: [1] loop5 tap5 added0 8 type tap netns host\n" }
    if strings.Contains(body, "dummy kept0") { out += "itf-pair: [2] loop6 tap6 kept0 6 type tap netns host\nitf-pair: [3] loop7 tap7 plain0 7 type tap netns host\n" }
    return out
}

func deleteAddrs() string {
    body, out := deleteBody(), "local0 (dn):\n"
    if strings.Contains(body, "dummy gone0") { out += "loop5 (up):\n  L3 10.97.1.1/24\n" }
    if strings.Contains(body, "dummy kept0") { out += "loop6 (up):\n  L3 10.97.2.1/24\nloop7 (up):\n  L3 10.97.3.1/24\n" }
    if strings.Contains(body, "dummy added0") { out += "loop5 (up):\n  L3 10.97.4.1/24\n" }
    return out
}

// restartNames are the interfaces of the ze-restart scenario. VPP keeps one,
// under its index, until a reload drops it from the configuration.
var restartNames = []string{"again-dum", "again-dum.300", "again-ipip", "again-vxlan", "again-gre", "again-ipip2", "again-vxlan2", "again-wg"}

func restartHeld(name string) bool {
    if !hasState("restart-live") { return false }
    if !hasState("restart-reloaded") { return true }
    if name == "again-dum.300" { return true }
    body, _ := os.ReadFile(statePath("reloaded.restart.conf"))
    return strings.Contains(string(body), " " + name + " {")
}

func restartInterfaces() string {
    out := ""
    for i, name := range restartNames {
        if restartHeld(name) { out += fmt.Sprintf("restart%d %d up\n", i, 40 + i) }
    }
    return out
}

// restartTag answers "show interface tag <name>".
func restartTag(vppName string) string {
    for i, name := range restartNames {
        if vppName == fmt.Sprintf("restart%d", i) && restartHeld(name) { return vppName + ": ze:" + name }
    }
    return vppName + ": (none)"
}

// fibTables answers "show ip fib table <table> <prefix>" for the fib-vrf-table
// scenario. Ze gives the main table to VPP table 7, and the next hop of
// 10.31.1.0/24 in table 1001 is looked up in table 7.
func fibTables(table, prefix string) string {
    index := map[string]string{"0": "0", "7": "1", "1001": "2"}[table]
    out := "ipv4-VRF:" + table + ", fib_index:" + index + ", flow hash:[src dst sport dport proto flowlabel ] epoch:0 flags:none locks:[CLI:1, ]\n"
    live := hasState("fib-tables") && !hasState("fib-tables-clear")
    hop, lookup := "", ""
    switch table + " " + prefix {
    case "7 10.31.0.0/24", "1001 10.31.1.0/24":
        if live { hop, lookup = "10.31.98.1", "1" }
    case "1001 10.31.0.0/24":
        if live && !hasState("fib-tables-withdraw") { hop, lookup = "10.31.99.1", "2" }
    }
    if hop == "" {
        return out + "0.0.0.0/0 fib:" + index + " index:7 locks:2\n  default-route refs:1\n"
    }
    return out + prefix + " fib:" + index + " index:24 locks:2\n  ze-fib-vpp refs:1\n    path-list:[32]\n      path:[40] pl-index:32 ip4 weight=1 pref=0 recursive:\n        via " +
        hop + " in fib:" + lookup + " via-fib:20\n forwarding: unicast-ip4-chain\n"
}

func dockerMain() {
    args := os.Args[1:]
    _ = os.MkdirAll(stateDir(), 0755)
    if len(args) == 0 { return }
    joined := strings.Join(args, " ")
    switch args[0] {
    case "image", "pull", "rm":
        record(args)
        return
    case "logs":
        record(args)
        fmt.Println("vpp: container log")
        return
    case "start":
        // A detached container is made by "docker create" and run by
        // "docker start" (interoplab createAndStart). The create carries
        // every argument the proof is judged on and is the call recorded, one
        // per container as the single "docker run -d" it replaced was.
        return
    case "run", "create":
        if strings.Contains(joined, "doctor kernel-capabilities") {
            // The Docker kernel check's probe: a kernel with every feature. It is
            // recorded, because the deployment proof owes that it never asks.
            record(args)
            fmt.Println("{\"ready\":true,\"capabilities\":[{\"subsystem\":\"netlink\",\"kernel\":\"CONFIG_NET\",\"state\":\"present\"}]}")
            return
        }
        record(args)
        for _, arg := range args {
            if strings.HasSuffix(arg, ":/run/vpp") {
                _ = os.WriteFile(workPath(), []byte(strings.TrimSuffix(arg, ":/run/vpp")), 0644)
            }
        }
        fmt.Println("deadbeef")
        return
    case "exec":
        dockerExec(args, joined)
        return
    case "info":
        // The Docker kernel check asks which security modules the daemon
        // applies (seccomp and no AppArmor, as a Docker Desktop or colima
        // daemon answers) and which kernel it runs.
        if strings.Contains(joined, ".SecurityOptions") {
            fmt.Println("[\"name=seccomp,profile=builtin\"]")
        }
        if strings.Contains(joined, ".KernelVersion") {
            fmt.Println("6.10.14-linuxkit")
        }
        return
    }
}

// dockerExec plays the interface proof, and what the deployment proof asks that
// proofExec leaves. Some answers are fixed. Each is asked only after the action it
// is about, and proves that the proof asks for it and reads it, not that VPP did
// what was asked: the GRE, SPAN and WireGuard listings, the LCP pair of loop0, the
// detail of SA 0, the SPD counters, the plugin list and the version.
func dockerExec(args []string, joined string) {
    // vppEvidenceProofsSource plays most of the deployment proof.
    if proofExec(args) { return }
    switch {
    case strings.Contains(joined, "vpp -c /run/vpp/startup.conf"):
        record(args)
        work := readWork()
        _ = os.WriteFile(filepath.Join(work, "api.sock"), nil, 0644)
        _ = os.WriteFile(filepath.Join(work, "cli.sock"), nil, 0644)
    case strings.Contains(joined, "show ipsec sa 0"):
        record(args)
        fmt.Print("salt 0xdeadbeef aes-gcm-256 000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f integrity alg none encap-copy-ecn decap-copy-ecn")
    case strings.Contains(joined, "show ipsec spd"):
        record(args)
        fmt.Print("spd 42\n")
    case strings.Contains(joined, "show trace"):
        record(args)
        streamBytes, _ := os.ReadFile(statePath("pg-stream"))
        switch strings.TrimSpace(string(streamBytes)) {
        // The path of a label is fixed. Which label VPP knows follows the running Ze.
        case "mpls-pop":
            if !hasState("mpls-pop") { return }
            fmt.Print("00:00:01:000001: pg-input\n00:00:01:000002: mpls-lookup\n00:00:01:000003: lookup-ip4-dst\n")
        case "mpls-pop-control":
            fmt.Print("00:00:01:000001: pg-input\n00:00:01:000002: mpls-lookup\n00:00:01:000003: mpls-drop\n")
        }
    case strings.Contains(joined, "show plugins"):
        record(args)
        fmt.Println("wireguard_plugin.so")
        fmt.Println("linux_cp_plugin.so")
        fmt.Println("linux_nl_plugin.so")
        fmt.Println("urpf_plugin.so")
    case strings.Contains(joined, "show version"):
        record(args)
        fmt.Println("vpp v24.02-release")
    case strings.Contains(joined, "create loopback interface"):
        record(args)
        fmt.Println("loop0")
    case strings.Contains(joined, "set interface state loop0 up"):
        record(args)
    case strings.Contains(joined, "show gre tunnel"):
        awaitDaemon("tunnel.conf")
        record(args)
        fmt.Println("[0] instance 0 src 10.10.10.1 dst 10.10.10.2")
    case strings.Contains(joined, "show interface span"):
        awaitDaemon("mirror.conf")
        record(args)
        fmt.Println("msrc0    rx    mdst0")
    case strings.Contains(joined, "show interface features loop0"):
        record(args)
        if hasState("urpf") { fmt.Println("ip4-rx-urpf-strict") }
        if hasState("pol-default") { fmt.Println("policer-output") }
        if hasState("pol-tcp") || hasState("pol-cs6") || hasState("pol-web") || hasState("pol-dns") { fmt.Println("policer-classify") }
    case strings.Contains(joined, "show interface features "):
        // The deletion scenario's interfaces. loop7 is plain0, the one that
        // does not accept labeled frames.
        record(args)
        fmt.Print("Feature paths configured...\n\nmpls-input:\n")
        if strings.HasSuffix(joined, " loop7") { fmt.Println("  mpls-not-enabled") }
        fmt.Print("\nip4-unicast:\n")
        if strings.HasSuffix(joined, " loop5") { fmt.Println("  ip4-rx-urpf-strict") }
    case strings.Contains(joined, "show interface tag "):
        record(args)
        words := strings.Fields(joined)
        fmt.Println(restartTag(words[len(words)-1]))
    case strings.Contains(joined, "show interface addr"):
        record(args)
        fmt.Print(deleteAddrs())
    case strings.Contains(joined, "show interface"):
        record(args)
        fmt.Print("loop0 7 up\npg1 8 up\nlocal0 0 down\n")
        fmt.Print(deleteInterfaces())
        fmt.Print(restartInterfaces())
        if hasState("qos-vlan") {
            fmt.Print("loop2.100 9 up\n")
        }
    case strings.Contains(joined, "show qos egress map"):
        // Ze deletes the map with the last mapping of the VLAN.
        record(args)
        if !hasState("qos-marked") {
            return
        }
        entries := make([]string, 256)
        for i := range entries {
            entries[i] = "0"
        }
        if hasState("qos-pcp3") {
            entries[3] = "3"
        }
        if hasState("qos-pcp5") {
            entries[5] = "5"
        }
        fmt.Printf(" Map-ID:9\n vlan:[%s]\n", strings.Join(entries, ","))
    case strings.Contains(joined, "show qos record "):
        record(args)
        if hasState("qos-marked") {
            fmt.Print(" loop2.100:\n  vlan\n")
        }
    case strings.Contains(joined, "show qos mark "):
        record(args)
        if hasState("qos-marked") {
            fmt.Print(" loop2.100:\n  vlan: map:0\n")
        }
    case strings.Contains(joined, "show mpls fib table 0"):
        record(args)
        if hasState("mpls-pop") {
            fmt.Print("MPLS-VRF:0, fib_index:0\n16:eos/21 fib:0 index:40 locks:2\n  API refs:1\n    path-list:[50]\n      path:[52] pl-index:50 ip4 weight=1 pref=0 deag: oper-flags:resolved,\n16:neos/21 fib:0 index:41 locks:2\n  API refs:1\n    path-list:[51]\n      path:[53] pl-index:51 mpls weight=1 pref=0 deag: oper-flags:resolved,\n")
        } else {
            fmt.Print("MPLS-VRF:0, fib_index:0\n")
        }
    case strings.Contains(joined, "show mpls interface"):
        record(args)
        if configHas("mpls-label-pop.conf", "mpls { enabled true; }") { fmt.Print("pg0\n\n  MPLS enabled\n") }
    case strings.HasSuffix(joined, " passwd"):
        record(args)
        _, _ = io.ReadAll(os.Stdin)
        fmt.Println("$2a$10$stubhash")
    case strings.Contains(joined, "cat /run/ze/mpls-label-pop.conf/ssh.addr"):
        record(args)
        fmt.Println("127.0.0.1:22222")
    case strings.Contains(joined, "show mpls forwarding | json"):
        record(args)
        if hasState("mpls-pop") {
            fmt.Println("[{\"in-label\":16,\"operation\":\"pop\"}]")
        } else {
            fmt.Println("[]")
        }
    case strings.Contains(joined, "tee /run/ze/"):
        record(args)
        body, _ := io.ReadAll(os.Stdin)
        target := args[len(args)-1]
        conf := strings.TrimSuffix(strings.TrimPrefix(target, "/run/ze/"), "/ze.conf")
        _ = os.WriteFile(statePath("reloaded."+conf), body, 0644)
    case strings.Contains(joined, "show wireguard interface"):
        awaitDaemon("wg.conf")
        record(args)
        fmt.Println("[0] wg0 port 51820")
    case strings.Contains(joined, "cat /etc/machine-id"):
        record(args)
        fmt.Println("vpp-evidence-stub-machine")
    case strings.Contains(joined, "show hardware-interfaces loop0"):
        record(args)
        fmt.Printf("              Name                Idx   Link  Hardware\nloop0                              7     up   loop0\n  Link speed: unknown\n  Ethernet address %s\n", lcpStubMAC("vpp-evidence-stub-machine", "loop0"))
    case strings.Contains(joined, "ip -j link show dev loop0"):
        record(args)
        fmt.Printf("[{\"ifindex\":4,\"ifname\":\"loop0\",\"link_type\":\"ether\",\"address\":%q}]\n", lcpStubMAC("vpp-evidence-stub-machine", "loop0"))
    case strings.Contains(joined, "show lcp"):
        awaitDaemon("lcp.conf")
        record(args)
        fmt.Println("itf-pair: [0] loop0 tap0 loop0 4 type tap netns host")
        fmt.Print(deletePairs())
    case strings.Contains(joined, "show ip fib table "):
        record(args)
        words := strings.Fields(joined)
        fmt.Print(fibTables(words[len(words)-2], words[len(words)-1]))
    case strings.Contains(joined, "touch /run/ze/fib-vrf-table-steps/"):
        record(args)
        setState("fib-tables-" + filepath.Base(joined))
    case strings.Contains(joined, "show ip fib 10.20.0.0/24"):
        record(args)
        if hasState("fib") { fmt.Println("10.20.0.0/24 via 10.0.0.1") }
    case strings.Contains(joined, "show ip fib 10.30.0.0/24"):
        record(args)
        if hasState("mpls") { fmt.Println("10.30.0.0/24 via 10.0.0.1 label 100") }
    case strings.Contains(joined, "show ip fib 10.28.0.0/24"):
        record(args)
        switch {
        case hasState("fib-ecmp-2"):
            fmt.Print("10.28.0.0/24 fib:0 index:24 locks:2\n  ze-fib-vpp refs:1\n    path-list:[32]\n      path:[40] pl-index:32 ip4 weight=1 pref=0 recursive:\n        via 10.28.98.1 in fib:0\n      path:[41] pl-index:32 ip4 weight=1 pref=0 recursive:\n        via 10.28.99.1 in fib:0\n forwarding: unicast-ip4-chain\n")
        case hasState("fib-ecmp-1"):
            fmt.Print("10.28.0.0/24 fib:0 index:24 locks:2\n  ze-fib-vpp refs:1\n    path-list:[33]\n      path:[42] pl-index:33 ip4 weight=1 pref=0 recursive:\n        via 10.28.98.1 in fib:0\n forwarding: unicast-ip4-chain\n")
        default:
            fmt.Print("0.0.0.0/0 fib:0 index:0 locks:2\n")
        }
    case strings.Contains(joined, "show ip fib 10.29.0.0/24"):
        record(args)
        if hasState("clear-fib-stale-1029") {
            clearState("fib-stale-1029")
            clearState("clear-fib-stale-1029")
        }
        if hasState("fib-stale-1029") {
            fmt.Print("10.29.0.0/24 fib:0 index:25 locks:2\n  ze-fib-vpp refs:1\n    path-list:[34]\n      path:[43] pl-index:34 ip4 weight=1 pref=0 recursive:\n        via 10.29.99.1 in fib:0\n forwarding: unicast-ip4-chain\n")
        } else {
            fmt.Print("0.0.0.0/0 fib:0 index:0 locks:2\n")
        }
    case strings.Contains(joined, "show ip fib 10.29.1.0/24"):
        record(args)
        if hasState("fib-stale-ctrl") {
            fmt.Print("10.29.1.0/24 fib:0 index:26 locks:2\n  ze-fib-vpp refs:1\n    path-list:[35]\n      path:[44] pl-index:35 ip4 weight=1 pref=0 recursive:\n        via 10.29.99.1 in fib:0\n forwarding: unicast-ip4-chain\n")
        } else {
            fmt.Print("0.0.0.0/0 fib:0 index:0 locks:2\n")
        }
    case strings.Contains(joined, "show policer"):
        if hasState("pol-default") && !configHas("traffic.conf", "interface loop0") { awaitState("clear-pol-default") }
        if hasState("pol-tcp") && !configHas("traffic-proto.conf", "interface loop0") { awaitState("clear-pol-tcp") }
        if hasState("pol-cs6") && !configHas("traffic-dscp.conf", "interface loop0") { awaitState("clear-pol-cs6") }
        if hasState("pol-web") && !configHas("traffic-mc.conf", "interface loop0") { awaitState("clear-pol-multi") }
        record(args)
        if hasState("pol-default") { fmt.Println("ze/loop0/default") }
        if hasState("pol-tcp") { fmt.Println("ze/loop0/tcp") }
        if hasState("pol-cs6") { fmt.Println("ze/loop0/cs6") }
        if hasState("pol-web") { fmt.Println("ze/loop0/web") }
        if hasState("pol-dns") { fmt.Println("ze/loop0/dns") }
        if hasState("clear-pol-default") { clearState("pol-default"); clearState("clear-pol-default") }
        if hasState("clear-pol-tcp") { clearState("pol-tcp"); clearState("clear-pol-tcp") }
        if hasState("clear-pol-cs6") { clearState("pol-cs6"); clearState("clear-pol-cs6") }
        if hasState("clear-pol-multi") { clearState("pol-web"); clearState("pol-dns"); clearState("clear-pol-multi") }
    case strings.Contains(joined, "show classify tables"):
        record(args)
        if hasState("pol-tcp") || hasState("pol-cs6") { fmt.Println("table 0 sessions") } else { fmt.Println("No classifier tables configured") }
    case strings.Contains(joined, "show acl-plugin interface loop0"):
        record(args)
        if hasState("acl") { fmt.Println("input acl 0") }
    case strings.Contains(joined, "show acl-plugin acl"):
        if hasState("acl") && !configHas("firewall.conf", "table wan") { awaitState("clear-acl") }
        record(args)
        if hasState("acl") { fmt.Println("acl-index 0 count 1 tag {ze/ze_wan/input}") }
        if hasState("clear-acl") { clearState("acl"); clearState("clear-acl") }
    case strings.Contains(joined, "pkill -TERM -f /src/tmp/evidence/bin/linux-amd64/le test peer"):
        record(args)
        clearState("fib")
        clearState("mpls")
    case strings.Contains(joined, "/linux-amd64/le test peer "):
        record(args)
        marker := "fib"
        if strings.Contains(joined, "mpls-peer-script") { marker = "mpls" }
        setState(marker)
        fmt.Println("listening on 127.0.0.1")
        for hasState(marker) { time.Sleep(50 * time.Millisecond) }
    case strings.Contains(joined, "ip link show"):
        record(args)
        fmt.Println("1: lo: <LOOPBACK,UP>")
    case strings.Contains(joined, "pkill -1 -f ") && strings.Contains(joined, " start /run/ze/"):
        record(args)
        pattern := args[len(args)-1]
        conf := strings.ReplaceAll(pattern[strings.Index(pattern, "/run/ze/")+len("/run/ze/"):], "\\.", ".")
        conf = strings.TrimSuffix(conf, "/ze.conf$")
        bodyBytes, _ := os.ReadFile(statePath("reloaded." + conf))
        body := string(bodyBytes)
        switch conf {
        case "mpls-label-pop.conf":
            if !strings.Contains(body, "ldp {") { clearState("mpls-pop") }
        case "fib-ecmp.conf":
            clearState("fib-ecmp-2")
            clearState("fib-ecmp-1")
            if strings.Contains(body, "10.28.98.1") && strings.Contains(body, "10.28.99.1") {
                setState("fib-ecmp-2")
            } else if strings.Contains(body, "10.28.98.1") {
                setState("fib-ecmp-1")
            }
        case "fib-stale-after.conf":
            if !strings.Contains(body, "10.29.1.0/24") { clearState("fib-stale-ctrl") }
        case "delete.conf":
            setState("delete-reloaded")
        case "restart.conf":
            setState("restart-reloaded")
        case "qos.conf":
            clearState("qos-pcp3")
            clearState("qos-pcp5")
            clearState("qos-marked")
            if strings.Contains(body, "egress-qos-map 3") {
                setState("qos-pcp3")
                setState("qos-marked")
            }
            if strings.Contains(body, "egress-qos-map 5") {
                setState("qos-pcp5")
                setState("qos-marked")
            }
        }
    case strings.Contains(joined, "pkill -15 -f ") && strings.Contains(joined, " start /run/ze/"):
        // The proof stops each daemon with SIGTERM through pkill on its exact
        // start command (122bd2106e). A real ze exits on it, so the fake
        // daemon below returns, and the proof never escalates to SIGKILL.
        record(args)
        pattern := args[len(args)-1]
        conf := strings.ReplaceAll(pattern[strings.Index(pattern, "/run/ze/")+len("/run/ze/"):], "\\.", ".")
        conf = strings.TrimSuffix(conf, "/ze.conf$")
        setState("stop." + conf)
    case strings.Contains(joined, "pkill -9 -f ") && strings.Contains(joined, " start /run/ze/"):
        record(args)
        pattern := args[len(args)-1]
        conf := strings.ReplaceAll(pattern[strings.Index(pattern, "/run/ze/")+len("/run/ze/"):], "\\.", ".")
        conf = strings.TrimSuffix(conf, "/ze.conf$")
        setState("stop." + conf)
    case strings.Contains(joined, "start /run/ze/"):
        record(args)
        conf := ""
        for _, arg := range args {
            if strings.HasPrefix(arg, "/run/ze/") && strings.HasSuffix(arg, "/ze.conf") {
                conf = strings.TrimSuffix(strings.TrimPrefix(arg, "/run/ze/"), "/ze.conf")
            }
        }
        _ = os.WriteFile(workPath()+"."+conf, nil, 0644)
        // Before the start line: the proof asks for the routes right after it.
        if conf == "fib-vrf-table.conf" { setState("fib-tables") }
        // The hub's start line (cmd/ze/hub/main.go), which the proof waits
        // for before it reads any config-specific line.
        fmt.Println("Ze running. Press Ctrl+C to stop.")
        switch conf {
        case "mpls-label-pop.conf":
            if configHas(conf, "ldp {") { setState("mpls-pop") }
        case "fib-ecmp.conf":
            setState("fib-ecmp-2")
        case "fib-stale-before.conf":
            setState("fib-stale-1029")
        case "fib-stale-after.conf":
            setState("fib-stale-ctrl")
            setState("clear-fib-stale-1029")
        case "urpf.conf":
            if configHas(conf, "rpf-check strict") { setState("urpf") }
            fmt.Fprintln(os.Stderr, "ze: interface backend vpp ready")
        case "delete.conf":
            setState("delete-live")
            fmt.Fprintln(os.Stderr, "ze: interface backend vpp ready")
        case "restart.conf":
            setState("restart-live")
            fmt.Fprintln(os.Stderr, "ze: interface backend vpp ready")
        case "qos.conf":
            setState("qos-vlan")
            if configHas(conf, "egress-qos-map 3") {
                setState("qos-pcp3")
                setState("qos-marked")
            }
            if configHas(conf, "egress-qos-map 5") {
                setState("qos-pcp5")
                setState("qos-marked")
            }
            fmt.Fprintln(os.Stderr, "ze: interface backend vpp ready")
        case "traffic.conf":
            if configHas(conf, "interface loop0") { setState("pol-default") } else { setState("clear-pol-default") }
            fmt.Fprintln(os.Stderr, "traffic-control config applied")
        case "traffic-proto.conf":
            if configHas(conf, "interface loop0") { setState("pol-tcp") } else { setState("clear-pol-tcp") }
            fmt.Fprintln(os.Stderr, "traffic-control config applied")
        case "traffic-dscp.conf":
            if configHas(conf, "interface loop0") { setState("pol-cs6") } else { setState("clear-pol-cs6") }
            fmt.Fprintln(os.Stderr, "traffic-control config applied")
        case "traffic-mc.conf":
            if configHas(conf, "interface loop0") { setState("pol-web"); setState("pol-dns") } else { setState("clear-pol-multi") }
            fmt.Fprintln(os.Stderr, "traffic-control config applied")
        case "firewall.conf":
            if configHas(conf, "table wan") { setState("acl") } else { setState("clear-acl") }
            fmt.Fprintln(os.Stderr, "firewall config applied")
        default:
            fmt.Fprintln(os.Stderr, "ze: interface backend vpp ready")
        }
        // Run until the proof's SIGTERM pkill names this config, bounded at
        // 300 seconds like the sleep it replaces.
        for range 6000 {
            if hasState("stop." + conf) { clearState("stop." + conf); return }
            time.Sleep(50 * time.Millisecond)
        }
    default:
        record(args)
    }
}

func goMain() {
    args := os.Args[1:]
    out := ""
    for i := 1; i < len(args); i++ {
        if args[i-1] == "-o" { out = args[i] }
    }
    if out == "" { return }
    _ = os.MkdirAll(filepath.Dir(out), 0755)
    executable, err := os.Executable()
    if err != nil { os.Exit(1) }
    src, err := os.Open(executable)
    if err != nil { os.Exit(1) }
    defer src.Close()
    dst, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
    if err != nil { os.Exit(1) }
    if _, err := io.Copy(dst, src); err != nil { dst.Close(); os.Exit(1) }
    if err := dst.Close(); err != nil { os.Exit(1) }
    _ = os.Chmod(out, 0755)
}

func hostMain() {
    args := os.Args[1:]
    if len(args) < 3 || args[0] != "appliance" { return }
    dir := filepath.Join(os.Getenv("ZE_APPLIANCE_DIR"), args[2])
    switch args[1] {
    case "init":
        _ = os.MkdirAll(dir, 0755)
        _ = os.WriteFile(filepath.Join(dir, "appliance.json"), []byte("{\"name\":\""+args[2]+"\",\"image\":{\"arch\":\"amd64\"}}"), 0644)
    case "build":
        _ = os.MkdirAll(dir, 0755)
        _ = os.WriteFile(filepath.Join(dir, "ze-hugepages.img"), nil, 0644)
    }
}

func sshpassMain() {
    for _, arg := range os.Args[1:] {
        switch arg {
        case "show host | kernel | json":
            fmt.Printf("{\"cmdline\":\"console=ttyS0 %s\"}\n", os.Getenv("ZE_HP_CMDLINE"))
            return
        case "show host | memory | json":
            total := os.Getenv("ZE_HP_TOTAL")
            if total == "" { total = "64" }
            fmt.Printf("{\"hugepages-total\":%s}\n", total)
            return
        }
    }
}
`

// zeRunDirConfig is the path the container daemon starts from for one scenario
// input: the producer is vppIface.daemonArgs (internal/le/test/deployment/vppiface.go),
// which stages `<file>` under the container-private zeRunDir as
// /run/ze/<file>/ze.conf so the root daemon owns every ancestor of its store.
func zeRunDirConfig(file string) string {
	return "/run/ze/" + file + "/ze.conf"
}
