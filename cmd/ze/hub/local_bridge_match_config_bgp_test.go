// Design: docs/architecture/api/commands.md -- the local and daemon routes of a local-data command answer alike.
// Related: local_bridge_match_test.go -- TestLocalCommandDaemonMatchesLocal, which writes this configuration.
// Related: local_bridge_match_config_test.go -- the configuration a build without ze_bgp writes.
//
//go:build ze_bgp

package hub

// The test's contract is a configuration valid in the build under test. Its
// bgp root is ze_bgp's schema, so this file carries it only where ze_bgp links
// that schema; an untagged build refuses the root as an unknown path element.

// matchConfig is a valid configuration, written under every word a file
// command reads as its file, so both routes read a real file and the answers
// compare rather than two refusals of a missing one.
const matchConfig = `
bgp {
    router-id 1.1.1.1;
    session {
        asn {
            local 65000;
        }
    }
    peer peer1 {
        connection {
            remote {
                ip 10.0.0.1;
            }
        }
        session {
            asn {
                remote 65001;
            }
        }
    }
}
`
