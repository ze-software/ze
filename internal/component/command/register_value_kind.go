// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: value_kind_generic.go — the checks of the kinds registered here
// Related: value_kind.go — the registry they register into

package command

import "github.com/ze-software/ze/internal/core/slogutil"

// The generic value kinds this package registers: kinds no one owner holds,
// judged by form alone. Each owner that needs a kind of its own (a registry's
// names, a protocol's notation) registers it from its own package.
func init() {
	slogutil.RegisterSubsystem("dns.resolv", "Router resolv.conf writer and reverse DNS lookups")
	slogutil.RegisterSubsystem("origin", "Autonomous system origin pipe decoration")
	RegisterValueKind(ValueKind{
		Name: ValueKindName, Check: checkName,
		Noun: "name", Plural: "names", Example: "name1",
		Form: "A name is one word of at most 255 bytes, with no space or control character",
	})
	RegisterValueKind(ValueKind{
		Name: ValueKindUnsignedID, Check: checkUnsignedID,
		Noun: "ID", Plural: "IDs", Example: "1",
		Form: "An ID is a decimal number from 0 to 4294967295",
	})
	RegisterValueKind(ValueKind{
		Name: ValueKindIPAddress, Check: checkIPAddress,
		Noun: "IP address", Plural: "IP addresses", Example: "192.0.2.1",
		Form: "An IP address is an IPv4 address such as 192.0.2.1 or an IPv6 address such as 2001:db8::1",
	})
	RegisterValueKind(ValueKind{
		Name: ValueKindIPAddressNoZone, Check: checkIPAddressNoZone,
		Noun: "IP address", Plural: "IP addresses", Example: "192.0.2.1",
		Form: "An IP address is an IPv4 address such as 192.0.2.1 or an IPv6 address such as 2001:db8::1, with no zone",
	})
	RegisterValueKind(ValueKind{
		Name: ValueKindPrefixOrAddress, Check: checkPrefixOrAddress,
		Noun: "IP prefix or address", Plural: "IP prefixes and addresses", Example: "192.0.2.0/24",
		Form: "A value is an IP prefix such as 192.0.2.0/24 or an IP address such as 192.0.2.1",
	})
	RegisterValueKind(ValueKind{
		Name: ValueKindBoolean, Check: checkBoolean,
		Noun: "boolean value", Plural: "boolean values", Example: booleanTrue,
		Enumerate: func() []string { return []string{booleanFalse, booleanTrue} },
	})
}
