// Design: docs/research/vpp-deployment-reference.md -- real-VPP bundle execution proof across Linux distributions.
// Overview: actions.go -- `test deployment vpp-bundle` table entry reaching runVPPBundleAt.
// Related: internal/appliance/vppbundle.go -- keyed cache lookup for the built VPP bundle archive.

package testdeployment

import (
	"archive/tar"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	vppBundleVerb        = "vpp-bundle"
	vppBundleMount       = "/usr/lib/ze/26.50.31/vpp/runtime"
	vppBundleRunDir      = "/run/ze-vpp"
	vppBundleLogDir      = "/var/log/ze-vpp"
	vppBundleConfPath    = vppBundleRunDir + "/startup.conf"
	vppBundleCLISockPath = vppBundleRunDir + "/cli.sock"
	vppBundleAPISegment  = "ze-vpp"
	vppBundleDefaultVer  = "vpp v26.06-release"
	vppBundleNonRootID   = "1000"
	vppBundleDPDKPlugin  = "dpdk_plugin.so"
)

const vppBundleMemlockBytes = uint64(512) << 20

const (
	vppBundleCapNetRaw   = "NET_RAW"
	vppBundleCapIPCLock  = "IPC_LOCK"
	vppBundleTunDevice   = "/dev/net/tun"
	vppBundleVhostDevice = "/dev/vhost-net"
)

// VPPBundleCaseReport records one Linux distro container check of the VPP bundle.
type VPPBundleCaseReport struct {
	Name             string   `json:"name"`
	Image            string   `json:"image"`
	NonRoot          bool     `json:"non-root"`
	Version          string   `json:"version,omitempty"`
	LoadedPlugins    []string `json:"loaded-plugins,omitempty"`
	LoopbackCreated  bool     `json:"loopback-created"`
	LCPCreated       bool     `json:"lcp-created"`
	Passed           bool     `json:"passed"`
	Error            string   `json:"error,omitempty"`
	ContainerRemoval string   `json:"container-removal,omitempty"`
}

// VPPBundleReport summarizes running the cached VPP bundle across the Linux matrix.
type VPPBundleReport struct {
	BundleKey     string                `json:"bundle-key"`
	ArchiveBytes  int64                 `json:"archive-bytes"`
	UnpackedBytes int64                 `json:"unpacked-bytes"`
	Version       string                `json:"version"`
	Passed        bool                  `json:"passed"`
	Cases         []VPPBundleCaseReport `json:"cases"`
}

type vppBundleCase struct {
	name    string
	image   string
	nonRoot bool
}

var vppBundleMatrix = []vppBundleCase{
	{name: "alpine-musl", image: "alpine:3.20"},
	{name: "debian-12", image: "debian:12-slim"},
	{name: "ubuntu-24.04", image: "ubuntu:24.04"},
	{name: "rocky-9", image: "rockylinux:9-minimal"},
	{name: "ubuntu-24.04-nonroot", image: "ubuntu:24.04", nonRoot: true},
}

type vppBundleRunner struct {
	Tree       string
	Progress   io.Writer
	Docker     *interoplab.Docker
	SocketWait time.Duration
	ctx        context.Context
	hostArch   func() string
	cachedFn   func(root, arch, platform string) (appliance.VPPBundleEntry, error)
}

func newVPPBundleRunner(root string) *vppBundleRunner {
	return &vppBundleRunner{
		Tree:       root,
		Progress:   os.Stderr,
		Docker:     interoplab.NewDocker(),
		SocketWait: VPPSocketWait,
		ctx:        context.Background(),
		hostArch:   kernelbuilder.HostArch,
		cachedFn:   appliance.CachedVPPBundle,
	}
}

func runVPPBundleAt(ctx context.Context, root string) (any, int) {
	return runVPPBundle(ctx, newVPPBundleRunner(root))
}

func runVPPBundle(ctx context.Context, r *vppBundleRunner) (any, int) {
	report, err := r.Run(ctx)
	if err != nil {
		if oe, ok := errors.AsType[*opererr.Error](err); ok {
			leactionReport(oe)
		} else {
			leactionReport(opererr.Wrap(err, "the VPP bundle container proof could not run",
				"Ensure the host VPP bundle is built and Docker is reachable, then retry.",
				"./le build vpp bundle"))
		}
		return report, 1
	}
	for i := range report.Cases {
		if report.Cases[i].ContainerRemoval != "" {
			return report, 1
		}
	}
	if !report.Passed {
		return report, 1
	}
	return report, 0
}

var leactionReport = func(err error) {
	fmt.Fprintln(os.Stderr, err.Error()) //nolint:errcheck // CLI error output
}

func (r *vppBundleRunner) Run(ctx context.Context) (VPPBundleReport, error) {
	r.ctx = ctx
	var report VPPBundleReport
	if err := look("docker"); err != nil {
		return report, err
	}
	arch := r.hostArch()
	entry, err := r.cachedFn(r.Tree, arch, appliance.VPPBundlePlatformDefault)
	if err != nil {
		return report, opererr.Wrap(err,
			"the cached VPP bundle for "+arch+" is absent",
			"Build and cache the self-contained VPP bundle before running the Linux container matrix.",
			appliance.VPPBundleBuildCommand(arch, appliance.VPPBundlePlatformDefault))
	}
	manifest, err := programbundle.ValidateArchive(entry.ArchivePath)
	if err != nil {
		return report, err
	}
	info, err := os.Stat(entry.ArchivePath)
	if err != nil {
		return report, err
	}
	var unpacked int64
	for _, f := range manifest.Files {
		unpacked += f.Size
	}
	report.BundleKey = entry.Key.Key
	report.ArchiveBytes = info.Size()
	report.UnpackedBytes = unpacked
	report.Version = entry.Key.Version

	work, err := scratchDir(r.Tree, "vpp-bundle-")
	if err != nil {
		return report, err
	}
	defer func() { _ = os.RemoveAll(work) }()

	bundleDir := filepath.Join(work, "bundle")
	if err := unpackVPPBundleArchive(entry.ArchivePath, bundleDir); err != nil {
		return report, err
	}
	plugins, err := vppBundleNonDPDKPlugins(manifest)
	if err != nil {
		return report, err
	}
	startupConf := vppBundleStartupConf(manifest.PluginDir, plugins)
	launchArgs := vppBundleCommand(manifest)

	allPassed := true
	for _, tc := range vppBundleMatrix {
		res := r.runCase(work, bundleDir, startupConf, launchArgs, plugins, tc)
		report.Cases = append(report.Cases, res)
		if !res.Passed {
			allPassed = false
		}
		if res.ContainerRemoval != "" {
			allPassed = false
		}
	}
	report.Passed = allPassed
	return report, nil
}

func (r *vppBundleRunner) runCase(work, bundleDir, startupConf string, launchArgs, wantPlugins []string, tc vppBundleCase) VPPBundleCaseReport {
	res := VPPBundleCaseReport{Name: tc.name, Image: tc.image, NonRoot: tc.nonRoot}
	if err := ensureImage(r.ctx, r.Docker, tc.image, r.Progress); err != nil {
		res.Error = err.Error()
		return res
	}
	caseDir := filepath.Join(work, tc.name)
	runDir := filepath.Join(caseDir, "run")
	logDir := filepath.Join(caseDir, "log")
	if err := os.MkdirAll(runDir, 0o777); err != nil { //nolint:gosec // G301: shared bind-mount dir for uid 1000 container test
		res.Error = err.Error()
		return res
	}
	if err := os.MkdirAll(logDir, 0o777); err != nil { //nolint:gosec // G301: shared bind-mount dir for uid 1000 container test
		res.Error = err.Error()
		return res
	}
	if err := os.WriteFile(filepath.Join(runDir, "startup.conf"), []byte(startupConf), 0o644); err != nil { //nolint:gosec // G306: container-readable startup config
		res.Error = err.Error()
		return res
	}

	var nameBuf textbuf.Buffer
	cname := nameBuf.Str("ze-vpp-bundle-").Str(tc.name).Byte('-').Int(int64(os.Getpid())).String()
	spec := interoplab.DetachedContainer{
		Name:              cname,
		Image:             tc.image,
		Capabilities:      []string{capabilityNetAdmin, vppBundleCapNetRaw, vppBundleCapIPCLock},
		Devices:           []string{vppBundleTunDevice, vppBundleVhostDevice},
		LockedMemoryBytes: vppBundleMemlockBytes,
		Mounts: []interoplab.Mount{
			{Source: bundleDir, Target: vppBundleMount, ReadOnly: true},
			{Source: runDir, Target: vppBundleRunDir},
			{Source: logDir, Target: vppBundleLogDir},
		},
		Entrypoint: "/bin/sh",
		Command:    []string{"-c", "sleep infinity"},
	}
	remove, err := startProofContainer(r.ctx, r.Docker, spec)
	if remove != nil {
		defer func() {
			_, _ = r.exec(cname, "/bin/sh", "-c", "rm -rf "+vppBundleRunDir+"/* "+vppBundleLogDir+"/*")
			res.ContainerRemoval = remove()
		}()
	}
	if err != nil {
		res.Error = err.Error()
		return res
	}

	if err := r.startBundledVPP(cname, runDir, launchArgs, tc.nonRoot); err != nil {
		if detail := r.readStartupLogs(logDir); detail == "" {
			res.Error = err.Error()
		} else {
			res.Error = err.Error() + "\n" + detail
		}
		return res
	}
	if !tc.nonRoot {
		if out, err := r.exec(cname, "chmod", "0666", vppBundleCLISockPath); err != nil {
			res.Error = fmt.Errorf("chmod cli.sock: %w (%s)", err, out).Error()
			return res
		}
	}
	return r.verifyContainerVPP(cname, runDir, wantPlugins, tc.nonRoot, res)
}

func (r *vppBundleRunner) startBundledVPP(cname, runDir string, launchArgs []string, nonRoot bool) error {
	cmd := launchArgs
	if nonRoot {
		ownerPair := vppBundleNonRootID + ":" + vppBundleNonRootID
		if out, err := r.exec(cname, "chown", "-R", ownerPair, vppBundleRunDir, vppBundleLogDir); err != nil {
			return fmt.Errorf("chown runtime dirs: %w (%s)", err, out)
		}
		// Match host tmpfiles.d POSIX ACL on /dev/vhost-net for uid 1000 inside the
		// ephemeral container's private devtmpfs without mutating the host node.
		if out, err := r.exec(cname, "chgrp", vppBundleNonRootID, vppBundleVhostDevice); err != nil {
			return fmt.Errorf("grant vhost-net group access: %w (%s)", err, out)
		}
		if out, err := r.exec(cname, "chmod", "0660", vppBundleVhostDevice); err != nil {
			return fmt.Errorf("chmod vhost-net: %w (%s)", err, out)
		}
		caps := "+net_admin,+net_raw,+ipc_lock"
		cmd = make([]string, 0, 10+len(launchArgs))
		cmd = append(cmd,
			"setpriv", "--reuid", vppBundleNonRootID, "--regid", vppBundleNonRootID,
			"--clear-groups", "--inh-caps", caps, "--ambient-caps", caps,
		)
		cmd = append(cmd, launchArgs...)
	}
	wrapped := make([]string, 0, 4+len(cmd))
	wrapped = append(wrapped, "/bin/sh", "-c", "exec 2>"+vppBundleLogDir+"/vpp-stderr.log; exec \"$@\"", "vpp-launch")
	wrapped = append(wrapped, cmd...)
	if err := r.Docker.ExecDetached(r.ctx, cname, wrapped, nil); err != nil {
		return fmt.Errorf("exec bundled vpp: %w", err)
	}
	if !waitForPath(filepath.Join(runDir, "api.sock"), r.SocketWait) {
		return errors.New("api.sock did not appear")
	}
	if !waitForPath(filepath.Join(runDir, "cli.sock"), r.SocketWait) {
		return errors.New("cli.sock did not appear")
	}
	return nil
}

func (r *vppBundleRunner) readStartupLogs(logDir string) string {
	var tb textbuf.Buffer
	for _, name := range []string{"vpp-stderr.log", "vpp.log"} {
		data, err := os.ReadFile(filepath.Join(logDir, name)) //nolint:gosec // G304: bounded per-run scratch log file
		if err != nil {
			continue
		}
		trimmed := strings.TrimSpace(string(data))
		if trimmed == "" {
			continue
		}
		tb.Str(name).Str(": ").Str(trimmed).Byte('\n')
	}
	return strings.TrimSpace(tb.String())
}

func (r *vppBundleRunner) verifyContainerVPP(cname, runDir string, wantPlugins []string, nonRoot bool, res VPPBundleCaseReport) VPPBundleCaseReport {
	sock := filepath.Join(runDir, "cli.sock")
	if out, err := r.exec(cname, "/bin/sh", "-c", "test ! -e /run/vpp"); err != nil {
		res.Error = "default /run/vpp unexpectedly exists (" + out + ")"
		return res
	}
	verOut, err := queryVPPCLISock(r.ctx, sock, "show version")
	if err != nil {
		res.Error = "show version: " + err.Error()
		return res
	}
	res.Version = extractVPPLine(verOut, vppBundleDefaultVer)
	if !strings.Contains(verOut, vppBundleDefaultVer) {
		res.Error = "unexpected VPP version output: " + strings.TrimSpace(verOut)
		return res
	}
	plugOut, err := queryVPPCLISock(r.ctx, sock, "show plugins")
	if err != nil {
		res.Error = "show plugins: " + err.Error()
		return res
	}
	for _, plug := range wantPlugins {
		if !strings.Contains(plugOut, plug) {
			res.Error = "plugin " + plug + " missing from show plugins"
			return res
		}
		res.LoadedPlugins = append(res.LoadedPlugins, plug)
	}
	if _, err := queryVPPCLISock(r.ctx, sock, "create loopback interface"); err != nil {
		res.Error = "create loopback interface: " + err.Error()
		return res
	}
	ifOut, err := queryVPPCLISock(r.ctx, sock, "show interface")
	if err != nil {
		res.Error = "show interface: " + err.Error()
		return res
	}
	if !strings.Contains(ifOut, "loop0") {
		res.Error = "loop0 absent from show interface: " + strings.TrimSpace(ifOut)
		return res
	}
	res.LoopbackCreated = true

	if nonRoot {
		if err := verifyNonRootInterfaces(r.ctx, sock); err != nil {
			res.Error = err.Error()
			return res
		}
		res.LCPCreated = true
	}
	res.Passed = true
	return res
}

func verifyNonRootInterfaces(ctx context.Context, sock string) error {
	tapOut, err := queryVPPCLISock(ctx, sock, "create tap")
	if err != nil {
		return fmt.Errorf("create tap as non-root: %w", err)
	}
	if !strings.Contains(tapOut, "tap0") {
		return fmt.Errorf("create tap did not report tap0: %s", strings.TrimSpace(tapOut))
	}
	if _, err := queryVPPCLISock(ctx, sock, "lcp create loop0 host-if ze0"); err != nil {
		return fmt.Errorf("lcp create as non-root: %w", err)
	}
	lcpOut, err := queryVPPCLISock(ctx, sock, "show lcp")
	if err != nil {
		return fmt.Errorf("show lcp: %w", err)
	}
	if !strings.Contains(lcpOut, "ze0") {
		return fmt.Errorf("LCP host interface ze0 absent from show lcp: %s", strings.TrimSpace(lcpOut))
	}
	return nil
}

func (r *vppBundleRunner) exec(cname string, argv ...string) (string, error) {
	var out textbuf.Buffer
	_, err := r.Docker.ExecAttached(r.ctx, interoplab.ContainerExec{
		Container: cname,
		Command:   argv,
		Stdout:    &out,
		Stderr:    &out,
		Timeout:   vppctlTimeout,
	})
	return strings.TrimSpace(out.String()), err
}

func vppBundleNonDPDKPlugins(manifest *programbundle.Manifest) ([]string, error) {
	prefix := manifest.PluginDir + "/"
	var plugins []string
	for _, f := range manifest.Files {
		if !strings.HasPrefix(f.Path, prefix) {
			continue
		}
		name := strings.TrimPrefix(f.Path, prefix)
		if name == vppBundleDPDKPlugin {
			continue
		}
		plugins = append(plugins, name)
	}
	if len(plugins) == 0 {
		return nil, errors.New("bundle manifest lists no non-DPDK plugins")
	}
	slices.Sort(plugins)
	return plugins, nil
}

func vppBundleStartupConf(pluginDir string, plugins []string) string {
	var tb textbuf.Buffer
	tb.Str("unix {\n")
	tb.Str("  nodaemon\n")
	tb.Str("  cli-no-pager\n")
	tb.Str("  log ").Str(vppBundleLogDir).Str("/vpp.log\n")
	tb.Str("  cli-listen ").Str(vppBundleCLISockPath).Str("\n")
	tb.Str("  runtime-dir ").Str(vppBundleRunDir).Str("\n")
	tb.Str("}\n")
	tb.Str("api-segment {\n")
	tb.Str("  prefix ").Str(vppBundleAPISegment).Str("\n")
	tb.Str("}\n")
	tb.Str("socksvr {\n")
	tb.Str("  socket-name ").Str(vppBundleRunDir).Str("/api.sock\n")
	tb.Str("}\n")
	tb.Str("statseg {\n")
	tb.Str("  size 32M\n")
	tb.Str("  page-size 4K\n")
	tb.Str("  socket-name ").Str(vppBundleRunDir).Str("/stats.sock\n")
	tb.Str("}\n")
	tb.Str("buffers {\n")
	tb.Str("  buffers-per-numa 16384\n")
	tb.Str("  default data-size 2048\n")
	tb.Str("  page-size 4K\n")
	tb.Str("}\n")
	tb.Str("memory {\n")
	tb.Str("  main-heap-size 128M\n")
	tb.Str("}\n")
	tb.Str("plugins {\n")
	tb.Str("  path ").Str(filepath.ToSlash(filepath.Join(vppBundleMount, pluginDir))).Str("\n")
	tb.Str("  plugin default { disable }\n")
	for _, plug := range plugins {
		tb.Str("  plugin ").Str(plug).Str(" { enable }\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func vppBundleCommand(manifest *programbundle.Manifest) []string {
	entryPath := filepath.ToSlash(filepath.Join(vppBundleMount, manifest.Entry))
	if manifest.Loader == "" {
		return []string{entryPath, "-c", vppBundleConfPath}
	}
	argv := []string{
		filepath.ToSlash(filepath.Join(vppBundleMount, manifest.Loader)),
		"--library-path",
		filepath.ToSlash(filepath.Join(vppBundleMount, manifest.LibDir)),
	}
	if manifest.LoaderArgv0 != "" {
		argv = append(argv, manifest.LoaderArgv0, "vpp")
	}
	return append(argv, entryPath, "-c", vppBundleConfPath)
}

const unixSocketMaxLen = 100

func prepareUnixDialPath(sockPath string) (dialPath string, cleanup func(), err error) {
	if len(sockPath) <= unixSocketMaxLen {
		return sockPath, func() {}, nil
	}
	shortDir, err := os.MkdirTemp("/tmp", "zb-")
	if err != nil {
		return "", nil, err
	}
	linkPath := filepath.Join(shortDir, "s")
	if err := os.Symlink(sockPath, linkPath); err != nil {
		_ = os.RemoveAll(shortDir)
		return "", nil, err
	}
	return linkPath, func() { _ = os.RemoveAll(shortDir) }, nil
}

func dialUnixSocket(ctx context.Context, sockPath string) (net.Conn, error) {
	dialPath, cleanup, err := prepareUnixDialPath(sockPath)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	var dialer net.Dialer
	dialer.Timeout = 5 * time.Second
	return dialer.DialContext(ctx, "unix", dialPath)
}

func queryVPPCLISock(ctx context.Context, sockPath, cmd string) (string, error) {
	conn, err := dialUnixSocket(ctx, sockPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, cmd+"\nquit\n"); err != nil {
		return "", err
	}
	data, err := io.ReadAll(conn)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func extractVPPLine(out, substr string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, substr) {
			return strings.TrimSpace(line)
		}
	}
	return strings.TrimSpace(out)
}

func unpackVPPBundleArchive(archivePath, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0o755); err != nil { //nolint:gosec // G301: unpacked read-only mount tree for containers
		return err
	}
	f, err := os.Open(archivePath) //nolint:gosec // G304: verified cache archive path
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	br := bufio.NewReader(f)
	zr, err := zstd.NewReader(br)
	if err != nil {
		return err
	}
	defer zr.Close()

	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := extractBundleTarEntry(tr, hdr, dstDir); err != nil {
			return err
		}
	}
}

func extractBundleTarEntry(tr *tar.Reader, hdr *tar.Header, dstDir string) error {
	rel := strings.TrimPrefix(hdr.Name, "./")
	if rel == "" {
		return nil
	}
	if rel == "." {
		return nil
	}
	target := filepath.Join(dstDir, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, filepath.Clean(dstDir)+string(filepath.Separator)) {
		return fmt.Errorf("archive entry %q escapes %s", hdr.Name, dstDir)
	}
	mode := os.FileMode(hdr.Mode & 0o777) //nolint:gosec // G115: masked to 9 permission bits
	switch hdr.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(target, mode|0o755)
	case tar.TypeSymlink:
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // G301: bundle directory hierarchy
			return err
		}
		_ = os.Remove(target)
		return os.Symlink(hdr.Linkname, target)
	case tar.TypeReg:
		return writeExtractedBundleFile(tr, target, mode)
	default:
		return fmt.Errorf("unexpected tar entry type %q for %s", hdr.Typeflag, hdr.Name)
	}
}

func writeExtractedBundleFile(tr *tar.Reader, target string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // G301: bundle directory hierarchy
		return err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode) //nolint:gosec // G304: validated relative bundle destination
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, tr); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
