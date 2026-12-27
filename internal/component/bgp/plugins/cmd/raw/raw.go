// Design: docs/architecture/api/commands.md — BGP raw message handlers
// Overview: doc.go — bgp-cmd-raw plugin registration

package raw

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errRawTakesAnEncodingAndData = errors.New("usage: raw <encoding> <data> [type <type>]")
	errRawTypeNeedsAValue        = errors.New("the type keyword needs a BGP message type after it")
)

// rawTypeKeyword introduces the BGP message type. The model declares it as the
// leaf `type` on the raw container (yang/ze-raw-cmd.yang).
//
// A value the command runs without takes a keyword in front of it
// (ai/rules/cli.md). The dispatcher and rawArguments read that word from here,
// so the two cannot disagree about it.
const rawTypeKeyword = "type"

// rawFullPacket is the message type that means "ze writes no header". The data
// then carries the marker, the length and the type itself.
//
// It is a named sentinel rather than a bare zero for two reasons. The reactor
// BRANCHES on it (Session.SendRawMessage, bgp/reactor/session_write.go). And no
// BGP message type carries the value 0, so it collides with nothing.
const rawFullPacket uint8 = 0

type instanceRawSender interface {
	SendRawMessageInInstance(networkInstance string, peerAddr netip.Addr, msgType uint8, payload []byte, sender plugin.Sender) error
}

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

func rawPeerMatchesSelector(p *plugin.PeerInfo, sel *peersel.Selector) bool {
	switch sel.SelectorKind() {
	case peersel.KindAll:
		return true
	case peersel.KindAddr:
		match := p.Address == sel.IP()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindName:
		match := p.Name == sel.NameValue()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindASN:
		peerAS, known := p.PeerAS.ASN()
		match := known && peerAS == sel.ASNValue()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindAddrs, peersel.KindGlob:
		return sel.Matches(p.Address)
	default:
		return sel.Matches(p.Address)
	}
}

func resolveRawPeerInInstance(ctx *plugindispatch.CommandContext, inst string) (netip.Addr, *plugin.Response, error) {
	if inst == "" {
		return plugindispatch.ResolveSinglePeer(ctx, "raw")
	}
	sel := ctx.PeerSelector()
	if sel == "" {
		return plugindispatch.ResolveSinglePeer(ctx, "raw")
	}
	if sel == "*" {
		return plugindispatch.ResolveSinglePeer(ctx, "raw")
	}
	ii, ok := ctx.Reactor().(plugin.ReactorInstanceIntrospector)
	if !ok {
		fault := opererr.New(
			"BGP reactor does not support network instance "+inst,
			"the running BGP reactor cannot isolate peers by network instance, so default peers are never substituted",
			"show bgp peer",
		)
		return netip.Addr{}, plugin.OperatorErrorResponse(fault), fault
	}
	parsed := peersel.ParseDefault(sel)
	if parsed.IsExclude() {
		return plugindispatch.ResolveSinglePeer(ctx, "raw")
	}
	if strings.HasPrefix(strings.TrimSpace(sel), "!") {
		return plugindispatch.ResolveSinglePeer(ctx, "raw")
	}
	peers := ii.PeersInInstance(inst)
	var matched []netip.Addr
	for i := range peers {
		if rawPeerMatchesSelector(&peers[i], parsed) {
			matched = append(matched, peers[i].Address)
		}
	}
	switch len(matched) {
	case 1:
		if errResp, err := plugindispatch.PermitSenderPeer(ctx, matched[0]); err != nil {
			return netip.Addr{}, errResp, err
		}
		return matched[0], nil, nil
	case 0:
		if ip, perr := netip.ParseAddr(sel); perr == nil {
			if errResp, err := plugindispatch.PermitSenderPeer(ctx, ip); err != nil {
				return netip.Addr{}, errResp, err
			}
			return ip, nil, nil
		}
		showHint := textbuf.Join(command.WithInstance([]string{"show", "bgp"}, inst), " ")
		var tb textbuf.Buffer
		msg := tb.Str("raw: no peer matches selector ").Quoted(sel).
			Str("; use a peer address or a configured peer name (see `").Str(showHint).Str("`)").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, errors.New(msg)
	default:
		var tb textbuf.Buffer
		msg := tb.Str("raw: selector ").Quoted(sel).Str(" matches ").Int(int64(len(matched))).
			Str(" peers; it must identify exactly one").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, errors.New(msg)
	}
}

func init() {
	command.RegisterInstanceCommand("send bgp raw")
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-raw", Handler: handleRaw, RequiresSelector: true},
	)
}

// handleRaw passes operator-supplied bytes to the session's diagnostic writer.
//
// The grammar is the model's, not this comment's. yang/ze-raw-cmd.yang declares
// the encoding, the data and the optional message type. The dispatcher then
// refuses a word outside either enumeration before this handler runs.
//
//	send bgp <selector> raw <hex|b64> <data> [type <type>]
//
// With a type keyword ze writes the marker and the header, and the data carries
// the message body alone. Without one the data carries the whole packet.
func handleRaw(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	_, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)
	// Resolve the selector to one peer. Accepts an address OR a configured peer
	// name (and any other selector form); the wildcard is refused, since raw
	// injects bytes into a single session.
	peerAddr, errResp, err := resolveRawPeerInInstance(ctx, inst)
	if err != nil {
		return errResp, err
	}

	msgType, encoding, data, err := rawArguments(args)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  err.Error(),
		}, err
	}

	// Decode payload
	payload, err := decodePayload(encoding, data)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("decode error: %v", err),
		}, err
	}

	// Send to reactor (BGP-specific: raw message injection)
	r, errResp2, bgpErr := requireBGPReactor(ctx)
	if bgpErr != nil {
		return errResp2, bgpErr
	}
	// ctx.Sender is the authority. A process needs an attached send [ raw ]
	// grant; an operator does not. Neither authority waives the session's
	// export-final admission or its diagnostic ownership checks.
	if inst == "" {
		err = r.SendRawMessage(peerAddr, msgType, payload, ctx.Sender)
	} else if ir, ok := ctx.Reactor().(instanceRawSender); ok {
		err = ir.SendRawMessageInInstance(inst, peerAddr, msgType, payload, ctx.Sender)
	} else {
		err = r.SendRawMessage(peerAddr, msgType, payload, ctx.Sender)
	}
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("send error: %v", err),
		}, err
	}

	respData := map[string]any{
		"peer":  ctx.Peer,
		"bytes": len(payload),
	}
	if msgType == rawFullPacket {
		respData["mode"] = "full-packet"
	} else {
		respData["type"] = msgTypeName(msgType)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(respData),
	}, nil
}

// rawArguments reads the encoding, the data and the optional message type out
// of the tail the dispatcher handed over.
//
// The message type arrives as its keyword and its value, so it can stand
// anywhere in the tail. The two remaining tokens are the encoding and the data,
// in that order. The loop is bounded by the token list the dispatcher built from
// one command line.
//
// The dispatcher has already refused a word outside either enumeration
// (yang/ze-raw-cmd.yang), so the refusals below are the second of a pair of
// checks. They stay because a value that reaches a handler through any other
// route must still be refused rather than read as an encoding.
func rawArguments(args []string) (uint8, string, string, error) {
	msgType := rawFullPacket
	var encoding, data string
	supplied := 0

	for index := 0; index < len(args); index++ {
		if args[index] != rawTypeKeyword {
			switch supplied {
			case 0:
				encoding = args[index]
			case 1:
				data = args[index]
			default:
				return 0, "", "", errRawTakesAnEncodingAndData
			}
			supplied++
			continue
		}

		index++
		if index >= len(args) {
			return 0, "", "", errRawTypeNeedsAValue
		}
		named, ok := parseMessageType(args[index])
		if !ok {
			return 0, "", "", fmt.Errorf("unknown BGP message type %q (valid: open, update, notification, keepalive, route-refresh)", args[index])
		}
		msgType = named
	}

	if supplied != 2 {
		return 0, "", "", errRawTakesAnEncodingAndData
	}
	return msgType, encoding, data, nil
}

// parseMessageType converts string to BGP message type.
// Returns (type, true) if valid, (0, false) if not a type.
func parseMessageType(s string) (uint8, bool) {
	code, ok := msgtype.FromText(strings.ToLower(s))
	if !ok {
		return 0, false // not a recognized message type name
	}
	return uint8(code), true
}

// msgTypeName returns human-readable name for message type. The names come from
// the msgtype package, which holds the one spelling of them.
func msgTypeName(t uint8) string {
	if name := msgtype.MessageType(t).LowerString(); name != "" {
		return name
	}
	return textbuf.StrInt("type-", int64(t)) // numeric fallback for unknown types
}

// decodePayload decodes wire bytes from the specified encoding.
func decodePayload(encoding, data string) ([]byte, error) {
	// No operator reaches this branch: the data leaf is mandatory and tokenize
	// keeps no empty token, so a caller through the CLI always supplies octets.
	// It stays for a caller that builds the pair itself, because zero octets is
	// a valid payload for a message ze frames with a header.
	if data == "" {
		return nil, nil
	}

	switch strings.ToLower(encoding) {
	case "hex":
		return hex.DecodeString(data)
	case "b64", "base64":
		return base64.StdEncoding.DecodeString(data)
	default: // unknown encoding format — return explicit error
		return nil, fmt.Errorf("unknown encoding: %q (valid: hex, b64)", encoding)
	}
}
