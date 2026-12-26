// VALIDATES: spec-ospf-ext-14 AC-1/AC-2/AC-26, A-4, R-9 -- the new IPv4 (ze-ospf:show-*) and
// IPv6 (ze-ospf:show-ospfv3-*) deep-introspection proxies and the two inject proxies are
// registered and reachable; the v6 wire methods and command nouns do not collide with the
// v4 ones.
// PREVENTS: a command that registers no proxy (unreachable), or a v6 method that clobbers a
// v4 one in the shared internal/plugins/ospf package.
package ospf

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestShowOSPFRIBProviderWired: spec-show-rib-7-ospf wiring.
// VALIDATES: the hidden command `show rib ospf` is forwarded to has a daemon proxy
// and a plugin command declaration of the same name, so the daemon forwards it to
// the plugin.
// METHOD: read the builtin RPC registry and commandDecls.
func TestShowOSPFRIBProviderWired(t *testing.T) {
	m := registeredOSPFProxies(t)
	if got := m["ze-ospf:show-rib"]; got != cmdShowRIBProvider {
		t.Fatalf("ze-ospf:show-rib proxies %q, want %q", got, cmdShowRIBProvider)
	}
	if !slices.ContainsFunc(commandDecls(), func(decl sdk.CommandDecl) bool { return decl.Name == cmdShowRIBProvider }) {
		t.Fatalf("commandDecls does not declare %q, so the plugin never registers it", cmdShowRIBProvider)
	}
}

// TestAddressFamilyArgsForwardOneShape: spec-cli-command-rationalization-families AC-1
// and spec-ospfv3-views-every-address-family -- the contract between the daemon proxy,
// `| limit address-family`, and executeOSPFCommand.
// VALIDATES: (1) absent `| limit address-family` selects every running AF, (2) a valid
// `| limit address-family <af>` narrows to that AF, (3) the dispatcher runs a bare
// `ipv4-unicast` as its pipe form and refuses any other word (`address-family ipv4-unicast`,
// `detail`) with the leftover-word refusal, whose fix is the `| limit address-family` usage,
// and (4) unknown `| limit address-family bogus` is refused naming
// all 4 valid AFs while an unconfigured AF is refused naming the running AFs and
// `show ospf ipv6 instance`.
// METHOD: drive parseOSPFV3SimpleLimit, selectV6InstancesForFilter, command.CanonicalLine
// over the registered declarations, and executeOSPFCommand against twoAFIdleSet
// (ipv6-unicast at 0, ipv4-unicast at 64).
func TestAddressFamilyArgsForwardOneShape(t *testing.T) {
	v4 := newEngine(transport.New(&fakeBackend{}))
	inst := newInstanceManager(v4, func(uint8) *engine {
		return newEngine(transport.New(&fakeBackend{}))
	}, nil)
	set := twoAFIdleSet(t)

	t.Run("absent limit selects all running AFs", func(t *testing.T) {
		filter, err := parseOSPFV3SimpleLimit(cmdShowIPv6Neighbor, nil)
		if err != nil {
			t.Fatalf("parseOSPFV3SimpleLimit(nil): %v", err)
		}
		if filter.addressFamily != "" {
			t.Fatalf("absent pipe addressFamily = %q, want empty", filter.addressFamily)
		}
		instances, err := selectV6InstancesForFilter(set, cmdShowIPv6Neighbor, filter.addressFamily)
		if err != nil {
			t.Fatalf("selectV6InstancesForFilter: %v", err)
		}
		if len(instances) != 2 {
			t.Fatalf("selected %d instances, want 2", len(instances))
		}
		if instances[0].af != afIPv6Unicast || instances[0].instanceID != 0 {
			t.Fatalf("first instance = (%s, %d), want (ipv6-unicast, 0)", instances[0].af, instances[0].instanceID)
		}
		if instances[1].af != afIPv4Unicast || instances[1].instanceID != 64 {
			t.Fatalf("second instance = (%s, %d), want (ipv4-unicast, 64)", instances[1].af, instances[1].instanceID)
		}
	})

	t.Run("valid limit narrows to one AF", func(t *testing.T) {
		pipes := []sdk.PipeOperation{{Name: ospfPipeLimit, Args: []string{keywordAddressFamily, afNameIPv4Unicast}}}
		filter, err := parseOSPFV3SimpleLimit(cmdShowIPv6Neighbor, pipes)
		if err != nil {
			t.Fatalf("parseOSPFV3SimpleLimit(%+v): %v", pipes, err)
		}
		instances, err := selectV6InstancesForFilter(set, cmdShowIPv6Neighbor, filter.addressFamily)
		if err != nil {
			t.Fatalf("selectV6InstancesForFilter: %v", err)
		}
		if len(instances) != 1 || instances[0].af != afIPv4Unicast || instances[0].instanceID != 64 {
			t.Fatalf("narrowed instances = %+v, want single (ipv4-unicast, 64)", instances)
		}
	})

	// `show ospf ipv6 neighbor` declares `address-family` its default selector,
	// so the dispatcher judges every word typed after it (AC-9, AC-11): a lone
	// address family runs as its pipe form, and any other line gets the
	// leftover-word refusal, whose fix is the `| limit address-family` usage
	// with the kind's example, never read by the proxy or the engine.
	t.Run("dispatcher runs a lone address family as its pipe and refuses other words", func(t *testing.T) {
		registerOSPFPipesForStage4Test(t)
		refused := []struct {
			name    string
			line    string
			wantFix string
		}{
			{"address-family keyword", cmdShowIPv6Neighbor + " address-family ipv4-unicast", cmdShowIPv6Neighbor + " | limit address-family " + afNameIPv6Unicast},
			{"detail token", cmdShowIPv6Neighbor + " detail", cmdShowIPv6Neighbor + " | limit address-family " + afNameIPv6Unicast},
			{"keyword plus detail", cmdShowIPv6Neighbor + " address-family ipv4-unicast detail", cmdShowIPv6Neighbor + " | limit address-family " + afNameIPv6Unicast},
			{"unknown af word", cmdShowIPv6Neighbor + " bogus", cmdShowIPv6Neighbor + " | limit address-family " + afNameIPv6Unicast},
		}
		for _, tc := range refused {
			_, err := command.CanonicalLine(tc.line)
			var refusal *opererr.Error
			if !errors.As(err, &refusal) {
				t.Errorf("%s: CanonicalLine(%q) = %v, want an operator refusal", tc.name, tc.line, err)
				continue
			}
			if refusal.Fix() != tc.wantFix {
				t.Errorf("%s: CanonicalLine(%q) fix = %q, want %q", tc.name, tc.line, refusal.Fix(), tc.wantFix)
			}
		}
		got, err := command.CanonicalLine(cmdShowIPv6Neighbor + " " + afNameIPv4Unicast)
		if err != nil {
			t.Fatalf("bare af token refused: %v", err)
		}
		if want := cmdShowIPv6Neighbor + " | limit address-family " + afNameIPv4Unicast; got != want {
			t.Errorf("bare af token = %q, want %q", got, want)
		}
		_, err = command.CanonicalLine(cmdShowIPv6Neighbor + " | limit address-family bogus")
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Fatalf("| limit address-family bogus = %v, want an operator refusal", err)
		}
		for _, validAF := range []string{afNameIPv6Unicast, afNameIPv6Multicast, afNameIPv4Unicast, afNameIPv4Multicast} {
			if !strings.Contains(refusal.Why(), validAF) {
				t.Errorf("| limit address-family bogus why %q does not name %q", refusal.Why(), validAF)
			}
		}
	})

	t.Run("unknown limit address-family names all four valid AFs", func(t *testing.T) {
		pipes := []sdk.PipeOperation{{Name: ospfPipeLimit, Args: []string{keywordAddressFamily, "bogus"}}}
		status, _, err := executeOSPFCommand(v4, inst, set, cmdShowIPv6Neighbor, nil, pipes)
		if status != ospfStatusError {
			t.Fatalf("status = %q, want %q", status, ospfStatusError)
		}
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Fatalf("error = %v (%T), want *opererr.Error", err, err)
		}
		for _, validAF := range []string{afNameIPv6Unicast, afNameIPv6Multicast, afNameIPv4Unicast, afNameIPv4Multicast} {
			if !strings.Contains(refusal.Error(), validAF) {
				t.Errorf("unknown-AF refusal %q does not name %q", refusal.Error(), validAF)
			}
		}
		if refusal.Fix() != cmdShowIPv6Instance {
			t.Errorf("unknown-AF refusal fix = %q, want %q", refusal.Fix(), cmdShowIPv6Instance)
		}
	})

	t.Run("unconfigured AF names running AFs and show ospf ipv6 instance", func(t *testing.T) {
		pipes := []sdk.PipeOperation{{Name: ospfPipeLimit, Args: []string{keywordAddressFamily, afNameIPv4Multicast}}}
		status, _, err := executeOSPFCommand(v4, inst, set, cmdShowIPv6Neighbor, nil, pipes)
		if status != ospfStatusError {
			t.Fatalf("status = %q, want %q", status, ospfStatusError)
		}
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Fatalf("error = %v (%T), want *opererr.Error", err, err)
		}
		for _, part := range []string{afNameIPv4Multicast, afNameIPv6Unicast + ", " + afNameIPv4Unicast, cmdShowIPv6Instance} {
			if !strings.Contains(refusal.Error(), part) {
				t.Errorf("unconfigured-AF refusal %q does not name %q", refusal.Error(), part)
			}
		}
		if refusal.Fix() != cmdShowIPv6Instance {
			t.Errorf("unconfigured-AF refusal fix = %q, want %q", refusal.Fix(), cmdShowIPv6Instance)
		}
	})
}

func registeredOSPFProxies(t *testing.T) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		m[r.WireMethod] = r.PluginCommand
	}
	return m
}

func hasOSPFDeclaredPipe(cmd, name, key string) bool {
	for _, p := range pipeDecls() {
		if p.Command != cmd || p.Name != name {
			continue
		}
		if key == "" {
			return true
		}
		if slices.Contains(p.Keys, key) {
			return true
		}
	}
	return false
}

func TestShowOSPFDatabaseDetailWired(t *testing.T) {
	m := registeredOSPFProxies(t)
	if got := m["ze-ospf:show-database"]; got != cmdShowDatabase {
		t.Fatalf("IPv4 database proxy command = %q, want %q", got, cmdShowDatabase)
	}
	if got := m["ze-ospf:show-spf"]; got != cmdShowSPF {
		t.Fatalf("IPv4 spf proxy command = %q, want %q", got, cmdShowSPF)
	}
	if !hasOSPFDeclaredPipe(cmdShowDatabase, ospfPipeLimit, ospfLimitKeyType) {
		t.Fatalf("%q missing | limit type pipe declaration", cmdShowDatabase)
	}
	if !hasOSPFDeclaredPipe(cmdShowDatabase, ospfPipeRecursive, "") {
		t.Fatalf("%q missing | recursive pipe declaration", cmdShowDatabase)
	}
	if !hasOSPFDeclaredPipe(cmdShowSPF, ospfPipeRecursive, "") {
		t.Fatalf("%q missing | recursive pipe declaration", cmdShowSPF)
	}
	for _, retired := range []string{"ze-ospf:show-database-opaque-area-detail", "ze-ospf:show-spf-detail"} {
		if got, present := m[retired]; present {
			t.Fatalf("retired wire method %q is still registered (proxies %q)", retired, got)
		}
	}
}

func TestShowOSPFv3DatabaseDetailWired(t *testing.T) {
	m := registeredOSPFProxies(t)
	if got := m["ze-ospf:show-ospfv3-database"]; got != cmdShowIPv6Database {
		t.Fatalf("IPv6 database proxy command = %q, want %q", got, cmdShowIPv6Database)
	}
	if got := m["ze-ospf:show-ospfv3-instance"]; got != cmdShowIPv6Instance {
		t.Fatalf("IPv6 instance proxy command = %q, want %q", got, cmdShowIPv6Instance)
	}
	if !hasOSPFDeclaredPipe(cmdShowIPv6Database, ospfPipeRecursive, "") {
		t.Fatalf("%q missing | recursive pipe declaration", cmdShowIPv6Database)
	}
	if !hasOSPFDeclaredPipe(cmdShowIPv6Database, ospfPipeLimit, ospfLimitKeyType) {
		t.Fatalf("%q missing | limit type pipe declaration", cmdShowIPv6Database)
	}
	if got, present := m["ze-ospf:show-ospfv3-database-detail"]; present {
		t.Fatalf("retired wire method ze-ospf:show-ospfv3-database-detail is still registered (proxies %q)", got)
	}
}

func TestDebugInjectWired(t *testing.T) {
	m := registeredOSPFProxies(t)
	if got := m["ze-ospf:debug-inject"]; got != "debug ip ospf inject opaque" {
		t.Fatalf("IPv4 inject proxy command = %q", got)
	}
	if got := m["ze-ospf:debug-ospfv3-inject"]; got != "debug ipv6 ospf inject lsa" {
		t.Fatalf("IPv6 inject proxy command = %q", got)
	}
}

func TestV3CommandsDistinctFromV4(t *testing.T) {
	m := registeredOSPFProxies(t)
	v4Commands := map[string]string{} // PluginCommand -> wire method
	var v6Methods []string
	for wm, cmd := range m {
		switch {
		case strings.HasPrefix(wm, "ze-ospf:show-ospfv3-"):
			v6Methods = append(v6Methods, wm)
			if !strings.HasPrefix(cmd, "show ospf ipv6") {
				t.Errorf("v6 method %q fronts a non-ipv6 command %q", wm, cmd)
			}
		case strings.HasPrefix(wm, "ze-ospf:show-"):
			v4Commands[cmd] = wm
		}
	}
	if len(v6Methods) == 0 {
		t.Fatalf("no ze-ospf:show-ospfv3-* methods registered")
	}
	// No v6 command noun may equal a v4 command noun.
	for wm, cmd := range m {
		if strings.HasPrefix(wm, "ze-show:ospfv3-") {
			if other, clash := v4Commands[cmd]; clash {
				t.Errorf("v6 command %q (%s) collides with v4 method %s", cmd, wm, other)
			}
		}
	}
}
