// Design: docs/architecture/wire/nlri.md — MUP NLRI plugin
// RFC: standards/rfc/short/draft-ietf-bess-mup-safi.md
//
// Package bgp_mup implements a Mobile User Plane family plugin for ze.
// It handles MUP NLRI (draft-ietf-bess-mup-safi, SAFI 85).
package mup

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// mupFamilies returns the registry's own name for each family this plugin
// decodes. The plugin registration, the CLI help and config.go all read it.
//
// The names are not declared here. family.MustRegister in types.go joins each
// one from its AFI and SAFI parts, so no second spelling exists to drift from.
func mupFamilies() []string {
	return []string{IPv4MUP.String(), IPv6MUP.String()}
}

// familyDecl declares fam to the plugin server, taking its name and its AFI and
// SAFI numbers from the registration in types.go. Nothing here repeats them.
func familyDecl(fam family.Family) sdk.FamilyDecl {
	return sdk.FamilyDecl{
		Name: fam.String(),
		Mode: familyModeDecode,
		AFI:  uint16(fam.AFI),
		SAFI: uint8(fam.SAFI),
	}
}

const (
	// familyModeDecode declares a family this plugin decodes but never encodes.
	// The plugin server reads it as sdk.FamilyDecl.Mode.
	familyModeDecode = "decode"

	// cmdDecode is the text-protocol verb this plugin answers on stdin.
	cmdDecode = "decode"

	// kwRouteType is the keyword that introduces the route type in the
	// CLI-style argument list config.go builds and encode.go parses.
	kwRouteType = "route-type"
)

// The two fields a MUP route type names after itself, in the argument list
// and as YANG leaves: a prefix for interwork and type 1 session routes, an
// address for direct and type 2 session routes.
const (
	kwPrefix  = "prefix"
	kwAddress = "address"
)

var logger = slogutil.DiscardLogger()

// SetLogger sets the package-level logger.
func SetLogger(l *slog.Logger) {
	if l != nil {
		logger = l
	}
}

// runMUPPlugin runs the MUP plugin using the SDK RPC protocol.
func runMUPPlugin(conn net.Conn) int {
	logger.Debug("mup plugin starting (RPC)")

	p := sdk.NewWithConn("bgp-nlri-mup", conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Families: []sdk.FamilyDecl{
			familyDecl(IPv4MUP),
			familyDecl(IPv6MUP),
		},
	})
	if err != nil {
		logger.Error("mup plugin failed", "error", err)
		return 1
	}

	return 0
}

// errMUPEmptySection reports a MUP NLRI section with no octets in it.
var errMUPEmptySection = errors.New("mup: empty NLRI section")

// mupRoute pairs one decoded MUP NLRI with the RFC 7911 Path Identifier that
// preceded it under ADD-PATH (zero and unused otherwise).
type mupRoute struct {
	nlri   *MUP
	pathID uint32
}

// DecodeNLRIHex decodes a MUP NLRI section from hex bytes, returning a data
// structure. This is the in-process fast path registered in the plugin registry.
//
// The hex is a whole MP_REACH_NLRI or MP_UNREACH_NLRI section, which packs as
// many NLRIs as fit, so every one of them is decoded. One NLRI answers as an
// object and several answer as an array, matching decode_mp.go's nlriRoutes.
//
// addPath states whether each NLRI carries a 4-octet Path Identifier ahead of it
// (RFC 7911 Section 3). The hex alone cannot say, so the flag travels with it.
func DecodeNLRIHex(family, hexStr string, addPath, _ bool) (any, error) {
	afi, err := familyToAFI(family)
	if err != nil {
		return nil, err
	}

	data, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("invalid hex: %w", err)
	}

	routes, err := decodeMUPSection(afi, data, addPath)
	if err != nil {
		return nil, err
	}
	return mupSectionJSON(routes, addPath), nil
}

// decodeMUPSection decodes every NLRI packed into one MUP NLRI section.
//
// draft-ietf-bess-mup-safi Section 3.1 frames each MUP NLRI as:
//
//	+-----------------------------------+
//	| Path Identifier (4 octets, opt)   |  offset 0 (only when ADD-PATH)
//	+-----------------------------------+
//	| Architecture Type (1 octet)       |  offset p
//	+-----------------------------------+
//	| Route Type (2 octets)             |  offset p+1
//	+-----------------------------------+
//	| Length (1 octet)                  |  offset p+3
//	+-----------------------------------+
//	| Route Type specific (variable)    |  offset p+4, Length octets
//	+-----------------------------------+
//
// Any remainder that fails to parse is an error rather than the end of the
// walk, so trailing malformed octets are never silently discarded. The walk is
// bounded by len(data) because each successful ParseMUP consumes at least the
// 4-octet MUP header.
func decodeMUPSection(afi AFI, data []byte, addPath bool) ([]mupRoute, error) {
	if len(data) == 0 {
		return nil, errMUPEmptySection
	}

	var routes []mupRoute
	for remaining := data; len(remaining) > 0; {
		// RFC 7911 Section 3: "the NLRI encoding MUST be extended by prepending
		// the Path Identifier field, which is of four octets."
		pathID, rest, err := nlri.SplitPathID(remaining, addPath)
		if err != nil {
			return nil, err
		}

		m, tail, err := ParseMUP(afi, rest)
		if err != nil {
			return nil, fmt.Errorf("parse MUP failed: %w", err)
		}

		routes = append(routes, mupRoute{nlri: m, pathID: pathID})
		remaining = tail
	}
	return routes, nil
}

// mupSectionJSON renders a decoded MUP section as one JSON object for a single
// NLRI or a slice of objects for multiple NLRIs.
func mupSectionJSON(routes []mupRoute, addPath bool) any {
	objects := make([]map[string]any, 0, len(routes))
	for _, route := range routes {
		object := mupToJSON(route.nlri)
		if addPath {
			object["path-id"] = route.pathID
		}
		objects = append(objects, object)
	}
	if len(objects) == 1 {
		return objects[0]
	}
	return objects
}

// RunCLIDecode decodes MUP NLRI from hex string for CLI mode.
// This is for direct CLI invocation: ze plugin bgp-mup --nlri <hex>.
func RunCLIDecode(hexData, family string, textOutput bool, output, errOut io.Writer) int {
	writeErr := func(format string, args ...any) {
		_, e := fmt.Fprintf(errOut, format, args...) //nolint:errcheck // output
		_ = e
	}
	writeOut := func(s string) {
		_, e := fmt.Fprintln(output, s) //nolint:errcheck // output
		_ = e
	}

	afi, err := familyToAFI(family)
	if err != nil {
		writeErr("error: invalid family: %s (expected ipv4/mup or ipv6/mup)\n", family)
		return 1
	}

	data, err := hex.DecodeString(hexData)
	if err != nil {
		writeErr("error: invalid hex: %v\n", err)
		return 1
	}

	routes, err := decodeMUPSection(afi, data, false)
	if err != nil {
		writeErr("error: %v\n", err)
		return 1
	}

	if textOutput {
		for _, route := range routes {
			writeOut(route.nlri.String())
		}
		return 0
	}

	jsonBytes, err := json.MarshalIndent(mupSectionJSON(routes, false), "", "  ")
	if err != nil {
		writeErr("error: JSON encoding failed: %v\n", err)
		return 1
	}
	writeOut(string(jsonBytes))
	return 0
}

// RunDecode implements the stdin/stdout decode protocol for in-process use.
// Reads lines like "decode nlri <family> <hex>", writes "decoded json <json>".
func RunDecode(input io.Reader, output io.Writer) int {
	write := func(s string) error {
		_, err := fmt.Fprintln(output, s)
		return err
	}

	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) >= 4 && parts[0] == cmdDecode && parts[1] == "nlri" {
			fam := parts[2]
			hexData := parts[3]
			// The CLI and the plugin text command both hand over NLRI octets with no
			// negotiation behind them, so no Path Identifier precedes them
			// (RFC 7911 Section 3 puts one there only when ADD-PATH is negotiated).
			data, err := DecodeNLRIHex(fam, hexData, false, false)
			if err == nil {
				if raw, merr := json.Marshal(data); merr == nil {
					if werr := write("decoded json " + string(raw)); werr != nil {
						return 1
					}
					continue
				}
			}
		}
		if err := write("decoded unknown"); err != nil {
			return 1
		}
	}
	// bufio.Scanner reports a read failure and an over-long line through Err(),
	// never through Scan(). Without this the caller sees a clean, complete decode.
	if err := scanner.Err(); err != nil {
		var eb textbuf.Buffer
		_ = write(eb.Str("decoded error ").Err(err).String())
		return 1
	}
	return 0
}

// familyToAFI resolves a family name to the AFI of the MUP family it names. The
// registry resolves the name, so only its own spelling is accepted and a family
// that is not MUP is refused rather than given an AFI.
func familyToAFI(name string) (AFI, error) {
	fam, ok := family.LookupFamily(strings.ToLower(name))
	if !ok {
		return 0, fmt.Errorf("unsupported family: %s", name)
	}
	if fam != IPv4MUP && fam != IPv6MUP {
		return 0, fmt.Errorf("unsupported family: %s", name)
	}
	return fam.AFI, nil
}
