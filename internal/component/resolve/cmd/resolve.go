// Design: docs/architecture/resolve.md -- resolve command handlers for dispatcher
//
// Package cmd registers resolve operations as dispatcher commands.
// Handlers use a package-level *Resolvers set via SetResolvers() at hub startup.
// Once registered, resolve commands appear as auto-generated MCP tools.
package cmd

import (
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/resolve"
	"github.com/ze-software/ze/internal/component/resolve/cymru"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	_ "github.com/ze-software/ze/internal/component/resolve/yang"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// argType is the CLI argument keyword that introduces a DNS record type.
const argType = "type"

// The response payload keys. keyType holds the same text as argType and names
// something else: one is what an operator types, the other is what the JSON
// carries.
const (
	keyAction  = "action"
	keyCount   = "count"
	keyEntries = "entries"
	keyName    = "name"
	keyRecords = "records"
	keyType    = "type"
)

// actionDeleteEntry is the action a cache-record deletion reports.
const actionDeleteEntry = "delete-entry"

// ASNameUnknown is the name `resolve cymru asn-name` answers for an AS
// number Team Cymru names nothing for. It is an answer, not a failure: a
// lookup that could not learn the name answers an error instead. The looking
// glass reads this word as "no name" (internal/component/lg ASNameUnknown),
// and the hub's looking glass test compares the two.
const ASNameUnknown = "(unknown)"

// ASNameNotConfigured is the refusal detail `resolve cymru asn-name` emits
// when no `system asn-lookup zone` is configured. The looking glass treats
// this refusal like RBAC permission denial (bare AS numbers, no warning), and
// the hub's looking glass test compares the two copies.
const ASNameNotConfigured = "system asn-lookup zone is not set"

// msgCacheUnavailable is what every handler reports when the DNS cache is absent.
const msgCacheUnavailable = "DNS cache not available"

// resolvers holds the shared resolver instances. Set once at hub startup
// via SetResolvers, read by handler functions. Safe because SetResolvers
// is called before the dispatcher starts accepting requests.
var resolvers *resolve.Resolvers

// SetResolvers sets the shared resolver instances for command handlers.
// MUST be called before the dispatcher starts accepting requests.
func SetResolvers(r *resolve.Resolvers) {
	resolvers = r
}

func init() {
	_ = events.RegisterNamespace("resolve", "dns")
	if err := events.RegisterMessage("resolve", "dns"); err != nil {
		panic("BUG: resolve: register message dns: " + err.Error())
	}
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:dns-a", Handler: handleDNSA},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:dns-aaaa", Handler: handleDNSAAAA},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:dns-txt", Handler: handleDNSTXT},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:dns-ptr", Handler: handleDNSPTR},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:cymru-asn-name", Handler: handleCymruASNName},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:peeringdb-max-prefix", Handler: handlePeeringDBMaxPrefix},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:peeringdb-as-set", Handler: handlePeeringDBASSet},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:irr-expand", Handler: handleIRRExpand},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:irr-prefix", Handler: handleIRRPrefix},
	)
}

// fieldASN is the AS number: the argument of the lookups that take one, and its
// key in their answers.
const fieldASN = "asn"

// lookupLeaves are the leaves ze-resolve-cmd.yang declares on the lookups, one
// on each command.
var lookupLeaves = [...]string{"hostname", "ip-address", fieldASN, "as-set"}

// lookupWords answers the one value of a lookup, typed bare or after its
// keyword (`as-set AS-EXAMPLE`), so the keyword is never looked up as the value.
func lookupWords(validated command.ValidatedArgs) []string {
	for _, leaf := range lookupLeaves {
		if value, typed := validated.Keyed(leaf); typed {
			return []string{value}
		}
	}
	return validated.PositionalTokens()
}

// recordWords puts the record name first even when the operator supplied
// the type before the name. Both cache removal and lookup accept that order.
func recordWords(validated command.ValidatedArgs) []string {
	words := lookupWords(validated)
	if recordType, ok := validated.Keyed(argType); ok {
		words = append(words, argType, recordType)
	}
	return words
}

func requireArg(args []string, name string) (string, *plugin.Response) {
	if len(args) == 0 {
		return "", &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: resolve ... <" + name + ">",
		}
	}
	return args[0], nil
}

func requireASN(args []string) (uint32, *plugin.Response) {
	s, errResp := requireArg(args, fieldASN)
	if errResp != nil {
		return 0, errResp
	}
	// asn.Parse reads the asdot spellings beside the decimal one, so an
	// operator looks up the AS number in the notation they read it in.
	n, err := asn.Parse(s)
	if err != nil {
		return 0, &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("invalid ASN %q: %v", s, err),
		}
	}
	return n, nil
}

func errResponse(msg string) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: msg}, nil
}

func dnsResult(records []string, resolveErr error) (*plugin.Response, error) {
	if resolveErr != nil {
		return errResponse(resolveErr.Error())
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{keyRecords: records},
	}, nil
}

// DNS handlers.

func handleDNSA(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	if resolvers == nil || resolvers.DNS == nil {
		return errResponse("DNS resolver not available")
	}
	name, errResp := requireArg(args, "hostname")
	if errResp != nil {
		return errResp, nil
	}
	records, err := resolvers.DNS.ResolveA(name)
	return dnsResult(records, err)
}

func handleDNSAAAA(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	if resolvers == nil || resolvers.DNS == nil {
		return errResponse("DNS resolver not available")
	}
	name, errResp := requireArg(args, "hostname")
	if errResp != nil {
		return errResp, nil
	}
	records, err := resolvers.DNS.ResolveAAAA(name)
	return dnsResult(records, err)
}

func handleDNSTXT(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	if resolvers == nil || resolvers.DNS == nil {
		return errResponse("DNS resolver not available")
	}
	name, errResp := requireArg(args, "hostname")
	if errResp != nil {
		return errResp, nil
	}
	records, err := resolvers.DNS.ResolveTXT(name)
	return dnsResult(records, err)
}

func handleDNSPTR(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	if resolvers == nil || resolvers.DNS == nil {
		return errResponse("DNS resolver not available")
	}
	addr, errResp := requireArg(args, "address")
	if errResp != nil {
		return errResp, nil
	}
	records, err := resolvers.DNS.ResolvePTR(addr)
	return dnsResult(records, err)
}

// Cymru handler.

func cymruNotConfiguredResponse(command string) (*plugin.Response, error) {
	return plugin.OperatorErrorResponse(opererr.New(
		command+": "+ASNameNotConfigured,
		"Ze contacts no AS name lookup service that the configuration does not name",
		"set system asn-lookup zone "+cymru.KnownZone,
	)), nil
}

func handleCymruASNName(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	var client *cymru.CymruResolver
	if resolvers != nil {
		client, _ = resolvers.CymruClient()
	}
	if client == nil {
		return cymruNotConfiguredResponse("resolve cymru asn-name")
	}
	asn, errResp := requireASN(args)
	if errResp != nil {
		return errResp, nil
	}
	name, err := client.LookupASNName(ctx.Context(), asn)
	if err != nil {
		return errResponse(err.Error())
	}
	if name == "" {
		name = ASNameUnknown
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{keyName: name}}, nil
}

// PeeringDB handlers.

func peeringDBNotConfiguredResponse(command, rawURL, rawSource string) (*plugin.Response, error) {
	const (
		fixURL    = "set system peeringdb url " + peeringdb.KnownURL
		fixSource = "set system peeringdb source-address auto"
	)
	var what, fix textbuf.Buffer
	what.Str(command).Str(": ")
	switch {
	case rawURL == "" && rawSource == "":
		what.Str("system peeringdb url and source-address are not set")
		fix.Str(fixURL).Str("\n     ").Str(fixSource)
	case rawURL == "":
		what.Str("system peeringdb url is not set")
		fix.Str(fixURL)
	default:
		what.Str("system peeringdb source-address is not set or cannot be used")
		fix.Str(fixSource)
	}
	return plugin.OperatorErrorResponse(opererr.New(
		what.String(),
		"Ze contacts no PeeringDB server that the configuration does not name",
		fix.String(),
	)), nil
}

func irrNotConfiguredResponse(command, server, source string) (*plugin.Response, error) {
	const (
		fixServer = "set system irr server " + irr.SuggestedWhoisServer
		fixSource = "set system irr source-address auto"
	)
	var what, fix textbuf.Buffer
	what.Str(command).Str(": ")
	switch {
	case server == "" && source == "":
		what.Str("system irr server and source-address are not set")
		fix.Str(fixServer).Str("\n     ").Str(fixSource)
	case server == "":
		what.Str("system irr server is not set")
		fix.Str(fixServer)
	default:
		what.Str("system irr source-address is not set or cannot be used")
		fix.Str(fixSource)
	}
	return plugin.OperatorErrorResponse(opererr.New(
		what.String(),
		"Ze contacts no whois server that the configuration does not name",
		fix.String(),
	)), nil
}

func handlePeeringDBMaxPrefix(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	var client *peeringdb.PeeringDB
	var rawURL, rawSource string
	if resolvers != nil {
		client, rawURL, rawSource = resolvers.PeeringDBClient()
	}
	if client == nil {
		return peeringDBNotConfiguredResponse("resolve peeringdb max-prefix", rawURL, rawSource)
	}
	asn, errResp := requireASN(args)
	if errResp != nil {
		return errResp, nil
	}
	counts, err := client.LookupASN(ctx.Context(), asn)
	if err != nil {
		return errResponse(err.Error())
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldASN: asn,
			"ipv4":   counts.IPv4,
			"ipv6":   counts.IPv6,
		},
	}, nil
}

func handlePeeringDBASSet(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	var client *peeringdb.PeeringDB
	var rawURL, rawSource string
	if resolvers != nil {
		client, rawURL, rawSource = resolvers.PeeringDBClient()
	}
	if client == nil {
		return peeringDBNotConfiguredResponse("resolve peeringdb as-set", rawURL, rawSource)
	}
	asn, errResp := requireASN(args)
	if errResp != nil {
		return errResp, nil
	}
	sets, err := client.LookupASSet(ctx.Context(), asn)
	if err != nil {
		return errResponse(err.Error())
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"sets": sets},
	}, nil
}

// IRR handlers.

func handleIRRExpand(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	var client *irr.IRR
	var server, source string
	if resolvers != nil {
		client, server, source = resolvers.IRRClient()
	}
	if client == nil {
		return irrNotConfiguredResponse("resolve irr as-set", server, source)
	}
	asSet, errResp := requireArg(args, "as-set")
	if errResp != nil {
		return errResp, nil
	}
	asns, err := client.ResolveASSet(ctx.Context(), asSet)
	if err != nil {
		return errResponse(err.Error())
	}
	parts := make([]string, len(asns))
	for i, a := range asns {
		parts[i] = strconv.FormatUint(uint64(a), 10)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"members": parts},
	}, nil
}

func handleIRRPrefix(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := lookupWords(validated)
	var client *irr.IRR
	var server, source string
	if resolvers != nil {
		client, server, source = resolvers.IRRClient()
	}
	if client == nil {
		return irrNotConfiguredResponse("resolve irr prefix", server, source)
	}
	asSet, errResp := requireArg(args, "as-set")
	if errResp != nil {
		return errResp, nil
	}
	prefixes, err := client.LookupPrefixes(ctx.Context(), asSet)
	if err != nil {
		return errResponse(err.Error())
	}
	var lines []string
	for _, p := range prefixes.IPv4 {
		lines = append(lines, p.String())
	}
	for _, p := range prefixes.IPv6 {
		lines = append(lines, p.String())
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{"prefixes": lines},
	}, nil
}
