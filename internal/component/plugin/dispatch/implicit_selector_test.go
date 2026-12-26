// implicit_selector_test.go pins which leaf a bare token between two key tokens
// fills, for the shapes the command tree actually declares.

package dispatch

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestImplicitSelectorPrefersThePatternlessLeaf covers the shape of `request peer
// <selector> refresh <family>`: an inline selector beside a typed trailing value.
//
// VALIDATES: a leaf that states a pattern is a typed value, not the inline slot, so
// declaring one leaves the selector unambiguous.
// PREVENTS: counting both leaves as candidates, which answers nil and makes
// MatchCommandTokens fail the whole match.
func TestImplicitSelectorPrefersThePatternlessLeaf(t *testing.T) {
	family := regexp.MustCompile(`^[a-z0-9-]+/[a-z0-9-]+$`)
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("family", nil, []*regexp.Regexp{family}, command.ArgOptions{Mandatory: true})),
	}

	def := implicitSelectorDef([]string{"request", "peer", "refresh"}, defs)
	require.NotNil(t, def, "the pattern-less leaf is the inline selector")
	assert.Equal(t, "selector", def.Name())
}

// TestImplicitSelectorIsNoOtherLeaf pins that a lone mandatory string is guessed
// only when it is the selector, whether or not it states a pattern.
//
// VALIDATES: the leaf of `request plugin restart <name>`, and a family left alone,
// fill no inline slot.
// PREVENTS: `request bgp-rib plugin restart` running a command its text does not
// begin with, past an authorization entry on that command.
// MUTATION: drop the SelectorLeaf check of command.ImplicitInvocationArg.
func TestImplicitSelectorIsNoOtherLeaf(t *testing.T) {
	name := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))
	family := commandtest.Must(command.NewStringArg("family", nil, []*regexp.Regexp{regexp.MustCompile(`^\S+$`)}, command.ArgOptions{Mandatory: true}))

	assert.Nil(t, implicitSelectorDef([]string{"request", "plugin", "restart"}, []command.ArgDef{name}))
	assert.Nil(t, implicitSelectorDef([]string{"request", "peer", "refresh"}, []command.ArgDef{family}))
}

// TestImplicitSelectorRefusesTwoPatternlessLeaves keeps the widening narrow.
//
// VALIDATES: ambiguity is still refused, so no command that resolves today
// resolves differently.
// PREVENTS: reading "prefer the pattern-less one" as "take the first one".
func TestImplicitSelectorRefusesTwoPatternlessLeaves(t *testing.T) {
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("peer", nil, nil, command.ArgOptions{Mandatory: true})),
	}

	assert.Nil(t, implicitSelectorDef([]string{"create", "interface", "veth"}, defs))
}

// TestImplicitSelectorTakesALonePatternedLeaf pins the case where the only
// candidate states a pattern.
//
// VALIDATES: a sole patterned leaf still fills the inline slot, which is what
// the shipped rule did.
// PREVENTS: turning the preference into a ban and losing a command that
// resolves today.
func TestImplicitSelectorTakesALonePatternedLeaf(t *testing.T) {
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("selector", nil, []*regexp.Regexp{regexp.MustCompile(`^\S+$`)}, command.ArgOptions{Mandatory: true})),
	}

	def := implicitSelectorDef([]string{"show", "bgp", "detail"}, defs)
	require.NotNil(t, def)
	assert.Equal(t, "selector", def.Name())
}
