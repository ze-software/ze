// The map of registration-keyed-values, with one entry written before the read.
package fixture

var codeTable = map[string]diagnostic.CodeMeta{
	"first":  {Code: "doctor-probe-first"},
	"second": {Code: "doctor-probe-second"},
}
var unrelatedCopy = []string{"doctor-probe-first", "doctor-probe-second"}

func init() {
	codeTable["first"] = diagnostic.CodeMeta{Code: "doctor-local-first"}
	for _, key := range []string{"first", "second"} {
		diagnostic.Register(codeTable[key])
	}
}
