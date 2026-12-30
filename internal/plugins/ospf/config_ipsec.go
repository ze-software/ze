// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- RFC 4552 manual IPsec (IPv6 family).
// Related: config.go -- parseInterface calls parseIPsec; validateConfigAF calls the checks.
// RFC: standards/rfc/short/rfc4552.md -- OSPFv3 IPsec AH/ESP; standards/rfc/short/rfc4303.md -- ESP SPI/keys.
//
// The RFC 4552 IPsec config surface lives here (not in config.go) so it can be
// removed with the feature. It is parsed for every OSPF interface but is VALID
// only under the IPv6 (OSPFv3) address family; validateConfigAF rejects it on an
// IPv4-family interface (RFC 4552 §5) and alongside a RFC 7166 key chain (the two
// auth paths are mutually exclusive, spec-ospf-ext-16 AC-6).

package ospf

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	// ErrIPsecIPv4Family rejects an IPsec block on an IPv4-family (OSPFv2) interface.
	ErrIPsecIPv4Family = errors.New("ospf: ipsec is an IPv6-family (OSPFv3) feature only (RFC 4552 §5); it cannot be configured on an IPv4-family interface")
	// ErrIPsecSPIReserved rejects an SPI in the RFC 4303 §2.1 reserved range 0..255.
	ErrIPsecSPIReserved = errors.New("ospf: ipsec spi must be 256..4294967295 (RFC 4303 §2.1 reserves 0..255)")
	// ErrIPsecProtocol rejects a protocol other than ah/esp.
	ErrIPsecProtocol = errors.New("ospf: ipsec protocol must be ah or esp (RFC 4552 §3)")
	// ErrIPsecAuthAlgo rejects an integrity algorithm outside sha1/sha256/sha384/sha512.
	ErrIPsecAuthAlgo = errors.New("ospf: ipsec algorithm must be sha1, sha256, sha384, or sha512")
	// ErrIPsecKeyHex rejects a non-hex key.
	ErrIPsecKeyHex = errors.New("ospf: ipsec key must be a hex string")
	// ErrIPsecKeyLength rejects an integrity key whose length does not match the algorithm.
	ErrIPsecKeyLength = errors.New("ospf: ipsec key length does not match the algorithm")
	// ErrIPsecEncAlgo rejects an encryption algorithm outside null/aes128/aes256.
	ErrIPsecEncAlgo = errors.New("ospf: ipsec encryption-algorithm must be null, aes128, or aes256")
	// ErrIPsecEncKeyHex rejects a non-hex encryption key.
	ErrIPsecEncKeyHex = errors.New("ospf: ipsec encryption-key must be a hex string")
	// ErrIPsecEncKeyLength rejects an encryption key whose length does not match the algorithm.
	ErrIPsecEncKeyLength = errors.New("ospf: ipsec encryption-key length does not match the encryption-algorithm")
	// ErrIPsecMissingEncKey rejects ESP confidentiality with no encryption key.
	ErrIPsecMissingEncKey = errors.New("ospf: ipsec esp with an encryption-algorithm requires an encryption-key")
	// ErrIPsecStrayEncKey rejects an encryption key with no (non-null) encryption algorithm.
	ErrIPsecStrayEncKey = errors.New("ospf: ipsec encryption-key set without an encryption-algorithm")
	// ErrIPsecAHConfidentiality rejects AH + confidentiality (RFC 4552 §4: only ESP).
	ErrIPsecAHConfidentiality = errors.New("ospf: ipsec AH cannot provide confidentiality; use esp for encryption (RFC 4552 §4)")
	// ErrIPsecReplayWindow rejects an anti-replay window outside 0 (disabled) or 32..255.
	ErrIPsecReplayWindow = errors.New("ospf: ipsec replay-window must be 0 (anti-replay disabled) or 32..255 packets (RFC 4302 §3.4.3 requires a minimum window of 32)")
	// ErrIPsecMutualExclusion rejects IPsec and RFC 7166 on the same interface.
	ErrIPsecMutualExclusion = errors.New("ospf: an interface cannot configure both ipsec (RFC 4552) and a 7166 authentication key-chain; they are mutually exclusive auth paths")
)

// ipsecInterfaceConfig is the RFC 4552 manual Security Association for one IPv6-family
// interface. Keys stay as hex strings (masked by ze:sensitive in YANG, never logged);
// the installer decodes them once. All fields are comparable so ipsecEqual can diff a
// reconcile with ==.
type ipsecInterfaceConfig struct {
	SPI      uint32 // RFC 4303 §2.1 SPI (256..4294967295)
	Protocol string // ah | esp
	AuthAlgo string // sha1 | sha256 | sha384 | sha512
	AuthKey  string //nolint:gosec // hex integrity key, masked via ze:sensitive, never logged
	EncAlgo  string // "" | null | aes128 | aes256 (ESP confidentiality; empty/null = auth-only)
	EncKey   string //nolint:gosec // hex encryption key, masked via ze:sensitive, never logged

	// ReplayWindow is the anti-replay window in packets: 0 disables the service and
	// 32..255 enables it (RFC 4302 §3.4.3, RFC 4303 §3.4.3). It is held at the parser's
	// own width, so validateIPsecInterface sees the value the operator wrote rather than
	// one already truncated into the uint8 the dataplane takes; buildIPsecSA narrows it
	// once the range is proven.
	ReplayWindow uint64
}

// hasConfidentiality reports whether ESP confidentiality is requested.
func (c ipsecInterfaceConfig) hasConfidentiality() bool {
	return c.EncAlgo != "" && c.EncAlgo != ipsecEncNull
}

// authKeyBytes decodes the (validated) integrity key.
func (c ipsecInterfaceConfig) authKeyBytes() []byte {
	b, _ := hex.DecodeString(c.AuthKey)
	return b
}

// encKeyBytes decodes the (validated) encryption key, or nil when auth-only.
func (c ipsecInterfaceConfig) encKeyBytes() []byte {
	if !c.hasConfidentiality() {
		return nil
	}
	b, _ := hex.DecodeString(c.EncKey)
	return b
}

// parseIPsec reads an `ipsec { ... }` container into an ipsecInterfaceConfig. It does
// not validate: validateIPsecInterface (called with address-family context) owns range,
// enum, hex-length, ESP-only-confidentiality, and RFC 7166 mutual-exclusion checks so a
// v4-family block reports the family error rather than a hex error.
//
// Two ways to write one value give one result, because ipsecEqual compares blocks: the null
// cipher is no encryption-algorithm, and the keys are in lower case.
func parseIPsec(m map[string]any) *ipsecInterfaceConfig {
	c := &ipsecInterfaceConfig{}
	if v, ok := configNumber(m["spi"]); ok && v <= 0xFFFFFFFF {
		c.SPI = uint32(v)
	}
	c.Protocol = strings.ToLower(configString(m["protocol"]))
	c.AuthAlgo = strings.ToLower(configString(m["algorithm"]))
	c.AuthKey = strings.ToLower(configString(m["key"]))
	c.EncAlgo = strings.ToLower(configString(m["encryption-algorithm"]))
	if c.EncAlgo == ipsecEncNull {
		c.EncAlgo = ""
	}
	c.EncKey = strings.ToLower(configString(m["encryption-key"]))
	if v, ok := configNumber(m["replay-window"]); ok {
		c.ReplayWindow = v
	}
	return c
}

// validateIPsecInterface enforces the RFC 4552 manual-SA constraints for one IPv6-family
// interface: SPI range (RFC 4303 §2.1), protocol/algorithm enums, hex key length vs
// algorithm, anti-replay window range (RFC 4302 §3.4.3), ESP-only confidentiality (§4),
// and RFC 7166 mutual exclusion (AC-6).
func validateIPsecInterface(ic interfaceConfig) error {
	c := ic.IPsec
	if c.SPI < ipsecSPIMin {
		return fmt.Errorf("%w: interface %q spi %d", ErrIPsecSPIReserved, ic.Name, c.SPI)
	}
	switch c.Protocol {
	case ipsecProtoAH, ipsecProtoESP:
	default:
		return fmt.Errorf("%w: interface %q protocol %q", ErrIPsecProtocol, ic.Name, c.Protocol)
	}
	// RFC 4552 §3: ESP authentication MUST be supported and AH MAY be; both carry an
	// HMAC-SHA integrity transform, so an auth algorithm + key is always required.
	authLen, ok := ipsecAuthKeyLen[c.AuthAlgo]
	if !ok {
		return fmt.Errorf("%w: interface %q algorithm %q", ErrIPsecAuthAlgo, ic.Name, c.AuthAlgo)
	}
	authKey, err := hex.DecodeString(c.AuthKey)
	if err != nil {
		return fmt.Errorf("%w: interface %q", ErrIPsecKeyHex, ic.Name)
	}
	if len(authKey) != authLen {
		return fmt.Errorf("%w: interface %q algorithm %s wants %d bytes, got %d", ErrIPsecKeyLength, ic.Name, c.AuthAlgo, authLen, len(authKey))
	}
	if err := validateIPsecReplayWindow(ic); err != nil {
		return err
	}
	if c.Protocol == ipsecProtoAH {
		// RFC 4552 §4: confidentiality MUST use ESP, never AH.
		if c.hasConfidentiality() || c.EncKey != "" {
			return fmt.Errorf("%w: interface %q", ErrIPsecAHConfidentiality, ic.Name)
		}
	} else if err := validateESPConfidentiality(ic); err != nil {
		return err
	}
	// AC-6: RFC 4552 IPsec and a RFC 7166 (Authentication) key chain are mutually exclusive.
	if ic.Authentication.KeyChain != "" {
		return fmt.Errorf("%w: interface %q", ErrIPsecMutualExclusion, ic.Name)
	}
	return nil
}

// validateIPsecReplayWindow enforces the anti-replay window range. RFC 4302 §3.4.3:
// "All AH implementations MUST support the anti-replay service, though its use may be
// enabled or disabled by the receiver on a per-SA basis." RFC 4303 §3.4.3 says the same
// for ESP, so one leaf serves both protocols. Zero is the disabled case the RFC allows
// the receiver to choose; a window that IS enabled starts at the 32-packet minimum the
// same section makes mandatory to support.
func validateIPsecReplayWindow(ic interfaceConfig) error {
	w := ic.IPsec.ReplayWindow
	if w == ipsecReplayWindowOff {
		return nil
	}
	if w >= ipsecReplayWindowMin && w <= ipsecReplayWindowMax {
		return nil
	}
	return fmt.Errorf("%w: interface %q replay-window %d", ErrIPsecReplayWindow, ic.Name, w)
}

// validateESPConfidentiality validates the optional ESP encryption fields (RFC 4552 §4).
func validateESPConfidentiality(ic interfaceConfig) error {
	c := ic.IPsec
	if c.EncAlgo != "" {
		switch c.EncAlgo {
		case ipsecEncNull, ipsecEncAES128, ipsecEncAES256:
		default:
			return fmt.Errorf("%w: interface %q encryption-algorithm %q", ErrIPsecEncAlgo, ic.Name, c.EncAlgo)
		}
	}
	if !c.hasConfidentiality() {
		if c.EncKey != "" {
			return fmt.Errorf("%w: interface %q", ErrIPsecStrayEncKey, ic.Name)
		}
		return nil
	}
	if c.EncKey == "" {
		return fmt.Errorf("%w: interface %q", ErrIPsecMissingEncKey, ic.Name)
	}
	encKey, err := hex.DecodeString(c.EncKey)
	if err != nil {
		return fmt.Errorf("%w: interface %q", ErrIPsecEncKeyHex, ic.Name)
	}
	if want := ipsecEncKeyLen[c.EncAlgo]; len(encKey) != want {
		return fmt.Errorf("%w: interface %q algorithm %s wants %d bytes, got %d", ErrIPsecEncKeyLength, ic.Name, c.EncAlgo, want, len(encKey))
	}
	return nil
}

// validateSharedIPsec checks the ipsec blocks as the engines get them, after
// shareInterfaceIPsec gave each family its own. An interface can be passive in the family
// that has the block and active in another one.
//
// It refuses one SPI and protocol on two interfaces that cannot share an SA (sharedSAFault).
func validateSharedIPsec(families []v6AFConfig) error {
	var protected []interfaceConfig
	used := make(map[uint32]bool)
	for i := range families {
		active := families[i].cfg.activeInterfaces()
		for j := range active {
			ic := &active[j]
			if ic.IPsec == nil {
				continue
			}
			if err := validateIPsecInterface(*ic); err != nil {
				return fmt.Errorf("address-family %s: %w", families[i].af, err)
			}
			protected = append(protected, *ic)
			used[ic.IPsec.SPI] = true
		}
	}
	owners := make(map[ipsecSAIdentity]*interfaceConfig)
	for i := range protected {
		ic := &protected[i]
		id := ipsecSAIdentity{spi: ic.IPsec.SPI, proto: ipsecProtoNumber(ic.IPsec.Protocol)}
		owner, taken := owners[id]
		if !taken {
			owners[id] = ic
			continue
		}
		fault, why := sharedSAFault(owner, ic)
		if fault == "" {
			continue
		}
		free := uint32(ipsecSPIMin)
		for used[free] { // Ends: used holds one entry for each interface at most.
			free++
		}
		var problem, fix textbuf.Buffer
		problem.Str("OSPFv3 interfaces ").Str(owner.Name).Str(" and ").Str(ic.Name).
			Str(" both use ipsec spi ").Uint32(ic.IPsec.SPI).Str(" with ").Str(ic.IPsec.Protocol).
			Str(", and ").Str(fault)
		fix.Str("set ospf address-family ipv6 interfaces interface ").Str(ic.Name).
			Str(" ipsec spi ").Uint32(free)
		return opererr.New(problem.String(), why, fix.String())
	}
	return nil
}

// sharedSAFault says what stops two interfaces with one SPI and protocol from sharing the
// SA, and why that matters. Both answers are empty when nothing does, and for one interface
// in two address families. Both interfaces need an SA to ff02::5 with the same identity, and
// the kernel holds one, so the blocks have to be equal.
//
// RFC 4552 Section 8: "The user SHOULD be given the choice of sharing the same SA among
// multiple interfaces or using a unique SA per interface."
//
// An SA has one replay window, and the neighbors on two links are two senders:
//
// RFC 4302 Section 2.5: "Thus, for a multi-sender SA, the anti-reply features of AH are not
// available (see Sections 3.3.2 and 3.4.3)."
// RFC 4303 Section 2.2: "Thus, for a multi-sender SA, the anti-replay features of ESP are
// not available (see Sections 3.3.3 and 3.4.3.)"
func sharedSAFault(owner, ic *interfaceConfig) (fault, why string) {
	if !ipsecEqual(owner.IPsec, ic.IPsec) {
		return "the rest of their ipsec blocks differs",
			"interfaces with one SPI and protocol share one security association in the kernel, which has one key, one " +
				"algorithm and one replay window; give both the same block, or one of them another SPI, on every router of that link"
	}
	if owner.Name == ic.Name {
		return "", ""
	}
	if ic.IPsec.ReplayWindow == ipsecReplayWindowOff {
		return "", ""
	}
	return "their replay-window is not 0",
		"interfaces with one SPI and protocol share one security association in the kernel, and its one replay window " +
			"drops the packets of the neighbor whose sequence number is lower; give one of them another SPI, on every " +
			"router of that link, or set replay-window 0 on both"
}

// refuseFamilyIPsec refuses an ipsec block under an address family other than IPv6 unicast.
// That family gives its block to the others on the interface (shareInterfaceIPsec), and a
// second block could name another SA. unicast is nil when the family is not configured.
//
// RFC 5838 Section 4: "When multiple OSPFv3 instances use the same interface, they all MUST use the same Security Association (SA), since the SA selectors do not provide selection based on data in OSPFv3 Header fields (e.g., the Instance ID)."
func refuseFamilyIPsec(extra *v6AFConfig, unicast *ospfConfig) error {
	for i := range extra.cfg.Interfaces {
		ic := &extra.cfg.Interfaces[i]
		if ic.IPsec == nil {
			continue
		}
		var problem, remove textbuf.Buffer
		problem.Str("OSPFv3 interface ").Str(ic.Name).Str(" has an ipsec block under address-family ").Str(extra.af.String())
		remove.Str("delete ospf address-family ").Str(extra.af.String()).Str(" interfaces interface ").Str(ic.Name).Str(" ipsec")
		if hasIPsecOn(unicast, ic.Name) {
			return opererr.New(problem.String(),
				"an interface has one ipsec block, under address-family ipv6, and every address family on the interface uses "+
					"that one (RFC 5838 Section 4)",
				remove.String())
		}
		var why, move textbuf.Buffer
		why.Str("an interface has one ipsec block, under address-family ipv6, and every address family on the interface uses " +
			"that one (RFC 5838 Section 4); write it there, also when ipv6 itself does not run on the interface, and then remove " +
			"this one with `").Str(remove.String()).Str("`")
		move.Str("edit ospf address-family ipv6 interfaces interface ").Str(ic.Name).Str(" ipsec")
		return opererr.New(problem.String(), why.String(), move.String())
	}
	return nil
}

// hasIPsecOn reports whether the family has an ipsec block on the interface. A family that
// is not configured has none.
func hasIPsecOn(family *ospfConfig, name string) bool {
	if family == nil {
		return false
	}
	return slices.ContainsFunc(family.Interfaces, func(ic interfaceConfig) bool {
		return ic.Name == name && ic.IPsec != nil
	})
}

// shareInterfaceIPsec gives every other OSPFv3 address family the ipsec block that the
// IPv6-unicast family, the first and the only one that takes the block, has on the same
// interface. Each family has its own socket there, and an unprotected packet MUST reach
// none of them. The block holds for the interface, so a family that is disabled or passive
// there still gives it to the others.
//
// RFC 5838 Section 4: "When multiple OSPFv3 instances use the same interface, they all MUST use the same Security Association (SA), since the SA selectors do not provide selection based on data in OSPFv3 Header fields (e.g., the Instance ID)."
func shareInterfaceIPsec(families []v6AFConfig) []v6AFConfig {
	if len(families) < 2 {
		return families
	}
	blocks := make(map[string]*ipsecInterfaceConfig)
	first := families[0].cfg.Interfaces
	for i := range first {
		if first[i].IPsec != nil {
			blocks[first[i].Name] = first[i].IPsec
		}
	}
	if len(blocks) == 0 {
		return families
	}
	for i := 1; i < len(families); i++ {
		interfaces := slices.Clone(families[i].cfg.Interfaces)
		for j := range interfaces {
			interfaces[j].IPsec = blocks[interfaces[j].Name]
		}
		families[i].cfg.Interfaces = interfaces
	}
	return families
}

// ipsecEqual reports whether two IPsec blocks are identical, so a reload reopens the
// interface of a changed SPI/algorithm/key and leaves an unchanged one alone
// (spec-ospf-ext-16 AC-11).
func ipsecEqual(a, b *ipsecInterfaceConfig) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if a == nil {
		return true
	}
	return *a == *b
}
