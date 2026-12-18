package fixture

var checks = []diagnostic.DoctorCheck{{
	Name:  "probe",
	Codes: []string{"doctor-probe-first", "doctor-probe-second"},
	Check: func() []string {
		return []string{"doctor-probe-first", "doctor-probe-second"}
	},
}}

func init() {
	diagnostic.RegisterDoctorChecks(checks)
}
