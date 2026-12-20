// Design: docs/architecture/container/runtime.md -- the container init role
// Related: shell_join_linux.go -- prepares a second process before libcontainer.Init

package container

import (
	"fmt"
	"os"

	"github.com/opencontainers/runc/libcontainer"

	"github.com/ze-software/ze/internal/core/opererr"
)

// runLibraryInit runs the upstream runtime's init sequence in this process.
// For a second process entering a running container (_LIBCONTAINER_INITTYPE=setns),
// it first makes the process non-dumpable and joins the mount namespace passed
// by the patched parent; any failure returns so runInitRole exits 255.
// It never returns on success: the library replaces the process with the
// container's entrypoint or shell program, and on failure it reports the error
// to its parent over the inherited sync socket and exits with status 255.
//
// It MUST be called only in a process the patched library started as a
// container's init, which is the process that carries the library's
// environment key, and before anything else of ze starts: the library reads
// its descriptors from the environment, locks the thread and then clears the
// environment.
func runLibraryInit() {
	if os.Getenv(libraryInitTypeKey) == libraryInitTypeSetns {
		if err := prepareSecondProcessInit(); err != nil {
			opErr := opererr.Wrap(
				err,
				"cannot prepare the container second-process init role",
				"entering a running container failed before libcontainer.Init could run",
				exampleShowDoctor,
			)
			fmt.Fprintln(os.Stderr, opErr.Error())
			return
		}
	}
	libcontainer.Init()
}
