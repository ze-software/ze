// Design: docs/architecture/api/commands.md -- per-command declarations: the value kind of `show isis route | limit family`
// Related: show_views.go -- showRoute converts the value this kind accepted
// Related: register.go -- pipeDecls types the key with this kind, commandDecls makes it the default selector

package isis

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
)

// valueKindRouteFamily is the value kind of the `family` key of
// `show isis route | limit`: the address families IS-IS computes routes for,
// which are not BGP address families (`ipv6` is one here, never there).
const valueKindRouteFamily = "isis-route-family"

// routeFamilyValueLenMax bounds a value the kind judges: the longest spelling
// it accepts is twelve bytes, so a longer word is refused before it is lowered.
const routeFamilyValueLenMax = 32

// routeFamilySpellings maps every spelling `show isis route | limit family`
// accepts, lowered, to the family its rows carry. It is the one declaration of
// the set: the kind's check and enumeration read it, and showRoute converts
// the accepted value through it.
var routeFamilySpellings = map[string]string{
	familyIPv4:             familyIPv4,
	routeFamilyIPv4Unicast: familyIPv4,
	routeFamilyIPv4Hyphen:  familyIPv4,
	familyIPv6:             familyIPv6,
	routeFamilyIPv6Unicast: familyIPv6,
	routeFamilyIPv6Hyphen:  familyIPv6,
}

// registerRouteFamilyKind registers the isis-route-family value kind, so the
// dispatcher judges `| limit family` (and the one word typed after
// `show isis route`, its default selector) before the command runs.
func registerRouteFamilyKind() {
	command.RegisterValueKind(command.ValueKind{
		Name:      valueKindRouteFamily,
		Check:     checkRouteFamily,
		Noun:      "IS-IS route family",
		Plural:    "IS-IS route families",
		Example:   familyIPv6,
		Enumerate: routeFamilyNames,
	})
}

// checkRouteFamily accepts a spelling routeFamilySpellings holds, without
// regard to case or surrounding space, and answers it lowered. Safe for
// concurrent use: it only reads the table.
func checkRouteFamily(value string) (string, command.ValueVerdict, string) {
	if len(value) > routeFamilyValueLenMax {
		return "", command.ValueMalformed, ""
	}
	lowered := strings.ToLower(strings.TrimSpace(value))
	if lowered == "" {
		return "", command.ValueMalformed, ""
	}
	if _, known := routeFamilySpellings[lowered]; !known {
		return "", command.ValueUnknown, ""
	}
	return lowered, command.ValueAccepted, ""
}

// routeFamilyNames answers every spelling the kind accepts, sorted.
func routeFamilyNames() []string {
	names := make([]string, 0, len(routeFamilySpellings))
	for name := range routeFamilySpellings {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
