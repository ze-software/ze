// Design: docs/architecture/cli/output-and-pipes.md -- Gate 4 payload contract tests
// Related: payload_contract.go -- CheckCommandPayloadContract and AssertCommandPayloadContract under test

package commandtest

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

const (
	brokenRenderEnvelopeKey = "commandtest-broken-render-payload"
	emptyRenderEnvelopeKey  = "commandtest-empty-render-payload"
)

var (
	registerBrokenTextRendererOnce sync.Once
	registerEmptyTextRendererOnce  sync.Once
)

func ensureBrokenTextRenderer(t *testing.T) {
	t.Helper()
	var regErr error
	registerBrokenTextRendererOnce.Do(func() {
		regErr = command.RegisterTextRenderer(brokenRenderEnvelopeKey, func(json.RawMessage) (string, error) {
			return "", errors.New("synthetic text renderer failure")
		})
	})
	if regErr != nil {
		t.Fatalf("RegisterTextRenderer(%q) error: %v", brokenRenderEnvelopeKey, regErr)
	}
}

func ensureEmptyTextRenderer(t *testing.T) {
	t.Helper()
	var regErr error
	registerEmptyTextRendererOnce.Do(func() {
		regErr = command.RegisterTextRenderer(emptyRenderEnvelopeKey, func(json.RawMessage) (string, error) {
			return "   \n", nil
		})
	})
	if regErr != nil {
		t.Fatalf("RegisterTextRenderer(%q) error: %v", emptyRenderEnvelopeKey, regErr)
	}
}

func registerPluginShapeForTest(t *testing.T, owner string, shape command.PluginShape) {
	t.Helper()
	if err := command.RegisterPluginShapes(owner, []command.PluginShape{shape}); err != nil {
		t.Fatalf("RegisterPluginShapes(%q) error: %v", shape.Command, err)
	}
	t.Cleanup(func() { command.UnregisterPluginShapes(owner) })
}

func registerPluginAliasForTest(t *testing.T, owner, cmdPath string, alias command.Alias) {
	t.Helper()
	err := command.RegisterPluginAliases(owner, []string{cmdPath}, []command.PluginAlias{{
		Command: cmdPath,
		Alias:   alias,
	}})
	if err != nil {
		t.Fatalf("RegisterPluginAliases(%q, %q) error: %v", cmdPath, alias.Name, err)
	}
	t.Cleanup(func() { command.UnregisterPluginAliases(owner) })
}

func assertContainsDiagnostic(t *testing.T, diagnostics []string, substrings ...string) {
	t.Helper()
	if len(diagnostics) == 0 {
		t.Fatalf("CheckCommandPayloadContract returned 0 diagnostics, want one containing %q", substrings)
	}
	for _, diag := range diagnostics {
		matchedAll := true
		for _, want := range substrings {
			if !strings.Contains(diag, want) {
				matchedAll = false
				break
			}
		}
		if matchedAll {
			return
		}
	}
	t.Errorf("diagnostics %q contain no entry matching all of %q", diagnostics, substrings)
}

// VALIDATES: optional addresses require a populated answer from the same command.
// PREVENTS: an empty collection, malformed variant or missing mandatory field
// being accepted because a different answer supplied the missing keys.
func TestCheckCommandPayloadVariants(t *testing.T) {
	const cmd = "show commandtest-variants"
	registerPluginShapeForTest(t, "ct-variants", command.PluginShape{
		Command:       cmd,
		Shape:         command.ShapeTab,
		Columns:       command.ColumnOrder{"name"},
		AddressFields: []string{"address", "backup"},
	})
	optional := []string{"backup"}
	full := []byte(`{"routes":[{"name":"edge","address":"192.0.2.1","repair":{"backup":"192.0.2.2"}}]}`)
	bare := []byte(`{"routes":[{"name":"edge","address":"192.0.2.1"}]}`)
	empty := []byte(`{"routes":[]}`)
	if problems := CheckCommandPayloadVariants(cmd, optional, full, empty, bare); len(problems) > 0 {
		t.Fatalf("valid variants: %v", problems)
	}
	assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, bare), "address-fields", "backup")
	assertContainsDiagnostic(t, CheckCommandPayloadVariants(cmd, optional, nil, bare), "empty payload")
	assertContainsDiagnostic(t, CheckCommandPayloadVariants(cmd, optional, empty, full), "address-fields", "backup")
	assertContainsDiagnostic(t, CheckCommandPayloadVariants(cmd, optional, bare, full), "address-fields", "backup")
	assertContainsDiagnostic(t, CheckCommandPayloadVariants(cmd, optional, full, bare, []byte(`{`)), "not valid JSON")
	assertContainsDiagnostic(t, CheckCommandPayloadVariants(cmd, optional, full, []byte(`{"routes":[{"name":"edge"}]}`)), "address-fields", "address")
	assertContainsDiagnostic(t, CheckCommandPayloadVariants(cmd, optional, full, []byte(`{"routes":[{"address":"192.0.2.1"}]}`)), "column-orders", "name")
	assertContainsDiagnostic(t, CheckCommandPayloadVariants(cmd, []string{"typo"}, full, bare), "not declared", "typo")
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-8 -- CheckCommandPayloadContract
// accepts compliant tab, map, doc, and blob payloads registered through both
// plugin and in-tree registrars, renders them through ApplyPipes, and rejects
// bare arrays.
// PREVENTS: handlers emitting payloads that disagree with declared answer-shape,
// column-orders, address-fields, or pipe rendering contracts.
func TestAssertCommandPayloadContractOnRealCommandPayloads(t *testing.T) {
	const (
		owner   = "commandtest-wiring"
		cmdPath = "show commandtest-wiring"
	)
	registerPluginShapeForTest(t, owner, command.PluginShape{
		Command:       cmdPath,
		Shape:         command.ShapeTab,
		Columns:       command.ColumnOrder{"name", "address", "state"},
		AddressFields: []string{"address"},
	})

	validPayload := []byte(`{"items":[{"name":"edge1","address":"192.0.2.1","state":"established"}]}`)
	AssertCommandPayloadContract(t, cmdPath, validPayload)

	// A tab command whose subject is the row list answers the rows bare, and
	// they pass the same column, address and renderer checks.
	bareRows := []byte(`[{"name":"edge1","address":"192.0.2.1","state":"established"}]`)
	AssertCommandPayloadContract(t, cmdPath, bareRows)

	bareScalars := []byte(`["edge1","192.0.2.1"]`)
	if diagnostics := CheckCommandPayloadContract(cmdPath, bareScalars); len(diagnostics) == 0 {
		t.Errorf("CheckCommandPayloadContract(%q, bare array of scalars) returned 0 diagnostics, want envelope violation", cmdPath)
	}

	// Direct in-tree registration with multi-order columns (outer record + row record),
	// scalar aggregates, nested metadata, address fields, and a pipe alias.
	const directTabCmd = "show commandtest-direct-bgp"
	command.RegisterShape([]string{directTabCmd}, command.ShapeTab)
	command.RegisterColumns([]string{directTabCmd},
		command.ColumnOrder{"router-id", "local-as", "peers"},
		command.ColumnOrder{"peer", "address", "remote-as", "state", "uptime"},
	)
	command.RegisterAddressFields([]string{directTabCmd}, "address")
	registerPluginAliasForTest(t, "commandtest-direct-bgp-alias", directTabCmd, command.Alias{
		Name:        "peer-states",
		Description: "Show peer names and states",
		Expansion:   "select peer state",
	})

	bgpLikePayload := []byte(`{
		"router-id": "192.0.2.1",
		"local-as": 65001,
		"timers": {"hold-time": 90, "keepalive": 30},
		"peers": [
			{"peer": "edge-1", "address": "192.0.2.2", "remote-as": 65002, "state": "established", "uptime": "1h"}
		]
	}`)
	AssertCommandPayloadContract(t, directTabCmd, bgpLikePayload)

	const mapCmd = "show commandtest-real-map"
	registerPluginShapeForTest(t, "commandtest-real-map-owner", command.PluginShape{
		Command:       mapCmd,
		Shape:         command.ShapeMap,
		AddressFields: []string{"next-hop"},
	})
	AssertCommandPayloadContract(t, mapCmd, []byte(`{"routes":[{"prefix":"203.0.113.0/24","next-hop":"192.0.2.10"}]}`))

	const docCmd = "show commandtest-real-doc"
	registerPluginShapeForTest(t, "commandtest-real-doc-owner", command.PluginShape{
		Command: docCmd,
		Shape:   command.ShapeDoc,
	})
	AssertCommandPayloadContract(t, docCmd, []byte(`{"version":"0.1.0","host":{"os":"linux","arch":"amd64"}}`))

	const blobCmd = "show commandtest-real-blob"
	registerPluginShapeForTest(t, "commandtest-real-blob-owner", command.PluginShape{
		Command: blobCmd,
		Shape:   command.ShapeBlob,
	})
	AssertCommandPayloadContract(t, blobCmd, []byte(`{"blob":{"encoding":"utf-8","content":"hostname router1\n"}}`))
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-8, R-6 -- CheckCommandPayloadContract
// enforces every positive and negative Gate 4 rule without false-failing valid
// ShapeDoc payloads, empty row arrays, or ShapeTab envelopes carrying nested
// metadata objects beside their named list.
// PREVENTS: undeclared shapes, bare arrays, identity-keyed maps, non-kebab keys,
// unemitted column-orders/address-fields/alias projections, or broken renderers
// passing silently.
func TestCheckCommandPayloadContractValidatesAllRules(t *testing.T) {
	t.Run("compliant tab with nested metadata and digits in keys", func(t *testing.T) {
		const cmd = "show commandtest-compliant-tab"
		registerPluginShapeForTest(t, "ct-compliant-tab", command.PluginShape{
			Command:       cmd,
			Shape:         command.ShapeTab,
			Columns:       command.ColumnOrder{"name", "ipv4-address", "as-4-byte", "state"},
			AddressFields: []string{"ipv4-address"},
		})
		payload := []byte(`{
			"total-count": 1,
			"meta": {"timers": {"hold": 90}, "limits": {"max-prefix": 1000}},
			"peers": [{"name": "edge-1", "ipv4-address": "192.0.2.1", "as-4-byte": 65001, "state": "established"}]
		}`)
		if diags := CheckCommandPayloadContract(cmd, payload); len(diags) > 0 {
			t.Errorf("unexpected diagnostics for compliant tab payload: %v", diags)
		}
	})

	t.Run("empty row array passes key presence checks", func(t *testing.T) {
		const cmd = "show commandtest-empty-rows"
		registerPluginShapeForTest(t, "ct-empty-rows", command.PluginShape{
			Command:       cmd,
			Shape:         command.ShapeTab,
			Columns:       command.ColumnOrder{"name", "address", "state"},
			AddressFields: []string{"address"},
		})
		registerPluginAliasForTest(t, "ct-empty-rows-alias", cmd, command.Alias{
			Name:        "brief-view",
			Description: "Name and state",
			Expansion:   "select name state",
		})
		if diags := CheckCommandPayloadContract(cmd, []byte(`{"peers":[]}`)); len(diags) > 0 {
			t.Errorf("unexpected diagnostics for empty row array: %v", diags)
		}
	})

	t.Run("compliant doc with nested maps is not flagged as identity map", func(t *testing.T) {
		const cmd = "show commandtest-doc-nested"
		registerPluginShapeForTest(t, "ct-doc-nested", command.PluginShape{
			Command:       cmd,
			Shape:         command.ShapeDoc,
			AddressFields: []string{"router-id"},
		})
		payload := []byte(`{
			"router-id": "192.0.2.1",
			"rx": {"packets": 10, "bytes": 1000},
			"tx": {"packets": 20, "bytes": 2000}
		}`)
		if diags := CheckCommandPayloadContract(cmd, payload); len(diags) > 0 {
			t.Errorf("unexpected diagnostics for ShapeDoc with nested maps: %v", diags)
		}
	})

	t.Run("dot-path column order matches nested row object", func(t *testing.T) {
		const cmd = "show commandtest-dot-path"
		registerPluginShapeForTest(t, "ct-dot-path", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"prefix", "attributes.next-hop"},
		})
		payload := []byte(`{"routes":[{"prefix":"198.51.100.0/24","attributes":{"next-hop":"192.0.2.1"}}]}`)
		if diags := CheckCommandPayloadContract(cmd, payload); len(diags) > 0 {
			t.Errorf("unexpected diagnostics for dot-path column order: %v", diags)
		}
	})

	t.Run("empty command path rejected", func(t *testing.T) {
		diags := CheckCommandPayloadContract("   ", []byte(`{"items":[]}`))
		assertContainsDiagnostic(t, diags, "command path")
	})

	t.Run("invalid JSON rejected", func(t *testing.T) {
		const cmd = "show commandtest-invalid-json"
		registerPluginShapeForTest(t, "ct-invalid-json", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeDoc,
		})
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`{not-json`)), "valid JSON")
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`   `)), "valid JSON")
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`{"ok":true} trailing`)), "valid JSON")
	})

	t.Run("top-level primitive rejected", func(t *testing.T) {
		const cmd = "show commandtest-primitive"
		registerPluginShapeForTest(t, "ct-primitive", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeDoc,
		})
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`"plain-string"`)), "must be an object")
	})

	t.Run("bare top-level row list accepted on tab", func(t *testing.T) {
		const cmd = "show commandtest-bare-array"
		registerPluginShapeForTest(t, "ct-bare-array", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"name"},
		})
		if diags := CheckCommandPayloadContract(cmd, []byte(`[{"name":"edge-1"}]`)); len(diags) > 0 {
			t.Errorf("unexpected diagnostics for a bare row list on a tab command: %v", diags)
		}
		// The rows are still judged: a declared column no row carries is refused.
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`[{"address":"192.0.2.1"}]`), payloadContractOptions{SkipPipeRender: true}),
			`declared column-orders key "name" is not emitted in payload`)
	})

	t.Run("bare top-level array of non-rows rejected on tab", func(t *testing.T) {
		const cmd = "show commandtest-bare-scalars"
		registerPluginShapeForTest(t, "ct-bare-scalars", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"name"},
		})
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`["edge-1"]`)), "bare top-level JSON array")
	})

	t.Run("bare top-level array rejected on doc", func(t *testing.T) {
		const cmd = "show commandtest-bare-doc"
		registerPluginShapeForTest(t, "ct-bare-doc", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeDoc,
		})
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`[{"name":"edge-1"}]`)), "bare top-level JSON array")
	})

	t.Run("bare top-level array rejected without a declared shape", func(t *testing.T) {
		assertContainsDiagnostic(t, CheckCommandPayloadContract("show commandtest-bare-undeclared", []byte(`[{"name":"edge-1"}]`)),
			"bare top-level JSON array")
	})

	t.Run("undeclared answer-shape rejected", func(t *testing.T) {
		diags := CheckCommandPayloadContract("show commandtest-never-declared", []byte(`{"items":[{"name":"edge-1"}]}`))
		assertContainsDiagnostic(t, diags, "answer-shape is not declared")
	})

	t.Run("top-level identity-keyed map rejected on tab", func(t *testing.T) {
		const cmd = "show commandtest-top-id-map"
		registerPluginShapeForTest(t, "ct-top-id-map", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"state"},
		})
		payload := []byte(`{"edge-1":{"state":"established"},"edge-2":{"state":"active"}}`)
		diags := CheckCommandPayloadContract(cmd, payload)
		assertContainsDiagnostic(t, diags, "identity-keyed map")
	})

	t.Run("field-wrapped identity-keyed map of objects rejected on tab", func(t *testing.T) {
		const cmd = "show commandtest-field-id-map"
		registerPluginShapeForTest(t, "ct-field-id-map", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"state"},
		})
		payload := []byte(`{"count":2,"peers":{"edge-1":{"state":"established"},"edge-2":{"state":"active"}}}`)
		diags := CheckCommandPayloadContract(cmd, payload)
		assertContainsDiagnostic(t, diags, "identity-keyed map", `"peers"`)
	})

	t.Run("field-wrapped identity-keyed map of arrays rejected on map", func(t *testing.T) {
		const cmd = "show commandtest-field-id-list-map"
		registerPluginShapeForTest(t, "ct-field-id-list-map", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeMap,
		})
		payload := []byte(`{"routes":{"edge-1":[{"prefix":"198.51.100.0/24"}]}}`)
		diags := CheckCommandPayloadContract(cmd, payload)
		assertContainsDiagnostic(t, diags, "identity-keyed map", `"routes"`)
	})

	t.Run("empty object instead of array rejected on tab", func(t *testing.T) {
		const cmd = "show commandtest-empty-obj-field"
		registerPluginShapeForTest(t, "ct-empty-obj-field", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"name"},
		})
		diags := CheckCommandPayloadContract(cmd, []byte(`{"peers":{}}`))
		assertContainsDiagnostic(t, diags, "empty JSON object", `"peers"`)
	})

	t.Run("scalar-only object and primitive array rejected on tab", func(t *testing.T) {
		const cmd = "show commandtest-no-row-array"
		registerPluginShapeForTest(t, "ct-no-row-array", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"name"},
		})
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`{"count":0}`)), "named list envelope")
		assertContainsDiagnostic(t, CheckCommandPayloadContract(cmd, []byte(`{"items":["a","b"]}`)), "named list envelope")
	})

	t.Run("camelCase snake_case and edge-hyphen keys rejected recursively", func(t *testing.T) {
		const cmd = "show commandtest-bad-keys"
		registerPluginShapeForTest(t, "ct-bad-keys", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
		})
		payload := []byte(`{"peerList":[{"remoteAs":65001,"local_as":65002,"-leading":1,"trailing-":2}]}`)
		diags := CheckCommandPayloadContract(cmd, payload)
		assertContainsDiagnostic(t, diags, "kebab-case", `"peerList"`)
		assertContainsDiagnostic(t, diags, "kebab-case", `"peerList[0].remoteAs"`)
		assertContainsDiagnostic(t, diags, "kebab-case", `"peerList[0].local_as"`)
		assertContainsDiagnostic(t, diags, "kebab-case", `"peerList[0].-leading"`)
		assertContainsDiagnostic(t, diags, "kebab-case", `"peerList[0].trailing-"`)
	})

	t.Run("missing column-orders field rejected", func(t *testing.T) {
		const cmd = "show commandtest-missing-col"
		registerPluginShapeForTest(t, "ct-missing-col", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"name", "ghost-column"},
		})
		diags := CheckCommandPayloadContract(cmd, []byte(`{"items":[{"name":"edge-1"}]}`))
		assertContainsDiagnostic(t, diags, "column-orders", `"ghost-column"`)
	})

	t.Run("missing address-fields key rejected on tab and doc", func(t *testing.T) {
		const tabCmd = "show commandtest-missing-addr-tab"
		registerPluginShapeForTest(t, "ct-missing-addr-tab", command.PluginShape{
			Command:       tabCmd,
			Shape:         command.ShapeTab,
			Columns:       command.ColumnOrder{"name"},
			AddressFields: []string{"peer-address"},
		})
		assertContainsDiagnostic(t,
			CheckCommandPayloadContract(tabCmd, []byte(`{"items":[{"name":"edge-1"}]}`)),
			"address-fields", `"peer-address"`,
		)

		const docCmd = "show commandtest-missing-addr-doc"
		registerPluginShapeForTest(t, "ct-missing-addr-doc", command.PluginShape{
			Command:       docCmd,
			Shape:         command.ShapeDoc,
			AddressFields: []string{"router-id"},
		})
		assertContainsDiagnostic(t,
			CheckCommandPayloadContract(docCmd, []byte(`{"version":"1.0"}`)),
			"address-fields", `"router-id"`,
		)
	})

	t.Run("pipe alias projecting unemitted field rejected", func(t *testing.T) {
		const cmd = "show commandtest-bad-alias"
		registerPluginShapeForTest(t, "ct-bad-alias", command.PluginShape{
			Command: cmd,
			Shape:   command.ShapeTab,
			Columns: command.ColumnOrder{"name"},
		})
		registerPluginAliasForTest(t, "ct-bad-alias-owner", cmd, command.Alias{
			Name:        "broken-view",
			Description: "Projects an unemitted key",
			Expansion:   "select name missing-alias-field",
		})
		diags := CheckCommandPayloadContract(cmd, []byte(`{"items":[{"name":"edge-1"}]}`))
		assertContainsDiagnostic(t, diags, "pipe alias", `"broken-view"`, `"missing-alias-field"`)
	})

	t.Run("alias projection extractor handles display and Stage 2 select stages", func(t *testing.T) {
		got := projectedFieldsFromExpansion(`match "a | b" | select peer attributes.next-hop | display state | count`)
		want := []string{"peer", "attributes.next-hop", "state"}
		if !slices.Equal(got, want) {
			t.Errorf("projectedFieldsFromExpansion() = %v, want %v", got, want)
		}
	})
}

// VALIDATES: spec-cli-catalog-and-pipe-gates A-2, AC-8 and
// spec-cli-pipe-column-modifiers AC-8 -- Gate 4 exercises the shipped renderers
// (text, table, json, yaml, transpose), confirms transpose is registered in
// pipe_catalog.go, detects broken or empty pipe rendering, and honors
// SkipPipeRender.
// PREVENTS: Gate 4 skipping a shipped renderer or silently ignoring pipe
// renderer errors.
func TestCheckCommandPayloadContractValidatesShippedRenderers(t *testing.T) {
	wantRenderers := []string{"text", "table", "json", "yaml", "transpose"}
	if !slices.Equal(shippedRenderers, wantRenderers) {
		t.Fatalf("shippedRenderers = %v, want %v", shippedRenderers, wantRenderers)
	}

	catalogNames := make(map[string]bool)
	for _, op := range command.PipeOperatorCatalog() {
		catalogNames[op.Name] = true
	}
	for _, name := range shippedRenderers {
		if !catalogNames[name] {
			t.Errorf("shipped renderer %q is not registered in command.PipeOperatorCatalog()", name)
		}
	}
	if !catalogNames["transpose"] {
		t.Errorf("pipe operator %q must be registered in pipe_catalog.go", "transpose")
	}

	ensureBrokenTextRenderer(t)
	ensureEmptyTextRenderer(t)

	const brokenCmd = "show commandtest-broken-render"
	registerPluginShapeForTest(t, "ct-broken-render", command.PluginShape{
		Command: brokenCmd,
		Shape:   command.ShapeDoc,
	})
	brokenPayload := []byte(`{"` + brokenRenderEnvelopeKey + `":{"status":"ok"}}`)
	assertContainsDiagnostic(t,
		CheckCommandPayloadContract(brokenCmd, brokenPayload),
		`pipe renderer "| text"`, "synthetic text renderer failure",
	)
	if diags := CheckCommandPayloadContract(brokenCmd, brokenPayload, payloadContractOptions{SkipPipeRender: true}); len(diags) > 0 {
		t.Errorf("SkipPipeRender: true returned unexpected diagnostics: %v", diags)
	}

	const emptyCmd = "show commandtest-empty-render"
	registerPluginShapeForTest(t, "ct-empty-render", command.PluginShape{
		Command: emptyCmd,
		Shape:   command.ShapeDoc,
	})
	emptyPayload := []byte(`{"` + emptyRenderEnvelopeKey + `":{"status":"ok"}}`)
	assertContainsDiagnostic(t,
		CheckCommandPayloadContract(emptyCmd, emptyPayload),
		`pipe renderer "| text"`, "empty output",
	)
}
