// Design: docs/architecture/appliance/builder.md -- appliance image signing keys, statements, and verification.
// Related: sbom.go, cmd_key.go, cmd_sign.go, cmd_build.go, cmd_push.go.

package appliance

import (
	"bytes"
	"crypto"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

const (
	statementSuffix = ".statement"
	signatureSuffix = ".statement.sig"
	sbomSuffix      = ".spdx.json"
)

// imageSignNowFn returns the current signing clock. Tests replace it to verify
// the monotonic issued-timestamp floor guard (R-2) without sleeping.
var imageSignNowFn = time.Now

// imageSigner binds a validated public key (ecdsa-sha2-nistp384 or ssh-mldsa-87)
// to its signing callback, whether backed by an encrypted local private key or
// an SSH agent.
type imageSigner struct {
	pub    updatesig.PublicKey
	signFn updatesig.SignFunc
}

// writeFileAtomic publishes data to path by writing to a private staging file
// in the same directory, syncing the file, renaming it into place, and syncing
// the parent directory.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpPath) //nolint:errcheck // best-effort staging cleanup
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		tmp.Close() //nolint:errcheck // closing after chmod failure
		return fmt.Errorf("chmod %s: %w", tmpPath, err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close() //nolint:errcheck // closing after write failure
		return fmt.Errorf("write %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close() //nolint:errcheck // closing after sync failure
		return fmt.Errorf("sync %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("publish %s: %w", path, err)
	}
	cleanup = false

	parent, err := os.Open(dir) //nolint:gosec // parent directory of published file
	if err != nil {
		return fmt.Errorf("open directory %s: %w", dir, err)
	}
	if err := errors.Join(parent.Sync(), parent.Close()); err != nil {
		return fmt.Errorf("sync directory %s: %w", dir, err)
	}
	return nil
}

// parsePrivateKeySigner parses an unencrypted PKCS#8 PEM, OpenSSH PEM, or SEC1
// EC PEM private key file into a validated updatesig signer (ECDSA P-384 or
// ML-DSA-87). Any other key type (including Ed25519, RSA, P-256, and
// ML-DSA-44/65) is refused with *updatesig.UnsupportedKeyTypeError.
func parsePrivateKeySigner(raw []byte) (imageSigner, func(), error) {
	noop := func() {}
	parsed, err := parseRawSigningKey(raw)
	if err != nil {
		return imageSigner{}, noop, err
	}
	signerKey, ok := parsed.(crypto.Signer)
	if !ok {
		return imageSigner{}, noop, &updatesig.UnsupportedKeyTypeError{KeyType: reflect.TypeOf(parsed).String()}
	}
	pub, signFn, err := updatesig.NewSigner(signerKey, "")
	if err != nil {
		return imageSigner{}, noop, err
	}
	// Go 1.26+ deprecates mutating ecdsa.PrivateKey.D directly; callers already
	// zero the raw decrypted PEM/DER byte slices returned by ReadSecret.
	return imageSigner{pub: pub, signFn: signFn}, noop, nil
}

func parseRawSigningKey(raw []byte) (any, error) {
	block, _ := pem.Decode(raw)
	if block != nil {
		if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
			return parsed, nil
		}
		if parsed, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
			return parsed, nil
		}
	}
	if parsed, err := x509.ParsePKCS8PrivateKey(raw); err == nil {
		return parsed, nil
	}
	parsed, err := ssh.ParseRawPrivateKey(raw)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	return parsed, nil
}

// loadTrustedImageKeys reads and validates the newline-separated public keys
// (ecdsa-sha2-nistp384 or ssh-mldsa-87) trusted for appliance name.
func loadTrustedImageKeys(appDir, name string) ([]updatesig.PublicKey, error) {
	pubPath := filepath.Join(appDir, secretsDirName, imageSigningPubFile)
	data, err := os.ReadFile(pubPath) //nolint:gosec // appliance public key file
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, opererr.New(
				"Appliance "+name+" has no image signing key",
				"Ze signs and verifies every appliance image against secrets/image-signing.pub",
				"ze appliance key generate "+name,
			)
		}
		return nil, opererr.Wrap(err,
			"Cannot read image signing public key for appliance "+name,
			"Ze needs secrets/image-signing.pub to verify and build signed images",
			"ze appliance key generate "+name,
		)
	}
	keys, err := updatesig.ParseAuthorizedKeys(data)
	if err != nil {
		return nil, opererr.Wrap(err,
			"Image signing public key for appliance "+name+" is invalid",
			"secrets/image-signing.pub must contain only valid "+updatesig.SupportedKeyTypesSummary+" public key lines",
			"ze appliance key generate "+name,
		)
	}
	if len(keys) == 0 {
		return nil, opererr.New(
			"Appliance "+name+" has no image signing key",
			"secrets/image-signing.pub contains no "+updatesig.SupportedKeyTypesSummary+" public key",
			"ze appliance key generate "+name,
		)
	}
	return keys, nil
}

// formatAuthorizedKeys formats one or more validated public keys as
// newline-terminated OpenSSH authorized_keys lines.
func formatAuthorizedKeys(keys []updatesig.PublicKey) []byte {
	var tb textbuf.Buffer
	for _, k := range keys {
		tb.Str(k.AuthorizedKey()).Byte('\n')
	}
	return tb.Bytes()
}

// generateInstanceSigningKey generates a fresh ECDSA P-384 image signing key
// pair for appliance name, storing the PKCS#8 PEM private key through
// WriteSecret and the public key atomically in secrets/image-signing.pub. When
// rotate is true, existing trusted public keys are preserved ahead of the new
// key.
func generateInstanceSigningKey(dir, name string, passphrase []byte, rotate bool) (updatesig.PublicKey, error) {
	rawPub, priv, err := updatesig.GenerateKey()
	if err != nil {
		return updatesig.PublicKey{}, fmt.Errorf("generate image signing key: %w", err)
	}

	pub, err := rawPub.WithComment("ze-appliance-" + name)
	if err != nil {
		return updatesig.PublicKey{}, fmt.Errorf("format image signing public key: %w", err)
	}

	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return updatesig.PublicKey{}, fmt.Errorf("marshal image signing key: %w", err)
	}
	defer ZeroBytes(keyDER)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	defer ZeroBytes(keyPEM)

	var keys []updatesig.PublicKey
	pubPath := secretFilePath(dir, name, imageSigningPubFile)
	if rotate {
		existing, readErr := readExistingPublicKeys(pubPath)
		if readErr != nil {
			return updatesig.PublicKey{}, readErr
		}
		keys = append(keys, existing...)
	}
	keys = appendUniquePublicKey(keys, pub)

	keyPath := secretFilePath(dir, name, imageSigningKeyFile)
	if err := WriteSecret(keyPath, keyPEM, passphrase); err != nil {
		return updatesig.PublicKey{}, fmt.Errorf("write image signing key: %w", err)
	}
	if err := writeFileAtomic(pubPath, formatAuthorizedKeys(keys), 0o600); err != nil {
		return updatesig.PublicKey{}, fmt.Errorf("write image signing public key: %w", err)
	}
	return pub, nil
}

// configureAgentSigningKey configures appliance name to trust a supported
// public key (ecdsa-sha2-nistp384 or ssh-mldsa-87) held in an SSH agent. When
// rotate is false, any local private key file is removed so builds and signing
// use the agent.
func configureAgentSigningKey(dir, name, pubLine string, rotate bool) (updatesig.PublicKey, error) {
	pub, err := updatesig.ParsePublicKey(pubLine)
	if err != nil {
		return updatesig.PublicKey{}, opererr.Wrap(err,
			"Invalid public key for --agent-key",
			"Only plain single-line "+updatesig.SupportedKeyTypesSummary+" OpenSSH public keys are accepted for signing",
			"ze appliance key generate --agent-key \"ecdsa-sha2-nistp384 <base64>\" "+name,
		)
	}

	var keys []updatesig.PublicKey
	pubPath := secretFilePath(dir, name, imageSigningPubFile)
	if rotate {
		existing, readErr := readExistingPublicKeys(pubPath)
		if readErr != nil {
			return updatesig.PublicKey{}, readErr
		}
		keys = append(keys, existing...)
	}
	keys = appendUniquePublicKey(keys, pub)

	if err := writeFileAtomic(pubPath, formatAuthorizedKeys(keys), 0o600); err != nil {
		return updatesig.PublicKey{}, fmt.Errorf("write image signing public key: %w", err)
	}
	if !rotate {
		keyPath := secretFilePath(dir, name, imageSigningKeyFile)
		if err := os.Remove(keyPath); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return updatesig.PublicKey{}, fmt.Errorf("remove local signing key: %w", err)
			}
		}
	}
	return pub, nil
}

func readExistingPublicKeys(pubPath string) ([]updatesig.PublicKey, error) {
	data, err := os.ReadFile(pubPath) //nolint:gosec // appliance public key path
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read existing public keys: %w", err)
	}
	return updatesig.ParseAuthorizedKeys(data)
}

func appendUniquePublicKey(keys []updatesig.PublicKey, candidate updatesig.PublicKey) []updatesig.PublicKey {
	for _, k := range keys {
		if k.Equal(candidate) {
			return keys
		}
	}
	return append(keys, candidate)
}

// connectSSHAgent connects to SSH_AUTH_SOCK and selects a supported signing key
// (ecdsa-sha2-nistp384 or ssh-mldsa-87) matching selector (a public key line or
// SHA256 fingerprint) or allowed. Callers MUST invoke the returned cleanup
// function after signing completes.
func connectSSHAgent(selector string, allowed []updatesig.PublicKey) (imageSigner, func(), error) {
	noop := func() {}
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return imageSigner{}, noop, opererr.New(
			"SSH_AUTH_SOCK is not set, so Ze cannot reach an SSH agent",
			"Signing without a local key file requires an active ssh-agent or gpg-agent with SSH support",
			"eval \"$(ssh-agent -s)\" && ssh-add <ecdsa-p384-key>",
		)
	}

	var wantKey updatesig.PublicKey
	var wantFP string
	if selector != "" {
		if strings.HasPrefix(selector, "SHA256:") {
			wantFP = selector
		} else {
			pk, err := updatesig.ParsePublicKey(selector)
			if err != nil {
				return imageSigner{}, noop, opererr.Wrap(err,
					"Invalid SSH agent key selector",
					"Provide either an "+updatesig.SupportedKeyTypesSummary+" public key line or a SHA256:... fingerprint",
					"ssh-add -l",
				)
			}
			wantKey = pk
		}
	}

	var d net.Dialer
	conn, err := d.Dial("unix", sock)
	if err != nil {
		return imageSigner{}, noop, opererr.Wrap(err,
			"Cannot connect to SSH agent at "+sock,
			"The agent socket must be reachable to sign update statements",
			"ssh-add -l",
		)
	}
	ag := agent.NewClient(conn)

	listed, err := ag.List()
	if err != nil {
		conn.Close() //nolint:errcheck // closing failed agent connection
		return imageSigner{}, noop, opererr.Wrap(err,
			"Cannot list keys from SSH agent",
			"The agent must expose at least one "+updatesig.SupportedKeyTypesSummary+" signing key",
			"ssh-add -l",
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
		if !agentKeyMatches(pk, wantKey, wantFP, allowed) {
			continue
		}
		matchedKey = ak
		matchedPub = pk
		break
	}

	if matchedKey == nil {
		conn.Close() //nolint:errcheck // closing agent connection on miss
		why := "Load an " + updatesig.SupportedKeyTypesSummary + " key into your SSH agent before signing"
		if len(unsupportedTypes) > 0 {
			why = "Only " + updatesig.SupportedKeyTypesSummary + " keys are accepted (agent holds: " + strings.Join(unsupportedTypes, ", ") + ")"
		}
		return imageSigner{}, noop, opererr.New(
			"No matching "+updatesig.SupportedKeyTypesSummary+" key found in SSH agent",
			why,
			"ssh-add -l",
		)
	}

	signFn := func(preimage []byte) ([]byte, error) {
		sig, signErr := ag.Sign(matchedKey, preimage)
		if signErr != nil {
			return nil, fmt.Errorf("SSH agent sign: %w", signErr)
		}
		if sig.Format != matchedPub.Type() {
			return nil, &updatesig.UnsupportedKeyTypeError{KeyType: sig.Format}
		}
		return sig.Blob, nil
	}
	cleanup := func() {
		conn.Close() //nolint:errcheck // closing agent socket after signing
	}
	return imageSigner{pub: matchedPub, signFn: signFn}, cleanup, nil
}

func agentKeyMatches(pk, wantKey updatesig.PublicKey, wantFP string, allowed []updatesig.PublicKey) bool {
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

// loadInstanceSigner loads the image signing key for appliance name. If
// secrets/image-signing.key exists, it decrypts and validates the local key;
// otherwise it signs through SSH_AUTH_SOCK matching a trusted public key in
// secrets/image-signing.pub. Callers MUST invoke the returned cleanup function.
func loadInstanceSigner(dir, name string, passphrase []byte) (imageSigner, func(), error) {
	noop := func() {}
	appDir := AppliancePath(dir, name)
	trusted, err := loadTrustedImageKeys(appDir, name)
	if err != nil {
		return imageSigner{}, noop, err
	}

	keyPath := secretFilePath(dir, name, imageSigningKeyFile)
	if _, statErr := os.Stat(keyPath); errors.Is(statErr, fs.ErrNotExist) {
		return connectSSHAgent("", trusted)
	}

	rawKey, err := readSecret(keyPath, passphrase)
	if errors.Is(err, errDecryptionFailed) {
		return imageSigner{}, noop, fmt.Errorf("image signing private key of appliance %q: %w", name, err)
	}
	if err != nil {
		return imageSigner{}, noop, opererr.Wrap(err,
			"Cannot read image signing private key for appliance "+name,
			"Check the encryption passphrase or restore secrets/image-signing.key from backup",
			"ze appliance unlock",
		)
	}
	signer, cleanup, err := parsePrivateKeySigner(rawKey)
	ZeroBytes(rawKey)
	if err != nil {
		return imageSigner{}, noop, opererr.Wrap(err,
			"Image signing private key for appliance "+name+" is invalid",
			"secrets/image-signing.key must hold a valid "+updatesig.SupportedKeyTypesSummary+" private key",
			"ze appliance key generate "+name,
		)
	}

	inTrusted := false
	for _, tk := range trusted {
		if tk.Equal(signer.pub) {
			inTrusted = true
			break
		}
	}
	if !inTrusted {
		cleanup()
		return imageSigner{}, noop, opererr.New(
			"Local signing key "+signer.pub.Fingerprint()+" is not in secrets/image-signing.pub for appliance "+name,
			"An image signed with an unlisted key would be rejected by the device",
			"ze appliance key generate "+name,
		)
	}

	return signer, cleanup, nil
}

func hashReader(r io.Reader) (updatesig.PartDigest, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return updatesig.PartDigest{}, err
	}
	return updatesig.PartDigest{
		SHA256: hex.EncodeToString(h.Sum(nil)),
		Size:   n,
	}, nil
}

func computeImagePartDigests(f *os.File) (image, root, boot, mbr updatesig.PartDigest, err error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, fmt.Errorf("seek image: %w", err)
	}
	image, err = hashReader(f)
	if err != nil {
		return updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, fmt.Errorf("hash image: %w", err)
	}

	parts, err := readPushImage(f)
	if err != nil {
		return updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, err
	}

	root, err = hashReader(parts.root)
	if err != nil {
		return updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, fmt.Errorf("hash root partition: %w", err)
	}
	boot, err = hashReader(parts.boot)
	if err != nil {
		return updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, fmt.Errorf("hash boot partition: %w", err)
	}
	mbr, err = hashReader(parts.mbr)
	if err != nil {
		return updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, fmt.Errorf("hash mbr boot code: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, updatesig.PartDigest{}, fmt.Errorf("rewind image: %w", err)
	}
	return image, root, boot, mbr, nil
}

func readLastIssued(appDir string) (time.Time, bool, error) {
	path := filepath.Join(appDir, lastIssuedFile)
	data, err := os.ReadFile(path) //nolint:gosec // appliance state file
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("read %s: %w", lastIssuedFile, err)
	}
	raw := strings.TrimSpace(string(data))
	if raw == "" {
		return time.Time{}, false, nil
	}
	ts, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("parse %s: %w", lastIssuedFile, err)
	}
	return ts.UTC(), true, nil
}

// writeImageStatement hashes imgPath and its extracted push partitions (root,
// boot, mbr), enforces the per-instance monotonic issued-timestamp floor (R-2),
// signs the JSON statement under NamespaceImage, and atomically publishes
// <img>.statement, <img>.statement.sig, and last-issued.txt.
func writeImageStatement(
	appDir, name, arch, imgPath, zeVersion string,
	sbom updatesig.SBOMDigest,
	signer imageSigner,
) (updatesig.ImageStatement, error) {
	lastIssued, hasLast, err := readLastIssued(appDir)
	if err != nil {
		return updatesig.ImageStatement{}, err
	}
	now := imageSignNowFn().UTC()
	if hasLast {
		if !now.After(lastIssued) {
			var prob textbuf.Buffer
			prob.Str("Cannot sign image for ").Str(name).
				Str(": host clock (").Str(now.Format(time.RFC3339Nano)).
				Str(") is not after last issued statement (").Str(lastIssued.Format(time.RFC3339Nano)).Byte(')')
			return updatesig.ImageStatement{}, opererr.New(
				prob.String(),
				"Appliance devices refuse any statement whose issued timestamp is not strictly newer than the last accepted floor",
				"ze appliance sign image "+name+" "+imgPath,
			)
		}
	}

	f, err := os.Open(imgPath) //nolint:gosec // appliance image path
	if err != nil {
		return updatesig.ImageStatement{}, fmt.Errorf("open image %s: %w", imgPath, err)
	}
	defer f.Close() //nolint:errcheck // read-only

	imgDigest, rootDigest, bootDigest, mbrDigest, err := computeImagePartDigests(f)
	if err != nil {
		return updatesig.ImageStatement{}, fmt.Errorf("compute image part digests: %w", err)
	}

	ver := zeVersion
	if ver == "" {
		ver = defaultZeVersion
	}

	stmt := updatesig.ImageStatement{
		Format:    updatesig.FormatImage,
		Version:   ver,
		Appliance: name,
		Arch:      arch,
		Issued:    now,
		Image:     imgDigest,
		Root:      rootDigest,
		Boot:      bootDigest,
		MBR:       mbrDigest,
		SBOM:      sbom,
	}

	rawStmt, err := json.MarshalIndent(stmt, "", "  ")
	if err != nil {
		return updatesig.ImageStatement{}, fmt.Errorf("marshal image statement: %w", err)
	}
	rawStmt = append(rawStmt, '\n')

	if _, err := updatesig.ParseImageStatement(rawStmt); err != nil {
		return updatesig.ImageStatement{}, fmt.Errorf("validate image statement: %w", err)
	}

	sigArmor, err := updatesig.SignWith(rawStmt, updatesig.NamespaceImage, signer.pub, signer.signFn)
	if err != nil {
		return updatesig.ImageStatement{}, fmt.Errorf("sign image statement: %w", err)
	}

	stmtPath := imgPath + statementSuffix
	sigPath := imgPath + signatureSuffix
	if err := writeFileAtomic(stmtPath, rawStmt, 0o644); err != nil {
		return updatesig.ImageStatement{}, err
	}
	if err := writeFileAtomic(sigPath, sigArmor, 0o644); err != nil {
		return updatesig.ImageStatement{}, err
	}
	floorPath := filepath.Join(appDir, lastIssuedFile)
	if err := writeFileAtomic(floorPath, []byte(now.Format(time.RFC3339Nano)+"\n"), 0o600); err != nil {
		return updatesig.ImageStatement{}, err
	}
	return stmt, nil
}

// verifyImageStatement verifies <img>.statement and <img>.statement.sig against
// the appliance's trusted public keys and checks that every whole-image and
// push-partition digest and size matches the already-open imgFile handle.
func verifyImageStatement(
	appDir, name, imgPath string,
	imgFile *os.File,
) (rawStatement, sigArmor []byte, verified updatesig.VerifiedImage, err error) {
	trusted, err := loadTrustedImageKeys(appDir, name)
	if err != nil {
		return nil, nil, updatesig.VerifiedImage{}, err
	}

	stmtPath := imgPath + statementSuffix
	sigPath := imgPath + signatureSuffix

	rawStatement, err = os.ReadFile(stmtPath) //nolint:gosec // sibling statement sidecar
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, updatesig.VerifiedImage{}, opererr.New(
				"Image "+imgPath+" has no signature",
				"The device installs only signed images",
				"ze appliance sign image "+name+" "+imgPath,
			)
		}
		return nil, nil, updatesig.VerifiedImage{}, opererr.Wrap(err,
			"Cannot read image statement "+stmtPath,
			"The device installs only signed images",
			"ze appliance sign image "+name+" "+imgPath,
		)
	}

	sigArmor, err = os.ReadFile(sigPath) //nolint:gosec // sibling signature sidecar
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, updatesig.VerifiedImage{}, opererr.New(
				"Image "+imgPath+" has no signature",
				"The device installs only signed images",
				"ze appliance sign image "+name+" "+imgPath,
			)
		}
		return nil, nil, updatesig.VerifiedImage{}, opererr.Wrap(err,
			"Cannot read image signature "+sigPath,
			"The device installs only signed images",
			"ze appliance sign image "+name+" "+imgPath,
		)
	}

	verified, err = updatesig.VerifyImage(rawStatement, sigArmor, trusted)
	if err != nil {
		return nil, nil, updatesig.VerifiedImage{}, opererr.Wrap(err,
			"Image statement signature for "+filepath.Base(imgPath)+" failed verification",
			"The device refuses images whose signature does not verify against secrets/image-signing.pub",
			"ze appliance sign image "+name+" "+imgPath,
		)
	}

	if verified.Statement.Appliance != name {
		var prob textbuf.Buffer
		prob.Str("Image statement is for appliance \"").Str(verified.Statement.Appliance).
			Str("\", not \"").Str(name).Byte('"')
		return nil, nil, updatesig.VerifiedImage{}, opererr.New(
			prob.String(),
			"Each appliance trusts only images signed for its own identity",
			"ze appliance build "+name,
		)
	}

	imgDigest, rootDigest, bootDigest, mbrDigest, err := computeImagePartDigests(imgFile)
	if err != nil {
		return nil, nil, updatesig.VerifiedImage{}, opererr.Wrap(err,
			"Invalid appliance image "+filepath.Base(imgPath),
			"The disk image structure must be valid before pushing to the device",
			"ze appliance build "+name,
		)
	}

	checks := []struct {
		part string
		got  updatesig.PartDigest
		want updatesig.PartDigest
	}{
		{part: "image", got: imgDigest, want: verified.Statement.Image},
		{part: "root", got: rootDigest, want: verified.Statement.Root},
		{part: "boot", got: bootDigest, want: verified.Statement.Boot},
		{part: "mbr", got: mbrDigest, want: verified.Statement.MBR},
	}
	for _, c := range checks {
		if !partDigestEqual(c.got, c.want) {
			return nil, nil, updatesig.VerifiedImage{}, opererr.New(
				"Image "+filepath.Base(imgPath)+" "+c.part+" digest differs from the signed statement",
				"The image bytes changed after signing",
				"ze appliance build "+name,
			)
		}
	}

	return rawStatement, sigArmor, verified, nil
}

func partDigestEqual(a, b updatesig.PartDigest) bool {
	if a.Size != b.Size {
		return false
	}
	return bytes.Equal([]byte(a.SHA256), []byte(b.SHA256))
}
