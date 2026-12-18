// A list named once for two readers, as internal/component/bgp/plugins/rr names
// its dependencies. The later write replaces another field of the registration.
package fixture

var probeCodes = []string{"doctor-probe-first", "doctor-probe-second"}
var unrelatedCopy = []string{"doctor-probe-first", "doctor-probe-second"}

func init() {
	reg := registry.Registration{Name: "probe", Codes: probeCodes}
	reg.CLIHandler = func() int { return 0 }
	registry.Register(reg)
}
