// Design: docs/architecture/config/yang-config-design.md -- a use of a grouping can refine its nodes
// Related: loader_extract.go -- CompleteServerEndpoint, which reads the refined defaults
// Related: listener.go -- parseListenerEntry, which completes an entry for the conflict check

package config

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestServerEntryTakesTheRefinedDefaults parses a config whose server entries
// omit the port, the address, or both, and reads each service's extraction.
//
// VALIDATES: an omitted leaf takes the default the service's module refines, a
// written one is kept, and an empty list yields the default endpoint. The
// address each service binds brackets an IPv6 host.
// PREVENTS: a listener on an ephemeral port, or on an address the schema does
// not state, and a REST or gRPC server that cannot bind an IPv6 address.
func TestServerEntryTakesTheRefinedDefaults(t *testing.T) {
	schema := listenerTestSchema(t)
	listen := func(endpoints []ServerEndpoint) []string {
		var got []string
		for _, endpoint := range endpoints {
			got = append(got, endpoint.Listen())
		}
		return got
	}
	apiListen := func(endpoints []APIListenConfig) []string {
		var got []string
		for _, endpoint := range endpoints {
			got = append(got, endpoint.Listen())
		}
		return got
	}
	for _, tc := range []struct {
		name, open, shut string
		extract          func(*Tree) []string
		host, port       string
	}{
		{"web", "web {", "}", func(tree *Tree) []string {
			cfg, ok := ExtractWebConfig(tree)
			require.True(t, ok)
			return listen(cfg.Servers)
		}, "0.0.0.0", "3443"},
		// bind-remote keeps the written address: MCP forces loopback without it.
		{"mcp", "mcp { bind-remote true;", "}", func(tree *Tree) []string {
			cfg, ok := ExtractMCPConfig(tree)
			require.True(t, ok)
			return listen(cfg.Servers)
		}, "127.0.0.1", "8080"},
		{"gnmi", "gnmi {", "}", func(tree *Tree) []string {
			cfg, ok := ExtractGNMIConfig(tree)
			require.True(t, ok)
			return listen(cfg.Servers)
		}, "0.0.0.0", "9339"},
		{"rest", "api-server { rest {", "} }", func(tree *Tree) []string {
			cfg, ok := ExtractAPIConfig(tree)
			require.True(t, ok)
			return apiListen(cfg.REST)
		}, "127.0.0.1", "8081"},
		{"grpc", "api-server { grpc {", "} }", func(tree *Tree) []string {
			cfg, ok := ExtractAPIConfig(tree)
			require.True(t, ok)
			return apiListen(cfg.GRPC)
		}, "127.0.0.1", "50051"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, shape := range []struct{ servers, want string }{
				{"", tc.host + ":" + tc.port},
				{"server one { ip 192.0.2.1; }", "192.0.2.1:" + tc.port},
				{"server one { port 4000; }", tc.host + ":4000"},
				{"server one { ip 192.0.2.1; port 4000; }", "192.0.2.1:4000"},
				{"server one { ip ::1; port 4000; }", "[::1]:4000"},
			} {
				tree, err := NewParser(schema).Parse("environment { " + tc.open + " enabled true; " + shape.servers + " " + tc.shut + " }")
				require.NoError(t, err, shape.servers)
				assert.Equal(t, []string{shape.want}, tc.extract(tree), "servers: %q", shape.servers)
			}
		})
	}
}

// TestConflictCheckReadsTheEndpointTheDaemonBinds parses a config whose entries
// omit a leaf and judges it as `ze config validate` does.
//
// VALIDATES: an omitted leaf takes the service's own default in the conflict
// check, a written one is kept, and no endpoint is counted twice for doctor.
// PREVENTS: a refusal of two listeners that can both bind, because an omitted
// address was read as 0.0.0.0, and a commit that fails at the bind, because an
// entry with no port was not checked at all.
func TestConflictCheckReadsTheEndpointTheDaemonBinds(t *testing.T) {
	schema := listenerTestSchema(t)
	for _, tc := range []struct {
		name, config string
		want         []string // the endpoints, as "service ip port"
		conflict     string   // "" when both can bind
	}{
		{
			"omitted address on another address",
			"api-server { rest { enabled true; server a { port 8081; } } } web { enabled true; server b { ip 192.0.2.1; port 8081; } }",
			[]string{"api-server-rest a 127.0.0.1 8081", "web b 192.0.2.1 8081"}, "",
		},
		{
			"omitted address on the same address",
			"api-server { rest { enabled true; server a { port 8081; } } } web { enabled true; server b { ip 127.0.0.1; port 8081; } }",
			[]string{"api-server-rest a 127.0.0.1 8081", "web b 127.0.0.1 8081"}, "api-server-rest a (tcp 127.0.0.1:8081) and web b (tcp 127.0.0.1:8081)",
		},
		{
			"omitted port on the default port",
			"ssh { enabled true; server a { ip 192.0.2.1; } } web { enabled true; server b { ip 192.0.2.1; port 2222; } }",
			[]string{"ssh a 192.0.2.1 2222", "web b 192.0.2.1 2222"}, "ssh a (tcp 192.0.2.1:2222) and web b (tcp 192.0.2.1:2222)",
		},
		{
			"omitted port on another port",
			"ssh { enabled true; server a { ip 192.0.2.1; } } web { enabled true; server b { ip 192.0.2.1; port 2223; } }",
			[]string{"ssh a 192.0.2.1 2222", "web b 192.0.2.1 2223"}, "",
		},
		{
			"two bare entries of one service",
			"mcp { enabled true; server a { } server b { } }",
			[]string{"mcp a 127.0.0.1 8080", "mcp b 127.0.0.1 8080"}, "mcp a (tcp 127.0.0.1:8080) and mcp b (tcp 127.0.0.1:8080)",
		},
		{
			"a disabled service",
			"mcp { enabled false; server a { } server b { } }",
			nil, "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := NewParser(schema).Parse("environment { " + tc.config + " }")
			require.NoError(t, err)
			read := func(endpoints []ListenerEndpoint) []string {
				var got []string
				for _, ep := range endpoints {
					got = append(got, ep.Service+" "+ep.IP.String()+" "+endpointPortLabel(ep))
				}
				return got
			}
			endpoints := CollectListeners(tree, schema)
			assert.ElementsMatch(t, tc.want, read(endpoints))
			assert.ElementsMatch(t, tc.want, read(CollectListenersWithDefaults(tree, schema)), "doctor probes each endpoint once")

			err = ValidateListenerConflicts(endpoints)
			if tc.conflict == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tc.conflict)
		})
	}
}

// TestServerEntryInventsNoEndpoint completes entries of services that default
// one endpoint leaf or none, as the LAN resolver and the bus hub do.
//
// VALIDATES: an entry whose address nothing states answers no endpoint, unless
// it writes the port, which is read as every IPv4 address.
// PREVENTS: a conflict or a probe on an endpoint the daemon refuses to bind.
func TestServerEntryInventsNoEndpoint(t *testing.T) {
	portOnly := ListenerService{Name: "resolver", DefaultPort: "53"}
	none := ListenerService{Name: "hub"}
	for _, tc := range []struct {
		name     string
		svc      ListenerService
		ip, port string
		want     string
	}{
		{"port default and a bare entry", portOnly, "", "", ""},
		{"port default and an address", portOnly, "192.0.2.1", "", "192.0.2.1 53"},
		{"port default and a written port", portOnly, "", "5353", "0.0.0.0 5353"},
		{"no default and a bare entry", none, "", "", ""},
		{"no default and an address", none, "192.0.2.1", "", ""},
		{"no default and a port", none, "", "1790", "0.0.0.0 1790"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := NewTree()
			entry.Set("ip", tc.ip)
			entry.Set("port", tc.port)
			ep := parseListenerEntry(tc.svc, ProtocolTCP, "main", entry)
			if tc.want == "" {
				assert.Nil(t, ep)
				return
			}
			require.NotNil(t, ep)
			assert.Equal(t, tc.want, ep.IP.String()+" "+endpointPortLabel(*ep))
		})
	}
}

// TestListenerWithoutDefaultIsReported extracts a parsed list under a path the
// schema does not hold, the state of a ze built without the module that
// declares the defaults.
//
// VALIDATES: the entry and the empty list are left out, and each log line
// carries the doctor code and the fix beside the cause.
// PREVENTS: a listener that is missing with nothing to look up or to do.
func TestListenerWithoutDefaultIsReported(t *testing.T) {
	for _, tc := range []struct{ name, servers, problem string }{
		{"entry", "server one { ip 192.0.2.1; }", "listener entry has no usable endpoint"},
		{"empty list", "", "service has no default endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logged strings.Builder
			previous := loaderLogger
			loaderLogger = func() *slog.Logger { return slog.New(slog.NewTextHandler(&logged, nil)) }
			t.Cleanup(func() { loaderLogger = previous })

			tree, err := NewParser(listenerTestSchema(t)).Parse("environment { web { enabled true; " + tc.servers + " } }")
			require.NoError(t, err)
			web := tree.GetContainer("environment").GetContainer("web")

			assert.Empty(t, extractServerList(web, "environment/absent/server"))
			assert.Contains(t, logged.String(), tc.problem)
			assert.Contains(t, logged.String(), "code=doctor-service-not-started")
			assert.Contains(t, logged.String(), "YANG default missing: environment/absent/server/")
			assert.Contains(t, logged.String(), `fix="write both ip and port on a server entry of this list`)
		})
	}
}

// TestLookingGlassEntryKeepsItsOwnTLS reads three entries of which the middle
// one alone turns TLS off.
//
// VALIDATES: each endpoint carries the tls leaf of its own entry.
// PREVENTS: an entry completed from the schema shifting its neighbor's choice.
func TestLookingGlassEntryKeepsItsOwnTLS(t *testing.T) {
	assert.Equal(t, "0.0.0.0:8443", LGDefaultListen)
	tree, err := NewParser(listenerTestSchema(t)).Parse(`environment { looking-glass { enabled true;
		server a { ip 192.0.2.1; }
		server b { ip 192.0.2.2; port 8080; tls false; }
		server c { }
	} }`)
	require.NoError(t, err)
	servers := extractLGServerList(tree.GetContainer("environment").GetContainer("looking-glass"))
	require.Len(t, servers, 3)
	assert.Equal(t, "192.0.2.1:8443", servers[0].Listen())
	assert.Equal(t, LGServerTLSInherited, servers[0].TLS)
	assert.Equal(t, "192.0.2.2:8080", servers[1].Listen())
	assert.Equal(t, LGServerTLSOff, servers[1].TLS)
	assert.Equal(t, LGDefaultListen, servers[2].Listen())
	assert.Equal(t, LGServerTLSInherited, servers[2].TLS)
}
