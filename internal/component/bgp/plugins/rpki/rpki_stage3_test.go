// Design: docs/guide/rpki.md — Stage 3 lazy structured-tree verification for show bgp rpki
// Related: rpki.go, rpki_command.go, register.go

package rpki

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	// The BGP subsystem registers the ip-prefix and as-number value kinds the
	// `| limit` keys name, so the dispatcher can judge their values here.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func newStage3TestRPKIPlugin() *rPKIPlugin {
	cache := newROACache()
	_, p1, _ := net.ParseCIDR("192.0.2.0/24")
	_, p2, _ := net.ParseCIDR("198.51.100.0/24")
	_, p3, _ := net.ParseCIDR("2001:db8::/32")
	cache.Add(VRP{Prefix: *p1, MaxLength: 24, ASN: 65001})
	cache.Add(VRP{Prefix: *p1, MaxLength: 25, ASN: 0})
	cache.Add(VRP{Prefix: *p2, MaxLength: 24, ASN: 4294967295})
	cache.Add(VRP{Prefix: *p3, MaxLength: 48, ASN: 65002})

	aspa := newASPACache()
	aspa.Set(65001, []uint32{65002, 65003})
	aspa.Set(0, []uint32{65009})
	aspa.Set(4294967295, []uint32{65010})

	sess := &RTRSession{
		address:         "192.0.2.10",
		port:            3323,
		preference:      10,
		state:           sessionEstablish,
		synced:          true,
		version:         1,
		sessionID:       42,
		serial:          7,
		refreshInterval: 3600 * time.Second,
		retryInterval:   600 * time.Second,
		expireInterval:  7200 * time.Second,
	}

	rp := &rPKIPlugin{
		cache:     cache,
		aspaCache: aspa,
		sessions:  []*RTRSession{sess},
	}
	rp.active.Store(true)
	rp.aspaEnabled.Store(true)
	rp.originInvalidAction.Store(uint32(ASPAPolicyReject))
	rp.originNotFoundAction.Store(uint32(ASPAPolicyAccept))
	rp.aspaInvalidAction.Store(uint32(ASPAPolicyReject))
	rp.aspaUnknownAction.Store(uint32(ASPAPolicyAccept))
	return rp
}

func execRPKIRaw(t *testing.T, rp *rPKIPlugin, pipes []sdk.PipeOperation) []byte {
	t.Helper()
	status, data, err := rp.handleCommandWithPipes(commandShowRPKI, nil, pipes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if status != statusDone {
		t.Fatalf("status = %q, want %q", status, statusDone)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	return raw
}

func decodeObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal object: %v (%s)", err, string(raw))
	}
	return m
}

func registerRPKIPipesForTest(t *testing.T) {
	t.Helper()
	const owner = "test-bgp-rpki-stage3"
	var filters []command.PluginPipeFilter
	var aliases []command.PluginAlias
	for _, decl := range pipeDecls() {
		if decl.Argument == "" {
			aliases = append(aliases, command.PluginAlias{
				Command: decl.Command,
				Alias: command.Alias{
					Name:        decl.Name,
					Description: decl.Description,
					Expansion:   decl.Expansion,
				},
			})
			continue
		}
		kind, ok := command.PipeArgKindNamed(decl.Argument)
		if !ok {
			t.Fatalf("unknown pipe argument kind %q on %q", decl.Argument, decl.Name)
		}
		var keyKinds map[string]string
		for _, kv := range decl.KeyValues {
			if keyKinds == nil {
				keyKinds = make(map[string]string, len(decl.KeyValues))
			}
			keyKinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name:        decl.Name,
				Description: decl.Description,
				Argument:    kind,
				Keys:        decl.Keys,
				KeyKinds:    keyKinds,
			},
		})
	}
	decls := commandDecls()
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	if err := command.RegisterPluginPipeFilters(owner, cmds, filters); err != nil {
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	if err := command.RegisterPluginAliases(owner, cmds, aliases); err != nil {
		command.UnregisterPluginPipeFilters(owner)
		t.Fatalf("RegisterPluginAliases: %v", err)
	}
	// The default selector, as Stage 1 records it,
	// so command.CanonicalLine judges the words typed after the command.
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(decls)); err != nil {
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		t.Fatalf("RegisterPluginCommandDeclarations: %v", err)
	}
	t.Cleanup(func() {
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
	})
}

// TestShowBGPRPKILazyTreeWiring verifies Stage 3 lazy structured-tree behavior,
// server-side filtering, ASN boundaries, retired command refusals, and payload
// contract compliance for `show bgp rpki`.
//
// VALIDATES: AC-4, AC-11, R-7 for `show bgp rpki`.
// PREVENTS: bare `show bgp rpki` dumping VRP/ASPA arrays, missing pipe key
// validation, or retired subcommands remaining declared.
func TestShowBGPRPKILazyTreeWiring(t *testing.T) {
	registerRPKIPipesForTest(t)
	rp := newStage3TestRPKIPlugin()

	// 1. Only `show bgp rpki` and `request bgp rpki validate` remain declared.
	decls := commandDecls()
	if len(decls) != 2 {
		t.Fatalf("commandDecls count = %d, want 2: %+v", len(decls), decls)
	}
	for _, retired := range []string{
		"show bgp rpki status",
		"show bgp rpki summary",
		"show bgp rpki cache",
		"show bgp rpki roa",
		"show bgp rpki aspa",
	} {
		for i := range decls {
			if decls[i].Name == retired {
				t.Errorf("retired command %q still present in commandDecls()", retired)
			}
		}
	}

	// 2. Bare `show bgp rpki` is strictly lazy: omits VRP/ASPA arrays, emits full RTR cache-servers.
	bareRaw := execRPKIRaw(t, rp, nil)
	bare := decodeObject(t, bareRaw)
	if _, isArr := bare["roas"].([]any); isArr {
		t.Fatalf("bare show bgp rpki serialized roas as an array; must be lazy summary object")
	}
	roasSummary, ok := bare["roas"].(map[string]any)
	if !ok || roasSummary["total-vrps"] != float64(4) {
		t.Errorf("bare roas summary = %#v, want total-vrps=4", bare["roas"])
	}
	if _, isArr := bare["aspas"].([]any); isArr {
		t.Fatalf("bare show bgp rpki serialized aspas as an array; must be lazy summary object")
	}
	aspasSummary, ok := bare["aspas"].(map[string]any)
	if !ok || aspasSummary["total-records"] != float64(3) {
		t.Errorf("bare aspas summary = %#v, want total-records=3", bare["aspas"])
	}
	servers, ok := bare["cache-servers"].([]any)
	if !ok || len(servers) != 1 {
		t.Fatalf("bare cache-servers = %#v, want 1 row", bare["cache-servers"])
	}
	srvRow, ok := servers[0].(map[string]any)
	require.True(t, ok)
	for _, key := range []string{"address", "port", "preference", "state", "synced", "version", "session-id", "serial", "refresh-interval", "retry-interval", "expire-interval"} {
		if _, exists := srvRow[key]; !exists {
			t.Errorf("bare cache-servers[0] missing full-RTR field %q", key)
		}
	}
	if _, hasActions := bare["actions"].(map[string]any); !hasActions {
		t.Errorf("bare show bgp rpki missing actions map")
	}
	if _, hasPeerActions := bare["peer-actions"].([]any); !hasPeerActions {
		t.Errorf("bare show bgp rpki missing peer-actions array")
	}
	commandtest.AssertCommandPayloadContract(t, commandShowRPKI, bareRaw)

	// 3. Pipe partitioner accepts aliases + keyed | limit on `show bgp rpki`.
	for _, line := range []string{
		"show bgp rpki | status",
		"show bgp rpki | summary",
		"show bgp rpki | cache",
		"show bgp rpki | roas | limit prefix 192.0.2.0/24",
		"show bgp rpki | get roas | limit asn 65001",
		"show bgp rpki | aspas | limit asn 65001",
	} {
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
			t.Errorf("pipe chain %q unexpectedly refused: %s", line, errMsg)
		}
	}

	// 4. `| roas | limit prefix` and `| roas | limit asn` materialize and filter server-side.
	roaPfxRaw := execRPKIRaw(t, rp, []sdk.PipeOperation{
		{Name: "get", Args: []string{"roas"}},
		{Name: "limit", Args: []string{"prefix", "192.0.2.0/24"}},
	})
	roaPfx := decodeObject(t, roaPfxRaw)
	if roaList, ok := roaPfx["roas"].([]any); !ok || len(roaList) != 2 {
		t.Errorf("roas | limit prefix 192.0.2.0/24 = %#v, want 2 VRPs", roaPfx["roas"])
	}

	roaASNRaw := execRPKIRaw(t, rp, []sdk.PipeOperation{
		{Name: "get", Args: []string{"roas"}},
		{Name: "limit", Args: []string{"asn", "65001"}},
	})
	roaASN := decodeObject(t, roaASNRaw)
	if roaList, ok := roaASN["roas"].([]any); !ok || len(roaList) != 1 {
		t.Errorf("roas | limit asn 65001 = %#v, want 1 VRP", roaASN["roas"])
	}

	// 5. ASN boundary values: 0 and 4294967295 succeed; -1 and 4294967296 refuse.
	for _, validASN := range []string{"0", "4294967295"} {
		raw := execRPKIRaw(t, rp, []sdk.PipeOperation{
			{Name: "get", Args: []string{"roas"}},
			{Name: "limit", Args: []string{"asn", validASN}},
		})
		obj := decodeObject(t, raw)
		if roaList, ok := obj["roas"].([]any); !ok || len(roaList) != 1 {
			t.Errorf("roas | limit asn %s = %#v, want 1 VRP", validASN, obj["roas"])
		}
		aspaRaw := execRPKIRaw(t, rp, []sdk.PipeOperation{
			{Name: "get", Args: []string{"aspas"}},
			{Name: "limit", Args: []string{"asn", validASN}},
		})
		aspaObj := decodeObject(t, aspaRaw)
		if aspaObj["found"] != true {
			t.Errorf("aspas | limit asn %s found = %v, want true", validASN, aspaObj["found"])
		}
	}
	for _, badASN := range []string{"-1", "4294967296"} {
		st, _, err := rp.handleCommandWithPipes(commandShowRPKI, nil, []sdk.PipeOperation{
			{Name: "get", Args: []string{"roas"}},
			{Name: "limit", Args: []string{"asn", badASN}},
		})
		if err == nil || st != statusError {
			t.Errorf("roas | limit asn %s succeeded (%q, %v); want error", badASN, st, err)
		}
		st, _, err = rp.handleCommandWithPipes(commandShowRPKI, nil, []sdk.PipeOperation{
			{Name: "get", Args: []string{"aspas"}},
			{Name: "limit", Args: []string{"asn", badASN}},
		})
		if err == nil || st != statusError {
			t.Errorf("aspas | limit asn %s succeeded (%q, %v); want error", badASN, st, err)
		}
	}

	// 6. `| status`, `| summary`, `| cache`, and `| recursive`.
	statusObj := decodeObject(t, execRPKIRaw(t, rp, []sdk.PipeOperation{{Name: "status"}}))
	if statusObj["running"] != true || statusObj["sessions-synced"] != float64(1) {
		t.Errorf("| status = %#v, want running=true sessions-synced=1", statusObj)
	}

	summaryObj := decodeObject(t, execRPKIRaw(t, rp, []sdk.PipeOperation{{Name: "summary"}}))
	if _, hasServers := summaryObj["cache-servers"]; hasServers {
		t.Errorf("| summary unexpectedly included cache-servers")
	}

	cacheObj := decodeObject(t, execRPKIRaw(t, rp, []sdk.PipeOperation{{Name: "get", Args: []string{"cache-servers"}}}))
	if list, ok := cacheObj["cache-servers"].([]any); !ok || len(list) != 1 {
		t.Errorf("| cache = %#v, want 1 cache-server row", cacheObj)
	}

	recObj := decodeObject(t, execRPKIRaw(t, rp, []sdk.PipeOperation{{Name: "recursive"}}))
	if roaArr, ok := recObj["roas"].([]any); !ok || len(roaArr) != 4 {
		t.Errorf("| recursive roas = %#v, want 4 VRPs", recObj["roas"])
	}
	if aspaArr, ok := recObj["aspas"].([]any); !ok || len(aspaArr) != 3 {
		t.Errorf("| recursive aspas = %#v, want 3 ASPAs", recObj["aspas"])
	}

	// 7. The words typed after the command are judged by the dispatcher, from
	// the declarations alone (spec-cli-command-rationalization-families AC-9,
	// AC-11): a lone view word runs as its pipe, one prefix is the default
	// selector's value, and any other word, a former spelling such as `roa`
	// included, gets the ordinary refusal before the command reaches this
	// plugin, naming no replacement view.
	for _, tc := range []struct {
		line string
		want string
	}{
		{"show bgp rpki status", "show bgp rpki | status"},
		{"show bgp rpki summary", "show bgp rpki | summary"},
		{"show bgp rpki cache", "show bgp rpki | cache"},
		{"show bgp rpki 192.0.2.0/24", "show bgp rpki | limit prefix 192.0.2.0/24"},
	} {
		got, err := command.CanonicalLine(tc.line)
		if err != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", tc.line, err)
			continue
		}
		if got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
	for _, tc := range []struct {
		line    string
		wantFix string
		absent  string
	}{
		{"show bgp rpki roa", "show bgp rpki | limit prefix", "| roas"},
		{"show bgp rpki roa 192.0.2.0/24", "show bgp rpki | limit prefix", "| roas"},
		{"show bgp rpki roa 64500", "show bgp rpki | limit prefix", "| roas"},
		{"show bgp rpki roa foo", "show bgp rpki | limit prefix", "limit prefix foo"},
		{"show bgp rpki aspa", "show bgp rpki | limit prefix", "| aspas"},
		{"show bgp rpki aspa 65001", "show bgp rpki | limit prefix", "| aspas"},
		{"show bgp rpki aspa foo", "show bgp rpki | limit prefix", "limit asn foo"},
		{"show bgp rpki unknown", "show bgp rpki", ""},
		{"show bgp rpki | roas | limit prefix foo", "show bgp rpki | roas | limit prefix 192.0.2.0/24", ""},
		{"show bgp rpki | roas | limit asn -1", "show bgp rpki | roas | limit asn", ""},
		{"show bgp rpki | roas | limit asn 4294967296", "show bgp rpki | roas | limit asn", ""},
	} {
		got, err := command.CanonicalLine(tc.line)
		if err == nil {
			t.Errorf("CanonicalLine(%q) = %q; want a refusal", tc.line, got)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantFix) {
			t.Errorf("CanonicalLine(%q) refusal = %q, want fix %q", tc.line, err.Error(), tc.wantFix)
		}
		if tc.absent != "" && strings.Contains(err.Error(), tc.absent) {
			t.Errorf("CanonicalLine(%q) refusal = %q copies the unchecked word (%q)", tc.line, err.Error(), tc.absent)
		}
	}
	// The value kinds answer the canonical value the handler filters on.
	if got, err := command.CanonicalLine("show bgp rpki | roas | limit prefix 192.0.2.1/24"); err != nil {
		t.Errorf("canonical prefix refused: %v", err)
	} else if !strings.Contains(got, "limit prefix 192.0.2.0/24") {
		t.Errorf("canonical prefix line = %q, want the network 192.0.2.0/24", got)
	}
	if _, err := command.CanonicalLine("show bgp rpki | roas | limit prefix foo"); err == nil ||
		!strings.Contains(err.Error(), "invalid IP prefix in | limit prefix") {
		t.Errorf("| limit prefix foo refusal = %v, want the ip-prefix kind's problem", err)
	}
}
