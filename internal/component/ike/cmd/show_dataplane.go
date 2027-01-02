// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- kernel dataplane read surface
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4 keeps the SPD and the SAD separate
// RFC: standards/rfc/short/rfc4303.md -- Section 2.1 reserves the low SPI values
// Related: show_ipsec.go -- the engine-belief siblings of these kernel readers
// Owned by the ike component so that removing it removes the
// `show vpn ipsec dataplane ...` commands, their schema, and these handlers
// together. See ai/rules/plugins.md.
//
// EVERY HANDLER HERE RETURNS plugin.Map AND FORMATS NOTHING. command.ApplyPipes
// renders the table and the `| json` form from the keys below
// (ai/rules/cli.md).

package cmd

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowVPNIPsecDataplaneSA     = "show vpn ipsec dataplane sa"
	cmdShowVPNIPsecDataplanePolicy = "show vpn ipsec dataplane policy"
	cmdShowVPNIPsecDataplaneDrift  = "show vpn ipsec dataplane drift"

	limitKeySPI             = "spi"
	fixShowDataplaneSALimit = "show vpn ipsec dataplane sa | limit spi <spi>"

	// valueKindSPI types `| limit spi`: an ESP or AH SPI, judged by form.
	valueKindSPI = "ipsec-spi"
)

func init() {
	command.RegisterShape([]string{cmdShowVPNIPsecDataplaneSA}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowVPNIPsecDataplaneSA}, command.ColumnOrder{
		fieldSPI, fieldDirection, fieldSrc, fieldDst, "proto", jsonKeyMode, jsonKeyIfID, fieldReqID,
		fieldEncryption, "encryption-keybits", fieldIntegrity, "integrity-keybits",
		"replay-window", jsonKeyESN, "bytes", "packets", "bytes-hard", "packets-hard",
		jsonKeyOptionsKnown, jsonKeyDFBit, jsonKeyDSCPMap, jsonKeyICMPErrorCheck,
		"added-at", "used-at",
	})
	command.RegisterAddressFields([]string{cmdShowVPNIPsecDataplaneSA}, fieldSrc, fieldDst)
	command.RegisterPipeFilters([]string{cmdShowVPNIPsecDataplaneSA}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow installed SAs to one decimal SPI (1..4294967295)",
		Argument:    command.ArgText,
		Keys:        []string{limitKeySPI},
		KeyKinds:    map[string]string{limitKeySPI: valueKindSPI},
	})
	command.RegisterValueKind(command.ValueKind{
		Name:    valueKindSPI,
		Check:   checkIPsecSPI,
		Noun:    "IPsec SPI",
		Plural:  "IPsec SPIs",
		Example: "256",
		Form: "An IPsec SPI is a decimal number in the range 1..4294967295: RFC 4303 Section 2.1 " +
			"reserves 0 for local use, so it never names an installed SA; omit | limit spi to list every SA",
	})
	// One word after the command is the SPI: `show vpn ipsec dataplane sa 256`
	// runs as `| limit spi 256`.
	command.RegisterDefaultSelector([]string{cmdShowVPNIPsecDataplaneSA}, command.SelectByKey(limitKeySPI))

	command.RegisterShape([]string{cmdShowVPNIPsecDataplanePolicy}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowVPNIPsecDataplanePolicy}, command.ColumnOrder{
		fieldDirection, fieldAction, fieldSrc, fieldDst, "src-port", "dst-port", "upper-proto",
		"priority", "spd", "role", jsonKeyMode, jsonKeyIfID, "if-index", fieldReqID,
		fieldTunnelSrc, fieldTunnelDst, "owner", "owner-known",
		"icmp-error-return", "icmp-error-yield", "icmp-error-payload",
		"displaced-final-entry", "displaced-final-action",
	})
	command.RegisterAddressFields([]string{cmdShowVPNIPsecDataplanePolicy},
		fieldSrc, fieldDst, fieldTunnelSrc, fieldTunnelDst,
	)

	command.RegisterShape([]string{cmdShowVPNIPsecDataplaneDrift}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowVPNIPsecDataplaneDrift}, command.ColumnOrder{
		"peer", fieldDirection, fieldSPI, jsonKeyIfID,
	})
	command.RegisterAddressFields([]string{cmdShowVPNIPsecDataplaneDrift})

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-ike:show-vpn-ipsec-dataplane-sa",
			Handler:    handleShowVPNIPsecDataplaneSA,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-ike:show-vpn-ipsec-dataplane-policy",
			Handler:    handleShowVPNIPsecDataplanePolicy,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-ike:show-vpn-ipsec-dataplane-drift",
			Handler:    handleShowVPNIPsecDataplaneDrift,
		},
	)
}

// observeDataplane supplies one generation-consistent observation to both commands.
var observeDataplane = engine.ObserveDataplane

// dataplaneReadError turns a failed dataplane read into an error RESPONSE that
// names its cause.
//
// The causes are distinct and an operator acts differently on each, so none of
// them may collapse into the others and NONE of them may become an empty list. An
// empty table answers "is my tunnel programmed?" with "no", and that is a wrong
// answer whenever the truth is "nobody asked the kernel" (ai/rules/evidence.md).
// A read the kernel refused is classified by its errno (engine.XFRMRequestCause):
// EPERM is the CAP_NET_ADMIN xfrm_user_rcv_msg asks even of a dump, EACCES a
// security module, EPROTONOSUPPORT a kernel without CONFIG_XFRM_USER; any other
// answer is named as one Ze does not classify. A VPP readback failure
// (dataplane.ErrVPPRead) is formatted with its VPP cause and fix without
// invoking Linux XFRM netlink classification. The handler runs in the daemon, so
// the fix is the daemon's.
func dataplaneReadError(what string, err error) *plugin.Response {
	var b textbuf.Buffer
	switch {
	case errors.Is(err, dataplane.ErrNotRegistered):
		b.Str("no ipsec dataplane backend is loaded, so the kernel cannot be read; this is not the same answer as an empty dataplane")
	case errors.Is(err, dataplane.ErrNotSupported):
		b.Str("the active dataplane backend cannot enumerate the ").Str(what)
		b.Str(": ").Err(err)
		b.Str("; this reports nothing about what the kernel holds, so it is not the same answer as an empty ").Str(what)
	case errors.Is(err, dataplane.ErrVPPRead):
		b.Str("cannot read the VPP ").Str(what).Str(": ").Err(err)
		b.Str("; to fix it: check VPP daemon status and stats socket access, then run the command again")
	default:
		b.Str("cannot read the ").Str(what).Str(": ").Str(engine.XFRMRequestCause(err)).Str(": ").Err(err)
		b.Str("; to fix it: ").Str(engine.XFRMRequestFix(err, "run the command again"))
	}
	return &plugin.Response{Status: plugin.StatusError, Error: b.String()}
}

// activeDataplane returns the loaded backend, or the error response to send.
//
// A nil backend is its own cause: the ike component never started, or no backend
// was registered. Reporting it as an empty dataplane would say the kernel holds
// nothing when nothing has been asked.
func activeDataplane() (dataplane.Dataplane, *plugin.Response) {
	dp := dataplane.Get()
	if dp == nil {
		return nil, dataplaneReadError("dataplane", dataplane.ErrNotRegistered)
	}
	return dp, nil
}

// handleShowVPNIPsecDataplaneSA lists the installed SAs, or the one
// `| limit spi` selects. Every word typed after the command reached the
// dispatcher first, so the handler reads only pipes.
func handleShowVPNIPsecDataplaneSA(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	spi, errResp, err := dataplaneSPISelector(validated.PipeOperations())
	if err != nil {
		return nil, err
	}
	if errResp != nil {
		return errResp, nil
	}

	dp, errResp := activeDataplane()
	if errResp != nil {
		return errResp, nil
	}

	sas, err := dp.ListSAs(0)
	if err != nil {
		return dataplaneReadError("SAD", err), nil
	}

	// Filter and order the records, then map them once. Sorting the RECORDS
	// rather than the rendered rows keeps the order defined by the SPI itself
	// instead of by a string, and the dump order the kernel returns is not
	// stable between calls.
	matched := make([]dataplane.SAInfo, 0, len(sas))
	for i := range sas {
		if spi != 0 && sas[i].SPI != spi {
			continue
		}
		matched = append(matched, sas[i])
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].SPI < matched[j].SPI })

	rows := make([]map[string]any, 0, len(matched))
	for i := range matched {
		rows = append(rows, saInfoToMap(&matched[i]))
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"sas": rows}}, nil
}

// dataplaneSPISelector reads the optional `| limit spi <spi>` pipe filter,
// whose value the ipsec-spi kind accepted before the handler ran. Zero answers
// "no selector": the kind refuses a typed 0, so zero never stands for a typed
// SPI. More than one SPI is refused; a value that does not convert is an
// internal fault, never a second operator refusal.
func dataplaneSPISelector(ops []command.PipeOperation) (uint32, *plugin.Response, error) {
	values := command.PipeKeyValues(ops, pipeOpLimit, limitKeySPI)
	if len(values) == 0 {
		return 0, nil, nil
	}
	if len(values) > 1 {
		return 0, plugin.OperatorErrorResponse(opererr.New(
			"show vpn ipsec dataplane sa: multiple limit spi filters are not supported",
			"select one decimal SPI at a time",
			fixShowDataplaneSALimit,
		)), nil
	}
	spi, valid := parseIPsecSPI(values[0])
	if !valid {
		return 0, nil, fmt.Errorf("ike: | limit spi %q reached %s without the %s check",
			values[0], cmdShowVPNIPsecDataplaneSA, valueKindSPI)
	}
	return spi, nil, nil
}

// checkIPsecSPI is the ipsec-spi kind's check: a decimal SPI from 1 to
// 4294967295, answered without leading zeros. Bounded and safe for concurrent
// use.
func checkIPsecSPI(value string) (string, command.ValueVerdict, string) {
	spi, valid := parseIPsecSPI(value)
	if !valid {
		return "", command.ValueMalformed, ""
	}
	var tb textbuf.Buffer
	return tb.Uint32(spi).String(), command.ValueAccepted, ""
}

// parseIPsecSPI is the one parse of a `| limit spi` value, shared by the
// kind's check and the handler's conversion: what strconv.ParseUint accepts in
// base 10 and 32 bits, which refuses a sign, a space and an empty value, the
// set dataplaneSPISelector accepted before the dispatcher judged it.
func parseIPsecSPI(value string) (uint32, bool) {
	spi, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return 0, false
	}
	// RFC 4303 Section 2.1: "The SPI value of zero (0) is reserved for local,
	// implementation-specific use and MUST NOT be sent on the wire." A zero
	// selector is therefore never a real SA, and accepting it as "every SPI"
	// would make a typo look like a successful full dump. It is refused.
	if spi == 0 {
		return 0, false
	}
	return uint32(spi), true
}

// jsonKeyIfID names the XFRM interface ID member. Three record shapes carry it:
// an SA, a policy, and a Child SA (show_ipsec.go).
const (
	jsonKeyIfID = "if-id"
	// jsonKeyMode is the encapsulation mode key every SA and policy row shares.
	jsonKeyMode = "mode"
	// jsonKeyESN is the Extended Sequence Numbers key an SA row and a Child SA
	// object share (RFC 7296 Section 3.3.2, RFC 4303 Section 3.3.3).
	jsonKeyESN = "esn"
	// fieldDirection, fieldEncryption and fieldIntegrity are row keys the SA,
	// policy and Child SA shapes share with their column orders.
	fieldDirection  = "direction"
	fieldAction     = responseKeyAction
	fieldEncryption = "encryption"
	fieldIntegrity  = "integrity"
	// fieldSrc and fieldDst are the SA and policy endpoint keys, which the
	// column orders and the address fields name too.
	fieldSrc = "src"
	fieldDst = "dst"
	// fieldTunnelSrc and fieldTunnelDst are the policy template endpoints.
	fieldTunnelSrc = "tunnel-src"
	fieldTunnelDst = "tunnel-dst"
	// fieldSPI and fieldReqID are row keys the SA and policy shapes share with
	// their column orders. fieldSPI holds the text of limitKeySPI and names the
	// row's member, not the pipe key an operator types.
	fieldSPI   = "spi"
	fieldReqID = "reqid"
	// fieldInitiatorSPI and fieldResponderSPI are the IKE SA keys
	// show_ipsec.go and monitor_ipsec.go share.
	fieldInitiatorSPI = "initiator-spi"
	fieldResponderSPI = "responder-spi"
)

// The per-SA option keys. Each is present on every SA row, and null with
// options-known false when the backend did not read the options back.
const (
	jsonKeyDFBit          = "df-bit"
	jsonKeyDSCPMap        = "dscp-map"
	jsonKeyICMPErrorCheck = "icmp-error-check"
	jsonKeyOptionsKnown   = "options-known"
)

func saInfoToMap(sa *dataplane.SAInfo) map[string]any {
	row := saInfoRow(sa)
	// RFC 4301 Sections 8.1, 5.1.2.1 and 6.2: the DF treatment, the outer DSCP
	// treatment and the ICMP error payload check, as the dataplane reads them back.
	// An unread SA keeps the keys with null rather than the copy and false zero
	// values, which are real treatments and would read as a measurement.
	row[jsonKeyOptionsKnown] = sa.OptionsRead
	if !sa.OptionsRead {
		row[jsonKeyDFBit] = nil
		row[jsonKeyDSCPMap] = nil
		row[jsonKeyICMPErrorCheck] = nil
		return row
	}
	row[jsonKeyDFBit] = sa.Options.DF.String()
	row[jsonKeyDSCPMap] = sa.Options.OuterDSCP.String()
	row[jsonKeyICMPErrorCheck] = sa.Options.ICMPErrorCheck
	// Each option rides on one side only: the ICMP error payload check on the state
	// that decrypts (inbound), the DF and outer DSCP treatments on the state that
	// encapsulates (outbound). The side that cannot carry an option renders it null,
	// because its zero value (false, copy) would read as a treatment the SA applies.
	// Only a direction the dataplane recorded (SAInfo.Dir) decides it. With none,
	// every option is shown as read: the flags are what the dataplane holds, and
	// guessing the side would hide one of them.
	switch sa.Dir {
	case dataplane.SADirIn:
		row[jsonKeyDFBit] = nil
		row[jsonKeyDSCPMap] = nil
	case dataplane.SADirOut:
		row[jsonKeyICMPErrorCheck] = nil
	case dataplane.SADirFwd:
		// No XFRM state carries the forward direction (XFRMA_SA_DIR names in and
		// out only), so saDirFromKernel never yields it; every option stays as read.
	}
	return row
}

// saInfoRow renders the columns every SA row carries.
func saInfoRow(sa *dataplane.SAInfo) map[string]any {
	return map[string]any{
		fieldSPI:             sa.SPI,
		fieldSrc:             ipString(sa.Src),
		fieldDst:             ipString(sa.Dst),
		jsonKeyIfID:          sa.IfID,
		"proto":              ipsecProtoName(sa.Proto),
		jsonKeyMode:          ipsecModeName(sa.Mode),
		fieldDirection:       policyDirName(sa.Dir),
		fieldReqID:           sa.ReqID,
		fieldEncryption:      sa.Encryption,
		"encryption-keybits": sa.EncryptionKeyBits,
		fieldIntegrity:       sa.Integrity,
		"integrity-keybits":  sa.IntegrityKeyBits,
		"replay-window":      sa.ReplayWindow,
		// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.
		jsonKeyESN:     sa.ESN,
		"bytes":        counterOrNil(sa.BytesCurrent, !sa.CountersUnknown),
		"packets":      counterOrNil(sa.PacketsCurrent, !sa.CountersUnknown),
		"bytes-hard":   counterOrNil(sa.BytesHard, !sa.LimitsUnknown),
		"packets-hard": counterOrNil(sa.PacketsHard, !sa.LimitsUnknown),
		"added-at":     timeString(sa.AddedAt),
		"used-at":      timeString(sa.UsedAt),
	}
}

func handleShowVPNIPsecDataplanePolicy(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	dp, errResp := activeDataplane()
	if errResp != nil {
		return errResp, nil
	}

	policies, err := dp.ListPolicies()
	if err != nil {
		return dataplaneReadError("SPD", err), nil
	}

	rows := make([]map[string]any, 0, len(policies))
	for i := range policies {
		rows = append(rows, policyInfoToMap(&policies[i]))
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"policies": rows}}, nil
}

func policyInfoToMap(p *dataplane.PolicyInfo) map[string]any {
	row := policyInfoRow(p)
	// RFC 4301 Section 4.4.1.1: an ICMP or ICMPv6 policy holds the message type and
	// code in its port pair (dataplane.IsICMPProto). The rows name them as such, beside
	// the raw port columns the kernel stores.
	if dataplane.IsICMPProto(p.UpperProto) {
		row["icmp-type"] = portOrRangeString(p.SrcPort, p.SrcPortRange)
		row["icmp-code"] = portOrRangeString(p.DstPort, p.DstPortRange)
	}
	// RFC 4301 Section 6.2: whether an outbound ICMP error may be mapped back onto
	// the SA this entry resolves to, as the dataplane holds it on the entry.
	row["icmp-error-return"] = p.ICMPErrorReturn
	// RFC 4301 Section 6.2: whether this discard entry lets the inbound payload check
	// admit an ICMP error whose reversed payload matches its SA (the catch-all only).
	row["icmp-error-yield"] = p.ICMPErrorYield
	// RFC 4301 Section 5.2, step 4: whether this forward bypass lets a forwarded ICMP
	// error that arrived on an SA be judged by its payload (an operator bypass's FWD
	// gate or FWD decision only).
	row["icmp-error-payload"] = p.ICMPErrorPayload
	// RFC 4301 Section 4.4.1: the final entry of the SPD. A peer that negotiated the
	// wildcard holds the catch-all's own kernel identity, so the listing has no
	// catch-all row there: the PROTECT row says which final entry it stands in for and
	// with which disposition Ze puts it back (dataplane.PolicyInfo.Displaced). The OUT
	// PROTECT row of a tunnel that names its networks says the same of its hold. Every
	// other row reads "none", never a blank cell.
	row["displaced-final-entry"] = displacedFinalEntryName(p)
	row["displaced-final-action"] = displacedFinalActionName(p)
	return row
}

// noneValue is the word for a row that stands in for no final entry.
const noneValue = "none"

// displacedFinalEntryName renders the role of the final entry a PROTECT policy stands
// in for, "catch-all", "interface-catch-all" or, for the hold of its tunnel,
// "tunnel-hold", and "none" for a row that stands in for none.
func displacedFinalEntryName(p *dataplane.PolicyInfo) string {
	if !p.Displaced.Held() {
		return noneValue
	}
	return p.Displaced.Role.String()
}

// displacedFinalActionName renders the disposition of that final entry, the one Ze
// puts back when the PROTECT policy is removed, and "none" beside a "none" entry.
func displacedFinalActionName(p *dataplane.PolicyInfo) string {
	if !p.Displaced.Held() {
		return noneValue
	}
	return policyActionName(p.Displaced.Action)
}

// policyInfoRow renders the columns every policy row carries.
func policyInfoRow(p *dataplane.PolicyInfo) map[string]any {
	return map[string]any{
		fieldSrc:       prefixOrRangeString(p.Src, p.SrcRange),
		fieldDst:       prefixOrRangeString(p.Dst, p.DstRange),
		"src-port":     portOrRangeString(p.SrcPort, p.SrcPortRange),
		"dst-port":     portOrRangeString(p.DstPort, p.DstPortRange),
		fieldDirection: policyDirName(p.Dir),
		"upper-proto":  p.UpperProto,
		"priority":     p.Priority,
		jsonKeyIfID:    p.IfID,
		"if-index":     p.IfIndex,
		// RFC 4301 Section 4.4.1: the SPD selection function. Each row names the
		// SPD it sits in ("node", the bound interface, "if-id <n>", "socket", or
		// "vpp-spd-<id>") and the job Ze installed it for. A row Ze did not
		// install reads role "unknown", never a blank cell.
		"spd":          p.SPDName(),
		"role":         p.Role.String(),
		"action":       policyActionName(p.Action),
		jsonKeyMode:    ipsecModeName(p.Mode),
		fieldReqID:     p.ReqID,
		fieldTunnelSrc: ipString(p.TunnelSrc),
		fieldTunnelDst: ipString(p.TunnelDst),
		// A policy ze did not install is the common case on a node running
		// another IKE daemon. It is reported as unknown, never as a blank cell
		// that reads as unowned (ai/rules/evidence.md). owner-known keeps the
		// two apart for a JSON reader, and for a peer that is itself called
		// "unknown".
		"owner":       policyOwnerName(p),
		"owner-known": p.OwnerKnown,
	}
}

func handleShowVPNIPsecDataplaneDrift(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	observation, err := observeDataplane()
	if err != nil {
		return dataplaneReadError("SAD", err), nil
	}

	// Extra kernel identities are legitimate during make-before-break rekey.
	inKernel := make(map[dataplane.SAIdentity]bool, len(observation.SAs))
	for i := range observation.SAs {
		sa := &observation.SAs[i]
		inKernel[dataplane.IdentityOf(sa.SPI, sa.Dst, sa.Proto, sa.IfID)] = true
	}

	peers := observation.Peers
	names := make([]string, 0, len(peers))
	for name := range peers {
		names = append(names, name)
	}
	slices.Sort(names)

	found := make([]driftFinding, 0)
	for _, name := range names {
		info := peers[name]
		if !info.HasChild {
			continue
		}
		for _, want := range []struct {
			id  dataplane.SAIdentity
			dir string
		}{
			{info.ChildInID, "inbound"},
			{info.ChildOutID, "outbound"},
		} {
			if want.id.SPI == 0 || inKernel[want.id] {
				continue
			}
			found = append(found, driftFinding{
				peer: name, spi: want.id.SPI, dir: want.dir, ifID: info.ChildIfID,
			})
		}
	}

	if len(found) == 0 {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{"drift": []map[string]any{}},
		}, nil
	}

	return &plugin.Response{Status: plugin.StatusError, Error: driftMessage(found)}, nil
}

// driftFinding is one Child SA the engine counts as installed that the kernel
// SAD does not hold.
type driftFinding struct {
	peer string
	spi  uint32
	dir  string
	ifID uint32
}

// driftMessage renders every finding into the error string.
//
// EVERY FACT GOES IN THE MESSAGE. Drift returns StatusError so the command exits
// non-zero (AC-3), and the dispatcher rebuilds an error response from its
// message alone and discards Data. A finding left out of this string is a
// finding the operator never sees.
func driftMessage(found []driftFinding) string {
	var b textbuf.Buffer
	b.Str("ipsec dataplane drift: the ike engine believes ").Int(int64(len(found)))
	if len(found) == 1 {
		b.Str(" child SA is installed that the kernel SAD does not hold:")
	} else {
		b.Str(" child SAs are installed that the kernel SAD does not hold:")
	}
	for i := range found {
		b.Str(" peer ").Quoted(found[i].peer)
		b.Byte(' ').Str(found[i].dir)
		b.Str(" spi ").Uint32(found[i].spi)
		if found[i].ifID != 0 {
			b.Str(" if_id ").Uint32(found[i].ifID)
		}
		b.Byte(';')
	}
	return b.String()
}

// unknownValue is what a renderer prints when the answer is not available. It
// is a word rather than a blank so a reader can tell "not known" from "none"
// (ai/rules/evidence.md).
const unknownValue = "unknown"

// The helpers below render ONE VALUE each into the JSON payload. They are not
// output formatting: the table and the `| json` form are both built by
// command.ApplyPipes from the keys above.

func ipString(ip net.IP) string {
	if len(ip) == 0 {
		return ""
	}
	return ip.String()
}

// prefixOrRangeString renders the text a VPP row carries instead of one prefix (a
// non-CIDR inclusive range, or both readings of an entry whose address family
// nothing decides) verbatim when present, falling back to prefixString so XFRM rows remain unchanged.
func prefixOrRangeString(n *net.IPNet, raw string) string {
	if raw != "" {
		return raw
	}
	return prefixString(n)
}

// prefixString names the wildcard rather than rendering an empty span, so a
// site-to-site selector is legible. A nil prefix is the wildcard ze installs.
func prefixString(n *net.IPNet) string {
	if n == nil {
		return "any"
	}
	return n.String()
}

// portOrRangeString renders a non-exact, non-any inclusive port range verbatim
// when present, falling back to portString so XFRM rows remain unchanged.
func portOrRangeString(p dataplane.PortMatch, raw string) string {
	if raw != "" {
		return raw
	}
	return portString(p)
}

func portString(p dataplane.PortMatch) string {
	if p.IsAny() {
		return "any"
	}
	var b textbuf.Buffer
	b.Reset().Uint16(p.Port)
	if p.Mask != 0xffff {
		mask := [2]byte{byte(p.Mask >> 8), byte(p.Mask)}
		b.Str("/0x").Hex(mask[:])
	}
	return b.String()
}

// timeString renders the zero time as an empty string. The zero time means the
// kernel never recorded the event, and rendering it as 1970-01-01 would put a
// plausible date where there is no answer.
func timeString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func ipsecProtoName(proto uint8) string {
	switch proto {
	case 50:
		return "esp"
	case 51:
		return "ah"
	default:
		var b textbuf.Buffer
		return b.Str("proto-").Uint8(proto).String()
	}
}

func ipsecModeName(mode uint8) string {
	switch mode {
	case dataplane.ModeTransport:
		return "transport"
	case dataplane.ModeTunnel:
		return "tunnel"
	default:
		return unknownValue
	}
}

func policyDirName(dir dataplane.SADir) string {
	switch dir {
	case dataplane.SADirIn:
		return "in"
	case dataplane.SADirOut:
		return "out"
	case dataplane.SADirFwd:
		return "fwd"
	default:
		// Kernel and registered-backend directions are an open set.
		return unknownValue
	}
}

// policyActionName renders an SPD disposition of RFC 4301 Section 4.4.1 (and
// VPP's foreign RESOLVE action) as the word an operator sees.
//
// It NEVER defaults to a disposition. The predecessor returned "protect" for
// everything that was not a bypass, so the discard entries of Section 7.4 printed as
// their own opposite: an operator reading `show` saw traffic being protected where
// the kernel was dropping it (ai/rules/principles.md).
func policyActionName(a dataplane.SPAction) string {
	switch a {
	case dataplane.SPActionProtect:
		return "protect"
	case dataplane.SPActionBypass:
		return "bypass"
	case dataplane.SPActionDiscard:
		return "discard"
	case dataplane.SPActionResolve:
		return "resolve"
	default:
		// Registered-backend policy actions are an open set.
		return unknownValue
	}
}

// policyOwnerName renders the owner join's miss as a word rather than a blank.
//
// A blank owner reads as "this policy belongs to nobody". The truth is "ze did
// not install it", which on a node running another IKE daemon is both common and
// important (ai/rules/evidence.md).
func policyOwnerName(p *dataplane.PolicyInfo) string {
	if !p.OwnerKnown {
		return unknownValue
	}
	if p.Owner == "" {
		return "unnamed"
	}
	return p.Owner
}
