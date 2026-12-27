package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"slices"
	"sort"
	"testing"
)

// determinismRuns is how many times a generation is repeated before its output
// is called stable. Go randomizes map iteration order per range statement, and
// groupCommands ranges over two maps, so a single pass can be lucky. Fifty
// passes over a set with several groups and several actions each leave almost
// no room for a surviving ordering bug. The explicit sortedness assertion below
// catches the rest, and it uses no luck at all.
const determinismRuns = 50

// orderProbeCommands is a command set shaped to exercise every branch of
// groupCommands. The set holds a first token with several depth-2 subgroups
// (show), and depth-2 groups with several actions each. It also holds a
// two-token command, and a first token with only depth-1 commands (metrics).
func orderProbeCommands() []CommandInfo {
	return []CommandInfo{
		{Name: "show rib status", ShortHelp: "RIB summary"},
		{Name: "show rib best", ShortHelp: "Best paths"},
		{Name: "show bgp peer list", ShortHelp: "List peers"},
		{Name: "show bgp peer detail", ShortHelp: "Peer detail"},
		{Name: "show config dump", ShortHelp: "Dump config"},
		{Name: "show config diff", ShortHelp: "Diff config"},
		{Name: "show schema tree", ShortHelp: "Schema tree"},
		{Name: "show version", ShortHelp: "Version"},
		{Name: "metrics list", ShortHelp: "List metrics"},
		{Name: "metrics values", ShortHelp: "Metric values"},
		{Name: "clear bgp peer counters", ShortHelp: "Clear counters"},
		{Name: "clear dns cache", ShortHelp: "Clear DNS cache"},
	}
}

// TestToolOrderDeterministic covers AC-6 and AC-13.
//
// VALIDATES: repeated generation from the same command set, fed in a different
// order each time, produces byte-identical tool JSON. Groups come out sorted by
// prefix. No two tools share a name. And no `action` enum repeats a value.
// PREVENTS: map iteration in groupCommands that reaches the wire. MCP
// 2026-07-28 server/tools: "Servers SHOULD return tools in a deterministic
// order (i.e., the same ordering across requests when the underlying set of
// tools has not changed)", and "Tool names SHOULD be unique within a server". A
// wobbling order silently defeats both client caching and LLM prompt-cache
// hits, and a repeated enum value is invalid JSON Schema.
func TestToolOrderDeterministic(t *testing.T) {
	base := orderProbeCommands()

	shuffler := rand.New(rand.NewSource(1)) //nolint:gosec // deterministic test input shuffling, not cryptography
	var want string

	for run := range determinismRuns {
		// Feed the same set in a different order every run. The lister is a
		// registry walk upstream, so MCP must not rely on its order.
		shuffled := slices.Clone(base)
		shuffler.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})

		groups := groupCommands(shuffled)

		// Explicit sortedness, not just repeatability: a stable-but-wrong order
		// would pass a pure equality check across runs.
		if !sort.SliceIsSorted(groups, func(i, j int) bool { return groups[i].prefix < groups[j].prefix }) {
			prefixes := make([]string, len(groups))
			for i, g := range groups {
				prefixes[i] = g.prefix
			}
			t.Fatalf("run %d: groups not sorted by prefix: %v", run, prefixes)
		}
		for _, g := range groups {
			if !sort.SliceIsSorted(g.actions, func(i, j int) bool { return g.actions[i].name < g.actions[j].name }) {
				t.Fatalf("run %d: group %q actions not sorted by name", run, g.prefix)
			}
		}

		tools, err := generateTools(groups, handcraftedNames())
		if err != nil {
			t.Fatalf("run %d: generate: %v", run, err)
		}
		encoded, err := json.Marshal(tools)
		if err != nil {
			t.Fatalf("run %d: marshal: %v", run, err)
		}
		if run == 0 {
			want = string(encoded)
			continue
		}
		if string(encoded) != want {
			t.Fatalf("run %d produced a different tool list.\n first: %s\n  this: %s", run, want, encoded)
		}
	}
}

// TestGeneratedToolsHaveUniqueNamesAndEnums covers AC-13 independently of
// ordering.
//
// VALIDATES: no two generated tools share a `name`, and no `action` enum
// repeats a value.
// PREVENTS: R-4, two group prefixes that differ only by a space-versus-hyphen
// separator and collapse onto one tool name through toolName. It also prevents
// the duplicated action A-4 produced. That duplicate put the same value in an
// enum twice, and made the tool description vary between identical calls. Both
// are invisible to a test that only compares array lengths.
func TestGeneratedToolsHaveUniqueNamesAndEnums(t *testing.T) {
	tools, err := generateTools(groupCommands(orderProbeCommands()), handcraftedNames())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) == 0 {
		t.Fatal("no tools generated")
	}

	seenNames := make(map[string]bool, len(tools))
	for _, tool := range tools {
		name, _ := tool["name"].(string)
		if seenNames[name] {
			t.Errorf("tool name %q appears more than once", name)
		}
		seenNames[name] = true

		raw, present := tool["inputSchema"].(json.RawMessage)
		if !present {
			t.Fatalf("tool %q has no inputSchema", name)
		}
		var schema struct {
			Properties struct {
				Action struct {
					Enum []string `json:"enum"`
				} `json:"action"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("tool %q: unmarshal schema: %v", name, err)
		}
		seenActions := make(map[string]bool, len(schema.Properties.Action.Enum))
		for _, value := range schema.Properties.Action.Enum {
			if seenActions[value] {
				t.Errorf("tool %q: action enum repeats %q, which is invalid JSON Schema", name, value)
			}
			seenActions[value] = true
		}
	}
}

// VALIDATES: two consecutive tools/list calls over the real transport return
// the same tool names in the same order, including the handcrafted tools that
// lead the list.
// PREVENTS: an ordering wobble that only appears once the descriptors are
// assembled and served, which the generation-level test above cannot see.
func TestToolsListOrderStableAcrossRequests(t *testing.T) {
	hs, cleanup := newTestStreamable(t, StreamableConfig{Commands: func() ([]CommandInfo, error) { return orderProbeCommands(), nil }})
	defer cleanup()

	_, first := postMCP(t, hs, methodToolsList, capsNone, "")
	firstNames := toolNames(t, first)
	if len(firstNames) < 2 {
		t.Fatalf("tools/list returned %d tools, too few to judge order", len(firstNames))
	}
	// Handcrafted tools lead the list. That position is part of the contract.
	if firstNames[0] != "ze_execute" || firstNames[1] != "ze_reference" {
		t.Errorf("list starts %v, want the handcrafted tools first", firstNames[:2])
	}

	for range determinismRuns {
		_, next := postMCP(t, hs, methodToolsList, capsNone, "")
		nextNames := toolNames(t, next)
		if !slices.Equal(firstNames, nextNames) {
			t.Fatalf("tool order changed between requests.\nfirst: %v\n next: %v", firstNames, nextNames)
		}
	}
}

// TestToolsListByteIdenticalAcrossMapOrders covers AC-1 of
// spec-daemon-runtime-one-off-defects-5-api-surfaces.
//
// VALIDATES: 100 consecutive tools/list HTTP responses over Streamable are
// byte-identical (`bytes.Equal`) even when CommandInfo slices and parameter
// declaration permutations vary across calls, and multi-action groups retain
// "action" first in `required` followed by canonically sorted YANG required
// parameters.
// PREVENTS: Go map iteration order in groupCommands or unsorted required
// parameter slices in addYANGParams / buildToolDef causing byte-level drift in
// tools/list responses (`output-not-byte-stable`).
func TestToolsListByteIdenticalAcrossMapOrders(t *testing.T) {
	const consecutiveCalls = 100

	base := []CommandInfo{
		{
			Name: "show rib status", ShortHelp: "RIB summary",
			Params: []ParamInfo{
				{Name: "zebra", Type: "string", Required: true},
				{Name: "middle", Type: "string", Required: false},
				{Name: "alpha", Type: "string", Required: true},
			},
		},
		{
			Name: "show rib best", ShortHelp: "Best paths",
			Params: []ParamInfo{
				{Name: "beta", Type: "string", Required: true},
				{Name: "alpha", Type: "string", Required: true},
			},
		},
		{Name: "show rib rpf", ShortHelp: "RPF check"},
		{
			Name: "show bgp peer list", ShortHelp: "List peers",
			UIResource: &UIResourceInfo{Path: "bgp-peer/index.html", Permissions: "none", CSP: "default-src 'self'"},
		},
		{Name: "show bgp peer detail", ShortHelp: "Peer detail", TakesSelector: true},
		{Name: "show config dump", ShortHelp: "Dump config"},
		{Name: "show config diff", ShortHelp: "Diff config"},
		{Name: "show version", ShortHelp: "Version"},
		{Name: "request peer flush", ShortHelp: "Flush peer", TakesSelector: true},
		{Name: "request peer refresh", ShortHelp: "Refresh peer", TakesSelector: true},
		{Name: "metrics list", ShortHelp: "List metrics"},
		{Name: "metrics values", ShortHelp: "Metric values"},
	}

	shuffler := rand.New(rand.NewSource(42)) //nolint:gosec // deterministic test input shuffling, not cryptography
	hs, cleanup := newTestStreamable(t, StreamableConfig{
		Commands: func() ([]CommandInfo, error) {
			shuffled := slices.Clone(base)
			shuffler.Shuffle(len(shuffled), func(i, j int) {
				shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
			})
			return shuffled, nil
		},
	})
	defer cleanup()

	body, params := buildMCPBody(t, 1, methodToolsList, capsNone, "")
	headers := mcpHeaders(methodToolsList, params)

	postBytes := func() []byte {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, hs.URL+Endpoint, bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := hs.Client().Do(req)
		if err != nil {
			t.Fatalf("POST tools/list: %v", err)
		}
		defer closeBody(t, resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("tools/list status = %d, want 200", resp.StatusCode)
		}
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read tools/list body: %v", err)
		}
		return raw
	}

	firstRaw := postBytes()
	for call := 1; call < consecutiveCalls; call++ {
		gotRaw := postBytes()
		if !bytes.Equal(firstRaw, gotRaw) {
			t.Fatalf("tools/list diverged on call %d of %d\nfirst: %s\ngot:   %s", call, consecutiveCalls, firstRaw, gotRaw)
		}
	}

	// Verify multi-action group keeps "action" first and sorts yangRequired canonically.
	var envelope struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Required []string `json:"required"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(firstRaw, &envelope); err != nil {
		t.Fatalf("unmarshal tools/list response: %v", err)
	}
	var ribRequired []string
	for _, tool := range envelope.Result.Tools {
		if tool.Name == "ze_show_rib" {
			ribRequired = tool.InputSchema.Required
			break
		}
	}
	wantRequired := []string{"action", "alpha", "beta", "zebra"}
	if !slices.Equal(ribRequired, wantRequired) {
		t.Fatalf("ze_show_rib inputSchema.required = %v, want %v", ribRequired, wantRequired)
	}

	// Verify permuting parameter order across runs still yields byte-identical tool schemas.
	permuted := slices.Clone(base)
	permuted[0].Params = []ParamInfo{
		{Name: "alpha", Type: "string", Required: true},
		{Name: "zebra", Type: "string", Required: true},
		{Name: "middle", Type: "string", Required: false},
	}
	permuted[1].Params = []ParamInfo{
		{Name: "alpha", Type: "string", Required: true},
		{Name: "beta", Type: "string", Required: true},
	}
	toolsA, err := generateTools(groupCommands(base), handcraftedNames())
	if err != nil {
		t.Fatalf("generateTools(base): %v", err)
	}
	toolsB, err := generateTools(groupCommands(permuted), handcraftedNames())
	if err != nil {
		t.Fatalf("generateTools(permuted): %v", err)
	}
	bytesA, err := json.Marshal(toolsA)
	if err != nil {
		t.Fatalf("marshal base: %v", err)
	}
	bytesB, err := json.Marshal(toolsB)
	if err != nil {
		t.Fatalf("marshal permuted: %v", err)
	}
	if !bytes.Equal(bytesA, bytesB) {
		t.Fatalf("tools JSON changed across ParamInfo order permutation:\nA: %s\nB: %s", bytesA, bytesB)
	}
}
