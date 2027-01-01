// Design: docs/architecture/testing/interop.md -- the Docker host kernel check
// Related: daemonbuild.go -- the daemon this check probes with
// Related: l2tp.go -- the L2TP proof that calls it
// Related: vppiface.go -- prepareDaemon, which vpp-iface and the SRv6 proof call
// Related: vppevidence.go -- the VPP evidence proof that calls it
//
// daemonkernel.go is the one step every proof that cross-compiles its own
// daemon takes between the build and its first container: the Docker daemon's
// kernel must carry the capabilities required by that proof (scoped per
// plan/records/ruling-interop-scoped-kernel-capabilities.md; proofs declaring
// KernelCapabilitiesNone skip the probe). The interop suites take the same
// check through Suite.Run; these proofs do not run a Suite, so they call it
// here, once.

package testdeployment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// daemonKernelTimeout bounds the whole check: the release query and the probe
// container, whose own bound is the interoplab probe timeout.
const daemonKernelTimeout = 3 * time.Minute

// buildCheckedDaemon runs build, then refuses a Docker daemon whose kernel lacks
// any capability named in required, probing with the daemon that build writes
// for goarch (or skipping the probe when required is KernelCapabilitiesNone).
// The probe runs under ctx, the verb's signal root, so a Ctrl-C ends its
// docker client, which heads a process group of its own.
//
// NO_BUILD=1 skips build and reuses the daemon already at that path, as the
// interop suites do (interoplab.ReadEnvironment). A reuse with no daemon there
// is refused by name: probing with nothing would read as a broken kernel.
func buildCheckedDaemon(ctx context.Context, tree, goarch string, required interoplab.KernelCapabilities, build func() error) error {
	return buildCheckedDaemonAt(ctx, tree, daemonRel(goarch), required, build)
}

// buildCheckedDaemonAt is buildCheckedDaemon for a daemon that build writes to rel,
// a path below tree.
func buildCheckedDaemonAt(ctx context.Context, tree, rel string, required interoplab.KernelCapabilities, build func() error) error {
	daemon := filepath.Join(tree, rel)
	if interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).NoBuild {
		if _, err := os.Stat(daemon); err != nil {
			var tb textbuf.Buffer
			return errors.New(tb.Str("NO_BUILD=1 reuses the daemon at ").Str(rel).
				Str(", and there is none: ").Err(err).String())
		}
	} else if err := build(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, daemonKernelTimeout)
	defer cancel()

	return interoplab.DockerKernelFor(daemon, required)(ctx, interoplab.NewDocker())
}
