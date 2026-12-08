// Design: docs/architecture/appliance/docker-host.md -- the static binaries from pinned source
// Related: build.go -- the build that asks for them

package dockerhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// staticBinaryNames are the files the builder container leaves in /out, each
// a fully static musl binary the image carries under /usr/lib/ze-docker-host.
var staticBinaryNames = []string{
	"sshd", "sshd-session", "ssh-keygen", "sftp-server", sudoBinary, "xtables-legacy-multi",
	"getcap", "ip", "nft", "setcap", "env",
}

// dockerCLI is the Docker client, and the name of Docker's pin and runtime.
const dockerCLI = "docker"

// sudoBinary is the static binary the image carries setuid root.
const sudoBinary = "sudo"

// staticSourceNames are the source pins the recipe builds, each named by a
// shell variable `<name>_tar` holding its tarball's file name.
var staticSourceNames = []string{
	"openssh", "sudo", "iptables", "libmnl", "libnftnl", "nftables", "libcap", "iproute2", "coreutils",
}

// safeFileName is what a tarball name must look like to be quoted into the
// recipe: it comes from the pin file's URL.
var safeFileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// staticRecipe builds the guest's administration and networking tools as
// fully static musl binaries in the pinned Alpine builder, a build tool only
// (D-13, A-12). OpenSSH omits OpenSSL (A-7), sudo omits PAM, and iptables
// retains the legacy backend (A-5, D-5). The nft binary uses bundled mini-GMP and its
// noninteractive text interface. libtool needs its own -all-static rather
// than -static. GNU coreutils is built for its env alone: busybox's env has no
// -S, which the functional tests' `#!/usr/bin/env -S python3 -I` scripts need.
// Its whole tree is built, because its generated headers are made only by the
// default target, and its configure refuses to run as root without
// FORCE_UNSAFE_CONFIGURE. The sources arrive sum-checked in /in, never
// fetched here.
const staticRecipe = `set -eux
apk add --no-cache build-base linux-headers file pkgconf perl bison flex
mkdir -p /build
cd /build && tar -xzf "/in/$openssh_tar" && cd "${openssh_tar%.tar.gz}"
./configure --prefix=/usr --sysconfdir=/etc/ssh --libexecdir=/usr/lib/ze-docker-host \
  --with-privsep-path=/var/empty --with-privsep-user=sshd --without-openssl --without-zlib \
  --with-default-path=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin \
  --with-superuser-path=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
  --with-pid-dir=/run --disable-utmp --disable-wtmp --disable-lastlog --disable-strip \
  LDFLAGS=-static
make -j"$(nproc)" sshd sshd-session ssh-keygen sftp-server
strip sshd sshd-session ssh-keygen sftp-server
cp sshd sshd-session ssh-keygen sftp-server /out/
cd /build && tar -xzf "/in/$sudo_tar" && cd "${sudo_tar%.tar.gz}"
./configure --disable-pie --prefix=/usr --sysconfdir=/etc --without-pam \
  --disable-shared --enable-static-sudoers --disable-nls --without-selinux --disable-log-server \
  --disable-log-client --with-rundir=/run/sudo --with-vardir=/var/lib/sudo --with-noexec=no \
  --disable-zlib --with-secure-path
make -j"$(nproc)" LDFLAGS=-all-static
strip src/sudo
cp src/sudo /out/sudo
cd /build && tar -xJf "/in/$iptables_tar" && cd "${iptables_tar%.tar.xz}"
./configure --prefix=/usr --disable-nftables --disable-shared --enable-static --disable-devel \
  --disable-libipq --disable-bpf-compiler --disable-nfsynproxy --with-xtlibdir=/usr/lib/xtables
make -j"$(nproc)" LDFLAGS=-all-static
strip iptables/xtables-legacy-multi
cp iptables/xtables-legacy-multi /out/
export PKG_CONFIG_PATH=/usr/local/lib/pkgconfig
cd /build && tar -xjf "/in/$libmnl_tar" && cd "${libmnl_tar%.tar.bz2}"
./configure --prefix=/usr/local --disable-shared --enable-static
make -j"$(nproc)"
make install
cd /build && tar -xJf "/in/$libnftnl_tar" && cd "${libnftnl_tar%.tar.xz}"
./configure --prefix=/usr/local --disable-shared --enable-static
make -j"$(nproc)"
make install
cd /build && tar -xJf "/in/$nftables_tar" && cd "${nftables_tar%.tar.xz}"
./configure --prefix=/usr --disable-shared --enable-static --disable-man-doc \
  --with-mini-gmp --without-cli --without-json --without-xtables
make -j"$(nproc)" LDFLAGS=-all-static src/nft
strip src/nft
cp src/nft /out/nft
cd /build && tar -xJf "/in/$libcap_tar" && cd "${libcap_tar%.tar.xz}"
make -j"$(nproc)" -C libcap prefix=/usr/local lib=lib SHARED=no PTHREADS=no GOLANG=no USE_GPERF=no install
make -j"$(nproc)" -C progs SHARED=no DYNAMIC=no LIBCSTATIC=yes PTHREADS=no GOLANG=no USE_GPERF=no getcap setcap
strip progs/getcap progs/setcap
cp progs/getcap progs/setcap /out/
cd /build && tar -xJf "/in/$iproute2_tar" && cd "${iproute2_tar%.tar.xz}"
./configure --libbpf_force off
make -j"$(nproc)" SUBDIRS='lib ip' SHARED_LIBS=n LDFLAGS=-static
strip ip/ip
cp ip/ip /out/ip
cd /build && tar -xJf "/in/$coreutils_tar" && cd "${coreutils_tar%.tar.xz}"
FORCE_UNSAFE_CONFIGURE=1 ./configure --prefix=/usr --disable-nls --disable-acl --disable-xattr \
  --disable-libcap --without-selinux --without-libgmp LDFLAGS=-static
make -j"$(nproc)"
strip src/env
cp src/env /out/env
for binary in /out/*; do file "$binary"; file "$binary" | grep -Eq 'statically linked|static-pie linked'; done
`

// containerRun is one run of the builder container.
type containerRun struct {
	// image is the builder image, pinned by digest.
	image string
	// arch is the image architecture the binaries are built for.
	arch string
	// inDir holds the source tarballs, mounted read-only at /in.
	inDir string
	// outDir receives the binaries, mounted at /out.
	outDir string
	// script is the shell program the container runs.
	script string
}

// staticBinaries answers the cache directory holding staticBinaryNames for
// the arch, running the builder container when the entry is absent. The
// entry's key digests the builder, the arch, the recipe and every source
// pin, so a changed pin or recipe builds afresh.
func (b *builder) staticBinaries(ctx context.Context, req buildRequest, sources map[string]string) (string, error) {
	assignments, err := recipeAssignments(req.pins, sources)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, _ = io.WriteString(hash, req.pins.Builder()+"\x00"+req.arch+"\x00"+staticRecipe+"\x00") //nolint:errcheck // a hash write never fails
	for _, pin := range req.pins.Sources() {
		_, _ = io.WriteString(hash, pin.Name+"\x00"+pin.Version+"\x00"+pin.SHA256+"\x00") //nolint:errcheck // a hash write never fails
	}
	dir := filepath.Join(b.cacheDir, req.arch, "static-"+hex.EncodeToString(hash.Sum(nil))[:16])
	if hasEveryBinary(dir) {
		return dir, nil
	}

	partial := dir + ".partial-" + strconv.Itoa(os.Getpid())
	if err := os.MkdirAll(partial, 0o755); err != nil { //nolint:gosec // a cache directory in the user's home
		return "", fmt.Errorf("create %s: %w", partial, err)
	}
	defer os.RemoveAll(partial) //nolint:errcheck // gone already once renamed into place

	run := containerRun{
		image:  req.pins.Builder(),
		arch:   req.arch,
		inDir:  filepath.Dir(sources[staticSourceNames[0]]),
		outDir: partial,
		script: assignments + staticRecipe,
	}
	if err := b.runContainer(ctx, run); err != nil {
		return "", err
	}
	if !hasEveryBinary(partial) {
		return "", fmt.Errorf("the builder container exited 0 but %s lacks one of %s. Fix: read the container's output above, "+
			"correct staticRecipe in internal/le/setup/docker/host/static.go", partial, strings.Join(staticBinaryNames, ", "))
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", fmt.Errorf("clear %s: %w", dir, err)
	}
	if err := os.Rename(partial, dir); err != nil {
		return "", fmt.Errorf("move the static binaries into %s: %w", dir, err)
	}
	return dir, nil
}

// recipeAssignments are the shell lines naming each source tarball for the
// recipe. Every source the recipe builds must be pinned, all in one
// directory, with a name safe to quote.
func recipeAssignments(pins *Pins, sources map[string]string) (string, error) {
	var lines strings.Builder
	directory := ""
	for _, name := range staticSourceNames {
		path, found := sources[name]
		if !found {
			return "", fmt.Errorf("pin file %s has no source named %s, which the image's static build needs. "+
				"Fix: add a %s entry under \"sources\" with its url and sha256", pins.Path(), name, name)
		}
		base := filepath.Base(path)
		if !safeFileName.MatchString(base) {
			return "", fmt.Errorf("pin file %s: source %s file name %q holds characters the build will not quote. "+
				"Fix: name a URL whose file name is letters, digits, dots, dashes, plus signs or underscores", pins.Path(), name, base)
		}
		if directory == "" {
			directory = filepath.Dir(path)
		}
		if filepath.Dir(path) != directory {
			return "", fmt.Errorf("BUG: source %s fetched to %s, outside %s", name, path, directory)
		}
		lines.WriteString(name + "_tar='" + base + "'\n")
	}
	return lines.String(), nil
}

// hasEveryBinary answers whether dir holds every static binary.
func hasEveryBinary(dir string) bool {
	for _, name := range staticBinaryNames {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}

// errDockerCLIMissing is the refusal of a build on a host whose PATH holds no
// docker CLI: the static binaries are built in a container, so the build
// cannot start without one.
var errDockerCLIMissing = errors.New("the docker CLI is not on PATH, and `./le setup docker host build` " +
	"builds the static OpenSSH, sudo and iptables binaries in a container. " +
	"Fix: install the docker CLI (macOS: `brew install docker`; Debian or Ubuntu: `sudo apt install docker.io`), " +
	"point it at a running daemon, then run `./le setup docker host build` again")

// builderTimeout bounds one builder container run: OpenSSH, sudo and
// iptables built from source under emulation (an amd64 build on an arm64
// Mac) take tens of minutes, never an hour.
const builderTimeout = time.Hour

// runBuilderContainer runs the recipe in the builder container through
// interoplab's build-tool client, the one route to the docker binary
// (docs/architecture/module-tiers.md, "The docker route"). That client asks
// the daemon the docker CLI reaches by this process's own environment
// (DOCKER_HOST or the current context): the builder is a build tool, not a
// lab, so the lab endpoint rules do not choose its daemon. The one-shot runs
// with --rm and is removed by name when the bound or ctx ends it, so nothing
// of the run stays on the daemon.
//
// The docker CLI is looked up first, so a host without it gets the install fix
// rather than the client's own "executable file not found" wrapped as a
// builder failure that tells the operator to correct the build.
func runBuilderContainer(ctx context.Context, run containerRun) error {
	if _, err := exec.LookPath(dockerCLI); err != nil {
		return errDockerCLIMissing
	}
	_, err := interoplab.NewBuildToolDocker().RunOneShot(ctx, interoplab.OneShotContainer{
		Image: run.image,
		Mounts: []interoplab.Mount{
			{Source: run.inDir, Target: "/in", ReadOnly: true},
			{Source: run.outDir, Target: "/out"},
		},
		Arguments: []string{"--platform", "linux/" + run.arch},
		Command:   []string{"sh", "-c", run.script},
		Timeout:   builderTimeout,
		Stdout:    os.Stderr,
		Stderr:    os.Stderr,
	})
	if err != nil {
		return fmt.Errorf("the builder container failed: %w (its output is above). "+
			"Fix: correct what the build names, then run `./le setup docker host build` again", err)
	}
	return nil
}
