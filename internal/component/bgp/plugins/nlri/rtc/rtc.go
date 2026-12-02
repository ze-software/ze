// Design: docs/architecture/wire/nlri.md — route target constraint plugin
// RFC: standards/rfc/short/rfc4684.md
//
// Package bgp_rtc implements a Route Target Constraint family plugin for ze.
// It handles RTC NLRI (RFC 4684, SAFI 132).
package rtc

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

const (
	// familyIPv4RTC is the address family name this plugin registers and
	// decodes. The plugin registry, the CLI and the reactor all match a family
	// by exact string.
	familyIPv4RTC = "ipv4/rtc" // AFI 1, SAFI 132

	// familyModeDecode declares the family to the plugin server as one this
	// plugin decodes (sdk.FamilyDecl.Mode). The text encoder is reached through
	// the registry's InProcessNLRIEncoder, as VPLS's is, so the declaration
	// claims no encoding role at Stage 1.
	familyModeDecode = "decode"
)

var logger = slogutil.DiscardLogger()

// SetLogger sets the package-level logger.
func SetLogger(l *slog.Logger) {
	if l != nil {
		logger = l
	}
}

// runRTCPlugin runs the RTC plugin using the SDK RPC protocol.
func runRTCPlugin(conn net.Conn) int {
	logger.Debug("rtc plugin starting (RPC)")

	p := sdk.NewWithConn("bgp-nlri-rtc", conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Families: []sdk.FamilyDecl{
			{Name: familyIPv4RTC, Mode: familyModeDecode, AFI: 1, SAFI: 132},
		},
	})
	if err != nil {
		logger.Error("rtc plugin failed", "error", err)
		return 1
	}

	return 0
}

// DecodeNLRIHex decodes RTC NLRI from hex bytes, returning a data structure.
// This is the in-process fast path registered in the plugin registry.
//
// addPath states whether the NLRI carries a 4-octet Path Identifier ahead of it
// (RFC 7911 Section 3). The hex alone cannot say, so the flag travels with it.
func DecodeNLRIHex(family, hexStr string, addPath, _ bool) (any, error) {
	if family != familyIPv4RTC {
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

	rtc, _, err := parseRTC(data)
	if err != nil {
		return nil, fmt.Errorf("parse RTC failed: %w", err)
	}

	result := rtcToJSON(rtc)
	if addPath {
		result["path-id"] = pathID
	}
	return result, nil
}

// RunCLIDecode decodes RTC NLRI from hex string for CLI mode.
// This is for direct CLI invocation: ze plugin bgp-rtc --nlri.
func RunCLIDecode(hexData, family string, textOutput bool, output, errOut io.Writer) int {
	writeErr := func(format string, args ...any) {
		_, e := fmt.Fprintf(errOut, format, args...) //nolint:errcheck // output
		_ = e
	}
	writeOut := func(s string) {
		_, e := fmt.Fprintln(output, s) //nolint:errcheck // output
		_ = e
	}

	if family != familyIPv4RTC {
		writeErr("error: invalid family: %s (expected ipv4/rtc)\n", family)
		return 1
	}

	data, err := hex.DecodeString(hexData)
	if err != nil {
		writeErr("error: invalid hex: %v\n", err)
		return 1
	}

	rtc, _, err := parseRTC(data)
	if err != nil {
		writeErr("error: parse RTC failed: %v\n", err)
		return 1
	}

	if textOutput {
		writeOut(rtc.String())
		return 0
	}

	result := rtcToJSON(rtc)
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

// rtcToJSON converts a parsed RTC NLRI to a JSON-friendly map.
func rtcToJSON(r *RTC) map[string]any {
	return map[string]any{
		"origin-as":    r.OriginAS(),
		"route-target": r.routeTargetValue().String(),
		"is-default":   r.isDefault(),
	}
}
