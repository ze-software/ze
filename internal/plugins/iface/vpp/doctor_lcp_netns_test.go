// The network namespace of the LCP TAPs: whether a name is the namespace Ze runs
// in, the configured name that is no finding, and the pairs a running VPP holds
// somewhere else.
package ifacevpp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// setOwnNetnsPath points "the namespace this process runs in" at path for one test.
func setOwnNetnsPath(t *testing.T, path string) {
	t.Helper()
	previous := ownNetnsPath
	ownNetnsPath = path
	t.Cleanup(func() { ownNetnsPath = previous })
}

// netnsFixture makes a namespace directory where own is the namespace this
// process runs in, and others are not. Ze reaches its own namespace by a second
// path, as /proc/thread-self/ns/net is one.
func netnsFixture(t *testing.T, own string, others ...string) {
	t.Helper()
	dir := t.TempDir()
	self := filepath.Join(t.TempDir(), "self")
	if err := os.WriteFile(self, nil, 0o600); err != nil {
		t.Fatalf("write own namespace: %v", err)
	}
	if own != "" {
		if err := os.Link(self, filepath.Join(dir, own)); err != nil {
			t.Fatalf("link own namespace: %v", err)
		}
	}
	for _, name := range others {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatalf("write namespace %q: %v", name, err)
		}
	}
	setLCPNetnsDir(t, dir)
	setOwnNetnsPath(t, self)
}

// TestCompareNetns proves the comparison answers own or other only when it read
// both files.
// VALIDATES: AC-2 -- a namespace is recognized by its file, not by its name.
// PREVENTS: a failure to look read as "another namespace", or as "the same".
func TestCompareNetns(t *testing.T) {
	for _, tc := range []struct {
		name, asked string
		change      func(*testing.T)
		want        netnsRelation
	}{
		{"own", "mine", nil, netnsOwn},
		{"other", "theirs", nil, netnsOther},
		{"absent", "gone", nil, netnsUnknown},
		{"no name", "", nil, netnsUnknown},
		{"path", "../mine", nil, netnsUnknown},
		{"no namespace directory", "mine", func(t *testing.T) { setLCPNetnsDir(t, "") }, netnsUnknown},
		{"no own namespace", "mine", func(t *testing.T) { setOwnNetnsPath(t, "") }, netnsUnknown},
		{"own unreadable", "mine", func(t *testing.T) { setOwnNetnsPath(t, filepath.Join(t.TempDir(), "gone")) }, netnsUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			netnsFixture(t, "mine", "theirs")
			if tc.change != nil {
				tc.change(t)
			}
			got, err := compareNetns(tc.asked)
			if got != tc.want {
				t.Fatalf("compareNetns(%q) = %d (%v), want %d", tc.asked, got, err, tc.want)
			}
			if (err != nil) != (tc.want == netnsUnknown) {
				t.Fatalf("compareNetns(%q) error = %v, want one exactly when it cannot tell", tc.asked, err)
			}
		})
	}
}

// TestCompareNetnsOnKernelNamespaces proves the comparison on the files the Linux
// kernel serves, through the production path of Ze's own namespace.
// VALIDATES: AC-2 -- device and inode identify a namespace on a real kernel.
// Method: a link to this process's network namespace, and one to its mount
// namespace, which is another file of the same file system.
func TestCompareNetnsOnKernelNamespaces(t *testing.T) {
	if runtime.GOOS != goosLinux {
		t.Skip("needs /proc/self/ns of a Linux kernel")
	}
	dir := t.TempDir()
	for name, target := range map[string]string{"mine": "/proc/self/ns/net", "theirs": "/proc/self/ns/mnt"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatalf("link %s: %v", target, err)
		}
	}
	setLCPNetnsDir(t, dir)
	if got, err := compareNetns("mine"); got != netnsOwn {
		t.Errorf("own namespace = %d (%v), want netnsOwn", got, err)
	}
	if got, err := compareNetns("theirs"); got != netnsOther {
		t.Errorf("another namespace = %d (%v), want netnsOther", got, err)
	}
}

// TestDoctorLCPNetnsOwnNamespaceSilent verifies that a name is no finding when it
// is the namespace Ze runs in, and keeps its findings in every other case.
// VALIDATES: AC-2 -- the remedy "run ze in that namespace" ends the warning.
// PREVENTS: an operator who followed the advice being warned again, and a
// comparison that could not be made silencing a real one.
func TestDoctorLCPNetnsOwnNamespaceSilent(t *testing.T) {
	for _, name := range []string{"dataplane", "host", "root"} {
		check := func() []diagnostic.Diagnostic {
			return checkVPPLCPNetns(diagnostic.DoctorCheckContext{Tree: vppLCPTree(true, name, true)})
		}
		t.Run(name+"/own", func(t *testing.T) {
			netnsFixture(t, name)
			if diags := check(); len(diags) != 0 {
				t.Fatalf("expected 0 diagnostics for ze's own namespace, got %+v", diags)
			}
		})
		t.Run(name+"/other", func(t *testing.T) {
			netnsFixture(t, "", name)
			if diags := check(); len(diags) != 1 {
				t.Fatalf("expected 1 diagnostic for another namespace, got %+v", diags)
			}
		})
		t.Run(name+"/own unreadable", func(t *testing.T) {
			netnsFixture(t, name)
			setOwnNetnsPath(t, filepath.Join(t.TempDir(), "gone"))
			if diags := check(); len(diags) != 1 {
				t.Fatalf("expected 1 diagnostic when ze cannot compare, got %+v", diags)
			}
		})
	}
}

// withObservedPairs runs the observed check against a VPP that answers messages.
func withObservedPairs(t *testing.T, messages ...api.Message) []diagnostic.Diagnostic {
	t.Helper()
	openLCPDump(t, messages...)
	backend := newLCPBackend(&progChannel{})
	previous := activeVPPBackend
	activeVPPBackend = func() (*vppBackendImpl, bool) { return backend, true }
	t.Cleanup(func() { activeVPPBackend = previous })
	return checkVPPLCPNetnsObserved(diagnostic.DoctorCheckContext{})
}

func observedPair(index interface_types.InterfaceIndex, tap, netns string) *lcp.LcpItfPairDetails {
	return &lcp.LcpItfPairDetails{PhySwIfIndex: index, HostSwIfIndex: index + 100, VifIndex: 42, HostIfName: tap, Netns: netns}
}

func observedEnd() *lcp.LcpItfPairGetReply { return &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)} }

// TestDoctorLCPNetnsObserved verifies the one warning about the pairs a running
// VPP holds outside Ze's namespace when Ze asked for none.
// VALIDATES: AC-4 -- the warning names each TAP and its namespace, or says that
// Ze cannot tell.
// PREVENTS: BGP that cannot bind on a TAP with no finding, because the empty
// leaf is taken as proof that VPP used its own namespace.
func TestDoctorLCPNetnsObserved(t *testing.T) {
	for _, tc := range []struct {
		name     string
		messages []api.Message
		says     []string // empty: no finding
		silent   []string
	}{
		{name: "no pair", messages: []api.Message{observedEnd()}},
		{name: "own namespace", messages: []api.Message{observedPair(1, "tap1", "mine"), observedEnd()}},
		{name: "no namespace named", messages: []api.Message{observedPair(1, "tap1", ""), observedEnd()}},
		{
			name: "other namespaces, one finding",
			messages: []api.Message{
				observedPair(1, "tap1", "theirs"), observedPair(2, "tap2", "mine"), observedPair(3, "tap3", "foreign"), observedEnd(),
			},
			says:   []string{`"tap1" in "theirs"`, `"tap3" in "foreign"`, "vpp.lcp.netns is empty", "startup-cli-file"},
			silent: []string{"tap2", "cannot tell"},
		},
		{
			name:     "a namespace ze cannot see",
			messages: []api.Message{observedPair(1, "tap1", "gone"), observedEnd()},
			says:     []string{"cannot tell", `"tap1" in "gone"`},
			silent:   []string{"ze does not run in"},
		},
		{
			name:     "a reported path",
			messages: []api.Message{observedPair(1, "tap1", "../mine"), observedEnd()},
			says:     []string{"cannot tell", `"tap1" in "../mine"`},
		},
		{
			name:     "pairs ze cannot read",
			messages: []api.Message{&lcp.LcpItfPairGetReply{Retval: int32(api.INVALID_VALUE)}},
			says:     []string{"cannot tell", "could not read them from VPP"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			netnsFixture(t, "mine", "theirs", "foreign")
			withLCPSettings(t, vppcomp.LCPSettings{Enabled: true})
			diags := withObservedPairs(t, tc.messages...)
			if len(tc.says) == 0 {
				if len(diags) != 0 {
					t.Fatalf("expected no finding, got %+v", diags)
				}
				return
			}
			if len(diags) != 1 {
				t.Fatalf("expected 1 finding, got %d: %+v", len(diags), diags)
			}
			found := lcpNetnsDiagWith(t, diags, tc.says[0])
			for _, want := range tc.says {
				if !strings.Contains(found.Message, want) {
					t.Errorf("message lacks %q: %s", want, found.Message)
				}
			}
			for _, unwanted := range tc.silent {
				if strings.Contains(found.Message, unwanted) {
					t.Errorf("message holds %q: %s", unwanted, found.Message)
				}
			}
		})
	}
}

// TestDoctorLCPNetnsObservedNeedsAnEmptySetting verifies that the check says
// nothing about a namespace the operator chose, or about pairs Ze does not use.
// VALIDATES: AC-4 -- the finding is about an EMPTY setting.
// PREVENTS: one explicit name drawing two findings, this one and checkVPPLCPNetns's.
func TestDoctorLCPNetnsObservedNeedsAnEmptySetting(t *testing.T) {
	for name, settings := range map[string]vppcomp.LCPSettings{
		"explicit name": {Enabled: true, Netns: "theirs"},
		"lcp disabled":  {},
	} {
		t.Run(name, func(t *testing.T) {
			netnsFixture(t, "mine", "theirs")
			withLCPSettings(t, settings)
			if diags := withObservedPairs(t, observedPair(1, "tap1", "theirs"), observedEnd()); len(diags) != 0 {
				t.Fatalf("expected no finding, got %+v", diags)
			}
		})
	}
}

// TestDoctorLCPNetnsObservedRegistered verifies that the running daemon runs the
// check: a pair exists only in its VPP.
// VALIDATES: AC-4 -- `show doctor` carries the finding.
func TestDoctorLCPNetnsObservedRegistered(t *testing.T) {
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime) {
		if check.Name == "vpp-lcp-netns-observed" {
			return
		}
	}
	t.Fatal("vpp-lcp-netns-observed is not registered in the runtime phase")
}

// TestActiveVPPBackendTracksLiveLifecycle verifies that the package-local live
// backend pointer follows openLiveVPPBackend and Close without calling
// iface.GetBackend across the plugin boundary.
// VALIDATES: runtime doctor checks see the active VPP backend while open and
// stop seeing it once retired, without clobbering a replacement backend.
// PREVENTS: stale doctor pointers after Close or a race where closing an older
// backend clears its replacement.
func TestActiveVPPBackendTracksLiveLifecycle(t *testing.T) {
	saved := liveBackend.Swap(nil)
	t.Cleanup(func() { liveBackend.Store(saved) })

	if got, active := activeVPPBackend(); active || got != nil {
		t.Fatalf("activeVPPBackend before open = (%v, %v), want (nil, false)", got, active)
	}

	firstRaw, err := openLiveVPPBackend()
	if err != nil {
		t.Fatalf("openLiveVPPBackend first: %v", err)
	}
	first, ok := firstRaw.(*vppBackendImpl)
	if !ok {
		t.Fatalf("openLiveVPPBackend made %T, want *vppBackendImpl", firstRaw)
	}
	if got, active := activeVPPBackend(); !active || got != first {
		t.Fatalf("activeVPPBackend after first open = (%p, %v), want (%p, true)", got, active, first)
	}

	secondRaw, err := openLiveVPPBackend()
	if err != nil {
		t.Fatalf("openLiveVPPBackend second: %v", err)
	}
	second, ok := secondRaw.(*vppBackendImpl)
	if !ok {
		t.Fatalf("openLiveVPPBackend second made %T, want *vppBackendImpl", secondRaw)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first.Close: %v", err)
	}
	if got, active := activeVPPBackend(); !active || got != second {
		t.Fatalf("activeVPPBackend after closing superseded first = (%p, %v), want (%p, true)", got, active, second)
	}
	if err := second.Close(); err != nil {
		t.Fatalf("second.Close: %v", err)
	}
	if got, active := activeVPPBackend(); active || got != nil {
		t.Fatalf("activeVPPBackend after closing second = (%p, %v), want (nil, false)", got, active)
	}
}
