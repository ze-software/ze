// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: register_value_kind.go — where these kinds are registered
// Related: value_kind.go — the registry they register into

package command

import (
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

// The names of the generic value kinds, the ones a compiled-in owner writes in
// PipeFilter.KeyKinds and an external plugin in key-values.
const (
	// ValueKindName is one word naming something its owner holds; the owner
	// refuses a name it does not hold, listing the names it holds.
	ValueKindName = "name"
	// ValueKindUnsignedID is a decimal integer from 0 to 4294967295.
	ValueKindUnsignedID = "unsigned-id"
	// ValueKindIPAddress is an IPv4 or IPv6 address, a zone allowed.
	ValueKindIPAddress = "ip-address"
	// ValueKindIPAddressNoZone is an IPv4 or IPv6 address with no zone.
	ValueKindIPAddressNoZone = "ip-address-no-zone"
	// ValueKindPrefixOrAddress is an IP prefix or an IP address.
	ValueKindPrefixOrAddress = "prefix-or-address"
	// ValueKindBoolean is true or false.
	ValueKindBoolean = "boolean"
)

// The two spellings YANG gives a boolean: the values the boolean kind accepts,
// and the text this package writes for a boolean (a flag leaf typed, a `where`
// comparison's answer).
const (
	booleanTrue  = "true"
	booleanFalse = "false"
)

// nameLenMax bounds a value of the name kind.
const nameLenMax = 255

// checkName accepts one word of at most nameLenMax bytes with no space and no
// control character, as typed.
func checkName(value string) (string, ValueVerdict) {
	if value == "" {
		return "", ValueMalformed
	}
	if len(value) > nameLenMax {
		return "", ValueMalformed
	}
	for _, r := range value {
		if unicode.IsSpace(r) {
			return "", ValueMalformed
		}
		if unicode.IsControl(r) {
			return "", ValueMalformed
		}
	}
	return value, ValueAccepted
}

// checkUnsignedID accepts a decimal integer from 0 to 4294967295 and answers it
// without leading zeros. The digit loop refuses a sign and a space, which
// ParseUint would refuse too; ParseUint then bounds it to 32 bits.
func checkUnsignedID(value string) (string, ValueVerdict) {
	if value == "" {
		return "", ValueMalformed
	}
	for i := range len(value) {
		if value[i] < '0' {
			return "", ValueMalformed
		}
		if value[i] > '9' {
			return "", ValueMalformed
		}
	}
	if _, err := strconv.ParseUint(value, 10, 32); err != nil {
		return "", ValueMalformed
	}
	canonical := strings.TrimLeft(value, "0")
	if canonical == "" {
		return "0", ValueAccepted
	}
	return canonical, ValueAccepted
}

// checkIPAddress accepts what netip.ParseAddr accepts, answered as it prints.
func checkIPAddress(value string) (string, ValueVerdict) {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return "", ValueMalformed
	}
	return addr.String(), ValueAccepted
}

// checkIPAddressNoZone accepts an address netip.ParseAddr accepts that carries
// no zone.
func checkIPAddressNoZone(value string) (string, ValueVerdict) {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return "", ValueMalformed
	}
	if addr.Zone() != "" {
		return "", ValueMalformed
	}
	return addr.String(), ValueAccepted
}

// checkPrefixOrAddress accepts what netip.ParsePrefix accepts, then what
// netip.ParseAddr accepts, each answered as it prints.
func checkPrefixOrAddress(value string) (string, ValueVerdict) {
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.String(), ValueAccepted
	}
	if addr, err := netip.ParseAddr(value); err == nil {
		return addr.String(), ValueAccepted
	}
	return "", ValueMalformed
}

// checkBoolean accepts true and false, the spellings YANG gives a boolean.
func checkBoolean(value string) (string, ValueVerdict) {
	switch value {
	case booleanTrue, booleanFalse:
		return value, ValueAccepted
	}
	return "", ValueUnknown
}
