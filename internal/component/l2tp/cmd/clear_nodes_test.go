// Design: docs/architecture/api/commands.md -- a word after a command its node does not declare is refused
// Related: l2tp.go -- handleTunnelTeardown, parseIDArg
// Related: session_teardown.go -- parseSessionTeardownRequest
// Related: session_teardown_match.go -- parseSessionTeardownUser, parseSessionTeardownAddress

package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang"   // Registers the model's argument definitions every route judges against.
	_ "github.com/ze-software/ze/internal/component/l2tp/cmd/yang" // Registers ze-l2tp-cmd, the clear l2tp nodes under test.
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	pathClearTunnelID       = "clear l2tp tunnel id"
	pathClearSessionID      = "clear l2tp session id"
	pathClearSessionUser    = "clear l2tp session user"
	pathClearSessionAddress = "clear l2tp session address"
)

// clearSenderLine is one clear l2tp line a sender types: the command path and
// the words after it.
type clearSenderLine struct {
	path  string
	words []string
}

// clearSenderLines holds each clear l2tp line shape a sender types today: the
// functional fixture (internal/test/fixture/plugin_fixture_16_l2tp.go sends
// `clear l2tp tunnel id <tid>` and `clear l2tp session id <sid>`), the
// dispatcher tests of the l2tp package, and the forms docs/guide/l2tp.md
// documents with their qualifiers and disconnect audit.
func clearSenderLines() []clearSenderLine {
	birth := "l2tp-" + strings.Repeat("0", 28) + "1917"
	return []clearSenderLine{
		{pathClearTunnelID, []string{"6352"}},
		{pathClearTunnelID, []string{"65535"}},
		{pathClearSessionID, []string{"17602"}},
		{pathClearSessionID, []string{"7", "expected-id", birth}},
		{pathClearSessionID, []string{"7", "tunnel-id", "17", "listener", "127.0.0.1:1917", "expected-id", birth}},
		{pathClearSessionID, []string{"7", "actor", "noc", "cause", "6", "reason", "planned", "maintenance"}},
		{pathClearSessionUser, []string{"alice@example.net"}},
		{pathClearSessionUser, []string{"alice@example.net", "reason", "maintenance"}},
		{pathClearSessionAddress, []string{"192.0.2.10"}},
		{pathClearSessionAddress, []string{"192.0.2.10", "actor", "noc", "cause", "6"}},
	}
}

// parseClearLine runs the words the dispatcher judged through the parser the
// path's handler runs on them, and answers its refusal, nil when it reads
// them.
func parseClearLine(t *testing.T, path string, tokens []string) error {
	t.Helper()
	var refusal *opererr.Error
	switch path {
	case pathClearTunnelID:
		_, err := parseIDArg(tokens, argTunnelID)
		return err
	case pathClearSessionID:
		_, refusal = parseSessionTeardownRequest(tokens)
	case pathClearSessionUser:
		_, refusal = parseSessionTeardownUser(tokens)
	case pathClearSessionAddress:
		_, refusal = parseSessionTeardownAddress(tokens)
	default:
		t.Fatalf("no handler parser for %q", path)
	}
	if refusal != nil {
		return refusal
	}
	return nil
}

// TestClearL2TPSenderLinesPassTheDispatcher proves every clear l2tp line a
// sender types is judged valid against the leaves ze-l2tp-cmd.yang declares,
// as the dispatcher judges it (command.ValidateModelArgs), and that the words
// it hands the handler are the ones its parser reads.
//
// VALIDATES: `clear l2tp tunnel id 6352` and `clear l2tp session id 17602`, the
// fixture's lines, and the session id, user and address forms with their
// qualifiers and audit reach the handler's parser, which accepts them.
// PREVENTS: the dispatcher refusing, as words the command does not take, the
// tunnel or session ID of a teardown, because the node declared no leaf.
func TestClearL2TPSenderLinesPassTheDispatcher(t *testing.T) {
	for _, line := range clearSenderLines() {
		validated, err := command.ValidateModelArgs(line.path, line.words, nil)
		require.NoError(t, err, "%s %q", line.path, line.words)
		tokens := validated.Tokens()
		require.NotEmpty(t, tokens, "%s %q", line.path, line.words)
		assert.Equal(t, line.words[0], tokens[0], "%s hands its handler the ID, name or address first", line.path)
		assert.NoError(t, parseClearLine(t, line.path, tokens), "%s %q", line.path, tokens)
	}
}

// TestClearL2TPIDOutsideOneTo65535IsRefused proves the string-typed tunnel and
// session ID leaves (grammar rule R8) refuse at dispatch what their uint16
// range refused: 0, which RFC 2661 Section 5.3 reserves, a value above 65535
// and a word that is not a decimal number, each with the value fault that says
// why. Every edge of the pattern's alternation is accepted, and a leading zero
// stays accepted, as the uint16 parse accepted it.
//
// VALIDATES: `clear l2tp tunnel id 0`, `65536` and `abc`, and the same words
// after `clear l2tp session id`, are refused by the model with a
// ValueArgumentError whose why names 1 to 65535 and RFC 2661; 1, 65535, each
// alternation edge and 007 pass the model and the handler's parser.
// PREVENTS: a string ID pattern that lets 0 or a value above 65535 reach a
// teardown handler, or that refuses an ID Ze can assign.
func TestClearL2TPIDOutsideOneTo65535IsRefused(t *testing.T) {
	refused := []string{"0", "00", "65536", "65540", "65600", "66000", "70000", "99999", "100000", "abc", "+1"}
	accepted := []string{"1", "9", "10", "9999", "10000", "59999", "60000", "64999", "65000",
		"65499", "65500", "65529", "65530", "65535", "007"}
	for _, path := range []string{pathClearTunnelID, pathClearSessionID} {
		for _, word := range refused {
			_, err := command.ValidateModelArgs(path, []string{word}, nil)
			require.Error(t, err, "%s %q", path, word)
			fault, isValueFault := errors.AsType[*command.ValueArgumentError](err)
			require.True(t, isValueFault, "%s %q answers the value fault, got %v", path, word, err)
			assert.Contains(t, fault.Why(), "from 1 to 65535", "%s %q", path, word)
			assert.Contains(t, fault.Why(), "RFC 2661", "%s %q", path, word)
		}
		for _, word := range accepted {
			validated, err := command.ValidateModelArgs(path, []string{word}, nil)
			require.NoError(t, err, "%s %q", path, word)
			tokens := validated.Tokens()
			require.NotEmpty(t, tokens, "%s %q", path, word)
			assert.Equal(t, word, tokens[0], "%s hands its handler the ID as typed", path)
			assert.NoError(t, parseClearLine(t, path, tokens), "%s %q", path, word)
		}
	}
}

// TestClearL2TPReasonBoundIsOnTheReasonAlone gives each session form a reason
// near its 256-character bound with the cause and the actor typed after it, so
// the words behind the reason keyword are more than 256 characters together.
//
// VALIDATES: a 240- and a 256-character reason followed by `cause 6 actor
// operator` pass the model and reach the handler's parser as three values, and
// a 257-character reason passes the model and is refused by the parser.
// PREVENTS: the model bounding the whole tail of the line, which refused a
// reason the handler accepts.
func TestClearL2TPReasonBoundIsOnTheReasonAlone(t *testing.T) {
	line := func(length int) []string {
		return []string{"5", "reason", strings.Repeat("r", length), "cause", "6", "actor", "operator"}
	}
	for _, length := range []int{240, 256} {
		validated, err := command.ValidateModelArgs(pathClearSessionID, line(length), nil)
		require.NoError(t, err, "a reason of %d characters", length)
		request, refusal := parseSessionTeardownRequest(validated.Tokens())
		require.Nil(t, refusal, "a reason of %d characters", length)
		assert.Equal(t, strings.Repeat("r", length), request.reason)
		assert.Equal(t, uint32(6), request.cause)
		assert.Equal(t, "operator", request.actor)
	}

	for path, selector := range map[string]string{
		pathClearSessionID:      "5",
		pathClearSessionUser:    "alice@example.net",
		pathClearSessionAddress: "192.0.2.10",
	} {
		words := line(257)
		words[0] = selector
		validated, err := command.ValidateModelArgs(path, words, nil)
		require.NoError(t, err, "%s: the model leaves the bound to the handler", path)
		refusal := parseClearLine(t, path, validated.Tokens())
		require.Error(t, refusal, path)
		assert.Contains(t, refusal.Error(), "longer than 256 characters", path)
	}
}

// TestClearL2TPStrayWordIsRefused proves a word typed after a clear l2tp
// line's grammar never reaches a teardown silently: the dispatcher refuses it
// after a tunnel ID, and after a session form, whose free-text reason takes
// the rest of the line, the handler's parser refuses it as no keyword it
// knows.
//
// VALIDATES: `clear l2tp tunnel id 6352 zzstray` is refused by the model, and
// each session form with a stray word is refused before any selection.
// PREVENTS: a declared rest-of-line reason turning a mistyped keyword into an
// accepted teardown.
func TestClearL2TPStrayWordIsRefused(t *testing.T) {
	const stray = "zzstray"
	_, err := command.ValidateModelArgs(pathClearTunnelID, []string{"6352", stray}, nil)
	require.Error(t, err, "a word after the tunnel ID")

	for _, line := range []clearSenderLine{
		{pathClearSessionID, []string{"7", stray}},
		{pathClearSessionUser, []string{"alice@example.net", stray}},
		{pathClearSessionAddress, []string{"192.0.2.10", stray}},
	} {
		validated, err := command.ValidateModelArgs(line.path, line.words, nil)
		if err != nil {
			continue
		}
		assert.Error(t, parseClearLine(t, line.path, validated.Tokens()), "%s %q", line.path, line.words)
	}
}
