package fixture

var probeCodes = []string{"doctor-probe-first", "doctor-probe-second"}

func init() {
	reg := registry.Registration{Name: "probe", Codes: probeCodes}
	reg.Codes[0] = "doctor-local-first"
	registry.Register(reg)
}
