// Shaped after internal/component/command/verbs.go, whose import carries no
// alias.
package fixture

import "slices"

const (
	codeFirst  = "doctor-probe-first"
	codeSecond = "doctor-probe-second"
)

var builtinCodes = map[string]int{codeFirst: 1, codeSecond: 2}
var unrelatedCopy = []string{"doctor-probe-first", "doctor-probe-second"}

func codeList() []string {
	codes := make([]string, 0, len(builtinCodes))
	for code := range builtinCodes {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}
