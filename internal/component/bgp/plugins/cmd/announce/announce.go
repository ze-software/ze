// Design: docs/architecture/bgp/on-demand-origination.md -- on-demand route origination CLI verbs
// RFC: standards/rfc/short/rfc2545.md -- the next-hop value must be a global IPv6 address (handleAnnounceUnicast)

package announce

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/pkg/plugin/rpc"

	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	kwTag       = "tag"
	kwFor       = "for"
	kwSelector  = "selector"
	kwPrefix    = "prefix"
	kwKey       = "key"
	kwValue     = "value"
	kwFamily    = "family"
	kwNextHop   = "next-hop"
	kwCommunity = "community"
	kwSelf      = "self"
)

// fieldWithdrawn is the payload key every withdraw command answers with. It
// holds the number of tracked announcements the command removed.
//
// Three commands build a response at four places. Naming the key once is what
// keeps those answers reading the same to an operator.
const fieldWithdrawn = "withdrawn"

// maxTagLen is the character bound on a tag key and a tag value. It repeats the
// `length "1..64"` that ze-cli-announce-cmd.yang declares on the tag leaves,
// which the command dispatcher enforces first; this is the paired check for a
// caller that reaches parseTrailingOpts by another path.
const maxTagLen = 64

var (
	errMissingPrefix = errors.New("missing prefix")
	errTagTooLong    = errors.New("tag key or value exceeds 64 characters")

	// errTrailingOptUnclaimed names a word the operator typed in the options
	// region that no option keyword claims. Every caller hands parseTrailingOpts
	// a slice that starts at `tag`, starts at `for`, or is empty, so such a word
	// is always a mistake and never the next part of the command.
	//
	// This used to end the parse and return what had been read, which announced
	// a route the operator did not describe: `discard rate-limit 500` left the
	// rate limit on the floor and put a plain discard on the wire, with no error.
	errTrailingOptUnclaimed = errors.New("expected tag <key> <value> or for <duration>")

	errFlowspecRequiresAction    = errors.New("flowspec announce requires an action: rate-limit <bytes-per-sec>, discard, or community <action>")
	errCommunityRequiresAction   = errors.New("community requires an action, such as traffic-rate <asn> <rate> or redirect <asn> <target>")
	errFlowspecActionExtraTokens = errors.New("flowspec action does not use every token given to it")
	errRateLimitRequiresBytes    = errors.New("rate-limit requires a bytes-per-second value")
	errMissingFlowspecComponents = errors.New("flowspec announce requires at least one match component (e.g. destination-ipv4 <prefix>)")
)

var (
	registryMu     sync.Mutex
	globalRegistry *Registry
)

func getOrInitRegistry(ctx *plugindispatch.CommandContext) *Registry {
	registryMu.Lock()
	defer registryMu.Unlock()

	if globalRegistry != nil {
		return globalRegistry
	}
	bgpReactor, _, err := requireBGPReactor(ctx)
	if err != nil {
		return nil
	}
	// Expiry outlives the command that registered the route, but not the server.
	lifetime := context.Background()
	if ctx.Server != nil {
		lifetime = ctx.Server.Context()
	}
	globalRegistry = NewRegistry(func(sel *selector.Selector, batch bgptypes.NLRIBatch, sender plugin.Sender) error {
		return bgpReactor.WithdrawNLRIBatch(plugin.WithOriginRetirement(lifetime, batch.OriginRetirement), sel, batch, sender)
	})
	return globalRegistry
}

const cmdShowAnnouncements = "show announcements"

func effectiveInstance(ctx *plugindispatch.CommandContext) string {
	if ctx == nil {
		return ""
	}
	inst := ctx.Instance
	if inst == "" {
		inst = ctx.NetworkInstance
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

func init() {
	command.RegisterInstanceCommand(
		"send bgp unicast",
		"send bgp blackhole",
		"send bgp flowspec",
		"send bgp withdraw tag",
		"send bgp withdraw id",
		"send bgp withdraw all",
		cmdShowAnnouncements,
	)
	command.RegisterShape([]string{cmdShowAnnouncements}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowAnnouncements}, command.ColumnOrder{
		"id", "family", "selector", "tag-key", "tag-value", "source", "created", "expires",
	})
	command.RegisterAddressFields([]string{cmdShowAnnouncements})
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:announce-unicast", Handler: handleAnnounceUnicastCmd, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:announce-blackhole", Handler: handleAnnounceBlackholeCmd, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:announce-flowspec", Handler: handleAnnounceFlowspecCmd, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:withdraw-tag", Handler: handleWithdrawTag, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:withdraw-id", Handler: handleWithdrawID, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:withdraw-all", Handler: handleWithdrawAll, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:show-announcements", Handler: handleShowAnnouncements},
	)
}

// announceRegistry answers the reactor and the announcement registry the three
// announce commands share, or the response their caller owes when the reactor
// is down.
//
// It exists for the reason withdrawRegistry does: each form is its own command
// with its own wire method, so the reactor check that used to sit once in front
// of a keyword switch is owed three times.
func announceRegistry(ctx *plugindispatch.CommandContext) (bgptypes.BGPReactor, *Registry, *plugin.Response, error) {
	bgpReactor, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return nil, nil, errResp, err
	}
	reg := getOrInitRegistry(ctx)
	if reg == nil {
		refusal, refusalErr := refuseNoBGP()
		return nil, nil, refusal, refusalErr
	}
	return bgpReactor, reg, nil, nil
}

// handleAnnounceUnicastCmd answers `send bgp <selector> unicast <prefix> ...`.
func handleAnnounceUnicastCmd(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// MCP, REST, gRPC and the web form write the prefix after its keyword.
	args := ctx.ArgsOrSelector(validated.Tokens(), kwPrefix)
	bgpReactor, reg, errResp, err := announceRegistry(ctx)
	if err != nil {
		return errResp, err
	}
	return handleAnnounceUnicast(ctx, bgpReactor, reg, args)
}

// handleAnnounceBlackholeCmd answers `send bgp <selector> blackhole <prefix> ...`.
func handleAnnounceBlackholeCmd(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// MCP, REST, gRPC and the web form write the prefix after its keyword.
	args := ctx.ArgsOrSelector(validated.Tokens(), kwPrefix)
	bgpReactor, reg, errResp, err := announceRegistry(ctx)
	if err != nil {
		return errResp, err
	}
	return handleAnnounceBlackhole(ctx, bgpReactor, reg, args)
}

// handleAnnounceFlowspecCmd answers `send bgp <selector> flowspec <components> ...`.
func handleAnnounceFlowspecCmd(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	bgpReactor, reg, errResp, err := announceRegistry(ctx)
	if err != nil {
		return errResp, err
	}
	return handleAnnounceFlowspec(ctx, bgpReactor, reg, args)
}

type announceOpts struct {
	tagKey   string
	tagValue string
	duration time.Duration
}

// parseTrailingOpts reads the `tag <key> <value>` and `for <duration>` options
// every announce form ends with.
//
// The caller MUST pass only the options region: the slice starts at `tag`,
// starts at `for`, or is empty. Each caller finds that boundary itself, because
// each one has its own head grammar. handleAnnounceUnicast and
// handleAnnounceBlackhole stop their own keyword loop at the first option
// keyword, and splitFlowspecArgs cuts the region after the action.
func parseTrailingOpts(args []string) (announceOpts, error) {
	var opts announceOpts
	i := 0
	for i < len(args) {
		switch strings.ToLower(args[i]) {
		case kwTag:
			if i+2 >= len(args) {
				return opts, errors.New("tag requires <key> <value>")
			}
			if utf8.RuneCountInString(args[i+1]) > maxTagLen {
				return opts, errTagTooLong
			}
			if utf8.RuneCountInString(args[i+2]) > maxTagLen {
				return opts, errTagTooLong
			}
			opts.tagKey = args[i+1]
			opts.tagValue = args[i+2]
			i += 3
		case kwFor:
			if i+1 >= len(args) {
				return opts, errors.New("for requires <duration> (e.g. 300s)")
			}
			d, err := parseDuration(args[i+1])
			if err != nil {
				return opts, fmt.Errorf("invalid duration: %w", err)
			}
			if d <= 0 {
				return opts, errors.New("duration must be positive")
			}
			opts.duration = d
			i += 2
		default:
			return opts, fmt.Errorf("unexpected token %s: %w", args[i], errTrailingOptUnclaimed)
		}
	}
	return opts, nil
}

// maxDurationSeconds is the largest whole-second count representable as a
// time.Duration (an int64 nanosecond count).
const maxDurationSeconds = uint64(math.MaxInt64 / int64(time.Second))

func parseDuration(s string) (time.Duration, error) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, nil
	}
	secs, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("expected duration (e.g. 300s) or seconds: %s", s)
	}
	// time.Duration is an int64 nanosecond count, so a seconds value beyond
	// maxDurationSeconds wraps: reject it instead of returning a negative delay.
	if secs > maxDurationSeconds {
		return 0, fmt.Errorf("duration %s seconds out of range 0..%d", s, maxDurationSeconds)
	}
	return time.Duration(secs) * time.Second, nil //nolint:gosec // G115: bounded above
}

func prefixToFamily(prefix netip.Prefix) family.Family {
	if prefix.Addr().Is6() {
		return family.IPv6Unicast
	}
	return family.IPv4Unicast
}

func announceAndTrack(ctx context.Context, reg *Registry, bgpReactor bgptypes.BGPReactor, sel *selector.Selector, batch bgptypes.NLRIBatch, opts announceOpts, source string, sender plugin.Sender) (*plugin.Response, error) { //nolint:gocritic // hugeParam: the batch is this call's own copy, rewritten below (OriginOwner); a pointer would hand the rewrite back to the caller.
	return announceAndTrackInInstance(ctx, "", reg, bgpReactor, sel, batch, opts, source, sender)
}

func announceAndTrackInInstance(ctx context.Context, instance string, reg *Registry, bgpReactor bgptypes.BGPReactor, sel *selector.Selector, batch bgptypes.NLRIBatch, opts announceOpts, source string, sender plugin.Sender) (*plugin.Response, error) { //nolint:gocritic // hugeParam: the batch is this call's own copy, rewritten below (OriginOwner); a pointer would hand the rewrite back to the caller.
	if _, named := sender.Issuer(); named {
		if owner, err := plugin.OriginProducerFromContext(ctx); err == nil && owner.Sender().SameIssuer(sender) {
			batch.OriginOwner = owner
		}
	}

	var output *rpc.UpdateRouteOutput
	var announceErr error
	if complete, ok := bgpReactor.(bgptypes.BatchResultReactor); ok {
		output, announceErr = complete.AnnounceNLRIBatchResult(ctx, sel, batch, sender)
	} else {
		announceErr = bgpReactor.AnnounceNLRIBatch(ctx, sel, batch, sender)
		if announceErr == nil {
			output = &rpc.UpdateRouteOutput{Announced: 1}
		}
	}
	if announceErr != nil {
		var partial plugin.ResponseData
		if output != nil {
			partial = &plugin.RouteResult{Announced: output.Announced, Withdrawn: output.Withdrawn, Warnings: output.Warnings, Admissions: output.Admissions, Failure: output.Failure}
		}
		return &plugin.Response{Status: plugin.StatusError, Error: announceErr.Error(), Data: partial}, announceErr
	}
	if err := output.Validate(); err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	result := plugin.Map{"announced": int(output.Announced)}
	if output.Withdrawn != 0 {
		result["withdrawn"] = int(output.Withdrawn)
	}
	if len(output.Admissions) != 0 {
		result["admissions"] = output.Admissions
	}
	if len(output.Warnings) != 0 {
		result["warnings"] = output.Warnings
	}

	// The registry is entered for a tag OR a lifetime, because reg.Announce is
	// the only site that arms the expiry timer. Returning here on an absent tag
	// meant `send bgp <peer> unicast 10.0.0.0/24 for 300s` announced the route,
	// answered `announced: 1`, and never withdrew it: the same answer a lifetime
	// that WAS armed gives, which is what made it invisible.
	//
	// The two options are independent `ze:modifier "once"` siblings in
	// ze-cli-announce-cmd.yang and the model ties neither to the other, so
	// neither refusing `for` without `tag` nor inventing a tag for it would be
	// answering what the operator asked. Nothing has to be invented: the entry
	// is keyed by ID, not by tag, and the ID is in the answer.
	if opts.tagKey == "" && opts.duration <= 0 {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   result,
		}, nil
	}

	retirement, err := plugin.CaptureOriginRetirement(sender, batch.OriginOwner, output)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	batch.OriginRetirement = retirement
	id, err := reg.AnnounceInInstance(instance, opts.tagKey, opts.tagValue, sel, batch, source, sender, opts.duration)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	// The ID is always answered, because it is how an operator withdraws an
	// announcement the registry holds. The tag is answered only when there is
	// one: an entry entered for its lifetime alone has no tag, and "=" is not a
	// tag, it is two empty fields wearing the shape of one.
	data := result
	data["id"] = id
	if opts.tagKey != "" {
		var tb textbuf.Buffer
		data["tag"] = tb.Str(opts.tagKey).Byte('=').Str(opts.tagValue).String()
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
}

func handleAnnounceUnicast(ctx *plugindispatch.CommandContext, bgpReactor bgptypes.BGPReactor, reg *Registry, args []string) (*plugin.Response, error) {
	if len(args) < 1 {
		return nil, errMissingPrefix
	}

	prefix, err := netip.ParsePrefix(args[0])
	if err != nil {
		return nil, fmt.Errorf("invalid prefix: %w", err)
	}

	remaining := args[1:]
	builder := attribute.NewBuilder()
	builder.SetOrigin(0) // IGP
	nextHop := bgptypes.NewNextHopSelf()
	// RFC 7999 Section 3.1 binds the community, not the verb that attaches it, so
	// this path meets the same agreement gate when the operator names BLACKHOLE.
	blackholeAsked := false

	i := 0
	for i < len(remaining) {
		kw := strings.ToLower(remaining[i])
		switch kw {
		case kwNextHop:
			if i+1 >= len(remaining) {
				return nil, errors.New("next-hop requires a value")
			}
			nhVal := remaining[i+1]
			if strings.EqualFold(nhVal, kwSelf) {
				nextHop = bgptypes.NewNextHopSelf()
			} else {
				addr, parseErr := netip.ParseAddr(nhVal)
				if parseErr != nil {
					return nil, fmt.Errorf("invalid next-hop address: %w", parseErr)
				}
				// RFC 2545 Section 3: the Network Address of Next Hop field
				// carries the GLOBAL IPv6 address of the next hop. The link-local
				// half is appended by the encoder from the session's link-local
				// leaf when the section's condition holds, so one offered here has
				// no global address to follow.
				if formErr := attribute.ValidateGlobalNextHop(addr); formErr != nil {
					return nil, formErr
				}
				nextHop = bgptypes.NewNextHopExplicit(addr)
			}
			i += 2
		case kwCommunity:
			if i+1 >= len(remaining) {
				return nil, errors.New("community requires a value")
			}
			comm, parseErr := attribute.ParseCommunity(remaining[i+1])
			if parseErr != nil {
				return nil, fmt.Errorf("invalid community: %w", parseErr)
			}
			builder.AddCommunityValue(comm)
			if attribute.Community(comm) == attribute.CommunityBlackhole {
				blackholeAsked = true
			}
			i += 2
		case kwTag, kwFor:
			goto parseOpts
		default:
			return nil, fmt.Errorf("unexpected token: %s", remaining[i])
		}
	}

parseOpts:
	opts, err := parseTrailingOpts(remaining[i:])
	if err != nil {
		return nil, err
	}

	sel := selector.ParseDefault(ctx.PeerSelector())
	if blackholeAsked {
		sel, err = agreedSelector(ctx, sel, "send bgp unicast")
		if err != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
		}
	}
	fam := prefixToFamily(prefix)
	inet := nlri.NewINET(fam, prefix, 0, false)

	batch := bgptypes.NLRIBatch{
		Family:  fam,
		NLRIs:   []nlri.NLRI{inet},
		NextHop: nextHop,
		Attrs:   builder,
	}

	inst := effectiveInstance(ctx)
	return announceAndTrackInInstance(command.ContextWithInstance(ctx.OriginContext(), inst), inst, reg, bgpReactor, sel, batch, opts, "cli", ctx.Sender)
}

func handleAnnounceBlackhole(ctx *plugindispatch.CommandContext, bgpReactor bgptypes.BGPReactor, reg *Registry, args []string) (*plugin.Response, error) {
	if len(args) < 1 {
		return nil, errMissingPrefix
	}

	prefix, err := netip.ParsePrefix(args[0])
	if err != nil {
		return nil, fmt.Errorf("invalid prefix: %w", err)
	}

	remaining := args[1:]

	i := 0
	for i < len(remaining) {
		kw := strings.ToLower(remaining[i])
		switch kw {
		case kwTag, kwFor:
			goto parseOpts
		default:
			return nil, fmt.Errorf("unexpected token: %s", remaining[i])
		}
	}

parseOpts:
	opts, err := parseTrailingOpts(remaining[i:])
	if err != nil {
		return nil, err
	}

	builder := attribute.NewBuilder()
	builder.SetOrigin(0) // IGP
	builder.AddCommunityValue(uint32(attribute.CommunityBlackhole))

	// RFC 7999 Section 3.1: "In a bilateral peering relationship, use of the
	// BLACKHOLE community MUST be agreed upon by the two networks before
	// advertising it." This verb attaches that community itself, so the fan-out
	// is narrowed to the sessions that recorded the agreement.
	sel, err := agreedSelector(ctx, selector.ParseDefault(ctx.PeerSelector()), "send bgp blackhole")
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	fam := prefixToFamily(prefix)
	inet := nlri.NewINET(fam, prefix, 0, false)

	batch := bgptypes.NLRIBatch{
		Family:  fam,
		NLRIs:   []nlri.NLRI{inet},
		NextHop: bgptypes.NewNextHopSelf(),
		Attrs:   builder,
	}

	inst := effectiveInstance(ctx)
	return announceAndTrackInInstance(command.ContextWithInstance(ctx.OriginContext(), inst), inst, reg, bgpReactor, sel, batch, opts, "cli", ctx.Sender)
}

// handleAnnounceFlowspec originates a tracked FlowSpec rule on demand. Grammar:
//
//	send bgp <selector> flowspec <components...> (rate-limit <bytes-per-sec> | discard) [tag <k> <v>] [for <dur>]
//
// The match components (destination/source/protocol/port/tcp-flags/...) are
// encoded into a FlowSpec NLRI through the family registration seam (the same
// encoder the update-text path uses), so no direct dependency on the flowspec
// NLRI plugin is introduced. The action becomes an RFC 8955 traffic-rate
// extended community (rate 0 == discard).
func handleAnnounceFlowspec(ctx *plugindispatch.CommandContext, bgpReactor bgptypes.BGPReactor, reg *Registry, args []string) (*plugin.Response, error) {
	components, actionArgs, optArgs, err := splitFlowspecArgs(args)
	if err != nil {
		return nil, err
	}
	if len(components) == 0 {
		return nil, errMissingFlowspecComponents
	}

	fam, ok := family.LookupFamily(flowspecFamilyName(components))
	if !ok {
		return nil, errMissingFlowspecComponents
	}

	flowNLRI, err := encodeFlowspecNLRI(fam, components)
	if err != nil {
		return nil, err
	}

	builder := attribute.NewBuilder()
	builder.SetOrigin(0) // IGP
	ecs, ecs6, consumed, err := route.ParseExtendedCommunityAttributes(actionArgs)
	if err != nil {
		return nil, fmt.Errorf("invalid flowspec action: %w", err)
	}
	// Every action form reads a fixed number of tokens, so a token left over is
	// a word the operator typed and this rule does not carry. The two sugar
	// spellings are synthesized here and always consume what they produce; the
	// `community` form is the operator's own text, and announcing a rule that
	// silently drops part of it advertises something they did not describe.
	if consumed < len(actionArgs) {
		return nil, fmt.Errorf("%w: %s", errFlowspecActionExtraTokens, strings.Join(actionArgs[consumed:], " "))
	}
	for _, ec := range ecs {
		builder.AddExtendedCommunity(ec)
	}
	for _, ec := range ecs6 {
		builder.AddIPv6ExtendedCommunity(ec)
	}

	opts, err := parseTrailingOpts(optArgs)
	if err != nil {
		return nil, err
	}

	sel := selector.ParseDefault(ctx.PeerSelector())
	batch := bgptypes.NLRIBatch{
		Family:  fam,
		NLRIs:   []nlri.NLRI{flowNLRI},
		NextHop: bgptypes.NewNextHopSelf(),
		Attrs:   builder,
	}
	inst := effectiveInstance(ctx)
	return announceAndTrackInInstance(command.ContextWithInstance(ctx.OriginContext(), inst), inst, reg, bgpReactor, sel, batch, opts, "cli", ctx.Sender)
}

// splitFlowspecArgs separates the match components from the traffic action and
// the trailing tag/for options. An action is mandatory (no fabricated default):
// `rate-limit <bps>` maps to a traffic-rate function, `discard` to a traffic-rate
// of 0. Everything before the action keyword is a component token.
func splitFlowspecArgs(args []string) (components, action, opts []string, err error) {
	for i := range args {
		switch strings.ToLower(args[i]) {
		case "discard":
			return args[:i], []string{"discard"}, args[i+1:], nil
		case "rate-limit":
			if i+1 >= len(args) {
				return nil, nil, nil, errRateLimitRequiresBytes
			}
			return args[:i], []string{"traffic-rate", "0", args[i+1], "bytes"}, args[i+2:], nil
		case kwCommunity:
			// RFC 8955 Section 7 makes the action an extended community, and
			// route.ParseExtendedCommunities reads every form it defines. The
			// two spellings above are sugar over one, so this is the general
			// case rather than a third alternative beside them.
			tail := args[i+1:]
			end := trailingOptsAt(tail)
			if end == 0 {
				return nil, nil, nil, errCommunityRequiresAction
			}
			return args[:i], tail[:end], tail[end:], nil
		case kwTag, kwFor:
			return nil, nil, nil, errFlowspecRequiresAction
		}
	}
	return nil, nil, nil, errFlowspecRequiresAction
}

// trailingOptsAt answers where the tag/for options begin, which is where the
// action's own tokens end. An action is variable length: `discard` is one word
// and `traffic-rate <asn> <rate> bytes` is four, so only the option keywords
// say where it stops.
func trailingOptsAt(args []string) int {
	for i := range args {
		switch strings.ToLower(args[i]) {
		case kwTag, kwFor:
			return i
		}
	}
	return len(args)
}

// flowspecFamilyName answers the family the match components name.
//
// A prefix keyword states its own family, so the answer is read from the
// operator's words rather than guessed from the shape of a value. It used to
// look for a colon in the token after `destination` or `source`, which could not
// see `destination-ipv6` at all: that spelling fell through to the IPv4 default
// and the encoder then refused the address.
func flowspecFamilyName(components []string) string {
	for _, token := range components {
		switch strings.ToLower(token) {
		case "destination-ipv6", "source-ipv6", "next-header", "flow-label":
			return "ipv6/flow"
		}
	}
	return "ipv4/flow"
}

// encodeFlowspecNLRI builds a FlowSpec NLRI from component tokens via the family
// registration seam, mirroring the update-text path's encodeViaRegistry.
func encodeFlowspecNLRI(fam family.Family, components []string) (nlri.NLRI, error) {
	hexStr, err := registry.EncodeNLRIByFamily(fam.String(), components)
	if err != nil {
		return nil, fmt.Errorf("%s encode: %w", fam, err)
	}
	wireBytes, err := hex.DecodeString(strings.ToLower(hexStr))
	if err != nil {
		return nil, fmt.Errorf("%s hex decode: %w", fam, err)
	}
	return nlri.NewWireNLRI(fam, wireBytes, false)
}

// withdrawRegistry answers the announcement registry the three withdraw
// commands share, or the response their caller owes when the reactor is down.
//
// It exists because each form is now its own command with its own wire method,
// so the reactor check that used to sit once in front of a keyword switch is
// owed three times.
func withdrawRegistry(ctx *plugindispatch.CommandContext) (*Registry, *plugin.Response, error) {
	_, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return nil, errResp, err
	}
	reg := getOrInitRegistry(ctx)
	if reg == nil {
		refusal, refusalErr := refuseNoBGP()
		return nil, refusal, refusalErr
	}
	return reg, nil, nil
}

// handleWithdrawTag answers `send bgp <selector> withdraw tag <key> [value <value>]`.
func handleWithdrawTag(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	reg, errResp, err := withdrawRegistry(ctx)
	if err != nil {
		return errResp, err
	}
	return withdrawByTagInInstance(reg, effectiveInstance(ctx), ctx.PeerSelector(), withdrawTagWords(validated))
}

// withdrawTagWords answers the tag key the line gives, then the tag value when it
// gives one. Each is typed bare, the key first, or after its own keyword. MCP,
// REST, gRPC and the web form write every named parameter after its keyword
// (command.WriteInvocation), so they send `withdraw tag key maint value a`.
func withdrawTagWords(validated command.ValidatedArgs) []string {
	words := validated.PositionalTokens()
	if value, keyed := validated.Keyed(kwValue); keyed {
		words = append(words, value)
	}
	if key, keyed := validated.Keyed(kwKey); keyed {
		words = slices.Insert(words, 0, key)
	}
	return words
}

// handleWithdrawID answers `send bgp <selector> withdraw id <id>`.
//
// The id arrives as a SELECTOR rather than in args: the container and its leaf
// are both called `id`, so matchCommandTokens
// (internal/component/plugin/server/command.go) matched the keyword against the
// leaf of the same name and lifted the value out of the argument list. That is
// the same route `request l2tp outgoing-call remote <remote> called <called>`
// takes, and the model states the type in one place because of it.
func handleWithdrawID(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	reg, errResp, err := withdrawRegistry(ctx)
	if err != nil {
		return errResp, err
	}
	return withdrawByIDInInstance(reg, effectiveInstance(ctx), ctx.PeerSelector(), ctx.Selector("id"))
}

// handleWithdrawAll answers `send bgp <selector> withdraw all`.
//
// It reads no argument. The peers arrive through ctx.PeerSelector(), from the
// `bgp` container the model anchors the selector to. That is why `withdraw all`
// takes no tail: the scope is the destination an operator typed, never a keyword
// after the form word.
func handleWithdrawAll(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	reg, errResp, err := withdrawRegistry(ctx)
	if err != nil {
		return errResp, err
	}
	return withdrawEveryInInstance(reg, effectiveInstance(ctx), ctx.PeerSelector())
}

// withdrawByTag withdraws the default-instance announcements under args: the
// tag key, then the tag value. A key of `*` is every tagged announcement, and
// an absent value, or `*`, is every value of the key.
func withdrawByTag(reg *Registry, args []string) (*plugin.Response, error) {
	return withdrawByTagInInstance(reg, "", "", args)
}

func withdrawByTagInInstance(reg *Registry, instance, peer string, args []string) (*plugin.Response, error) {
	if len(args) < 1 {
		return nil, errors.New("withdraw tag requires <key> [<value|*>]")
	}

	key := args[0]
	if key == "*" {
		n, err := reg.withdrawAllInInstance(instance, peer)
		if err != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldWithdrawn: n},
		}, nil
	}

	value := "*"
	if len(args) >= 2 {
		value = args[1]
	}

	var n int
	var wErr error
	if value == "*" {
		n, wErr = reg.withdrawTagKeyInInstance(instance, peer, key)
	} else {
		n, wErr = reg.withdrawTagInInstance(instance, peer, key, value)
	}
	if wErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: wErr.Error()}, wErr
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldWithdrawn: n},
	}, nil
}

func withdrawByID(reg *Registry, idArg string) (*plugin.Response, error) {
	return withdrawByIDInInstance(reg, "", "", idArg)
}

func withdrawByIDInInstance(reg *Registry, instance, peer, idArg string) (*plugin.Response, error) {
	if idArg == "" {
		return nil, errors.New("withdraw id requires <id>")
	}

	id, err := strconv.ParseUint(idArg, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid id: %w", err)
	}

	found, wErr := reg.withdrawEntryByIDInInstance(instance, peer, id)
	if !found {
		var tb textbuf.Buffer
		msg := tb.Str("announcement id ").Uint(id).Str(" not found").String()
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  msg,
		}, errors.New(msg)
	}
	// The entry is gone from the registry either way, so a refused withdraw must
	// reach the caller here or reach nobody at all. Reporting it as done would
	// tell an operator a route was retracted while it is still on the peer.
	if wErr != nil {
		var tb textbuf.Buffer
		msg := tb.Str("announcement id ").Uint(id).Str(" was dropped from the registry but its withdraw failed: ").Err(wErr).String()
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  msg,
		}, wErr
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldWithdrawn: 1},
	}, nil
}

func withdrawEvery(reg *Registry, peer string) (*plugin.Response, error) {
	return withdrawEveryInInstance(reg, "", peer)
}

func withdrawEveryInInstance(reg *Registry, instance, peer string) (*plugin.Response, error) {
	n, err := reg.withdrawAllInInstance(instance, peer)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldWithdrawn: n},
	}, nil
}

func handleShowAnnouncements(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	_, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}

	reg := getOrInitRegistry(ctx)
	if reg == nil {
		return refuseNoBGP()
	}

	var filter listFilter
	if inst := effectiveInstance(ctx); inst != "" {
		filter.NetworkInstance = inst
		filter.InstanceScoped = true
	}
	for i := 0; i < len(args)-1; i++ {
		switch strings.ToLower(args[i]) {
		case kwTag:
			filter.TagKey = args[i+1]
			i++
		case kwSelector:
			filter.Selector = args[i+1]
			i++
		case kwFamily:
			filter.Family = args[i+1]
			i++
		}
	}

	entries := reg.List(filter)
	result := make([]plugin.Map, 0, len(entries))
	for _, e := range entries {
		m := plugin.Map{
			"id":        e.ID,
			"tag-key":   e.TagKey,
			"tag-value": e.TagValue,
			"family":    e.Family,
			"selector":  e.Selector.String(),
			"source":    e.Source,
			"created":   e.CreatedAt.Format(time.RFC3339),
		}
		if e.NetworkInstance != "" {
			m["network-instance"] = e.NetworkInstance
		}
		if e.ExpiresAt != nil {
			m["expires"] = e.ExpiresAt.Format(time.RFC3339)
		}
		result = append(result, m)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"announcements": result, "count": len(result)},
	}, nil
}
