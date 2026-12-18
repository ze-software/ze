// Design: docs/architecture/api/commands.md -- per-command | limit key types
//
// Related: rib_pipeline.go -- limitValueFault, the internal fault a value the
// dispatcher refused would meet here
//
// limit_value_dispatch_test.go links the declarations the dispatcher judges a
// `show rib bgp` line with, so this package's tests can assert the refusal an
// operator meets for a `| limit` value, which the key's value kind owns.

package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	// The BGP value kinds the `| limit` keys of show rib bgp name.
	bgpplugin "github.com/ze-software/ze/internal/component/bgp/plugin"
	// The RIB command plugin registers the bgp provider of show rib from
	// init(): its keys with their kinds, its views, and the declarations its
	// answer renders by.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib"
	"github.com/ze-software/ze/internal/component/command"

	// show rib, opened to providers, with its shared keys, views and default
	// selector, and the kinds they name.
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/opererr"
)

// providerCommand and providerProtocol are the command and the protocol the
// line operatorShowRIB selects BGP's table by, as the bgp provider is
// registered (bgp/plugins/cmd/rib, show_rib_provider.go).
const (
	providerCommand  = "show rib"
	providerProtocol = "bgp"
)

// dispatcherCanonical judges line as the dispatcher's line reader does
// (command.CanonicalLine), with show rib recorded as the dispatcher records
// it when the command registers, and answers the line that runs.
func dispatcherCanonical(t *testing.T, line string) string {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(providerCommand))
	canonical, err := command.CanonicalLine(line)
	require.NoError(t, err, "%q", line)
	return canonical
}

// The reasons aspathmatch.ParsePattern gives a refused `| limit path` value.
// The rib-path-pattern kind's check answers them, and the dispatcher's
// refusal carries them as its why in place of the kind's own sentence. They
// name no part of the pattern, because that refusal never echoes a
// malformed value.
const (
	// pathEndAnchorReason refuses a $ that is not directly after the last AS
	// number.
	pathEndAnchorReason = "The path pattern has an invalid end anchor: $ is read only directly after the last AS number, " +
		"as in 64501,64502$"
	// pathInvalidASNReason refuses an element that is not an AS number.
	pathInvalidASNReason = "The path pattern holds an invalid ASN: each element between commas is an AS number, " +
		"in plain decimal such as 64501 or in asdot such as 1.10"
)

// ribPathPatternWhy answers the rib-path-pattern kind's own sentence on the
// grammar (command.KindWhy), read from the registry rather than copied. A
// refusal of a malformed `| limit path` value carries the reason the kind's
// check gave instead (pathEndAnchorReason, pathInvalidASNReason), so this is
// the kind's description of a value, never the why of such a refusal.
func ribPathPatternWhy(t *testing.T) string {
	t.Helper()
	kind, registered := command.LookupValueKind(bgpplugin.ValueKindRIBPathPattern)
	require.True(t, registered, "the rib-path-pattern kind is not registered")
	why := command.KindWhy(kind)
	require.Contains(t, why, "$ directly after the last AS number", "the why states where $ goes")
	return why
}

// dispatcherRefusal judges line as dispatcherCanonical does and answers the
// operator refusal it must get, failing when the line is accepted.
func dispatcherRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(providerCommand))
	_, err := command.CanonicalLine(line)
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "%q: want an operator refusal, got %v", line, err)
	return refusal
}
