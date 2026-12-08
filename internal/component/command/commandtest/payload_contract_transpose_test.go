// Design: docs/architecture/cli/output-and-pipes.md -- Gate 4 Stage 2 transpose contract tests
// Related: payload_contract.go -- CheckCommandPayloadContract shippedRenderers matrix

package commandtest

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: spec-cli-pipe-column-modifiers AC-8 -- CheckCommandPayloadContract
// includes | transpose alongside | text, | table, | json, and | yaml, passing
// on valid structured and blob payloads and reporting failures when | transpose
// fails or produces empty output on a non-blob command.
// PREVENTS: Stage 2 commands shipping payloads that break | transpose without
// Gate 4 catching the regression.
func TestCheckCommandPayloadContractIncludesTranspose(t *testing.T) {
	wantRenderers := []string{"text", "table", "json", "yaml", "transpose"}
	if !slices.Equal(shippedRenderers, wantRenderers) {
		t.Fatalf("shippedRenderers = %v, want %v", shippedRenderers, wantRenderers)
	}

	const tabCmd = "show commandtest-stage2-tab"
	registerPluginShapeForTest(t, "ct-stage2-tab", command.PluginShape{
		Command: tabCmd,
		Shape:   command.ShapeTab,
		Columns: command.ColumnOrder{"peer", "address", "state"},
	})
	tabPayload := []byte(`{"peers":[{"peer":"edge1","address":"192.0.2.1","state":"established"},{"peer":"edge2","address":"192.0.2.2","state":"active"}]}`)
	if diags := CheckCommandPayloadContract(tabCmd, tabPayload); len(diags) > 0 {
		t.Errorf("unexpected diagnostics for valid tab payload with transpose: %v", diags)
	}

	const blobCmd = "show commandtest-stage2-blob"
	registerPluginShapeForTest(t, "ct-stage2-blob", command.PluginShape{
		Command: blobCmd,
		Shape:   command.ShapeBlob,
	})
	if diags := CheckCommandPayloadContract(blobCmd, []byte(`{"blob":{"encoding":"utf-8","content":""}}`)); len(diags) > 0 {
		t.Errorf("unexpected diagnostics for empty ShapeBlob payload with transpose: %v", diags)
	}

	ensureBrokenTextRenderer(t)
	const brokenCmd = "show commandtest-stage2-broken-transpose"
	registerPluginShapeForTest(t, "ct-stage2-broken-transpose", command.PluginShape{
		Command: brokenCmd,
		Shape:   command.ShapeDoc,
	})
	brokenPayload := []byte(`{"` + brokenRenderEnvelopeKey + `":{"status":"ok"}}`)
	assertContainsDiagnostic(t,
		CheckCommandPayloadContract(brokenCmd, brokenPayload),
		`pipe renderer "| transpose"`, "synthetic text renderer failure",
	)

	ensureEmptyTextRenderer(t)
	const emptyCmd = "show commandtest-stage2-empty-transpose"
	registerPluginShapeForTest(t, "ct-stage2-empty-transpose", command.PluginShape{
		Command: emptyCmd,
		Shape:   command.ShapeDoc,
	})
	emptyPayload := []byte(`{"` + emptyRenderEnvelopeKey + `":{"status":"ok"}}`)
	assertContainsDiagnostic(t,
		CheckCommandPayloadContract(emptyCmd, emptyPayload),
		`pipe renderer "| transpose"`, "empty output",
	)
}
