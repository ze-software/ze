// Design: docs/architecture/config/yang-config-design.md — custom validators
// Detail: validators_register.go — init registration of validators into registry
// Related: schema.go — schema types and validation
// RFC: standards/rfc/short/rfc5301.md -- TLV 137 Dynamic Hostname: the 7-bit ASCII value and the domain-name content (sec 3)
// RFC: standards/rfc/short/rfc2181.md -- label and full-name length limits behind that domain-name reference (sec 11)

package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config/loginservice"
	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errPort0IsNotValidIn = errors.New("port 0 is not valid in port spec")

// BusMessageNameValidator returns a validator for canonical "namespace:name"
// (and "cli:<prefix>") bus message identifiers.
func BusMessageNameValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			return validateBusMessageName(str)
		},
		CompleteFn: allBusMessageNames,
	}
}

// BusMessageOrNoneValidator returns a validator accepting either the "none"
// keyword or a canonical bus message identifier.
func BusMessageOrNoneValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if str == plugin.BusKeywordNone {
				return nil
			}
			return validateBusMessageName(str)
		},
		CompleteFn: func() []string {
			names := allBusMessageNames()
			out := make([]string, 0, len(names)+1)
			out = append(out, plugin.BusKeywordNone)
			out = append(out, names...)
			return out
		},
	}
}

// BusPathOrNoneValidator returns a validator accepting either the "none"
// keyword or a short slash bus participant path.
func BusPathOrNoneValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			return plugin.ValidateBusPathOrNone(str)
		},
		CompleteFn: func() []string {
			targets := allBusParticipantCompletions()
			out := make([]string, 0, len(targets)+1)
			out = append(out, plugin.BusKeywordNone)
			out = append(out, targets...)
			return out
		},
	}
}

// BusParticipantPathValidator returns a validator for short slash bus
// participant paths (without the "none" keyword).
func BusParticipantPathValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			return plugin.ValidateBusPathSyntax(str)
		},
		CompleteFn: allBusParticipantCompletions,
	}
}

func validateBusMessageName(str string) error {
	ns, _, ok := events.SplitMessageName(str)
	if !ok {
		return fmt.Errorf("%q is not a valid bus message name (expected namespace:name, e.g. %s)",
			str, firstBusMessageExample())
	}
	if ns == events.NamespaceCLI {
		return nil
	}
	if events.IsValidMessage(str) {
		return nil
	}
	if externalDeclaresBusMessage(str) {
		return nil
	}
	if known := allBusMessageNames(); len(known) > 0 {
		return fmt.Errorf("%q is not a registered bus message (valid: %s)", str, textbuf.Join(known, ", "))
	}
	return fmt.Errorf("%q is not a registered bus message", str)
}

func externalDeclaresBusMessage(full string) bool {
	for _, ext := range ExternalBusDeclarations() {
		for _, s := range ext.Sends {
			if s.Message == full {
				return true
			}
		}
		for _, r := range ext.Receives {
			if r.Message == full {
				return true
			}
		}
	}
	return false
}

func allBusMessageNames() []string {
	seen := make(map[string]bool)
	var out []string
	add := func(name string) {
		if name == "" {
			return
		}
		if seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, def := range events.AllMessages() {
		add(def.FullName())
	}
	for _, ext := range ExternalBusDeclarations() {
		for _, s := range ext.Sends {
			add(s.Message)
		}
		for _, r := range ext.Receives {
			add(r.Message)
		}
	}
	slices.Sort(out)
	return out
}

func firstBusMessageExample() string {
	if known := allBusMessageNames(); len(known) > 0 {
		return known[0]
	}
	return "cli:show"
}

func allBusParticipantCompletions() []string {
	seen := map[string]bool{busEndpointPrefixHint: true}
	out := []string{busEndpointPrefixHint}
	for _, target := range yang.BusParticipantTargets() {
		segs := stripSchemaPrefixes(target)
		if len(segs) == 0 {
			continue
		}
		short := "/" + textbuf.Join(segs, "/")
		if seen[short] {
			continue
		}
		seen[short] = true
		out = append(out, short)
	}
	slices.Sort(out)
	return out
}

// AddressFamilyValidator returns a validator that checks if a value is a registered address family.
// Queries the plugin registry at validation time (not creation time) so it reflects
// whatever families are currently registered.
func AddressFamilyValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			families := registry.FamilyMap()
			if _, registered := families[str]; !registered {
				return fmt.Errorf("%q is not a registered address family", str)
			}
			return nil
		},
		CompleteFn: func() []string {
			families := registry.FamilyMap()
			names := make([]string, 0, len(families))
			for name := range families {
				names = append(names, name)
			}
			slices.Sort(names)
			return names
		},
	}
}

// NonzeroIPv4Validator returns a validator that accepts valid IPv4 addresses
// except 0.0.0.0. Combine with LiteralSelfValidator via "|" for next-hop leaves.
func NonzeroIPv4Validator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			addr, err := netip.ParseAddr(str)
			if err != nil || !addr.Is4() {
				return fmt.Errorf("%q is not a valid IPv4 address for %s", str, path)
			}
			if addr == netip.IPv4Unspecified() {
				return fmt.Errorf("0.0.0.0 is not valid for %s", path)
			}
			return nil
		},
	}
}

// LiteralSelfValidator returns a validator that accepts only the literal string "self".
func LiteralSelfValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if str == "self" {
				return nil
			}
			return fmt.Errorf("%q is not \"self\"", str)
		},
	}
}

// macPattern validates MAC address format (xx:xx:xx:xx:xx:xx).
var macPattern = regexp.MustCompile(`^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$`)

// MACAddressValidator returns a validator for MAC address fields.
// CompleteFn is registered separately by the iface package via
// yang.RegisterCompleteFn to avoid config importing iface.
func MACAddressValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if !macPattern.MatchString(str) {
				return fmt.Errorf("%q is not a valid MAC address (expected xx:xx:xx:xx:xx:xx)", str)
			}
			return nil
		},
	}
}

// OSDeviceNameValidator returns a validator for a leaf naming a KERNEL device
// rather than a ze logical interface: the `os-name` selector. It screens the
// FORM only, so `ze config validate` catches a name no kernel can carry before
// the box is asked to apply it.
//
// The rules it states are the kernel's, not ze's. IFNAMSIZ caps a device name
// at 15 characters plus NUL, and '/' and NUL are forbidden in one. Whitespace
// and ".." are refused as well: the kernel takes them, and a device name
// reaches a sysfs path in ze and in every tool an operator runs beside it.
// They are stated here rather than taken from iface.ValidateIfaceName, because
// config must not import a component that imports it. ISISNETValidator below
// gives the same reason.
//
// iface.ValidateIfaceName stays the authority and is STRICTER. It also refuses
// the CLI's reserved keywords, which bind a ze interface name and say nothing
// about what a NIC is called. This screen is therefore weaker by construction,
// and it cannot refuse a device the daemon accepts.
//
// It does NOT check that the device exists. The YANG promises a binding that
// defers until its device appears, and a config is validated on machines that
// will never run it.
//
// CompleteFn is registered separately by the iface package via
// yang.RegisterCompleteFn, which offers the device names present on the box.
func OSDeviceNameValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			const maxKernelDeviceNameLen = 15 // IFNAMSIZ - 1
			if str == "" || len(str) > maxKernelDeviceNameLen {
				return fmt.Errorf("%q is not a valid kernel device name: length %d not in [1, %d]",
					str, len(str), maxKernelDeviceNameLen)
			}
			if strings.ContainsAny(str, "/\x00 \t\n\r") || strings.Contains(str, "..") {
				return fmt.Errorf("%q is not a valid kernel device name: it contains a forbidden character", str)
			}
			return nil
		},
	}
}

// ISISNETValidator validates an IS-IS Network Entity Title in dotted-hex text
// form (e.g. 49.0001.0000.0000.0001.00). Inline (no isis import, to avoid a
// cycle since the isis component imports config), mirroring the mac-address
// precedent; the isis component registers the CompleteFn via
// yang.RegisterCompleteFn.
//
// ISO/IEC 10589 section 6.2: a NET is an Area Address (1..13 octets) followed by
// the 6-octet System ID and a 1-octet NSEL (0x00 for an IS). Total 8..20 octets.
func ISISNETValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			n, err := isisDecodeNETLen(str)
			if err != nil {
				return fmt.Errorf("%q is not a valid IS-IS NET for %s: %w", str, path, err)
			}
			// ISO/IEC 10589 section 6.2: 1..13 area + 6 system-id + 1 NSEL = 8..20.
			if n < 8 || n > 20 {
				return fmt.Errorf("%q is not a valid IS-IS NET for %s: length %d octets, want 8..20", str, path, n)
			}
			return nil
		},
	}
}

// isisDecodeNETLen decodes the dotted-hex NET groups and returns the total octet
// count, rejecting odd nibble counts and non-hex digits. It does not allocate a
// byte buffer; it counts octets while validating each group is whole octets.
func isisDecodeNETLen(s string) (int, error) {
	if s == "" {
		return 0, errEmptyNET
	}
	total := 0
	for group := range strings.SplitSeq(s, ".") {
		if group == "" {
			return 0, errEmptyNETGroup
		}
		if len(group)%2 != 0 {
			return 0, errOddNETGroup
		}
		for i := range len(group) {
			c := group[i]
			isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
			if !isHex {
				return 0, errBadNETHex
			}
		}
		total += len(group) / 2
	}
	return total, nil
}

var (
	errEmptyNET      = errors.New("empty NET")
	errEmptyNETGroup = errors.New("empty group in NET")
	errOddNETGroup   = errors.New("NET group has an odd number of hex digits")
	errBadNETHex     = errors.New("NET contains a non-hex digit")
)

// ISISSystemIDValidator declares the isis-system-id name for completion only,
// so it carries no ValidateFn and refuses nothing.
//
// The system-id leaf's YANG pattern is the one guard on its shape. Every path
// judges the leaf's type before any custom validator (ValidateLeafValue on the
// parse and set paths, validateEntry ahead of applyCustomValidators on the tree
// walk), and the pattern's error-message tells the operator the form and the
// fix. A ValidateFn here re-checked the same shape: on the parse path it was
// never reached, and on the tree walk it spoke a second refusal for the same
// value.
//
// The name stays declared here because the isis component fills its CompleteFn
// through yang.RegisterCompleteFn, which needs a validator config already
// holds, and config cannot import isis without a cycle.
func ISISSystemIDValidator() yang.CustomValidator {
	return yang.CustomValidator{}
}

// IS-IS dynamic hostname bounds (TLV 137 value, RFC 5301 section 3 and RFC 2181
// section 11). The octet range is Ze's own decision. It is narrower than the
// literal RFC text. 7-bit ASCII alone would admit NUL and the control characters
// into a value RFC 5301 section 3 calls a domain name.
const (
	isisHostnameMinOctet  = 0x20 // space, the lowest printable ASCII octet
	isisHostnameMaxOctet  = 0x7e // tilde, the highest printable ASCII octet
	isisHostnameMaxLabel  = 63   // RFC 2181 section 11
	isisHostnameMaxOctets = 255  // RFC 2181 section 11, and the TLV 137 value cap
)

// ISISHostnameValidator validates the IS-IS dynamic hostname advertised in TLV
// 137. It is the ONLY enforcement point for the value's shape, so every path
// that accepts a config has to reach it. All of them do, through one walk:
// ValidateCustomSections (validate_sections.go) runs applyCustomValidators over
// the isis section, and its two callers are LoadConfig (the daemon start and
// the SIGHUP reload) and runValidation (`ze config validate`, the hub config
// API and the web editor).
//
// The leaf deliberately carries NO YANG `pattern`. A pattern is applied by
// ValidateLeafValue (schema.go) on the config-file parse path, and that path
// aborts before the tree walk runs. A pattern would therefore preempt this
// validator, and the operator would read a regex instead of an actionable error
// (spec-fixit-isis-hostname-ascii, D-1). It is inline here rather than
// in the isis plugin because config cannot import isis without a cycle. That is
// the arrangement isis-net and isis-system-id already use.
//
// RFC 5301 Section 3: "The Value field is encoded in 7-bit ASCII."
// RFC 5301 Section 3: "The content of this value is a domain name, see [RFC2181]."
// The value is REFUSED here rather than sanitized at emit. A backend that cannot
// deliver the operator's request exactly must fail at verify or commit with a
// clear error. It must never silently approximate (ai/rules/protocol.md).
func ISISHostnameValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			return isisCheckHostname(path, str)
		},
	}
}

// isisCheckHostname reports the first rule the value breaks, in this order: the
// value is present, the total length, the character set, then the label
// structure. The character set is checked before the labels because for a UTF-8
// name the offending octet is the operator's actual mistake, and a label
// complaint about the same value would name a consequence instead of the cause.
// The total length is checked before both, so a 400-octet UTF-8 name is reported
// as too long rather than as non-ASCII: the length is the rule that no edit to
// the character set can satisfy.
func isisCheckHostname(path, s string) error {
	if s == "" {
		return fmt.Errorf(
			"%q is not a valid IS-IS hostname for %s: the value is empty. "+
				"RFC 5301 section 3 gives the value 1 to %d octets",
			s, path, isisHostnameMaxOctets)
	}
	if len(s) > isisHostnameMaxOctets {
		return fmt.Errorf(
			"%q is not a valid IS-IS hostname for %s: the value is %d octets. "+
				"RFC 2181 section 11 limits a full domain name to %d octets, "+
				"including the separators",
			s, path, len(s), isisHostnameMaxOctets)
	}
	// RFC 5301 Section 3: "The Value field is encoded in 7-bit ASCII."
	for i := range len(s) {
		c := s[i]
		if c < isisHostnameMinOctet || c > isisHostnameMaxOctet {
			return fmt.Errorf(
				"%q is not a valid IS-IS hostname for %s: octet %d is 0x%02x. "+
					"RFC 5301 section 3 encodes the value in 7-bit ASCII, so each "+
					"character must be a printable ASCII character from space (0x%02x) "+
					"to tilde (0x%02x)",
				s, path, i+1, c, isisHostnameMinOctet, isisHostnameMaxOctet)
		}
	}
	return isisCheckHostnameLabels(path, s)
}

// isisCheckHostnameLabels applies RFC 2181 section 11: "The length of any one
// label is limited to between 1 and 63 octets. A full domain name is limited to
// 255 octets (including the separators)." It bounds LENGTHS only. RFC 2181
// section 11 also says an implementation must not restrict which characters a
// label carries. RFC 5301 section 3 says the value can be any string operators
// want to use. No letter-digit-hyphen rule is applied.
//
// One trailing dot is accepted. It is the conventional absolute form, and RFC
// 2181 section 11 gives the zero-length name the root. A bare "." carries no
// label at all and is refused, as is any other empty label.
func isisCheckHostnameLabels(path, s string) error {
	body := strings.TrimSuffix(s, ".")
	if body == "" {
		return fmt.Errorf(
			"%q is not a valid IS-IS hostname for %s: it carries no label. "+
				"RFC 2181 section 11 gives each label 1 to %d octets. One trailing "+
				"dot is permitted and marks the root",
			s, path, isisHostnameMaxLabel)
	}
	start := 0
	for n, label := range strings.Split(body, ".") {
		switch {
		case label == "":
			return fmt.Errorf(
				"%q is not a valid IS-IS hostname for %s: label %d is empty at octet %d. "+
					"RFC 2181 section 11 gives each label 1 to %d octets. Only one "+
					"trailing dot is permitted, and it marks the root",
				s, path, n+1, start+1, isisHostnameMaxLabel)
		case len(label) > isisHostnameMaxLabel:
			return fmt.Errorf(
				"%q is not a valid IS-IS hostname for %s: label %d is %d octets and "+
					"starts at octet %d. RFC 2181 section 11 gives each label 1 to %d octets",
				s, path, n+1, len(label), start+1, isisHostnameMaxLabel)
		}
		start += len(label) + 1
	}
	return nil
}

// ospfRouterIDValidator validates the OSPFv2 Router ID dotted-quad form. It
// lives in config, not the ospf component, to avoid an import cycle; the ospf
// package registers the CompleteFn through yang.RegisterCompleteFn.
func ospfRouterIDValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			addr, err := netip.ParseAddr(str)
			if err != nil || !addr.Is4() || addr.IsUnspecified() {
				return fmt.Errorf("%q is not a valid OSPF router-id for %s (expected non-zero dotted-quad IPv4)", str, path)
			}
			return nil
		},
	}
}

// ospfAreaIDValidator validates an OSPFv2 Area ID as either dotted quad or a
// decimal uint32, matching the operator forms accepted by OSPF CLIs.
func ospfAreaIDValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if str == "" {
				return fmt.Errorf("empty OSPF area-id for %s", path)
			}
			if strings.Contains(str, ".") {
				addr, err := netip.ParseAddr(str)
				if err != nil || !addr.Is4() {
					return fmt.Errorf("%q is not a valid OSPF area-id for %s (expected dotted-quad IPv4 or uint32)", str, path)
				}
				return nil
			}
			if _, err := strconv.ParseUint(str, 10, 32); err != nil {
				return fmt.Errorf("%q is not a valid OSPF area-id for %s (expected dotted-quad IPv4 or uint32)", str, path)
			}
			return nil
		},
	}
}

// IPv4AddressValidator returns a validator that accepts valid IPv4 addresses.
func IPv4AddressValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			addr, err := netip.ParseAddr(str)
			if err != nil || !addr.Is4() {
				return fmt.Errorf("%q is not a valid IPv4 address for %s", str, path)
			}
			return nil
		},
	}
}

// IPv6AddressValidator returns a validator that accepts valid IPv6 addresses.
func IPv6AddressValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if _, err := netip.ParseAddr(str); err != nil {
				return fmt.Errorf("%q is not a valid IPv6 address for %s", str, path)
			}
			return nil
		},
	}
}

// IPv4PrefixValidator returns a validator that accepts valid IPv4 CIDR prefixes.
func IPv4PrefixValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			pfx, err := netip.ParsePrefix(str)
			if err != nil {
				return fmt.Errorf("%q is not a valid IPv4 prefix for %s: %w", str, path, err)
			}
			if !pfx.Addr().Is4() {
				return fmt.Errorf("%q is not an IPv4 prefix for %s", str, path)
			}
			return nil
		},
	}
}

// IPv6PrefixValidator returns a validator that accepts valid IPv6 CIDR prefixes.
func IPv6PrefixValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if _, err := netip.ParsePrefix(str); err != nil {
				return fmt.Errorf("%q is not a valid IPv6 prefix for %s: %w", str, path, err)
			}
			return nil
		},
	}
}

// IPAddressValidator returns a validator that accepts an address of either
// family, the zone of a scoped IPv6 address included. Its refusal leaves the
// leaf's path out, because SectionValidationError.Message writes it in front.
func IPAddressValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if _, err := netip.ParseAddr(str); err != nil {
				var problem textbuf.Buffer
				problem.Quoted(str).Str(" is not an IPv4 or IPv6 address")
				return opererr.New(
					problem.String(),
					"Ze reads this value as one address, not as a host name or a prefix",
					"write one address, such as 192.0.2.1 or 2001:db8::1",
				)
			}
			return nil
		},
	}
}

// IPPrefixValidator returns a validator that accepts a prefix of either family,
// host bits included. Its refusal leaves the leaf's path out, because
// SectionValidationError.Message writes it in front.
func IPPrefixValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if _, err := netip.ParsePrefix(str); err != nil {
				var problem textbuf.Buffer
				problem.Quoted(str).Str(" is not an IPv4 or IPv6 prefix")
				return opererr.New(
					problem.String(),
					"Ze reads this value as an address and a prefix length",
					"write it as <address>/<length>, such as 10.0.0.0/8 or 2001:db8::/32",
				)
			}
			return nil
		},
	}
}

// SetRefValidator returns a validator that accepts @set-name references to firewall sets.
func SetRefValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if !strings.HasPrefix(str, "@") || len(str) < 2 {
				return fmt.Errorf("%q is not a valid set reference (must start with @)", str)
			}
			return nil
		},
	}
}

var portSpecSetRefPattern = regexp.MustCompile(`^@[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

// PortSpecValidator returns a validator for firewall/policy-route port specs.
// Accepts a whole named-set reference (@set-name) or comma-separated ports and
// ranges. Numeric ports are real TCP/UDP ports, so 0 is rejected here.
func PortSpecValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if str == "" {
				return fmt.Errorf("empty port spec for %s", path)
			}
			if portSpecSetRefPattern.MatchString(str) {
				return nil
			}
			if strings.HasPrefix(str, "@") {
				return fmt.Errorf("%q is not a valid port set reference", str)
			}

			count := 0
			for entry := range strings.SplitSeq(str, ",") {
				count++
				if count > 128 {
					return fmt.Errorf("port spec %q has more than 128 entries", str)
				}
				if entry == "" || strings.TrimSpace(entry) != entry {
					return fmt.Errorf("invalid empty or spaced port entry %q in %q", entry, str)
				}
				if loStr, hiStr, ok := strings.Cut(entry, "-"); ok {
					lo, err := parsePortSpecNumber(loStr)
					if err != nil {
						return err
					}
					hi, err := parsePortSpecNumber(hiStr)
					if err != nil {
						return err
					}
					if hi < lo {
						return fmt.Errorf("inverted port range %q", entry)
					}
					continue
				}
				if _, err := parsePortSpecNumber(entry); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func parsePortSpecNumber(s string) (uint16, error) {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid port %q", s)
	}
	if n == 0 {
		return 0, errPort0IsNotValidIn
	}
	return uint16(n), nil
}

// RedistributeSourceValidator returns a validator for redistribute source names.
// Validates against the central redistribute source registry. Each protocol
// component registers its own sources (e.g., BGP registers ibgp/ebgp).
func RedistributeSourceValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if _, found := redistribute.LookupSource(str); !found {
				return fmt.Errorf("%q is not a registered redistribute source", str)
			}
			return nil
		},
		CompleteFn: redistribute.SourceNames,
	}
}

// LoginServiceValidator returns a validator for login-service names under
// system/authorization/login-service/service. Each login surface registers its
// own service name at init(), so compiling out a surface removes its name from
// validation and editor completion.
func LoginServiceValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if _, found := loginservice.Lookup(str); found {
				return nil
			}
			offered := loginservice.Names()
			if len(offered) == 0 {
				return fmt.Errorf("login service %q is not offered by this build (no login services are registered)", str)
			}
			return fmt.Errorf("login service %q is not offered by this build (offered: %s)",
				str, textbuf.Join(offered, ", "))
		},
		CompleteFn: loginservice.Names,
	}
}

// RegisteredProtocolValidator returns a validator for a leaf that names a route
// protocol, such as `rib { fib-withhold [ bgp isis ] }`.
//
// The vocabulary is the protocol registry (internal/core/redistevents), which is
// the one complete list of the protocols this binary carries. A leaf keyed on a
// protocol name therefore accepts exactly what registered, and a protocol added
// later is accepted with no edit here and no edit to the YANG.
//
// The refusal NAMES the registered protocols, because an operator who typed a
// name Ze does not know needs the list rather than a verdict.
func RegisteredProtocolValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if _, found := redistevents.ProtocolIDOf(str); !found {
				return fmt.Errorf("%q is not a registered protocol (registered: %s)",
					str, textbuf.Join(redistevents.ProtocolNames(), ", "))
			}
			return nil
		},
		CompleteFn: redistevents.ProtocolNames,
	}
}

func sortedInternalPluginNames() []string {
	return registry.SelectableNames()
}

// ExternalPluginNameValidator returns the validator for the key of a
// `plugin external <name>` block. The hub binds the connect-back token to that
// name, and the auth handshake refuses a name ipc.CheckPluginName refuses, so
// the commit refuses the same names from the same declaration rather than
// letting the plugin hang at its connect-back.
func ExternalPluginNameValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			name, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			return ipc.CheckPluginName(name)
		},
	}
}

// InternalPluginNameValidator returns a validator for the internal plugin `use` leaf.
// Validates against registered built-in plugin names from the plugin registry.
func InternalPluginNameValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if !registry.Has(str) {
				return fmt.Errorf("%q is not a registered internal plugin (available: %s)",
					str, textbuf.Join(sortedInternalPluginNames(), ", "))
			}
			return nil
		},
		CompleteFn: sortedInternalPluginNames,
	}
}

// CommunityRangeValidator returns a validator that checks BGP community values.
// Accepts well-known names (no-export, blackhole, graceful-shutdown, etc.),
// ASN:value format (both parts uint16 0-65535), hex (0xNNNNNNNN), and bare uint32.
func CommunityRangeValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			_, err := attribute.ParseCommunity(str)
			if err != nil {
				return fmt.Errorf("invalid community %q: %w", str, err)
			}
			return nil
		},
		CompleteFn: attribute.WellKnownCommunityNames,
	}
}

// unimplementedVRFValidator refuses every value of the per-unit `vrf` leaf in
// ze-iface-conf.yang.
//
// The leaf has no reader. parseUnits (internal/component/iface/config.go) never
// looks up "vrf" in the unit map, unitEntry carries no VRF field, and no kernel
// backend code creates a VRF device or enslaves a member. So the leaf used to
// validate, commit, and do nothing: an operator who put a unit in a VRF for
// isolation got traffic on the main table with no error at all.
//
// Refusing is what removes the false promise. Deleting the leaf from the schema
// would not: nothing in the config walk emits ErrTypeUnknown
// (internal/component/config/validate_sections.go documents this), so an unknown
// `vrf` leaf would be skipped and the same config would still load silently.
//
// Delete this validator, its registration, and the ze:validate binding on the
// leaf when VRF support ships.
func unimplementedVRFValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, _ any) error {
			return errors.New("vrf is not implemented: ze creates no VRF device and enslaves no interface, " +
				"so traffic on this unit uses the main routing table and the isolation this leaf names is not in force; " +
				"remove the leaf")
		},
	}
}

// crashMemoryImageValidator refuses `system crash-dump memory-image enabled
// true` on a build that cannot stage a capture kernel.
//
// A full memory image is written by a second kernel that kexec starts after the
// fault, and gokrazy's reboot path kexecs on amd64 only. On any other
// architecture the leaf would commit, appear in `show configuration`, and
// capture nothing: the operator would believe the box is covered until the day
// it panics. The refusal names the architecture so the reason is on the screen
// rather than in a manual.
//
// The architecture is the one this binary was BUILT for, which is the target's
// own architecture on the appliance and the build host's when a config is
// validated before an image is made.
// crashCaptureArch is the architecture the memory-image refusal is judged
// against. It is a variable rather than a direct runtime.GOARCH read so the
// refusal branch is reachable from a test: a compiled test sees exactly one
// architecture, and the branch that matters is the one this machine is not.
var crashCaptureArch = runtime.GOARCH

func crashMemoryImageValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			enabled, read := configvalue.Bool(value)
			if !read {
				return errors.New("memory-image enabled must be true or false")
			}
			if !enabled || crashCaptureArch == "amd64" {
				return nil
			}
			var tb textbuf.Buffer
			return errors.New(tb.Str("memory-image needs a kexec-staged capture kernel, which ze does not stage on ").
				Str(crashCaptureArch).Str("; only amd64 stages one, so set memory-image enabled false and rely on the backtrace this architecture does capture").String())
		},
	}
}

// loopbackFetchHosts are the hosts Ze reads over plain HTTP: the loopback
// address and the name that resolves to it. A mirror on the box itself, and a
// test server, are the two things they exist for.
var loopbackFetchHosts = []string{"127.0.0.1", "::1", "localhost"}

// ValidateFetchURL answers whether Ze will read a file from this URL.
//
// HTTPS anywhere, and plain HTTP only from the host itself. What the rule
// protects is the ANSWER: a file Ze fetches decides operator-visible facts,
// so a transport nobody authenticates MUST NOT carry it off the box.
//
// The host is compared after parsing, never by prefix. A prefix test reads
// "http://127.0.0.1.example.com/" as loopback, which is a host the operator
// does not own, and it was the shape this rule carried until 2026-09-03
// (plan/journal/guard-added-to-one-half-of-a-pair.md).
//
// A port is part of the address and not of the host, so "http://127.0.0.1:8080"
// is the same host as "http://127.0.0.1".
func ValidateFetchURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("the url is empty")
	}

	// A refusal names what it refused, and an operator's URL can carry
	// userinfo, so every spelling of it here is the redacted one: this message
	// reaches the terminal, the web and the log (internal/core/redact).
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%q is not a url: %w", redact.URL(rawURL), redact.URLError(err))
	}

	switch parsed.Scheme {
	case "https":
		if parsed.Host == "" {
			return fmt.Errorf("%q names no host", redact.URL(rawURL))
		}
		return nil
	case "http":
		if slices.Contains(loopbackFetchHosts, parsed.Hostname()) {
			return nil
		}
		return fmt.Errorf("%q reads %s over plain http: use https, or read from %s",
			redact.URL(rawURL), parsed.Hostname(), strings.Join(loopbackFetchHosts, ", "))
	default:
		return fmt.Errorf("%q uses the %q scheme: use https, or http from %s",
			redact.URL(rawURL), parsed.Scheme, strings.Join(loopbackFetchHosts, ", "))
	}
}

// DelegationSourceValidator refuses a RIR delegation source Ze will not read.
//
// The URL names one registry's delegation file, and that file decides which
// registry Ze reports as holding an AS number. So it is held to the fetch rule
// above rather than to the leaf's own pattern, which can say "http or https"
// and cannot say "plain http from this host alone".
func DelegationSourceValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", value)
			}
			if err := ValidateFetchURL(str); err != nil {
				return fmt.Errorf("delegation source: %w", err)
			}
			return nil
		},
	}
}
