package fixture

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeFirst  = "doctor-probe-first"
	codeSecond = "doctor-probe-second"
)

var firstCodes = []diagnostic.CodeMeta{{Code: codeFirst}}
var unrelatedCopy = []string{"doctor-probe-first", "doctor-probe-second"}

func init() {
	diagnostic.RegisterCodes(append(firstCodes, diagnostic.CodeMeta{Code: codeSecond}))
}
