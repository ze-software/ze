package network

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func pushRouterSnapshot(t *testing.T, m *manager, seq uint64, servers []netip.Addr, used ...dnssource.Class) {
	t.Helper()
	snap := dnssource.Snapshot{
		Sequence: seq,
		Router: dnssource.ConsumerSelection{
			Path:    "system dns-source",
			Sources: []dnssource.Class{dnssource.ClassConfigured, dnssource.ClassReceived},
			Mode:    "first-usable",
			Used:    used,
			Servers: servers,
		},
	}
	payload, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if err := m.acceptDNSSnapshot(string(payload)); err != nil {
		t.Fatalf("acceptDNSSnapshot: %v", err)
	}
}

// VALIDATES: AC-14, AC-15 -- a container without its own name-server inherits
// the router's selected DNS servers (first configured, then learned) via
// dnssource.Follower with loopback stripped, never reads /etc/resolv.conf, and
// writes an empty resolver file + reports doctor-container-resolver-empty when
// the router has no non-loopback DNS servers.
// PREVENTS: containers inheriting host /etc/resolv.conf servers or failing to
// follow learned router DNS servers.
func TestContainerInheritsRouterServers(t *testing.T) {
	prevDir := resolvBaseDir
	resolvBaseDir = t.TempDir()
	t.Cleanup(func() { resolvBaseDir = prevDir })

	m := newManager()
	m.receive(newFakeEngine())
	cfg, err := parseSections([]sdk.ConfigSection{
		{Root: containerRoot, Data: `{"container":{"instance":{"app":{}}}}`},
	})
	if err != nil {
		t.Fatalf("parseSections: %v", err)
	}
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// 1. Configured router server inherited (loopback stripped, deduplicated).
	pushRouterSnapshot(t, m, 1, []netip.Addr{
		netip.MustParseAddr("127.0.0.53"),
		netip.MustParseAddr("192.0.2.53"),
		netip.MustParseAddr("192.0.2.53"),
		netip.MustParseAddr("::1"),
	}, dnssource.ClassConfigured)

	mounts, err := m.contribute("app")
	if err != nil {
		t.Fatalf("contribute configured: %v", err)
	}
	gotConfigured, err := os.ReadFile(mounts[0].HostPath)
	if err != nil {
		t.Fatalf("read configured resolv.conf: %v", err)
	}
	if string(gotConfigured) != "nameserver 192.0.2.53\n" {
		t.Fatalf("configured resolv.conf = %q, want %q", string(gotConfigured), "nameserver 192.0.2.53\n")
	}
	if findings, err := m.answerResolverEmpty(); err != nil || len(findings) != 0 {
		t.Fatalf("expected no empty-resolver findings with configured server, got %+v err=%v", findings, err)
	}

	// 2. None configured, learned server inherited via dnssource.Follower.
	pushRouterSnapshot(t, m, 2, []netip.Addr{
		netip.MustParseAddr("198.51.100.53"),
		netip.MustParseAddr("2001:db8::53"),
	}, dnssource.ClassReceived)

	mounts, err = m.contribute("app")
	if err != nil {
		t.Fatalf("contribute learned: %v", err)
	}
	gotLearned, err := os.ReadFile(mounts[0].HostPath)
	if err != nil {
		t.Fatalf("read learned resolv.conf: %v", err)
	}
	wantLearned := "nameserver 198.51.100.53\nnameserver 2001:db8::53\n"
	if string(gotLearned) != wantLearned {
		t.Fatalf("learned resolv.conf = %q, want %q", string(gotLearned), wantLearned)
	}

	// 3. No server at all (or loopback-only): empty file + doctor-container-resolver-empty.
	pushRouterSnapshot(t, m, 3, []netip.Addr{netip.MustParseAddr("127.0.0.1")})

	mounts, err = m.contribute("app")
	if err != nil {
		t.Fatalf("contribute empty: %v", err)
	}
	gotEmpty, err := os.ReadFile(mounts[0].HostPath)
	if err != nil {
		t.Fatalf("read empty resolv.conf: %v", err)
	}
	if string(gotEmpty) != emptyResolversHeader {
		t.Fatalf("empty resolv.conf = %q, want %q", string(gotEmpty), emptyResolversHeader)
	}
	if strings.Contains(string(gotEmpty), "nameserver ") {
		t.Fatalf("empty resolv.conf unexpectedly contained a nameserver line: %q", string(gotEmpty))
	}
	findings, err := m.answerResolverEmpty()
	if err != nil {
		t.Fatalf("answerResolverEmpty: %v", err)
	}
	if len(findings) != 1 || findings[0].Code != CodeDoctorContainerResolverEmpty {
		t.Fatalf("empty-resolver findings = %+v, want 1 with code %s", findings, CodeDoctorContainerResolverEmpty)
	}
}

// VALIDATES: an instance's configured name-server values win over the router's
// list; without them, the router's selected servers apply with loopback
// stripped and duplicates removed; an empty resolved list writes a header-only
// file and records emptyResolvers; ended removes the file even without links;
// invalid instance names are refused; and stale files are swept once.
func TestResolverPrecedence(t *testing.T) {
	prevDir := resolvBaseDir
	resolvBaseDir = t.TempDir()
	t.Cleanup(func() { resolvBaseDir = prevDir })

	stale := filepath.Join(resolvBaseDir, "old.conf")
	if err := os.WriteFile(stale, []byte("nameserver 192.0.2.9\n"), 0o644); err != nil {
		t.Fatalf("write stale resolv file: %v", err)
	}

	m := newManager()
	m.sweepPending = true
	m.receive(newFakeEngine())
	cfg, err := parseSections([]sdk.ConfigSection{
		{Root: containerRoot, Data: `{"container":{"instance":{"explicit":{"name-server":["192.0.2.10","127.0.0.1"]},"inherited":{}}}}`},
		{Root: systemRoot, Data: `{"system":{"name-server":{"127.0.0.1":{"source-address":"auto"},"192.0.2.1":{"source-address":"192.0.2.10"},"198.51.100.1":{}},"@name-server":["127.0.0.1","192.0.2.1","198.51.100.1"]}}`},
	})
	if err != nil {
		t.Fatalf("parseSections: %v", err)
	}
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale resolver file was not swept on first apply: %v", err)
	}

	// Instance name-server entries are written as configured.
	explicitMounts, err := m.contribute("explicit")
	if err != nil {
		t.Fatalf("contribute explicit: %v", err)
	}
	explicitBytes, err := os.ReadFile(explicitMounts[0].HostPath)
	if err != nil {
		t.Fatalf("read explicit resolv.conf: %v", err)
	}
	wantExplicit := "nameserver 192.0.2.10\nnameserver 127.0.0.1\n"
	if string(explicitBytes) != wantExplicit {
		t.Fatalf("explicit resolv.conf = %q, want %q", string(explicitBytes), wantExplicit)
	}

	// Without instance name-server, router servers apply with loopback stripped,
	// deduplicated.
	pushRouterSnapshot(t, m, 1, []netip.Addr{
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddr("192.0.2.1"),
		netip.MustParseAddr("198.51.100.1"),
		netip.MustParseAddr("198.51.100.1"),
		netip.MustParseAddr("::1"),
	}, dnssource.ClassConfigured)
	inheritedMounts, err := m.contribute("inherited")
	if err != nil {
		t.Fatalf("contribute inherited: %v", err)
	}
	inheritedBytes, err := os.ReadFile(inheritedMounts[0].HostPath)
	if err != nil {
		t.Fatalf("read inherited resolv.conf: %v", err)
	}
	wantInherited := "nameserver 192.0.2.1\nnameserver 198.51.100.1\n"
	if string(inheritedBytes) != wantInherited {
		t.Fatalf("inherited resolv.conf = %q, want %q", string(inheritedBytes), wantInherited)
	}

	// Empty resolved list writes a comment header and records emptyResolvers.
	pushRouterSnapshot(t, m, 2, []netip.Addr{
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddr("::1"),
	}, dnssource.ClassConfigured)
	emptyCfg, err := parseSections([]sdk.ConfigSection{
		{Root: containerRoot, Data: `{"container":{"instance":{"empty":{}}}}`},
		{Root: systemRoot, Data: `{"system":{"name-server":{"127.0.0.1":{},"::1":{}},"@name-server":["127.0.0.1","::1"]}}`},
	})
	if err != nil {
		t.Fatalf("parse empty resolver config: %v", err)
	}
	if err := m.apply(context.Background(), emptyCfg); err != nil {
		t.Fatalf("apply empty resolver config: %v", err)
	}
	emptyMounts, err := m.contribute("empty")
	if err != nil {
		t.Fatalf("contribute empty: %v", err)
	}
	emptyBytes, err := os.ReadFile(emptyMounts[0].HostPath)
	if err != nil {
		t.Fatalf("read empty resolv.conf: %v", err)
	}
	if string(emptyBytes) != emptyResolversHeader {
		t.Fatalf("empty resolv.conf = %q, want %q", string(emptyBytes), emptyResolversHeader)
	}
	if !m.emptyResolvers["empty"] {
		t.Fatal("empty instance was not recorded in emptyResolvers")
	}

	// Ended removes resolver file and clears emptyResolvers even without links.
	m.ended(context.Background(), "empty")
	if _, err := os.Stat(emptyMounts[0].HostPath); !os.IsNotExist(err) {
		t.Fatalf("empty resolver file still exists after ended: %v", err)
	}
	if m.emptyResolvers["empty"] {
		t.Fatal("empty instance remained in emptyResolvers after ended")
	}

	// Invalid instance names are refused before building a file path.
	for _, bad := range []string{"", "../escape", "a/b", "-bad", "bad-", "UPPER"} {
		if _, err := m.contribute(bad); err == nil {
			t.Errorf("contribute accepted invalid instance name %q", bad)
		}
	}
}

// TestNameServerListOtherReaders proves container network reads system
// name-server list keys in operator-written order whether or not
// source-address is set on each entry.
func TestNameServerListOtherReaders(t *testing.T) {
	cfg, err := parseSections([]sdk.ConfigSection{
		{Root: systemRoot, Data: `{"system":{"name-server":{"198.51.100.2":{},"192.0.2.1":{"source-address":"auto"},"203.0.113.3":{"source-address":"192.0.2.10"}},"@name-server":["198.51.100.2","192.0.2.1","203.0.113.3"]}}`},
	})
	if err != nil {
		t.Fatalf("parseSections: %v", err)
	}
	want := []string{"198.51.100.2", "192.0.2.1", "203.0.113.3"}
	if len(cfg.SystemNameServers) != len(want) {
		t.Fatalf("SystemNameServers = %v, want %v", cfg.SystemNameServers, want)
	}
	for i, w := range want {
		if got := cfg.SystemNameServers[i].String(); got != w {
			t.Fatalf("SystemNameServers[%d] = %q, want %q (all: %v)", i, got, w, cfg.SystemNameServers)
		}
	}
}
