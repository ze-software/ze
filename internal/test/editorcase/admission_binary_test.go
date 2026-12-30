// Design: docs/architecture/testing/runner-architecture.md -- native editor proof artifacts.

package editorcase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
)

// nativeBuildMargin is what the build leaves of the test binary's own time, so
// a build that never ends fails with its output instead of the whole binary
// being killed with none.
const nativeBuildMargin = 30 * time.Second

// nativeBuild holds the one build of le this test process makes.
var nativeBuild struct {
	once sync.Once
	path string
	err  error
}

// nativeLe answers the path of the le artifact every native proof here runs:
// the one -editor-child names, or a build of this checkout. The test process
// builds once however many proofs ask, and the build returns before the caller
// starts the wait it bounds, so a cold compile spends no proof's time. Safe for
// concurrent use.
func nativeLe(t *testing.T) string {
	t.Helper()
	if *nativeExecutable != "" {
		return *nativeExecutable
	}
	nativeBuild.once.Do(func() { nativeBuild.path, nativeBuild.err = buildNativeLe(t) })
	if nativeBuild.err != nil {
		t.Fatal(nativeBuild.err)
	}
	return nativeBuild.path
}

// buildNativeLe builds le from this checkout under a name of this process's
// own. Its only bound is the test binary's deadline: how long a cold compile
// takes is a fact of the machine, not of the editor these tests judge.
func buildNativeLe(t *testing.T) (string, error) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		return "", err
	}
	ctx := t.Context()
	if deadline, bounded := t.Deadline(); bounded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline.Add(-nativeBuildMargin))
		defer cancel()
	}
	name := "editor-native-proof-" + strconv.Itoa(os.Getpid())
	cmd := exec.CommandContext(ctx, filepath.Join(root, "le"), "--name", name, "help", "test", "editor")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	plugin.KillGroupOnCancel(cmd)
	if err := plugin.StartChild(cmd); err != nil {
		return "", fmt.Errorf("start the build of le for the native editor proofs: %w", err)
	}
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("build le for the native editor proofs: %w\n%s",
			errors.Join(err, context.Cause(ctx)), output.Bytes())
	}
	return filepath.Join(root, "bin", "le-"+name, "le"), nil
}
