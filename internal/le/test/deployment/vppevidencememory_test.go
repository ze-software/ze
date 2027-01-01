package testdeployment

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/programbundle"
)

const (
	memoryTestRecord = `{"pid":42,"pidfd_inode":7001,"manifest_sha256":"ab"}`
	memoryTestCheck  = `{"pidfd-inode":7001,"verdict":"usable","asked":{"plugins":["wireguard_plugin.so"]},"warnings":[],"missing":{}}`
	memoryTestMaps   = "55d0c0a00000-55d0c0a28000 r--p 00000000 00:01 1031 /memfd:vpp (deleted)\n" +
		"7f1260000000-7f1260010000 rw-s 00000000 00:19 12 /dev/shm/ze-vpp-global_vm\n"
)

func memoryTestManifest() *programbundle.Manifest {
	return &programbundle.Manifest{PluginDir: "lib/vpp_plugins", Files: []programbundle.ManifestFile{
		{Path: "bin/vpp", SHA256: "aa11"},
		{Path: "lib/vpp_crypto_engines/openssl_crypto_engine.so", SHA256: "bb22"},
		{Path: "lib/vpp_crypto_engines/native_crypto_engine.so", SHA256: "cc33"},
		{Path: "licences/libc6.txt", SHA256: "dd44"},
	}}
}

// wantFault fails the test unless fault holds want. An empty want asks for no fault.
func wantFault(t *testing.T, fault, want string) {
	t.Helper()
	if want == "" {
		if fault != "" {
			t.Fatalf("fault %q, want none", fault)
		}
		return
	}
	if !strings.Contains(fault, want) {
		t.Fatalf("fault %q, want one that holds %q", fault, want)
	}
}

// VALIDATES: the two scenarios in which ze carries VPP run only when named, apart from
// the shared container, and the default run stays at seventeen scenarios.
// PREVENTS: a default run that needs IPsec and WireGuard in the kernel of the host.
func TestMemoryScenariosAreOptIn(t *testing.T) {
	v := newVPP(t.TempDir())
	shared, fromMemory := splitMemoryRuns(v.scenarioRuns())
	if len(shared) != 17 || len(fromMemory) != 0 {
		t.Fatalf("the default run has %d shared and %d memory scenarios, want 17 and 0", len(shared), len(fromMemory))
	}
	v.Scenarios = []string{VPPScenarioMemoryNoReadlink, VPPScenarioIPsecVPPTunnel, VPPScenarioMemoryTunnels}
	steps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatal(err)
	}
	shared, fromMemory = splitMemoryRuns(steps)
	if len(shared) != 1 || shared[0].name != VPPScenarioIPsecVPPTunnel {
		t.Fatalf("shared scenarios %v, want %s alone", shared, VPPScenarioIPsecVPPTunnel)
	}
	if len(fromMemory) != 2 || fromMemory[0].name != VPPScenarioMemoryTunnels || fromMemory[1].name != VPPScenarioMemoryNoReadlink {
		t.Fatalf("memory scenarios %v, want the tunnels and then the run without readlink", fromMemory)
	}
	if fromMemory[0].withoutReadlink || !fromMemory[1].withoutReadlink {
		t.Fatal("the run without readlink is not the one that changes the library")
	}
}

// VALIDATES: the container of ze gets three named capabilities, two devices, the ze
// program and two scratch folders.
// PREVENTS: --privileged, a device of a network card, and the checkout, in which
// earlier runs left files of VPP.
func TestMemoryContainerIsNarrow(t *testing.T) {
	v := newVPP("/checkout")
	spec := v.memoryContainerSpec("name", "/work", vppMemoryZeRel("amd64", false))
	if want := []string{"NET_ADMIN", "NET_RAW", "SYS_ADMIN"}; !slices.Equal(spec.Capabilities, want) {
		t.Errorf("capabilities %q, want %q", spec.Capabilities, want)
	}
	if want := []string{"/dev/net/tun", "/dev/vhost-net"}; !slices.Equal(spec.Devices, want) {
		t.Errorf("devices %q, want %q", spec.Devices, want)
	}
	for _, mount := range spec.Mounts {
		if mount.Source == v.Tree {
			t.Errorf("the checkout is mounted at %s", mount.Target)
		}
	}
	if line := strings.Join(detachedArgv(t, spec), " "); strings.Contains(line, "--privileged") {
		t.Errorf("the container is privileged: %s", line)
	}
}

// VALIDATES: a ze that carries VPP runs without ZE_FOLDER, and any other proof keeps it.
// PREVENTS: a proof of the start from memory in which ze takes VPP from files.
func TestMemoryDaemonHasNoZeFolder(t *testing.T) {
	v := newVPP(t.TempDir())
	hasFolder := func() bool {
		for _, variable := range v.evidenceDaemonExec("container", "x.conf", 0).Environment {
			if variable.Name == zeFolderVariable {
				return true
			}
		}
		return false
	}
	if !hasFolder() {
		t.Error("a ze without VPP has no ZE_FOLDER")
	}
	v.carried = memoryTestManifest()
	if hasFolder() {
		t.Error("a ze that carries VPP has ZE_FOLDER")
	}
	if got := v.daemonBinary(); got != vppMemoryZe {
		t.Errorf("the daemon is %s, want %s", got, vppMemoryZe)
	}
}

// VALIDATES: the configuration turns DPDK off, asks for pages of the usual size, and
// holds both tunnels.
// PREVENTS: a VPP that probes the cards of the host or needs reserved huge pages.
func TestMemoryGatewayConfig(t *testing.T) {
	m := &memoryTunnels{VPP: newVPP(t.TempDir()), router: bgpKeys{private: "PRIVATE"}, far: bgpKeys{public: "PUBLIC"}}
	config := m.gatewayConfig("LOGIN")
	for _, want := range []string{
		"dpdk false;", "hugepage-size default;", "address [ 10.151.1.1/24 10.152.1.1/24 ];", "ethernet tap52 {",
		"source-address 192.0.2.1;", `private-key "PRIVATE";`, `public-key "PUBLIC";`, "allowed-ips [ 10.152.2.0/24 ];",
		"encryption aes256gcm;", "route 10.151.9.0/24 {", "LOGIN",
	} {
		if !strings.Contains(config, want) {
			t.Errorf("the configuration has no %q:\n%s", want, config)
		}
	}
}

// VALIDATES: each condition of a start from memory fails the verdict on its own.
// PREVENTS: a proof that passes for a VPP from files, one that ze did not check, or
// answers that were empty.
func TestMemoryStartFault(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*memoryStartFiles)
		want   string
	}{
		{"from memory", func(*memoryStartFiles) {}, ""},
		{"libgcc of the host", func(f *memoryStartFiles) { f.Maps += "7f-7f r-xp 0 08:01 5 /usr/lib/libgcc_s.so.1\n" }, ""},
		{"no process", func(f *memoryStartFiles) { f.Record = `{"pidfd_inode":7001}` }, "names no process"},
		{"another process", func(f *memoryStartFiles) { f.Check = strings.Replace(f.Check, "7001", "7002", 1) }, "another process"},
		{"not checked", func(f *memoryStartFiles) { f.Check = strings.Replace(f.Check, "usable", "not-checked", 1) }, "not-checked"},
		{"DPDK", func(f *memoryStartFiles) { f.Check = strings.Replace(f.Check, "wireguard_plugin", "dpdk_plugin", 1) }, "DPDK"},
		{"a program of the disk", func(f *memoryStartFiles) { f.Program = "/var/lib/ze/vpp/lib/ld-linux-x86-64.so.2\n" }, "the program of VPP"},
		{"a plugin folder on disk", func(f *memoryStartFiles) { f.StartupConf = "path /var/lib/ze/vpp/lib/vpp_plugins\n" }, "startup.conf"},
		{"a library of the disk", func(f *memoryStartFiles) { f.Maps += "7f-7f r-xp 0 08:01 5 /usr/lib/libc.so.6\n" }, "/usr/lib/libc.so.6"},
		{"no maps", func(f *memoryStartFiles) { f.Maps = "" }, "no memory file"},
		{"ZE_FOLDER", func(f *memoryStartFiles) { f.Environment += "ZE_FOLDER=/var/lib/ze\n" }, "ZE_FOLDER"},
		{"no environment", func(f *memoryStartFiles) { f.Environment = "\n" }, "environment"},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := &memoryStartFiles{Record: memoryTestRecord, Check: memoryTestCheck, Program: vppDirectStartExe + "\n",
				StartupConf: "plugins {\n  path /ze-memory/lib/vpp_plugins\n}\n", Maps: memoryTestMaps, Environment: "PATH=/bin\n"}
			test.change(files)
			wantFault(t, memoryStartFault(files, "lib/vpp_plugins"), test.want)
		})
	}
}

// VALIDATES: a file of the bundle is found by its content, under any name.
// PREVENTS: a proof that passes when the disk was not read, or when VPP was renamed.
func TestVPPFilesOnDisk(t *testing.T) {
	const ze = "ee55  " + vppMemoryZe + "\n"
	found, err := vppFilesOnDisk(ze+"AA11  /opt/renamed\ndd44  /usr/share/doc/libc6/copyright\n", memoryTestManifest())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/opt/renamed is bin/vpp"}; !slices.Equal(found, want) {
		t.Errorf("found %q, want %q", found, want)
	}
	if found, err = vppFilesOnDisk(ze, memoryTestManifest()); err != nil || len(found) != 0 {
		t.Errorf("a clean disk answers %q and %v", found, err)
	}
	if _, err = vppFilesOnDisk("", memoryTestManifest()); err == nil {
		t.Error("a listing without the ze program is accepted")
	}
	if _, err = vppFilesOnDisk(ze, &programbundle.Manifest{}); err == nil {
		t.Error("a manifest without files is accepted")
	}
}

// VALIDATES: the recorded answer of VPP v26.06 is read, and a missing engine fails
// unless this CPU cannot run it.
// PREVENTS: a VPP with no crypto engine that passes, which VPP itself never reports.
func TestCryptoEngineFault(t *testing.T) {
	recorded, err := os.ReadFile(filepath.Join("..", "..", "..", "component", "vpp", "testdata", "vpp-26.06-amd64", "show-crypto-engines.txt"))
	if err != nil {
		t.Fatal(err)
	}
	answer, all := string(recorded), []string{"ipsecmb", "native", "openssl"}
	wantFault(t, cryptoEngineFault(answer, all, nil), "")
	header, _, _ := strings.Cut(answer, "\n")
	wantFault(t, cryptoEngineFault(header+"\n", all, nil), "ipsecmb")
	wantFault(t, cryptoEngineFault(header+"\n", all, []string{"ipsecmb"}), "native")
	wantFault(t, cryptoEngineFault(header+"\n", all, all), "")
	wantFault(t, cryptoEngineFault("", all, nil), "Name and Prio")
	wantFault(t, cryptoEngineFault(answer, nil, nil), "no crypto engine")
	if got := bundledEngines(memoryTestManifest()); !slices.Equal(got, []string{"native", "openssl"}) {
		t.Errorf("the bundle has the engines %q", got)
	}
}

// VALIDATES: a text that is no layout of VPP fails on a CPU with AES.
// PREVENTS: a handler that nobody read and that the report calls proven.
func TestUnreadCryptoHandlersFail(t *testing.T) {
	wantFault(t, cryptoHandlerFault("any answer", true), "no line with the columns Algorithm, Op, Simple, Chained, Async")
	wantFault(t, cryptoHandlerFault("any answer", false), "")
	wantFault(t, cryptoHandlerFault(" \n", false), "answered nothing")
}

// recordedCryptoHandlers is the first part of what VPP v26.06 answered on amd64, byte
// for byte, with its terminal colors.
func recordedCryptoHandlers(t *testing.T) string {
	t.Helper()
	recorded, err := os.ReadFile(filepath.Join("testdata", "vpp-26.06-amd64", "show-crypto-handlers.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(recorded)
}

// VALIDATES: the recorded answer is read by its columns: the engine with the star, in
// both rows of an algorithm, and the cell in which no engine has a handler.
// PREVENTS: a parser that takes the first engine of a cell, or a chained one for a
// simple one.
func TestParseVPPCryptoHandlers(t *testing.T) {
	rows, err := parseVPPCryptoHandlers(recordedCryptoHandlers(t))
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[cryptoHandlerKey]cryptoHandlersInUse{
		{"des-cbc", "enc"}:                       {"openssl", "openssl"},
		{"aes-128-cbc", "dec"}:                   {"native", "openssl"},
		{"aes-256-gcm-icv16-aad8", "enc"}:        {"native", "ipsecmb"},
		{"aes-256-gcm-icv16-aad8", "dec"}:        {"native", "ipsecmb"},
		{"aes-192-gcm-icv16-aad20", "dec"}:       {"native", ""},
		{"chacha20-poly1305", "enc"}:             {"ipsecmb", "ipsecmb"},
		{"sha1-160-icv12", "hmac"}:               {"ipsecmb", "openssl"},
		{"aes-256-null-gmac", "dec"}:             {"openssl", "openssl"},
		{"aes-128-gcm-icv16-aad12", "enc"}:       {"native", "ipsecmb"},
		{"chacha20-poly1305-icv16-aad12", "dec"}: {"ipsecmb", "ipsecmb"},
	} {
		if got, listed := rows[key]; !listed || got != want {
			t.Errorf("%v answers %v (listed %t), want %v", key, got, listed, want)
		}
	}
}

// VALIDATES: OpenSSL in use for one form of AES-GCM fails, for a packet in one buffer
// and in a chain, and so does a form without a row, without a handler or without a star.
// PREVENTS: a VPP that encrypts slowly and passes, and a changed layout that passes.
func TestCryptoHandlerFault(t *testing.T) {
	recorded := recordedCryptoHandlers(t)
	wantFault(t, cryptoHandlerFault(recorded, true), "")
	plain := terminalColorRe.ReplaceAllString(recorded, "")
	wantFault(t, cryptoHandlerFault(plain, true), "")

	const row = "aes-256-gcm-icv16-aad8        enc  openssl native* ipsecmb   openssl ipsecmb*   -    \r\n"
	if strings.Count(plain, row) != 1 {
		t.Fatalf("the recorded answer does not hold the row %q once", row)
	}
	for _, test := range []struct{ name, row, want string }{
		{"OpenSSL in one buffer", strings.Replace(row, "openssl native* ipsecmb ", "openssl* native ipsecmb ", 1),
			"uses OpenSSL for aes-256-gcm-icv16-aad8 enc and a packet in one buffer"},
		{"OpenSSL in a chain", strings.Replace(row, "openssl ipsecmb*", "openssl* ipsecmb", 1),
			"uses OpenSSL for aes-256-gcm-icv16-aad8 enc and a packet in a chain"},
		{"no handler", strings.Replace(row, "openssl ipsecmb*", "-               ", 1), "no handler for aes-256-gcm-icv16-aad8 enc"},
		{"another name", strings.Replace(row, "gcm-icv16-aad8", "gcm-icv12-aad8", 1), "no row for aes-256-gcm-icv16-aad8 enc"},
		{"no star", strings.Replace(row, "native*", "native ", 1), "no engine is marked"},
		{"two stars", strings.Replace(row, "openssl native* ipsecmb ", "openssl native* ipsecmb*", 1), "both native and ipsecmb"},
		{"moved columns", strings.Replace(row, "enc  ", "enc      ", 1), "does not fit the columns"},
		{"a short row", "aes-256-gcm-icv16-aad8        enc  native*\r\n", "all the columns"},
		{"a row twice", row + row, "two rows"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantFault(t, cryptoHandlerFault(strings.Replace(plain, row, test.row, 1), true), test.want)
		})
	}
	wantFault(t, cryptoHandlerFault(strings.Replace(plain, "Chained", "Batched", 1), true), "no line with the columns")
}

// VALIDATES: OpenSSL in use fails for each of the 18 rows of AES-GCM that IPsec can use
// (three key sizes, three forms, both directions), for a packet in one buffer and in a chain.
// PREVENTS: a verdict that looks at one key size, or at encryption alone.
func TestCryptoHandlerFaultReadsEachForm(t *testing.T) {
	plain := terminalColorRe.ReplaceAllString(recordedCryptoHandlers(t), "")
	lines := strings.SplitAfter(plain, "\n")
	var name string
	rows := 0
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// The row for dec leaves the name out, because it belongs to the row above.
		op := fields[0]
		if op != "dec" {
			if len(fields) < 2 {
				continue
			}
			name, op = fields[0], fields[1]
		}
		// RFC 4106 Section 5: the AAD of ESP is 8 octets, or 12 with extended sequence
		// numbers. VPP lists 20 and 28 as well, which ESP never uses.
		if !strings.HasSuffix(name, "-gcm") && !strings.HasSuffix(name, "-gcm-icv16-aad8") && !strings.HasSuffix(name, "-gcm-icv16-aad12") {
			continue
		}
		rows++
		for _, change := range []struct{ from, to, want string }{
			{"openssl native* ipsecmb ", "openssl* native ipsecmb ", "a packet in one buffer"},
			{"openssl ipsecmb*", "openssl* ipsecmb", "a packet in a chain"},
		} {
			t.Run(name+" "+op+" "+change.want, func(t *testing.T) {
				if strings.Count(line, change.from) != 1 {
					t.Fatalf("the recorded row does not hold %q once: %q", change.from, line)
				}
				changed := slices.Clone(lines)
				changed[i] = strings.Replace(line, change.from, change.to, 1)
				wantFault(t, cryptoHandlerFault(strings.Join(changed, ""), true),
					"uses OpenSSL for "+name+" "+op+" and "+change.want)
			})
		}
	}
	if rows != 18 {
		t.Fatalf("the recorded answer has %d rows of AES-GCM, want 18", rows)
	}
}

func TestCPUHasAES(t *testing.T) {
	for _, test := range []struct {
		text string
		want bool
	}{
		{"processor\t: 0\nflags\t\t: fpu aes avx2\n", true},
		{"flags\t\t: fpu vaes\n", false},
		{"Features\t: fp asimd aes\n", true},
	} {
		if got, err := cpuHasAES(test.text); err != nil || got != test.want {
			t.Errorf("%q answers %t and %v, want %t", test.text, got, err, test.want)
		}
	}
	if _, err := cpuHasAES("processor : 0\n"); err == nil {
		t.Error("a cpuinfo without flags is accepted")
	}
}

// VALIDATES: only a refusal that names every engine of the bundle proves the run
// without readlink.
// PREVENTS: a proof that passes for a VPP refused for another reason.
func TestWithoutReadlinkFault(t *testing.T) {
	const refused = `{"verdict":"refused","missing":{"crypto-engines":["openssl","native"]}}`
	const refusal = `{"code":"doctor-vpp-module-missing"}`
	engines := []string{"native", "openssl"}
	wantFault(t, withoutReadlinkFault(refused, refusal, engines), "")
	wantFault(t, withoutReadlinkFault(memoryTestCheck, refusal, engines), "usable")
	wantFault(t, withoutReadlinkFault(strings.Replace(refused, `"openssl",`, "", 1), refusal, engines), "misses the crypto engines")
	wantFault(t, withoutReadlinkFault(refused, `{"code":"doctor-vpp-process"}`, engines), "doctor-vpp-process")
	wantFault(t, withoutReadlinkFault(refused, "", engines), "start-refusal")
	wantFault(t, withoutReadlinkFault("", refusal, engines), "start-check")
	wantFault(t, withoutReadlinkFault(refused, refusal, nil), "no crypto engine")
}

const memoryTestWire = `ARP, Request who-has 192.0.2.2 tell 192.0.2.1, length 28
IP 192.0.2.1.500 > 192.0.2.2.500: isakmp: parent_sa ikev2_init[I]
IP 192.0.2.1 > 192.0.2.2: ESP(spi=0xc0000001,seq=0x1), length 136
IP 192.0.2.2 > 192.0.2.1: ESP(spi=0xc0000002,seq=0x1), length 136
IP 192.0.2.1.51820 > 192.0.2.2.51820: UDP, length 128
IP 192.0.2.2.51820 > 192.0.2.1.51820: UDP, length 128
`

// VALIDATES: each tunnel counts in each direction, and one packet of a protected
// network fails the capture, whoever sent it.
// PREVENTS: a leak that passes, and an empty capture that passes as a clean one.
func TestWireTraffic(t *testing.T) {
	wire := parseWireTraffic(memoryTestWire)
	wantFault(t, wireEncryptedFault(&wire, 1), "")
	wantFault(t, wireEncryptedFault(&wire, 2), "ESP from VPP")
	wantFault(t, wireControlFault(&wire), "from VPP")
	for _, one := range []struct{ remove, want string }{
		{"IP 192.0.2.2 >", "ESP to VPP"}, {"IP 192.0.2.1.51820 >", "WireGuard from VPP"}, {"IP 192.0.2.2.51820 >", "WireGuard to VPP"},
	} {
		cut := parseWireTraffic(strings.Replace(memoryTestWire, one.remove, "IP 203.0.113.9 >", 1))
		wantFault(t, wireEncryptedFault(&cut, 1), one.want)
	}
	empty := parseWireTraffic("")
	wantFault(t, wireEncryptedFault(&empty, 1), "0 packets")

	const out = "IP 10.151.1.2 > 10.151.9.2: ICMP echo request, id 1, seq 1, length 64\n"
	const in = "IP 10.151.9.2 > 10.151.1.2: ICMP echo reply, id 1, seq 1, length 64\n"
	const quoted = "IP 192.0.2.1 > 192.0.2.2: ICMP host 10.152.2.2 unreachable, length 92\n"
	for _, leak := range []struct {
		line    string
		out, in int
	}{{out, 1, 0}, {in, 0, 1}, {quoted, 1, 0}} {
		wire := parseWireTraffic(memoryTestWire + leak.line)
		if wire.ClearOut != leak.out || wire.ClearIn != leak.in {
			t.Errorf("%q counts %d out and %d in, want %d and %d", leak.line, wire.ClearOut, wire.ClearIn, leak.out, leak.in)
		}
		wantFault(t, wireEncryptedFault(&wire, 1), "cleartext")
	}
	oneWay, both := parseWireTraffic(out), parseWireTraffic(out+in)
	wantFault(t, wireControlFault(&oneWay), "to VPP")
	wantFault(t, wireControlFault(&both), "")
}

// VALIDATES: each counter has to advance by the packets that were sent.
// PREVENTS: a tunnel that works one way, and counters of an earlier phase.
func TestTunnelCounterFault(t *testing.T) {
	read := func(packets, bytes uint64) []tunnelCounter {
		return []tunnelCounter{{"packets", packets, 1}, {"bytes", bytes, 84}}
	}
	before := read(3, 100)
	wantFault(t, tunnelCounterFault(before, read(13, 940), 10), "")
	wantFault(t, tunnelCounterFault(before, read(12, 940), 10), "packets advanced by 9")
	wantFault(t, tunnelCounterFault(before, read(13, 939), 10), "bytes advanced by 839")
	wantFault(t, tunnelCounterFault(before, read(2, 940), 10), "went back")
	wantFault(t, tunnelCounterFault(before, before[:1], 0), "same counters")
	wantFault(t, tunnelCounterFault(before, []tunnelCounter{before[1], before[0]}, 0), "same counters")
	wantFault(t, tunnelCounterFault(nil, nil, 0), "no tunnel counter")
}

func TestWireGuardTransfer(t *testing.T) {
	received, sent, err := wireGuardTransfer("key", "key\t128\t256\n")
	if err != nil || received != 128 || sent != 256 {
		t.Fatalf("transfer answers %d, %d and %v", received, sent, err)
	}
	for _, text := range []string{"", "other 1 2", "key 1", "key x 2", "key 1 x", "key 1 2 key 3 4"} {
		if _, _, err := wireGuardTransfer("key", text); err == nil {
			t.Errorf("%q is accepted", text)
		}
	}
}

// VALIDATES: one lost packet while ze is killed fails the check.
// PREVENTS: an outage that new pings afterwards would hide.
func TestUninterruptedPingFault(t *testing.T) {
	summary := func(counts string) string {
		return "--- 10.151.2.2 ping statistics ---\n" + counts + ", time 30000ms\n"
	}
	wantFault(t, uninterruptedPingFault("IPsec", summary("900 packets transmitted, 900 received, 0% packet loss")), "")
	wantFault(t, uninterruptedPingFault("IPsec", summary("900 packets transmitted, 899 received, 0.1% packet loss")), "1 of 900")
	wantFault(t, uninterruptedPingFault("IPsec", summary("300 packets transmitted, 300 received, 0% packet loss")), "sent 300")
	wantFault(t, uninterruptedPingFault("IPsec", summary("20 packets transmitted, 20 received, 0% packet loss")), "sent 20")
	wantFault(t, uninterruptedPingFault("IPsec", ""), "summary line")
}

// VALIDATES: ESP inside UDP port 4500 counts as ESP in its direction. IKE on the same
// port counts as neither tunnel, and the evidence shows it.
// PREVENTS: a working tunnel that fails because IKE chose UDP, and packets of IKE that
// pass for ESP.
func TestWireTrafficReadsESPInUDP(t *testing.T) {
	const ike = "IP 192.0.2.1.4500 > 192.0.2.2.4500: NONESP-encap: isakmp: child_sa  ikev2_auth[I]"
	wire := parseWireTraffic(ike + "\n" +
		"IP 192.0.2.1.4500 > 192.0.2.2.4500: UDP-encap: ESP(spi=0xc0000001,seq=0x1), length 136\n" +
		"IP 192.0.2.2.4500 > 192.0.2.1.4500: UDP-encap: ESP(spi=0xc0000002,seq=0x1), length 136\n" +
		"IP 192.0.2.2.4500 > 192.0.2.1.4500: UDP-encap: ESP(spi=0xc0000002,seq=0x2), length 136\n")
	if wire.ESPOut != 1 || wire.ESPIn != 2 || wire.ESPInUDP != 3 {
		t.Errorf("ESP counts %d out, %d in and %d in UDP, want 1, 2 and 3", wire.ESPOut, wire.ESPIn, wire.ESPInUDP)
	}
	wantFault(t, wireEncryptedFault(&wire, 1), "WireGuard from VPP")
	for _, want := range []string{"ESP: 1 from VPP, 2 to VPP, 3 of them in UDP", "WireGuard: 0 from VPP", "other: " + ike} {
		if evidence := wire.evidence(); !strings.Contains(evidence, want) {
			t.Errorf("the evidence has no %q:\n%s", want, evidence)
		}
	}
}

// VALIDATES: the WireGuard interfaces are read under the names that VPP gave them.
// PREVENTS: counters of an interface that only ze calls wg0.
func TestVPPWireGuardNames(t *testing.T) {
	const answer = "              Name               Idx    State  MTU (L3/IP4/IP6/MPLS)     Counter          Count\r\n" +
		"local0                            0     down          0/0/0/0\r\n" +
		"tap51                             1      up          9000/0/0/0     rx packets                    12\r\n" +
		"wg0                               5      up          1420/0/0/0     rx packets                    12\r\n" +
		"                                                                    tx packets                    13\r\n" +
		"wg12                              6      up          1420/0/0/0\r\n" +
		"wgate0                            7      up          1420/0/0/0\r\n"
	if got, want := vppWireGuardNames(answer), []string{"wg0", "wg12"}; !slices.Equal(got, want) {
		t.Errorf("the names are %q, want %q", got, want)
	}
	if got := vppWireGuardNames(""); len(got) != 0 {
		t.Errorf("no answer names %q", got)
	}
}

// VALIDATES: the pings have to go on for 20 s after ze is gone, and end before the
// peer gives the killed ze up.
// PREVENTS: a slow lab that kills ze as the pings end, and calls that no interruption.
func TestKillTimeFault(t *testing.T) {
	wantFault(t, killTimeFault(5*time.Second), "")
	wantFault(t, killTimeFault(memoryLongPingLength-memoryAfterKillMin), "")
	wantFault(t, killTimeFault(memoryLongPingLength-memoryAfterKillMin+time.Second), "1m11s after the pings began")
	gap, err := time.ParseDuration(memoryLongPingGap + "s")
	if err != nil {
		t.Fatal(err)
	}
	if got := memoryLongPing * gap; got != memoryLongPingLength {
		t.Errorf("%d packets last %s, want %s", memoryLongPing, got, memoryLongPingLength)
	}
	// The default of dead-peer-detection timeout (ze-ipsec-conf.yang).
	peerGivesUp := 120 * time.Second
	if memoryLongPingLength >= peerGivesUp {
		t.Errorf("the pings last %s, and the peer removes the tunnel after %s", memoryLongPingLength, peerGivesUp)
	}
}

// VALIDATES: a VPP that ended has no start time, although Linux still has its entry.
// PREVENTS: a dead VPP that passes for the process that ze started.
func TestProcessStartTimeRefusesAnEndedProcess(t *testing.T) {
	for _, state := range []string{"Z", "X"} {
		stat := "42 (vpp main) " + state + " 1 42 42 0 -1 4194560 1 0 0 0 5 6 0 0 20 0 3 0 987654 100 200\n"
		if got, err := processStartTime(stat); err == nil {
			t.Errorf("a process in state %s has the start time %s", state, got)
		}
	}
}

func TestProcessStartTime(t *testing.T) {
	stat := "42 (vpp main) S 1 42 42 0 -1 4194560 1 0 0 0 5 6 0 0 20 0 3 0 987654 100 200\n"
	if got, err := processStartTime(stat); err != nil || got != "987654" {
		t.Fatalf("the start time is %q and %v, want 987654", got, err)
	}
	for _, text := range []string{"", "42 (vpp) S 1 42\n"} {
		if _, err := processStartTime(text); err == nil {
			t.Errorf("%q is accepted", text)
		}
	}
}

func TestVPPInterfacePacketsReadsBothDirections(t *testing.T) {
	const answer = "Name  Idx  State  MTU (L3/IP4/IP6/MPLS)  Counter  Count\n" +
		"wg0   5    up     1420/0/0/0             rx packets  12\n" +
		"                                         rx bytes    1008\n" +
		"                                         tx packets  13\n"
	for direction, want := range map[string]uint64{vppDirectionRx: 12, vppDirectionTx: 13} {
		if got, err := parseVPPInterfacePackets(answer, "wg0", direction); err != nil || got != want {
			t.Errorf("%s answers %d and %v, want %d", direction, got, err, want)
		}
	}
	silent, _, _ := strings.Cut(answer, "                                         tx")
	if _, err := parseVPPInterfacePackets(silent, "wg0", vppDirectionTx); err == nil {
		t.Error("an interface without a tx row is accepted")
	}
}

// VALIDATES: the committed libraries of both architectures lose the export readlink
// and nothing else, and the overlay embeds that copy beside VPP.
// PREVENTS: a run without readlink that runs with it, and a changed checkout.
func TestOverlayWithoutReadlink(t *testing.T) {
	tree := filepath.Join("..", "..", "..", "..")
	for _, goarch := range []string{"amd64", "arm64"} {
		key := memoryLibraryDir + "/memlib-" + goarch + ".so"
		library, err := os.ReadFile(filepath.Join(tree, filepath.FromSlash(key)))
		if err != nil {
			t.Fatal(err)
		}
		overlay := filepath.Join(t.TempDir(), "overlay.json")
		if err := appliance.WriteVPPOverlay(overlay, appliance.VPPBundleEntry{ManifestPath: "/m", ArchivePath: "/a"}); err != nil {
			t.Fatal(err)
		}
		if err := overlayWithoutReadlink(tree, goarch, overlay); err != nil {
			t.Fatalf("%s: %v", goarch, err)
		}
		body, err := os.ReadFile(overlay)
		if err != nil {
			t.Fatal(err)
		}
		var file struct{ Replace map[string]string }
		if err := json.Unmarshal(body, &file); err != nil {
			t.Fatal(err)
		}
		if len(file.Replace) != 3 {
			t.Fatalf("%s: the overlay replaces %v, want VPP's two files and the library", goarch, file.Replace)
		}
		changed, err := os.ReadFile(file.Replace[key])
		if err != nil {
			t.Fatal(err)
		}
		if len(changed) != len(library) {
			t.Fatalf("%s: the library changed its size", goarch)
		}
		different := 0
		for i := range library {
			if library[i] != changed[i] {
				different++
			}
		}
		if different != 1 {
			t.Errorf("%s: %d bytes differ, want 1", goarch, different)
		}
		names, err := dynamicNames(changed)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(names, readlinkSymbol) || !slices.Contains(names, "readlinkat") {
			t.Errorf("%s: the library exports %q", goarch, names)
		}
		if _, err := hideReadlink(changed); err == nil {
			t.Errorf("%s: a library without readlink is accepted", goarch)
		}
	}
}
