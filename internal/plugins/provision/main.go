// Design: docs/architecture/cli/plugin-modes.md -- ze install remote

package provision

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rescueauth"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const flagSSHPasswordStdin = "--ssh-password-stdin"

// provisionFlags are the flags of one provisioning run.
type provisionFlags struct {
	iface         string
	network       string
	image         string
	sshUser       string
	passwordStdin bool
	address       string
	kernel        string
	initrd        string
	pxeDir        string
	ipxeDir       string
	reformat      string
}

func parseFlags(args []string) (*provisionFlags, error) {
	flags := &provisionFlags{}
	fs := flag.NewFlagSet("ze install remote", flag.ContinueOnError)
	// A flag parse error can include the value supplied as a password.
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	fs.StringVar(&flags.iface, "interface", "", "Network interface for provisioning")
	fs.StringVar(&flags.network, "network", "", "Provisioning network CIDR (e.g. 10.0.0.0/24)")
	fs.StringVar(&flags.image, "image", "", "Path to gokrazy disk image")
	fs.StringVar(&flags.sshUser, "ssh-username", "", "Admin username for installed target")
	fs.BoolVar(&flags.passwordStdin, "ssh-password-stdin", false, "Read the target admin password from standard input")
	fs.StringVar(&flags.address, "address", "", "Override server IP (default: first IPv4 on interface)")
	fs.StringVar(&flags.kernel, "kernel", "", "Path to installer kernel (staged to boot directory)")
	fs.StringVar(&flags.initrd, "initrd", "", "Path to installer initrd (staged to boot directory)")
	fs.StringVar(&flags.ipxeDir, "ipxe-dir", "", "Directory containing ipxe.pxe and ipxe.efi")
	fs.StringVar(&flags.pxeDir, "pxe-dir", defaultPXEDir, "PXE serve root, resolved against the working directory unless absolute: boot files served from <dir>/boot, TFTP from <dir>/tftp")
	fs.StringVar(&flags.reformat, installarg.Flag, "", "Answer when the target disk holds other data or an unusable persistent partition: accept, refuse, or ask (default: refuse)")
	for _, arg := range args {
		name, _, attached := strings.Cut(arg, "=")
		switch name {
		case "--ssh-password", "-ssh-password":
			return nil, passwordInputError("ze install remote does not accept --ssh-password", "Other users can see passwords in command arguments.")
		case flagSSHPasswordStdin, "-ssh-password-stdin":
			if attached {
				return nil, passwordInputError("--ssh-password-stdin takes no value", "Other users can see passwords in command arguments.")
			}
		}
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, opererr.New("invalid option for ze install remote",
			"Check the option names and supply a value for each option except --ssh-password-stdin.",
			"ze install remote --help")
	}
	if fs.NArg() != 0 {
		return nil, passwordInputError("ze install remote takes no positional arguments", "Other users can see passwords in command arguments.")
	}
	return flags, nil
}

// params answers what the flags alone decide of the generated configuration.
// Run adds the server address and the credentials it generates.
func (flags *provisionFlags) params() (configParams, error) {
	mode, err := installarg.ParseFlag(flags.reformat, installarg.DefaultPXE)
	if err != nil {
		return configParams{}, fmt.Errorf("--%s: %w", installarg.Flag, err)
	}
	bootDir, tftpDir := pxeDirs(flags.pxeDir)
	return configParams{
		iface:       flags.iface,
		network:     flags.network,
		image:       flags.image,
		sshUsername: flags.sshUser,
		reformat:    mode,
		bootDir:     bootDir,
		tftpDir:     tftpDir,
	}, nil
}

func Run(args []string) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		usage()
		return 0
	}

	flags, err := parseFlags(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			usage()
			return 0
		}
		writeProvisionError("", err)
		return 1
	}

	errs := validateFlags(flags.iface, flags.network, flags.image, flags.sshUser, flags.passwordStdin, flags.pxeDir)
	params, err := flags.params()
	if err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "error: %s\n", e)
		}
		return 1
	}

	serverIP, addedCIDR, ipErr := resolveOrConfigureIP(flags.iface, flags.address, flags.network)
	if addedCIDR != "" {
		defer cleanupAddress(flags.iface, addedCIDR)
	}
	if ipErr != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", ipErr)
		return 1
	}

	ipxeDir := flags.ipxeDir
	if ipxeDir == "" {
		ipxeDir = locateIPXEDir()
	}
	sc := stagingConfig{
		KernelPath: flags.kernel,
		InitrdPath: flags.initrd,
		IPXEDir:    ipxeDir,
		BootDir:    params.bootDir,
		TFTPDir:    params.tftpDir,
	}
	if stageErr := stageArtifacts(sc); stageErr != nil {
		writeProvisionError("staging: ", stageErr)
		return 1
	}

	if valErr := validateStaging(sc); valErr != nil {
		writeProvisionError("", valErr)
		return 1
	}

	hash, hashErr := hashPassword(os.Stdin, os.Stderr)
	if hashErr != nil {
		writeProvisionError("", hashErr)
		return 1
	}

	// The rescue credential is a dedicated random token, never the admin
	// password: it is published on the installer kernel cmdline over an
	// unauthenticated PXE network, so whatever it commits to is effectively
	// public. Losing it costs a rescue shell on a machine that already failed to
	// install; it must never cost the admin password.
	rescueToken, rescueAuthValue, rescueErr := rescueauth.NewValue()
	if rescueErr != nil {
		fmt.Fprintf(os.Stderr, "error: generating rescue token: %v\n", rescueErr)
		return 1
	}
	printRescueToken(os.Stderr, rescueToken)

	params.serverIP = serverIP
	params.sshPassHash = hash
	params.rescueAuth = rescueAuthValue
	params.bootScriptURL = "http://" + serverIP + "/install/boot/boot.ipxe"

	return forkAndServe(generateConfig(params))
}

func writeProvisionError(prefix string, err error) {
	// Flag and password refusals already carry a remedy. Staging can also
	// return a file error or a list of missing paths.
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		refusal = opererr.Wrap(err, "could not prepare the PXE boot files",
			"The target cannot boot until all required files are available.",
			"Check the paths and permissions for --kernel, --initrd, --ipxe-dir and --pxe-dir, then retry ze install remote.")
	}
	var out textbuf.Buffer
	out.Str("error: ").Str(prefix).Str(refusal.Error()).Byte('\n').StdErr() //nolint:errcheck // command diagnostic
}

type configParams struct {
	iface         string
	network       string
	image         string
	serverIP      string
	sshUsername   string
	sshPassHash   string
	rescueAuth    string
	reformat      installarg.Mode
	bootScriptURL string
	bootDir       string
	tftpDir       string
}

func generateConfig(p configParams) string {
	prefix, _ := netip.ParsePrefix(p.network)
	start, stop := dhcpRange(prefix, netip.MustParseAddr(p.serverIP))

	tftpRoot := p.tftpDir
	if tftpRoot == "" {
		tftpRoot = defaultTFTPDir
	}
	bootRoot := p.bootDir
	if bootRoot == "" {
		bootRoot = defaultBootDir
	}

	var b textbuf.Buffer

	b.Str("service {\n")

	b.Str("    dhcp-server {\n")
	b.Str("        enabled true;\n")
	b.Str("        listen-interface ")
	b.Str(p.iface)
	b.Str(";\n")
	b.Str("        shared-network install {\n")
	b.Str("            subnet ")
	b.Str(p.network)
	b.Str(" {\n")
	b.Str("                range pool1 {\n")
	b.Str("                    start ")
	b.Str(start.String())
	b.Str(";\n")
	b.Str("                    stop ")
	b.Str(stop.String())
	b.Str(";\n")
	b.Str("                }\n")
	b.Str("                default-router ")
	b.Str(p.serverIP)
	b.Str(";\n")
	b.Str("            }\n")
	b.Str("        }\n")
	b.Str("        pxe {\n")
	b.Str("            enabled true;\n")
	b.Str("            tftp-server ")
	b.Str(p.serverIP)
	b.Str(";\n")
	b.Str("            bootfile-bios ipxe.pxe;\n")
	b.Str("            bootfile-uefi ipxe.efi;\n")
	if p.bootScriptURL != "" {
		b.Str("            boot-script-url ")
		b.Str(p.bootScriptURL)
		b.Str(";\n")
	}
	b.Str("        }\n")
	b.Str("    }\n")

	b.Str("    tftp-server {\n")
	b.Str("        enabled true;\n")
	b.Str("        listen-interface ")
	b.Str(p.iface)
	b.Str(";\n")
	b.Str("        root-directory ")
	b.Str(tftpRoot)
	b.Str(";\n")
	b.Str("    }\n")

	b.Str("    image-server {\n")
	b.Str("        enabled true;\n")
	b.Str("        listen-interface ")
	b.Str(p.iface)
	b.Str(";\n")
	b.Str("        image-directory ")
	b.Str(dirOf(p.image))
	b.Str(";\n")
	b.Str("        boot-directory ")
	b.Str(bootRoot)
	b.Str(";\n")
	b.Str("        ssh-username ")
	b.Str(p.sshUsername)
	b.Str(";\n")
	b.Str("        ssh-password-hash \"")
	b.Str(p.sshPassHash)
	b.Str("\";\n")
	b.Str("        rescue-auth \"")
	b.Str(p.rescueAuth)
	b.Str("\";\n")
	b.Str("        reformat ")
	b.Str(p.reformat.String())
	b.Str(";\n")
	b.Str("    }\n")

	b.Str("}\n")

	return b.String()
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			return path[:i]
		}
	}
	return "."
}

func validateFlags(iface, network, image, sshUser string, passwordStdin bool, pxeDir string) []error {
	var errs []error

	if bootDir, tftpDir := pxeDirs(pxeDir); !safeConfigValue(bootDir) || !safeConfigValue(tftpDir) {
		// Name the resolved path, not just the flag: the default build/pxe is
		// resolved against the working directory, so an unsafe character can come
		// from the checkout path even when the operator passed no --pxe-dir.
		errs = append(errs, fmt.Errorf("--pxe-dir %q resolves to %q, which contains characters unsafe for the generated config (no spaces, ';', '{', '}'); run from a checkout path without them or pass --pxe-dir an absolute clean path", pxeDir, bootDir))
	}

	if iface == "" {
		errs = append(errs, errors.New("missing required flag: --interface"))
	} else if !safeConfigValue(iface) {
		errs = append(errs, errors.New("invalid interface name: contains forbidden characters"))
	}

	if network == "" {
		errs = append(errs, errors.New("missing required flag: --network"))
	} else {
		prefix, err := netip.ParsePrefix(network)
		if err != nil {
			errs = append(errs, fmt.Errorf("invalid --network: %w", err))
		} else {
			bits := prefix.Bits()
			if prefix.Addr().Is4() {
				if bits < 8 || bits > 30 {
					errs = append(errs, fmt.Errorf("invalid --network: prefix /%d out of range /8../30", bits))
				}
			}
		}
	}

	if image == "" {
		errs = append(errs, errors.New("missing required flag: --image"))
	} else {
		info, err := os.Stat(image)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("--image: %w", err))
		case !info.Mode().IsRegular():
			errs = append(errs, fmt.Errorf("--image: %s is not a regular file", image))
		case !safeConfigValue(dirOf(image)):
			errs = append(errs, errors.New("--image: directory path contains forbidden characters"))
		}
	}

	if sshUser == "" {
		errs = append(errs, errors.New("missing required flag: --ssh-username"))
	} else if !safeConfigValue(sshUser) {
		errs = append(errs, errors.New("invalid --ssh-username: contains forbidden characters"))
	}

	if !passwordStdin {
		errs = append(errs, passwordInputError("missing required flag: --ssh-password-stdin", "The target needs an administrator password."))
	}

	if iface != "" && safeConfigValue(iface) {
		_, err := net.InterfaceByName(iface)
		if err != nil {
			errs = append(errs, fmt.Errorf("--interface %s: %w", iface, err))
		}
	}

	return errs
}

func safeConfigValue(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		switch s[i] {
		case '{', '}', ';', '\n', '\r', '\t', ' ', 0:
			return false
		}
	}
	return true
}

func resolveServerIP(iface, override string) (string, error) {
	if override != "" {
		addr, err := netip.ParseAddr(override)
		if err != nil {
			return "", fmt.Errorf("invalid --address: %w", err)
		}
		if !addr.Is4() {
			return "", errors.New("--address must be IPv4")
		}
		return addr.String(), nil
	}

	ifi, err := net.InterfaceByName(iface)
	if err != nil {
		return "", fmt.Errorf("interface %s: %w", iface, err)
	}

	addrs, err := ifi.Addrs()
	if err != nil {
		return "", fmt.Errorf("interface %s addresses: %w", iface, err)
	}

	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 != nil {
			return ip4.String(), nil
		}
	}

	return "", fmt.Errorf("interface %s has no IPv4 address", iface)
}

// printRescueToken shows the operator the one-time rescue token. It is written
// to w (stderr) and never stored: only the salted argon2id of it reaches config
// or the kernel cmdline, so this is the only chance to record it.
func printRescueToken(w io.Writer, token string) {
	fmt.Fprintf(w, "\nrescue token: %s\n", token)                                                    //nolint:errcheck // console notice; a failed write must not abort provisioning
	fmt.Fprintf(w, "  needed to open a rescue shell if an install fails; not recoverable later\n\n") //nolint:errcheck // console notice
}

func dhcpRange(prefix netip.Prefix, serverIP netip.Addr) (start, stop netip.Addr) {
	masked := prefix.Masked()
	network := masked.Addr()
	bits := masked.Bits()

	hostBits := 32 - bits
	totalHosts := uint32(1) << hostBits

	networkU32 := addrToU32(network)
	firstHost := networkU32 + 1
	lastHost := networkU32 + totalHosts - 2
	serverU32 := addrToU32(serverIP)

	poolStart := firstHost
	if poolStart == serverU32 {
		poolStart++
	}

	poolStop := lastHost
	if poolStop == serverU32 {
		poolStop--
	}

	return u32ToAddr(poolStart), u32ToAddr(poolStop)
}

func addrToU32(a netip.Addr) uint32 {
	b := a.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func u32ToAddr(v uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{
		byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v),
	})
}

// withInstallLogDefaults raises the install servers to info-level logging for a
// provisioning session so the operator sees DHCP leases, TFTP/HTTP downloads,
// and the served image, unless they already chose a level. An explicit global
// ze.log is respected as-is; otherwise the three install subsystems default to
// info while everything else stays at the normal warn level.
func withInstallLogDefaults(environ []string) []string {
	if hasEnvKey(environ, "ze.log") {
		return environ
	}
	out := append([]string(nil), environ...)
	for _, kv := range []struct{ key, assign string }{
		{"ze.log.dhcpserver", "ze.log.dhcpserver=info"},
		{"ze.log.tftpserver", "ze.log.tftpserver=info"},
		{"ze.log.imageserver", "ze.log.imageserver=info"},
	} {
		if !hasEnvKey(out, kv.key) {
			out = append(out, kv.assign)
		}
	}
	return out
}

// hasEnvKey answers whether environ sets key under any spelling the env
// package reads as that key (ze.log, ze_log, ZE_LOG are one key). It asks
// env.Without, so the reading is the env package's own and cannot drift.
func hasEnvKey(environ []string, key string) bool {
	return len(env.Without(environ, key)) != len(environ)
}

func forkAndServe(config string) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot find own binary: %v\n", err)
		return 1
	}

	ctx := context.Background()
	cmd := exec.CommandContext(ctx, self, "-") // #nosec G204 - self is our own binary
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = withInstallLogDefaults(os.Environ())

	stdin, pipeErr := cmd.StdinPipe()
	if pipeErr != nil {
		fmt.Fprintf(os.Stderr, "error: creating stdin pipe: %v\n", pipeErr)
		return 1
	}

	if startErr := cmd.Start(); startErr != nil {
		fmt.Fprintf(os.Stderr, "error: starting ze: %v\n", startErr)
		return 1
	}

	if _, writeErr := stdin.Write([]byte(config)); writeErr != nil {
		fmt.Fprintf(os.Stderr, "error: writing config to ze: %v\n", writeErr)
		killAndWait(cmd)
		return 1
	}
	if _, writeErr := stdin.Write([]byte{0}); writeErr != nil {
		fmt.Fprintf(os.Stderr, "error: writing config sentinel: %v\n", writeErr)
		killAndWait(cmd)
		return 1
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		sig := <-sigCh
		if closeErr := stdin.Close(); closeErr != nil {
			fmt.Fprintf(os.Stderr, "warning: closing stdin pipe: %v\n", closeErr)
		}
		if sigErr := cmd.Process.Signal(sig); sigErr != nil {
			fmt.Fprintf(os.Stderr, "warning: forwarding signal: %v\n", sigErr)
		}
	}()

	if waitErr := cmd.Wait(); waitErr != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](waitErr); ok {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "error: ze exited: %v\n", waitErr)
		return 1
	}

	return 0
}

func killAndWait(cmd *exec.Cmd) {
	if killErr := cmd.Process.Kill(); killErr != nil {
		fmt.Fprintf(os.Stderr, "warning: killing ze: %v\n", killErr)
	}
	if waitErr := cmd.Wait(); waitErr != nil {
		fmt.Fprintf(os.Stderr, "warning: waiting for ze: %v\n", waitErr)
	}
}

func usage() {
	p := helpfmt.Page{
		Command:   "ze install remote",
		ShortHelp: "Start DHCP+PXE, TFTP, and HTTP provisioning servers (requires root)",
		Usage:     []string{"ze install remote --interface <name> --network <cidr> --image <path> --ssh-username <user> --ssh-password-stdin"},
		Sections: []helpfmt.HelpSection{
			{Title: "Required flags", Entries: []helpfmt.HelpEntry{
				{Name: "--interface", Desc: "Network interface for provisioning"},
				{Name: "--network", Desc: "Provisioning network CIDR (e.g. 10.0.0.0/24)"},
				{Name: "--image", Desc: "Path to gokrazy disk image"},
				{Name: "--ssh-username", Desc: "Admin username for installed target"},
				{Name: flagSSHPasswordStdin, Desc: "Read one admin password from standard input (1 to 72 bytes). Terminal input is hidden."},
			}},
			{Title: "Optional flags", Entries: []helpfmt.HelpEntry{
				{Name: "--address", Desc: "Override server IP (default: first IPv4 on --interface)"},
				{Name: "--kernel", Desc: "Path to installer kernel (copied to boot directory)"},
				{Name: "--initrd", Desc: "Path to installer initrd (copied to boot directory)"},
				{Name: "--ipxe-dir", Desc: "Source directory for ipxe.pxe and ipxe.efi. Existing TFTP files take precedence."},
				{Name: "--reformat", Desc: "What the installer does when the target disk holds other data or an unusable persistent partition: accept erases it, refuse stops, ask prompts on the target's console (default: refuse)"},
				{Name: "--pxe-dir", Desc: "Serve boot files from <dir>/boot and TFTP files from <dir>/tftp. The default is build/pxe under the working directory."},
			}},
		},
		Examples: []string{
			"ze install remote --interface eth0 --network 10.0.0.0/24 --image router.img --ssh-username admin --ssh-password-stdin --ipxe-dir ./ipxe",
		},
	}
	p.WriteErr()
}
