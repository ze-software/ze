// Design: docs/architecture/testing/interop.md -- Docker lab lifecycle and failure contracts
// Related: docker.go -- the closed Docker command grammar these specs render into.
// Related: process.go -- the bounded host process boundary.

package interoplab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DetachedContainer is a long-running container a caller outside a lab Suite
// drives by exec: a deployment proof's peer host, a perf DUT or its sender.
// Every field is typed, so the closed grammar stays here: a caller names what
// the container needs, never a docker flag.
type DetachedContainer struct {
	Name  string
	Image string
	// Platform selects the image variant (`linux/amd64`); empty takes the
	// daemon's own.
	Platform string
	// Network and Address attach the container to a user network at a fixed
	// address. Both are empty for the default bridge; an Address needs a
	// Network.
	Network string
	Address netip.Addr
	// PublishedPorts publishes each container port on the host loopback at a
	// port the daemon picks (`-p 127.0.0.1::<port>/<transport>`);
	// PublishedPort answers which. Loopback only, so a test server is never
	// reachable from another host.
	PublishedPorts []ContainerPort
	// Capabilities are added one by one; the container is never privileged.
	Capabilities []string
	// Devices are host device nodes passed through unchanged, such as
	// /dev/net/tun or /dev/ppp.
	Devices []string
	// LockedMemoryBytes is how much memory each process may lock, for one that
	// maps a locked packet ring. It bounds the need, where IPC_LOCK lifts every
	// limit. Zero keeps the daemon's own limit.
	LockedMemoryBytes uint64
	// WritableNetSysctl makes /proc/sys/net writable at run time through
	// NetSysctlSecurityArguments (systempaths=unconfined, confined under
	// NetSysctlAppArmorProfileName when the daemon applies AppArmor).
	WritableNetSysctl bool
	Mounts            []Mount
	Environment       []EnvironmentVariable
	WorkingDirectory  string
	// Entrypoint replaces the image's entry point; empty keeps it.
	Entrypoint string
	Command    []string
}

// ContainerExec is one command run inside a running container with its streams
// attached: a daemon a proof watches, a package install, a query whose output
// is the evidence.
type ContainerExec struct {
	Container   string
	Command     []string
	Environment []EnvironmentVariable
	// Interactive keeps the command's standard input open (`--interactive`).
	// A nil Stdin then reads nothing.
	Interactive bool
	Stdin       io.Reader
	// A nil Stdout or Stderr is captured into the result (ProcessCommand).
	Stdout io.Writer
	Stderr io.Writer
	// Timeout bounds the client. A canceled or expired exec kills the docker
	// client only: the command inside the container lives until it exits or
	// its container is removed.
	Timeout time.Duration
}

// RunDetached starts one labeled detached container, by `docker create` and
// `docker start` under their own bounds (createAndStart). The image MUST be on
// the daemon already: the create never pulls, so the caller pulls or builds
// it first under its own bound. The owner labels are what let a later start or
// `./le test integration clean` remove it when this process dies before its
// own RemoveContainer runs. ContainerMayExist on its answer says whether the
// caller owes that RemoveContainer.
func (d *Docker) RunDetached(ctx context.Context, spec DetachedContainer) error {
	if err := validateDetachedSpec(spec); err != nil {
		return err
	}
	var securityArgs []string
	if spec.WritableNetSysctl {
		var err error
		securityArgs, err = d.NetSysctlSecurityArguments(ctx)
		if err != nil {
			return err
		}
	}
	argv, err := d.detachedArgumentsWith(spec, securityArgs)
	if err != nil {
		return err
	}
	// The step times are read only by a lab peer's start, which logs them.
	if _, err = d.createAndStart(ctx, spec.Name, spec.Image, argv); err != nil {
		if spec.WritableNetSysctl {
			if profile, registered := LookupAppArmorProfile(NetSysctlAppArmorProfileName); registered {
				if unapplied := labAppArmorUnapplied(d.owner.goos, profile, err); unapplied != nil {
					err = unapplied
				}
			}
		}
		issued := &issuedRunError{err: err}
		d.markUnsettled(spec.Name, issued)
		return issued
	}
	return nil
}

// validateDetachedSpec checks the required detached container fields before
// any docker command runs.
func validateDetachedSpec(spec DetachedContainer) error {
	if spec.Name == "" {
		return errors.New("detached container name is empty")
	}
	if spec.Image == "" {
		return errors.New("detached container image is empty")
	}
	if spec.Address.IsValid() && spec.Network == "" {
		return errors.New("detached container address needs a network")
	}
	return nil
}

// detachedArgumentsWith renders spec as its `docker create` line in a fixed
// order (the create verb and --pull=never, the name, the owner labels, the
// container's own needs, any daemon-resolved extra arguments such as
// NetSysctlSecurityArguments, then the image and its command).
func (d *Docker) detachedArgumentsWith(spec DetachedContainer, extraArgs []string) ([]string, error) {
	if err := validateDetachedSpec(spec); err != nil {
		return nil, err
	}
	argv := []string{DockerExecutable, dockerCreateVerb, dockerPullNever, "--name", spec.Name}
	argv = append(argv, d.owner.labelArguments(resourceContainer)...)
	if spec.Network != "" {
		argv = append(argv, "--network", spec.Network)
	}
	if spec.Address.IsValid() {
		argv = append(argv, "--ip", spec.Address.String())
	}
	for _, port := range spec.PublishedPorts {
		value, err := port.argument()
		if err != nil {
			return nil, err
		}
		argv = append(argv, "-p", publishLoopback+value)
	}
	if spec.Platform != "" {
		argv = append(argv, "--platform", spec.Platform)
	}
	for _, capability := range spec.Capabilities {
		argv = append(argv, "--cap-add", capability)
	}
	for _, device := range spec.Devices {
		argv = append(argv, "--device", device)
	}
	if spec.LockedMemoryBytes != 0 {
		var limit textbuf.Buffer
		argv = append(argv, "--ulimit",
			limit.Str("memlock=").Uint(spec.LockedMemoryBytes).Byte(':').Uint(spec.LockedMemoryBytes).String())
	}
	for _, mount := range spec.Mounts {
		value, err := mountArgument(mount)
		if err != nil {
			return nil, err
		}
		argv = append(argv, "-v", value)
	}
	for _, variable := range spec.Environment {
		value, err := environmentArgument(variable)
		if err != nil {
			return nil, err
		}
		argv = append(argv, "-e", value)
	}
	if spec.WorkingDirectory != "" {
		argv = append(argv, "-w", spec.WorkingDirectory)
	}
	if spec.Entrypoint != "" {
		argv = append(argv, "--entrypoint", spec.Entrypoint)
	}
	argv = append(argv, extraArgs...)
	argv = append(argv, spec.Image)
	return append(argv, spec.Command...), nil
}

// publishLoopback binds a published port on the host loopback, at a host port
// the daemon picks.
const publishLoopback = "127.0.0.1::"

// Transport is the protocol a published container port carries. The zero
// value names none, so a port whose transport nobody chose is refused rather
// than published as TCP.
type Transport uint8

const (
	// TransportUnspecified is the zero value: no transport was chosen.
	TransportUnspecified Transport = iota
	// TransportTCP publishes a TCP port.
	TransportTCP
	// TransportUDP publishes a UDP port.
	TransportUDP
)

// ContainerPort is one container port and the transport it carries, as
// `docker run -p` and `docker port` name it: `3323/tcp`, `123/udp`.
type ContainerPort struct {
	Number    uint16
	Transport Transport
}

// TCPPort names container TCP port number.
func TCPPort(number uint16) ContainerPort {
	return ContainerPort{Number: number, Transport: TransportTCP}
}

// UDPPort names container UDP port number.
func UDPPort(number uint16) ContainerPort {
	return ContainerPort{Number: number, Transport: TransportUDP}
}

// argument renders the port as docker names it, refusing port 0 and an
// unchosen transport before any docker command runs.
func (p ContainerPort) argument() (string, error) {
	if p.Number == 0 {
		return "", errors.New("container port 0 names no port")
	}
	number := strconv.Itoa(int(p.Number))
	switch p.Transport {
	case TransportTCP:
		return number + "/tcp", nil
	case TransportUDP:
		return number + "/udp", nil
	case TransportUnspecified:
		return "", errors.New("container port " + number + " names no transport: use TCPPort or UDPPort")
	default:
		return "", errors.New("container port " + number + " names unknown transport " +
			strconv.Itoa(int(p.Transport)))
	}
}

// PublishedPort answers the host address the daemon published a container
// port at. `docker port` prints one line per bound address (two on a
// dual-stack daemon); the first is taken, and an answer that does not parse
// is an error naming what the daemon printed, never port 0.
func (d *Docker) PublishedPort(ctx context.Context, name string, port ContainerPort) (netip.AddrPort, error) {
	value, err := port.argument()
	if err != nil {
		return netip.AddrPort{}, err
	}
	result, err := d.command(ctx, dockerCommandTimeout, DockerExecutable, "port", name, value)
	if err != nil {
		return netip.AddrPort{}, err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(result.Stdout), "\n")
	address, err := netip.ParseAddrPort(strings.TrimSpace(line))
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("docker port %s %s answered %q, which is no address and port: %w",
			name, value, result.Stdout, err)
	}
	return address, nil
}

// ExecAttached runs one command in a running container under its own bound,
// with the streams spec attaches. A non-zero exit returns an error carrying
// the result, as Exec does.
func (d *Docker) ExecAttached(ctx context.Context, spec ContainerExec) (CommandResult, error) {
	if spec.Container == "" {
		return CommandResult{}, errors.New("exec container name is empty")
	}
	if len(spec.Command) == 0 {
		return CommandResult{}, errors.New("exec command is empty")
	}
	if spec.Timeout <= 0 {
		return CommandResult{}, errors.New("exec timeout must be positive")
	}
	prefix := []string{DockerExecutable, dockerExecVerb}
	if spec.Interactive {
		prefix = append(prefix, "--interactive")
	}
	argv, err := dockerExecArguments(prefix, spec.Container, spec.Command, spec.Environment)
	if err != nil {
		return CommandResult{}, err
	}
	result, err := d.run(ctx, ProcessCommand{
		Arguments: argv, Timeout: spec.Timeout,
		Stdin: spec.Stdin, Stdout: spec.Stdout, Stderr: spec.Stderr,
	})
	if err != nil {
		return CommandResult(result), d.oneShotError(argv, spec.Timeout, result, err)
	}
	if result.ExitCode != 0 {
		return CommandResult(result), d.oneShotError(argv, spec.Timeout, result, nil)
	}
	return CommandResult(result), nil
}

// ImagePresent answers whether the daemon holds image. An inspect that fails
// for any reason but absence is an error, never "absent", so a daemon that
// does not answer is not mistaken for a missing image that a pull would fix.
func (d *Docker) ImagePresent(ctx context.Context, image string) (bool, error) {
	if image == "" {
		return false, errors.New("image reference is empty")
	}
	return d.resourcePresent(ctx, resourceImageTag, image)
}

// ErrImageAbsent is InspectImage's answer when the daemon holds no image under
// the reference, so a caller tells an image nobody built from a daemon that did
// not answer.
var ErrImageAbsent = errors.New("the daemon holds no such image")

// ImageInspection is the daemon's record of one image: its immutable identity,
// every tag that names it, and the labels its Dockerfile set.
type ImageInspection struct {
	ID       string
	RepoTags []string
	Labels   map[string]string
}

// InspectImage answers the daemon's record of image. An image the daemon does
// not hold answers an error wrapping ErrImageAbsent; any other failed inspect is
// an error of its own, never "absent", for the reason ImagePresent gives.
func (d *Docker) InspectImage(ctx context.Context, image string) (ImageInspection, error) {
	if image == "" {
		return ImageInspection{}, errors.New("image reference is empty")
	}
	argv, err := inspectCommand(resourceImageTag, "{{json .}}", image)
	if err != nil {
		return ImageInspection{}, err
	}
	result, err := d.command(ctx, dockerCommandTimeout, argv...)
	if err != nil {
		if absentAnswer(err, image) {
			return ImageInspection{}, fmt.Errorf("%s: %w", image, ErrImageAbsent)
		}
		return ImageInspection{}, err
	}
	var record struct {
		ID       string   `json:"Id"`
		RepoTags []string `json:"RepoTags"`
		Config   struct {
			Labels map[string]string `json:"Labels"`
		} `json:"Config"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &record); err != nil {
		return ImageInspection{}, fmt.Errorf("decode the daemon's record of image %s: %w", image, err)
	}
	if record.ID == "" {
		return ImageInspection{}, fmt.Errorf("the daemon's record of image %s carries no image id", image)
	}
	return ImageInspection{ID: record.ID, RepoTags: record.RepoTags, Labels: record.Config.Labels}, nil
}

// ContainersFromImage answers the id of every container, running or exited,
// that the daemon holds created from image (`docker ps -a --filter
// ancestor=<image>`). A test that owns a unique image reads through it what
// the code under test created from that image, which carries none of this
// wrapper's labels. A failed listing is an error, never "none".
func (d *Docker) ContainersFromImage(ctx context.Context, image string) ([]string, error) {
	if image == "" {
		return nil, errors.New("container ancestor image is empty")
	}
	result, err := d.command(ctx, dockerCommandTimeout, DockerExecutable, "ps", "-a", "-q",
		dockerFilterFlag, "ancestor="+image)
	if err != nil {
		return nil, err
	}
	return strings.Fields(result.Stdout), nil
}

// ContainerRunning answers whether the named container's process is running.
// A container that exited answers false; an inspect that fails, an absent
// container included, is an error, so "not running" is never a guess.
func (d *Docker) ContainerRunning(ctx context.Context, name string) (bool, error) {
	if name == "" {
		return false, errors.New("container name is empty")
	}
	argv, err := inspectCommand(resourceContainer, "{{.State.Running}}", name)
	if err != nil {
		return false, err
	}
	result, err := d.command(ctx, dockerCommandTimeout, argv...)
	if err != nil {
		return false, err
	}
	state := strings.TrimSpace(result.Stdout)
	if state == "true" {
		return true, nil
	}
	if state == "false" {
		return false, nil
	}
	return false, errors.New("docker inspect answered no running state for " + name + ": " + strconv.Quote(state))
}
