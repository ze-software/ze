// Design: docs/architecture/container/image-store.md -- the registry the fetch's functional tests reach
// Related: ../ociregistry/registry.go -- the in-process test registry it serves

package fixture

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

// The images the fixture serves, under the names the hub completes the short
// names hello, probe and redis to, so a test fetches each as an operator
// would.
const (
	// containerRegistryHelloRepository is the image of one text file, for a
	// test that needs a fetch and no container.
	containerRegistryHelloRepository = "library/hello"
	containerRegistryTag             = "latest"
	containerRegistryFile            = "hello"
	containerRegistryContent         = "hello from the container registry fixture\n"
	// containerRegistryRedisWord is the backward-compatible word of the
	// fixture's command line, written by a test that fetches the published
	// Redis image.
	containerRegistryRedisWord = "redis"
	// containerRegistrySeedPrefix selects a named seed layout under
	// cache/container-seed/<name>. Repeatable: seed:alpha seed:beta.
	containerRegistrySeedPrefix = "seed:"
	// containerRegistryV2Word is the optional word that publishes a second
	// revision of library/probe:latest with a distinct digest.
	containerRegistryV2Word = "v2"
	// containerRegistryPeerLogPrefix appends `<remote-ip> <path>\n` to the
	// named file for every HTTP request received by the registry fixture.
	containerRegistryPeerLogPrefix = "peer-log:"
	// containerRegistrySeedFix is how every refusal about the seed ends: the
	// reason the copy matters, and the command that writes it.
	containerRegistrySeedFix = ": the test fetches the published image from this registry, and the machine holds no usable copy of it. Run: " + ociregistry.SeedCommand
	// containerRegistryProbeRepository is the image whose entrypoint is the
	// container test probe, so a container of it runs and reports.
	containerRegistryProbeRepository = "library/probe"
	// containerRegistryProbeBinary is the probe program, found on the PATH
	// of the test step, where the harness puts it beside ze.
	containerRegistryProbeBinary = "ze-containerprobe"
	// containerRegistryReady is the line the test's ready= waits for.
	containerRegistryReady = "REGISTRY: listening on "
)

// containerRegistryLayerTime is the modification time of every layer entry,
// fixed so the same program always makes the same layer digest.
var containerRegistryLayerTime = time.Date(2026, time.November, 17, 0, 0, 0, 0, time.UTC)

func init() {
	Register("container/registry", containerRegistry)
}

// containerRegistry serves its images from the in-process test registry on
// 127.0.0.1:<port>, with the hub's anonymous bearer challenge, until the test
// ends it: library/hello:latest, whose one layer holds a text file,
// library/probe:latest, whose one layer holds the container test probe as its
// entrypoint, and any seeded images loaded from cache/container-seed/<name>
// (including library/redis:latest from the redis seed). The daemon reaches it as the mirror of every
// registry through ze.test.container.registry.port, over plain HTTP. The probe
// program is found on the step's PATH, and a fixture that cannot find it
// refuses to start rather than serve some of its images.
//
// The Redis image is served when the checkout holds its seed. A test that
// fetches it writes the word redis (or seed:<name> for any pin under
// cache/container-seed/<name>) after the port: the fixture then refuses to
// start without the seed, naming the command that writes it, so the test fails
// rather than fetch from a registry that does not hold the image. Passing v2
// adds ZE_PROBE_GEN=v2 to library/probe:latest so it has a distinct manifest
// digest while still running ze-containerprobe.
func containerRegistry(ctx context.Context, args []string) error {
	requiredSeeds, probeV2, peerLogPath, err := containerRegistryWords(args)
	if err != nil {
		return err
	}
	port, err := strconv.ParseUint(args[0], 10, 16)
	if err != nil {
		return fmt.Errorf("container/registry: port %q: %w", args[0], err)
	}
	if port == 0 {
		return errors.New("container/registry: port 0 names no port the daemon can be told")
	}
	var onRequest func(remoteIP, path string)
	if peerLogPath != "" {
		var logMu sync.Mutex
		onRequest = func(remoteIP, path string) {
			logMu.Lock()
			defer logMu.Unlock()
			f, openErr := os.OpenFile(peerLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // test fixture peer-log path
			if openErr != nil {
				return
			}
			var tb textbuf.Buffer
			tb.Str(remoteIP).Byte(' ').Str(path).Byte('\n')
			_, _ = f.Write(tb.Bytes())
			_ = f.Close()
		}
	}
	server, err := ociregistry.Start(ociregistry.Options{
		Auth:      ociregistry.AuthBearer,
		Listen:    net.JoinHostPort("127.0.0.1", args[0]),
		OnRequest: onRequest,
	})
	if err != nil {
		return fmt.Errorf("container/registry: %w", err)
	}
	defer server.Close()
	if err := containerRegistryImage(server); err != nil {
		return err
	}
	if err := containerRegistryProbeImage(server, probeV2); err != nil {
		return err
	}
	root := os.Getenv(envRepoRoot)
	if err := containerRegistryLoadSeeds(server, root, requiredSeeds); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(os.Stdout, containerRegistryReady+server.Host()); err != nil {
		return fmt.Errorf("container/registry: ready line: %w", err)
	}
	<-ctx.Done()
	return nil
}

// containerRegistryWords reads the fixture's command line:
// <port> [redis|v2|seed:<name>|peer-log:<path>]... and answers the deduplicated
// required seed names, whether library/probe:latest carries the v2 environment
// marker, and the optional peer-log file path.
func containerRegistryWords(args []string) (requiredSeeds []string, probeV2 bool, peerLogPath string, err error) {
	usage := errors.New("container/registry: usage: le test fixture container/registry <port> [" +
		containerRegistryRedisWord + "|" + containerRegistryV2Word + "|" +
		containerRegistrySeedPrefix + "<name>|" + containerRegistryPeerLogPrefix + "<path>] (repeatable)")
	if len(args) == 0 {
		return nil, false, "", usage
	}
	seen := make(map[string]struct{}, len(args)-1)
	addSeed := func(name string) {
		if _, dup := seen[name]; dup {
			return
		}
		seen[name] = struct{}{}
		requiredSeeds = append(requiredSeeds, name)
	}
	for _, word := range args[1:] {
		switch {
		case word == containerRegistryRedisWord:
			addSeed(containerRegistryRedisWord)
		case word == containerRegistryV2Word:
			probeV2 = true
		case strings.HasPrefix(word, containerRegistryPeerLogPrefix):
			peerLogPath = strings.TrimPrefix(word, containerRegistryPeerLogPrefix)
			if peerLogPath == "" {
				return nil, false, "", usage
			}
		case strings.HasPrefix(word, containerRegistrySeedPrefix):
			name := strings.TrimPrefix(word, containerRegistrySeedPrefix)
			if _, err := ociregistry.SeedLayoutDirFor(".", name); err != nil {
				return nil, false, "", fmt.Errorf("container/registry: invalid seed argument %q: %w", word, err)
			}
			addSeed(name)
		default:
			return nil, false, "", usage
		}
	}
	return requiredSeeds, probeV2, peerLogPath, nil
}

// containerRegistryLoadSeeds serves every explicitly required seed and, when
// redis was not explicitly requested, also serves cache/container-seed/redis if
// present (preserving backward compatibility with bare <port> and <port> v2).
func containerRegistryLoadSeeds(server *ociregistry.Registry, root string, requiredSeeds []string) error {
	if root == "" {
		return errors.New("container/registry: " + envRepoRoot + " is not set, so seeded images cannot be looked for: the functional runner sets it for every step")
	}
	redisExplicit := false
	for _, name := range requiredSeeds {
		if name == containerRegistryRedisWord {
			redisExplicit = true
		}
		if err := containerRegistrySeedImage(server, root, name, true); err != nil {
			return err
		}
	}
	if !redisExplicit {
		return containerRegistrySeedImage(server, root, containerRegistryRedisWord, false)
	}
	return nil
}

// containerRegistryImage stores library/hello:latest: one text file, and a
// command that names it.
func containerRegistryImage(server *ociregistry.Registry) error {
	file := containerRegistryLayerFile{name: containerRegistryFile, mode: 0o644, content: []byte(containerRegistryContent)}
	process := map[string]any{"Cmd": []string{"/" + containerRegistryFile}}
	return containerRegistryPut(server, containerRegistryHelloRepository, file, process)
}

// containerRegistrySeedImage serves the seeded image named name from the
// layout the seed action wrote behind the checkout's cache link, deriving the
// served repository from index.json's io.containerd.image.name annotation.
//
// With no seed the image is not served, and that is an error when required is
// true. A seed that is present and cannot be served is an error either way: a
// missing or malformed annotation, a layout that does not load, or one without
// the architecture the fixture runs on.
func containerRegistrySeedImage(server *ociregistry.Registry, root, name string, required bool) error {
	layout, err := ociregistry.SeedLayoutDirFor(root, name)
	if err != nil {
		return fmt.Errorf("container/registry: seed %q: %w%s", name, err, containerRegistrySeedFix)
	}
	_, err = os.Stat(filepath.Join(layout, ociregistry.LayoutIndexFile))
	if errors.Is(err, fs.ErrNotExist) {
		if required {
			return errors.New("container/registry: seed " + strconv.Quote(name) + " is not seeded at " + layout + containerRegistrySeedFix)
		}
		// Not required and not seeded: the fixture serves its other images.
		return nil
	}
	if err != nil {
		return fmt.Errorf("container/registry: seed %q: %w", name, err)
	}
	imageName, err := ociregistry.LayoutImageName(layout, containerRegistryTag)
	if err != nil {
		return fmt.Errorf("container/registry: seed %q has unreadable %s (%w)%s", name, ociregistry.LayoutIndexFile, err, containerRegistrySeedFix)
	}
	repository, err := repositoryFromImageName(imageName)
	if err != nil {
		return fmt.Errorf("container/registry: seed %q (%w)%s", name, err, containerRegistrySeedFix)
	}
	_, platforms, err := server.PutLayout(repository, containerRegistryTag, layout)
	if err != nil {
		return fmt.Errorf("container/registry: seed %q does not load (%w)%s", name, err, containerRegistrySeedFix)
	}
	held := slices.ContainsFunc(platforms, func(platform ociregistry.Platform) bool {
		return platform.Architecture == runtime.GOARCH
	})
	if !held {
		return errors.New("container/registry: seed " + strconv.Quote(name) + " at " + layout + " holds no " + runtime.GOARCH + " image" + containerRegistrySeedFix)
	}
	return nil
}

// repositoryFromImageName extracts the repository path from a full image
// reference such as "docker.io/library/redis:latest" or
// "registry.example.test:5000/team/app:latest".
func repositoryFromImageName(imageName string) (string, error) {
	registryHost, rest, found := strings.Cut(imageName, "/")
	if !found {
		return "", errors.New(ociregistry.AnnotationImageName + " " + strconv.Quote(imageName) + " names no registry and repository")
	}
	if registryHost == "" {
		return "", errors.New(ociregistry.AnnotationImageName + " " + strconv.Quote(imageName) + " names no registry host")
	}
	repository := rest
	if before, _, hasDigest := strings.Cut(repository, "@"); hasDigest {
		repository = before
	} else if before, _, hasTag := strings.Cut(repository, ":"); hasTag {
		repository = before
	}
	if repository == "" {
		return "", errors.New(ociregistry.AnnotationImageName + " " + strconv.Quote(imageName) + " names no repository")
	}
	return repository, nil
}

// containerRegistryProbeImage stores library/probe:latest: the probe program
// at /ze-containerprobe, executable, and the process configuration the
// container test store hands a container of its own fixture image, so a
// container of this image runs the probe's run mode and writes its report in
// its writable layer. The program is static (every build has CGO off), so the
// image needs nothing else.
func containerRegistryProbeImage(server *ociregistry.Registry, v2 bool) error {
	path, err := exec.LookPath(containerRegistryProbeBinary)
	if err != nil {
		return fmt.Errorf("container/registry: the probe image needs %s on the PATH, built beside ze by the functional harness: %w",
			containerRegistryProbeBinary, err)
	}
	program, err := os.ReadFile(path) //nolint:gosec // the probe the harness built
	if err != nil {
		return fmt.Errorf("container/registry: probe program: %w", err)
	}
	env := []string{"PATH=/"}
	if v2 {
		env = append(env, "ZE_PROBE_GEN=v2")
	}
	file := containerRegistryLayerFile{name: containerRegistryProbeBinary, mode: 0o755, content: program}
	process := map[string]any{
		"Entrypoint": []string{"/" + containerRegistryProbeBinary},
		"Cmd":        []string{"run"},
		"Env":        env,
		"WorkingDir": "/",
	}
	return containerRegistryPut(server, containerRegistryProbeRepository, file, process)
}

// containerRegistryLayerFile is the one file of an image's one layer.
type containerRegistryLayerFile struct {
	name    string
	mode    int64
	content []byte
}

// containerRegistryPut stores repository:latest: one uncompressed layer
// holding file at the root, owned by the user the fixture runs as, which is
// the daemon's, and a configuration for the architecture the fixture was
// built for, with process as its process configuration.
func containerRegistryPut(server *ociregistry.Registry, repository string, file containerRegistryLayerFile, process map[string]any) error {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	header := &tar.Header{
		Name:     file.name,
		Typeflag: tar.TypeReg,
		Mode:     file.mode,
		Size:     int64(len(file.content)),
		Uid:      os.Getuid(),
		Gid:      os.Getgid(),
		ModTime:  containerRegistryLayerTime,
		Format:   tar.FormatPAX,
	}
	if err := writer.WriteHeader(header); err != nil {
		return fmt.Errorf("container/registry: %s layer: %w", repository, err)
	}
	if _, err := writer.Write(file.content); err != nil {
		return fmt.Errorf("container/registry: %s layer: %w", repository, err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("container/registry: %s layer: %w", repository, err)
	}
	sum := sha256.Sum256(archive.Bytes())
	config, err := json.Marshal(map[string]any{
		"architecture": runtime.GOARCH,
		"os":           runtime.GOOS,
		"config":       process,
		"rootfs":       map[string]any{fieldType: "layers", "diff_ids": []string{"sha256:" + hex.EncodeToString(sum[:])}},
	})
	if err != nil {
		return fmt.Errorf("container/registry: %s configuration: %w", repository, err)
	}
	_, err = server.PutImage(repository, containerRegistryTag, ociregistry.Image{
		Architecture: runtime.GOARCH,
		Layers:       []ociregistry.Layer{{MediaType: ociregistry.MediaOCILayerTar, Content: archive.Bytes()}},
		Config:       config,
	})
	if err != nil {
		return fmt.Errorf("container/registry: %s image: %w", repository, err)
	}
	return nil
}
