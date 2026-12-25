// Design: docs/architecture/ospf/ospf-ext-14-debug-introspection.md -- guarded IPv4 opaque LSA inject.
// RFC: standards/rfc/short/rfc5250.md (Section 3 LS-ID split; Section 9 Private-Use Opaque Type;
// Section 8 MinLSInterval pacing), standards/rfc/short/rfc2328.md (Section 14 MaxAge withdraw).
//
// `debug ip ospf inject opaque scope <link|area|as> id <opaque-id> [type <type>]
// [hex <body> ...] [tlv <type> <value-hex> ...] [withdraw]` originates a crafted
// opaque LSA into THIS router's LSDB through the ext-1 OriginateOpaque seam (which
// owns sequence/age/install/flood/pacing), then normal flooding carries it. It is
// DOUBLE-GATED: the read-only authz profile denies `debug`, AND the engine refuses
// unless `debug ospf inject enable` set the shared enablement (AC-16/AC-17).
// The default Opaque Type is Private-Use (128-255) so a test LSA never collides with a
// standards-track consumer (A-8). The LSDB records each injected LSA, and a withdraw
// MaxAge-flushes the recorded ones only, by key, on every link for link scope (AC-15).

package ospf

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const (
	// debugPrivateOpaqueType is the default injected Opaque Type: RFC 5250 Section 9
	// Private-Use (128-255), so a crafted test LSA never collides with TE(1)/grace(3)/RI(4).
	debugPrivateOpaqueType uint8 = 250
	// maxOpaqueID is the 24-bit ceiling of the Opaque ID (RFC 5250 App A.2).
	maxOpaqueID uint32 = 1<<24 - 1
	// maxLSABodyLen is the largest opaque body: the 16-bit LSA Length minus the 20-octet
	// header (RFC 2328 Section A.4.1).
	maxLSABodyLen = 65535 - types.LSAHeaderLen
	// privateOpaqueMin is the low bound of the RFC 5250 Section 9 Private-Use range.
	privateOpaqueMin = 128
)

// actionOriginate / actionWithdraw name the two inject actions (metric label + result).
const (
	actionOriginate = "originate"
	actionWithdraw  = "withdraw"
)

// injectKeywordType / injectKeywordID / injectKeywordHex are the keywords both families'
// inject parsers read (parseV3Inject, inject.go's OSPFv2 parser) and isV3InjectKeyword lists.
const (
	injectKeywordType = "type"
	injectKeywordID   = "id"
	injectKeywordHex  = "hex"
)

var (
	// errDebugInjectDisabled is the runtime half of the double gate, shared by both families'
	// inject commands; the IPv6 command answers it before it reads the address family.
	errDebugInjectDisabled = opererr.New("debug injection is not enabled",
		"injection stays refused until an operator arms it, so a crafted LSA cannot reach a router nobody armed",
		cmdDebugInjectEnable)
	errNoRouterID = errors.New("cannot inject: OSPF router-id is not set")
)

// injectResult is the typed JSON payload of an inject/withdraw action.
type injectResult struct {
	Action      string `json:"action"`
	Scope       string `json:"scope"`
	OpaqueType  uint8  `json:"opaque-type"`
	OpaqueID    uint32 `json:"opaque-id"`
	LinkStateID string `json:"link-state-id"`
	Installed   bool   `json:"installed"`
}

type opaqueInjectParams struct {
	scope      OpaqueScope
	opaqueType uint8
	opaqueID   uint32
	body       []byte
	withdraw   bool
}

// debugInjectOpaque validates and (if debug is enabled) originates or withdraws a crafted
// opaque LSA through the ext-1 seam.
func (e *engine) debugInjectOpaque(args []string) (injectResult, error) {
	if !debugInjectIsEnabled() {
		return injectResult{}, errDebugInjectDisabled
	}
	p, err := parseOpaqueInject(args)
	if err != nil {
		return injectResult{}, err
	}
	// One read serves the whole command, because a reload can change the Router ID meanwhile.
	router := e.currentRouterID()
	if router == (types.RouterID{}) {
		return injectResult{}, errNoRouterID
	}
	res := injectResult{Action: actionOriginate, Scope: p.scope.String(), OpaqueType: p.opaqueType, OpaqueID: p.opaqueID}
	if p.withdraw {
		res.Action = actionWithdraw
	}
	// RFC 5250 Section 3
	key := types.LSAKey{
		Type:              types.LSType(p.scope),
		LinkStateID:       packet.OpaqueLinkStateID(p.opaqueType, p.opaqueID),
		AdvertisingRouter: router,
	}
	res.LinkStateID = key.LinkStateID.String()
	if p.withdraw {
		// RFC 2328 Section 14.1
		if e.lsdb.WithdrawInjected(key) == 0 {
			return injectResult{}, notInjectedError(cmdShowDatabase)
		}
		res.Installed = true
	} else {
		in := ospflsdb.OpaqueOriginateInput{
			Router:     router,
			OpaqueType: p.opaqueType,
			OpaqueID:   p.opaqueID,
			Scope:      key.Type,
			Area:       types.BackboneArea,
			Options:    types.OptionO,
			Body:       p.body,
			Inject:     true,
		}
		if p.scope == OpaqueScopeLink {
			link, running := e.injectionLink()
			if !running {
				return injectResult{}, noInjectionLinkError(cmdShowInterface)
			}
			in.Interface, in.Area = link.name, link.area
		}
		_, res.Installed = e.lsdb.OriginateOpaque(in)
		if p.scope == OpaqueScopeLink && !e.keepsInjectionLink(in.Interface) {
			return injectResult{}, noInjectionLinkError(cmdShowInterface)
		}
	}
	debugMetrics.Load().v4Inject.With(res.Scope, res.Action, e.metricInstance()).Inc()
	return res, nil
}

// countInjectedLSA moves the gauge of injected LSAs of this engine's OSPF version by delta. The
// LSDB calls it for each LSA that enters or leaves its injected record, under its lock. The
// OSPFv3 address-family engines share one gauge, so it is moved and never set.
func (e *engine) countInjectedLSA(key types.LSAKey, delta float64) {
	inst := e.metricInstance()
	if e.dispatch.codec.IsV6() {
		debugMetrics.Load().v6Injected.With(v3ScopeName(key.Type), inst).Add(delta)
		return
	}
	debugMetrics.Load().v4Injected.With(OpaqueScope(key.Type).String(), inst).Add(delta)
}

// notInjectedError refuses the withdrawal of an LSA the injected record does not hold. show is
// the command that lists the database of the OSPF version asked.
func notInjectedError(show string) error {
	return opererr.New("no such LSA was injected",
		"a withdrawal flushes only an LSA injected with the same scope, type and id, never one that Ze originates itself. The command below lists the LSAs in the database",
		show)
}

// injectionPlace is the link a link-scope injection goes out on, and the area that link is in. The
// Link State Update names that area, and the LSDB takes it as the area of the link.
type injectionPlace struct {
	name string
	area types.AreaID
}

// injectionLink answers the link a link-scope injection goes out on: the first configured
// interface, in name order, that sends and receives OSPF now. It answers false when there is
// none. A link that is down keeps its stopped runtime in e.interfaces, so being in that map
// does not make an interface a running one. A virtual link is not configured as an interface
// and is never chosen. A withdrawal does not ask for this link, because the choice can have
// changed since the injection: it finds the LSA by its key (WithdrawInjected).
func (e *engine) injectionLink() (injectionPlace, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	// The parsed configuration holds its interfaces in name order (keyedList).
	for i := range e.cfg.Interfaces {
		name := e.cfg.Interfaces[i].Name
		runtime := e.interfaces[name]
		if runtime == nil {
			continue
		}
		switch runtime.State() {
		case ospfiface.StateWaiting, ospfiface.StatePointToPoint, ospfiface.StateDROther, ospfiface.StateBackup, ospfiface.StateDR:
			return injectionPlace{name: name, area: e.cfg.Interfaces[i].AreaID}, true
		case ospfiface.StateDown, ospfiface.StateLoopback:
			// A link that is down, a passive interface and an interface that waits to start
			// are all in state Down, and no neighbor can hear any of them or a loopback.
			//
			// RFC 2328 Section 9.1: "No protocol traffic at all will be sent or received on such a interface."
		}
	}
	return injectionPlace{}, false
}

// keepsInjectionLink reports whether the engine still has the interface an injection just used. A
// reload can remove it after injectionLink chose it and before the LSDB holds the LSA, and the
// removal then releases nothing. The LSA and its record would stay for a link that is gone, so
// they are released here. The check and the release run under mu, as the removal does
// (stopInterfaceLocked), so one of the two always comes after the injection.
func (e *engine) keepsInjectionLink(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.interfaces[name] != nil {
		return true
	}
	e.lsdb.ReleaseLink(name)
	return false
}

// noInjectionLinkError refuses a link-scope injection when no interface can carry it. show is
// the command that lists the interfaces of the OSPF version asked.
func noInjectionLinkError(show string) error {
	return opererr.New("no OSPF interface is up for a link-scope injection",
		"a link-scope LSA goes out on one link, and every configured interface is down, passive or a loopback. The command below shows their state",
		show)
}

// parseOpaqueInject parses the keyword-before-value inject grammar. A malformed value or an
// out-of-range selector is rejected (never panics).
func parseOpaqueInject(args []string) (opaqueInjectParams, error) {
	p := opaqueInjectParams{opaqueType: debugPrivateOpaqueType}
	haveScope, haveID := false, false
	i := 0
	for i < len(args) {
		switch args[i] {
		case labelScope:
			v, err := injectNextArg(args, i)
			if err != nil {
				return p, err
			}
			sc, err := parseOpaqueScopeKeyword(v)
			if err != nil {
				return p, err
			}
			p.scope, haveScope, i = sc, true, i+2
		case injectKeywordID:
			v, err := injectNextArg(args, i)
			if err != nil {
				return p, err
			}
			n, err := injectParseUint(v, 32)
			if err != nil {
				return p, err
			}
			if n > uint64(maxOpaqueID) {
				return p, errors.New("opaque id exceeds 24 bits (max 16777215)")
			}
			p.opaqueID, haveID, i = uint32(n), true, i+2
		case injectKeywordType:
			v, err := injectNextArg(args, i)
			if err != nil {
				return p, err
			}
			n, err := injectParseUint(v, 16)
			if err != nil {
				return p, err
			}
			if n < privateOpaqueMin || n > 255 {
				return p, errors.New("opaque type must be Private-Use (128-255)")
			}
			p.opaqueType, i = uint8(n), i+2
		case injectKeywordHex:
			v, err := injectNextArg(args, i)
			if err != nil {
				return p, err
			}
			b, err := decodeHexArg(v)
			if err != nil {
				return p, err
			}
			p.body, i = append(p.body, b...), i+2
		case "tlv":
			if i+2 >= len(args) {
				return p, errors.New("tlv requires <type> <value-hex>")
			}
			tlv, err := buildInjectTLV(args[i+1], args[i+2])
			if err != nil {
				return p, err
			}
			p.body, i = append(p.body, tlv...), i+3
		case actionWithdraw:
			p.withdraw, i = true, i+1
		default:
			return p, fmt.Errorf("unexpected inject argument: %s", args[i])
		}
	}
	if !haveScope {
		return p, errors.New("inject requires a scope (link/area/as)")
	}
	if !haveID {
		return p, errors.New("inject requires an id")
	}
	if len(p.body) > maxLSABodyLen {
		return p, errors.New("opaque body exceeds the LSA maximum length")
	}
	return p, nil
}

// buildInjectTLV assembles one 4-byte-aligned opaque TLV from a decimal type and a hex value.
func buildInjectTLV(typeStr, valueHex string) ([]byte, error) {
	t, err := injectParseUint(typeStr, 16)
	if err != nil {
		return nil, err
	}
	val, err := decodeHexArg(valueHex)
	if err != nil {
		return nil, err
	}
	out := []byte{byte(t >> 8), byte(t), byte(len(val) >> 8), byte(len(val))}
	out = append(out, val...)
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	return out, nil
}

func parseOpaqueScopeKeyword(s string) (OpaqueScope, error) {
	scope, ok := parseOpaqueScope(s)
	if !ok {
		return 0, fmt.Errorf("unknown opaque scope (want %s): %s", opaqueScopeWords(), s)
	}
	return scope, nil
}

// opaqueScopeWords renders the words parseOpaqueScope accepts as "link/area/as" for an
// error message, read from the one place they are spelled.
func opaqueScopeWords() string {
	var b textbuf.Buffer
	for i, scope := range opaqueScopes {
		if i > 0 {
			b.Byte('/')
		}
		b.Str(scope.String())
	}
	return b.String()
}

// injectNextArg returns the argument after position i, or an error when it is missing.
func injectNextArg(args []string, i int) (string, error) {
	if i+1 >= len(args) {
		return "", fmt.Errorf("%s requires a value", args[i])
	}
	return args[i+1], nil
}

// injectParseUint parses a base-10 unsigned integer of the given bit size.
func injectParseUint(s string, bits int) (uint64, error) {
	n, err := strconv.ParseUint(s, 10, bits)
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", s, err)
	}
	return n, nil
}

// decodeHexArg decodes a hex body/value string, rejecting an odd-length or non-hex string.
func decodeHexArg(s string) ([]byte, error) {
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("invalid hex %q: %w", s, err)
	}
	return b, nil
}
