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

	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestShowOSPFv3RouteWired: spec-ospfv3-views-every-address-family wiring.
// VALIDATES: `show ospf ipv6 route` has a daemon proxy and a plugin command
// declaration of the same name, so the daemon forwards it to the plugin.
// METHOD: read the builtin RPC registry and commandDecls.
func TestShowOSPFv3RouteWired(t *testing.T) {
	m := registeredOSPFProxies(t)
	if got := m["ze-ospf:show-ospfv3-route"]; got != cmdShowIPv6Route {
		t.Fatalf("ze-ospf:show-ospfv3-route proxies %q, want %q", got, cmdShowIPv6Route)
	}
	if !slices.ContainsFunc(commandDecls(), func(decl sdk.CommandDecl) bool { return decl.Name == cmdShowIPv6Route }) {
		t.Fatalf("commandDecls does not declare %q, so the plugin never registers it", cmdShowIPv6Route)
	}
}

// TestAddressFamilyArgsForwardOneShape: spec-cli-command-rationalization-families AC-1
// and spec-ospfv3-views-every-address-family -- the contract between the daemon proxy,
// `| limit address-family`, and executeOSPFCommand.
// VALIDATES: (1) absent `| limit address-family` selects every running AF, (2) a valid
// `| limit address-family <af>` narrows to that AF, (3) retired positional path tokens
// (`address-family ipv4-unicast`, bare `ipv4-unicast`, `detail`) are refused at both the
// proxy and engine instead of dropped or forwarded, and (4) unknown
// `| limit address-family bogus` is refused naming all 4 valid AFs while an unconfigured
// AF is refused naming the running AFs and `show ospf ipv6 instance`.
// METHOD: drive parseOSPFV3SimpleLimit, selectV6InstancesForFilter, forwardToOSPF, and
// executeOSPFCommand against twoAFIdleSet (ipv6-unicast at 0, ipv4-unicast at 64).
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

	t.Run("retired positional path tokens refused", func(t *testing.T) {
		cases := []struct {
			name      string
			tokens    []string
			wantParts []string
			wantFix   string
		}{
			{
				name:      "address-family keyword",
				tokens:    []string{keywordAddressFamily, afNameIPv4Unicast},
				wantParts: []string{keywordAddressFamily, "| limit address-family"},
				wantFix:   cmdShowIPv6Neighbor + " | limit address-family " + afNameIPv4Unicast,
			},
			{
				name:      "bare af token",
				tokens:    []string{afNameIPv4Unicast},
				wantParts: []string{afNameIPv4Unicast},
				wantFix:   cmdShowIPv6Neighbor,
			},
			{
				name:      "retired detail token",
				tokens:    []string{"detail"},
				wantParts: []string{"detail", "retired"},
				wantFix:   cmdShowIPv6Neighbor + " | recursive",
			},
			{
				name:      "keyword plus stray detail",
				tokens:    []string{keywordAddressFamily, afNameIPv4Unicast, "detail"},
				wantParts: []string{keywordAddressFamily},
				wantFix:   cmdShowIPv6Neighbor + " | limit address-family " + afNameIPv4Unicast,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				resp, err := forwardToOSPF(&pluginserver.CommandContext{}, cmdShowIPv6Neighbor, tc.tokens)
				if err != nil {
					t.Fatalf("proxy forwardToOSPF(%q) returned Go error: %v", tc.tokens, err)
				}
				if resp == nil || resp.Status != plugin.StatusError {
					t.Fatalf("proxy forwardToOSPF(%q) = %+v, want StatusError", tc.tokens, resp)
				}
				for _, part := range tc.wantParts {
					if !strings.Contains(resp.Error, part) {
						t.Errorf("proxy refusal %q does not contain %q", resp.Error, part)
					}
				}
				if !strings.Contains(resp.Error, tc.wantFix) {
					t.Errorf("proxy refusal %q does not name fix %q", resp.Error, tc.wantFix)
				}

				status, _, execErr := executeOSPFCommand(v4, inst, set, cmdShowIPv6Neighbor, tc.tokens, nil)
				if status != ospfStatusError {
					t.Fatalf("engine status for %q = %q, want %q", tc.tokens, status, ospfStatusError)
				}
				var refusal *opererr.Error
				if !errors.As(execErr, &refusal) {
					t.Fatalf("engine error for %q = %v (%T), want *opererr.Error", tc.tokens, execErr, execErr)
				}
				if refusal.Fix() != tc.wantFix {
					t.Errorf("engine refusal fix = %q, want %q", refusal.Fix(), tc.wantFix)
				}
			})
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
	for _, r := range pluginserver.AllBuiltinRPCs() {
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
