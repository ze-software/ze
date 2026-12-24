// Design: docs/architecture/testing/interop.md -- native general interoperability gate.
// Related: suites.go -- static carrier metadata for every interop lab.
package suites

import (
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/linuxle"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// BGPLabBinaries declares the binaries the BGP lab stages into its Docker build
// context, which is what test/interop/Dockerfile.ze copies in.
//
// Two personalities, and that is what separates this lab from the other four: the
// peer containers run `le test interop-bgp ...`, `le test peer ...` and
// `le mock rpki ...`, and scenario ze.conf files run the harness from inside the
// daemon container, so an image carrying the daemon alone answers those
// scenarios with "not found".
//
// The bases differ because the personalities do. ze_core selects the daemon
// dispatch table that registers the `start` root command and ze_distro selects
// the distribution plugin mode. The le build is linuxle's: it carries every
// harness command under `le test`, and its file is named le inside the image
// because cmd/ze selects its personality from that name. The feature gates are
// added to each by the producer, from feature-gates.txt, so neither binary can
// carry a smaller feature set than the shipped daemon. The le build declares
// linuxle.StartProbe, so the preflight starts it once before any image
// carries it: an le that cannot start fails there, not in every helper
// container's readiness wait.
//
// The third is the daemon again, with ze_le added: the build that compiles the
// test seams no shipped binary carries, such as the read-path panic injection
// (internal/component/bgp/reactor/session_panic_inject_le.go). Every scenario
// runs the shipped daemon, `ze`; only a scenario whose directory holds
// zeLeDaemonFile runs this one instead (scenarioPeers), so no other scenario's
// verdict comes from a binary that differs from what ships.
func BGPLabBinaries() []interoplab.LabBinary {
	return []interoplab.LabBinary{
		{Name: "ze", Base: repofeaturetags.DaemonBase, Output: "bin/interop/ze-linux"},
		{Name: linuxle.Name, Base: linuxle.Base, Output: "bin/interop/le-linux", StartProbe: linuxle.StartProbe()},
		{Name: "ze with ze_le", Base: repofeaturetags.DaemonBase + " " + repofeaturetags.LEBase,
			Output: "bin/interop/ze-le-linux"},
	}
}
