// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: validated_span.go — the lines of the validated text a view under a path prints
// Related: model_render.go — validationLineMapping, setViewportData
// Related: model_change_view_hint_test.go — the root change view

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// viewHint is the message of the one validation issue hintedRows places.
const viewHint = "check this statement"

// peerStatement is a line the screen prints once per peer of the fixtures.
const peerStatement = "timer receive-hold-time 90"

// lineOfStatement answers the 1-based line of text whose statement is
// statement, the nth such line counted from 0.
func lineOfStatement(t *testing.T, text, statement string, nth int) int {
	t.Helper()
	seen := 0
	for i, line := range splitDiffLines(text) {
		if strings.TrimSpace(line) != statement {
			continue
		}
		if seen == nth {
			return i + 1
		}
		seen++
	}
	require.Failf(t, "no such line", "the text prints no line %q number %d:\n%s", statement, nth+1, text)
	return 0
}

// hintedRows draws the view at path while one validation error is pending on
// line of the validated text, and answers the rows that show its hint.
func hintedRows(t *testing.T, m *Model, path []string, line int) []string {
	t.Helper()
	m.validationErrors = []ConfigValidationError{{Line: line, Message: viewHint}}
	m.showHints = true
	view := m.configViewAtPath(path)
	require.NoError(t, view.renderError)
	m.setViewportData(*view)
	var rows []string
	for row := range strings.SplitSeq(m.viewportContent, "\n") {
		if strings.Contains(row, viewHint) {
			rows = append(rows, row)
		}
	}
	return rows
}

// spanModel answers a model over committed, written to a file of its own.
func spanModel(t *testing.T, committed string) Model {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(committed), 0o600))
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // test cleanup
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	m.width, m.height = 100, 40
	return m
}

// TestViewUnderAPathPlacesTheHintOnItsStatement checks a view inside a
// context while a validation issue is pending.
//
// VALIDATES: the view under `bgp` shows the hint of the root's second line on
// its first row, which is that line's statement; the view under `bgp peer
// peer1` shows the hint of a line of the peer on that statement's row, and no
// hint of a line outside the peer.
// PREVENTS: the hint of the root's second line drawn on the second row of the
// context, which is another statement (a nil line map reads the two
// numberings as one).
func TestViewUnderAPathPlacesTheHintOnItsStatement(t *testing.T) {
	m, _ := topTestModel(t)
	validated := m.editor.ContentAtPath(nil)
	lines := splitDiffLines(validated)
	require.GreaterOrEqual(t, len(lines), 2)
	require.Equal(t, "bgp {", lines[0], "the validated text opens bgp on its first line:\n%s", validated)
	second := strings.TrimSpace(lines[1])

	hinted := hintedRows(t, &m, []string{"bgp"}, 2)
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], second)
	shown := strings.Split(m.viewportContent, "\n")
	require.GreaterOrEqual(t, len(shown), 2, "the context prints a second row:\n%s", m.viewportContent)
	assert.Contains(t, shown[0], viewHint, "root line 2 is the first row of the context")
	assert.NotContains(t, shown[1], viewHint, "the second row of the context is another statement")

	peer := []string{"bgp", "peer", "peer1"}
	assert.Empty(t, hintedRows(t, &m, peer, 2), "root line 2 is outside the peer:\n%s", m.viewportContent)
	assert.NotNil(t, m.configViewAtPath(peer).lineMapping, "a nil map would read root lines as the context's rows")

	hinted = hintedRows(t, &m, peer, lineOfStatement(t, validated, peerStatement, 0))
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], peerStatement)
}

// TestContextHeaderHintIsNotShownInItsOwnView checks the hint on the line
// that opens a context.
//
// VALIDATES: an issue on `peer peer1 {` shows on that row in the view of the
// bare list `bgp peer`, which prints the header, and on no row of the view
// under `bgp peer peer1`, which starts after it.
// PREVENTS: the header's hint drawn on the first statement of the peer, as if
// that statement were at fault.
func TestContextHeaderHintIsNotShownInItsOwnView(t *testing.T) {
	m, _ := topTestModel(t)
	validated := m.editor.ContentAtPath(nil)
	const header = "peer peer1 {"
	line := lineOfStatement(t, validated, header, 0)

	hinted := hintedRows(t, &m, []string{"bgp", "peer"}, line)
	require.Len(t, hinted, 1, "the bare list prints the header:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], header)

	assert.Empty(t, hintedRows(t, &m, []string{"bgp", "peer", "peer1"}, line),
		"the peer's own view starts after its header:\n%s", m.viewportContent)
}

// TestBareListAndLeafViewsPlaceTheHint checks the two views a path draws
// when it does not end on a block.
//
// VALIDATES: `show bgp peer` shows the hint of a statement inside an entry
// on that statement's row; a path that ends on a leaf shows the hint of the
// leaf's line on its one row.
// PREVENTS: a bare list or a leaf view answering no hint because the path
// reaches no block of its own.
func TestBareListAndLeafViewsPlaceTheHint(t *testing.T) {
	m, _ := topTestModel(t)
	validated := m.editor.ContentAtPath(nil)

	hinted := hintedRows(t, &m, []string{"bgp", "peer"}, lineOfStatement(t, validated, peerStatement, 0))
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], peerStatement)

	const routerID = "router-id 1.2.3.4"
	hinted = hintedRows(t, &m, []string{"bgp", "router-id"}, lineOfStatement(t, validated, routerID, 0))
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], routerID)
}

// TestFoldedContextPlacesTheHint checks a view whose context the screen
// folds onto its one statement's line.
//
// VALIDATES: under `bgp peer peer1 timer`, written `timer receive-hold-time
// 90` on one line, the view's one row shows the hint of that line; so does
// the leaf path below it, and the container `asn` inside the block `session`.
// PREVENTS: a folded context answering no hint because the parser kept no
// record of a block written without braces.
func TestFoldedContextPlacesTheHint(t *testing.T) {
	m, _ := topTestModel(t)
	validated := m.editor.ContentAtPath(nil)
	peer := []string{"bgp", "peer", "peer1"}

	for _, tc := range []struct {
		name string
		path []string
		line string // the folded line of the validated text
		row  string // the view's row
	}{
		{"a container folded onto its leaf", append(append([]string{}, peer...), "timer"), peerStatement, "receive-hold-time 90"},
		{"the leaf of a folded container", append(append([]string{}, peer...), "timer", "receive-hold-time"), peerStatement, "receive-hold-time 90"},
		{"a folded container inside a block", append(append([]string{}, peer...), "session", "asn"), "asn remote 65001", "remote 65001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hinted := hintedRows(t, &m, tc.path, lineOfStatement(t, validated, tc.line, 0))
			require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
			assert.Contains(t, hinted[0], tc.row)
			assert.Len(t, splitDiffLines(m.viewportContent), 1, "the folded context prints one row:\n%s", m.viewportContent)
		})
	}
}

// changedRoutes is testValidBGPConfigWithPeer with two static routes whose
// next hops TestChangeViewUnderAPathPlacesTheHint sets as a pending change.
const changedRoutes = testValidBGPConfigWithPeer + `
static {
  table default {
    route 0.0.0.0/0 {
      next { }
    }
    route 10.0.0.0/8 {
      next { }
    }
  }
}
`

// TestChangeViewUnderAPathPlacesTheHint checks the view under a path while a
// change is pending, with the change gutter off and on.
//
// VALIDATES: with the gutter off the view prints the screen's text and the
// hint sits on the line the validator numbered; with it on the view prints
// full blocks and the hint sits once, on the full-block row of the statement
// that line ends on, and no row is a short form the screen folds: `next hop
// 10.104.1.254` opens into `hop 10.104.1.254 {`, the key-only `hop
// 192.0.2.2` into `hop 192.0.2.2 {`. A container whose one statement is a
// leaf, `timer receive-hold-time 180`, is one line in both prints (the file
// form keeps it on its line too), and carries the hint in both.
// PREVENTS: the gutter's rows, numbered against the full blocks, read through
// the map of the screen's text, which puts the hint on another row or loses
// it.
func TestChangeViewUnderAPathPlacesTheHint(t *testing.T) {
	m := spanModel(t, changedRoutes)
	for _, line := range []string{
		"set static table default route 0.0.0.0/0 next hop address 10.104.1.254",
		"set static table default route 10.0.0.0/8 next hop address 192.0.2.1",
		"set static table default route 10.0.0.0/8 next hop address 192.0.2.2",
		"set bgp peer peer1 timer receive-hold-time 180",
	} {
		_, err := m.dispatchCommand(line)
		require.NoError(t, err, "setup line %q", line)
	}
	validated := m.editor.ContentAtPath(nil)

	for _, tc := range []struct {
		name  string
		path  []string
		short string // the screen's line, which the validator numbers
		full  string // the change view's row the hint belongs on
	}{
		{
			"a container holding one key-only entry",
			[]string{"static", "table", "default", "route", "0.0.0.0/0"},
			"next hop 10.104.1.254", "hop 10.104.1.254 {",
		},
		{
			"a key-only entry beside another",
			[]string{"static", "table", "default", "route", "10.0.0.0/8"},
			"hop 192.0.2.2", "hop 192.0.2.2 {",
		},
		{
			"a container holding one leaf",
			[]string{"bgp", "peer", "peer1"},
			"timer receive-hold-time 180", "timer receive-hold-time 180",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := lineOfStatement(t, validated, tc.short, 0)

			m.editor.setDiffGutter(false)
			hinted := hintedRows(t, &m, tc.path, line)
			require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
			assert.Contains(t, hinted[0], tc.short)

			m.editor.setDiffGutter(true)
			hinted = hintedRows(t, &m, tc.path, line)
			require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
			assert.Contains(t, hinted[0], tc.full)
			if tc.full == tc.short {
				return // The file form prints this statement as the screen does.
			}
			for row := range strings.SplitSeq(m.viewportContent, "\n") {
				statement := strings.TrimSpace(strings.TrimLeft(row, "+-~* "))
				assert.NotEqual(t, tc.short, statement, "the change view prints no short form:\n%s", m.viewportContent)
			}
		})
	}
}

// TestRefusedValuePlacesTheParserHint checks a candidate holding a value the
// config parser refuses, written through the API writer the fixture of
// test/editor/validation/error-display.et uses, which leaves the value to
// commit-time validation.
//
// VALIDATES: the parser refuses the validated text; the validator's issue
// names the line of `timer receive-hold-time 1`; the view under `bgp peer
// peer1` and the view of the folded container `timer` show that issue's hint
// once, on that statement's row.
// PREVENTS: a view under a path that places no hint because the text it is
// placed in is read back with a parser that refuses the very value the hint
// is about.
func TestRefusedValuePlacesTheParserHint(t *testing.T) {
	m, _ := topTestModel(t)
	peer := []string{"bgp", "peer", "peer1"}
	timer := []string{"bgp", "peer", "peer1", "timer"}
	require.NoError(t, m.editor.SetValue(timer, "receive-hold-time", "1"))
	validated := m.editor.ContentAtPath(nil)
	_, err := config.NewParser(m.editor.schema).Parse(validated)
	require.Error(t, err, "the parser refuses the candidate's text:\n%s", validated)

	m.runValidation()
	const statement = "timer receive-hold-time 1"
	lines := splitDiffLines(validated)
	line := 0
	for _, issue := range m.validationErrors {
		if issue.Line < 1 {
			continue
		}
		if issue.Line > len(lines) {
			continue
		}
		if strings.TrimSpace(lines[issue.Line-1]) == statement {
			line = issue.Line
		}
	}
	require.NotZero(t, line, "the validator names the line of %q: %+v\n%s", statement, m.validationErrors, validated)

	hinted := hintedRows(t, &m, peer, line)
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], statement)

	hinted = hintedRows(t, &m, timer, line)
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], "receive-hold-time 1")
}

// TestUnplaceableViewUnderAPathPlacesNoHint checks a view under a path whose
// rows the editor cannot find in the validated text: a flex block, which the
// parser does not read statement by statement, holding two statements, so it
// is not a container folded onto its one statement's line either. (A
// freeform body would not do: the view under its path prints no row.)
//
// VALIDATES: with an issue pending on the second line of the validated text,
// the two-row view under the flex root carries an empty line map, not nil,
// and shows no hint, with the change gutter off and on.
// PREVENTS: Model.validationLinePlacer answering nil for a view it cannot
// place (its `!placed` branch): nil reads the view's rows as the validated
// text's lines, so the view's second row would carry the hint of the root's
// second line, another statement. With the gutter on, a nil map of the full
// blocks leaves the gutter's own row numbers uncomposed, with the same
// result.
func TestUnplaceableViewUnderAPathPlacesNoHint(t *testing.T) {
	m, _ := topTestModel(t)
	const root = "span-flex"
	m.editor.schema.Define(root, config.Flex(
		config.Field("first", config.Leaf(config.TypeString)),
		config.Field("second", config.Leaf(config.TypeString)),
	))
	loaded, err := m.editor.ParseLoad("span-flex {\n\tfirst x\n\tsecond y\n}\n", nil)
	require.NoError(t, err)
	require.NoError(t, m.editor.LoadMerge(nil, loaded))
	path := []string{root}
	_, placed := m.editor.validatedSpanAt(m.editor.ContentAtPath(nil), path)
	require.False(t, placed, "a flex block is not placed:\n%s", m.editor.ContentAtPath(nil))

	for _, gutter := range []bool{false, true} {
		m.editor.setDiffGutter(gutter)
		m.validationErrors = []ConfigValidationError{{Line: 2, Message: viewHint}}
		m.showHints = true
		view := m.configViewAtPath(path)
		require.NoError(t, view.renderError)
		require.GreaterOrEqual(t, len(splitDiffLines(view.content)), 2, "the view prints a second row:\n%s", view.content)
		assert.NotNil(t, view.lineMapping, "gutter %v: a view under a path names its rows as unplaced", gutter)
		assert.Empty(t, view.lineMapping, "gutter %v", gutter)

		m.setViewportData(*view)
		assert.NotContains(t, m.viewportContent, viewHint, "gutter %v: the view places no hint", gutter)
	}
}

// twinPeers is a configuration with two entries written `peer edge`, the
// first deactivated, whose bodies are the same lines.
const twinPeers = `bgp {
  router-id 1.2.3.4
  session {
    asn {
      local 65000
    }
  }
  inactive: peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 90; }
  }
  peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 90; }
  }
}`

// TestTwinContextsShowTheHintInOneOnly checks two entries written under one
// key, whose blocks print the same lines.
//
// VALIDATES: an issue on a line of the deactivated twin shows in the view
// under `bgp peer edge` and not under `bgp peer edge#1`, and an issue on the
// same statement of the active entry shows under `bgp peer edge#1` only.
// PREVENTS: a view found by searching the validated text for its rows, or by
// the key as written, taking the hint of its twin.
func TestTwinContextsShowTheHintInOneOnly(t *testing.T) {
	m := spanModel(t, twinPeers)
	require.Equal(t, []string{"edge", "edge#1"}, m.editor.tree.GetContainer("bgp").ListKeysAsPrinted("peer"))
	validated := m.editor.ContentAtPath(nil)
	twin := []string{"bgp", "peer", "edge"}
	active := []string{"bgp", "peer", "edge#1"}

	first := lineOfStatement(t, validated, peerStatement, 0)
	hinted := hintedRows(t, &m, twin, first)
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], peerStatement)
	assert.Empty(t, hintedRows(t, &m, active, first), "the line belongs to the twin:\n%s", m.viewportContent)

	second := lineOfStatement(t, validated, peerStatement, 1)
	hinted = hintedRows(t, &m, active, second)
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], peerStatement)
	assert.Empty(t, hintedRows(t, &m, twin, second), "the line belongs to the active entry:\n%s", m.viewportContent)
}

// TestSurvivingTwinKeepsItsHint checks the entry left after its twin was
// deleted.
//
// VALIDATES: the candidate still stores the survivor as `edge#1`, the text
// read back from the validated text stores it as `edge`, and the view under
// `bgp peer edge#1` shows the hint of its statement.
// PREVENTS: the view looked up in the read-back tree by its storage key,
// which names no entry there, so the survivor shows no hint.
func TestSurvivingTwinKeepsItsHint(t *testing.T) {
	m := spanModel(t, twinPeers)
	bgp := m.editor.tree.GetContainer("bgp")
	require.NotNil(t, bgp.RemoveListEntry("peer", "edge"))
	require.Equal(t, []string{"edge#1"}, bgp.ListKeysAsPrinted("peer"), "the survivor keeps its generated key")
	validated := m.editor.ContentAtPath(nil)

	hinted := hintedRows(t, &m, []string{"bgp", "peer", "edge#1"}, lineOfStatement(t, validated, peerStatement, 0))
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], peerStatement)
}

// TestHeadCommentInTheContextBlock checks a context whose block opens with
// head comments.
//
// VALIDATES: the validated text prints the peer's head comment and a blank
// line before its first statement, the view under the peer prints neither,
// and the hints of the peer's statements sit on their rows: the statement
// under a leading comment, and the last one.
// PREVENTS: the view placed from the block's first line, so every hint sits
// two rows early.
func TestHeadCommentInTheContextBlock(t *testing.T) {
	m := spanModel(t, `bgp {
  router-id 1.2.3.4
  session {
    asn {
      local 65000
    }
  }
  peer peer1 {
    # head of the peer

    # about the connection
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 90; }
  }
}`)
	validated := m.editor.ContentAtPath(nil)
	require.Contains(t, validated, "# head of the peer")
	peer := []string{"bgp", "peer", "peer1"}
	require.NotContains(t, m.editor.DisplayContentAtPath(peer), "# head of the peer", "a view under a path prints no head")

	hinted := hintedRows(t, &m, peer, lineOfStatement(t, validated, peerStatement, 0))
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], peerStatement)

	const commented = "connection {"
	hinted = hintedRows(t, &m, peer, lineOfStatement(t, validated, commented, 0))
	require.Len(t, hinted, 1, "the hint shows once:\n%s", m.viewportContent)
	assert.Contains(t, hinted[0], commented)
}

// spanEditor answers an editor over text, read with a schema that holds a
// freeform body and a secret leaf beside the blocks the parser records.
func spanEditor(t *testing.T, text string) *Editor {
	t.Helper()
	secret := config.Leaf(config.TypeString)
	secret.Sensitive = true
	schema := config.NewSchema()
	schema.Define("bgp", config.Container(
		config.Field("description", config.Leaf(config.TypeString)),
		config.Field("raw", config.Freeform()),
		config.Field("peer", config.List(config.TypeString,
			config.Field("description", config.Leaf(config.TypeString)),
			config.Field("secret", secret),
		)),
	))
	tree, err := config.NewParser(schema).Parse(text)
	require.NoError(t, err)
	return &Editor{schema: schema, tree: tree, treeValid: true}
}

// TestFreeformContextPlacesNoHint checks a context the parser does not read
// statement by statement.
//
// VALIDATES: the view under a freeform body answers no span, so it places no
// hint, while the block that holds it answers the lines after its header.
// PREVENTS: a block with no record placed on the line of its header, which
// puts each of its rows one line early.
func TestFreeformContextPlacesNoHint(t *testing.T) {
	e := spanEditor(t, "bgp {\n\tdescription d\n\traw {\n\t\ta b\n\t\tc d\n\t}\n}\n")
	validated := e.ContentAtPath(nil)

	_, placed := e.validatedSpanAt(validated, []string{"bgp", "raw"})
	assert.False(t, placed, "a freeform body has no record:\n%s", validated)

	span, placed := e.validatedSpanAt(validated, []string{"bgp"})
	require.True(t, placed, "the container is read statement by statement:\n%s", validated)
	assert.Equal(t, 1, span.above)
	require.NotEmpty(t, span.rows)
	assert.Equal(t, "description d", span.rows[0])

	_, placed = e.validatedSpanAt(validated, []string{"bgp", "peer", "absent"})
	assert.False(t, placed, "a path that reaches no entry places nothing")
}

// TestSecretRowDoesNotLoseTheContextItsHints checks a context that holds a
// secret, which the validated text and the view print differently.
//
// VALIDATES: the view under a peer with a secret leaf answers a span whose
// rows are the view's rows, placeholder included, and each row is placed on
// its own line of the validated text.
// PREVENTS: the masked row failing the comparison with the validated text,
// so a peer that holds a password shows no hint at all.
func TestSecretRowDoesNotLoseTheContextItsHints(t *testing.T) {
	e := spanEditor(t, "bgp {\n\tpeer a {\n\t\tdescription d\n\t\tsecret hunter2\n\t}\n}\n")
	validated := e.ContentAtPath(nil)
	path := []string{"bgp", "peer", "a"}
	view := e.DisplayContentAtPath(path)
	require.Contains(t, view, config.SecretDataPlaceholder)
	require.NotContains(t, view, "hunter2")

	span, placed := e.validatedSpanAt(validated, path)
	require.True(t, placed, "the peer is read statement by statement:\n%s", validated)
	assert.Equal(t, splitDiffLines(view), span.rows)
	assert.Equal(t, 2, span.above, "`bgp {` and `peer a {` come before the peer's rows")
	assert.Equal(t, map[int]int{1: 3, 2: 4}, span.positions(view))
}
