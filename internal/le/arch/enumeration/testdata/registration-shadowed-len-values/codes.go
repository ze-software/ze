package fixture

const (
	codeFirst  = "doctor-probe-first"
	codeSecond = "doctor-probe-second"
)

var builtinCodes = map[string]int{codeFirst: 1, codeSecond: 2}

func len(table map[string]int) map[string]int { return table }

func rewrite() {
	codes := len(builtinCodes)
	codes["other"] = 3
}
