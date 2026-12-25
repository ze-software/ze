// Design: docs/architecture/bgp/replay-cursor.md -- stateful cursor for replay batching
// Overview: update_text.go — handleUpdate dispatch, parsedAttrs, snapshot, parseCommonAttributeText
// Related: update_text_nlri.go — parseNLRISection (nlri and mp sections)
package update

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/instancekey"
)

var (
	errCursorNoCursorState = errors.New("no cursor state; first update cursor must include attributes")
	errCursorMissingNLRI   = errors.New("update cursor requires an nlri or mp section (or done)")
	errCursorDelMissingKW  = errors.New("del requires attribute keyword")
)

// cursors stores the attribute cursor state of each cursorID.
var cursors sync.Map

// cursorID finds one cursor: the process that sends the commands, and the peer
// selector they name. process is the zero Key for the commands of the operator,
// which no process sends. The two parts stay two values, because the name of a
// process may hold any separator.
type cursorID struct {
	process instancekey.Key
	peer    string
}

// clearCursorsOf removes all cursor entries of one process.
// Called from cleanupProcess when a plugin exits without sending "done".
func clearCursorsOf(process instancekey.Key) {
	cursors.Range(func(key, _ any) bool {
		if id, ok := key.(cursorID); ok && id.process == process {
			cursors.Delete(key)
		}
		return true
	})
}

// handleUpdateCursor handles: send bgp <selector> update cursor ...
// Maintains a stateful attribute cursor per (plugin, peer) pair.
// Delta encoding: only changed attributes need to be sent after the first command.
func handleUpdateCursor(ctx *pluginserver.CommandContext, args []string) (*plugin.Response, error) {
	_, errResp, err := pluginserver.RequireBGP(ctx, noBGPConsequence)
	if err != nil {
		return errResp, err
	}

	if len(args) == 0 {
		return nil, errCursorMissingNLRI
	}

	key := cursorID{peer: ctx.PeerSelector()}
	if ctx.Process != nil {
		key.process = ctx.Process.Key()
	}

	args = resolveAliases(args)

	if args[0] == "done" {
		cursors.Delete(key)
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{"cursor": "cleared"},
		}, nil
	}

	existing, hasCursor := cursors.Load(key)
	var attrs *parsedAttrs
	if hasCursor {
		src, ok := existing.(*parsedAttrs)
		if ok {
			attrs = deepCopyAttrs(src)
		}
	}

	i := 0
	hasAttrChanges := false

	for i < len(args) {
		token := args[i]

		if token == kwNLRI || token == kwMP {
			break
		}

		if token == kwDel {
			if i+1 >= len(args) {
				return nil, errCursorDelMissingKW
			}
			delTarget := textparse.ResolveAlias(args[i+1])
			if attrs != nil {
				clearAttr(attrs, delTarget)
			}
			hasAttrChanges = true
			i += 2
			continue
		}

		if isAttributeKeyword(token) || token == textparse.KWNextHop {
			if attrs == nil {
				attrs = &parsedAttrs{}
			}
			if token == textparse.KWNextHop {
				consumed, parseErr := parseNhopFlat(args[i:], attrs)
				if parseErr != nil {
					return nil, parseErr
				}
				i += consumed
			} else {
				extra, parseErr := parseCommonAttributeText(updateCursorCommand, token, args, i, attrs)
				if parseErr != nil {
					return nil, parseErr
				}
				if extra == 0 {
					return nil, fmt.Errorf("missing value for %s", token)
				}
				i += 1 + extra
			}
			hasAttrChanges = true
			continue
		}

		return nil, fmt.Errorf("unexpected token in cursor command: %s", token)
	}

	if i >= len(args) || !isNLRISectionKeyword(args[i]) {
		return nil, errCursorMissingNLRI
	}

	if attrs == nil {
		return nil, errCursorNoCursorState
	}

	if hasAttrChanges || !hasCursor {
		cursors.Store(key, deepCopyAttrs(attrs))
	}

	wire, nh, nlriAcc := attrs.snapshot()
	wire, err = withRawAttrs(wire, attrs.Raw)
	if err != nil {
		return nil, err
	}

	var groups []bgptypes.NLRIGroup
	for i < len(args) && isNLRISectionKeyword(args[i]) {
		result, parseErr := parseNLRISection(args[i:], nlriAcc, nh)
		if parseErr != nil {
			return nil, parseErr
		}
		if len(result.Announce) > 0 || len(result.Withdraw) > 0 {
			groups = append(groups, bgptypes.NLRIGroup{
				Family:   result.Family,
				Announce: result.Announce,
				NextHop:  nh,
				Wire:     wire,
			})
		}
		i += result.Consumed
	}

	if len(groups) == 0 {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{"announced": 0},
		}, nil
	}

	return DispatchNLRIGroups(ctx, groups)
}

// deepCopyAttrs creates an independent copy of parsedAttrs.
func deepCopyAttrs(src *parsedAttrs) *parsedAttrs {
	dst := *src
	if src.ASPath != nil {
		dst.ASPath = make([]uint32, len(src.ASPath))
		copy(dst.ASPath, src.ASPath)
	}
	if src.ASPathAttr != nil {
		segs := make([]attribute.ASPathSegment, len(src.ASPathAttr.Segments))
		for i, seg := range src.ASPathAttr.Segments {
			asns := make([]uint32, len(seg.ASNs))
			copy(asns, seg.ASNs)
			segs[i] = attribute.ASPathSegment{Type: seg.Type, ASNs: asns}
		}
		dst.ASPathAttr = &attribute.ASPath{Segments: segs}
	}
	if src.Communities != nil {
		dst.Communities = make([]uint32, len(src.Communities))
		copy(dst.Communities, src.Communities)
	}
	if src.LargeCommunities != nil {
		dst.LargeCommunities = make([]bgptypes.LargeCommunity, len(src.LargeCommunities))
		copy(dst.LargeCommunities, src.LargeCommunities)
	}
	if src.ExtendedCommunities != nil {
		dst.ExtendedCommunities = make([]attribute.ExtendedCommunity, len(src.ExtendedCommunities))
		copy(dst.ExtendedCommunities, src.ExtendedCommunities)
	}
	if src.IPv6ExtendedCommunities != nil {
		dst.IPv6ExtendedCommunities = make([]attribute.IPv6ExtendedCommunity, len(src.IPv6ExtendedCommunities))
		copy(dst.IPv6ExtendedCommunities, src.IPv6ExtendedCommunities)
	}
	if src.Raw != nil {
		dst.Raw = slices.Clone(src.Raw)
	}
	if src.Labels != nil {
		dst.Labels = make([]uint32, len(src.Labels))
		copy(dst.Labels, src.Labels)
	}
	return &dst
}

// clearAttr removes an attribute from the cursor by keyword.
func clearAttr(attrs *parsedAttrs, keyword string) {
	switch keyword {
	case kwOrigin:
		attrs.Origin = nil
	case kwMED:
		attrs.MED = nil
	case kwLocalPref:
		attrs.LocalPreference = nil
	case kwASPath:
		attrs.ASPath = nil
		attrs.ASPathAttr = nil
		attrs.AllowASSet = false
	case kwCommunity:
		attrs.Communities = nil
	case kwLargeCommunity:
		attrs.LargeCommunities = nil
	case kwExtendedCommunity:
		attrs.ExtendedCommunities = nil
		attrs.IPv6ExtendedCommunities = nil
	case textparse.KWAttribute:
		attrs.Raw = nil
	case textparse.KWNextHop:
		attrs.NextHop = netip.Addr{}
		attrs.NextHopPolicy = bgptypes.NextHopUnset
	}
}

// isNLRISectionKeyword reports whether token opens an NLRI section: nlri for
// the legacy fields, mp for MP_REACH_NLRI and MP_UNREACH_NLRI.
func isNLRISectionKeyword(token string) bool {
	return token == kwNLRI || token == kwMP
}
