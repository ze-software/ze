// Design: docs/architecture/container/runtime.md -- the test store and its fixture image

package main

import (
	"encoding/binary"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestFdAllowed proves the descriptor judge of the fds mode accepts exactly
// what the shell helper it replaced accepted.
//
// VALIDATES: /dev/null at 0, a pipe at 1 and 2, and the runtime's event and
// cpu.max descriptors at any number pass.
// PREVENTS: a leaked daemon descriptor passing, or a pipe at 0 passing.
func TestFdAllowed(t *testing.T) {
	for _, tc := range []struct {
		number, target string
		want           bool
	}{
		{"0", "/dev/null", true},
		{"0", "pipe:[12]", false},
		{"1", "pipe:[12]", true},
		{"2", "pipe:[13]", true},
		{"1", "/dev/null", false},
		{"7", "anon_inode:[eventpoll]", true},
		{"8", "anon_inode:[eventfd]", true},
		{"9", "/sys/fs/cgroup/cpu.max", true},
		{"3", "socket:[44]", false},
		{"3", "/run/ze/config.db", false},
	} {
		if got := fdAllowed(tc.number, tc.target); got != tc.want {
			t.Errorf("fdAllowed(%q, %q) = %v, want %v", tc.number, tc.target, got, tc.want)
		}
	}
}

// TestHoldsRunAndDeclaring proves the process modes find a plugin by its
// consecutive arguments and skip a process answering a declaration query.
//
// VALIDATES: the words must be consecutive arguments; both spellings of the
// plugin mode key mark a declaring process.
// PREVENTS: matching words split across arguments, or killing a declare-mode
// process in place of the running plugin.
func TestHoldsRunAndDeclaring(t *testing.T) {
	arguments := splitCmdline([]byte("/usr/bin/ze\x00plugin\x00container\x00"))
	if !holdsRun(arguments, []string{"plugin", "container"}) {
		t.Errorf("holdsRun(%q) missed plugin container", arguments)
	}
	if holdsRun(arguments, []string{"plugin", "web"}) {
		t.Errorf("holdsRun(%q) matched plugin web", arguments)
	}
	if holdsRun([]string{"plugin", "x", "container"}, []string{"plugin", "container"}) {
		t.Error("holdsRun matched words that are not consecutive")
	}
	if holdsRun(arguments, nil) {
		t.Error("holdsRun matched no words")
	}
	if splitCmdline(nil) != nil {
		t.Error("splitCmdline of an empty cmdline answered arguments")
	}
	if !declaring([]byte("PATH=/bin\x00ZE_PLUGIN_MODE=declare\x00")) {
		t.Error("ZE_PLUGIN_MODE=declare is not declaring")
	}
	if !declaring([]byte("ze.plugin.mode=declare\x00")) {
		t.Error("ze.plugin.mode=declare is not declaring")
	}
	if declaring([]byte("ZE_PLUGIN_MODE=run\x00HOME=/root\x00")) {
		t.Error("ZE_PLUGIN_MODE=run is declaring")
	}
	if got := processState("123 (ze (plugin)) S 1 2 3"); got != "S" {
		t.Errorf("processState answered %q, want S", got)
	}
}

// TestResolverChecks proves each resolver mode holds and fails where the
// Python helper it replaced held and failed.
//
// VALIDATES: exact needs both files equal to the servers; prefix needs equal
// files, the servers first and no loopback; has needs the server named.
// PREVENTS: a leaked loopback or host resolver passing an explicit list.
func TestResolverChecks(t *testing.T) {
	explicit := []string{"nameserver 203.0.113.10", "nameserver 203.0.113.11"}
	inherited := []string{"nameserver 192.0.2.53", "nameserver 198.51.100.53", "nameserver 8.8.8.8"}
	for _, tc := range []struct {
		name          string
		mode          string
		servers       []string
		host, content []string
		want          bool
	}{
		{"exact holds", resolverExact, []string{"203.0.113.10", "203.0.113.11"}, explicit, explicit, true},
		{"exact refuses an extra line", resolverExact, []string{"203.0.113.10"}, explicit, explicit, false},
		{"exact refuses a host file that differs", resolverExact, []string{"203.0.113.10", "203.0.113.11"}, inherited, explicit, false},
		{"prefix holds", resolverPrefix, []string{"192.0.2.53", "198.51.100.53"}, inherited, inherited, true},
		{"prefix refuses a loopback", resolverPrefix, []string{"192.0.2.53"}, append(slices.Clone(inherited), "nameserver 127.0.0.1"), append(slices.Clone(inherited), "nameserver 127.0.0.1"), false},
		{"prefix refuses another order", resolverPrefix, []string{"198.51.100.53", "192.0.2.53"}, inherited, inherited, false},
		{"prefix refuses files that differ", resolverPrefix, []string{"192.0.2.53"}, explicit, inherited, false},
		{"has holds", resolverHas, []string{"10.88.0.1"}, nil, []string{"nameserver 10.88.0.1"}, true},
		{"has refuses another server", resolverHas, []string{"10.88.0.1"}, nil, []string{"nameserver 10.88.0.2"}, false},
	} {
		checks, err := resolverChecks(tc.mode, tc.servers, tc.host, tc.content)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		held := !slices.ContainsFunc(checks, func(judged check) bool { return !judged.ok })
		if held != tc.want {
			t.Errorf("%s: held %v, want %v (%+v)", tc.name, held, tc.want, checks)
		}
	}
	if _, err := resolverChecks("some", nil, nil, nil); err == nil {
		t.Error("an unknown mode was accepted")
	}
}

// TestBridgeCounterAndAgreement proves the bridge-filter mode reads the
// counter of the same-bridge rule and judges it against the kernel setting.
//
// VALIDATES: the counter is read from an nft ruleset listing; a setting of 1 needs
// packets, 0 or absent needs none.
// PREVENTS: a listing with no such rule passing, or an unknown setting
// passing.
func TestBridgeCounterAndAgreement(t *testing.T) {
	listing := "table inet ze_same {\n\tchain forward {\n\t\tiifname \"zcn-lan\" oifname \"zcn-lan\" counter packets 6 bytes 360 accept\n\t}\n}\n"
	packets, found := bridgeCounter(listing, "zcn-lan")
	if !found || packets != 6 {
		t.Fatalf("bridgeCounter answered %d, %v, want 6, true", packets, found)
	}
	if _, found := bridgeCounter(listing, "zcn-wan"); found {
		t.Error("bridgeCounter found a rule for another bridge")
	}
	for _, tc := range []struct {
		setting string
		packets uint64
		want    bool
	}{
		{"1", 6, true}, {"1", 0, false}, {"0", 0, true}, {"0", 6, false}, {"absent", 0, true}, {"absent", 1, false}, {"2", 0, false},
	} {
		if got := bridgeAgrees(tc.setting, tc.packets); got != tc.want {
			t.Errorf("bridgeAgrees(%q, %d) = %v, want %v", tc.setting, tc.packets, got, tc.want)
		}
	}
}

// TestDNSQueryAndAnswers proves the resolve mode's query is a well-formed A
// query and its answer reader finds the A records and refuses a malformed or
// foreign answer.
//
// VALIDATES: the header, the labels and the question; A records of class IN
// are read through a compressed name; a foreign id, a query and a cut answer
// are errors.
// PREVENTS: a stale answer to an earlier query counting, or a panic on a
// truncated answer.
func TestDNSQueryAndAnswers(t *testing.T) {
	query, err := dnsQuery(0x1201, "v4only.example.test")
	if err != nil {
		t.Fatal(err)
	}
	wantQuestion := "\x06v4only\x07example\x04test\x00\x00\x01\x00\x01"
	if string(query[dnsHeaderOctets:]) != wantQuestion || binary.BigEndian.Uint16(query) != 0x1201 {
		t.Fatalf("dnsQuery answered % x", query)
	}
	if _, err := dnsQuery(1, "a..b"); err == nil {
		t.Error("a name with an empty label was accepted")
	}
	answer := slices.Clone(query)
	binary.BigEndian.PutUint16(answer[2:], 0x8180)
	binary.BigEndian.PutUint16(answer[6:], 1)
	answer = append(answer, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 198, 51, 100, 10)
	rcode, addresses, err := dnsAnswers(answer, 0x1201)
	if err != nil || rcode != 0 || !slices.Equal(addresses, []netip.Addr{netip.MustParseAddr("198.51.100.10")}) {
		t.Fatalf("dnsAnswers answered %d %v %v", rcode, addresses, err)
	}
	if _, _, err := dnsAnswers(answer, 0x1200); err == nil {
		t.Error("an answer to another query was accepted")
	}
	if _, _, err := dnsAnswers(query, 0x1201); err == nil {
		t.Error("a query was accepted as an answer")
	}
	for cut := range answer {
		if _, _, err := dnsAnswers(answer[:cut], 0x1201); err == nil {
			t.Errorf("an answer cut at %d octets was accepted", cut)
		}
	}
}

// TestImageListingJudges proves the image modes read the listing in both of
// its shapes and judge the generations and the deletion as the Python helpers
// they replaced did.
//
// VALIDATES: decodeImageRows reads a list and an images object;
// findImageDigests needs one row of each image; judgeGenerations needs the
// states and the user; judgeDeleteAll needs the unused image deleted and the
// held images kept for a reason naming the container and the generation.
// PREVENTS: a held image deleted, or a refusal without its reason, passing.
func TestImageListingJudges(t *testing.T) {
	list := []byte(`[{"reference":"docker.io/library/hello:latest","digest":"sha256:aa","state":"present"},` +
		`{"reference":"docker.io/library/probe:latest","digest":"sha256:bb","state":"present","used-by":["probe"]},` +
		`{"reference":"docker.io/library/probe:latest","digest":"sha256:cc","state":"previous","used-by":["probe"]}]`)
	rows, err := decodeImageRows(list)
	if err != nil || len(rows) != 3 {
		t.Fatalf("decodeImageRows(list) answered %d rows, %v", len(rows), err)
	}
	wrapped, err := decodeImageRows([]byte(`{"images":` + string(list) + `}`))
	if err != nil || len(wrapped) != 3 {
		t.Fatalf("decodeImageRows(object) answered %d rows, %v", len(wrapped), err)
	}
	digests, err := findImageDigests(rows, "docker.io/library/hello:latest", "docker.io/library/probe:latest")
	if err != nil || digests != (imageDigests{unused: "sha256:aa", current: "sha256:bb", previous: "sha256:cc"}) {
		t.Fatalf("findImageDigests answered %+v, %v", digests, err)
	}
	if _, err := findImageDigests(rows[:2], "docker.io/library/hello:latest", "docker.io/library/probe:latest"); err == nil {
		t.Error("findImageDigests accepted a listing with no previous image")
	}
	if err := judgeGenerations(rows, "probe", "sha256:bb", "sha256:cc"); err != nil {
		t.Errorf("judgeGenerations refused the listing: %v", err)
	}
	if err := judgeGenerations(rows, "probe", "sha256:cc", "sha256:bb"); err == nil {
		t.Error("judgeGenerations accepted swapped generations")
	}
	var answer deleteAllAnswer
	answer.Deleted = append(answer.Deleted, struct {
		Digest string `json:"digest"`
	}{"sha256:aa"})
	answer.Kept = append(answer.Kept, struct {
		Digest string `json:"digest"`
		Reason string `json:"reason"`
	}{"sha256:bb", "current image of probe"}, struct {
		Digest string `json:"digest"`
		Reason string `json:"reason"`
	}{"sha256:cc", "previous image of probe"})
	if err := judgeDeleteAll(answer, "probe", digests); err != nil {
		t.Errorf("judgeDeleteAll refused the answer: %v", err)
	}
	answer.Kept[1].Reason = "held"
	if err := judgeDeleteAll(answer, "probe", digests); err == nil {
		t.Error("judgeDeleteAll accepted a kept image with no reason naming it")
	}
	answer.Deleted = answer.Deleted[:0]
	if err := judgeDeleteAll(answer, "probe", digests); err == nil {
		t.Error("judgeDeleteAll accepted an answer that kept the unused image")
	}
}

// TestLayerJudges proves the layer modes find the second layer and the
// cleared marker on disk as the Python helpers they replaced did.
//
// VALIDATES: secondLayer needs two layers and the new one's report;
// layersCleared refuses a layer still holding the marker.
// PREVENTS: an update that reused the old layer, or a clear that kept a
// write, passing.
func TestLayerJudges(t *testing.T) {
	data := t.TempDir()
	first := filepath.Join(data, storeLayersFolder, "probe", layerDigestPrefix+strings.Repeat("a", layerDigestHexLength))
	second := filepath.Join(data, storeLayersFolder, "probe", layerDigestPrefix+strings.Repeat("b", layerDigestHexLength))
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(filepath.Join(dir, "upper"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := secondLayer(data, "probe", first); err == nil {
		t.Error("secondLayer accepted a new layer with no report")
	}
	if err := os.WriteFile(filepath.Join(second, "upper", "report"), []byte("pid=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := secondLayer(data, "probe", first)
	if err != nil || got != second {
		t.Errorf("secondLayer answered %q, %v, want %q", got, err, second)
	}
	if layerDigest(first) != "sha256:"+strings.Repeat("a", layerDigestHexLength) {
		t.Errorf("layerDigest answered %q", layerDigest(first))
	}
	if _, err := layersCleared(data, "probe", "gen1-marker"); err != nil {
		t.Errorf("layersCleared refused layers with no marker: %v", err)
	}
	if err := os.WriteFile(filepath.Join(first, "upper", "gen1-marker"), []byte("gen1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := layersCleared(data, "probe", "gen1-marker"); err == nil {
		t.Error("layersCleared accepted a layer that kept the marker")
	}
}

// TestExtraModesTable proves every mode of the table can be named and its
// bounds hold.
//
// VALIDATES: each mode has a usage line, a run and a minimum no larger than
// its maximum.
// PREVENTS: a mode whose argument check refuses every call.
func TestExtraModesTable(t *testing.T) {
	for name, mode := range extraModes {
		if mode.usage == "" || mode.run == nil {
			t.Errorf("mode %s has no usage or no run", name)
		}
		if mode.argsMax != argsUnbounded && mode.argsMax < mode.argsMin {
			t.Errorf("mode %s takes at least %d and at most %d arguments", name, mode.argsMin, mode.argsMax)
		}
	}
	if !strings.Contains(extraUsage(), " | inside ") {
		t.Errorf("extraUsage misses the inside mode: %s", extraUsage())
	}
}
