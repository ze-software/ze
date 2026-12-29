// Design: docs/research/vpp-deployment-reference.md -- live deferred VPP counterfactual, least-privilege, and DPDK baseline proofs.

package testqemu

import (
	"slices"
	"strings"
	"testing"
	"time"

	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// VALIDATES: dockerLabVM.argv() preserves exact default args when hostMTU==0
// and non-emulatedIOMMU arm64 is untouched, while appending ,host_mtu=<N> on
// both emulated IOMMU virtio-net-pci devices and upgrading arm64 emulatedIOMMU
// to smmuv3 + pcie-root-port + virtio-net-pci.
// PREVENTS: breaking existing dockerlab_test.go argv expectations or omitting
// host_mtu=1500 / smmuv3 on DPDK and patch-0107 QEMU runs.
func TestDockerLabVMArgvHostMTUAndARM64SMMU(t *testing.T) {
	baseAMD64 := dockerLabVM{
		goarch: ArchAMD64, accelerator: acceleratorKVM,
		image: "/cache/debian.qcow2", imageFormat: "qcow2",
		cidata: "/run/cidata.iso", console: "/run/console.log",
		serialConsole: true, memory: vppUnitMemoryMiB, cpus: vppUnitCPUs,
		sshPort: 2222, emulatedIOMMU: true,
	}
	argvDefault := baseAMD64.argv()
	joinedDefault := strings.Join(argvDefault, " ")
	for _, want := range []string{
		"-machine q35,kernel-irqchip=split,accel=kvm",
		"-device intel-iommu,intremap=on,device-iotlb=on",
		"virtio-net-pci,netdev=hp0,mac=" + vppUnitPeerMAC + ",bus=rp1,iommu_platform=on,disable-legacy=on",
		"virtio-net-pci,netdev=hp1,mac=" + vppUnitDPDKMAC + ",bus=rp2,iommu_platform=on,disable-legacy=on",
	} {
		if !strings.Contains(joinedDefault, want) {
			t.Fatalf("amd64 emulatedIOMMU default argv missing %q:\n%s", want, joinedDefault)
		}
	}
	if strings.Contains(joinedDefault, "host_mtu=") {
		t.Fatalf("amd64 hostMTU=0 unexpectedly emitted host_mtu=:\n%s", joinedDefault)
	}

	mtuAMD64 := baseAMD64
	mtuAMD64.hostMTU = 1500
	joinedMTU := strings.Join(mtuAMD64.argv(), " ")
	for _, want := range []string{
		"virtio-net-pci,netdev=hp0,mac=" + vppUnitPeerMAC + ",bus=rp1,iommu_platform=on,disable-legacy=on,host_mtu=1500",
		"virtio-net-pci,netdev=hp1,mac=" + vppUnitDPDKMAC + ",bus=rp2,iommu_platform=on,disable-legacy=on,host_mtu=1500",
	} {
		if !strings.Contains(joinedMTU, want) {
			t.Fatalf("amd64 hostMTU=1500 argv missing %q:\n%s", want, joinedMTU)
		}
	}
	if strings.Contains(joinedMTU, "netdev=net0,host_mtu=") {
		t.Fatalf("management NIC net0 must not carry host_mtu:\n%s", joinedMTU)
	}

	plainARM64 := dockerLabVM{
		goarch: ArchARM64, accelerator: acceleratorHVF, firmware: "/fw/edk2-aarch64-code.fd",
		image: "/cache/debian.qcow2", imageFormat: "qcow2",
		cidata: "/run/cidata.iso", console: "/run/console.log",
		serialConsole: true, memory: vppUnitMemoryMiB, cpus: vppUnitCPUs,
		sshPort: 2222, emulatedIOMMU: false,
	}
	joinedPlainARM64 := strings.Join(plainARM64.argv(), " ")
	if !strings.Contains(joinedPlainARM64, "-machine virt,highmem=on,accel=hvf") {
		t.Fatalf("plain arm64 missing virt machine:\n%s", joinedPlainARM64)
	}
	for _, banned := range []string{"smmuv3", "pcie-root-port", "hp0", "hp1", "intel-iommu", "host_mtu="} {
		if strings.Contains(joinedPlainARM64, banned) {
			t.Fatalf("non-emulatedIOMMU arm64 argv unexpectedly carried %q:\n%s", banned, joinedPlainARM64)
		}
	}

	smmuARM64 := plainARM64
	smmuARM64.emulatedIOMMU = true
	joinedSMMU := strings.Join(smmuARM64.argv(), " ")
	for _, want := range []string{
		"-machine virt,highmem=on,accel=hvf,iommu=smmuv3",
		"-device pcie-root-port,id=rp1,chassis=1,slot=1",
		"-device pcie-root-port,id=rp2,chassis=2,slot=2",
		"virtio-net-pci,netdev=hp0,mac=" + vppUnitPeerMAC + ",bus=rp1,iommu_platform=on,disable-legacy=on",
		"virtio-net-pci,netdev=hp1,mac=" + vppUnitDPDKMAC + ",bus=rp2,iommu_platform=on,disable-legacy=on",
	} {
		if !strings.Contains(joinedSMMU, want) {
			t.Fatalf("arm64 smmuv3 argv missing %q:\n%s", want, joinedSMMU)
		}
	}
	if strings.Contains(joinedSMMU, "intel-iommu") {
		t.Fatalf("arm64 smmuv3 argv must not include intel-iommu:\n%s", joinedSMMU)
	}
	if strings.Contains(joinedSMMU, "host_mtu=") {
		t.Fatalf("arm64 hostMTU=0 unexpectedly emitted host_mtu=:\n%s", joinedSMMU)
	}

	smmuARM64MTU := smmuARM64
	smmuARM64MTU.hostMTU = 1500
	joinedSMMUMTU := strings.Join(smmuARM64MTU.argv(), " ")
	for _, want := range []string{
		"virtio-net-pci,netdev=hp0,mac=" + vppUnitPeerMAC + ",bus=rp1,iommu_platform=on,disable-legacy=on,host_mtu=1500",
		"virtio-net-pci,netdev=hp1,mac=" + vppUnitDPDKMAC + ",bus=rp2,iommu_platform=on,disable-legacy=on,host_mtu=1500",
	} {
		if !strings.Contains(joinedSMMUMTU, want) {
			t.Fatalf("arm64 smmuv3 hostMTU=1500 argv missing %q:\n%s", want, joinedSMMUMTU)
		}
	}
}

// VALIDATES: the DPDK baseline startup.conf uses explicit non-loopback dpdk dev
// and default-hugepage page sizes for both buffers and statseg.
// PREVENTS: silent fallback to 4K pages or loopback-only startup.conf.
func TestVPPDeferredDPDKStartupConfNonLoopback(t *testing.T) {
	conf := buildVPPUnitStartupConfWithDPDK(
		"lib/vpp_plugins",
		[]string{"dpdk_plugin.so", "linux_cp_plugin.so", "linux_nl_plugin.so"},
		"0000:01:00.0",
	)
	for _, want := range []string{
		"dpdk {\n  dev 0000:01:00.0\n}",
		"buffers {\n  buffers-per-numa 16384\n  default data-size 2048\n  page-size default-hugepage\n}",
		"statseg {\n  size 32M\n  page-size default-hugepage\n",
		"plugin dpdk_plugin.so { enable }",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("DPDK startup.conf missing %q:\n%s", want, conf)
		}
	}
	if strings.Contains(conf, "loopback") {
		t.Fatalf("DPDK startup.conf unexpectedly mentions loopback:\n%s", conf)
	}
}

// VALIDATES: vpp-deferred is registered in test qemu Actions() with bounded
// short texts and parseVPPDeferredArgs enforces closed proof and duration rules.
// PREVENTS: unregistered CLI verb, overlong help lines, or silent invalid proof names.
func TestParseVPPDeferredArgsAndActionRegistration(t *testing.T) {
	var found *leaction.Row
	for i := range Actions().Actions {
		act := &Actions().Actions[i]
		if act.Verb == vppDeferredVerb {
			found = act
			break
		}
	}
	if found == nil {
		t.Fatalf("action %q not registered in test qemu Actions()", vppDeferredVerb)
	}
	if found.Summary == "" || len(found.Summary) > 60 {
		t.Fatalf("action %q Summary length = %d, want 1..60", vppDeferredVerb, len(found.Summary))
	}
	if !found.AdmitsItself {
		t.Fatalf("action %q must declare AdmitsItself: true", vppDeferredVerb)
	}

	opts, err := parseVPPDeferredArgs(leaction.Arguments{})
	if err != nil {
		t.Fatalf("default parseVPPDeferredArgs: %v", err)
	}
	if opts.Proof != vppDeferredProofAll || opts.Timeout != vppDeferredDefaultTimeout {
		t.Fatalf("defaults = %+v, want all and %s", opts, vppDeferredDefaultTimeout)
	}

	for _, tc := range []struct {
		raw  string
		want vppDeferredProof
	}{
		{raw: vppDeferredProofAllWord, want: vppDeferredProofAll},
		{raw: vppDeferredProofDPDKWord, want: vppDeferredProofDPDKBaseline},
		{raw: vppDeferredProof0107Word, want: vppDeferredProofPatch0107},
		{raw: vppDeferredProof0108Word, want: vppDeferredProofPatch0108},
	} {
		parsed, parseErr := parseVPPDeferredArgs(leaction.Arguments{
			vppDeferredProofKey: {tc.raw},
			keywordTimeout:      {"15m"},
		})
		if parseErr != nil {
			t.Fatalf("parseVPPDeferredArgs(%q): %v", tc.raw, parseErr)
		}
		if parsed.Proof != tc.want || parsed.Timeout != 15*time.Minute {
			t.Fatalf("parseVPPDeferredArgs(%q) = %+v, want %v / 15m", tc.raw, parsed, tc.want)
		}
	}

	if _, err := parseVPPDeferredArgs(leaction.Arguments{vppDeferredProofKey: {"bogus"}}); err == nil {
		t.Fatal("unknown proof selector accepted")
	}
	if _, err := parseVPPDeferredArgs(leaction.Arguments{keywordTimeout: {"0s"}}); err == nil {
		t.Fatal("zero timeout accepted")
	}
	if _, err := parseVPPDeferredArgs(leaction.Arguments{keywordTimeout: {"1500ms"}}); err == nil {
		t.Fatal("sub-second timeout accepted")
	}
}

// VALIDATES: DPDK baseline metric parsing computes deltas, PPS, Mbps, RTT, and
// hugepage usage, and Text() renders them while rejecting interface errors.
// PREVENTS: silent zero deltas or unflagged RX/TX errors passing as baseline.
func TestParseDPDKBaselineMetrics(t *testing.T) {
	ifBefore := `
GigabitEthernet0/1/0              1     up          9000/0/0/0     rx packets                     5
                                                                   rx bytes                     490
                                                                   tx packets                     5
                                                                   tx bytes                     490
                                                                   rx errors                      0
                                                                   tx errors                      0`
	ifAfter := `
GigabitEthernet0/1/0              1     up          9000/0/0/0     rx packets                   205
                                                                   rx bytes                  286090
                                                                   tx packets                   205
                                                                   tx bytes                  286090
                                                                   rx errors                      0
                                                                   tx errors                      0`
	pingOut := `BURST_SECONDS=0.500000
PING 192.0.2.2 (192.0.2.2) 1400(1428) bytes of data.
--- 192.0.2.2 ping statistics ---
200 packets transmitted, 200 received, 0% packet loss, time 499ms
rtt min/avg/max/mdev = 0.210/0.420/1.150/0.090 ms`
	meminfo := "HugePages_Total:     128\nHugePages_Free:      110\n"

	parsed, err := parseDPDKBaselineMetrics("GigabitEthernet0/1/0", "0000:01:00.0", ifBefore, ifAfter, pingOut, meminfo, "pool 0", "Virtio")
	if err != nil {
		t.Fatalf("parseDPDKBaselineMetrics: %v", err)
	}
	if failure := validateDPDKBaselineResult(&parsed); failure != "" {
		t.Fatalf("validateDPDKBaselineResult rejected valid fixture: %s", failure)
	}
	parsed.Verdict = RunVerdictPass
	if parsed.RxPacketsDelta != 200 || parsed.TxPacketsDelta != 200 {
		t.Fatalf("deltas = rx %d tx %d, want 200/200", parsed.RxPacketsDelta, parsed.TxPacketsDelta)
	}
	if parsed.PacketsPerSecond <= 0 || parsed.ThroughputMbps <= 0 || parsed.RTTAvgMs != 0.420 {
		t.Fatalf("unexpected perf metrics: pps=%v mbps=%v rtt=%v", parsed.PacketsPerSecond, parsed.ThroughputMbps, parsed.RTTAvgMs)
	}

	fullReport := VPPDeferredReport{
		Proof:        vppDeferredProofDPDKBaseline,
		Arch:         ArchARM64,
		Verdict:      RunVerdictPass,
		DPDKBaseline: &parsed,
	}
	txt := fullReport.Text()
	for _, want := range []string{"dpdk-baseline [pass]", "pps=800.0", "throughput_mbps=", "rtt_ms=0.210/0.420/1.150"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("Text() missing %q:\n%s", want, txt)
		}
	}

	errIfAfter := strings.Replace(ifAfter, "rx errors                      0", "rx errors                      2", 1)
	badParsed, err := parseDPDKBaselineMetrics("GigabitEthernet0/1/0", "0000:01:00.0", ifBefore, errIfAfter, pingOut, meminfo, "pool 0", "Virtio")
	if err != nil {
		t.Fatalf("parseDPDKBaselineMetrics error fixture: %v", err)
	}
	if failure := validateDPDKBaselineResult(&badParsed); !strings.Contains(failure, "RX errors") {
		t.Fatalf("expected RX errors rejection, got %q", failure)
	}
}

// VALIDATES: evaluatePatch0107Pair accepts realistic RED (without-0107 queue/configure
// error without MTU-limit log) + GREEN (baseline MTU limited to 1500) logs, and
// rejects reversed or unpatched-passing outcomes.
// PREVENTS: counterfactual 0107 proof passing if unpatched includes 0107 or baseline drops it.
func TestEvaluatePatch0107Counterfactual(t *testing.T) {
	redOut := "--- set interface mtu 9000 ---\nset interface mtu: failed\n--- set interface state up ---\nVirtualFunctionEthernet0/1/0 down\nerrors:\n  rte_eth_rx_queue_setup[port:0, errno:-22]: Invalid argument"
	redLog := "dpdk/dpdk: Interface VirtualFunctionEthernet0/1/0: rte_eth_rx_queue_setup failed: Invalid argument"
	greenOut := "--- set interface mtu 9000 ---\n--- set interface state up ---\nVirtualFunctionEthernet0/1/0 up"
	greenLog := "dpdk/dpdk: Interface VirtualFunctionEthernet0/1/0: MTU limited to 1500, the maximum of the driver"

	pass := evaluatePatch0107Pair(true, redOut, redLog, true, greenOut, greenLog)
	if pass.Verdict != RunVerdictPass {
		t.Fatalf("expected PASS on valid 0107 counterfactual, got %v (%s)", pass.Verdict, pass.Reason)
	}

	// Unpatched must fail if it emits the 0107 log line.
	leakedFix := evaluatePatch0107Pair(true, redOut, greenLog, true, greenOut, greenLog)
	if leakedFix.Verdict != RunVerdictFail || leakedFix.Unpatched.Passed {
		t.Fatalf("expected RED arm failure when unpatched emits 0107 log: %+v", leakedFix)
	}

	// Unpatched must fail if no DPDK interface was discovered.
	noIface := evaluatePatch0107Pair(false, redOut, redLog, true, greenOut, greenLog)
	if noIface.Verdict != RunVerdictFail || noIface.Unpatched.Passed {
		t.Fatalf("expected RED arm failure when DPDK interface is missing: %+v", noIface)
	}

	// Baseline must fail if it lacks the 0107 MTU limit or configure error log.
	missingFix := evaluatePatch0107Pair(true, redOut, redLog, true, greenOut, "dpdk: up")
	if missingFix.Verdict != RunVerdictFail || missingFix.Baseline.Passed {
		t.Fatalf("expected GREEN arm failure when baseline lacks 0107 log: %+v", missingFix)
	}
}

// VALIDATES: evaluatePatch0108Pair accepts realistic RED (without-0108 sweeps live
// kernel sentinel addresses without logging failure) + GREEN (baseline logs failed
// resync, retains all live addresses, and logs retry completion), and fails if
// unpatched keeps all addresses or baseline loses any address or misses logs.
// PREVENTS: counterfactual 0108 proof passing vacuously without real sweep/retention.
func TestEvaluatePatch0108Counterfactual(t *testing.T) {
	sentinels := slices.Clone(patch0108Sentinels[:8])
	var kernelB strings.Builder
	var greenAddrs strings.Builder
	var redAddrs strings.Builder
	greenAddrs.WriteString("loop0 (up):\n  L3 192.0.2.1/30\n")
	redAddrs.WriteString("loop0 (up):\n  L3 192.0.2.1/30\n")
	for i, p := range sentinels {
		kernelB.WriteString("    inet " + p + " scope global zelcp0\n")
		greenAddrs.WriteString("  L3 " + p + "\n")
		if i < 2 {
			redAddrs.WriteString("  L3 " + p + "\n")
		}
	}
	kernelAddrs := kernelB.String()
	redLog := "linux-cp/nl: Error receiving dump replies of type addr: Dump was interrupted (-27)\n"
	greenLog := "linux-cp/nl: Synchronization with the kernel failed (1 in a row). Entries that it did not confirm are kept, so VPP can hold entries that the kernel deleted. Next attempt in 2000ms\n" +
		"linux-cp/nl: Synchronization complete after 1 failed attempts\n"

	pass := evaluatePatch0108Pair(sentinels, redAddrs.String(), kernelAddrs, redLog, greenAddrs.String(), kernelAddrs, greenLog)
	if pass.Verdict != RunVerdictPass {
		t.Fatalf("expected PASS on valid 0108 counterfactual, got %v (%s)", pass.Verdict, pass.Reason)
	}

	// Unpatched must fail if it retains all sentinel addresses.
	noSweep := evaluatePatch0108Pair(sentinels, greenAddrs.String(), kernelAddrs, redLog, greenAddrs.String(), kernelAddrs, greenLog)
	if noSweep.Verdict != RunVerdictFail || noSweep.Unpatched.Passed {
		t.Fatalf("expected RED arm failure when unpatched keeps all sentinel addresses: %+v", noSweep)
	}
	failText := (VPPDeferredReport{Proof: vppDeferredProofPatch0108, Arch: ArchAMD64, Verdict: RunVerdictFail, Patch0108: &noSweep}).Text()
	if !strings.Contains(failText, "unpatched log:") || !strings.Contains(failText, "Dump was interrupted") {
		t.Fatalf("expected failed counterfactual Text() to include failed arm log tail:\n%s", failText)
	}

	// Unpatched must fail if it logs patch-0108's failure string.
	leakedLog := evaluatePatch0108Pair(sentinels, redAddrs.String(), kernelAddrs, greenLog, greenAddrs.String(), kernelAddrs, greenLog)
	if leakedLog.Verdict != RunVerdictFail || leakedLog.Unpatched.Passed {
		t.Fatalf("expected RED arm failure when unpatched emits 0108 log: %+v", leakedLog)
	}

	// Baseline must fail if it misses "Synchronization complete after" or loses an address.
	noComplete := evaluatePatch0108Pair(sentinels, redAddrs.String(), kernelAddrs, redLog, greenAddrs.String(), kernelAddrs, "linux-cp/nl: Synchronization with the kernel failed (1 in a row)")
	if noComplete.Verdict != RunVerdictFail || noComplete.Baseline.Passed {
		t.Fatalf("expected GREEN arm failure when completion log is missing: %+v", noComplete)
	}

	sweptGreen := evaluatePatch0108Pair(sentinels, redAddrs.String(), kernelAddrs, redLog, redAddrs.String(), kernelAddrs, greenLog)
	if sweptGreen.Verdict != RunVerdictFail || sweptGreen.Baseline.Passed {
		t.Fatalf("expected GREEN arm failure when baseline sweeps sentinel addresses: %+v", sweptGreen)
	}
}

// VALIDATES: patch0108ContainerScript generates POSIX sh + awk + ip -batch
// address-dump churn without relying on python3, which is absent from the VPP runtime image.
// PREVENTS: exit 127 ("python3: not found") inside ze-vpp-deployment containers.
func TestPatch0108ContainerScriptNoPython(t *testing.T) {
	for _, variant := range []string{vppDeferredVariantWithout0108, vppDeferredVariantBaseline} {
		script := patch0108ContainerScript(variant)
		for _, want := range []string{"ip -batch", "awk", "kill -STOP", "show interface address loop0", vppDeferred0108CompleteLog} {
			if !strings.Contains(script, want) {
				t.Fatalf("variant %s script missing %q", variant, want)
			}
		}
		if strings.Contains(script, "python") {
			t.Fatalf("variant %s script unexpectedly invokes python:\n%s", variant, script)
		}
	}
}

// VALIDATES: guestBindDPDKVFIOCommand enables vfio_iommu_type1 allow_unsafe_interrupts
// only when running inside an aarch64 guest where HVF QEMU virt lacks GICv3-ITS IRQ remapping.
// PREVENTS: VFIO_SET_IOMMU rejecting 0000:02:00.0 with "No interrupt remapping support" on arm64.
func TestGuestBindDPDKVFIOCommandARM64UnsafeInterrupts(t *testing.T) {
	cmd := guestBindDPDKVFIOCommand(0)
	for _, want := range []string{"$(uname -m)", "aarch64", "/sys/module/vfio_iommu_type1/parameters/allow_unsafe_interrupts"} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("guestBindDPDKVFIOCommand missing %q:\n%s", want, cmd)
		}
	}
	traffic := dpdkBaselineTrafficScript()
	if !strings.Contains(traffic, "vpp_cli \"show interface") || !strings.Contains(traffic, "while True:") {
		t.Fatalf("dpdkBaselineTrafficScript missing vpp_cli read-until-EOF helper")
	}
	if strings.Contains(traffic, "s.recv(16384)") {
		t.Fatalf("dpdkBaselineTrafficScript still uses single s.recv(16384)")
	}
}
