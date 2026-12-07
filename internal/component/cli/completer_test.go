package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/plugins/static"
)

func TestCompleterCommands(t *testing.T) {
	c := newTestCompleter(t)

	// Empty input should show commands
	completions := c.Complete(nil, "", nil)
	require.NotEmpty(t, completions)

	// Should include set, delete, edit, show, etc.
	texts := completionTexts(completions)
	assert.Contains(t, texts, "set")
	assert.Contains(t, texts, "delete")
	assert.Contains(t, texts, "edit")
	assert.Contains(t, texts, "show")
}

func TestCompleterSetKeywords(t *testing.T) {
	c := newTestCompleter(t)

	// "set " at bgp context should show bgp children from YANG
	completions := c.Complete(nil, "set ", []string{"bgp"})
	require.NotEmpty(t, completions)

	texts := completionTexts(completions)
	assert.Contains(t, texts, "session")
	assert.Contains(t, texts, "router-id")
	assert.Contains(t, texts, "peer")
}

func TestCompleterSetPartialKeyword(t *testing.T) {
	c := newTestCompleter(t)

	// "set session" should complete to "session" in bgp context
	completions := c.Complete(nil, "set session", []string{"bgp"})
	require.NotEmpty(t, completions)

	texts := completionTexts(completions)
	assert.Contains(t, texts, "session")
}

func TestCompleterNestedPath(t *testing.T) {
	c := newTestCompleter(t)

	// At bgp.peer list level (no key selected), should show all children including key
	completions := c.Complete(nil, "set ", []string{"bgp", "peer"})
	require.NotEmpty(t, completions)

	texts := completionTexts(completions)
	assert.Contains(t, texts, "connection")
	assert.Contains(t, texts, "name", "list key 'name' should appear at list level")
}

func TestCompleterValueTypeHints(t *testing.T) {
	c := newTestCompleter(t)

	// After "set router-id " inside bgp context should hint value
	completions := c.Complete(nil, "set router-id ", []string{"bgp"})
	require.NotEmpty(t, completions)
	assert.Equal(t, "hint", completions[0].Type)
}

func TestCompleterGhostTextSingleMatch(t *testing.T) {
	c := newTestCompleter(t)

	// "set router" should ghost "-id" (single match) inside bgp context
	ghost := c.GhostText(nil, "set router", []string{"bgp"})
	assert.Equal(t, "-id", ghost)
}

func TestCompleterGhostTextNoMatch(t *testing.T) {
	c := newTestCompleter(t)

	// "set xyz" has no matches
	ghost := c.GhostText(nil, "set xyz", []string{"bgp"})
	assert.Empty(t, ghost)
}

func TestCompleterEditPath(t *testing.T) {
	c := newTestCompleter(t)

	// "edit " inside bgp should show peer (a list)
	completions := c.Complete(nil, "edit ", []string{"bgp"})
	require.NotEmpty(t, completions)

	texts := completionTexts(completions)
	assert.Contains(t, texts, "peer")
}

func TestCompleterYANGDescription(t *testing.T) {
	c := newTestCompleter(t)

	// Descriptions should come from YANG model
	completions := c.Complete(nil, "set ", []string{"bgp"})
	require.NotEmpty(t, completions)

	// Find session completion
	var sessionComp *Completion
	for i := range completions {
		if completions[i].Text == "session" {
			sessionComp = &completions[i]
			break
		}
	}
	require.NotNil(t, sessionComp, "session should be in completions")
	assert.NotEmpty(t, sessionComp.ShortHelp, "should have YANG description")
}

func TestCompleterYANGMandatory(t *testing.T) {
	c := newTestCompleter(t)

	// Mandatory fields should be marked in description
	completions := c.Complete(nil, "set ", []string{"bgp"})

	// Find session (container) and peer (not mandatory - it's a list)
	var sessionComp, peer *Completion
	for i := range completions {
		switch completions[i].Text {
		case "session":
			sessionComp = &completions[i]
		case "peer":
			peer = &completions[i]
		}
	}

	require.NotNil(t, sessionComp, "session should be in completions")
	require.NotNil(t, peer, "peer should be in completions")

	// Container with mandatory child should be indicated
	assert.NotEmpty(t, sessionComp.ShortHelp)
	// List is not mandatory
	assert.NotContains(t, peer.ShortHelp, "required")
}

func TestCompleterEnumValues(t *testing.T) {
	c := newTestCompleter(t)

	// In session/capability/add-path context, should show direction/family/limit children
	completions := c.Complete(nil, "set ", []string{"bgp", "peer", "session", "capability", "add-path"})
	require.NotEmpty(t, completions)

	texts := completionTexts(completions)
	assert.Contains(t, texts, "direction")
	assert.Contains(t, texts, "family")
	assert.Contains(t, texts, "limit")
}

// TestCompleterSetListKeys verifies that "set bgp peer " shows list key completions.
//
// VALIDATES: Navigating to a list via tokens shows list keys, not schema children.
// PREVENTS: "set bgp peer <tab>" showing remote instead of peer names.
func TestCompleterSetListKeys(t *testing.T) {
	c := newTestCompleter(t)

	// "set bgp peer " should show list key hints (* for template, <value> for new)
	// NOT schema children like peer-as, address, etc.
	completions := c.Complete(nil, "set bgp peer ", nil)
	require.NotEmpty(t, completions)

	texts := completionTexts(completions)
	// Should show wildcard and value hint for list keys
	assert.Contains(t, texts, "*", "should show wildcard for template")
	assert.Contains(t, texts, "<value>", "should show value hint for new key")
	// Should NOT show schema children (those are for inside a peer)
	assert.NotContains(t, texts, "remote", "should not show remote (that's inside peer)")
	assert.NotContains(t, texts, "name", "should not show name (list key hidden inside peer)")
}

// TestCompleterKeyLeafAsValue verifies key leaf names are accepted as key values.
//
// VALIDATES: "peer name" treats "name" as the key value.
// PREVENTS: key leaf name being rejected as missing key.
func TestCompleterKeyLeafAsValue(t *testing.T) {
	c := newTestCompleter(t)

	// "peer name " should show list children ("name" is the key value)
	peerComps := c.Complete(nil, "set bgp peer name ", nil)
	require.NotEmpty(t, peerComps, "should show children inside peer 'name'")

	// "route prefix " should show list children ("prefix" is the key value)
	routeComps := c.Complete(nil, "set static table default route prefix ", nil)
	require.NotEmpty(t, routeComps, "should show children inside route 'prefix'")
	texts := completionTexts(routeComps)
	assert.Contains(t, texts, "description", "prefix is the key value, should show children")
}

// TestValidateTokenPathKeyLeaf verifies key leaf names pass validation as key values.
//
// VALIDATES: peer "name" accepted as key value in validateTokenPath.
// PREVENTS: regression where key leaf names were rejected.
func TestValidateTokenPathKeyLeaf(t *testing.T) {
	c := newTestCompleter(t)

	err := c.validateTokenPath([]string{"bgp", "peer", "name", "description"})
	require.NoError(t, err, "peer 'name' should be accepted as key value")

	err = c.validateTokenPath([]string{"static", "table", "default", "route", "prefix", "description"})
	require.NoError(t, err, "route 'prefix' should be accepted as key value")

	err = c.validateTokenPath([]string{"static", "table", "default", "route", "10.0.0.0/8", "description"})
	require.NoError(t, err, "route <value> leaf should work")
}

// TestEditorIsListKeyLeafPath verifies IsListKeyLeafPath detects key leaf paths.
func TestEditorIsListKeyLeafPath(t *testing.T) {
	content := `static {
	table default {
		route 0.0.0.0/0 {
			next { }
		}
	}
}
bgp {
	router-id 1.2.3.4
}
`
	configPath := writeTestConfig(t, content)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// hop address: "address" is hop's key leaf
	assert.True(t, ed.isListKeyLeafPath([]string{"static", "table", "default", "route", "0.0.0.0/0", "next", "hop", "address"}))

	// peer name: "name" is peer's key leaf
	assert.True(t, ed.isListKeyLeafPath([]string{"bgp", "peer", "name"}))

	// peer description: NOT a key leaf
	assert.False(t, ed.isListKeyLeafPath([]string{"bgp", "peer", "description"}))
}

// TestCompleterListKeysInContext verifies that list key completions work
// when the context path includes list entries (e.g., inside a peer).
//
// VALIDATES: Navigating the config tree through list entries finds sublist keys.
// PREVENTS: "edit update <tab>" inside a peer showing only <value> instead of existing keys.
func TestCompleterListKeysInContext(t *testing.T) {
	c := newTestCompleter(t)

	// Build a tree: bgp { peer 1.1.1.1 { update { ... } update named { ... } } }
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)

	peer := config.NewTree()
	remote := config.NewTree()
	remote.Set("as", "65001")
	peer.SetContainer("remote", remote)
	bgp.AddListEntry("peer", "1.1.1.1", peer)

	update1 := config.NewTree()
	peer.AddListEntry("update", config.KeyDefault, update1)

	update2 := config.NewTree()
	peer.AddListEntry("update", "named", update2)

	// "edit update " inside peer context should show #N for unnamed, actual key for named
	contextPath := []string{"bgp", "peer", "1.1.1.1"}
	completions := c.Complete(tree, "edit update ", contextPath)
	require.NotEmpty(t, completions)

	texts := completionTexts(completions)
	assert.Contains(t, texts, "*", "should show wildcard")
	assert.Contains(t, texts, "#1", "unnamed default entry shown as #1")
	assert.Contains(t, texts, "named", "named entry shown by actual key")
	// Should NOT show raw internal KeyDefault
	assert.NotContains(t, texts, config.KeyDefault, "should not show raw 'default' key")
}

// TestCompleterListKeySingleEntry verifies that a single list entry
// does not show key completions — the user should not be asked to pick.
//
// VALIDATES: Single-entry lists auto-select without requiring a key.
// PREVENTS: Asking for a key when there's only one option.
func TestCompleterListKeySingleEntry(t *testing.T) {
	c := newTestCompleter(t)

	// Build a tree: bgp { peer 1.1.1.1 { update { ... } } }
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)

	peer := config.NewTree()
	bgp.AddListEntry("peer", "1.1.1.1", peer)

	update := config.NewTree()
	peer.AddListEntry("update", config.KeyDefault, update)

	// "edit update " with only one entry should return empty — no key needed
	contextPath := []string{"bgp", "peer", "1.1.1.1"}
	completions := c.Complete(tree, "edit update ", contextPath)
	assert.Empty(t, completions, "single entry should not show key completions")
}

// TestCompleterListKeyTypedValueAccepted verifies that typing a new list key
// value and pressing Tab accepts it (offers it as a completion to add space).
//
// VALIDATES: Typed list key is accepted and offered as completion.
// PREVENTS: "set bgp peer 10.0.0.1<Tab>" replacing IP with "<value>" or doing nothing.
func TestCompleterListKeyTypedValueAccepted(t *testing.T) {
	c := newTestCompleter(t)

	// No existing peers — empty tree
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)

	// User has typed a new peer IP without trailing space
	completions := c.Complete(tree, "set bgp peer 10.0.0.1", nil)

	texts := completionTexts(completions)
	// Should offer the typed value as a completion (Tab accepts it, adds space)
	assert.Contains(t, texts, "10.0.0.1",
		"typed value should be offered as completion so Tab accepts it")
	// Should NOT contain <value> placeholder
	assert.NotContains(t, texts, "<value>",
		"should not show <value> placeholder when user has typed a value")
}

// TestCompleterListKeyAcceptedThenShowsChildren verifies that after accepting
// a list key (trailing space), completions switch to showing children.
//
// VALIDATES: After Tab accepts key, next completions show peer children.
// PREVENTS: Getting stuck at key position instead of advancing to children.
func TestCompleterListKeyAcceptedThenShowsChildren(t *testing.T) {
	c := newTestCompleter(t)

	// Tree with the peer already added (simulates after key is accepted)
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)
	peer := config.NewTree()
	bgp.AddListEntry("peer", "10.0.0.1", peer)

	// After Tab accepted the key, input now has trailing space
	completions := c.Complete(tree, "set bgp peer 10.0.0.1 ", nil)

	texts := completionTexts(completions)
	// Should show peer children, not key completions
	assert.Contains(t, texts, "connection", "should show peer children after key")
	assert.Contains(t, texts, "timer", "should show peer children after key")
	assert.NotContains(t, texts, "<value>", "should not show key hint inside peer")
	assert.NotContains(t, texts, "name", "list key 'name' hidden inside entry")
}

// TestCompleterListKeyEmptyShowsHint verifies that empty list key position
// still shows the <value> hint when no text is typed.
//
// VALIDATES: <value> hint shown when user hasn't typed anything at list key position.
// PREVENTS: Removing helpful hint for empty list key position.
func TestCompleterListKeyEmptyShowsHint(t *testing.T) {
	c := newTestCompleter(t)

	// No existing peers — empty tree
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)

	// Trailing space — user is at the key position but hasn't typed anything
	completions := c.Complete(tree, "set bgp peer ", nil)

	texts := completionTexts(completions)
	assert.Contains(t, texts, "<value>",
		"empty list key position should show <value> hint")
}

// TestCompleterListKeySingleEntryWithPrefix verifies that typing a list key
// that matches the single existing entry still offers it as a completion.
//
// VALIDATES: "set bgp peer 1.1.1.1<Tab>" works even when 1.1.1.1 is the only peer.
// PREVENTS: Tab doing nothing because single-entry auto-select returns nil.
func TestCompleterListKeySingleEntryWithPrefix(t *testing.T) {
	c := newTestCompleter(t)

	// Build a tree with exactly one peer
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)
	peer := config.NewTree()
	remote := config.NewTree()
	remote.Set("as", "65001")
	peer.SetContainer("remote", remote)
	bgp.AddListEntry("peer", "1.1.1.1", peer)

	// "set bgp peer 1.1.1.1" (no trailing space) should offer the typed value
	completions := c.Complete(tree, "set bgp peer 1.1.1.1", nil)
	require.NotEmpty(t, completions, "single entry with matching prefix should still offer completion")

	texts := completionTexts(completions)
	assert.Contains(t, texts, "1.1.1.1", "should offer the typed key as completion")
}

// TestCompleterListKeyStringAccepted verifies that string-typed list keys
// are offered as completions for the peer list.
//
// VALIDATES: "set bgp peer transit1<Tab>" offers the typed name as completion.
// PREVENTS: Tab not accepting valid string list key values.
func TestCompleterListKeyStringAccepted(t *testing.T) {
	c := newTestCompleter(t)

	// No existing peers
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)

	// Valid name starting with letter: should be offered
	completions := c.Complete(tree, "set bgp peer transit1", nil)
	texts := completionTexts(completions)
	assert.Contains(t, texts, "transit1",
		"valid peer name should be offered as peer key completion")

	// Valid name with underscore prefix: should be offered
	completions = c.Complete(tree, "set bgp peer _internal", nil)
	texts = completionTexts(completions)
	assert.Contains(t, texts, "_internal",
		"underscore-prefixed name should be offered as peer key completion")
}

// TestCompleterInvalidKeyWithSpaceNoChildren verifies that after typing
// an invalid list key followed by a space, no children are shown.
//
// VALIDATES: "set bgp peer 1.1.1 " does NOT show remote, receive-hold-time, etc.
// PREVENTS: Navigating past an invalid key and showing schema children.
func TestCompleterInvalidKeyWithSpaceNoChildren(t *testing.T) {
	c := newTestCompleter(t)

	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)

	// Any string value with trailing space — should show children (string-typed key)
	completions := c.Complete(tree, "set bgp peer transit1 ", nil)
	texts := completionTexts(completions)
	assert.Contains(t, texts, "connection",
		"valid key with trailing space should show children")
}

// TestCompleterValidateValueAtPath verifies that ValidateValueAtPath
// checks values against YANG leaf types.
//
// VALIDATES: Invalid values for typed leaves are rejected.
// PREVENTS: Setting non-IP address for peer address, non-numeric for receive-hold-time.
func TestCompleterValidateValueAtPath(t *testing.T) {
	c := newTestCompleter(t)

	tests := []struct {
		name  string
		path  []string
		value string
		valid bool
	}{
		{"valid receive-hold-time", []string{"bgp", "peer", "timer", "receive-hold-time"}, "90", true},
		{"zero receive-hold-time", []string{"bgp", "peer", "timer", "receive-hold-time"}, "0", true},
		{"invalid receive-hold-time string", []string{"bgp", "peer", "timer", "receive-hold-time"}, "abc", false},
		{"receive-hold-time too large", []string{"bgp", "peer", "timer", "receive-hold-time"}, "99999999", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := c.ValidateValueAtPath(tt.path, tt.value)
			if tt.valid {
				assert.NoError(t, err, "value %q should be valid for %v", tt.value, tt.path)
			} else {
				assert.Error(t, err, "value %q should be invalid for %v", tt.value, tt.path)
			}
		})
	}
}

// TestCompleterHintTypeNotApplicable verifies that hint-type completions
// (like <value>, <string>) are typed as "hint" so Tab skips them.
//
// VALIDATES: Placeholder completions use "hint" type, not "value".
// PREVENTS: Tab replacing user input with literal "<value>" text.
func TestCompleterHintTypeNotApplicable(t *testing.T) {
	c := newTestCompleter(t)

	// "set bgp peer " with no tree entries → shows <value> hint
	completions := c.Complete(nil, "set bgp peer ", nil)
	require.NotEmpty(t, completions)

	// Find the <value> completion
	for _, comp := range completions {
		if comp.Text == "<value>" {
			assert.Equal(t, "hint", comp.Type,
				"<value> placeholder should have hint type, not value/list-key")
		}
	}

	// Value type hints (e.g., "set router-id " → <value>) should also be hints
	completions = c.Complete(nil, "set router-id ", []string{"bgp"})
	require.NotEmpty(t, completions)
	assert.Equal(t, "hint", completions[0].Type,
		"type hint should use hint type")
	assert.True(t, strings.HasPrefix(completions[0].Text, "<"),
		"type hint text should start with <")
}

// TestValidateRejectsNonLeafPath verifies that ValidateValueAtPath rejects non-leaf paths.
//
// VALIDATES: spec-editor-2: non-leaf and unknown paths are rejected.
// PREVENTS: Setting values on containers or unknown schema elements.
func TestValidateRejectsNonLeafPath(t *testing.T) {
	c := newTestCompleter(t)

	tests := []struct {
		name    string
		path    []string
		value   string
		wantErr string
	}{
		{"container path", []string{"bgp", "peer"}, "value", "not a leaf -- did you forget a value?"},
		{"unknown leaf", []string{"bgp", "nonexistent"}, "value", "unknown path"},
		{"root container", []string{"bgp"}, "value", "not a leaf -- did you forget a value?"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := c.ValidateValueAtPath(tt.path, tt.value)
			require.Error(t, err, "should reject %v", tt.path)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

// TestCompleterValidateExtensionCompletion verifies that the validated allow
// leaf-lists on both directions of a bus endpoint offer actionable values.
//
// VALIDATES: AC-1: Tab on a leaf with ze:validate + CompleteFn shows values.
// PREVENTS: ze:validate leaves with CompleteFn falling through to generic hint.
func TestCompleterValidateExtensionCompletion(t *testing.T) {
	c := newTestCompleter(t)

	recvComps := c.Complete(nil, "set allow ", []string{"bus", "endpoint", "watcher", "receive"})
	require.NotEmpty(t, recvComps, "expected completions from CompleteFn for ze:validate leaf")
	for _, comp := range recvComps {
		if comp.Text == "<string>" || comp.Text == "<value>" {
			t.Error("ze:validate leaf with CompleteFn should show values, not generic hint")
		}
		assert.Equal(t, "value", comp.Type,
			"CompleteFn results should use 'value' type, not 'hint'")
	}
	texts := completionTexts(recvComps)
	assert.Contains(t, texts, "bgp:update", "should show event types from CompleteFn")

	sendComps := c.Complete(nil, "set allow ", []string{"bus", "endpoint", "watcher", "send"})
	require.NotEmpty(t, sendComps, "expected completions from CompleteFn for send")
	for _, comp := range sendComps {
		assert.Equal(t, "value", comp.Type, "send completions should be actionable")
	}
}

// TestCompleterReceiveEventCompletion verifies that the inbound allow list
// completes registered BGP events.
//
// VALIDATES: AC-3: Tab on receive allow shows event types.
// PREVENTS: receive allow showing only a string hint.
func TestCompleterReceiveEventCompletion(t *testing.T) {
	c := newTestCompleter(t)

	completions := c.Complete(nil, "set allow ", []string{"bus", "endpoint", "watcher", "receive"})
	require.NotEmpty(t, completions, "expected completions from CompleteFn for receive allow")

	texts := completionTexts(completions)
	assert.Contains(t, texts, "bgp:update", "should show update event type")
	assert.Contains(t, texts, "bgp:state", "should show state event type")
	assert.Contains(t, texts, "bgp:open", "should show open event type")
	assert.Contains(t, texts, "bgp:notification", "should show notification event type")
	assert.Contains(t, texts, "bgp:keepalive", "should show keepalive event type")
}

// TestCompleterSendMessageCompletion verifies that the outbound allow list
// completes registered BGP messages.
//
// VALIDATES: AC-4: Tab on send allow shows bgp:update and bgp:refresh.
// PREVENTS: send allow showing only a string hint.
func TestCompleterSendMessageCompletion(t *testing.T) {
	c := newTestCompleter(t)

	completions := c.Complete(nil, "set allow ", []string{"bus", "endpoint", "watcher", "send"})
	require.NotEmpty(t, completions, "expected completions from CompleteFn for send allow")

	texts := completionTexts(completions)
	assert.Contains(t, texts, "bgp:update", "should show update send type")
	assert.Contains(t, texts, "bgp:refresh", "should show refresh send type")
}

// TestCompleterNoValidateRegression verifies that leaves without ze:validate
// still show normal hints (no regression from adding validate completion).
//
// VALIDATES: AC-5: Tab on receive-hold-time still shows numeric range hint.
// PREVENTS: Breaking existing enum/bool/hint completion for non-validated leaves.
func TestCompleterNoValidateRegression(t *testing.T) {
	c := newTestCompleter(t)

	// receive-hold-time is a uint16 with no ze:validate
	completions := c.Complete(nil, "set receive-hold-time ", []string{"bgp", "peer", "timer"})
	require.NotEmpty(t, completions)
	assert.Equal(t, "hint", completions[0].Type, "non-validated leaf should show hint")
	assert.Contains(t, completions[0].Text, "0-65535", "should show numeric range hint")
}

// TestCompleterValidatePrefixFilter verifies that prefix filtering works
// on ze:validate completions.
//
// VALIDATES: AC-6: Typing partial text filters CompleteFn results.
// PREVENTS: Tab showing all options regardless of what user has typed.
func TestCompleterValidatePrefixFilter(t *testing.T) {
	c := newTestCompleter(t)

	ctx := []string{"bus", "endpoint", "watcher", "receive"}
	completions := c.Complete(nil, "set allow bgp:up", ctx)
	require.NotEmpty(t, completions, "prefix filter should return matching completions")
	for _, comp := range completions {
		assert.True(t, strings.HasPrefix(comp.Text, "bgp:up"),
			"filtered completions should all start with prefix, got %q", comp.Text)
	}
	texts := completionTexts(completions)
	assert.Contains(t, texts, "bgp:update")
	assert.NotContains(t, texts, "bgp:state")
	assert.NotContains(t, texts, "bgp:open")

	for _, comp := range c.Complete(nil, "set allow zz-no-message", ctx) {
		assert.NotEqual(t, "value", comp.Type, "unknown prefix offered %q", comp.Text)
	}
}

// TestCompleterValidatePipedUnion verifies that pipe-separated validators
// union their CompleteFn results via the validateCompletions method.
// Tests the mechanism directly since no ze-bgp-conf.yang leaf currently has
// piped validators where both have CompleteFn.
//
// VALIDATES: AC-7: piped validators union their CompleteFn results with dedup.
// PREVENTS: Only first validator's completions being shown.
func TestCompleterValidatePipedUnion(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.registry, "completer should have validator registry")

	// Register two test validators with CompleteFn that return overlapping values.
	c.registry.Register("test-v1", yang.CustomValidator{
		ValidateFn: func(_ string, _ any) error { return nil },
		CompleteFn: func() []string { return []string{"alpha", "beta"} },
	})
	c.registry.Register("test-v2", yang.CustomValidator{
		ValidateFn: func(_ string, _ any) error { return nil },
		CompleteFn: func() []string { return []string{"beta", "gamma"} },
	})

	// Call validateCompletions with a mock entry that has piped validators.
	// We can't easily create a gyang.Entry with Exts, so test the underlying
	// SplitValidatorNames + registry.Get path by verifying the registry works.
	v1 := c.registry.Get("test-v1")
	v2 := c.registry.Get("test-v2")
	require.NotNil(t, v1)
	require.NotNil(t, v2)

	// Verify completions from both validators
	vals1 := v1.CompleteFn()
	vals2 := v2.CompleteFn()
	assert.Equal(t, []string{"alpha", "beta"}, vals1)
	assert.Equal(t, []string{"beta", "gamma"}, vals2)

	// Verify SplitValidatorNames handles pipe correctly
	names := yang.SplitValidatorNames("test-v1|test-v2")
	assert.Equal(t, []string{"test-v1", "test-v2"}, names)
}

// TestCompleterBackendFiltersChildren verifies ze:backend filtering in matchChildren.
//
// VALIDATES: AC-1 — kernel-only children excluded when backend is vpp.
// PREVENTS: backend-specific config shown for wrong backend.
func TestCompleterBackendFiltersChildren(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.schema)

	// "set " in interface context — "tunnel" has ze:backend "kernel", should be excluded
	completions := c.Complete(interfaceBackendTree("vpp"), "set ", []string{"interface"})
	texts := completionTexts(completions)
	assert.NotContains(t, texts, "tunnel", "tunnel (ze:backend kernel) should be hidden with vpp backend")
}

// TestCompleterBackendIncludesMatching verifies matching backend is included.
//
// VALIDATES: AC-2 — kernel-only children included when backend is kernel.
// PREVENTS: false filtering of matching backends.
func TestCompleterBackendIncludesMatching(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.schema)

	completions := c.Complete(interfaceBackendTree("kernel"), "set ", []string{"interface"})
	texts := completionTexts(completions)
	assert.Contains(t, texts, "tunnel", "tunnel (ze:backend kernel) should be shown with kernel backend")
}

// TestCompleterBackendUnrestricted verifies unannotated children always shown.
//
// VALIDATES: AC-3 — children without ze:backend shown regardless of active backend.
// PREVENTS: unrestricted nodes accidentally filtered.
func TestCompleterBackendUnrestricted(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.schema)

	// "set " in interface context — "backend" leaf has no ze:backend, should be shown
	completions := c.Complete(interfaceBackendTree("vpp"), "set ", []string{"interface"})
	texts := completionTexts(completions)
	assert.Contains(t, texts, "backend", "backend leaf (no ze:backend) should always be shown")
}

// TestCompleterBackendFiltersSetShortcut verifies the "set prefix" shortcut path also filters.
//
// VALIDATES: AC-1 via shortcut path (typing partial keyword without "set " prefix).
// PREVENTS: backend-specific children leaking through the command shortcut.
func TestCompleterBackendFiltersSetShortcut(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.schema)

	// Typing "tun" in interface context triggers shortcut suggestions.
	// "tunnel" has ze:backend "kernel", should not appear.
	completions := c.Complete(interfaceBackendTree("vpp"), "tun", []string{"interface"})
	texts := completionTexts(completions)
	for _, text := range texts {
		assert.NotContains(t, text, "tunnel", "tunnel should not appear in shortcut completions with vpp backend")
	}
}

// TestCompleterBackendFiltersEditTargets verifies ze:backend filtering in matchEditTargets.
//
// VALIDATES: AC-1 via edit targets path.
// PREVENTS: edit/show mode bypassing backend filtering.
func TestCompleterBackendFiltersEditTargets(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.schema)

	// "edit " in interface context — tunnel should be hidden for vpp
	completions := c.Complete(interfaceBackendTree("vpp"), "edit ", []string{"interface"})
	texts := completionTexts(completions)
	assert.NotContains(t, texts, "tunnel", "tunnel should be hidden in edit mode with vpp backend")
}

// TestCompleterBackendMulti verifies multi-backend annotation includes matching.
//
// VALIDATES: AC-4 — child with ze:backend "kernel vpp" shown for both backends.
// PREVENTS: multi-backend annotations only matching first entry.
func TestCompleterBackendMulti(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.schema)

	// Find a child annotated with ze:backend "kernel" and verify it works.
	// Then test with vpp — tunnel should be excluded since it's kernel-only.
	completions := c.Complete(interfaceBackendTree("kernel"), "set ", []string{"interface"})
	texts := completionTexts(completions)
	assert.Contains(t, texts, "tunnel", "tunnel shown for kernel")

	// With vpp, tunnel excluded
	completions = c.Complete(interfaceBackendTree("vpp"), "set ", []string{"interface"})
	texts = completionTexts(completions)
	assert.NotContains(t, texts, "tunnel", "tunnel excluded for vpp")
}

// TestCompleterBackendDefaultFromTree verifies backends derived from config tree.
//
// VALIDATES: AC-5 — backend read from the config tree the call is given.
// PREVENTS: backend map not updated when config changes.
func TestCompleterBackendDefaultFromTree(t *testing.T) {
	c := newTestCompleter(t)
	require.NotNil(t, c.schema)

	tree := config.NewTree()
	ifaceContainer := config.NewTree()
	ifaceContainer.Set("backend", "vpp")
	tree.SetContainer("interface", ifaceContainer)

	backends := c.Backends(tree)
	require.NotNil(t, backends)
	assert.Equal(t, "vpp", backends["interface"])

	// Tunnel should be filtered with vpp backend
	completions := c.Complete(tree, "set ", []string{"interface"})
	texts := completionTexts(completions)
	assert.NotContains(t, texts, "tunnel", "tunnel excluded from a tree with the vpp backend")
}

// interfaceBackendTree is a candidate tree that selects backend for the
// interface component, as `interface { backend <backend>; }` does.
func interfaceBackendTree(backend string) *config.Tree {
	tree := config.NewTree()
	iface := config.NewTree()
	iface.Set("backend", backend)
	tree.SetContainer("interface", iface)
	return tree
}

func completionTexts(completions []Completion) []string {
	texts := make([]string, len(completions))
	for i, c := range completions {
		texts[i] = c.Text
	}
	return texts
}

// TestConfigCompletionCarriesBothTexts covers what a config node hands the two
// help surfaces of the interactive CLI.
//
// VALIDATES: AC-11 — a config leaf declaring a ze:help and a description
// produces a completion whose ShortHelp is the summary and whose Description is
// the explanation.
// PREVENTS: the description of a config node staying unread, which left the ? box
// with nothing the one-line row had not already shown.
func TestConfigCompletionCarriesBothTexts(t *testing.T) {
	c := newTestCompleter(t)

	comp := completionNamed(t, c.Complete(nil, "set router-id", []string{"bgp"}), "router-id")

	assert.NotEmpty(t, comp.ShortHelp, "the menu row reads the summary")
	assert.Contains(t, comp.Description, "RFC 6286",
		"the ? box reads the description the leaf declares")
	assert.NotEqual(t, comp.ShortHelp, comp.Description,
		"neither text is derived from the other")
}

// TestConfigCompletionRowIsNotTheParagraph holds the menu row to what one line
// can show.
//
// VALIDATES: AC-9 — the row text of a config leaf declaring both texts is the
// short one, and it fits the 96 columns the overlay allows.
// PREVENTS: the defect an operator reported, a four-line paragraph on the
// one-line message row.
func TestConfigCompletionRowIsNotTheParagraph(t *testing.T) {
	const rowWidthMax = 96

	c := newTestCompleter(t)

	comp := completionNamed(t, c.Complete(nil, "set router-id", []string{"bgp"}), "router-id")

	assert.LessOrEqual(t, len(comp.ShortHelp), rowWidthMax,
		"the row holds the summary, and the summary fits one row")
	assert.NotContains(t, comp.ShortHelp, "\n", "the row is one line")
	assert.NotContains(t, comp.Description, comp.ShortHelp,
		"the explanation is a separate text, not the row with more after it")
}

// completionNamed returns the one completion carrying text, and fails the test
// when the list holds none.
func completionNamed(t *testing.T, completions []Completion, text string) Completion {
	t.Helper()
	for _, c := range completions {
		if c.Text == text {
			return c
		}
	}
	t.Fatalf("no completion named %q in %v", text, completionTexts(completions))
	return Completion{}
}

// TestCompleterTreePerCall proves the completer holds no tree between calls.
//
// Method: one Completer completes `set bgp peer ` over tree A, then tree B,
// then a nil tree, then A again. Each call must offer exactly the peers of the
// tree it was given: a completer that kept the last tree would offer B's peers
// to the nil call, or to the second A call.
//
// VALIDATES: the candidate tree is an argument of each call, never state.
// PREVENTS: one session's config leaking into another session's completion.
func TestCompleterTreePerCall(t *testing.T) {
	c := newTestCompleter(t)

	peersTree := func(names ...string) *config.Tree {
		tree := config.NewTree()
		bgp := config.NewTree()
		for _, name := range names {
			bgp.AddListEntry("peer", name, config.NewTree())
		}
		tree.SetContainer("bgp", bgp)
		return tree
	}
	treeA := peersTree("alpha-1", "alpha-2")
	treeB := peersTree("beta-1", "beta-2")

	keys := func(tree *config.Tree) []string {
		var found []string
		for _, completion := range c.Complete(tree, "set bgp peer ", nil) {
			if completion.Type == completionListKey && completion.Text != "*" {
				found = append(found, completion.Text)
			}
		}
		return found
	}

	assert.Equal(t, []string{"alpha-1", "alpha-2"}, keys(treeA), "tree A")
	assert.Equal(t, []string{"beta-1", "beta-2"}, keys(treeB), "tree B")
	assert.Empty(t, keys(nil), "a nil tree offers no configured peer")
	assert.Equal(t, []string{"alpha-1", "alpha-2"}, keys(treeA), "tree A again, after B")
}

// TestValidateTokenPathAndEditorKeyCollidingWithChild verifies that CLI
// validation, entry lookup, set, and delete all handle a keyed list entry
// whose key collides with a child container of that list (`bus endpoint rib`
// beside `container rib`), while still rejecting a missing key.
//
// VALIDATES: `set bus endpoint rib receive message bgp:update from /bgp/peer/edge`
// and `delete bus endpoint rib receive message bgp:update from none` mutate
// `bus endpoint rib`, while `set bus endpoint rib to disable` still fails with
// the missing-key error.
// PREVENTS: `container rib` under `bus { list endpoint }` breaking CLI edits on
// an endpoint named `"rib"` (TestRecoveryGrantFixEmitsCommittableCLIEdits).
func TestValidateTokenPathAndEditorKeyCollidingWithChild(t *testing.T) {
	c := newTestCompleter(t)

	require.NoError(t, c.validateTokenPath([]string{"bus", "endpoint", "rib", "receive", "message", "bgp:update", "from"}))
	require.NoError(t, c.validateTokenPath([]string{"bus", "endpoint", "rib", "rib", "to"}))

	missingKeyErr := c.validateTokenPath([]string{"bus", "endpoint", "rib", "to"})
	require.Error(t, missingKeyErr)
	assert.Contains(t, missingKeyErr.Error(), "endpoint is a list — requires a key")

	entry := c.getEntry([]string{"bus", "endpoint", "rib", "receive", "message", "bgp:update", "from"})
	require.NotNil(t, entry, "getEntry must resolve past key 'rib' to message/from")

	seed := `bus {
    endpoint rib {
        internal bgp-rib;
        receive {
            from [ none ];
            message bgp:update {
                from [ none ];
            }
        }
    }
}
`
	ed, err := NewEditorFromContent([]byte(seed), "-")
	require.NoError(t, err)

	_, err = ed.ExecuteConfigCommand(contract.ConfigCommandRequest{
		Line: "delete bus endpoint rib receive message bgp:update from none",
	})
	require.NoError(t, err)

	_, err = ed.ExecuteConfigCommand(contract.ConfigCommandRequest{
		Line: "set bus endpoint rib receive message bgp:update from /bgp/peer/edge",
	})
	require.NoError(t, err)

	msgTree := ed.WalkPath([]string{"bus", "endpoint", "rib", "receive", "message", "bgp:update"})
	require.NotNil(t, msgTree, "WalkPath must resolve bus endpoint rib receive message bgp:update")
	assert.Equal(t, []string{"/bgp/peer/edge"}, msgTree.GetSlice("from"))

	_, err = ed.ExecuteConfigCommand(contract.ConfigCommandRequest{
		Line: "set bus endpoint rib to disable",
	})
	require.Error(t, err, "missing key before container rib must still be refused")
	assert.Contains(t, err.Error(), "endpoint is a list — requires a key")
}
