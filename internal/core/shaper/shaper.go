// Design: docs/architecture/l2tp/subscriber-session-model.md -- shared subscriber shaper policy registry
// Related: docs/research/l2tpv2-ze-integration.md -- C-1 policy shaper subscriber rates

package shaper

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// NoneRef is the reserved per-interface reference value that opts an interface
// out of its transport-level default shaper policy.
const NoneRef = "none"

const filterPrefix = "shaper:"

// Mode selects the enforcement mechanism for a subscriber shaper policy.
type Mode uint8

const (
	// ModeUnspecified is the zero value representing an unset enforcement mode.
	ModeUnspecified Mode = iota
	// ModeTBF enforces download with a kernel TBF qdisc and upload with an ingress policer.
	ModeTBF
	// ModeHTB enforces download with a single-class kernel HTB qdisc and upload with an ingress policer.
	ModeHTB
	// ModePolicer enforces download and upload with per-direction policers (kernel clsact or VPP policer).
	ModePolicer
)

const (
	modeNameTBF     = "tbf"
	modeNameHTB     = "htb"
	modeNamePolicer = "policer"
)

var modeNames = map[Mode]string{
	ModeTBF:     modeNameTBF,
	ModeHTB:     modeNameHTB,
	ModePolicer: modeNamePolicer,
}

// String returns the YANG enumeration name for the shaper mode.
func (m Mode) String() string {
	if name, ok := modeNames[m]; ok {
		return name
	}
	return "unspecified"
}

// Valid reports whether m is one of the named shaper enforcement modes.
func (m Mode) Valid() bool {
	_, ok := modeNames[m]
	return ok
}

// ParseMode converts a configuration mode string into a typed Mode.
func ParseMode(name string) (Mode, bool) {
	switch name {
	case modeNameTBF:
		return ModeTBF, true
	case modeNameHTB:
		return ModeHTB, true
	case modeNamePolicer:
		return ModePolicer, true
	default:
		return ModeUnspecified, false
	}
}

// Policy defines a named subscriber rate-shaping policy configured under `policy shaper <name>`.
type Policy struct {
	Mode         Mode
	DownloadRate uint64
	UploadRate   uint64
}

// UploadRateOrDefault returns the effective upload rate in bits per second,
// falling back to DownloadRate when UploadRate was left unset.
func (p Policy) UploadRateOrDefault() uint64 {
	if p.UploadRate > 0 {
		return p.UploadRate
	}
	return p.DownloadRate
}

// Validate verifies that the policy carries a valid mode and positive rates.
func (p Policy) Validate() error {
	if !p.Mode.Valid() {
		return fmt.Errorf("policy shaper mode %q is invalid; expected tbf, htb, or policer", p.Mode)
	}
	if p.DownloadRate == 0 {
		return errors.New("policy shaper download-rate must be positive")
	}
	if p.UploadRate == 0 {
		return errors.New("policy shaper upload-rate must be positive")
	}
	return nil
}

var (
	mu       sync.RWMutex
	policies = map[string]Policy{}
)

// Replace installs set as the running shaper policy table in one atomic swap.
// Safe for concurrent use.
func Replace(set map[string]Policy) {
	installed := make(map[string]Policy, len(set))
	maps.Copy(installed, set)
	mu.Lock()
	policies = installed
	mu.Unlock()
}

// Lookup returns the installed shaper policy for name and whether it exists.
// Safe for concurrent use.
func Lookup(name string) (Policy, bool) {
	mu.RLock()
	p, ok := policies[name]
	mu.RUnlock()
	return p, ok
}

// All returns a shallow copy of every installed shaper policy keyed by name.
// Safe for concurrent use.
func All() map[string]Policy {
	mu.RLock()
	defer mu.RUnlock()
	out := make(map[string]Policy, len(policies))
	maps.Copy(out, policies)
	return out
}

// ParseFilterID extracts the policy name from a RADIUS Filter-Id value with a
// "shaper:" prefix, refusing empty names and the reserved "none" keyword.
func ParseFilterID(filterID string) (string, bool) {
	if !strings.HasPrefix(filterID, filterPrefix) {
		return "", false
	}
	name := filterID[len(filterPrefix):]
	if name == "" {
		return "", false
	}
	if name == NoneRef {
		return "", false
	}
	return name, true
}

// ParsePoliciesMap parses `policy shaper <name>` entries from a policy section
// map (`map[string]any` holding an optional `"shaper"` key). parseRate must not
// be nil and converts rate strings (such as "10mbit") to bits per second.
func ParsePoliciesMap(policySection map[string]any, parseRate func(string) (uint64, error)) (map[string]Policy, error) {
	out := map[string]Policy{}
	if len(policySection) == 0 {
		return out, nil
	}
	if parseRate == nil {
		return nil, errors.New("policy shaper: rate parser is required")
	}
	rawShapers, present := policySection["shaper"]
	// refuse-by-default: guards ResolveReference -- an absent policy/shaper list yields an empty map so unconfigured shaper consumers stay idle
	if !present {
		return out, nil
	}
	if rawShapers == nil {
		return out, nil
	}
	shaperMap, ok := rawShapers.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("policy shaper: expected named policy map, got %T", rawShapers)
	}
	names := make([]string, 0, len(shaperMap))
	for name := range shaperMap {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		if name == "" {
			return nil, errors.New("policy shaper: policy name must not be empty")
		}
		if name == NoneRef {
			return nil, opererr.New(
				`policy shaper name "none" is reserved`,
				`"none" disables per-interface shaper inheritance and cannot name a policy definition`,
				"rename the policy shaper entry to a descriptive name such as broadband-100m",
			)
		}
		entryMap, ok := shaperMap[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("policy shaper %q: expected settings container, got %T", name, shaperMap[name])
		}
		p, err := parseOnePolicy(name, entryMap, parseRate)
		if err != nil {
			return nil, err
		}
		out[name] = p
	}
	return out, nil
}

func policyMessage(name, suffix string) string {
	var tb textbuf.Buffer
	tb.Str("policy shaper ").Quoted(name).Byte(' ').Str(suffix)
	return tb.String()
}

func policyRateFix(name, leaf, value string) string {
	var tb textbuf.Buffer
	tb.Str("set policy shaper ").Str(name).Byte(' ').Str(leaf).Byte(' ').Str(value)
	return tb.String()
}

func parseOnePolicy(name string, entry map[string]any, parseRate func(string) (uint64, error)) (Policy, error) {
	modeStr := "tbf"
	if rawMode, present := entry["mode"]; present {
		s, ok := rawMode.(string)
		if !ok {
			return Policy{}, fmt.Errorf("policy shaper %q mode: expected string, got %T", name, rawMode)
		}
		if s != "" {
			modeStr = s
		}
	}
	mode, ok := ParseMode(modeStr)
	if !ok {
		var what textbuf.Buffer
		what.Str("policy shaper ").Quoted(name).Str(" has unsupported mode ").Quoted(modeStr)
		return Policy{}, opererr.New(
			what.String(),
			"Subscriber shaper mode must be one of tbf, htb, or policer.",
			policyRateFix(name, "mode", "tbf"),
		)
	}

	rawDownload, hasDownload := entry["download-rate"]
	if !hasDownload {
		return Policy{}, opererr.New(
			policyMessage(name, "is missing download-rate"),
			"Every subscriber shaper policy requires a mandatory download-rate.",
			policyRateFix(name, "download-rate", "<rate>"),
		)
	}
	downStr, ok := rawDownload.(string)
	if !ok {
		return Policy{}, opererr.New(
			policyMessage(name, "has invalid download-rate"),
			"download-rate must be a non-empty rate string such as 10mbit.",
			policyRateFix(name, "download-rate", "<rate>"),
		)
	}
	if downStr == "" {
		return Policy{}, opererr.New(
			policyMessage(name, "has invalid download-rate"),
			"download-rate must be a non-empty rate string such as 10mbit.",
			policyRateFix(name, "download-rate", "<rate>"),
		)
	}
	downBps, err := parseRate(downStr)
	if err != nil {
		var what textbuf.Buffer
		what.Str("policy shaper ").Quoted(name).Str(" has invalid download-rate ").Quoted(downStr)
		return Policy{}, opererr.Wrap(
			err,
			what.String(),
			"download-rate must use a supported rate suffix (bit, kbit, mbit, gbit, bps, kbps, mbps, gbps).",
			policyRateFix(name, "download-rate", "<rate>"),
		)
	}
	if downBps == 0 {
		return Policy{}, opererr.New(
			policyMessage(name, "download-rate must be positive, got 0"),
			"A zero download rate leaves the policy unable to shape subscriber traffic.",
			policyRateFix(name, "download-rate", "10mbit"),
		)
	}

	upBps := downBps
	if rawUpload, hasUpload := entry["upload-rate"]; hasUpload {
		upStr, ok := rawUpload.(string)
		if !ok {
			return Policy{}, opererr.New(
				policyMessage(name, "has invalid upload-rate"),
				"upload-rate must be a non-empty rate string such as 5mbit when specified.",
				policyRateFix(name, "upload-rate", "<rate>"),
			)
		}
		if upStr == "" {
			return Policy{}, opererr.New(
				policyMessage(name, "has invalid upload-rate"),
				"upload-rate must be a non-empty rate string such as 5mbit when specified.",
				policyRateFix(name, "upload-rate", "<rate>"),
			)
		}
		parsedUp, err := parseRate(upStr)
		if err != nil {
			var what textbuf.Buffer
			what.Str("policy shaper ").Quoted(name).Str(" has invalid upload-rate ").Quoted(upStr)
			return Policy{}, opererr.Wrap(
				err,
				what.String(),
				"upload-rate must use a supported rate suffix (bit, kbit, mbit, gbit, bps, kbps, mbps, gbps).",
				policyRateFix(name, "upload-rate", "<rate>"),
			)
		}
		if parsedUp == 0 {
			var fix textbuf.Buffer
			fix.Str("delete policy shaper ").Str(name).Str(" upload-rate")
			return Policy{}, opererr.New(
				policyMessage(name, "upload-rate must be positive, got 0"),
				"A zero upload rate leaves upload shaping invalid; omit upload-rate to match download-rate.",
				fix.String(),
			)
		}
		upBps = parsedUp
	}

	p := Policy{
		Mode:         mode,
		DownloadRate: downBps,
		UploadRate:   upBps,
	}
	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	return p, nil
}

// ResolveReference resolves the effective shaper policy for a transport or interface
// from policies. When ifaceRef is "none", it opts out cleanly (configured=false,
// err=nil). When transportRef is "none", an error is returned because "none" is valid
// only as a per-interface override.
func ResolveReference(policies map[string]Policy, transportRef, ifaceRef string) (name string, p Policy, configured bool, err error) {
	if ifaceRef == NoneRef {
		return "", Policy{}, false, nil
	}
	ref := ifaceRef
	if ref == "" {
		ref = transportRef
	}
	if ref == "" {
		return "", Policy{}, false, nil
	}
	if ref == NoneRef {
		return "", Policy{}, false, opererr.New(
			`transport shaper reference cannot be "none"`,
			`"none" is valid only under pppoe interface <name> shaper to opt out of a transport default.`,
			"delete the transport shaper leaf to leave sessions unshaped",
		)
	}
	found, ok := policies[ref]
	if !ok {
		var what textbuf.Buffer
		what.Str("shaper policy ").Quoted(ref).Str(" is not defined under policy shaper")
		return "", Policy{}, false, opererr.New(
			what.String(),
			"Every transport or interface shaper reference must name an existing policy shaper entry.",
			policyRateFix(ref, "download-rate", "<rate>"),
		)
	}
	return ref, found, true, nil
}
