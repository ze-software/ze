// Design: docs/architecture/cli/output-and-pipes.md — Stage 2 depth summaries and width-aware table rendering tests
// Related: pipe_table.go, pipe_table_layout.go, render_records.go

package command

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: spec-cli-pipe-column-modifiers AC-5 -- default depth limits cap
// multi-row tables at depth 1 and single vertical records at depth 2, compact
// summaries render counts/health/short scalars/empty markers, and | depth <n>
// and | recursive expand deeper levels.
// PREVENTS: nested box-in-box tables inside default multi-row tables or broken
// depth expansion under | depth <n> / | recursive.
func TestPipeTableDepthSummariesAndExpansion(t *testing.T) {
	t.Run("multi-row table defaults to depth 1 summaries", func(t *testing.T) {
		payload := `[
			{
				"peer": "edge1",
				"state": "established",
				"caps": {"asn4": true, "gr": false},
				"limits": {"a": 1, "b": 2, "c": 3, "d": 4},
				"empty-obj": {},
				"empty-arr": [],
				"tags": ["ipv4", "ipv6"],
				"sessions": [
					{"id": 1, "state": "up"},
					{"id": 2, "state": "up"},
					{"id": 3, "state": "down"}
				]
			},
			{
				"peer": "edge2",
				"state": "active",
				"caps": {"asn4": false},
				"limits": {"x": 1},
				"empty-obj": {},
				"empty-arr": [],
				"tags": ["ipv4"],
				"sessions": []
			}
		]`

		got := applyTableStyled(payload, tableStyle{plain: true})
		for _, want := range []string{
			"asn4=true, gr=false",
			"4 fields",
			"0 items",
			"2 items",
			"1 item",
			"3 items (2 up, 1 down)",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("default depth-1 table missing summary %q:\n%s", want, got)
			}
		}
		// Box mode should draw only one outer table (no nested boxes at depth 1).
		boxOut := applyTableStyled(payload, tableStyle{})
		if count := strings.Count(boxOut, "┌"); count != 1 {
			t.Errorf("default depth-1 multi-row box table drew %d boxes, want 1:\n%s", count, boxOut)
		}
		if !strings.Contains(boxOut, " - ") {
			t.Errorf("expected empty object summary '-' in depth-1 cell:\n%s", boxOut)
		}
	})

	t.Run("single vertical record defaults to depth 2", func(t *testing.T) {
		payload := `{
			"peer": "edge1",
			"caps": {
				"asn4": true,
				"deep-obj": {"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4"},
				"deep-list": [{"status": "ok"}, {"status": "ok"}],
				"deep-empty-obj": {},
				"deep-empty-arr": []
			}
		}`

		got := applyTableStyled(payload, tableStyle{})
		// Outer record + depth-1 caps sub-table = 2 boxes; depth-2 fields summarized.
		if count := strings.Count(got, "┌"); count != 2 {
			t.Errorf("default depth-2 single record drew %d boxes, want 2:\n%s", count, got)
		}
		for _, want := range []string{
			"asn4",
			"4 fields",
			"2 items (2 ok)",
			"0 items",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("default depth-2 record missing %q:\n%s", want, got)
			}
		}
	})

	t.Run("depth N and recursive expand nested structures", func(t *testing.T) {
		payload := `{
			"router-id": "192.0.2.254",
			"peers": [
				{"peer": "edge1", "state": "established", "caps": {"asn4": true, "extra": {"m1": 1, "m2": 2, "m3": 3, "m4": 4}}},
				{"peer": "edge2", "state": "idle", "caps": {"asn4": false, "extra": {"m1": 5, "m2": 6, "m3": 7, "m4": 8}}}
			]
		}`

		depth1, errMsg := applyPipesWithOptions(payload, []pipeOp{{kind: pipeDepth, arg: "1"}, {kind: pipeText}}, nil, nil, RenderOptions{})
		if errMsg != "" {
			t.Fatalf("depth 1 error: %s", errMsg)
		}
		if !strings.Contains(depth1, "2 items (1 established, 1 idle)") {
			t.Errorf("depth 1 should summarize peers list:\n%s", depth1)
		}
		if strings.Contains(depth1, "edge1") {
			t.Errorf("depth 1 should not expand peer rows:\n%s", depth1)
		}

		depth2, errMsg := applyPipesWithOptions(payload, []pipeOp{{kind: pipeDepth, arg: "2"}, {kind: pipeTable}}, nil, nil, RenderOptions{})
		if errMsg != "" {
			t.Fatalf("depth 2 error: %s", errMsg)
		}
		// Outer scalar box + peers table box = 2 boxes; caps inside peers summarized.
		if count := strings.Count(depth2, "┌"); count != 2 {
			t.Errorf("depth 2 drew %d boxes, want 2:\n%s", count, depth2)
		}
		if !strings.Contains(depth2, "2 fields") {
			t.Errorf("depth 2 should summarize caps cell as 2 fields:\n%s", depth2)
		}

		depth3, errMsg := applyPipesWithOptions(payload, []pipeOp{{kind: pipeDepth, arg: "3"}, {kind: pipeTable}}, nil, nil, RenderOptions{})
		if errMsg != "" {
			t.Fatalf("depth 3 error: %s", errMsg)
		}
		// Outer scalar box + peers box + 2 caps boxes = 4 boxes; extra still summarized.
		if count := strings.Count(depth3, "┌"); count != 4 {
			t.Errorf("depth 3 drew %d boxes, want 4:\n%s", count, depth3)
		}
		if !strings.Contains(depth3, "4 fields") {
			t.Errorf("depth 3 should summarize depth-3 extra object as 4 fields:\n%s", depth3)
		}

		rec, errMsg := applyPipesWithOptions(payload, []pipeOp{{kind: pipeRecursive}, {kind: pipeTable}}, nil, nil, RenderOptions{})
		if errMsg != "" {
			t.Fatalf("recursive error: %s", errMsg)
		}
		// Outer scalar + peers + 2 caps + 2 extra = 6 boxes.
		if count := strings.Count(rec, "┌"); count != 6 {
			t.Errorf("recursive drew %d boxes, want 6:\n%s", count, rec)
		}
		if !strings.Contains(rec, "m4") {
			t.Errorf("recursive should expand deepest field m4:\n%s", rec)
		}
	})

	t.Run("map-of-maps summarizes nested cells at default depth 1", func(t *testing.T) {
		payload := `{
			"192.0.2.1": {"state": "established", "caps": {"a": 1, "b": 2, "c": 3, "d": 4}},
			"192.0.2.2": {"state": "idle", "caps": {"a": 1, "b": 2, "c": 3, "d": 4}}
		}`
		defaultOut := applyTableStyled(payload, tableStyle{})
		if count := strings.Count(defaultOut, "┌"); count != 1 {
			t.Errorf("default map-of-maps drew %d boxes, want 1:\n%s", count, defaultOut)
		}
		if !strings.Contains(defaultOut, "4 fields") {
			t.Errorf("default map-of-maps should summarize nested caps:\n%s", defaultOut)
		}

		expanded := applyTableStyled(payload, tableStyle{maxDepth: 2})
		if count := strings.Count(expanded, "┌"); count != 3 {
			t.Errorf("depth-2 map-of-maps drew %d boxes, want 3:\n%s", count, expanded)
		}
	})
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-6, Choice C-1(a) -- width-aware
// auto-fitting picks horizontal when it fits (or width==0), auto-transposes
// when horizontal overflows and transposed fits, falls back to stacked vertical
// blocks when both overflow (including narrow width 10), and honors explicit
// | transpose (with horizontal banding), | vertical, and | wide.
// PREVENTS: broken horizontal wrapping, panics on narrow widths, or ignored
// orientation modifiers.
func TestPipeTableWidthAutoFitAndOrientations(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"},
		ColumnOrder{"peer", "address", "remote-as", "state", "uptime", "description"},
	)

	payload := `{"peers":[
		{"peer":"edge1","address":"192.0.2.1","remote-as":65001,"state":"established","uptime":"4d02h","description":"transit-primary"},
		{"peer":"edge2","address":"192.0.2.2","remote-as":65002,"state":"active","uptime":"1d11h","description":"transit-backup"}
	]}`

	render := func(pipe string, opts RenderOptions) string {
		t.Helper()
		_, format, prepErr := ProcessPipesDefaultFormatResultWithOptions("show test peers"+pipe, "", opts)
		if prepErr != "" {
			t.Fatalf("prepare %q: %s", pipe, prepErr)
		}
		out, pipeErr := format(payload)
		if pipeErr != "" {
			t.Fatalf("apply %q: %s", pipe, pipeErr)
		}
		return out
	}

	t.Run("width 0 stays unbounded horizontal (Choice C-1(a))", func(t *testing.T) {
		out := render(" | text", RenderOptions{Width: 0})
		firstLine, _, _ := strings.Cut(out, "\n")
		if got := strings.Fields(firstLine); !slices.Equal(got, []string{"peer", "address", "remote-as", "state", "uptime", "description"}) {
			t.Errorf("width=0 header = %v, want horizontal columns", got)
		}
	})

	t.Run("wide width fits horizontal columns", func(t *testing.T) {
		out := render(" | text", RenderOptions{Width: 120})
		firstLine, _, _ := strings.Cut(out, "\n")
		if got := strings.Fields(firstLine); !slices.Equal(got, []string{"peer", "address", "remote-as", "state", "uptime", "description"}) {
			t.Errorf("width=120 header = %v, want horizontal columns", got)
		}
		assertMaxVisualWidth(t, out, 120)
	})

	t.Run("medium width auto-transposes when horizontal overflows and transposed fits", func(t *testing.T) {
		// Horizontal width in plain mode is ~68 cols; transposed width for 2 items is ~45 cols.
		out := render(" | text", RenderOptions{Width: 55})
		firstLine, _, _ := strings.Cut(out, "\n")
		if got := strings.Fields(firstLine); !slices.Equal(got, []string{"peer", "edge1", "edge2"}) {
			t.Errorf("width=55 first line = %v, want transposed [peer edge1 edge2]:\n%s", got, out)
		}
		assertMaxVisualWidth(t, out, 55)
	})

	t.Run("narrow width falls back to stacked vertical blocks", func(t *testing.T) {
		out := render(" | text", RenderOptions{Width: 32})
		blocks := strings.Split(strings.TrimRight(out, "\n"), "\n\n")
		if len(blocks) != 2 {
			t.Fatalf("width=32 expected 2 stacked vertical blocks, got %d:\n%s", len(blocks), out)
		}
		if !strings.Contains(blocks[0], "edge1") || strings.Contains(blocks[0], "edge2") {
			t.Errorf("first vertical block should hold only edge1:\n%s", blocks[0])
		}
		if !strings.Contains(blocks[1], "edge2") || strings.Contains(blocks[1], "edge1") {
			t.Errorf("second vertical block should hold only edge2:\n%s", blocks[1])
		}
	})

	t.Run("a long value wraps under itself in vertical blocks and single records", func(t *testing.T) {
		const why = "Pre-built widgets, text input and viewport among them, for the interactive screens."
		const link = "https://example.net/a-path/longer/than/the/room/left/for/it"
		row := `{"peer":"edge1","description":"` + why + `","address":"` + link + `"}`
		for name, payload := range map[string]string{
			"vertical blocks": `{"peers":[` + row + `,` + row + `]}`,
			"single record":   row,
		} {
			_, format, prepErr := ProcessPipesDefaultFormatResultWithOptions("show test peers | text", "", RenderOptions{Width: 50})
			if prepErr != "" {
				t.Fatalf("%s: prepare: %s", name, prepErr)
			}
			out, pipeErr := format(payload)
			if pipeErr != "" {
				t.Fatalf("%s: apply: %s", name, pipeErr)
			}
			if !strings.Contains(out, link) {
				t.Errorf("%s: the long word was cut:\n%s", name, out)
			}
			assertMaxVisualWidth(t, strings.ReplaceAll(out, link, ""), 50)
			if !strings.Contains(out, "\n             ") {
				t.Errorf("%s: wrapped lines are not aligned under the value:\n%s", name, out)
			}
			if !strings.Contains(strings.Join(strings.Fields(out), " "), why) {
				t.Errorf("%s: wrapping lost words:\n%s", name, out)
			}
		}
	})

	t.Run("very narrow width 10 boundary degrades cleanly without panic or hang", func(t *testing.T) {
		for _, pipe := range []string{" | text", " | table", " | transpose | text", " | transpose | table", " | vertical | text"} {
			out := render(pipe, RenderOptions{Width: 10})
			if !strings.Contains(out, "edge1") || !strings.Contains(out, "edge2") {
				t.Errorf("%q at width=10 dropped data:\n%s", pipe, out)
			}
		}
	})

	t.Run("explicit transpose bands items when wider than terminal width", func(t *testing.T) {
		fourPeers := `{"peers":[
			{"peer":"edge1","address":"192.0.2.1","state":"established"},
			{"peer":"edge2","address":"192.0.2.2","state":"established"},
			{"peer":"edge3","address":"192.0.2.3","state":"active"},
			{"peer":"edge4","address":"192.0.2.4","state":"idle"}
		]}`
		_, format, prepErr := ProcessPipesDefaultFormatResultWithOptions("show test peers | transpose | text", "", RenderOptions{Width: 38})
		if prepErr != "" {
			t.Fatalf("prepare banded transpose: %s", prepErr)
		}
		out, pipeErr := format(fourPeers)
		if pipeErr != "" {
			t.Fatalf("apply banded transpose: %s", pipeErr)
		}
		bands := strings.Split(strings.TrimRight(out, "\n"), "\n\n")
		if len(bands) != 2 {
			t.Fatalf("expected 2 transposed bands at width=38, got %d:\n%s", len(bands), out)
		}
		assertMaxVisualWidth(t, out, 38)
		if !strings.Contains(bands[0], "edge1") || !strings.Contains(bands[0], "edge2") {
			t.Errorf("band 1 missing edge1/edge2:\n%s", bands[0])
		}
		if !strings.Contains(bands[1], "edge3") || !strings.Contains(bands[1], "edge4") {
			t.Errorf("band 2 missing edge3/edge4:\n%s", bands[1])
		}

		// With width == 0, explicit transpose renders all 4 items in one band.
		_, formatWide, prepErr := ProcessPipesDefaultFormatResultWithOptions("show test peers | transpose | text", "", RenderOptions{Width: 0})
		if prepErr != "" {
			t.Fatalf("prepare unbounded transpose: %s", prepErr)
		}
		unbounded, pipeErr := formatWide(fourPeers)
		if pipeErr != "" {
			t.Fatalf("apply unbounded transpose: %s", pipeErr)
		}
		if strings.Contains(strings.TrimRight(unbounded, "\n"), "\n\n") {
			t.Errorf("unbounded transpose should not split bands:\n%s", unbounded)
		}
		firstLine, _, _ := strings.Cut(unbounded, "\n")
		if got := strings.Fields(firstLine); !slices.Equal(got, []string{"peer", "edge1", "edge2", "edge3", "edge4"}) {
			t.Errorf("unbounded transpose header = %v", got)
		}
	})

	t.Run("explicit vertical forces stacked blocks even at wide width", func(t *testing.T) {
		out := render(" | vertical | table", RenderOptions{Width: 200})
		if count := strings.Count(out, "┌"); count != 2 {
			t.Errorf("| vertical | table drew %d boxes, want 2:\n%s", count, out)
		}
		if strings.Contains(out, "├") {
			t.Errorf("| vertical | table should not draw columnar header separator:\n%s", out)
		}
	})

	t.Run("explicit wide forces horizontal columns even at narrow width", func(t *testing.T) {
		out := render(" | wide | text", RenderOptions{Width: 25})
		firstLine, _, _ := strings.Cut(out, "\n")
		if got := strings.Fields(firstLine); !slices.Equal(got, []string{"peer", "address", "remote-as", "state", "uptime", "description"}) {
			t.Errorf("| wide at width=25 header = %v, want horizontal columns:\n%s", got, out)
		}
	})

	t.Run("map-of-maps supports auto-transpose, banded transpose, vertical, and wide", func(t *testing.T) {
		mapPayload := `{
			"192.0.2.1":{"remote-as":65001,"state":"established","uptime":"4d02h","description":"transit-primary"},
			"192.0.2.2":{"remote-as":65002,"state":"active","uptime":"1d11h","description":"transit-backup"}
		}`
		transposed := applyTableStyled(mapPayload, tableStyle{plain: true, width: 52})
		firstLine, _, _ := strings.Cut(transposed, "\n")
		if got := strings.Fields(firstLine); !slices.Equal(got, []string{"192.0.2.1", "192.0.2.2"}) {
			t.Errorf("map-of-maps auto-transpose first line = %v:\n%s", got, transposed)
		}

		vertical := applyTableStyled(mapPayload, tableStyle{plain: true, orientation: OrientationVertical})
		if !strings.Contains(vertical, "192.0.2.1:\n") || !strings.Contains(vertical, "\n\n192.0.2.2:\n") {
			t.Errorf("map-of-maps vertical missing parent headings:\n%s", vertical)
		}

		wide := applyTableStyled(mapPayload, tableStyle{plain: true, width: 20, orientation: OrientationWide})
		wideFirst, _, _ := strings.Cut(wide, "\n")
		if !strings.Contains(wideFirst, "description") || !strings.Contains(wideFirst, "uptime") {
			t.Errorf("map-of-maps wide did not keep horizontal headers:\n%s", wide)
		}
	})
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-6, R-5 -- displayWidth ignores
// ANSI SGR escape sequences and measures UTF-8 / wide characters accurately so
// table borders and width-fitting stay aligned.
// PREVENTS: ANSI escape bytes inflating column widths and causing misaligned
// borders or premature wrapping.
func TestDisplayWidthANSIAndUTF8(t *testing.T) {
	colored := "\x1b[32mestablished\x1b[0m"
	if got := displayWidth(colored); got != len("established") {
		t.Errorf("displayWidth(%q) = %d, want %d", colored, got, len("established"))
	}
	if got := displayWidth("réseau"); got != 6 {
		t.Errorf("displayWidth(réseau) = %d, want 6", got)
	}
	if got := displayWidth("日本"); got != 4 {
		t.Errorf("displayWidth(日本) = %d, want 4", got)
	}

	payload := `[
		{"peer":"\u001b[32medge1\u001b[0m","note":"réseau"},
		{"peer":"edge2","note":"日本"}
	]`
	boxOut := applyTableStyled(payload, tableStyle{})
	lines := strings.Split(strings.TrimRight(boxOut, "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 box lines, got %d:\n%s", len(lines), boxOut)
	}
	wantWidth := displayWidth(lines[0])
	for i, line := range lines[1:] {
		if got := displayWidth(line); got != wantWidth {
			t.Errorf("line %d visual width %d != header visual width %d:\n%s", i+1, got, wantWidth, boxOut)
		}
	}
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-5, AC-6 -- RenderRecordsWithOptions
// applies terminal width, nesting depth (including declared depth overrides),
// answerReplaced shape reset, and orientation modifiers on streamed answers while
// leaving structured formats byte-identical across widths and depths.
// PREVENTS: streamed SSH exec answers ignoring width/depth/orientation options
// or altering structured formats.
func TestRenderRecordsWithOptionsWidthDepthAndOrientation(t *testing.T) {
	const (
		cmdDepth = "show test stream-depth"
		cmdGet   = "show test stream-get"
	)
	RegisterPipeFilters([]string{cmdDepth}, PipeFilter{Name: "depth", Argument: ArgCount, Description: "Expand depth"})
	RegisterShape([]string{cmdGet}, ShapeDoc)
	RegisterPipeFilters([]string{cmdGet}, PipeFilter{Name: "get", Argument: ArgText, Description: "Zoom branch"})
	t.Cleanup(func() {
		ResetPipeFiltersForTest()
		ResetShapesForTest()
	})

	makeRows := func() []rpc.Record {
		return []rpc.Record{
			{Item: json.RawMessage(`{"peer":"edge1","address":"192.0.2.1","remote-as":65001,"state":"established","caps":{"asn4":true,"gr":true,"mp":true,"rr":true}}`)},
			{Item: json.RawMessage(`{"peer":"edge2","address":"192.0.2.2","remote-as":65002,"state":"active","caps":{"asn4":false,"gr":false,"mp":true,"rr":false}}`)},
		}
	}

	t.Run("declared depth override preserves renderDepth in RenderRecordsWithOptions", func(t *testing.T) {
		var bufDefault, bufDepth2 bytes.Buffer
		if _, err := RenderRecordsWithOptions(&bufDefault, cmdDepth+" | table", "", "peers", nil, slices.Values(makeRows()), RenderOptions{}); err != nil {
			t.Fatalf("default RenderRecordsWithOptions: %v", err)
		}
		if count := strings.Count(bufDefault.String(), "┌"); count != 1 {
			t.Errorf("default streamed table drew %d boxes, want 1:\n%s", count, bufDefault.String())
		}
		if !strings.Contains(bufDefault.String(), "4 fields") {
			t.Errorf("default streamed table should summarize caps:\n%s", bufDefault.String())
		}

		if _, err := RenderRecordsWithOptions(&bufDepth2, cmdDepth+" | depth 2 | table", "", "peers", nil, slices.Values(makeRows()), RenderOptions{}); err != nil {
			t.Fatalf("depth 2 RenderRecordsWithOptions: %v", err)
		}
		if count := strings.Count(bufDepth2.String(), "┌"); count != 3 {
			t.Errorf("declared depth 2 streamed table drew %d boxes, want 3:\n%s", count, bufDepth2.String())
		}
	})

	t.Run("declared get allows downstream row ops and orientation in RenderRecordsWithOptions", func(t *testing.T) {
		var buf bytes.Buffer
		_, err := RenderRecordsWithOptions(
			&buf,
			cmdGet+" | get peers | where state == established | vertical | text",
			"", "peers", nil, slices.Values(makeRows()),
			RenderOptions{Width: 120},
		)
		if err != nil {
			t.Fatalf("RenderRecordsWithOptions after declared get: %v", err)
		}
		if !strings.Contains(buf.String(), "edge1") || strings.Contains(buf.String(), "edge2") {
			t.Errorf("filtered streamed output unexpected:\n%s", buf.String())
		}
	})

	t.Run("width auto-transpose and vertical fallback apply on streamed records", func(t *testing.T) {
		var bufAuto, bufNarrow bytes.Buffer
		if _, err := RenderRecordsWithOptions(&bufAuto, "show test stream-peers | text", "", "peers", nil, slices.Values(makeRows()), RenderOptions{Width: 46}); err != nil {
			t.Fatalf("auto-transpose RenderRecordsWithOptions: %v", err)
		}
		firstLine, _, _ := strings.Cut(bufAuto.String(), "\n")
		if !strings.Contains(firstLine, "192.0.2.1") || !strings.Contains(firstLine, "192.0.2.2") {
			t.Errorf("width=46 streamed output should auto-transpose:\n%s", bufAuto.String())
		}

		if _, err := RenderRecordsWithOptions(&bufNarrow, "show test stream-peers | text", "", "peers", nil, slices.Values(makeRows()), RenderOptions{Width: 25}); err != nil {
			t.Fatalf("vertical fallback RenderRecordsWithOptions: %v", err)
		}
		blocks := strings.Split(strings.TrimRight(bufNarrow.String(), "\n"), "\n\n")
		if len(blocks) != 2 {
			t.Errorf("width=25 streamed output expected 2 vertical blocks, got %d:\n%s", len(blocks), bufNarrow.String())
		}
	})

	t.Run("structured formats remain byte-identical across widths, depths, and orientations", func(t *testing.T) {
		payload := `{"router-id":"192.0.2.254","peers":[{"peer":"edge1","address":"192.0.2.1","caps":{"asn4":true,"gr":false,"mp":true,"rr":true}},{"peer":"edge2","address":"192.0.2.2","caps":{"asn4":false}}]}`
		optionSets := []RenderOptions{
			{},
			{Width: 10, MaxDepth: 1, Orientation: OrientationVertical},
			{Width: 45, MaxDepth: 2, Orientation: OrientationTranspose},
			{Width: 200, MaxDepth: RenderDepthRecursive, Orientation: OrientationWide},
		}

		for _, formatOp := range []string{"json", "yaml", "ndjson", "raw"} {
			var baseline string
			for i, opts := range optionSets {
				_, fn, prepErr := ProcessPipesDefaultFormatResultWithOptions("show test inv | "+formatOp, "", opts)
				if prepErr != "" {
					t.Fatalf("prepare %s: %s", formatOp, prepErr)
				}
				got, pipeErr := fn(payload)
				if pipeErr != "" {
					t.Fatalf("apply %s: %s", formatOp, pipeErr)
				}
				if i == 0 {
					baseline = got
					continue
				}
				if got != baseline {
					t.Errorf("document %s differed under opts %+v:\ngot:\n%s\nwant:\n%s", formatOp, opts, got, baseline)
				}
			}

			var streamBaseline string
			for i, opts := range optionSets {
				var buf bytes.Buffer
				if _, err := RenderRecordsWithOptions(&buf, "show test inv | "+formatOp, "", "peers", nil, slices.Values(makeRows()), opts); err != nil {
					t.Fatalf("stream %s opts %+v: %v", formatOp, opts, err)
				}
				if i == 0 {
					streamBaseline = buf.String()
					continue
				}
				if buf.String() != streamBaseline {
					t.Errorf("stream %s differed under opts %+v:\ngot:\n%s\nwant:\n%s", formatOp, opts, buf.String(), streamBaseline)
				}
			}
		}
	})
}

func assertMaxVisualWidth(t *testing.T, rendered string, maxWidth int) {
	t.Helper()
	for line := range strings.SplitSeq(strings.TrimRight(rendered, "\n"), "\n") {
		if got := displayWidth(line); got > maxWidth {
			t.Errorf("line visual width %d exceeds %d: %q\nfull output:\n%s", got, maxWidth, line, rendered)
		}
	}
}
