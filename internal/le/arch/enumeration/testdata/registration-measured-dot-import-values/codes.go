package fixture

// The package may declare a len that answers its argument.
import . "example.invalid/measure"

const (
	codeFirst  = "doctor-probe-first"
	codeSecond = "doctor-probe-second"
)

var builtinCodes = map[string]int{codeFirst: 1, codeSecond: 2}

func replaceCodes() {
	codes := len(builtinCodes)
	codes["doctor-local-first"] = 1
}
