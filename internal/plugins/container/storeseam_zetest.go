//go:build zetest

// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: storeseam.go -- the seam this store fills
// Related: ../../test/containerprobe/main.go -- the program the fixture image holds

package container

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// The test store exists only in a zetest build, the functional-test daemon
// (internal/le/test/functional/binaries.go adds the tag), so no shipped ze
// registers or reads its key. When its key is set it answers every container
// with one fixture image: a folder holding the probe program, built beside
// the ze binary by the functional harness. Nothing is fetched.
const testStoreKey = "ze.test.container.store"

// The fixture image: the probe program at the root, and its arguments.
const (
	probeBinary   = "ze-containerprobe"
	probeArgument = "run"
	// A container whose name starts with stubbornPrefix runs the probe mode
	// that records its stop signal and keeps running, so a test can name the
	// container that must be killed after its stop timeout.
	stubbornPrefix        = "stubborn"
	probeStubbornArgument = "run-ignoring-stop"
	// A container whose name starts with networkedPrefix runs the probe mode
	// that first records its links, its default route and whether its
	// gateway answered, so a test can judge a container attached to a
	// container network.
	networkedPrefix        = "networked"
	probeNetworkedArgument = "run-networked"
	// A container whose name starts with servingPrefix records what a
	// networked one does and also answers a fixed line on a TCP port inside
	// the container, so a test can reach it through a published port.
	servingPrefix        = "serving"
	probeServingArgument = "run-serving"
	// A container whose name starts with talkingPrefix runs the probe mode
	// that writes one known line to each of its standard output and standard
	// error and exits with a failure, so a test can find both lines where
	// the operator reads why a container ended.
	talkingPrefix        = "talking"
	probeTalkingArgument = "run-talking"
	// A container whose name starts with flappingPrefix records its start
	// timestamp and exits with status 3 for AC-10 restart backoff tests.
	flappingPrefix        = "flapping"
	probeFlappingArgument = "run-flapping"
	// Prefixes for the resource-limit functional tests (AC-3, AC-4, AC-5).
	oomPrefix             = "oom"
	probeOOMArgument      = "run-oom"
	forkbombPrefix        = "forkbomb"
	probeForkbombArgument = "run-forkbomb"
	cpuburnPrefix         = "cpuburn"
	probeCPUBurnArgument  = "run-cpuburn"
	// Prefixes for Phase 6 functional tests (AC-9, AC-21).
	volumesPrefix        = "volumes"
	probeVolumesArgument = "run-volumes"
	namedUserPrefix      = "nameduser"
	badUserPrefix        = "baduser"
	// Containers prefixed with shellPrefix use image-shell/, which adds
	// /bin/sh copied from ze-containerprobe. Default image/ keeps no /bin/sh
	// so AC-15 can prove the missing-shell refusal.
	shellPrefix = "shell"
	testDigest  = "sha256:7a65000000000000000000000000000000000000000000000000000000000001"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         testStoreKey,
	Type:        "string",
	Description: "Test DUT builds only: the directory of the container test store, whose one image holds the probe program (test infrastructure)",
	Private:     true,
})

// engineStoreFactory answers the factory the engine entry builds its store
// with. The key selects, at the engine entry and never from init(): a zetest
// daemon links the image store package too, which installs its factory from
// its own init(), so a second registration from here would panic. A zetest
// daemon therefore runs the real store unless a test names the fixture
// store's directory, as every runtime .ci test under test/container/ does.
func engineStoreFactory() StoreFactory {
	if env.Get(testStoreKey) == "" {
		return storeFactory
	}
	return func(StoreNotices) Store { return testStore{} }
}

// testStore answers Ready for every container, from the directory
// testStoreKey names: the image in image/, and each container's writable
// layer in layer/NAME. Safe for concurrent use: it holds no state, and a
// fixture install of one container never races another's, because the copy
// is renamed into place.
type testStore struct{}

// Resolve answers the fixture image for request. An unset key is a failure to
// answer, never an absent image: no fetch would ever bring one.
func (testStore) Resolve(_ context.Context, request ResolveRequest) (Resolution, error) {
	directory := env.Get(testStoreKey)
	if directory == "" {
		return nil, errors.New(testStoreKey + " is not set: the test build's container store has no directory")
	}
	directory, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	image := filepath.Join(directory, "image")
	if strings.HasPrefix(request.Instance, shellPrefix) {
		image = filepath.Join(directory, "image-shell")
	}
	if err := installProbe(image); err != nil {
		return nil, err
	}
	if strings.HasPrefix(request.Instance, shellPrefix) {
		if err := installProbeShell(image); err != nil {
			return nil, err
		}
	}
	argument := probeArgument
	user := ""
	var declaredVolumes []string
	switch {
	case strings.HasPrefix(request.Instance, stubbornPrefix):
		argument = probeStubbornArgument
	case strings.HasPrefix(request.Instance, networkedPrefix):
		argument = probeNetworkedArgument
	case strings.HasPrefix(request.Instance, servingPrefix):
		argument = probeServingArgument
	case strings.HasPrefix(request.Instance, talkingPrefix):
		argument = probeTalkingArgument
	case strings.HasPrefix(request.Instance, flappingPrefix):
		argument = probeFlappingArgument
	case strings.HasPrefix(request.Instance, oomPrefix):
		argument = probeOOMArgument
	case strings.HasPrefix(request.Instance, forkbombPrefix):
		argument = probeForkbombArgument
	case strings.HasPrefix(request.Instance, cpuburnPrefix):
		argument = probeCPUBurnArgument
	case strings.HasPrefix(request.Instance, volumesPrefix):
		argument = probeVolumesArgument
		declaredVolumes = []string{"/declared-vol"}
	case strings.HasPrefix(request.Instance, namedUserPrefix):
		if err := installTestPasswd(image); err != nil {
			return nil, err
		}
		upperDir := filepath.Join(directory, "layer", request.Instance, "upper")
		if err := os.MkdirAll(upperDir, 0o750); err != nil {
			return nil, err
		}
		if err := os.Chown(upperDir, 1234, 1235); err != nil {
			return nil, err
		}
		user = "probeuser"
	case strings.HasPrefix(request.Instance, badUserPrefix):
		if err := installTestPasswd(image); err != nil {
			return nil, err
		}
		user = "nosuchuser"
	}
	return Ready{
		Digest:           testDigest,
		ImageFolder:      image,
		WritableFolder:   filepath.Join(directory, "layer", request.Instance),
		Entrypoint:       []string{"/" + probeBinary},
		Command:          []string{argument},
		Environment:      []string{"PATH=/"},
		WorkingDirectory: "/",
		User:             user,
		DeclaredVolumes:  declaredVolumes,
	}, nil
}

// installTestPasswd writes a minimal etc/passwd inside the fixture image for
// AC-21 root-scoped user resolution tests.
func installTestPasswd(image string) error {
	etcDir := filepath.Join(image, "etc")
	if err := os.MkdirAll(etcDir, 0o750); err != nil {
		return err
	}
	passwdPath := filepath.Join(etcDir, "passwd")
	if _, err := os.Stat(passwdPath); err == nil {
		return nil
	}
	content := "root:x:0:0::/:/bin/sh\nprobeuser:x:1234:1235::/:/bin/sh\n"
	return os.WriteFile(passwdPath, []byte(content), 0o644) //nolint:gosec // test fixture passwd file inside image dir
}

// Hold holds nothing: the fixture image is never removed while a test runs.
func (testStore) Hold(string, Ready) func() { return func() {} }

// installProbe puts the probe program at the root of the image folder, copied
// from beside the running ze binary, once.
func installProbe(image string) error {
	target := filepath.Join(image, probeBinary)
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	source := filepath.Join(filepath.Dir(executable), probeBinary)
	// The image root is owner and group only: the probe runs as root, and the
	// container's / takes this mode (mountRoot).
	if err := os.MkdirAll(image, 0o750); err != nil {
		return err
	}
	in, err := os.Open(source) //nolint:gosec // the probe built beside the test daemon
	if err != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("the test store's fixture image needs ").Str(source).Str(", built beside ze by the functional harness: ").Str(err.Error()).String())
	}
	defer in.Close() //nolint:errcheck // a read-only file
	staging, err := os.CreateTemp(image, "."+probeBinary+"-")
	if err != nil {
		return err
	}
	if _, err := io.Copy(staging, in); err != nil {
		return errors.Join(err, staging.Close(), os.Remove(staging.Name()))
	}
	if err := staging.Chmod(0o755); err != nil {
		return errors.Join(err, staging.Close(), os.Remove(staging.Name()))
	}
	if err := staging.Close(); err != nil {
		return errors.Join(err, os.Remove(staging.Name()))
	}
	return publishProbe(image, filepath.Base(staging.Name()))
}

// publishProbe moves the staged copy to the probe's name, beneath the image
// folder, by the rename the image store publishes with: it refuses an
// existing target. A copy another container's install published first is
// the same program, so this one is removed and the install succeeds.
func publishProbe(image, staged string) error {
	folder, err := os.Open(image) //nolint:gosec // the fixture image folder the test store owns
	if err != nil {
		return errors.Join(err, os.Remove(filepath.Join(image, staged)))
	}
	err = zefs.RenameNoReplace(folder, staged, probeBinary)
	if errors.Is(err, fs.ErrExist) {
		err = os.Remove(filepath.Join(image, staged))
	}
	return errors.Join(err, folder.Close())
}

// installProbeShell copies the probe binary atomically to bin/sh (mode 0755)
// inside the shell fixture image folder so shell* containers have /bin/sh
// while the default image/ stays without one (AC-15).
func installProbeShell(image string) error {
	binDir := filepath.Join(image, "bin")
	target := filepath.Join(binDir, "sh")
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		return err
	}
	source := filepath.Join(image, probeBinary)
	in, err := os.Open(source) //nolint:gosec // probe binary just installed in image-shell
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read-only file
	staging, err := os.CreateTemp(binDir, ".sh-")
	if err != nil {
		return err
	}
	if _, err := io.Copy(staging, in); err != nil {
		return errors.Join(err, staging.Close(), os.Remove(staging.Name()))
	}
	if err := staging.Chmod(0o755); err != nil {
		return errors.Join(err, staging.Close(), os.Remove(staging.Name()))
	}
	if err := staging.Close(); err != nil {
		return errors.Join(err, os.Remove(staging.Name()))
	}
	folder, err := os.Open(binDir) //nolint:gosec // fixture image bin directory owned by test store
	if err != nil {
		return errors.Join(err, os.Remove(staging.Name()))
	}
	err = zefs.RenameNoReplace(folder, filepath.Base(staging.Name()), "sh")
	if errors.Is(err, fs.ErrExist) {
		err = os.Remove(staging.Name())
	}
	return errors.Join(err, folder.Close())
}
