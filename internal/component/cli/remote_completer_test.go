// Design: docs/architecture/cli/command-completion.md -- offline-first local completion with dynamic cmd.complete fallback.

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/command"
)

type completerMockBackend struct {
	bundle        protocol.SchemaGetResponse
	completeCalls atomic.Int32
	mu            sync.Mutex
	completeReqs  []protocol.CmdCompleteRequest
	completeFn    func(protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error)
	shadowLines   []string
}

func (b *completerMockBackend) Hello(_ context.Context, _ protocol.HelloRequest) (protocol.HelloResponse, error) {
	return protocol.HelloResponse{
		ProtocolVersion: protocol.ProtocolVersion,
		User:            "operator",
		SchemaHash:      b.bundle.SchemaHash,
		SchemaMatch:     false,
		LoginMode:       "command",
		CanConfig:       true,
		CanConfigEdit:   true,
	}, nil
}

func (b *completerMockBackend) SchemaGet(context.Context, protocol.SchemaGetRequest) (protocol.SchemaGetResponse, error) {
	return b.bundle, nil
}

func (b *completerMockBackend) ExecCommand(context.Context, protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
	return protocol.CmdExecResponse{Status: "ok"}, nil
}

func (b *completerMockBackend) Complete(_ context.Context, req protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
	b.completeCalls.Add(1)
	b.mu.Lock()
	b.completeReqs = append(b.completeReqs, req)
	fn := b.completeFn
	b.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return protocol.CmdCompleteResponse{}, nil
}

func (b *completerMockBackend) History(context.Context, protocol.CmdHistoryRequest) (protocol.CmdHistoryResponse, error) {
	return protocol.CmdHistoryResponse{}, nil
}

func (b *completerMockBackend) Editor() protocol.EditorController { return b }
func (b *completerMockBackend) Streams() protocol.StreamOpener    { return nil }

func (b *completerMockBackend) Enter(context.Context, protocol.ConfigEnterRequest) (protocol.ConfigEnterResponse, error) {
	return protocol.ConfigEnterResponse{
		SessionID:  "operator@ssh#1",
		Generation: 1,
		Lines:      b.shadowLines,
	}, nil
}

func (b *completerMockBackend) Exec(_ context.Context, req protocol.ConfigExecRequest) (protocol.ConfigExecResponse, error) {
	return protocol.ConfigExecResponse{Generation: req.Generation + 1}, nil
}

func (b *completerMockBackend) Tree(context.Context, protocol.ConfigTreeRequest) (protocol.ConfigTreeResponse, error) {
	return protocol.ConfigTreeResponse{Generation: 1, Lines: b.shadowLines}, nil
}

func (b *completerMockBackend) Exit(context.Context, protocol.ConfigExitRequest) (protocol.ConfigExitResponse, error) {
	return protocol.ConfigExitResponse{Exited: true}, nil
}

func buildRichCompleterTestBundle(t *testing.T) protocol.SchemaGetResponse {
	t.Helper()
	yangJSON, err := json.Marshal(yangSchemaRootJSON{
		Nodes: []yangSchemaNodeJSON{
			{
				Name:        "bgp",
				Kind:        "container",
				ShortHelp:   "BGP routing",
				Description: "Configure BGP autonomous system and peers.",
				Children: []yangSchemaNodeJSON{
					{
						Name:      "router-id",
						Kind:      "leaf",
						Type:      "ipv4",
						ShortHelp: "BGP router identifier",
					},
					{
						Name:      "peer",
						Kind:      "list",
						KeyName:   "address",
						ShortHelp: "BGP neighbor",
						Children: []yangSchemaNodeJSON{
							{Name: "address", Kind: "leaf", Type: "ip"},
							{Name: "description", Kind: "leaf", Type: "string", ShortHelp: "Peer description"},
							{
								Name:      "session",
								Kind:      "container",
								ShortHelp: "Session settings",
								Children: []yangSchemaNodeJSON{
									{
										Name:      "capability",
										Kind:      "container",
										ShortHelp: "Negotiated capabilities",
										Children: []yangSchemaNodeJSON{
											{
												Name:        "route-refresh",
												Kind:        "leaf",
												Type:        "enumeration",
												Enums:       []string{"require", "prefer", "none"},
												ShortHelp:   "Route refresh mode",
												Description: "Route refresh capability mode.",
											},
											{
												Name:      "graceful-restart",
												Kind:      "leaf",
												Type:      "bool",
												ShortHelp: "Enable graceful restart",
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	})
	require.NoError(t, err)

	bundle := protocol.SchemaGetResponse{
		Commands: []protocol.CommandDescriptor{
			{
				Path:        "show bgp",
				ShortHelp:   "Show BGP overview",
				Description: "Display BGP speaker status.",
				ReadOnly:    true,
			},
			{
				Path:        "show bgp peer",
				ShortHelp:   "Show BGP peers",
				Description: "Display detailed BGP peer state.",
				ReadOnly:    true,
			},
			{
				Path:        "show version",
				ShortHelp:   "Show version",
				Description: "Display Ze software version.",
				ReadOnly:    true,
			},
			{
				Path:        "show internal secret",
				ShortHelp:   "Internal hidden command",
				Description: "Hidden command.",
				ReadOnly:    true,
				Hidden:      true,
			},
		},
		YANGSchema: json.RawMessage(yangJSON),
		StaticCompletions: []protocol.CompletionItem{
			{Text: "show", ShortHelp: "Show operational state", Type: completionCommand},
		},
	}
	hash, err := ComputeSchemaBundleHash(bundle)
	require.NoError(t, err)
	bundle.SchemaHash = hash
	return bundle
}

func completionTextSlice(comps []Completion) []string {
	out := make([]string, 0, len(comps))
	for _, c := range comps {
		out = append(out, c.Text)
	}
	return out
}

// VALIDATES: RemoteCompleter zero-round-trip static operational, pipe,
// Explain, YANG config, and shadow-config completion; dynamic cmd.complete RPC
// invocation, TTL caching, bounded cache eviction, error handling, and Model
// integration across operational and config modes.
// PREVENTS: sending cmd.complete RPCs for static commands/pipes/config paths
// or failing to query/cache dynamic runtime argument completions.
func TestRemoteCompleterZeroRoundTripStatic(t *testing.T) {
	bundle := buildRichCompleterTestBundle(t)
	backend := &completerMockBackend{
		bundle: bundle,
		shadowLines: []string{
			"bgp {",
			"  router-id 192.0.2.1;",
			"  peer edge1 {",
			"    description \"transit\";",
			"  }",
			"  peer 192.0.2.2 {",
			"  }",
			"}",
		},
		completeFn: func(req protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
			if strings.HasPrefix(req.Line, "show bgp peer") {
				return protocol.CmdCompleteResponse{
					Candidates: []protocol.CompletionItem{
						{Text: "edge1", ShortHelp: "BGP peer", Type: completionValue},
						{Text: "edge2", ShortHelp: "BGP peer", Type: completionValue},
						{Text: "core1", ShortHelp: "BGP peer", Type: completionValue},
					},
				}, nil
			}
			return protocol.CmdCompleteResponse{}, nil
		},
	}

	client := openTestProtocolPair(t, backend)
	sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
		Mode:           "command",
		SchemaCacheDir: t.TempDir(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Close() })

	// Seed shadow candidate mirror via ConfigEnter as entering configure mode does.
	require.NoError(t, sess.remoteEd.EnterConfig(t.Context()))

	rc := sess.completer
	require.NotNil(t, rc)

	// 1. Operational commands, subcommands, hidden filtering, pipes, and Explain: 0 RPCs.
	topTexts := completionTextSlice(rc.Complete(""))
	assert.Contains(t, topTexts, "show")

	showTexts := completionTextSlice(rc.Complete("show "))
	assert.Contains(t, showTexts, "bgp")
	assert.Contains(t, showTexts, "version")
	assert.NotContains(t, showTexts, "internal", "hidden command grouping must not surface")

	bgpTexts := completionTextSlice(rc.Complete("show bgp "))
	assert.Contains(t, bgpTexts, "peer")

	pipeAll := completionTextSlice(rc.Complete("show bgp | "))
	assert.Contains(t, pipeAll, "json")
	assert.Contains(t, pipeAll, "yaml")
	assert.Contains(t, pipeAll, "table")
	assert.Contains(t, pipeAll, "match")
	assert.Contains(t, pipeAll, "count")

	pipeJ := completionTextSlice(rc.Complete("show bgp | j"))
	assert.Contains(t, pipeJ, "json")

	exp, ok := rc.Explain("show bgp peer")
	assert.True(t, ok)
	assert.Equal(t, "Display detailed BGP peer state.", exp)

	_, missingExp := rc.Explain("show nonexistent")
	assert.False(t, missingExp)

	// 2. Config mode verbs, YANG containers/leaves/enums, and shadow list keys: 0 RPCs.
	cfgTop := completionTextSlice(rc.CompleteConfig("", nil))
	assert.Contains(t, cfgTop, "set")
	assert.Contains(t, cfgTop, "delete")
	assert.Contains(t, cfgTop, "edit")
	assert.Contains(t, cfgTop, "show")

	setBGP := completionTextSlice(rc.CompleteConfig("set ", nil))
	assert.Equal(t, []string{"bgp"}, setBGP)

	setBGPChildren := completionTextSlice(rc.CompleteConfig("set bgp ", nil))
	assert.Contains(t, setBGPChildren, "router-id")
	assert.Contains(t, setBGPChildren, "peer")

	setRouterID := completionTextSlice(rc.CompleteConfig("set bgp router-id ", nil))
	assert.Equal(t, []string{"<ipv4>"}, setRouterID)

	peerKeys := completionTextSlice(rc.CompleteConfig("set bgp peer ", nil))
	assert.Contains(t, peerKeys, "*")
	assert.Contains(t, peerKeys, "edge1")
	assert.Contains(t, peerKeys, "192.0.2.2")

	editPeerKeys := completionTextSlice(rc.CompleteConfig("edit bgp peer ", nil))
	assert.Contains(t, editPeerKeys, "edge1")
	assert.Contains(t, editPeerKeys, "192.0.2.2")

	insidePeer := completionTextSlice(rc.CompleteConfig("set bgp peer edge1 ", nil))
	assert.Contains(t, insidePeer, "description")
	assert.Contains(t, insidePeer, "session")
	assert.NotContains(t, insidePeer, "address", "list key leaf should be skipped inside entry")

	rrEnums := completionTextSlice(rc.CompleteConfig("set bgp peer edge1 session capability route-refresh ", nil))
	assert.Equal(t, []string{"require", "prefer", "none"}, rrEnums)

	grBools := completionTextSlice(rc.CompleteConfig("set bgp peer edge1 session capability graceful-restart ", nil))
	assert.Equal(t, []string{"true", "false"}, grBools)

	showPipes := completionTextSlice(rc.CompleteConfig("show | ", nil))
	assert.Contains(t, showPipes, "changes")
	assert.Contains(t, showPipes, "compare")

	assert.Equal(t, int32(0), backend.completeCalls.Load(), "all static operational, pipe, Explain, and config completions must issue 0 cmd.complete RPCs")

	// 3. Dynamic runtime argument completion issues cmd.complete and uses TTL cache.
	now := time.Unix(1_700_000_000, 0)
	rc.now = func() time.Time { return now }

	dynComps, err := rc.CompleteChecked("show bgp peer ")
	require.NoError(t, err)
	assert.Equal(t, []string{"edge1", "edge2", "core1"}, completionTextSlice(dynComps))
	assert.Equal(t, int32(1), backend.completeCalls.Load())

	// Repeat call within 3s TTL hits cache (0 new RPCs).
	dynCompsRepeat, err := rc.CompleteChecked("show bgp peer ")
	require.NoError(t, err)
	assert.Equal(t, []string{"edge1", "edge2", "core1"}, completionTextSlice(dynCompsRepeat))
	assert.Equal(t, int32(1), backend.completeCalls.Load())

	// Advance past 3s TTL -> re-queries daemon.
	now = now.Add(remoteCompleteCacheTTL + time.Second)
	dynPrefix, err := rc.CompleteChecked("show bgp peer ed")
	require.NoError(t, err)
	assert.Equal(t, []string{"edge1", "edge2"}, completionTextSlice(dynPrefix))
	assert.Equal(t, int32(2), backend.completeCalls.Load())

	// Cache cap stays bounded at remoteCompleteCacheMax.
	for i := range remoteCompleteCacheMax + 10 {
		rc.storeCachedCompletions("op\x00\x00key-"+strconv.Itoa(i), []Completion{{Text: "x"}}, now)
	}
	rc.cacheMu.Lock()
	assert.LessOrEqual(t, len(rc.cache), remoteCompleteCacheMax)
	rc.cacheMu.Unlock()

	// Graceful error handling: error is surfaced by CompleteChecked and NOT cached.
	backend.mu.Lock()
	backend.completeFn = func(protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
		return protocol.CmdCompleteResponse{}, errors.New("backend temporarily unavailable")
	}
	backend.mu.Unlock()

	_, err = rc.CompleteChecked("show bgp peer co")
	require.Error(t, err)
	errComps := rc.Complete("show bgp peer co")
	require.Len(t, errComps, 1)
	assert.Equal(t, command.SuggestionError, errComps[0].Type)

	// Restore backend and verify Model integration in operational & config modes.
	backend.mu.Lock()
	backend.completeFn = func(req protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
		if strings.HasPrefix(req.Line, "show bgp peer") {
			return protocol.CmdCompleteResponse{
				Candidates: []protocol.CompletionItem{
					{Text: "edge1", ShortHelp: "BGP peer", Type: completionValue},
				},
			}, nil
		}
		return protocol.CmdCompleteResponse{}, nil
	}
	backend.mu.Unlock()

	m := sess.Model()
	callsBeforeModel := backend.completeCalls.Load()

	// Operational static completion in Model: 0 new RPCs.
	m.SetInput("show b")
	m.UpdateCompletions()
	assert.Equal(t, "gp", m.GhostText())
	assert.Equal(t, callsBeforeModel, backend.completeCalls.Load())

	// Operational dynamic completion in Model: 1 new RPC.
	m.SetInput("show bgp peer e")
	m.UpdateCompletions()
	assert.Equal(t, "dge1", m.GhostText())
	assert.Equal(t, callsBeforeModel+1, backend.completeCalls.Load())

	// Config mode static completion & ? explanation in Model: 0 new RPCs.
	m.SetMode(ModeConfig)
	m.SetInput("set bgp peer edge1 session capability route-refresh r")
	m.UpdateCompletions()
	assert.Equal(t, "equire", m.GhostText())

	m.SetInput("set b")
	m.UpdateCompletions()
	cand, hasCand := m.selectedCandidate()
	require.True(t, hasCand)
	m.revealCandidateExplanation(cand)
	assert.Equal(t, "Configure BGP autonomous system and peers.", m.explanation)
	assert.Equal(t, callsBeforeModel+1, backend.completeCalls.Load())

	// Config mode `run <cmd>` dynamic completion hits cmd.complete with Mode == "operational".
	m.SetInput("run show bgp peer c")
	m.UpdateCompletions()
	assert.Equal(t, callsBeforeModel+2, backend.completeCalls.Load())

	backend.mu.Lock()
	lastReq := backend.completeReqs[len(backend.completeReqs)-1]
	backend.mu.Unlock()
	assert.Equal(t, "operational", lastReq.Mode)
	assert.Equal(t, "show bgp peer c", lastReq.Line)
}

// VALIDATES: With useLocalSchema enabled (rc.localCfg != nil), configValueCompletions
// still falls through to cmd.complete when localCfg only yields a type hint
// for a ze:reference leaf.
// PREVENTS: Regression of code-1 where localCfg returning <hint> short-circuited
// remote reference-leaf completions.
func TestRemoteCompleterConfigReferenceLeafWithLocalSchema(t *testing.T) {
	yangJSON, err := json.Marshal(yangSchemaRootJSON{
		Nodes: []yangSchemaNodeJSON{
			{
				Name: "bus",
				Kind: "container",
				Children: []yangSchemaNodeJSON{
					{
						Name:    "endpoint",
						Kind:    "list",
						KeyName: "name",
						Children: []yangSchemaNodeJSON{
							{Name: "name", Kind: "leaf", Type: "string"},
							{Name: "network-instance", Kind: "leaf", Type: "string"},
						},
					},
				},
			},
		},
	})
	require.NoError(t, err)

	bundle := protocol.SchemaGetResponse{
		YANGSchema: json.RawMessage(yangJSON),
	}
	hash, err := ComputeSchemaBundleHash(bundle)
	require.NoError(t, err)
	bundle.SchemaHash = hash

	backend := &completerMockBackend{
		bundle: bundle,
		completeFn: func(req protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
			if req.Mode == "config" && strings.HasPrefix(req.Line, "set bus endpoint ep1 network-instance") {
				return protocol.CmdCompleteResponse{
					Candidates: []protocol.CompletionItem{
						{Text: "vrf-blue", ShortHelp: "Configured VRF", Type: completionValue},
						{Text: "default", ShortHelp: "Default VRF", Type: completionValue},
					},
				}, nil
			}
			return protocol.CmdCompleteResponse{}, nil
		},
	}

	client := openTestProtocolPair(t, backend)
	rc, err := NewRemoteCompleter(t.Context(), client, bundle, true)
	require.NoError(t, err)
	require.NotNil(t, rc.localCfg)

	comps := rc.CompleteConfig("set bus endpoint ep1 network-instance v", nil)
	assert.Equal(t, int32(1), backend.completeCalls.Load())
	assert.Equal(t, []string{"vrf-blue"}, completionTextSlice(comps))

	backend.mu.Lock()
	require.NotEmpty(t, backend.completeReqs)
	req := backend.completeReqs[len(backend.completeReqs)-1]
	backend.mu.Unlock()
	assert.Equal(t, "config", req.Mode)
	assert.Equal(t, "set bus endpoint ep1 network-instance v", req.Line)

	// When remote completion yields nothing, the local type hint fallback still applies.
	backend.mu.Lock()
	backend.completeFn = func(protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
		return protocol.CmdCompleteResponse{}, nil
	}
	backend.mu.Unlock()

	fallback := rc.CompleteConfig("set bus endpoint ep1 network-instance other", nil)
	require.Len(t, fallback, 1)
	assert.Equal(t, completionHint, fallback[0].Type)
}
