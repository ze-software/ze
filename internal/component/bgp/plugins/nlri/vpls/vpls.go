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

// DecodeNLRIHex decodes VPLS NLRI from hex bytes, returning a data structure.
// This is the in-process fast path registered in the plugin registry.
//
// addPath states whether the NLRI carries a 4-octet Path Identifier ahead of it
// (RFC 7911 Section 3). The hex alone cannot say, so the flag travels with it.
func DecodeNLRIHex(family, hexStr string, addPath, _ bool) (any, error) {
	if family != familyVPLS {
		return nil, fmt.Errorf("unsupported family: %s", family)
	}

	data, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("invalid hex: %w", err)
	}

	// RFC 7911 Section 3: "the NLRI encoding MUST be extended by prepending the
	// Path Identifier field, which is of four octets."
	pathID, data, err := nlri.SplitPathID(data, addPath)
	if err != nil {
		return nil, err
	}

	vpls, _, err := ParseVPLS(data)
	if err != nil {
		return nil, fmt.Errorf("parse VPLS failed: %w", err)
	}

	result := vplsToJSON(vpls)
	if addPath {
		result["path-id"] = pathID
	}
	return result, nil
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

	vpls, _, err := ParseVPLS(data)
	if err != nil {
		writeErr("error: parse VPLS failed: %v\n", err)
		return 1
	}

	if textOutput {
		writeOut(vpls.String())
		return 0
	}

	result := vplsToJSON(vpls)
	jsonBytes, err := json.MarshalIndent(result, "", "  ")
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
