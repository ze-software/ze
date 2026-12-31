// Design: docs/architecture/config/environment.md -- startup logging subsystem catalog registrations
// Related: slogutil.go -- RegisterSubsystem, RegisteredSubsystems

package slogutil

func init() {
	// Register daemon-host and core bootstrap subsystem names whose owners live
	// in cmd/ze or cmd/ze/hub (above internal/ library packages) so catalog
	// validation, completion, and `show log levels` know them before main() runs.
	// Every internal package and compiled-in plugin also registers its own
	// subsystems in its own init() / LazyLoggerWithDesc / registry.Register.
	RegisterSubsystem("aaa", "Authentication, authorization, and accounting service")
	RegisterSubsystem("api", "Daemon REST and gRPC API management")
	RegisterSubsystem("archive", "Scheduled configuration archive delivery")
	RegisterSubsystem("audit", "Operational and administrative audit log")
	RegisterSubsystem("bng", "Subscriber BNG (L2TP/PPPoE) service availability")
	RegisterSubsystem("cli", "Interactive CLI and attached console")
	RegisterSubsystem("cli.attach", "Attached CLI client transport")
	RegisterSubsystem("cli.schema_cache", "Local cache of a daemon's CLI schema")
	RegisterSubsystem("cli.session", "Interactive SSH and CLI session lifecycle")
	RegisterSubsystem("cli.tree", "Interactive CLI command tree builder")
	RegisterSubsystem("coldplug", "Linux boot-time device coldplugging")
	RegisterSubsystem("config", "Configuration loading, validation, and overrides")
	RegisterSubsystem("conntrack", "Netfilter connection tracking configuration")
	RegisterSubsystem("console", "Serial console device configuration")
	RegisterSubsystem("daemon", "Daemon lifecycle and startup management")
	RegisterSubsystem("daemon.managed", "Managed-mode fleet client connection")
	RegisterSubsystem("daemon.managed.server", "Managed-mode fleet hub server")
	RegisterSubsystem("daemon.reload", "Live configuration reload and listener migration")
	RegisterSubsystem("daemon.services", "Daemon service registry startup and shutdown")
	RegisterSubsystem("daemon.startup", "Daemon startup schema evolution and infrastructure setup")
	RegisterSubsystem("exabgp.bridge", "ExaBGP script compatibility bridge")
	RegisterSubsystem("gnmi", "gNMI telemetry and configuration service")
	RegisterSubsystem("gnmi.server", "gNMI server transport lifecycle")
	RegisterSubsystem("gokrazy", "Appliance gokrazy runtime integration")
	RegisterSubsystem("host", "Host system tuning and monitoring")
	RegisterSubsystem("host.cmd", "Host storage and platform command operations")
	RegisterSubsystem("ike", "IKEv2/IPsec engine lifecycle")
	RegisterSubsystem("ike.dataplane", "IKEv2/IPsec Linux XFRM dataplane")
	RegisterSubsystem("lg.server", "Looking Glass HTTP server")
	RegisterSubsystem("mcp", "Model Context Protocol management service")
	RegisterSubsystem("plugin", "Plugin process lifecycle and event delivery")
	RegisterSubsystem("plugin.coordinator", "Plugin startup stage coordination")
	RegisterSubsystem("plugin.ipc", "Plugin Unix-socket IPC transport")
	RegisterSubsystem("plugin.manager", "Multi-plugin lifecycle coordination and respawn")
	RegisterSubsystem("plugin.relay", "Forked plugin stderr relay to daemon log")
	RegisterSubsystem("plugin.server", "Plugin RPC server and five-stage handshake")
	RegisterSubsystem("radius", "RADIUS client authentication and accounting")
	RegisterSubsystem("ssh", "SSH server listener and session management")
	RegisterSubsystem("startup", "Early ze CLI bootstrap and auto-init")
	RegisterSubsystem("storage", "Configuration store and artifact persistence")
	RegisterSubsystem("system", "Host kernel identity and hostname reconciliation")
	RegisterSubsystem("tacacs", "TACACS+ authentication and accounting client")
	RegisterSubsystem("web", "Web UI management service")
	RegisterSubsystem("web.auth", "Web UI authentication and session cookies")
	RegisterSubsystem("web.fleet", "Fleet interface")
	RegisterSubsystem("web.server", "Web UI HTTP/TLS server and certificates")
}
