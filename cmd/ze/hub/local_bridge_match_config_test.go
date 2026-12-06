// Design: docs/architecture/api/commands.md -- the local and daemon routes of a local-data command answer alike.
// Related: local_bridge_match_test.go -- TestLocalCommandDaemonMatchesLocal, which writes this configuration.
// Related: local_bridge_match_config_bgp_test.go -- the configuration a ze_bgp build writes.
//
//go:build !ze_bgp

package hub

// matchConfig is a valid configuration, written under every word a file
// command reads as its file, so both routes read a real file and the answers
// compare rather than two refusals of a missing one.
//
// The test's contract is a configuration valid in the build under test. A
// build without ze_bgp has no bgp schema, so this one names only system, a
// root the always-on composition root links (plugin/all imports
// internal/component/config/system/yang untagged).
const matchConfig = `
system {
    host match;
}
`
