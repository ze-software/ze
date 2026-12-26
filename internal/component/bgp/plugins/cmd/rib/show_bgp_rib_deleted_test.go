// Design: docs/architecture/api/commands.md — no backward compatibility to earlier command spellings (the 2026-12-13 row)
// Related: show_rib_provider.go — the bgp provider of show rib, the one route left to BGP's table
// Related: rib.go — the registrations from which show bgp rib and show bgp rib rpf are deleted

package rib

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The BGP value kinds the bgp provider's keys and redirect name.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"

	// show bgp, its YANG node and the child boundary that confines its
	// declarations, so a word after it that names no child resolves nothing.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/peer"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	// show rib, opened to providers, with its shared keys, views and default
	// selector, and the kinds they name.
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/opererr"
)

// deletedShowRIBResolver resolves show rib as the dispatcher does, with no
// leaf, so the word after it is judged by its default selector, which takes
// bgp as the protocol, and the stages after it by the bgp provider's set.
func deletedShowRIBResolver(words []string) (command.CommandResolution, error) {
	if len(words) < 2 {
		return command.CommandResolution{}, nil
	}
	if !strings.EqualFold(strings.Join(words[:2], " "), ribProviderCommand) {
		return command.CommandResolution{}, nil
	}
	return command.CommandResolution{Path: ribProviderCommand, Consumed: 2, Known: true, HoldsArgDefs: true}, nil
}

// deletedLineRefusal reads input as the dispatcher does and answers the
// refusal it gets, from the line reading or from its residual judgment, or
// nil when the line is accepted.
func deletedLineRefusal(t *testing.T, input string) error {
	t.Helper()
	line, err := command.ReadDispatchLineWith(input, deletedShowRIBResolver)
	if err != nil {
		return err
	}
	return line.ResidualRefusal()
}

// TestShowBGPRibDeleted proves that show bgp rib, show bgp rib rpf and the
// `| sent` view are deleted with Ze's ordinary refusal and nothing that
// recognizes them: `rib` after show bgp is a word show bgp does not take,
// refused like any other word with a fix that names no replacement; no YANG
// node, builtin registration, default selector, leftover-word redirect, pipe
// declaration, answer shape, column order or address field reaches either
// path; and `| sent` after show rib bgp is an unknown view whose refusal does
// not point at `| advertised`. Positive controls keep each absence honest:
// show bgp and BGP's surviving rib commands are in the schema, and
// `show rib bgp | advertised` is read with no refusal.
//
// VALIDATES: AC-4 and AC-5 of spec-show-rib-4-bgp-commands (Ruling 2, the
// 2026-12-13 row of docs/architecture/api/commands.md).
// PREVENTS: a deleted spelling still answering, a refusal that names its
// replacement (an alias by another name), a declaration of the deleted path
// surviving its handler, or `| sent` kept as a second spelling of
// `| advertised`.
func TestShowBGPRibDeleted(t *testing.T) {
	t.Run("rib after show bgp is a word show bgp does not take", func(t *testing.T) {
		// The dispatcher records show bgp's path when it registers the command.
		require.NoError(t, command.RegisterCommandPath("show bgp"))
		for _, line := range []string{
			"show bgp rib",
			"show bgp rib 192.0.2.0/24",
			"show bgp rib | best",
			"show bgp rib rpf family ipv4/unicast address 192.0.2.1",
		} {
			canonical, err := command.CanonicalLine(line)
			refusal, refused := errors.AsType[*opererr.Error](err)
			require.True(t, refused, "%q: want the ordinary refusal, got %v", line, err)
			assert.Empty(t, canonical, "%q: a refused line answers no canonical line", line)
			assert.Contains(t, refusal.Problem(), "rib", "%q: the problem quotes the word", line)
			assert.Contains(t, refusal.Problem(), "which show bgp does not take", "%q: rib is no child of show bgp", line)
			for _, replacement := range []string{"show rib", "rib bgp", "rpf", "| advertised"} {
				assert.NotContains(t, refusal.Fix(), replacement, "%q: the fix names no replacement", line)
			}
			for _, word := range []string{"retired", "renamed", "moved", "deprecated"} {
				assert.NotContains(t, strings.ToLower(refusal.Error()), word, "%q: nothing recognizes a former spelling", line)
			}
		}
	})

	t.Run("no schema node, registration or declaration names it", func(t *testing.T) {
		resolved, err := configyang.DefaultLoader()
		require.NoError(t, err)
		tree := configyang.BuildCommandTree(resolved)
		require.NotNil(t, command.FindNode(tree, []string{"show", "bgp"}), "control: show bgp is in the schema")
		require.NotNil(t, command.FindNode(tree, strings.Fields(cmdRibClearIn)), "control: ze-rib-cmd.yang is loaded")
		// The two deleted commands, and paths under them that an earlier
		// release retired, which must resolve nothing once their parent is gone.
		for _, path := range []string{
			"show bgp rib", "show bgp rib rpf",
			"show bgp rib status", "show bgp rib best", "show bgp rib best status", "show bgp rib protocol",
		} {
			assert.Nil(t, command.FindNode(tree, strings.Fields(path)), "the command schema holds no %s node", path)
			for _, registration := range plugindispatch.AllBuiltinRPCs() {
				assert.NotEqual(t, path, registration.PluginCommand, "no builtin serves %s", path)
			}
			_, selects := command.DefaultSelectorForCommand(path)
			assert.False(t, selects, "%s declares no default selector", path)
			_, redirects := command.LeftoverRedirectForCommand(path)
			assert.False(t, redirects, "%s registers no leftover-word redirect", path)
			assert.Empty(t, command.PipeFiltersForCommand(path), "%s declares no pipe operation", path)
			_, shaped := command.ShapeForCommand(path)
			assert.False(t, shaped, "%s declares no answer shape", path)
			assert.Empty(t, command.ColumnsForCommand(path), "%s declares no column order", path)
			assert.Empty(t, command.AddressFieldsForCommand(path), "%s declares no address field", path)
		}
	})

	t.Run("| sent is an unknown view of show rib bgp", func(t *testing.T) {
		require.NoError(t, deletedLineRefusal(t, "show rib bgp | advertised"), "control: | advertised is a view of show rib bgp")
		for _, line := range []string{"show rib bgp | sent", "show rib | limit protocol bgp | sent"} {
			refusal := deletedLineRefusal(t, line)
			require.Error(t, refusal, "%q: | sent is deleted", line)
			assert.Contains(t, refusal.Error(), "sent", "%q: the refusal names the operation", line)
			assert.NotContains(t, refusal.Error(), "show rib bgp | advertised", "%q: the refusal names no replacement", line)
			assert.NotContains(t, refusal.Error(), "another spelling", "%q: nothing recognizes a former spelling", line)
		}
	})
}
