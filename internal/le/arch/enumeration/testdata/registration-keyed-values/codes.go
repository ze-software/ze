// Entries of a package map read by key into the registrar, as
// internal/plugins/firewall/nft registers the option of each table family.
package fixture

var codeTable = map[string]diagnostic.CodeMeta{
	"first":  {Code: "doctor-probe-first"},
	"second": {Code: "doctor-probe-second"},
}
var unrelatedCopy = []string{"doctor-probe-first", "doctor-probe-second"}

func init() {
	for _, key := range []string{"first", "second"} {
		diagnostic.Register(codeTable[key])
	}
}
