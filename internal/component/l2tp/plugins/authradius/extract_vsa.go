// Design: docs/architecture/l2tp/cos-vendor-radius.md -- vendor VSA CoS/rate extraction
// Related: extract.go -- extractAuthMetadata calls extractVSACoSProfile
// Related: coa.go -- readCoAChange calls parseMikrotikRate and matchVendorCoS

package l2tpauthradius

import (
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// extractVSACoSProfile scans every sub-attribute of the Vendor-Specific
// attributes for a CoS profile name. Returns the first match across Cisco,
// Juniper, Nokia, and Huawei VSAs. Unknown vendors are silently ignored.
func extractVSACoSProfile(pkt *radius.Packet) string {
	for vsa, err := range pkt.VSAs() {
		if err != nil {
			continue
		}
		if len(vsa.Value) == 0 {
			continue
		}
		if name := matchVendorCoS(vsa.VendorID, vsa.VendorType, vsa.Value); name != "" {
			return name
		}
	}
	return ""
}

// extractVSARates scans every sub-attribute of the Vendor-Specific attributes
// for a MikroTik rate value. Returns the download and upload rates in bits per
// second, or zeros if not found.
func extractVSARates(pkt *radius.Packet) (download, upload uint64) {
	for vsa, err := range pkt.VSAs() {
		if err != nil {
			continue
		}
		if len(vsa.Value) == 0 {
			continue
		}
		if vsa.VendorID == radius.VendorMikrotik && vsa.VendorType == radius.MikrotikRateLimit {
			dl, ul := parseMikrotikRate(vsa.Value)
			if dl > 0 {
				return dl, ul
			}
		}
	}
	return 0, 0
}

func matchVendorCoS(vendorID uint32, vendorType uint8, value []byte) string {
	switch vendorID {
	case radius.VendorCisco:
		if vendorType == radius.CiscoAVPair {
			name, ok := parseCiscoAVPairCoS(value)
			if ok {
				return name
			}
		}
	case radius.VendorJuniper:
		if vendorType == radius.ERXIngressPolicyName || vendorType == radius.ERXEgressPolicyName {
			return string(value)
		}
	case radius.VendorNokia:
		if vendorType == radius.AlcSubscriberQoSOverride {
			return string(value)
		}
	case radius.VendorHuawei:
		if vendorType == radius.HWSubscriberQoSProfile {
			return string(value)
		}
	}
	return ""
}

const (
	ciscoQoSPolicyInPrefix  = "subscriber:sub-qos-policy-in="
	ciscoQoSPolicyOutPrefix = "subscriber:sub-qos-policy-out="
)

// parseCiscoAVPairCoS extracts a QoS profile name from a Cisco-AVPair
// value. Returns the profile name and true if the AVPair contains a
// recognized QoS policy key. Splits on the first "=" to handle values
// containing "=" characters.
func parseCiscoAVPairCoS(value []byte) (string, bool) {
	s := string(value)
	if strings.HasPrefix(s, ciscoQoSPolicyInPrefix) {
		name := s[len(ciscoQoSPolicyInPrefix):]
		if name != "" {
			return name, true
		}
		return "", false
	}
	if strings.HasPrefix(s, ciscoQoSPolicyOutPrefix) {
		name := s[len(ciscoQoSPolicyOutPrefix):]
		if name != "" {
			return name, true
		}
		return "", false
	}
	if strings.Contains(s, "=") {
		key, _, _ := strings.Cut(s, "=")
		logger().Debug("cisco-avpair: unrecognized key", "key", key)
	}
	return "", false
}

// parseMikrotikRate parses a MikroTik Mikrotik-Rate-Limit value.
// Format: "rx-rate[/tx-rate] [burst fields...]"
// Rate suffixes: k (1000), M (1000000), G (1000000000); plain = bps.
// Returns download and upload rates in bits per second.
func parseMikrotikRate(value []byte) (download, upload uint64) {
	s := strings.TrimSpace(string(value))
	if s == "" {
		return 0, 0
	}
	ratePart, _, _ := strings.Cut(s, " ")

	parts := strings.SplitN(ratePart, "/", 2)
	download = parseMikrotikRateValue(parts[0])
	if len(parts) == 2 {
		upload = parseMikrotikRateValue(parts[1])
	} else {
		upload = download
	}
	return download, upload
}

func parseMikrotikRateValue(s string) uint64 {
	if s == "" {
		return 0
	}
	var mult uint64 = 1
	switch {
	case strings.HasSuffix(s, "G"):
		mult = 1_000_000_000
		s = s[:len(s)-1]
	case strings.HasSuffix(s, "M"):
		mult = 1_000_000
		s = s[:len(s)-1]
	case strings.HasSuffix(s, "k"):
		mult = 1_000
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || (mult > 1 && n > math.MaxUint64/mult) {
		return 0
	}
	return n * mult
}

// mikrotikRateToFilterID converts a MikroTik rate pair in bps to a string that
// traffic.ParseFilterIDRate can parse.
//
// Both directions are written. The MikroTik Rate-Limit attribute carries
// rx/tx, the shaper now enforces both, and a rewrite that kept only the
// download rate lost the subscriber's upload limit before the shaper saw it.
func mikrotikRateToFilterID(downloadBps, uploadBps uint64) string {
	if downloadBps == 0 {
		return ""
	}
	var tb textbuf.Buffer
	tb.Uint(downloadBps).Str("bit")
	if uploadBps > 0 && uploadBps != downloadBps {
		tb.Byte('/').Uint(uploadBps).Str("bit")
	}
	return tb.String()
}

// extractWISPrRates extracts WISPr-Bandwidth-Max-Down and WISPr-Bandwidth-Max-Up
// (Vendor 14122, Types 8 and 7) from pkt. Either direction may be absent; zero
// values, invalid lengths, and duplicate instances return an error.
func extractWISPrRates(pkt *radius.Packet) (down, up uint64, hasDown, hasUp bool, err error) {
	for vsa, verr := range pkt.VSAs() {
		if verr != nil {
			continue
		}
		if vsa.VendorID != radius.VendorWISPr {
			continue
		}
		switch vsa.VendorType {
		case radius.WISPrBandwidthMaxDown:
			if hasDown {
				return 0, 0, false, false, errors.New("duplicate WISPr-Bandwidth-Max-Down attribute")
			}
			if len(vsa.Value) != 4 {
				return 0, 0, false, false, errors.New("WISPr-Bandwidth-Max-Down must be 4 octets")
			}
			v := uint64(binary.BigEndian.Uint32(vsa.Value))
			if v == 0 {
				return 0, 0, false, false, errors.New("WISPr-Bandwidth-Max-Down must be positive")
			}
			down, hasDown = v, true
		case radius.WISPrBandwidthMaxUp:
			if hasUp {
				return 0, 0, false, false, errors.New("duplicate WISPr-Bandwidth-Max-Up attribute")
			}
			if len(vsa.Value) != 4 {
				return 0, 0, false, false, errors.New("WISPr-Bandwidth-Max-Up must be 4 octets")
			}
			v := uint64(binary.BigEndian.Uint32(vsa.Value))
			if v == 0 {
				return 0, 0, false, false, errors.New("WISPr-Bandwidth-Max-Up must be positive")
			}
			up, hasUp = v, true
		}
	}
	return down, up, hasDown, hasUp, nil
}
