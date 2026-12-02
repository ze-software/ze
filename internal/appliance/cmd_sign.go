// Design: docs/architecture/appliance/builder.md -- signing Ze binaries and appliance disk images.
// Related: statement.go, sbom.go, cmd_key.go, main.go, register.go.

package appliance

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

func runSign(args []string) int {
	if len(args) == 0 {
		signUsage()
		return exitError
	}

	action := args[0]
	rest := args[1:]
	switch action {
	case "binary":
		return runSignBinary(rest)
	case "image":
		return runSignImage(rest)
	case verbHelp, "-h", flagHelpLong:
		signUsage()
		return exitOK
	default:
		fmt.Fprintln(os.Stderr, opererr.New(
			"Unknown appliance sign target "+action,
			"The first token after `appliance sign` must be `binary` or `image`",
			kernelbuilder.HostDriver+" appliance sign binary <path> version <v>",
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}
}

func signUsage() {
	var tb textbuf.Buffer
	tb.Str("Usage:\n").
		Str("  ").Str(kernelbuilder.HostDriver).Str(" appliance sign binary <path> version <v> [os <os>] [arch <arch>] [flavor <flavor>] [minimum-version <mv>] [key <keyfile>] [agent <pubkey-or-fingerprint>]\n").
		Str("  ").Str(kernelbuilder.HostDriver).Str(" appliance sign image <name> <image-path> [version <v>]\n")
	tb.StdErr() //nolint:errcheck // usage text
}

type signBinaryOptions struct {
	path           string
	version        string
	targetOS       string
	targetArch     string
	flavor         string
	minimumVersion string
	keyFile        string
	agentSelector  string
	useAgent       bool
}

func parseSignBinaryArgs(args []string) (signBinaryOptions, error) {
	const fix = "ze appliance sign binary <path> version <v>"
	if len(args) == 0 {
		return signBinaryOptions{}, opererr.New(
			"Missing binary path to sign",
			"Specify the binary path and release version",
			fix,
		)
	}
	if strings.HasPrefix(args[0], "-") {
		return signBinaryOptions{}, opererr.New(
			"Unexpected option token "+args[0]+" where a binary path was expected",
			"Use keyword-value pairs (version, os, arch, flavor, minimum-version, key, agent) instead of flags",
			fix,
		)
	}

	opts := signBinaryOptions{
		path:       args[0],
		targetOS:   runtime.GOOS,
		targetArch: runtime.GOARCH,
		flavor:     updatesig.FlavorDistro,
	}

	seen := make(map[string]bool)
	for i := 1; i < len(args); i += 2 {
		kw := args[i]
		if strings.HasPrefix(kw, "-") {
			return signBinaryOptions{}, opererr.New(
				"Unexpected option token "+kw,
				"Use keyword-value pairs (version, os, arch, flavor, minimum-version, key, agent) instead of flags",
				fix,
			)
		}
		if i+1 >= len(args) {
			return signBinaryOptions{}, opererr.New(
				"Missing value after keyword "+kw,
				"Every keyword in `appliance sign binary` takes one value",
				fix,
			)
		}
		val := args[i+1]
		if strings.HasPrefix(val, "-") {
			return signBinaryOptions{}, opererr.New(
				"Unexpected option token "+val+" after keyword "+kw,
				"A value must not begin with a dash",
				fix,
			)
		}
		if seen[kw] {
			return signBinaryOptions{}, opererr.New(
				"Duplicate keyword "+kw,
				"Specify each signing attribute at most once",
				fix,
			)
		}
		seen[kw] = true

		switch kw {
		case "version":
			opts.version = val
		case "os":
			opts.targetOS = val
		case "arch":
			opts.targetArch = val
		case "flavor":
			opts.flavor = val
		case "minimum-version":
			opts.minimumVersion = val
		case "key":
			opts.keyFile = val
		case "agent":
			opts.agentSelector = val
			opts.useAgent = true
		default:
			return signBinaryOptions{}, opererr.New(
				"Unknown keyword "+kw,
				"Allowed keywords are version, os, arch, flavor, minimum-version, key, and agent",
				fix,
			)
		}
	}

	if opts.version == "" {
		return signBinaryOptions{}, opererr.New(
			"Missing required keyword `version`",
			"Every signed binary statement must bind the release version",
			fix,
		)
	}
	if opts.keyFile != "" && opts.useAgent {
		return signBinaryOptions{}, opererr.New(
			"Cannot specify both `key` and `agent`",
			"Choose either a local private key file or an SSH agent key",
			fix,
		)
	}
	if opts.flavor != updatesig.FlavorDistro && opts.flavor != updatesig.FlavorAppliance {
		return signBinaryOptions{}, opererr.New(
			"Unsupported flavor "+opts.flavor,
			"Allowed binary flavors are distro and appliance",
			fix,
		)
	}
	return opts, nil
}

func runSignBinary(args []string) int {
	opts, err := parseSignBinaryArgs(args)
	if err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	f, err := os.Open(opts.path) //nolint:gosec // operator-provided binary path to hash
	if err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err,
			"Cannot open binary "+opts.path,
			"The binary must exist and be readable before signing",
			"ze appliance sign binary <path> version "+opts.version,
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}
	digest, hashErr := hashReader(f)
	closeErr := f.Close()
	if hashErr != nil {
		textbuf.New().Str("error: hash binary ").Str(opts.path).Str(": ").Err(hashErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	if closeErr != nil {
		textbuf.New().Str("error: close binary ").Str(opts.path).Str(": ").Err(closeErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	signer, cleanup, err := loadBinarySigner(opts)
	if err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	defer cleanup()

	stmt := updatesig.BinaryStatement{
		Format:         updatesig.FormatBinary,
		Version:        opts.version,
		OS:             opts.targetOS,
		Arch:           opts.targetArch,
		Flavor:         opts.flavor,
		SHA256:         digest.SHA256,
		Size:           digest.Size,
		MinimumVersion: opts.minimumVersion,
		Issued:         imageSignNowFn().UTC(),
	}

	rawStmt, err := json.MarshalIndent(stmt, "", "  ")
	if err != nil {
		textbuf.New().Str("error: marshal binary statement: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	rawStmt = append(rawStmt, '\n')

	if _, err := updatesig.ParseBinaryStatement(rawStmt); err != nil {
		textbuf.New().Str("error: validate binary statement: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	sigArmor, err := updatesig.SignWith(rawStmt, updatesig.NamespaceBinary, signer.pub, signer.signFn)
	if err != nil {
		textbuf.New().Str("error: sign binary statement: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	stmtPath := opts.path + statementSuffix
	sigPath := opts.path + signatureSuffix
	if err := writeFileAtomic(stmtPath, rawStmt, 0o644); err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	if err := writeFileAtomic(sigPath, sigArmor, 0o644); err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	textbuf.New().Str("signed ").Str(opts.path).Str(" (").Str(signer.pub.Fingerprint()).
		Str(") -> ").Str(stmtPath).Str(", ").Str(sigPath).Byte('\n').StdOut() //nolint:errcheck // CLI output
	return exitOK
}

func loadBinarySigner(opts signBinaryOptions) (imageSigner, func(), error) {
	noop := func() {}
	if opts.keyFile != "" {
		raw, err := cliio.ReadFile(opts.keyFile) // "-" reads stdin
		if err != nil {
			return imageSigner{}, noop, opererr.Wrap(err,
				"Cannot read signing key "+opts.keyFile,
				"Provide a readable unencrypted Ed25519 private key file, or sign through an SSH agent",
				"ze appliance sign binary "+opts.path+" version "+opts.version+" key <keyfile>",
			)
		}
		priv, parseErr := parsePrivateKeyBytes(raw)
		ZeroBytes(raw)
		if parseErr != nil {
			return imageSigner{}, noop, opererr.Wrap(parseErr,
				"Invalid signing key "+opts.keyFile,
				"Only ssh-ed25519 private keys are accepted for Ze update signatures",
				"ssh-keygen -t ed25519 -N \"\" -f <keyfile>",
			)
		}
		edPub, ok := priv.Public().(ed25519.PublicKey)
		if !ok {
			ZeroBytes(priv)
			return imageSigner{}, noop, errors.New("private key did not yield an Ed25519 public key")
		}
		pub, err := updatesig.PublicKeyFromEd25519(edPub, "")
		if err != nil {
			ZeroBytes(priv)
			return imageSigner{}, noop, err
		}
		return imageSigner{
			pub: pub,
			signFn: func(preimage []byte) ([]byte, error) {
				return ed25519.Sign(priv, preimage), nil
			},
		}, func() { ZeroBytes(priv) }, nil
	}

	selector := opts.agentSelector
	if selector == "auto" || selector == "default" {
		selector = ""
	}
	return connectSSHAgent(selector, nil)
}

func runSignImage(args []string) int {
	const fix = "ze appliance sign image <name> <image-path>"
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, opererr.New(
			"Appliance sign image requires <name> and <image-path>",
			"Specify the appliance instance name and disk image file to sign",
			fix,
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}
	name := args[0]
	imgPath := args[1]
	if strings.HasPrefix(name, "-") {
		fmt.Fprintln(os.Stderr, opererr.New(
			"Unexpected option token "+name+" where an appliance name was expected",
			"Supply the appliance name and image path without flags",
			fix,
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}
	if strings.HasPrefix(imgPath, "-") {
		fmt.Fprintln(os.Stderr, opererr.New(
			"Unexpected option token "+imgPath+" where an image path was expected",
			"Supply the image path without flags",
			fix,
		)) //nolint:errcheck // CLI diagnostic
		return exitError
	}

	var versionOverride string
	for i := 2; i < len(args); i += 2 {
		kw := args[i]
		if strings.HasPrefix(kw, "-") {
			fmt.Fprintln(os.Stderr, opererr.New(
				"Unexpected option token "+kw,
				"Use keyword-value pairs (version <v>) instead of flags",
				fix,
			)) //nolint:errcheck // CLI diagnostic
			return exitError
		}
		if i+1 >= len(args) {
			fmt.Fprintln(os.Stderr, opererr.New(
				"Missing value after keyword "+kw,
				"Every keyword takes one value",
				fix,
			)) //nolint:errcheck // CLI diagnostic
			return exitError
		}
		val := args[i+1]
		if strings.HasPrefix(val, "-") {
			fmt.Fprintln(os.Stderr, opererr.New(
				"Unexpected option token "+val+" after keyword "+kw,
				"A value must not begin with a dash",
				fix,
			)) //nolint:errcheck // CLI diagnostic
			return exitError
		}
		switch kw {
		case "version":
			if versionOverride != "" {
				fmt.Fprintln(os.Stderr, opererr.New(
					"Duplicate keyword version",
					"Specify version at most once",
					fix,
				)) //nolint:errcheck // CLI diagnostic
				return exitError
			}
			versionOverride = val
		default:
			fmt.Fprintln(os.Stderr, opererr.New(
				"Unknown keyword "+kw,
				"Only optional keyword `version` is accepted by `appliance sign image`",
				fix,
			)) //nolint:errcheck // CLI diagnostic
			return exitError
		}
	}

	dir := getBaseDir()
	cfg, err := LoadConfig(ConfigPath(dir, name))
	if err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	var passphrase []byte
	keyPath := secretFilePath(dir, name, imageSigningKeyFile)
	if _, statErr := os.Stat(keyPath); statErr == nil {
		if isEncrypted(dir, name) {
			var resolveErr error
			passphrase, _, resolveErr = ResolvePassphrase(nil)
			if resolveErr != nil {
				textbuf.New().Str("error: ").Err(resolveErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
				return exitError
			}
			defer ZeroBytes(passphrase)
		}
	}

	signer, cleanup, err := loadInstanceSigner(dir, name, passphrase)
	if err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	defer cleanup()

	binaries, zeVersion, kernelVersion, err := inspectImageForSBOM(imgPath)
	if err != nil {
		textbuf.New().Str("error: inspect image ").Str(imgPath).Str(": ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	if versionOverride != "" {
		zeVersion = versionOverride
	}

	sbomPath := imgPath + sbomSuffix
	sbom, sbomErr := hashExistingSBOM(sbomPath)
	if sbomErr != nil {
		if !errors.Is(sbomErr, fs.ErrNotExist) {
			textbuf.New().Str("error: read SBOM ").Str(sbomPath).Str(": ").Err(sbomErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
			return exitError
		}
		sbom, sbomErr = writeImageSBOM(sbomPath, filepath.Base(imgPath), cfg.Image.Arch, binaries, kernelVersion)
		if sbomErr != nil {
			textbuf.New().Str("error: write SBOM ").Str(sbomPath).Str(": ").Err(sbomErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
			return exitError
		}
	}

	stmt, err := writeImageStatement(AppliancePath(dir, name), name, cfg.Image.Arch, imgPath, zeVersion, sbom, signer)
	if err != nil {
		textbuf.New().Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	textbuf.New().Str("signed ").Str(imgPath).Str(" for ").Str(name).
		Str(" (").Str(signer.pub.Fingerprint()).Str(", issued ").
		Str(stmt.Issued.Format("2006-01-02T15:04:05Z")).Str(")\n").StdOut() //nolint:errcheck // CLI output
	return exitOK
}
