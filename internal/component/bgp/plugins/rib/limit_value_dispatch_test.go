// Design: docs/architecture/api/commands.md -- per-command | limit key types
//
// Related: rib_pipeline.go -- limitValueFault, the internal fault a value the
// dispatcher refused would meet here
//
// limit_value_dispatch_test.go links the declarations the dispatcher judges a
// `show bgp rib` line with, so this package's tests can assert the refusal an
// operator meets for a `| limit` value, which the key's value kind owns.

package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	// The BGP value kinds the `| limit` keys of show bgp rib name.
	bgpplugin "github.com/ze-software/ze/internal/component/bgp/plugin"
	// The RIB command plugin declares show bgp rib's pipe filters, key kinds,
	// default selector and retired spellings from init().
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// dispatcherCanonical judges line as the dispatcher's line reader does
// (command.CanonicalLine), with show bgp rib recorded as the dispatcher
// records it when the command registers, and answers the line that runs.
func dispatcherCanonical(t *testing.T, line string) string {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(cmdShowRIB))
	canonical, err := command.CanonicalLine(line)
	require.NoError(t, err, "%q", line)
	return canonical
}

// ribPathPatternWhy answers the why the dispatcher gives for every `| limit
// path` value the rib-path-pattern kind refuses: the kind's one sentence on
// the grammar, read from the registry rather than copied. The kind answers a
// verdict only, so the why is the same for every refused value.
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
	require.NoError(t, command.RegisterCommandPath(cmdShowRIB))
	_, err := command.CanonicalLine(line)
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "%q: want an operator refusal, got %v", line, err)
	return refusal
}
