// Design: docs/architecture/wire/nlri.md — VPLS NLRI plugin
// RFC: standards/rfc/short/rfc4761.md
//
// Package bgp_vpls implements a VPLS family plugin for ze.
// It handles VPLS NLRI (RFC 4761, SAFI 65).
package vpls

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
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// familyVPLS is the canonical address family string for VPLS.
const familyVPLS = "l2vpn/vpls"

var logger = slogutil.DiscardLogger()

// SetLogger sets the package-level logger.
func SetLogger(l *slog.Logger) {
	if l != nil {
		logger = l
	}
}

// runVPLSPlugin runs the VPLS plugin using the SDK RPC protocol.
func runVPLSPlugin(conn net.Conn) int {
	logger.Debug("vpls plugin starting (RPC)")

	p := sdk.NewWithConn("bgp-nlri-vpls", conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Families: []sdk.FamilyDecl{
			{Name: familyVPLS, Mode: "decode", AFI: 25, SAFI: 65},
		},
	})
	if err != nil {
		logger.Error("vpls plugin failed", "error", err)
		return 1
	}

	return 0
}

// errVPLSEmptySection reports a VPLS NLRI section with no octets in it.
var errVPLSEmptySection = errors.New("vpls: empty NLRI section")

// vplsRoute pairs one decoded VPLS NLRI with the RFC 7911 Path Identifier that
// preceded it under ADD-PATH (zero and unused otherwise).
type vplsRoute struct {
	nlri   *VPLS
	pathID uint32
}

// DecodeNLRIHex decodes a VPLS NLRI section from hex bytes, returning a data
// structure. This is the in-process fast path registered in the plugin registry.
//
// The hex is a whole MP_REACH_NLRI or MP_UNREACH_NLRI section, which packs as
// many NLRIs as fit, so every one of them is decoded. One NLRI answers as an
// object and several answer as an array, matching decode_mp.go's nlriRoutes.
//
// addPath states whether each NLRI carries a 4-octet Path Identifier ahead of it
// (RFC 7911 Section 3). The hex alone cannot say, so the flag travels with it.
func DecodeNLRIHex(family, hexStr string, addPath, _ bool) (any, error) {
	if family != familyVPLS {
		return nil, fmt.Errorf("unsupported family: %s", family)
	}

	data, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("invalid hex: %w", err)
	}

	routes, err := decodeVPLSSection(data, addPath)
	if err != nil {
		return nil, err
	}
	return vplsSectionJSON(routes, addPath), nil
}

// decodeVPLSSection decodes every NLRI packed into one VPLS NLRI section.
//
// RFC 4761 Section 3.2.2 frames each VPLS NLRI as:
//
//	+-----------------------------------+
//	| Path Identifier (4 octets, opt)   |  offset 0 (only when ADD-PATH)
//	+-----------------------------------+
//	| Length (2 octets, >= 17)          |  offset p
//	+-----------------------------------+
//	| Route Distinguisher (8 octets)    |  offset p+2
//	+-----------------------------------+
//	| VE ID (2 octets)                  |  offset p+10
//	+-----------------------------------+
//	| VE Block Offset (2 octets)        |  offset p+12
//	+-----------------------------------+
//	| VE Block Size (2 octets)          |  offset p+14
//	+-----------------------------------+
//	| Label Base (3 octets)             |  offset p+16
//	+-----------------------------------+
//
// Any remainder that fails to parse is an error rather than the end of the
// walk, so trailing malformed octets are never silently discarded. The walk is
// bounded by len(data) because each successful ParseVPLS consumes at least 19
// octets.
func decodeVPLSSection(data []byte, addPath bool) ([]vplsRoute, error) {
	if len(data) == 0 {
		return nil, errVPLSEmptySection
	}

	var routes []vplsRoute
	for remaining := data; len(remaining) > 0; {
		// RFC 7911 Section 3: "the NLRI encoding MUST be extended by prepending
		// the Path Identifier field, which is of four octets."
		pathID, rest, err := nlri.SplitPathID(remaining, addPath)
		if err != nil {
			return nil, err
		}

		v, tail, err := ParseVPLS(rest)
		if err != nil {
			return nil, fmt.Errorf("parse VPLS failed: %w", err)
		}

		routes = append(routes, vplsRoute{nlri: v, pathID: pathID})
		remaining = tail
	}
	return routes, nil
}

// vplsSectionJSON renders a decoded VPLS section as one JSON object for a
// single NLRI or a slice of objects for multiple NLRIs.
func vplsSectionJSON(routes []vplsRoute, addPath bool) any {
	objects := make([]map[string]any, 0, len(routes))
	for _, route := range routes {
		object := vplsToJSON(route.nlri)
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

// RunCLIDecode decodes VPLS NLRI from hex string for CLI mode.
// This is for direct CLI invocation: ze plugin bgp-vpls --nlri.
func RunCLIDecode(hexData, family string, textOutput bool, output, errOut io.Writer) int {
	writeErr := func(format string, args ...any) {
		_, e := fmt.Fprintf(errOut, format, args...) //nolint:errcheck // output
		_ = e
	}
	writeOut := func(s string) {
		_, e := fmt.Fprintln(output, s) //nolint:errcheck // output
		_ = e
	}

	if family != familyVPLS {
		writeErr("error: invalid family: %s (expected %s)\n", family, familyVPLS)
		return 1
	}

	data, err := hex.DecodeString(hexData)
	if err != nil {
		writeErr("error: invalid hex: %v\n", err)
		return 1
	}

	routes, err := decodeVPLSSection(data, false)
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

	jsonBytes, err := json.MarshalIndent(vplsSectionJSON(routes, false), "", "  ")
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
		if len(parts) >= 4 && parts[0] == "decode" && parts[1] == "nlri" {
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

// vplsToJSON converts a parsed VPLS NLRI to a JSON-friendly map.
func vplsToJSON(v *VPLS) map[string]any {
	return map[string]any{
		"rd":             v.RD().String(),
		"ve-id":          v.VEID(),
		keyVEBlockOffset: v.VEBlockOffset(),
		keyVEBlockSize:   v.VEBlockSize(),
		keyLabelBase:     v.LabelBase(),
	}
}
