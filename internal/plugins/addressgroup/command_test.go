// Design: docs/architecture/address-group-owner.md -- unit tests for CLI commands, declared answer shapes, YANG alignment, and DNS schedule boundaries
// Related: command.go -- show/update/clear policy address-group handlers
// Related: register_shapes.go -- in-core answer shape declarations
// Related: schedule.go -- unified refresh schedule and DNS TTL boundaries

package addressgroup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	addressgroupyang "github.com/ze-software/ze/internal/plugins/addressgroup/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testCmdDNSGroup  = "cdn"
	testCmdURLGroup  = "drop"
	testCmdDNSNameA  = "a.invalid"
	testCmdDNSNameB  = "b.invalid"
	testCmdURLPrefix = "192.0.2.0/24"
)

func startCommandTestOwner(
	t *testing.T,
	st *memStateStore,
	cfg ownerConfig,
	resolveFn resolveFunc,
	now time.Time,
) *owner {
	t.Helper()
	o := newOwner(st, &memNoticeSink{store: st}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.enqueueConfig(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	t.Cleanup(func() {
		cancel()
		o.stop()
	})
	// Barrier so initial loadStored + publishView has completed.
	if ans := o.request(context.Background(), ownerRequest{
		run: func(_ context.Context) commandAnswer { return commandAnswer{} },
	}); ans.err != nil {
		t.Fatalf("worker startup sync failed: %v", ans.err)
	}
	return o
}

// TestShowAddressGroupRowsPipeAndErrors proves `show policy address-group`
// returns all configured sourced groups, separates missing vs empty DNS
// families, filters via `| limit name <group>`, refuses unknown names listing
// configured sourced groups, refuses invalid pipes, and refuses before startup
// view publication.
//
// VALIDATES: AC-24 show output, missing-vs-empty DNS family reporting, limit
// pipe narrowing, and unknown-group refusal.
// PREVENTS: silent empty results on typos, unvalidated pipe operations, or
// conflating unqueried DNS families with empty NOERROR answers.
func TestShowAddressGroupRowsPipeAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)

	// Before publishView runs, show must refuse with errNotLoaded.
	unstarted := newOwner(newMemStateStore(), nil, nil, nil, nil)
	if status, _, err := unstarted.handleCommand(cmdShowAddressGroup, nil, nil); err == nil || status != statusError {
		t.Fatalf("show before publishView = (%q, %v), want error", status, err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(testCmdURLPrefix + "\n"))
	}))
	defer srv.Close()

	st := newMemStateStore()
	cfg := ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups: []groupConfig{
			{
				Name:     testCmdDNSGroup,
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testCmdDNSNameA}},
				DNSNames: []string{testCmdDNSNameA},
				TTLFloor: 60,
			},
			{
				Name:          testCmdURLGroup,
				Source:        policygroup.SourceIdentity{Kind: sourceKindURL, URL: srv.URL},
				URL:           srv.URL,
				SourceAddress: network.SourceAddressAuto(),
			},
		},
	}

	// Pause both groups first so worker doesn't auto-resolve before we observe "missing".
	o := newOwner(st, &memNoticeSink{store: st}, func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		if qtype == mdns.TypeA {
			return []string{"192.0.2.1"}, 300, dns.StatusSuccess.String(), nil
		}
		return nil, 300, dns.StatusSuccess.String(), nil
	}, nil, nil)
	o.clock = func() time.Time { return now }
	o.sched.pauseGroup(testCmdDNSGroup)
	o.sched.pauseGroup(testCmdURLGroup)
	o.enqueueConfig(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()
	if ans := o.request(context.Background(), ownerRequest{
		run: func(_ context.Context) commandAnswer { return commandAnswer{} },
	}); ans.err != nil {
		t.Fatalf("sync worker: %v", ans.err)
	}

	// Before any DNS lookup, both families report status "missing".
	status, data, err := o.handleCommand(cmdShowAddressGroup, nil, nil)
	if err != nil || status != statusDone {
		t.Fatalf("show all = (%q, %v), want done nil", status, err)
	}
	ans, ok := data.(showAnswer)
	if !ok {
		t.Fatalf("show all data = %T, want showAnswer", data)
	}
	if len(ans.Groups) != 2 {
		t.Fatalf("show all returned %d groups, want 2", len(ans.Groups))
	}
	if ans.Groups[0].Name != testCmdDNSGroup || ans.Groups[1].Name != testCmdURLGroup {
		t.Fatalf("group order = [%s, %s], want [%s, %s]", ans.Groups[0].Name, ans.Groups[1].Name, testCmdDNSGroup, testCmdURLGroup)
	}
	famsBefore := ans.Groups[0].Members.Names[0].Families
	if len(famsBefore) != 2 || famsBefore[0].Status != "missing" || famsBefore[1].Status != "missing" {
		t.Fatalf("families before update = %+v, want both missing", famsBefore)
	}

	// Update cdn -> IPv4 has 192.0.2.1 and IPv6 is empty NOERROR (distinct from "missing").
	if status, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{testCmdDNSGroup}, nil); err != nil || status != statusDone {
		t.Fatalf("update cdn = (%q, %v), want done nil", status, err)
	}
	// Update drop -> URL group has 192.0.2.0/24.
	if status, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{testCmdURLGroup}, nil); err != nil || status != statusDone {
		t.Fatalf("update drop = (%q, %v), want done nil", status, err)
	}

	// Filter to cdn via `| limit name cdn`.
	status, data, err = o.handleCommand(cmdShowAddressGroup, nil, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, testCmdDNSGroup}},
	})
	if err != nil || status != statusDone {
		t.Fatalf("show | limit name cdn = (%q, %v)", status, err)
	}
	filtered, ok := data.(showAnswer)
	if !ok {
		t.Fatalf("show | limit name cdn data = %T, want showAnswer", data)
	}
	if len(filtered.Groups) != 1 || filtered.Groups[0].Name != testCmdDNSGroup {
		t.Fatalf("filtered groups = %+v, want only %s", filtered.Groups, testCmdDNSGroup)
	}
	cdnRow := filtered.Groups[0]
	if cdnRow.MembersIPv4 != 1 || cdnRow.MembersIPv6 != 0 {
		t.Errorf("cdn counts = (v4=%d, v6=%d), want (1, 0)", cdnRow.MembersIPv4, cdnRow.MembersIPv6)
	}
	famsAfter := cdnRow.Members.Names[0].Families
	if famsAfter[0].Status != dns.StatusSuccess.String() || !slices.Equal(famsAfter[0].Addresses, []string{"192.0.2.1"}) {
		t.Errorf("cdn v4 family = %+v, want NOERROR [192.0.2.1]", famsAfter[0])
	}
	if famsAfter[1].Status != dns.StatusSuccess.String() || len(famsAfter[1].Addresses) != 0 {
		t.Errorf("cdn v6 family = %+v, want empty NOERROR", famsAfter[1])
	}

	// Unknown group name in `| limit name typo` refuses listing all configured sourced groups.
	status, _, err = o.handleCommand(cmdShowAddressGroup, nil, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "typo"}},
	})
	if err == nil || status != statusError {
		t.Fatalf("show unknown group = (%q, %v), want error", status, err)
	}
	if !strings.Contains(err.Error(), "typo") || !strings.Contains(err.Error(), testCmdDNSGroup+", "+testCmdURLGroup) {
		t.Errorf("unknown group error = %q, want typo and configured groups listed", err.Error())
	}

	// Invalid pipe operations are refused.
	invalidPipes := []struct {
		name string
		pipe []sdk.PipeOperation
	}{
		{name: "unsupported-op", pipe: []sdk.PipeOperation{{Name: "sort", Args: []string{"name"}}}},
		{name: "missing-value", pipe: []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName}}}},
		{name: "unknown-key", pipe: []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"source", "dns"}}}},
		{name: "multiple-limits", pipe: []sdk.PipeOperation{
			{Name: pipeOpLimit, Args: []string{leafName, testCmdDNSGroup}},
			{Name: pipeOpLimit, Args: []string{leafName, testCmdURLGroup}},
		}},
	}
	for _, tc := range invalidPipes {
		t.Run(tc.name, func(t *testing.T) {
			stRes, _, pipeErr := o.handleCommand(cmdShowAddressGroup, nil, tc.pipe)
			if pipeErr == nil || stRes != statusError {
				t.Errorf("pipe %s = (%q, %v), want error", tc.name, stRes, pipeErr)
			}
		})
	}
}

// TestUpdateAddressGroupRequiresNameResolvesAndReports proves update requires a
// non-empty name, refuses unknown names listing configured sourced groups,
// resolves DNS and fetches URL groups reporting counts, and preserves answered
// names when a sibling DNS name fails.
//
// VALIDATES: update policy address-group argument guards, DNS/URL refresh
// reporting, and partial DNS refresh preservation.
// PREVENTS: missing-name acting on all groups or partial failures hiding
// resolved sibling names.
func TestUpdateAddressGroupRequiresNameResolvesAndReports(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 30, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("192.0.2.0/24\n2001:db8::/48\n"))
	}))
	defer srv.Close()

	st := newMemStateStore()
	cfg := ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups: []groupConfig{
			{
				Name:     testCmdDNSGroup,
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testCmdDNSNameA}},
				DNSNames: []string{testCmdDNSNameA},
				TTLFloor: 60,
			},
			{
				Name:     "partial",
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testCmdDNSNameA, testCmdDNSNameB}},
				DNSNames: []string{testCmdDNSNameA, testCmdDNSNameB},
				TTLFloor: 60,
			},
			{
				Name:          testCmdURLGroup,
				Source:        policygroup.SourceIdentity{Kind: sourceKindURL, URL: srv.URL},
				URL:           srv.URL,
				SourceAddress: network.SourceAddressAuto(),
			},
		},
	}

	failErr := errors.New("upstream SERVFAIL")
	resolveFn := func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == testCmdDNSNameB {
			return nil, 0, "", failErr
		}
		if qtype == mdns.TypeA {
			return []string{"192.0.2.10"}, 300, dns.StatusSuccess.String(), nil
		}
		return []string{"2001:db8::10"}, 300, dns.StatusSuccess.String(), nil
	}
	o := startCommandTestOwner(t, st, cfg, resolveFn, now)

	// Missing or empty name is refused.
	for _, args := range [][]string{nil, {""}} {
		status, _, err := o.handleCommand(cmdUpdateAddressGroup, args, nil)
		if err == nil || status != statusError {
			t.Errorf("update args=%v = (%q, %v), want error", args, status, err)
		}
	}

	// Unknown group lists configured sourced groups.
	status, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{"nosuch"}, nil)
	if err == nil || status != statusError {
		t.Fatalf("update nosuch = (%q, %v), want error", status, err)
	}
	if !strings.Contains(err.Error(), "nosuch") || !strings.Contains(err.Error(), testCmdDNSGroup) || !strings.Contains(err.Error(), testCmdURLGroup) {
		t.Errorf("update unknown error = %q, want nosuch and configured groups", err.Error())
	}

	// Valid DNS group resolves both families and reports counts.
	status, data, err := o.handleCommand(cmdUpdateAddressGroup, []string{testCmdDNSGroup}, nil)
	if err != nil || status != statusDone {
		t.Fatalf("update cdn = (%q, %v), want done nil", status, err)
	}
	out, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("update cdn data = %T, want map[string]any", data)
	}
	if out["group"] != testCmdDNSGroup || out["source"] != sourceKindDNS || out["members-ipv4"] != 1 || out["members-ipv6"] != 1 {
		t.Errorf("update cdn data = %+v, want group=cdn source=dns members-ipv4=1 members-ipv6=1", out)
	}

	// Valid URL group fetches list and reports counts.
	status, data, err = o.handleCommand(cmdUpdateAddressGroup, []string{testCmdURLGroup}, nil)
	if err != nil || status != statusDone {
		t.Fatalf("update drop = (%q, %v), want done nil", status, err)
	}
	out, ok = data.(map[string]any)
	if !ok {
		t.Fatalf("update drop data = %T, want map[string]any", data)
	}
	if out["group"] != testCmdURLGroup || out["source"] != sourceKindURL || out["members-ipv4"] != 1 || out["members-ipv6"] != 1 {
		t.Errorf("update drop data = %+v, want group=drop source=url members-ipv4=1 members-ipv6=1", out)
	}

	// Partial DNS refresh returns error while still recording the succeeding name.
	status, _, err = o.handleCommand(cmdUpdateAddressGroup, []string{"partial"}, nil)
	if !errors.Is(err, failErr) || status != statusError {
		t.Fatalf("update partial = (%q, %v), want error %v", status, err, failErr)
	}
	gotA, seen := o.dns.get(dnsNameKey{group: "partial", name: testCmdDNSNameA, family: familyV4})
	if !seen || !slices.Equal(gotA.Addresses, []string{"192.0.2.10"}) {
		t.Errorf("partial refresh lost succeeding sibling answer: seen=%v entry=%+v", seen, gotA)
	}
}

// TestClearAddressGroupRequiresNameAndHandlesUnknownAndPopulated proves clear
// requires a non-empty name, refuses unknown or static-only groups listing
// configured sourced groups, purges populated DNS answers from both memory and
// store across restarts, and pauses polling on an unpopulated sourced group via
// a durable clear tombstone.
//
// VALIDATES: clear policy address-group argument guards, durable purge across
// restart, and tombstone creation.
// PREVENTS: clearing without a name, silent acceptance of unknown groups, or
// cleared DNS answers returning on restart.
func TestClearAddressGroupRequiresNameAndHandlesUnknownAndPopulated(t *testing.T) {
	now := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)
	st := newMemStateStore()
	cfg := ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
		groups: []groupConfig{
			{
				Name:     testCmdDNSGroup,
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testCmdDNSNameA}},
				DNSNames: []string{testCmdDNSNameA},
				TTLFloor: 60,
			},
			{
				Name:          testCmdURLGroup,
				Source:        policygroup.SourceIdentity{Kind: sourceKindURL, URL: "https://lists.example.net/drop.txt"},
				URL:           "https://lists.example.net/drop.txt",
				SourceAddress: network.SourceAddressAuto(),
			},
		},
	}

	o := newOwner(st, &memNoticeSink{store: st}, func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		if qtype == mdns.TypeA {
			return []string{"192.0.2.7"}, 300, dns.StatusSuccess.String(), nil
		}
		return nil, 300, dns.StatusSuccess.String(), nil
	}, nil, nil)
	o.clock = func() time.Time { return now }
	// Keep drop paused initially so it stays unpopulated for the tombstone test.
	o.sched.pauseGroup(testCmdURLGroup)
	o.enqueueConfig(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)
	defer func() {
		cancel()
		o.stop()
	}()
	if ans := o.request(context.Background(), ownerRequest{
		run: func(_ context.Context) commandAnswer { return commandAnswer{} },
	}); ans.err != nil {
		t.Fatalf("sync worker: %v", ans.err)
	}

	// Missing or empty name is refused.
	for _, args := range [][]string{nil, {""}} {
		status, _, err := o.handleCommand(cmdClearAddressGroup, args, nil)
		if err == nil || status != statusError {
			t.Errorf("clear args=%v = (%q, %v), want error", args, status, err)
		}
	}

	// Unknown / static-only group is refused listing configured sourced groups.
	status, _, err := o.handleCommand(cmdClearAddressGroup, []string{"static-only"}, nil)
	if err == nil || status != statusError {
		t.Fatalf("clear static-only = (%q, %v), want error", status, err)
	}
	if !strings.Contains(err.Error(), "static-only") || !strings.Contains(err.Error(), testCmdDNSGroup+", "+testCmdURLGroup) {
		t.Errorf("clear unknown error = %q, want static-only and configured groups", err.Error())
	}

	// Populate cdn, then clear it and prove purge reaches store across reopen.
	if status, _, err := o.handleCommand(cmdUpdateAddressGroup, []string{testCmdDNSGroup}, nil); err != nil || status != statusDone {
		t.Fatalf("update cdn = (%q, %v)", status, err)
	}
	if status, _, err := o.handleCommand(cmdClearAddressGroup, []string{testCmdDNSGroup}, nil); err != nil || status != statusDone {
		t.Fatalf("clear cdn = (%q, %v)", status, err)
	}
	reopened := newDNSStore(st)
	reopened.open(context.Background(), cfg.groups)
	if _, seen := reopened.get(dnsNameKey{group: testCmdDNSGroup, name: testCmdDNSNameA, family: familyV4}); seen {
		t.Fatal("cleared DNS answer survived store reopen")
	}
	if !o.sched.isPaused(testCmdDNSGroup) {
		t.Error("expected clear to pause polling for cdn")
	}

	// Clearing an unpopulated configured sourced group writes a durable tombstone
	// and keeps polling paused until an explicit update.
	status, data, err := o.handleCommand(cmdClearAddressGroup, []string{testCmdURLGroup}, nil)
	if err != nil || status != statusDone {
		t.Fatalf("clear unpopulated drop = (%q, %v), want done nil", status, err)
	}
	m, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("clear unpopulated drop data = %T, want map[string]any", data)
	}
	if m["storage"] != "cleared" {
		t.Errorf("clear unpopulated storage outcome = %v, want cleared", m["storage"])
	}
	ptr, err := policygroup.ReadPointerRaw(context.Background(), st, testCmdURLGroup)
	if err != nil || !ptr.Removed {
		t.Errorf("unpopulated clear tombstone = (%+v, %v), want Removed=true", ptr, err)
	}
}

// TestUnknownCommandRefused proves handleCommand fails closed on unrecognized
// command paths.
//
// VALIDATES: fail-closed command dispatch.
// PREVENTS: mistyped command names answering "done".
func TestUnknownCommandRefused(t *testing.T) {
	o := newOwner(newMemStateStore(), nil, nil, nil, nil)
	status, data, err := o.handleCommand("show policy something-else", nil, nil)
	if err == nil || status != statusError || data != nil {
		t.Fatalf("unknown command = (%q, %v, %v), want (error, nil, non-nil err)", status, data, err)
	}
}

// TestCommandShapesDeclaredInCoreAndNameSelector proves register_shapes.go
// registers the show answer shape, column order, and address fields in core
// registries from init(), survives Stage 1 restatement and withdrawal, and
// declares `name` as the default selector typed by address-group-name.
//
// VALIDATES: in-core answer shape registration and Stage 1 command/pipe
// selector declarations.
// PREVENTS: pipe operators lacking answer shape before Stage 1 or untyped
// `| limit name` declarations.
func TestCommandShapesDeclaredInCoreAndNameSelector(t *testing.T) {
	commandtest.RequireDeclaredShapesInCore(t, commandDecls())

	cmds, pipes := commandDecls(), pipeDecls()
	if err := rpc.ValidateCommandDeclarations(cmds, pipes); err != nil {
		t.Fatalf("ValidateCommandDeclarations failed: %v", err)
	}
	var selector string
	for _, c := range cmds {
		if c.Name == cmdShowAddressGroup {
			selector = c.DefaultSelector
		}
	}
	if selector != leafName {
		t.Errorf("show DefaultSelector = %q, want %q", selector, leafName)
	}
	if len(pipes) != 1 || !slices.Equal(pipes[0].KeyValues, []rpc.KeyValueDecl{{Key: leafName, Kind: valueKindAddressGroup}}) {
		t.Errorf("pipes = %+v, want 1 pipe with KeyValues [{name address-group-name}]", pipes)
	}

	// ValueKind check rejects malformed group names and accepts valid syntax.
	if _, verdict, _ := checkAddressGroupName("bad name!"); verdict != command.ValueMalformed {
		t.Errorf("checkAddressGroupName malformed verdict = %v, want ValueMalformed", verdict)
	}
	if got, verdict, _ := checkAddressGroupName("valid-group_1"); verdict != command.ValueAccepted || got != "valid-group_1" {
		t.Errorf("checkAddressGroupName valid = (%q, %v), want (valid-group_1, ValueAccepted)", got, verdict)
	}
}

// TestCommandNamesMatchCompiledYANGTree walks the compiled ze-address-group-cmd
// YANG module tree and proves every declared command path, wire method, and
// mandatory leaf matches the constants registered in register_cmd.go.
//
// VALIDATES: alignment between compiled YANG command tree and Go command strings.
// PREVENTS: YANG command paths or wire methods drifting from register_cmd.go.
func TestCommandNamesMatchCompiledYANGTree(t *testing.T) {
	type yangCmd struct {
		wireMethod    string
		mandatoryName bool
	}
	found := make(map[string]yangCmd)

	var walk func(prefix []string, nodes []*model.Node)
	walk = func(prefix []string, nodes []*model.Node) {
		for _, n := range nodes {
			path := append(slices.Clone(prefix), n.Name)
			for _, ext := range n.Extensions {
				if ext.Name.Local != "command" {
					continue
				}
				var hasMandatoryName bool
				for _, child := range n.Children {
					if child.IsLeaf() && child.Name == leafName && child.Mandatory == model.True {
						hasMandatoryName = true
					}
				}
				found[strings.Join(path, " ")] = yangCmd{
					wireMethod:    ext.Argument,
					mandatoryName: hasMandatoryName,
				}
			}
			walk(path, n.Children)
		}
	}
	walk(nil, addressgroupyang.ZeAddressGroupCmd.Nodes)

	want := map[string]yangCmd{
		cmdShowAddressGroup:   {wireMethod: "ze-addressgroup:show", mandatoryName: false},
		cmdUpdateAddressGroup: {wireMethod: "ze-addressgroup:update", mandatoryName: true},
		cmdClearAddressGroup:  {wireMethod: "ze-addressgroup:clear", mandatoryName: true},
	}
	if len(found) != len(want) {
		t.Fatalf("compiled YANG commands = %+v, want %+v", found, want)
	}
	for cmd, wantMeta := range want {
		gotMeta, ok := found[cmd]
		if !ok {
			t.Errorf("command %q missing from compiled ze-address-group-cmd.yang", cmd)
			continue
		}
		if gotMeta != wantMeta {
			t.Errorf("command %q YANG metadata = %+v, want %+v", cmd, gotMeta, wantMeta)
		}
	}
}

// TestDNSScheduleBoundaryBehaviors proves all DNS TTL schedule boundaries moved
// from the retired firewall-domain plugin: clamping below floor, TTL=0 waiting
// the floor (never spinning), floor=0 fallback to defaultTTLFloor, 24h ceiling,
// independent IPv4/IPv6 clocks and qtypes, empty-vs-zero nextDue, deterministic
// tie-breaking, reset preserving existing due times and dropping removed names,
// and stored expiry adoption with 24h cap and legacy-without-expiry fallback.
//
// VALIDATES: AC-10 DNS schedule boundary parity with retired domain schedule.
// PREVENTS: TTL=0 spin loops, coupled v4/v6 timers, flaky tie-breaking, reload
// query bursts, or stale/unbounded stored expiries.
func TestDNSScheduleBoundaryBehaviors(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)

	// 1. Clamping below floor and exact boundaries around floor.
	for _, tc := range []struct {
		name  string
		ttl   uint32
		floor uint32
		want  time.Duration
	}{
		{name: "below-floor", ttl: 5, floor: 300, want: 300 * time.Second},
		{name: "one-below", ttl: 299, floor: 300, want: 300 * time.Second},
		{name: "at-floor", ttl: 300, floor: 300, want: 300 * time.Second},
		{name: "one-above", ttl: 301, floor: 300, want: 301 * time.Second},
		{name: "above-floor", ttl: 900, floor: 300, want: 900 * time.Second},
		{name: "ttl-zero-waits-floor", ttl: 0, floor: 300, want: 300 * time.Second},
		{name: "ttl-zero-min-floor", ttl: 0, floor: 1, want: time.Second},
		{name: "floor-zero-fallback", ttl: 0, floor: 0, want: time.Duration(defaultTTLFloor) * time.Second},
		{name: "ceiling-86401", ttl: 86401, floor: 60, want: maxDNSRefreshInterval},
		{name: "ceiling-max-uint32", ttl: ^uint32(0), floor: 60, want: maxDNSRefreshInterval},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dnsRefreshInterval(tc.ttl, tc.floor); got != tc.want {
				t.Errorf("dnsRefreshInterval(%d, %d) = %v, want %v", tc.ttl, tc.floor, got, tc.want)
			}
		})
	}

	// 2. TTL=0 arms strictly into the future (never at or before now).
	sched := newSchedule(nil)
	ds := newDNSSchedule(sched)
	v4 := dnsNameKey{group: "g", name: testCmdDNSNameA, family: familyV4}
	v6 := dnsNameKey{group: "g", name: testCmdDNSNameA, family: familyV6}
	ds.arm(v4, 0, 60, now)
	_, due, found := sched.nextDue()
	if !found || !due.After(now) {
		t.Fatalf("TTL=0 nextDue = (%v, %v), want found and strictly after now", due, found)
	}

	// 3. Independent IPv4 and IPv6 clocks and distinct DNS RR types.
	if familyV4.qtype != mdns.TypeA || familyV6.qtype != mdns.TypeAAAA || !familyV4.isV4 || familyV6.isV4 || familyV4.label == familyV6.label {
		t.Fatalf("unexpected DNS family descriptors: v4=%+v v6=%+v", familyV4, familyV6)
	}
	indep := newSchedule(nil)
	indepDNS := newDNSSchedule(indep)
	indepDNS.arm(v4, 60, 60, now)
	indepDNS.arm(v6, 3600, 60, now)

	unit, due, found := indep.nextDue()
	if !found || unit != dnsSchedUnit(v4) || !due.Equal(now.Add(60*time.Second)) {
		t.Fatalf("initial nextDue = (%+v, %v, %v), want v4 at +60s", unit, due, found)
	}
	indepDNS.arm(v4, 120, 60, now)
	unit, due, _ = indep.nextDue()
	if unit != dnsSchedUnit(v4) || !due.Equal(now.Add(120*time.Second)) {
		t.Fatalf("after v4 rearm to 120s: nextDue = (%+v, %v), want v4 at +120s", unit, due)
	}
	indepDNS.arm(v4, 7200, 60, now)
	unit, due, _ = indep.nextDue()
	if unit != dnsSchedUnit(v6) || !due.Equal(now.Add(3600*time.Second)) {
		t.Fatalf("after v4 rearm to 7200s: nextDue = (%+v, %v), want v6 untouched at +3600s", unit, due)
	}

	// 4. Empty schedule reports found=false (separating empty from zero time).
	emptySched := newSchedule(nil)
	if _, _, ok := emptySched.nextDue(); ok {
		t.Fatal("empty schedule reported found=true")
	}
	newDNSSchedule(emptySched).arm(v4, 60, 60, time.Time{})
	if u, _, ok := emptySched.nextDue(); !ok || u != dnsSchedUnit(v4) {
		t.Fatalf("armed at zero base time: (%+v, %v), want v4 found", u, ok)
	}
	emptySched.dropGroup("g")
	if _, _, ok := emptySched.nextDue(); ok {
		t.Fatal("schedule after dropGroup reported found=true")
	}

	// 5. Deterministic tie-breaking across repeated resets.
	tieCfg := ownerConfig{
		groups: []groupConfig{
			{Name: "b", Source: policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{"z.invalid"}}, DNSNames: []string{"z.invalid"}},
			{Name: "a", Source: policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{"y.invalid"}}, DNSNames: []string{"y.invalid"}},
		},
	}
	noExpiry := func(dnsNameKey) (time.Time, bool) { return time.Time{}, false }
	for range 20 {
		s := newSchedule(nil)
		s.reset(tieCfg, nil, noExpiry, now)
		u, _, ok := s.nextDue()
		if !ok || u.group != "a" || u.family.label != familyV4.label {
			t.Fatalf("tie-break nextDue = (%+v, %v), want group=a ipv4", u, ok)
		}
	}

	// 6. reset keeps existing due times and drops removed names.
	reloadSched := newSchedule(nil)
	twoNamesCfg := ownerConfig{
		groups: []groupConfig{
			{
				Name:     "g",
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testCmdDNSNameA, testCmdDNSNameB}},
				DNSNames: []string{testCmdDNSNameA, testCmdDNSNameB},
				TTLFloor: 60,
			},
		},
	}
	reloadSched.reset(twoNamesCfg, nil, noExpiry, now)
	newDNSSchedule(reloadSched).arm(v4, 3600, 60, now)
	oneNameCfg := ownerConfig{
		groups: []groupConfig{
			{
				Name:     "g",
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testCmdDNSNameA}},
				DNSNames: []string{testCmdDNSNameA},
				TTLFloor: 60,
			},
		},
	}
	reloadSched.reset(oneNameCfg, nil, noExpiry, now.Add(time.Minute))
	reloadSched.mu.Lock()
	dueCount := len(reloadSched.due)
	keptV4Due := reloadSched.due[dnsSchedUnit(v4)]
	keptV6Due := reloadSched.due[dnsSchedUnit(v6)]
	_, hasRemovedB := reloadSched.due[dnsSchedUnit(dnsNameKey{group: "g", name: testCmdDNSNameB, family: familyV4})]
	reloadSched.mu.Unlock()
	if dueCount != 2 || hasRemovedB {
		t.Fatalf("after removing b.invalid: count=%d hasRemovedB=%v, want 2 false", dueCount, hasRemovedB)
	}
	if !keptV4Due.Equal(now.Add(3600*time.Second)) || !keptV6Due.Equal(now) {
		t.Errorf("reset moved existing due times: v4=%v v6=%v", keptV4Due, keptV6Due)
	}

	// 7. Stored expiry adoption: unexpired kept, expired/missing due now, >24h capped, legacy-no-expiry due now.
	unexpiredKey := dnsNameKey{group: "g", name: testCmdDNSNameA, family: familyV4}
	expiredKey := dnsNameKey{group: "g", name: testCmdDNSNameA, family: familyV6}
	farFutureKey := dnsNameKey{group: "g", name: testCmdDNSNameB, family: familyV4}
	missingKey := dnsNameKey{group: "g", name: testCmdDNSNameB, family: familyV6}
	storedExpiries := map[dnsNameKey]time.Time{
		unexpiredKey: now.Add(50 * time.Minute),
		expiredKey:   now.Add(-time.Minute),
		farFutureKey: now.Add(48 * time.Hour),
	}
	expSched := newSchedule(nil)
	expSched.reset(twoNamesCfg, nil, func(k dnsNameKey) (time.Time, bool) {
		w, ok := storedExpiries[k]
		return w, ok
	}, now)
	expSched.mu.Lock()
	gotUnexp := expSched.due[dnsSchedUnit(unexpiredKey)]
	gotExp := expSched.due[dnsSchedUnit(expiredKey)]
	gotFar := expSched.due[dnsSchedUnit(farFutureKey)]
	gotMissing := expSched.due[dnsSchedUnit(missingKey)]
	expSched.mu.Unlock()
	if !gotUnexp.Equal(now.Add(50 * time.Minute)) {
		t.Errorf("unexpired due = %v, want +50m", gotUnexp)
	}
	if !gotExp.Equal(now) {
		t.Errorf("expired due = %v, want now", gotExp)
	}
	if !gotFar.Equal(now.Add(maxDNSRefreshInterval)) {
		t.Errorf("far-future stored expiry due = %v, want capped at +24h", gotFar)
	}
	if !gotMissing.Equal(now) {
		t.Errorf("missing due = %v, want now", gotMissing)
	}

	// Legacy DNS record stored without expires-at loads its addresses and is due at once.
	legacyStore := newMemStateStore()
	legacyJSON := `{"addresses":["192.0.2.1"],"resolved-at":"2026-01-01T00:00:00Z","status":"NOERROR"}`
	if err := legacyStore.StatePut(context.Background(), dnsUnitKey(unexpiredKey), []byte(legacyJSON)); err != nil {
		t.Fatalf("seed legacy DNS record: %v", err)
	}
	dnsCache := newDNSStore(legacyStore)
	dnsCache.open(context.Background(), oneNameCfg.groups)
	entry, seen := dnsCache.get(unexpiredKey)
	if !seen || !slices.Equal(entry.Addresses, []string{"192.0.2.1"}) {
		t.Fatalf("legacy record not loaded: seen=%v entry=%+v", seen, entry)
	}
	if _, hasExp := dnsCache.expiry(unexpiredKey); hasExp {
		t.Fatal("legacy record without expires-at must report hasExpiry=false")
	}
	legacySched := newSchedule(nil)
	legacySched.reset(oneNameCfg, nil, dnsCache.expiry, now)
	legacySched.mu.Lock()
	legacyDue := legacySched.due[dnsSchedUnit(unexpiredKey)]
	legacySched.mu.Unlock()
	if !legacyDue.Equal(now) {
		t.Errorf("legacy record due = %v, want now", legacyDue)
	}
}
