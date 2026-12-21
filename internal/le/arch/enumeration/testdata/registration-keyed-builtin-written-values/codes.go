// Tables a builtin writes to before an element is read into the registrar.
package fixture

import "example.test/diagnostic"

var removedCodes = map[string]diagnostic.CodeMeta{
	"first":  {Code: "doctor-probe-first"},
	"second": {Code: "doctor-probe-second"},
}
var clearedCodes = map[string]diagnostic.CodeMeta{
	"first":  {Code: "doctor-probe-first"},
	"second": {Code: "doctor-probe-second"},
}
var overwrittenCodes = []diagnostic.CodeMeta{
	{Code: "doctor-probe-first"},
	{Code: "doctor-probe-second"},
}

func init() {
	delete(removedCodes, "first")
	clear(clearedCodes)
	copy(overwrittenCodes[1:], []diagnostic.CodeMeta{{Code: "doctor-local-second"}})
	diagnostic.Register(removedCodes["second"])
	diagnostic.Register(clearedCodes["second"])
	diagnostic.Register(overwrittenCodes[0])
}
