// Design: docs/architecture/appliance/builder.md -- per-appliance image signing key management.
// Related: statement.go, cmd_sign.go, main.go, register.go.

package appliance

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

func runKey(args []string) int {
	if len(args) == 0 {
		keyUsage()
		return exitError
	}

	action := args[0]
	rest := args[1:]
	switch action {
	case "generate":
		return runKeyGenerate(rest)
	case "show":
		return runKeyShow(rest)
	case verbHelp, "-h", flagHelpLong:
		keyUsage()
		return exitOK
	default:
		fmt.Fprintln(os.Stderr, opererr.New(
			"Unknown appliance key action "+action,
			"The first token after `appliance key` must be an action keyword (generate or show)",
			kernelbuilder.HostDriver+" appliance key generate <name>",
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}
}

func keyUsage() {
	var tb textbuf.Buffer
	tb.Str("Usage:\n").
		Str("  ").Str(kernelbuilder.HostDriver).Str(" appliance key generate [--rotate] [--agent-key <pubkey>] <name>\n").
		Str("  ").Str(kernelbuilder.HostDriver).Str(" appliance key show <name>\n")
	tb.StdErr() //nolint:errcheck // usage text
}

func runKeyGenerate(args []string) int {
	fs := flag.NewFlagSet("appliance key generate", flag.ContinueOnError)
	rotateFlag := fs.Bool("rotate", false, "Append new signing key while keeping existing trusted public keys")
	agentKeyFlag := fs.String("agent-key", "", "OpenSSH ecdsa-sha2-nistp384 or ssh-mldsa-87 public key line held in an SSH agent")

	fs.Usage = func() {
		textbuf.New().Str("Usage: ").Str(kernelbuilder.HostDriver).
			Str(" appliance key generate [--rotate] [--agent-key <pubkey>] <name>\n\nOptions:\n").StdErr() //nolint:errcheck // usage text
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, opererr.New(
			"Appliance key generate requires exactly one appliance name",
			"Specify which appliance instance should receive the signing key",
			kernelbuilder.HostDriver+" appliance key generate <name>",
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}

	name := fs.Arg(0)
	if strings.HasPrefix(name, "-") {
		fmt.Fprintln(os.Stderr, opererr.New(
			"Unexpected option token "+name+" where an appliance name was expected",
			"Options must precede the appliance name",
			kernelbuilder.HostDriver+" appliance key generate <name>",
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}

	dir := getBaseDir()
	if _, err := os.Stat(ConfigPath(dir, name)); err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err,
			"Appliance "+name+" not found in "+dir,
			"Initialize the appliance before managing its image signing key",
			kernelbuilder.HostDriver+" appliance init "+name,
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}

	if err := os.MkdirAll(SecretsDir(dir, name), secretsDirPerm); err != nil {
		textbuf.New().Str("error: create secrets dir: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	var pub updatesig.PublicKey
	var err error
	if *agentKeyFlag == "" {
		var passphrase []byte
		if isEncrypted(dir, name) {
			passphrase, _, err = ResolvePassphrase(nil)
			if err != nil {
				textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
				return exitError
			}
			defer ZeroBytes(passphrase)
		}
		pub, err = generateInstanceSigningKey(dir, name, passphrase, *rotateFlag)
	} else {
		pub, err = configureAgentSigningKey(dir, name, *agentKeyFlag, *rotateFlag)
	}
	if err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	textbuf.New().Str(pub.Fingerprint()).Byte(' ').Str(pub.AuthorizedKey()).Byte('\n').StdOut() //nolint:errcheck // CLI output
	return exitOK
}

func runKeyShow(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, opererr.New(
			"Appliance key show requires exactly one appliance name",
			"Specify which appliance instance's trusted public keys to display",
			kernelbuilder.HostDriver+" appliance key show <name>",
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}

	name := args[0]
	if strings.HasPrefix(name, "-") {
		fmt.Fprintln(os.Stderr, opererr.New(
			"Unexpected option token "+name+" where an appliance name was expected",
			"Appliance key show takes only the appliance name",
			kernelbuilder.HostDriver+" appliance key show <name>",
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}

	dir := getBaseDir()
	if _, err := os.Stat(ConfigPath(dir, name)); err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err,
			"Appliance "+name+" not found in "+dir,
			"Initialize the appliance before inspecting its signing key",
			kernelbuilder.HostDriver+" appliance init "+name,
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}

	keys, err := loadTrustedImageKeys(AppliancePath(dir, name), name)
	if err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	var out textbuf.Buffer
	for _, k := range keys {
		out.Str(k.Fingerprint()).Byte(' ').Str(k.AuthorizedKey()).Byte('\n')
	}
	out.StdOut() //nolint:errcheck // CLI output
	return exitOK
}
