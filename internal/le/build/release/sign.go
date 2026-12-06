// Design: docs/architecture/appliance/release-build.md -- GPG checksum/RPM signing and SSHSIG update statement signing.
// Related: build.go -- invokes CheckSigningKey, EmitUpdateStatements, and SignChecksums during local release builds (AC-18, AC-57, R-10).
package buildrelease

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh/agent"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

const (
	gpgProgram  = "gpg"
	gpgvProgram = "gpgv"

	artifactKindUpdateStatement    = "update-statement"
	artifactKindUpdateStatementSig = "update-statement-sig"

	updateStatementSuffix    = ".ze-update.json"
	updateStatementSigSuffix = ".ze-update.json.sig"

	pgpArmorPublicKeyHeader = "-----BEGIN PGP PUBLIC KEY BLOCK-----"
	pgpArmorPublicKeyFooter = "-----END PGP PUBLIC KEY BLOCK-----"

	gpgCardFix    = "gpg --card-status && gpg --list-secret-keys"
	sshAddFix     = "ssh-add -l"
	signErrPrefix = "cannot sign "
)

// GPGSigner abstracts OpenPGP detached signing so release builds use the
// maintainer's hardware GPG key in production (never reading private key
// files from disk) and deterministic fake signers in unit tests (AC-18, R-10).
type GPGSigner interface {
	CheckSigningKey(ctx context.Context) error
	DetachSignArmor(ctx context.Context, inputPath, sigPath string) error
	DetachSignBinary(ctx context.Context, payload []byte) ([]byte, error)
}

// ExecGPGSigner signs artifacts by invoking the local gpg binary, delegating
// private key custody to gpg-agent and the maintainer's hardware key.
type ExecGPGSigner struct {
	Program string
	KeyID   string
	HomeDir string
}

// NewExecGPGSigner returns a GPGSigner that invokes gpg using keyID (or the
// default secret key in the active keyring when keyID is empty).
func NewExecGPGSigner(keyID string) *ExecGPGSigner {
	return &ExecGPGSigner{
		Program: gpgProgram,
		KeyID:   keyID,
	}
}

func (s *ExecGPGSigner) program() string {
	if s.Program != "" {
		return s.Program
	}
	return gpgProgram
}

func (s *ExecGPGSigner) baseArgs() []string {
	var args []string
	if s.HomeDir != "" {
		args = append(args, "--homedir", s.HomeDir)
	}
	return args
}

// CheckSigningKey verifies that gpg can see at least one secret signing key
// before any release build work starts (R-10).
func (s *ExecGPGSigner) CheckSigningKey(ctx context.Context) error {
	args := append(s.baseArgs(), "--batch", "--list-secret-keys", "--with-colons")
	if s.KeyID != "" {
		args = append(args, s.KeyID)
	}
	cmd := exec.CommandContext(ctx, s.program(), args...) //nolint:gosec // fixed gpg invocation with optional configured key ID
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return opererr.Wrap(
			cause,
			"GPG signing key check failed before release build",
			"Local release builds require a reachable GPG signing key (hardware token or gpg-agent) to sign checksums.txt and RPM packages.",
			gpgCardFix,
		)
	}
	if !hasGPGSecretKeyRecord(stdout.String()) {
		return opererr.New(
			"no GPG secret signing key is available",
			"Attach the release hardware key or configure your GPG keyring before building a release.",
			gpgCardFix,
		)
	}
	return nil
}

// DetachSignArmor writes an ASCII-armored detached OpenPGP signature over
// inputPath atomically to sigPath.
func (s *ExecGPGSigner) DetachSignArmor(ctx context.Context, inputPath, sigPath string) error {
	payload, err := os.ReadFile(inputPath) //nolint:gosec // caller supplies built artifact path
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot read "+inputPath+" for GPG signing",
			"GPG signing requires reading the built release file.",
			"verify "+inputPath+" exists and is readable",
		)
	}
	sigBytes, err := s.runDetachSign(ctx, payload, true)
	if err != nil {
		return err
	}
	if err := writeFileAtomically(sigPath, func(w io.Writer) error {
		_, writeErr := w.Write(sigBytes)
		return writeErr
	}); err != nil {
		return opererr.Wrap(
			err,
			"cannot write GPG signature "+sigPath,
			"Release builds write checksums.txt.asc atomically beside checksums.txt.",
			"check write permissions on "+filepath.Dir(sigPath),
		)
	}
	return nil
}

// DetachSignBinary returns raw binary OpenPGP detached signature bytes over
// payload (matching nFPM's RPM SignFn callback contract).
func (s *ExecGPGSigner) DetachSignBinary(ctx context.Context, payload []byte) ([]byte, error) {
	return s.runDetachSign(ctx, payload, false)
}

func (s *ExecGPGSigner) runDetachSign(ctx context.Context, payload []byte, armor bool) ([]byte, error) {
	args := append(s.baseArgs(), "--batch", "--yes", "--detach-sign")
	if armor {
		args = append(args, "--armor")
	}
	if s.KeyID != "" {
		args = append(args, "--local-user", s.KeyID)
	}
	args = append(args, "--output", "-")

	cmd := exec.CommandContext(ctx, s.program(), args...) //nolint:gosec // fixed gpg detached-sign invocation
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return nil, opererr.Wrap(
			cause,
			"GPG detached signing failed",
			"Ensure the release signing key is unlocked and reachable through gpg-agent.",
			gpgCardFix,
		)
	}
	if stdout.Len() == 0 {
		return nil, opererr.New(
			"GPG detached signing produced an empty signature",
			"gpg exited without writing signature bytes to stdout.",
			gpgCardFix,
		)
	}
	return stdout.Bytes(), nil
}

func hasGPGSecretKeyRecord(colonOutput string) bool {
	for line := range strings.SplitSeq(colonOutput, "\n") {
		if strings.HasPrefix(line, "sec:") {
			return true
		}
		if strings.HasPrefix(line, "ssb:") {
			return true
		}
	}
	return false
}

// SignDetachedASCII writes a detached ASCII-armored GPG signature for filePath
// atomically to sigPath using signer.
func SignDetachedASCII(ctx context.Context, signer GPGSigner, filePath, sigPath string) error {
	if signer == nil {
		return opererr.New(
			signErrPrefix+filepath.Base(filePath)+": GPG signer is nil",
			"Local release builds require a configured GPG signer for detached release signatures.",
			gpgCardFix,
		)
	}
	if strings.TrimSpace(filePath) == "" {
		return opererr.New(
			signErrPrefix+"release file: input path is empty",
			"Detached GPG signing requires a built release file path.",
			targetsCommand,
		)
	}
	if strings.TrimSpace(sigPath) == "" {
		return opererr.New(
			signErrPrefix+filepath.Base(filePath)+": signature output path is empty",
			"Detached GPG signing requires an output signature path.",
			targetsCommand,
		)
	}
	return signer.DetachSignArmor(ctx, filePath, sigPath)
}

// SignChecksums creates a detached ASCII-armored GPG signature beside
// checksumsPath (checksums.txt.asc) using signer (AC-18).
func SignChecksums(ctx context.Context, signer GPGSigner, checksumsPath string) (string, error) {
	if signer == nil {
		return "", opererr.New(
			signErrPrefix+ChecksumsFile+": GPG signer is nil",
			"Local release builds require a configured GPG signer for checksums.txt.asc.",
			gpgCardFix,
		)
	}
	if strings.TrimSpace(checksumsPath) == "" {
		return "", opererr.New(
			signErrPrefix+"checksums: checksums path is empty",
			"A checksums.txt path is required before creating checksums.txt.asc.",
			targetsCommand,
		)
	}
	sigPath := checksumsPath + ".asc"
	if err := SignDetachedASCII(ctx, signer, checksumsPath, sigPath); err != nil {
		return "", err
	}
	return sigPath, nil
}

// VerifyChecksumsSignature verifies detached signature sigPath over
// checksumsPath using the OpenPGP public key at keyPath via gpgv (AC-18).
// Both ASCII-armored (.asc) and binary OpenPGP public keys are accepted.
func VerifyChecksumsSignature(ctx context.Context, keyPath, sigPath, checksumsPath string) error {
	keyData, err := os.ReadFile(keyPath) //nolint:gosec // caller supplies public key path
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot read release public key "+keyPath,
			"Verifying checksums.txt.asc requires the OpenPGP release public key.",
			"verify "+keyPath+" exists and is readable",
		)
	}
	keyringBytes, err := decodeOpenPGPKeyring(keyData)
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot decode OpenPGP public key "+keyPath,
			"The release public key must be a valid ASCII-armored or binary OpenPGP key.",
			"gpg --show-keys "+keyPath,
		)
	}

	tmpDir, err := os.MkdirTemp("", "ze-gpgv-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir) //nolint:errcheck // temporary verification keyring directory

	keyringPath := filepath.Join(tmpDir, "ze-release.gpg")
	if err := os.WriteFile(keyringPath, keyringBytes, 0o600); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, gpgvProgram, "--keyring", keyringPath, sigPath, checksumsPath) //nolint:gosec // fixed gpgv invocation with validated paths
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		var fix textbuf.Buffer
		fix.Str("gpgv --keyring ").Str(keyPath).Byte(' ').Str(sigPath).Byte(' ').Str(checksumsPath)
		return opererr.Wrap(
			cause,
			"GPG signature verification failed for "+checksumsPath,
			"The signature "+sigPath+" did not verify against public key "+keyPath+".",
			fix.String(),
		)
	}
	return nil
}

// decodeOpenPGPKeyring strips OpenPGP ASCII armor when present and returns
// binary OpenPGP packet bytes suitable for `gpgv --keyring`.
func decodeOpenPGPKeyring(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("public key is empty")
	}
	_, afterHeader, isArmored := strings.Cut(string(raw), pgpArmorPublicKeyHeader)
	if isArmored {
		return decodeArmoredOpenPGP(afterHeader)
	}
	return raw, nil
}

func decodeArmoredOpenPGP(afterHeader string) ([]byte, error) {
	body, _, foundFooter := strings.Cut(afterHeader, pgpArmorPublicKeyFooter)
	if !foundFooter {
		return nil, errors.New("missing PGP public key armor footer")
	}

	// RFC 4880: armor headers are separated from the base64 body by a blank line.
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	inBody := false
	var b64 textbuf.Buffer
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inBody {
			if trimmed == "" {
				inBody = true
			}
			continue
		}
		if trimmed == "" {
			continue
		}
		// RFC 4880 CRC24 checksum line begins with '='.
		if strings.HasPrefix(trimmed, "=") {
			break
		}
		b64.Str(trimmed)
	}
	if b64.Len() == 0 {
		return nil, errors.New("armored PGP public key contains no base64 payload")
	}
	decoded, err := base64.StdEncoding.DecodeString(b64.String())
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

// UpdateStatementName returns the official AC-57 signed update statement
// filename for tag and target: ze_<T>_<os>_<arch>.ze-update.json.
func UpdateStatementName(tag string, target Target) string {
	var tb textbuf.Buffer
	tb.Str("ze_").Str(tag).Byte('_').Str(target.OS).Byte('_').Str(target.Arch).Str(updateStatementSuffix)
	return tb.String()
}

// UpdateStatementSigName returns the armored SSHSIG signature filename beside
// UpdateStatementName: ze_<T>_<os>_<arch>.ze-update.json.sig.
func UpdateStatementSigName(tag string, target Target) string {
	var tb textbuf.Buffer
	tb.Str("ze_").Str(tag).Byte('_').Str(target.OS).Byte('_').Str(target.Arch).Str(updateStatementSigSuffix)
	return tb.String()
}

// UpdateSigner abstracts OpenSSH SSHSIG signing for AC-57 official
// binary update statements. Production builds use SSHAgentUpdateSigner so
// private keys never touch disk; unit tests supply an in-memory signer.
type UpdateSigner interface {
	CheckKey(ctx context.Context) (updatesig.PublicKey, error)
	SignStatement(ctx context.Context, statementBytes []byte) ([]byte, error)
}

// SSHAgentUpdateSigner signs AC-57 update statements through an active SSH
// agent over SSH_AUTH_SOCK (or an explicit SocketPath) using a supported
// signing key (ecdsa-sha2-nistp384 or ssh-mldsa-87) under
// updatesig.NamespaceBinary.
type SSHAgentUpdateSigner struct {
	SocketPath  string
	KeySelector string
	AllowedKeys []updatesig.PublicKey
}

// NewSSHAgentUpdateSigner constructs an UpdateSigner backed by SSH_AUTH_SOCK.
func NewSSHAgentUpdateSigner(keySelector string, allowed []updatesig.PublicKey) *SSHAgentUpdateSigner {
	return &SSHAgentUpdateSigner{
		KeySelector: keySelector,
		AllowedKeys: slices.Clone(allowed),
	}
}

// CheckKey connects to the SSH agent and verifies an eligible signing key
// (ecdsa-sha2-nistp384 or ssh-mldsa-87) is loaded (R-10, AC-57).
func (s *SSHAgentUpdateSigner) CheckKey(ctx context.Context) (updatesig.PublicKey, error) {
	_, pub, cleanup, err := s.dialAgent(ctx)
	if err != nil {
		return updatesig.PublicKey{}, err
	}
	cleanup()
	return pub, nil
}

// SignStatement signs exact statementBytes under updatesig.NamespaceBinary
// via the SSH agent and returns the armored OpenSSH SSHSIG blob (AC-57).
func (s *SSHAgentUpdateSigner) SignStatement(ctx context.Context, statementBytes []byte) ([]byte, error) {
	signFn, pub, cleanup, err := s.dialAgent(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	sig, err := updatesig.SignWith(statementBytes, updatesig.NamespaceBinary, pub, signFn)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot sign release update statement through SSH agent",
			"Ensure the "+updatesig.SupportedKeyTypesSummary+" release signing key is unlocked in your SSH agent.",
			sshAddFix,
		)
	}
	return sig, nil
}

func (s *SSHAgentUpdateSigner) dialAgent(ctx context.Context) (updatesig.SignFunc, updatesig.PublicKey, func(), error) {
	noop := func() {}
	sock := s.SocketPath
	if sock == "" {
		sock = os.Getenv("SSH_AUTH_SOCK")
	}
	if sock == "" {
		return nil, updatesig.PublicKey{}, noop, opererr.New(
			"SSH_AUTH_SOCK is not set, so release build cannot sign update statements",
			"Official update statements (AC-57) are signed through an "+updatesig.SupportedKeyTypesSummary+" key loaded in ssh-agent rather than a private key file on disk.",
			`eval "$(ssh-agent -s)" && ssh-add <ecdsa-p384-key>`,
		)
	}

	var wantKey updatesig.PublicKey
	var wantFP string
	if s.KeySelector != "" {
		if strings.HasPrefix(s.KeySelector, "SHA256:") {
			wantFP = s.KeySelector
		} else {
			pk, err := updatesig.ParsePublicKey(s.KeySelector)
			if err != nil {
				return nil, updatesig.PublicKey{}, noop, opererr.Wrap(
					err,
					"invalid SSH agent key selector for release signing",
					"Provide either an "+updatesig.SupportedKeyTypesSummary+" public key line or a SHA256:... fingerprint.",
					sshAddFix,
				)
			}
			wantKey = pk
		}
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sock)
	if err != nil {
		return nil, updatesig.PublicKey{}, noop, opererr.Wrap(
			err,
			"cannot connect to SSH agent at "+sock,
			"The SSH agent socket must be reachable to sign official update statements.",
			sshAddFix,
		)
	}

	ag := agent.NewClient(conn)
	listed, err := ag.List()
	if err != nil {
		conn.Close() //nolint:errcheck // closing failed agent connection
		return nil, updatesig.PublicKey{}, noop, opererr.Wrap(
			err,
			"cannot list keys from SSH agent",
			"The SSH agent must expose at least one "+updatesig.SupportedKeyTypesSummary+" signing key.",
			sshAddFix,
		)
	}

	var matchedKey *agent.Key
	var matchedPub updatesig.PublicKey
	var unsupportedTypes []string

	for _, ak := range listed {
		if !updatesig.IsSupportedKeyType(ak.Format) {
			unsupportedTypes = append(unsupportedTypes, ak.Format)
			continue
		}
		line := ak.Format + " " + base64.StdEncoding.EncodeToString(ak.Blob)
		pk, parseErr := updatesig.ParsePublicKey(line)
		if parseErr != nil {
			continue
		}
		if !releaseAgentKeyMatches(pk, wantKey, wantFP, s.AllowedKeys) {
			continue
		}
		matchedKey = ak
		matchedPub = pk
		break
	}

	if matchedKey == nil {
		conn.Close() //nolint:errcheck // closing agent connection on key miss
		why := "Load an " + updatesig.SupportedKeyTypesSummary + " release signing key into your SSH agent before building a release."
		if len(unsupportedTypes) > 0 {
			why = "Only " + updatesig.SupportedKeyTypesSummary + " keys are accepted for release update statements (agent holds: " + strings.Join(unsupportedTypes, ", ") + ")."
		}
		return nil, updatesig.PublicKey{}, noop, opererr.New(
			"no matching "+updatesig.SupportedKeyTypesSummary+" key found in SSH agent",
			why,
			sshAddFix,
		)
	}

	signFn := func(preimage []byte) ([]byte, error) {
		sig, signErr := ag.Sign(matchedKey, preimage)
		if signErr != nil {
			return nil, signErr
		}
		if sig.Format != matchedPub.Type() {
			return nil, &updatesig.UnsupportedKeyTypeError{KeyType: sig.Format}
		}
		return sig.Blob, nil
	}
	cleanup := func() {
		conn.Close() //nolint:errcheck // closing agent connection after signing
	}
	return signFn, matchedPub, cleanup, nil
}

func releaseAgentKeyMatches(pk, wantKey updatesig.PublicKey, wantFP string, allowed []updatesig.PublicKey) bool {
	if wantKey.IsValid() {
		return pk.Equal(wantKey)
	}
	if wantFP != "" {
		return pk.Fingerprint() == wantFP
	}
	if len(allowed) > 0 {
		return slices.ContainsFunc(allowed, pk.Equal)
	}
	return true
}

// UpdateStatementOptions configures EmitUpdateStatements for AC-57.
type UpdateStatementOptions struct {
	Tag        string
	CommitTime time.Time
	OutputDir  string
	Targets    []Target
	Signer     UpdateSigner
}

// EmitUpdateStatements writes ze_<T>_<os>_<arch>.ze-update.json and its
// armored SSHSIG signature .sig for every target in opts.Targets, binding each
// statement to the built release archive's exact SHA-256 and byte size (AC-57).
func EmitUpdateStatements(ctx context.Context, opts *UpdateStatementOptions) ([]ArtifactRecord, error) {
	if opts == nil {
		return nil, opererr.New(
			"update statement options are nil",
			"Emitting update statements requires tag, commit time, output directory, targets, and an SSH signer.",
			sshAddFix,
		)
	}
	if opts.Signer == nil {
		return nil, opererr.New(
			"cannot emit update statements: update signer is nil",
			"Official update statements (AC-57) must be signed with an "+updatesig.SupportedKeyTypesSummary+" key through ssh-agent.",
			sshAddFix,
		)
	}
	if strings.TrimSpace(opts.Tag) == "" {
		return nil, opererr.New(
			"cannot emit update statements: release tag is empty",
			"Each update statement binds the release version string.",
			targetsCommand,
		)
	}
	if opts.CommitTime.IsZero() {
		return nil, opererr.New(
			"cannot emit update statements: commit time is zero",
			"Update statements stamp the tagged commit's UTC committer time for reproducibility.",
			targetsCommand,
		)
	}
	if _, err := opts.Signer.CheckKey(ctx); err != nil {
		return nil, err
	}

	issued := opts.CommitTime.UTC().Truncate(time.Second)
	records := make([]ArtifactRecord, 0, len(opts.Targets)*2)

	for i := range opts.Targets {
		target := opts.Targets[i]
		archiveName := ArchiveName(opts.Tag, target)
		archivePath := filepath.Join(opts.OutputDir, archiveName)

		info, err := os.Stat(archivePath)
		if err != nil {
			return nil, opererr.Wrap(
				err,
				"cannot stat release archive "+archiveName+" for update statement",
				"Every target update statement binds the size and SHA-256 of its built release archive.",
				"verify "+archivePath+" was built",
			)
		}
		archiveSum, err := FileSHA256(archivePath)
		if err != nil {
			return nil, opererr.Wrap(
				err,
				"cannot hash release archive "+archiveName+" for update statement",
				"Every target update statement binds the SHA-256 of its built release archive.",
				"verify "+archivePath+" is readable",
			)
		}

		stmt := updatesig.BinaryStatement{
			Format:  updatesig.FormatBinary,
			Version: opts.Tag,
			OS:      target.OS,
			Arch:    target.Arch,
			Flavor:  updatesig.FlavorDistro,
			SHA256:  archiveSum,
			Size:    info.Size(),
			Issued:  issued,
		}
		stmtBytes, err := json.MarshalIndent(stmt, "", "  ")
		if err != nil {
			return nil, err
		}
		stmtBytes = append(stmtBytes, '\n')
		if _, err := updatesig.ParseBinaryStatement(stmtBytes); err != nil {
			return nil, opererr.Wrap(
				err,
				"generated invalid update statement for "+target.Pair(),
				"Update statements must pass strict pkg/updatesig validation before signing.",
				targetsCommand,
			)
		}

		sigBytes, err := opts.Signer.SignStatement(ctx, stmtBytes)
		if err != nil {
			return nil, err
		}

		stmtName := UpdateStatementName(opts.Tag, target)
		stmtPath := filepath.Join(opts.OutputDir, stmtName)
		if err := writeFileAtomically(stmtPath, func(w io.Writer) error {
			_, writeErr := w.Write(stmtBytes)
			return writeErr
		}); err != nil {
			return nil, opererr.Wrap(
				err,
				"cannot write update statement "+stmtPath,
				"Update statements are written atomically into the release output directory.",
				"check write permissions on "+opts.OutputDir,
			)
		}

		sigName := UpdateStatementSigName(opts.Tag, target)
		sigPath := filepath.Join(opts.OutputDir, sigName)
		if err := writeFileAtomically(sigPath, func(w io.Writer) error {
			_, writeErr := w.Write(sigBytes)
			return writeErr
		}); err != nil {
			return nil, opererr.Wrap(
				err,
				"cannot write update statement signature "+sigPath,
				"Update statement signatures are written atomically beside their JSON statements.",
				"check write permissions on "+opts.OutputDir,
			)
		}

		stmtHash, err := FileSHA256(stmtPath)
		if err != nil {
			return nil, err
		}
		sigHash, err := FileSHA256(sigPath)
		if err != nil {
			return nil, err
		}
		records = append(records,
			ArtifactRecord{
				Name:   stmtName,
				Kind:   artifactKindUpdateStatement,
				OS:     target.OS,
				Arch:   target.Arch,
				SHA256: stmtHash,
			},
			ArtifactRecord{
				Name:   sigName,
				Kind:   artifactKindUpdateStatementSig,
				OS:     target.OS,
				Arch:   target.Arch,
				SHA256: sigHash,
			},
		)
	}

	return records, nil
}
