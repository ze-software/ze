// Design: docs/architecture/config/syntax.md — editor diff view, validation hints, line finder and discard
// Related: model_commands_show.go, model_render.go, validated_span.go, diff_tree.go, validator.go, editor_discard_path.go, editor_mask.go

package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
)

const (
	reviewRouterID     = "router-id"
	reviewInvalidIP    = "not-an-ip"
	reviewBindName     = "bind"
	reviewTargetName   = "target"
	reviewFeatureName  = "feature"
	reviewIfaceName    = "interface"
	reviewEdgePeer     = "edge"
	reviewEdgeWest     = "edge west"
	reviewFlagName     = "flag"
	reviewCustomKey    = "custom"
	reviewSessionName  = "session"
	reviewASNName      = "asn"
	reviewLocalName    = "local"
	reviewPrefixesLeaf = "prefixes"
	reviewConnName     = "connection"
	reviewMD5Leaf      = "md5-password"
	reviewFlexName     = "item"
	reviewValueLeaf    = "value"
	reviewAlphaKey     = "alpha"
	reviewBetaKey      = "beta"
)

// TestShowAlternateSourceSuppressesValidationHighlights checks that alternate
// source views never paint candidate validation hints.
//
// VALIDATES: showAlternateSource sets noValidationHighlight on the returned
// viewportData and setViewportData renders no candidate validation hint on it.
// PREVENTS: candidate validation line numbers painting false error highlights
// onto `show confirmed` or `show saved` output.
func TestShowAlternateSourceSuppressesValidationHighlights(t *testing.T) {
	m := spanModel(t, validBGPConfig)
	m.validationErrors = []ConfigValidationError{{Line: 2, Message: viewHint}}
	m.showHints = true

	res := m.showAlternateSource("bgp {\n\trouter-id 1.2.3.4\n}\n")
	require.NotNil(t, res.configView)
	assert.True(t, res.configView.noValidationHighlight)

	m.setViewportData(*res.configView)
	assert.NotContains(t, m.viewportContent, viewHint)
}

// TestCompareViewUnprunedSuppressesNonCandidateValidationHighlights checks that
// unpruned compare suppresses candidate validation hints for every non-candidate
// or non-plain-tree compare view.
//
// VALIDATES: compareViewUnpruned sets noValidationHighlight for alternate
// sources, `| format config`, and column-annotated compare views, while keeping
// validation highlights enabled for plain tree candidate compare.
// PREVENTS: candidate validation line numbers landing on unrelated rows of
// `show confirmed | compare`, `show | compare | format config`, or column views.
func TestCompareViewUnprunedSuppressesNonCandidateValidationHighlights(t *testing.T) {
	m := spanModel(t, validBGPConfig)
	m.validationErrors = []ConfigValidationError{{Line: 2, Message: viewHint}}
	m.showHints = true

	for _, tc := range []struct {
		name    string
		format  string
		source  string
		columns config.ShowColumns
		wantOff bool
	}{
		{"candidate tree", fmtTree, "", config.ShowColumns{}, false},
		{"candidate set format", fmtConfig, "", config.ShowColumns{}, true},
		{"confirmed source", fmtTree, srcConfirmed, config.ShowColumns{}, true},
		{"candidate with columns", fmtTree, "", config.ShowColumns{Author: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := m.compareViewUnpruned(tc.format, srcConfirmed, tc.source, tc.columns)
			require.NoError(t, err)
			require.NotNil(t, res.configView)
			assert.Equal(t, tc.wantOff, res.configView.noValidationHighlight)
			if tc.wantOff {
				m.setViewportData(*res.configView)
				assert.NotContains(t, m.viewportContent, viewHint)
			}
		})
	}
}

// TestRootChangeViewFallbackUsesFormFileBlocks checks that a root change view
// whose tree diff cannot strictly parse falls back to FormFile full blocks.
//
// VALIDATES: candidateConfigView populates fullBlocks at the root and
// setViewportData falls back to FormFile gutter diffing when strict tree-diff
// parsing fails, keeping validation hints placed on the offending row.
// PREVENTS: FormScreen short forms (`peer A`) leaking into the root change view
// on strict-parse fallback and losing hints for API-refused values.
func TestRootChangeViewFallbackUsesFormFileBlocks(t *testing.T) {
	const committed = "bgp {\n\trouter-id 192.0.2.1\n\tpeer A {\n\t}\n}\n"
	m := spanModel(t, committed)

	// Store an API-refused IPv4 value in the working tree so strict parsing in
	// computeTreeAnnotatedDiff fails and forces the root gutter fallback.
	m.editor.tree.GetOrCreateContainer(keyBGP).Set(reviewRouterID, reviewInvalidIP)
	validated := m.editor.ContentAtPath(nil)
	badStmt := reviewRouterID + " " + reviewInvalidIP
	badLine := lineOfStatement(t, validated, badStmt, 0)

	m.validationErrors = []ConfigValidationError{{Line: badLine, Message: viewHint}}
	m.showHints = true

	view := m.configViewAtPath(nil)
	require.NotNil(t, view)
	require.NotNil(t, view.fullBlocks, "root change view must carry FormFile fullBlocks for fallback")

	m.setViewportData(*view)
	assert.Contains(t, m.viewportContent, "peer A {", "fallback change view must print full blocks")
	assert.Contains(t, m.viewportContent, "\t}", "fallback change view must close the peer block")
	assert.Contains(t, m.viewportContent, viewHint, "hint for refused value must stay placed on fallback")
	for row := range strings.SplitSeq(m.viewportContent, "\n") {
		if strings.Contains(row, viewHint) {
			assert.Contains(t, row, badStmt)
		}
	}
}

// TestRootLineMappingRetainsRefusedValues checks that rootLineMapping maps rows
// even when the validated text carries an API-refused value.
//
// VALIDATES: rootLineMapping uses KeepRefusedValues when building its masked
// baseline, so FormFile rows that open FormScreen short forms still map to the
// validated line of a refused value.
// PREVENTS: root validation hints being dropped whenever a refused value is
// present alongside opened lines.
func TestRootLineMappingRetainsRefusedValues(t *testing.T) {
	const committed = "bgp {\n\trouter-id 192.0.2.1\n\tpeer A {\n\t}\n}\n"
	m := spanModel(t, committed)
	m.editor.tree.GetOrCreateContainer(keyBGP).Set(reviewRouterID, reviewInvalidIP)

	validated := m.editor.ContentAtPath(nil)
	blocks := m.editor.displayContentAtPath(nil, config.FormFile)
	require.NotEqual(t, strings.Count(blocks, "\n"), strings.Count(validated, "\n"))

	badLine := lineOfStatement(t, validated, reviewRouterID+" "+reviewInvalidIP, 0)
	mapping := m.rootLineMapping(blocks, validated)
	require.NotEmpty(t, mapping)
	assert.Equal(t, badLine, mapping[badLine])
}

// TestValidatedLinesHoldMatchesBlankHeadCommentSeparator checks that
// validatedLines.hold accepts a bare blank separator line inside an indented
// block.
//
// VALIDATES: validatedLines.hold matches row "" against validated text ""
// without requiring leading indentation tabs, while still rejecting non-empty
// lines for row "".
// PREVENTS: views under a path dropping all validation hints whenever a nested
// block carries a head comment followed by writeBlockBody's bare blank line.
func TestValidatedLinesHoldMatchesBlankHeadCommentSeparator(t *testing.T) {
	const withBlank = "bgp {\n\tpeer edge {\n\t\t# head comment\n\n\t\tdescription ok\n\t}\n}"
	const withTabbedBlank = "bgp {\n\tpeer edge {\n\t\t# head comment\n\t\n\t\tdescription ok\n\t}\n}"
	rows := strings.Split("peer edge {\n\t# head comment\n\n\tdescription ok\n}", "\n")

	assert.True(t, validatedLines{validated: strings.Split(withBlank, "\n")}.hold(2, rows))
	assert.False(t, validatedLines{validated: strings.Split(withTabbedBlank, "\n")}.hold(2, rows))
}

// TestValidatedLinesEndsWithIgnoresTrailingComment checks that
// validatedLines.endsWith strips a folded container's trailing comment.
//
// VALIDATES: a folded container line with a trailing comment (`bgp router-id
// bad # comment`) matches inner row `router-id bad`, while a non-folded line
// still returns false.
// PREVENTS: validation hints disappearing when an operator adds a trailing
// comment to a folded container line.
func TestValidatedLinesEndsWithIgnoresTrailingComment(t *testing.T) {
	lines := validatedLines{
		validated: []string{
			"\tbgp router-id bad # note",
			"\trouter-id bad # note",
		},
	}
	assert.True(t, lines.endsWith(1, "router-id bad"))
	assert.False(t, lines.endsWith(2, "router-id bad"))
}

// TestTreeDiffSkipsEphemeralAndFormatsEmptyLeaf checks that diffWalkNode skips
// ephemeral leaves/containers and prints TypeEmpty leaves without a value.
//
// VALIDATES: ephemeral LeafNode and ContainerNode entries emit no diff lines,
// and TypeEmpty leaves emit bare `flag` / `inactive: flag` without `" enable"`.
// PREVENTS: ephemeral state leaking into diffs and TypeEmpty leaves desyncing
// from serialize.go's bare-flag syntax.
func TestTreeDiffSkipsEphemeralAndFormatsEmptyLeaf(t *testing.T) {
	schema := config.NewSchema()
	ephLeaf := config.Leaf(config.TypeString)
	ephLeaf.Ephemeral = true
	ephContainer := config.Container(config.Field("token", config.Leaf(config.TypeString)))
	ephContainer.Ephemeral = true
	emptyLeaf := config.Leaf(config.TypeEmpty)

	schema.Define("secret-input", ephLeaf)
	schema.Define("transient", ephContainer)
	schema.Define(reviewFlagName, emptyLeaf)

	orig := config.NewTree()
	orig.Set("secret-input", "old")
	orig.GetOrCreateContainer("transient").Set("token", "a")
	orig.Set(reviewFlagName, boolTrue)

	mod := config.NewTree()
	mod.Set("secret-input", "new")
	mod.GetOrCreateContainer("transient").Set("token", "b")
	mod.Set(reviewFlagName, boolTrue)
	mod.SetLeafInactive(reviewFlagName, true)

	var lines []diffLine
	diffWalkChildren(&lines, orig, mod, schema, 0)
	require.Equal(t, []diffLine{{diffModified, "inactive: " + reviewFlagName}}, lines)
}

// TestTreeDiffPresenceContainerFlagAndBlockIndependent checks that
// diffPresenceContainer diffs both scalar/flag and block forms independently.
//
// VALIDATES: switching a presence container from flag form to block form emits
// both the removed flag and the added block, and holding both forms keeps both
// in the diff output.
// PREVENTS: dropping the removed flag or the scalar statement when a presence
// container also holds a child block.
func TestTreeDiffPresenceContainerFlagAndBlockIndependent(t *testing.T) {
	schema := config.NewSchema()
	node := config.Container(config.Field("mode", config.Leaf(config.TypeString)))
	node.Presence = true
	schema.Define(reviewFeatureName, node)

	orig := reviewFeatureName + "\n"
	mod := reviewFeatureName + " {\n\tmode fast\n}\n"
	lines, err := computeTreeAnnotatedDiff(orig, mod, schema)
	require.NoError(t, err)
	assert.Equal(t, []diffLine{
		{diffRemoved, reviewFeatureName},
		{diffAdded, reviewFeatureName + " {"},
		{diffAdded, "\tmode fast"},
		{diffAdded, "}"},
	}, lines)

	both := reviewFeatureName + "\n" + reviewFeatureName + " {\n\tmode fast\n}\n"
	lines, err = computeTreeAnnotatedDiff(both, both, schema)
	require.NoError(t, err)
	assert.Equal(t, []diffLine{
		{diffUnchanged, reviewFeatureName},
		{diffUnchanged, reviewFeatureName + " {"},
		{diffUnchanged, "\tmode fast"},
		{diffUnchanged, "}"},
	}, lines)
}

// TestTreeDiffFlattenedContainer checks that a ze:flatten container diffs its
// list entries with the container keyword prefix rather than wrapping them in
// an outer block.
//
// VALIDATES: added, modified and removed entries under a flattened container
// emit `bind target <key> { ... }` lines without an outer `bind { ... }` block
// and map cleanly to the FormScreen working text.
// PREVENTS: an extra outer container block and closing brace desynchronizing
// renderDiffLines on flattened containers.
func TestTreeDiffFlattenedContainer(t *testing.T) {
	schema := config.NewSchema()
	targetList := config.List(config.TypeString, config.Field("run", config.Leaf(config.TypeString)))
	bindNode := config.Container(config.Field(reviewTargetName, targetList))
	bindNode.Flatten = true
	schema.Define(reviewBindName, bindNode)

	orig := "bind target lg {\n\trun old\n}\nbind target old-svc {\n\trun drop\n}\n"
	mod := "bind target lg {\n\trun new\n}\nbind target web {\n\trun start\n}\n"
	working := treeDiffWorking(t, schema, mod)

	lines, err := computeTreeAnnotatedDiff(orig, working, schema)
	require.NoError(t, err)
	for _, dl := range lines {
		assert.NotEqual(t, reviewBindName+" {", dl.Text, "flattened container must not open an outer block")
	}
	assert.Equal(t, []diffLine{
		{diffUnchanged, "bind target lg {"},
		{diffModified, "\trun new"},
		{diffUnchanged, "}"},
		{diffRemoved, "bind target old-svc {"},
		{diffRemoved, "\trun drop"},
		{diffRemoved, "}"},
		{diffAdded, "bind target web {"},
		{diffAdded, "\trun start"},
		{diffAdded, "}"},
	}, lines)
	assertEdgeFoldMapping(t, lines, working)
}

// TestTreeDiffMemberQuotingAndExtraInactiveValues checks leaf-list member
// quoting and inactive extra tree values in tree diff.
//
// VALIDATES: bracket and value-or-array leaf-list members with spaces are
// quoted once (never unquoted or double-quoted), and diffExtraTreeValues tracks
// inactive markers on extra keys.
// PREVENTS: unquoted space-containing members in bracket diffs, double-quoted
// members in value-or-array diffs, and silent activation changes on extra keys.
func TestTreeDiffMemberQuotingAndExtraInactiveValues(t *testing.T) {
	schema := config.NewSchema()
	schema.Define("bracket", &config.BracketLeafListNode{Type: config.TypeString})
	schema.Define("arr", &config.ValueOrArrayNode{Type: config.TypeString})

	orig := "bracket [ alpha ]\narr alpha\n"
	mod := "bracket [ alpha \"hello world\" ]\narr [ alpha \"hello world\" ]\n"
	working := treeDiffWorking(t, schema, mod)

	lines, err := computeTreeAnnotatedDiff(orig, working, schema)
	require.NoError(t, err)
	assert.Equal(t, []diffLine{
		{diffModified, `bracket [ alpha "hello world" ]`},
		{diffModified, `arr [ alpha "hello world" ]`},
	}, lines)

	extraOrig := config.NewTree()
	extraOrig.Set(reviewCustomKey, "val")
	extraMod := config.NewTree()
	extraMod.Set(reviewCustomKey, "val")
	extraMod.SetLeafInactive(reviewCustomKey, true)

	var extraLines []diffLine
	diffExtraTreeValues(&extraLines, extraOrig, extraMod, nil, 0)
	assert.Equal(t, []diffLine{{diffModified, "inactive: " + reviewCustomKey + " val"}}, extraLines)
}

// TestTreeDiffGroupedListRemovedBlockOutsideGroup checks that removed
// block-form entries are emitted outside a grouped positional block.
//
// VALIDATES: when original entries are non-positional (block form) and modified
// entries are positional (grouped block), removed block entries render at the
// outer indent outside `interface { ... }`.
// PREVENTS: nesting `interface eth0 { ... }` inside `interface { ... }`.
func TestTreeDiffGroupedListRemovedBlockOutsideGroup(t *testing.T) {
	schema := config.NewSchema()
	ifaceList := config.List(config.TypeString,
		config.Field("metric", config.Leaf(config.TypeString)),
		config.Field("priority", config.Leaf(config.TypeString)),
	)
	ifaceList.KeyName = keyName
	schema.Define(reviewIfaceName, ifaceList)

	orig := "inactive: interface eth0 {\n}\ninterface ppp0 {\n\tmetric 2\n}\n"
	mod := "interface {\n\tppp0 2\n}\n"
	working := treeDiffWorking(t, schema, mod)

	lines, err := computeTreeAnnotatedDiff(orig, working, schema)
	require.NoError(t, err)
	assert.Equal(t, []diffLine{
		{diffRemoved, "inactive: interface eth0 {"},
		{diffRemoved, "}"},
		{diffUnchanged, reviewIfaceName + " {"},
		{diffUnchanged, "\tppp0 2"},
		{diffUnchanged, "}"},
	}, lines)
	assertEdgeFoldMapping(t, lines, working)
}

// TestValidatorNamesPeerQuotesAndComments checks comment skipping and
// quote-aware peer name matching in namesPeer.
//
// VALIDATES: `# peer edge` and trailing comments never match; quoted peer names
// containing spaces (`peer "edge west" {`) match `edge west`; and a peer name
// inside another field's quoted value does not match.
// PREVENTS: validation jumping to comment lines or failing to locate peers
// whose names contain spaces.
func TestValidatorNamesPeerQuotesAndComments(t *testing.T) {
	assert.False(t, namesPeer("# peer edge", reviewEdgePeer))
	assert.False(t, namesPeer(`description ok # peer edge`, reviewEdgePeer))
	assert.False(t, namesPeer(`description "peer edge"`, reviewEdgePeer))
	assert.True(t, namesPeer(`peer "edge west" {`, reviewEdgeWest))
	assert.True(t, namesPeer(`peer 'edge west' {`, reviewEdgeWest))
	assert.True(t, namesPeer(`set bgp peer "edge west" local-as 65001`, reviewEdgeWest))
}

// TestValidatorLineFinderContainerOrderAndBraceDelta checks container-first
// peer field lookup, quote/comment-aware brace counting, and nested BGP global
// path lookup.
//
// VALIDATES: findErrorLine highlights `remote ip bad` instead of an earlier
// `local { ip ... }`, peerBlockRange ignores braces inside quotes or `#`
// comments, and findFieldLineAtPath locates nested global BGP fields while
// skipping peer/group blocks.
// PREVENTS: validation highlighting the wrong sub-container's leaf, ending a
// peer block prematurely on a quoted brace, or returning line 0 for nested BGP
// global errors.
func TestValidatorLineFinderContainerOrderAndBraceDelta(t *testing.T) {
	peer := entryAddress{key: reviewEdgePeer, written: reviewEdgePeer}
	const foldedRemote = `bgp {
	peer edge {
		connection {
			local {
				ip 192.0.2.1
				port 179
			}
			remote ip bad
		}
	}
}`
	assert.Equal(t, 8, findErrorLine(strings.Split(foldedRemote, "\n"), peer, "bgp/peer/connection/remote/ip", yang.ErrTypeType))

	const blockRemote = `bgp {
	peer edge {
		description "brace } inside quotes" # }
		connection {
			local {
				ip 192.0.2.1
			}
			remote {
				ip bad
			}
		}
	}
}`
	assert.Equal(t, 9, findErrorLine(strings.Split(blockRemote, "\n"), peer, "bgp/peer/connection/remote/ip", yang.ErrTypeType))

	const globalNested = `bgp {
	peer edge {
		listen {
			port 179
		}
	}
	listen {
		port 99999
	}
}`
	assert.Equal(t, 8, findFieldLineAtPath(strings.Split(globalNested, "\n"), keyBGP, "bgp/listen/port"))
}

// TestDiscardSetFormatPresenceAndNormalizedMember checks set-format discard,
// presence container scalar restoration, and leaf-list member normalization.
//
// VALIDATES: DiscardPath and Discard parse set-format committed configs,
// restoreContainer restores and clears presence flag values with their
// activation state, and DiscardPath normalizes host IP leaf-list members.
// PREVENTS: discard failing on set-format files, losing presence flags on
// container discard, or missing bare-IP prefix leaf-list members.
func TestDiscardSetFormatPresenceAndNormalizedMember(t *testing.T) {
	t.Run("set format discard", func(t *testing.T) {
		const setCfg = "set bgp router-id 1.2.3.4\nset bgp session asn local 65000\n"
		configPath := writeTestConfig(t, setCfg)
		ed, err := NewLooseFileEditor(nil, configPath)
		require.NoError(t, err)
		t.Cleanup(func() { _ = ed.Close() })

		asnPath := []string{keyBGP, reviewSessionName, reviewASNName}
		require.NoError(t, ed.SetValue([]string{keyBGP}, reviewRouterID, "9.9.9.9"))
		require.NoError(t, ed.SetValue(asnPath, reviewLocalName, "65009"))

		require.NoError(t, ed.DiscardPath([]string{keyBGP, reviewRouterID}))
		gotID, ok := ed.WalkPath([]string{keyBGP}).Get(reviewRouterID)
		assert.True(t, ok)
		assert.Equal(t, "1.2.3.4", gotID)
		gotAS, ok := ed.WalkPath(asnPath).Get(reviewLocalName)
		assert.True(t, ok)
		assert.Equal(t, "65009", gotAS)

		require.NoError(t, ed.Discard())
		assert.True(t, ed.treeValid)
		gotAS, ok = ed.WalkPath(asnPath).Get(reviewLocalName)
		assert.True(t, ok)
		assert.Equal(t, "65000", gotAS)
	})

	t.Run("presence container scalar restore", func(t *testing.T) {
		orig := config.NewTree()
		orig.Set(reviewFeatureName, boolTrue)
		orig.SetLeafInactive(reviewFeatureName, true)

		work := config.NewTree()
		work.GetOrCreateContainer(reviewFeatureName).Set("mode", "fast")

		restoreContainer(work, orig, reviewFeatureName)
		val, ok := work.Get(reviewFeatureName)
		assert.True(t, ok)
		assert.Equal(t, boolTrue, val)
		assert.True(t, work.IsLeafInactive(reviewFeatureName))
		assert.Nil(t, work.GetContainer(reviewFeatureName))

		// Clearing when original holds no flag value.
		emptyOrig := config.NewTree()
		restoreContainer(work, emptyOrig, reviewFeatureName)
		_, ok = work.Get(reviewFeatureName)
		assert.False(t, ok)
	})

	t.Run("leaf-list member normalization", func(t *testing.T) {
		schema := config.NewSchema()
		schema.Define(reviewPrefixesLeaf, &config.ValueOrArrayNode{
			Type: config.TypeString,
			Union: []config.UnionMember{
				{TypeName: "zt:ip-prefix", Leaf: config.Leaf(config.TypePrefix)},
				{TypeName: "zt:ip-address", Leaf: config.Leaf(config.TypeIP)},
			},
		})
		origContent := reviewPrefixesLeaf + " [ 192.0.2.1/32 ]\n"
		tree, err := config.NewParser(schema).Parse(origContent)
		require.NoError(t, err)
		ed := &Editor{
			schema:          schema,
			tree:            tree,
			treeValid:       true,
			originalContent: origContent,
			workingContent:  origContent,
		}
		require.NoError(t, ed.SetValue(nil, reviewPrefixesLeaf, "198.51.100.1"))
		require.True(t, slices.Contains(ed.tree.GetSlice(reviewPrefixesLeaf), "198.51.100.1/32"))

		require.NoError(t, ed.DiscardPath([]string{reviewPrefixesLeaf, "198.51.100.1"}))
		assert.Equal(t, []string{"192.0.2.1/32"}, ed.tree.GetSlice(reviewPrefixesLeaf))
	})
}

// TestChangedSecretsBetweenDirectLeafPath checks that changedSecretsBetween
// detects a rotated secret when path ends directly on that secret leaf.
//
// VALIDATES: changedSecretsBetween returns the leaf name when both trees hold
// different values at a direct secret leaf path, and nil when they match.
// PREVENTS: `show <path-to-secret-leaf>` silently hiding a rotated credential
// behind identical masked placeholders.
func TestChangedSecretsBetweenDirectLeafPath(t *testing.T) {
	schema := config.NewSchema()
	secret := config.Leaf(config.TypeString)
	secret.Sensitive = true
	conn := config.Container(config.Field(reviewMD5Leaf, secret))
	peers := config.List(config.TypeString, config.Field(reviewConnName, conn))
	peers.KeyName = keyName
	schema.Define(keyBGP, config.Container(config.Field(keyPeer, peers)))

	ed := &Editor{schema: schema, treeValid: true}
	makeTree := func(pw string) *config.Tree {
		tr := config.NewTree()
		p := config.NewTree()
		p.GetOrCreateContainer(reviewConnName).Set(reviewMD5Leaf, pw)
		tr.GetOrCreateContainer(keyBGP).AddListEntry(keyPeer, reviewEdgePeer, p)
		return tr
	}

	leafPath := []string{keyBGP, keyPeer, reviewEdgePeer, reviewConnName, reviewMD5Leaf}
	assert.Equal(t, []string{reviewMD5Leaf}, ed.changedSecretsBetween(makeTree("old"), makeTree("new"), leafPath))
	assert.Empty(t, ed.changedSecretsBetween(makeTree("same"), makeTree("same"), leafPath))
}

// TestTreeDiffFlattenedContainerActivationMapsHints checks that activating an
// inactive entry inside a ze:flatten container emits flattened working rows
// whose validation hints map cleanly through renderDiffLines.
//
// VALIDATES: when original holds an inactive entry under a ze:flatten container
// (printed as a block) and working activates it (printed flattened),
// diffContainer emits the block form as removed and the flattened form as
// added, and renderDiffLines maps working rows so validation hints land on the
// added leaf row.
// PREVENTS: falling through to an outer `bind { ... }` block diff whose rows
// do not match FormScreen/FormFile and drop validation hints on activation.
func TestTreeDiffFlattenedContainerActivationMapsHints(t *testing.T) {
	schema := config.NewSchema()
	targetList := config.List(config.TypeString, config.Field("run", config.Leaf(config.TypeString)))
	bindNode := config.Container(config.Field(reviewTargetName, targetList))
	bindNode.Flatten = true
	schema.Define(reviewBindName, bindNode)

	orig := "bind {\n\tinactive: target lg {\n\t\trun old\n\t}\n}\n"
	mod := "bind target lg {\n\trun old\n}\n"
	working := treeDiffWorking(t, schema, mod)

	lines, err := computeTreeAnnotatedDiff(orig, working, schema)
	require.NoError(t, err)
	assert.Equal(t, []diffLine{
		{diffRemoved, reviewBindName + " {"},
		{diffRemoved, "\tinactive: target lg {"},
		{diffRemoved, "\t\trun old"},
		{diffRemoved, "\t}"},
		{diffRemoved, "}"},
		{diffAdded, "bind target lg {"},
		{diffAdded, "\trun old"},
		{diffAdded, "}"},
	}, lines)
	assertEdgeFoldMapping(t, lines, working)

	rendered, mapping := renderDiffLines(lines, working)
	runLine := lineOfStatement(t, working, "run old", 0)
	assert.Equal(t, runLine, mapping[7])

	issues := []ConfigValidationError{{Line: runLine, Message: viewHint}}
	highlighted := highlightValidationIssues(rendered, issues, nil, mapping, true)
	assert.Contains(t, highlighted, viewHint)
	for row := range strings.SplitSeq(highlighted, "\n") {
		if strings.Contains(row, viewHint) {
			assert.Contains(t, row, "+ ")
			assert.Contains(t, row, "run old")
		}
	}
}

// TestDiscardPathRestoresFlexNodeListEntries checks that discarding a FlexNode
// path restores its named list entries alongside scalar and container forms.
//
// VALIDATES: DiscardPath on a FlexNode restores modified, removed, and added
// named list entries in committed order, and removes working entries when the
// committed config held none.
// PREVENTS: restoreContainer leaving stale or missing FlexNode list entries
// behind after `discard <flex-path>`.
func TestDiscardPathRestoresFlexNodeListEntries(t *testing.T) {
	schema := config.NewSchema()
	schema.Define(reviewFlexName, config.Flex(config.Field(reviewValueLeaf, config.Leaf(config.TypeString))))

	t.Run("restores committed named list entries", func(t *testing.T) {
		origContent := "item alpha {\n\tvalue one\n}\nitem beta {\n\tvalue two\n}\n"
		tree, err := config.NewParser(schema).Parse(origContent)
		require.NoError(t, err)

		// Mutate working tree: modify alpha, delete beta, add gamma.
		tree.GetList(reviewFlexName)[reviewAlphaKey].Set(reviewValueLeaf, "changed")
		tree.RemoveListEntry(reviewFlexName, reviewBetaKey)
		gamma := config.NewTree()
		gamma.Set(reviewValueLeaf, "three")
		tree.AddListEntry(reviewFlexName, "gamma", gamma)

		ed := &Editor{
			schema:          schema,
			tree:            tree,
			treeValid:       true,
			originalContent: origContent,
			workingContent:  origContent,
		}
		ed.dirty.Store(true)

		require.NoError(t, ed.DiscardPath([]string{reviewFlexName}))
		assert.False(t, ed.Dirty())

		ordered := ed.tree.GetListOrdered(reviewFlexName)
		require.Len(t, ordered, 2)
		assert.Equal(t, reviewAlphaKey, ordered[0].Key)
		val, ok := ordered[0].Value.Get(reviewValueLeaf)
		assert.True(t, ok)
		assert.Equal(t, "one", val)

		assert.Equal(t, reviewBetaKey, ordered[1].Key)
		val, ok = ordered[1].Value.Get(reviewValueLeaf)
		assert.True(t, ok)
		assert.Equal(t, "two", val)
	})

	t.Run("removes pending named list entries absent from committed", func(t *testing.T) {
		tree := config.NewTree()
		entry := config.NewTree()
		entry.Set(reviewValueLeaf, "pending")
		tree.AddListEntry(reviewFlexName, reviewAlphaKey, entry)

		ed := &Editor{
			schema:          schema,
			tree:            tree,
			treeValid:       true,
			originalContent: "",
			workingContent:  "",
		}
		ed.dirty.Store(true)

		require.NoError(t, ed.DiscardPath([]string{reviewFlexName}))
		assert.False(t, ed.Dirty())
		assert.Empty(t, ed.tree.GetListOrdered(reviewFlexName))
	})
}

// TestSetViewportDataSanitizesContentWithoutFullBlocks checks that
// setViewportData sanitizes data.content before diffing even when fullBlocks is
// nil.
//
// VALIDATES: ANSI escape sequences in data.content are stripped on both the
// line-diff fallback path (non-root, fullBlocks == nil) and the root tree-diff
// path.
// PREVENTS: raw terminal escape sequences leaking into the viewport when
// data.content is passed unsanitized to computeTreeAnnotatedDiff or
// annotateContentWithGutter.
func TestSetViewportDataSanitizesContentWithoutFullBlocks(t *testing.T) {
	m := spanModel(t, "bgp {\n\trouter-id 192.0.2.1\n}\n")

	// Non-root line-diff path with fullBlocks == nil.
	m.setViewportData(viewportData{
		content:         "router-id 192.0.2.2\n# \x1b[31minject\x1b[0m\n",
		originalContent: "router-id 192.0.2.1\n",
		hasOriginal:     true,
		path:            []string{keyBGP},
	})
	assert.NotContains(t, m.viewportContent, "\x1b")
	assert.Contains(t, m.viewportContent, "router-id 192.0.2.2")

	// Root tree-diff path with fullBlocks == nil.
	m.setViewportData(viewportData{
		content:         "bgp {\n\trouter-id 192.0.2.2\n\tpeer edge {\n\t\tdescription \"ok\x1b[31m\"\n\t}\n}\n",
		originalContent: "bgp {\n\trouter-id 192.0.2.1\n}\n",
		hasOriginal:     true,
	})
	assert.NotContains(t, m.viewportContent, "\x1b")
	assert.Contains(t, m.viewportContent, "description ok")
}

// TestDiscardPreservesSetMetaMetadata checks that Editor.Discard reloads
// MetaTree metadata when reverting a set-meta committed file.
//
// VALIDATES: Editor.Discard parses e.originalContent with parseConfigWithFormat
// and assigns e.meta so author and source metadata remain intact after discard.
// PREVENTS: discarding a set-meta committed file silently dropping or leaving
// stale authorship metadata in e.meta.
func TestDiscardPreservesSetMetaMetadata(t *testing.T) {
	const setMetaCfg = "#alice @local %2026-01-01T00:00:00Z set bgp router-id 1.2.3.4\n"
	configPath := writeTestConfig(t, setMetaCfg)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })

	require.NoError(t, ed.SetValue([]string{keyBGP}, reviewRouterID, "9.9.9.9"))
	ed.meta = config.NewMetaTree()

	require.NoError(t, ed.Discard())
	assert.True(t, ed.treeValid)
	gotID, ok := ed.WalkPath([]string{keyBGP}).Get(reviewRouterID)
	assert.True(t, ok)
	assert.Equal(t, "1.2.3.4", gotID)

	require.NotNil(t, ed.meta)
	bgpMeta := ed.meta.GetContainer(keyBGP)
	require.NotNil(t, bgpMeta)
	entry, ok := bgpMeta.GetEntry(reviewRouterID)
	require.True(t, ok)
	assert.Equal(t, "alice", entry.User)
	assert.Equal(t, reviewLocalName, entry.Source)
}
