package network

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestResolverPrecedence validates AC-17: an instance's configured name-server
// values win over the router's list; without them, system name-server entries
// precede non-loopback /etc/resolv.conf entries with loopback stripped and
// duplicates removed. An empty resolved list still writes a file and records
// the instance in emptyResolvers; ended removes the file even without links;
// invalid instance names are refused; and stale files are swept once.
func TestResolverPrecedence(t *testing.T) {
	prevDir, prevHost := resolvBaseDir, hostResolvPath
	resolvBaseDir = t.TempDir()
	hostResolvPath = filepath.Join(t.TempDir(), "resolv.conf")
	t.Cleanup(func() {
		resolvBaseDir = prevDir
		hostResolvPath = prevHost
	})

	hostContent := "" +
		"# comment line\n" +
		"; another comment\n" +
		"search example.net\n" +
		"nameserver 127.0.0.53\n" +
		"nameserver ::1\n" +
		"nameserver 198.51.100.1\n" +
		"nameserver 203.0.113.1\n" +
		"nameserver 198.51.100.1\n"
	if err := os.WriteFile(hostResolvPath, []byte(hostContent), 0o644); err != nil {
		t.Fatalf("write host resolv.conf: %v", err)
	}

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

	// Without instance name-server, system entries come first, then host
	// entries, loopback stripped, deduplicated.
	inheritedMounts, err := m.contribute("inherited")
	if err != nil {
		t.Fatalf("contribute inherited: %v", err)
	}
	inheritedBytes, err := os.ReadFile(inheritedMounts[0].HostPath)
	if err != nil {
		t.Fatalf("read inherited resolv.conf: %v", err)
	}
	wantInherited := "nameserver 192.0.2.1\nnameserver 198.51.100.1\nnameserver 203.0.113.1\n"
	if string(inheritedBytes) != wantInherited {
		t.Fatalf("inherited resolv.conf = %q, want %q", string(inheritedBytes), wantInherited)
	}

	// Empty resolved list writes a comment header and records emptyResolvers.
	if err := os.Remove(hostResolvPath); err != nil {
		t.Fatalf("remove host resolv.conf: %v", err)
	}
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
