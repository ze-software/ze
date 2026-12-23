// Design: docs/features/ai-first.md — system readiness checks for agent tooling
// Related: doctor.go — readiness check runner and output contract

// External-service reachability: this component owns no such check.
// Each one registers through the doctor check registry from its owning package:
// l2tp.auth.radius, the BGP RPKI caches (bgp/plugins/rpki/doctor.go), the BMP
// collectors (bgp/plugins/bmp/doctor.go), the NTP servers and the system clock
// skew (plugins/ntp/doctor.go, plugins/ntp/doctor_clock_skew.go), the TACACS+
// servers (tacacs/doctor.go), the DNS resolvers and the update-check URL
// (config/system/doctor.go) and the archive destinations
// (config/archive/doctor.go).
//
// The probes they share live in internal/core/diagnostic, beside the registry
// (diagnostic.DoctorProbeTimeout, diagnostic.DoctorTCPReachable,
// diagnostic.DoctorHTTPReachable).

package doctor
