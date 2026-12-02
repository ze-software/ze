// Design: docs/architecture/appliance/self-update.md -- OpenSSH SSHSIG Ed25519 signature verification.
// Related: statement.go, sign.go -- statement schemas and SSHSIG signature generation.

package updatesig

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

const (
	// KeyTypeEd25519 is the sole OpenSSH key type accepted for update signatures.
	KeyTypeEd25519 = "ssh-ed25519"

	pemTypeSSHSignature = "SSH SIGNATURE"
	sshsigMagic         = "SSHSIG"
	sshsigVersion       = uint32(1)
	sshsigHashSHA512    = "sha512"
	fingerprintPrefix   = "SHA256:"
)

// Verification and key-parsing sentinel errors.
var (
	// ErrNoTrustedKeys is returned when verification is attempted with no valid trusted keys.
	ErrNoTrustedKeys = errors.New("no trusted update keys configured")
	// ErrMalformedPublicKey is returned when an OpenSSH public key line or blob is malformed.
	ErrMalformedPublicKey = errors.New("malformed SSH public key")
	// ErrMalformedSignature is returned when an SSHSIG PEM block or wire blob is malformed.
	ErrMalformedSignature = errors.New("malformed SSH signature")
	// ErrSignatureInvalid is returned when the Ed25519 signature fails verification.
	ErrSignatureInvalid = errors.New("SSH signature verification failed")
	// ErrUnknownKey is wrapped by UnknownKeyError so callers can match with errors.Is.
	ErrUnknownKey = errors.New("signing key is not trusted")
)

// UnsupportedKeyTypeError reports an OpenSSH key or signature type other than
// ssh-ed25519.
type UnsupportedKeyTypeError struct {
	KeyType string
}

// Error implements error.
func (e *UnsupportedKeyTypeError) Error() string {
	return "unsupported SSH key type " + e.KeyType + ": only " + KeyTypeEd25519 + " is accepted"
}

// NamespaceMismatchError reports an SSHSIG whose namespace does not match the
// expected domain separator.
type NamespaceMismatchError struct {
	Got  string
	Want string
}

// Error implements error.
func (e *NamespaceMismatchError) Error() string {
	return "SSHSIG namespace mismatch: got " + e.Got + ", want " + e.Want
}

// UnknownKeyError reports a signature created by an ssh-ed25519 key that is
// absent from the trusted key set.
type UnknownKeyError struct {
	Fingerprint string
}

// Error implements error.
func (e *UnknownKeyError) Error() string {
	return "signing key " + e.Fingerprint + " is not in the trusted key set"
}

// Unwrap returns ErrUnknownKey for errors.Is matching.
func (e *UnknownKeyError) Unwrap() error {
	return ErrUnknownKey
}

// PublicKey is a validated OpenSSH ssh-ed25519 public key.
//
// Zero contract: the zero value PublicKey{} is invalid (IsValid reports false)
// and is never accepted by SignWith or matched by Verify. Construct values
// through ParsePublicKey, ParseAuthorizedKeys, PublicKeyFromEd25519, or
// GenerateKey. Safe for concurrent read use.
type PublicKey struct {
	key         ed25519.PublicKey
	blob        []byte
	fingerprint string
	comment     string
}

// VerifiedBinary holds a binary update statement whose SSHSIG verified under
// NamespaceBinary against a trusted key, together with the exact verified bytes
// and the verifying key.
type VerifiedBinary struct {
	Statement    BinaryStatement
	RawStatement []byte
	Signer       PublicKey
}

// VerifiedImage holds an appliance image statement whose SSHSIG verified under
// NamespaceImage against a trusted key, together with the exact verified bytes
// and the verifying key.
type VerifiedImage struct {
	Statement    ImageStatement
	RawStatement []byte
	Signer       PublicKey
}

// PublicKeyFromEd25519 constructs a validated PublicKey from a 32-byte Ed25519
// public key and an optional single-line comment.
func PublicKeyFromEd25519(pub ed25519.PublicKey, comment string) (PublicKey, error) {
	if len(pub) != ed25519.PublicKeySize {
		return PublicKey{}, fmt.Errorf("%w: expected %d-byte Ed25519 public key, got %d", ErrMalformedPublicKey, ed25519.PublicKeySize, len(pub))
	}
	if strings.ContainsAny(comment, "\r\n") {
		return PublicKey{}, fmt.Errorf("%w: comment must be a single line", ErrMalformedPublicKey)
	}
	keyCopy := make(ed25519.PublicKey, ed25519.PublicKeySize)
	copy(keyCopy, pub)

	blob := make([]byte, 0, 4+len(KeyTypeEd25519)+4+ed25519.PublicKeySize)
	blob = appendSSHString(blob, []byte(KeyTypeEd25519))
	blob = appendSSHString(blob, keyCopy)

	sum := sha256.Sum256(blob)
	fp := fingerprintPrefix + base64.RawStdEncoding.EncodeToString(sum[:])

	return PublicKey{
		key:         keyCopy,
		blob:        blob,
		fingerprint: fp,
		comment:     strings.TrimSpace(comment),
	}, nil
}

// ParsePublicKey parses a single plain OpenSSH public key line of the form
// "<type> <base64> [comment]". Multi-line input, authorized_keys options, and
// any key type other than ssh-ed25519 are refused.
func ParsePublicKey(line string) (PublicKey, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return PublicKey{}, fmt.Errorf("%w: key line is empty", ErrMalformedPublicKey)
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return PublicKey{}, fmt.Errorf("%w: expected a single key line", ErrMalformedPublicKey)
	}
	if trimmed[0] == '#' {
		return PublicKey{}, fmt.Errorf("%w: comment line is not a public key", ErrMalformedPublicKey)
	}

	keyType, rest, ok := cutWhitespace(trimmed)
	if !ok {
		return PublicKey{}, fmt.Errorf("%w: missing base64 key blob", ErrMalformedPublicKey)
	}
	blobB64, comment, _ := cutWhitespace(rest)
	if blobB64 == "" {
		return PublicKey{}, fmt.Errorf("%w: missing base64 key blob", ErrMalformedPublicKey)
	}

	if keyType != KeyTypeEd25519 {
		return PublicKey{}, classifyNonEd25519KeyLine(keyType, blobB64)
	}

	blob, err := base64.StdEncoding.DecodeString(blobB64)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: invalid base64 key blob: %w", ErrMalformedPublicKey, err)
	}
	pk, err := parsePublicKeyWireBlob(blob)
	if err != nil {
		return PublicKey{}, err
	}
	pk.comment = strings.TrimSpace(comment)
	return pk, nil
}

// ParseAuthorizedKeys parses newline-separated OpenSSH public keys, skipping
// blank lines and '#' comment lines. Any malformed line, option-bearing line,
// or non-ssh-ed25519 key refuses the entire input without returning partial keys.
func ParseAuthorizedKeys(data []byte) ([]PublicKey, error) {
	var keys []PublicKey
	for rawLine := range bytes.SplitSeq(data, []byte{'\n'}) {
		line := bytes.TrimSpace(rawLine)
		if len(line) == 0 {
			continue
		}
		if line[0] == '#' {
			continue
		}
		pk, err := ParsePublicKey(string(line))
		if err != nil {
			return nil, err
		}
		keys = append(keys, pk)
	}
	return keys, nil
}

// IsValid reports whether k holds a validated 32-byte Ed25519 public key.
func (k PublicKey) IsValid() bool {
	return len(k.key) == ed25519.PublicKeySize
}

// Fingerprint returns the OpenSSH SHA256 fingerprint ("SHA256:<base64>").
func (k PublicKey) Fingerprint() string {
	return k.fingerprint
}

// Type returns "ssh-ed25519" for a valid key, or "" for the zero value.
func (k PublicKey) Type() string {
	if !k.IsValid() {
		return ""
	}
	return KeyTypeEd25519
}

// Comment returns the optional single-line key comment.
func (k PublicKey) Comment() string {
	return k.comment
}

// Ed25519 returns a fresh copy of the raw 32-byte Ed25519 public key.
func (k PublicKey) Ed25519() ed25519.PublicKey {
	if !k.IsValid() {
		return nil
	}
	out := make(ed25519.PublicKey, len(k.key))
	copy(out, k.key)
	return out
}

// WireBlob returns a fresh copy of the RFC 8709 SSH wire public-key blob.
func (k PublicKey) WireBlob() []byte {
	if !k.IsValid() {
		return nil
	}
	out := make([]byte, len(k.blob))
	copy(out, k.blob)
	return out
}

// AuthorizedKey formats k as a single OpenSSH authorized_keys line.
func (k PublicKey) AuthorizedKey() string {
	if !k.IsValid() {
		return ""
	}
	var b strings.Builder
	b.WriteString(KeyTypeEd25519)
	b.WriteByte(' ')
	b.WriteString(base64.StdEncoding.EncodeToString(k.blob))
	if k.comment != "" {
		b.WriteByte(' ')
		b.WriteString(k.comment)
	}
	return b.String()
}

// Equal reports whether k and other represent the same valid Ed25519 public key.
// Two invalid zero keys are never considered equal.
func (k PublicKey) Equal(other PublicKey) bool {
	if !k.IsValid() {
		return false
	}
	if !other.IsValid() {
		return false
	}
	return subtle.ConstantTimeCompare(k.key, other.key) == 1
}

// OpenSSH PROTOCOL.sshsig wire specification enforced by Verify and SignWith:
//
// Armored signature:
//   -----BEGIN SSH SIGNATURE-----
//   <base64(SSHSIG blob), wrapped at 70 columns>
//   -----END SSH SIGNATURE-----
//
// SSHSIG binary blob (network byte order, uint32 length-prefixed strings):
//   +--------+------------+-------------------------------------------------+
//   | Offset | Field      | Description                                     |
//   +--------+------------+-------------------------------------------------+
//   | 0      | magic      | 6 bytes: "SSHSIG"                               |
//   | 6      | version    | uint32: 1                                       |
//   | 10     | publickey  | string: SSH wire public key blob                |
//   | ...    | namespace  | string: non-empty application namespace         |
//   | ...    | reserved   | string: reserved (included verbatim in preimage)|
//   | ...    | hash_alg   | string: "sha512"                                |
//   | ...    | signature  | string: SSH wire signature blob                 |
//   +--------+------------+-------------------------------------------------+
//
// RFC 8709 ssh-ed25519 public key blob:
//   string("ssh-ed25519") || string(ed25519_pubkey[32])
//
// RFC 8709 ssh-ed25519 signature blob:
//   string("ssh-ed25519") || string(ed25519_signature[64])
//
// PROTOCOL.sshsig signed-data preimage ("SSHSIG" || fields):
//   +--------+------------+-------------------------------------------------+
//   | Field  | Encoding   | Value                                           |
//   +--------+------------+-------------------------------------------------+
//   | magic  | 6 bytes    | "SSHSIG"                                        |
//   | ns     | string     | namespace                                       |
//   | rsv    | string     | reserved                                        |
//   | hash   | string     | hash_alg ("sha512")                             |
//   | digest | string     | SHA-512(message) (64 raw bytes)                 |
//   +--------+------------+-------------------------------------------------+
//
// Only ssh-ed25519 keys with sha512 hashing are accepted.

// Verify verifies an armored OpenSSH SSHSIG over message under
// expectedNamespace against trusted. It accepts only ssh-ed25519 keys with
// sha512 hashing and fails closed when trusted contains no valid keys.
func Verify(message, armor []byte, expectedNamespace string, trusted []PublicKey) (PublicKey, error) {
	if !hasValidTrustedKey(trusted) {
		return PublicKey{}, ErrNoTrustedKeys
	}
	if expectedNamespace == "" {
		return PublicKey{}, fmt.Errorf("%w: expected namespace is empty", ErrMalformedSignature)
	}
	if len(armor) == 0 {
		return PublicKey{}, fmt.Errorf("%w: signature is empty", ErrMalformedSignature)
	}
	if len(armor) > MaxSignatureBytes {
		return PublicKey{}, fmt.Errorf("%w: signature size %d exceeds maximum %d", ErrMalformedSignature, len(armor), MaxSignatureBytes)
	}

	block, rest := pem.Decode(armor)
	if block == nil {
		return PublicKey{}, fmt.Errorf("%w: missing SSH SIGNATURE PEM armor", ErrMalformedSignature)
	}
	if block.Type != pemTypeSSHSignature {
		return PublicKey{}, fmt.Errorf("%w: unexpected PEM block type %q", ErrMalformedSignature, block.Type)
	}
	if len(block.Headers) > 0 {
		return PublicKey{}, fmt.Errorf("%w: unexpected PEM headers", ErrMalformedSignature)
	}
	if len(bytes.TrimSpace(rest)) != 0 {
		return PublicKey{}, fmt.Errorf("%w: unexpected trailing data after PEM armor", ErrMalformedSignature)
	}

	parsed, err := parseSSHSIGBlob(block.Bytes)
	if err != nil {
		return PublicKey{}, err
	}
	if parsed.namespace != expectedNamespace {
		return PublicKey{}, &NamespaceMismatchError{Got: parsed.namespace, Want: expectedNamespace}
	}

	matched, ok := findTrustedKey(parsed.signer, trusted)
	if !ok {
		return PublicKey{}, &UnknownKeyError{Fingerprint: parsed.signer.Fingerprint()}
	}

	msgHash := sha512.Sum512(message)
	preimage := buildPreimage(parsed.namespace, parsed.reserved, msgHash[:])
	if !ed25519.Verify(matched.key, preimage, parsed.sigBytes) {
		return PublicKey{}, ErrSignatureInvalid
	}
	return matched, nil
}

// VerifyBinary verifies signatureArmor over exact statementBytes under
// NamespaceBinary against trusted, then strictly parses statementBytes as a
// BinaryStatement. Untrusted bytes are never parsed before verification succeeds.
func VerifyBinary(statementBytes, signatureArmor []byte, trusted []PublicKey) (VerifiedBinary, error) {
	signer, err := Verify(statementBytes, signatureArmor, NamespaceBinary, trusted)
	if err != nil {
		return VerifiedBinary{}, err
	}
	stmt, err := ParseBinaryStatement(statementBytes)
	if err != nil {
		return VerifiedBinary{}, err
	}
	rawCopy := make([]byte, len(statementBytes))
	copy(rawCopy, statementBytes)
	return VerifiedBinary{
		Statement:    stmt,
		RawStatement: rawCopy,
		Signer:       signer,
	}, nil
}

// VerifyImage verifies signatureArmor over exact statementBytes under
// NamespaceImage against trusted, then strictly parses statementBytes as an
// ImageStatement. Untrusted bytes are never parsed before verification succeeds.
func VerifyImage(statementBytes, signatureArmor []byte, trusted []PublicKey) (VerifiedImage, error) {
	signer, err := Verify(statementBytes, signatureArmor, NamespaceImage, trusted)
	if err != nil {
		return VerifiedImage{}, err
	}
	stmt, err := ParseImageStatement(statementBytes)
	if err != nil {
		return VerifiedImage{}, err
	}
	rawCopy := make([]byte, len(statementBytes))
	copy(rawCopy, statementBytes)
	return VerifiedImage{
		Statement:    stmt,
		RawStatement: rawCopy,
		Signer:       signer,
	}, nil
}

type parsedSSHSIG struct {
	signer    PublicKey
	namespace string
	reserved  []byte
	sigBytes  []byte
}

func parseSSHSIGBlob(blob []byte) (parsedSSHSIG, error) {
	const headerLen = len(sshsigMagic) + 4
	if len(blob) < headerLen {
		return parsedSSHSIG{}, fmt.Errorf("%w: blob too short", ErrMalformedSignature)
	}
	if string(blob[:len(sshsigMagic)]) != sshsigMagic {
		return parsedSSHSIG{}, fmt.Errorf("%w: invalid SSHSIG magic", ErrMalformedSignature)
	}
	version := binary.BigEndian.Uint32(blob[len(sshsigMagic):headerLen])
	if version != sshsigVersion {
		return parsedSSHSIG{}, fmt.Errorf("%w: unsupported SSHSIG version %d", ErrMalformedSignature, version)
	}

	r := sshReader{rem: blob[headerLen:]}

	pubkeyBlob, err := r.readString()
	if err != nil {
		return parsedSSHSIG{}, fmt.Errorf("%w: publickey: %w", ErrMalformedSignature, err)
	}
	signer, err := parsePublicKeyWireBlob(pubkeyBlob)
	if err != nil {
		return parsedSSHSIG{}, err
	}

	nsBytes, err := r.readString()
	if err != nil {
		return parsedSSHSIG{}, fmt.Errorf("%w: namespace: %w", ErrMalformedSignature, err)
	}
	if len(nsBytes) == 0 {
		return parsedSSHSIG{}, fmt.Errorf("%w: namespace is empty", ErrMalformedSignature)
	}

	reserved, err := r.readString()
	if err != nil {
		return parsedSSHSIG{}, fmt.Errorf("%w: reserved: %w", ErrMalformedSignature, err)
	}

	hashAlgBytes, err := r.readString()
	if err != nil {
		return parsedSSHSIG{}, fmt.Errorf("%w: hash_alg: %w", ErrMalformedSignature, err)
	}
	hashAlg := string(hashAlgBytes)
	if hashAlg != sshsigHashSHA512 {
		return parsedSSHSIG{}, fmt.Errorf("%w: unsupported hash algorithm %q", ErrMalformedSignature, hashAlg)
	}

	sigBlob, err := r.readString()
	if err != nil {
		return parsedSSHSIG{}, fmt.Errorf("%w: signature: %w", ErrMalformedSignature, err)
	}
	if len(r.rem) != 0 {
		return parsedSSHSIG{}, fmt.Errorf("%w: trailing bytes after signature blob", ErrMalformedSignature)
	}

	sigBytes, err := parseSignatureWireBlob(sigBlob)
	if err != nil {
		return parsedSSHSIG{}, err
	}

	return parsedSSHSIG{
		signer:    signer,
		namespace: string(nsBytes),
		reserved:  reserved,
		sigBytes:  sigBytes,
	}, nil
}

func parsePublicKeyWireBlob(blob []byte) (PublicKey, error) {
	r := sshReader{rem: blob}
	keyTypeBytes, err := r.readString()
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: missing wire key type: %w", ErrMalformedPublicKey, err)
	}
	keyType := string(keyTypeBytes)
	if keyType == "" {
		return PublicKey{}, fmt.Errorf("%w: empty wire key type", ErrMalformedPublicKey)
	}
	if keyType != KeyTypeEd25519 {
		return PublicKey{}, &UnsupportedKeyTypeError{KeyType: keyType}
	}
	rawKey, err := r.readString()
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: missing Ed25519 key bytes: %w", ErrMalformedPublicKey, err)
	}
	if len(r.rem) != 0 {
		return PublicKey{}, fmt.Errorf("%w: trailing bytes in public key blob", ErrMalformedPublicKey)
	}
	return PublicKeyFromEd25519(rawKey, "")
}

func parseSignatureWireBlob(blob []byte) ([]byte, error) {
	r := sshReader{rem: blob}
	sigTypeBytes, err := r.readString()
	if err != nil {
		return nil, fmt.Errorf("%w: missing signature algorithm: %w", ErrMalformedSignature, err)
	}
	sigType := string(sigTypeBytes)
	if sigType == "" {
		return nil, fmt.Errorf("%w: empty signature algorithm", ErrMalformedSignature)
	}
	if sigType != KeyTypeEd25519 {
		return nil, &UnsupportedKeyTypeError{KeyType: sigType}
	}
	sigBytes, err := r.readString()
	if err != nil {
		return nil, fmt.Errorf("%w: missing signature bytes: %w", ErrMalformedSignature, err)
	}
	if len(r.rem) != 0 {
		return nil, fmt.Errorf("%w: trailing bytes in signature blob", ErrMalformedSignature)
	}
	if len(sigBytes) != ed25519.SignatureSize {
		return nil, fmt.Errorf("%w: expected %d-byte Ed25519 signature, got %d", ErrMalformedSignature, ed25519.SignatureSize, len(sigBytes))
	}
	return sigBytes, nil
}

func classifyNonEd25519KeyLine(keyType, blobB64 string) error {
	if strings.ContainsAny(keyType, "=,\\\"") {
		return fmt.Errorf("%w: authorized_keys options are not allowed", ErrMalformedPublicKey)
	}
	if isKnownNonEd25519KeyType(keyType) {
		return &UnsupportedKeyTypeError{KeyType: keyType}
	}
	// Check whether the second token decodes as an SSH wire blob whose embedded
	// key type matches keyType, distinguishing an unsupported key type from an
	// authorized_keys option token like "no-pty".
	blob, err := base64.StdEncoding.DecodeString(blobB64)
	if err == nil {
		r := sshReader{rem: blob}
		wireType, readErr := r.readString()
		if readErr == nil {
			if string(wireType) == keyType {
				return &UnsupportedKeyTypeError{KeyType: keyType}
			}
		}
	}
	return fmt.Errorf("%w: unrecognized key type or options %q", ErrMalformedPublicKey, keyType)
}

func isKnownNonEd25519KeyType(keyType string) bool {
	switch keyType {
	case "ssh-rsa", "ssh-dss",
		"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
		"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com":
		return true
	default:
		return strings.HasSuffix(keyType, "-cert-v01@openssh.com")
	}
}

func hasValidTrustedKey(trusted []PublicKey) bool {
	for _, k := range trusted {
		if k.IsValid() {
			return true
		}
	}
	return false
}

func findTrustedKey(candidate PublicKey, trusted []PublicKey) (PublicKey, bool) {
	for _, k := range trusted {
		if k.Equal(candidate) {
			return k, true
		}
	}
	return PublicKey{}, false
}

func buildPreimage(namespace string, reserved, msgHash []byte) []byte {
	n := len(sshsigMagic) + 4 + len(namespace) + 4 + len(reserved) + 4 + len(sshsigHashSHA512) + 4 + len(msgHash)
	buf := make([]byte, 0, n)
	buf = append(buf, sshsigMagic...)
	buf = appendSSHString(buf, []byte(namespace))
	buf = appendSSHString(buf, reserved)
	buf = appendSSHString(buf, []byte(sshsigHashSHA512))
	buf = appendSSHString(buf, msgHash)
	return buf
}

func appendSSHString(dst, data []byte) []byte {
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(data)))
	return append(dst, data...)
}

type sshReader struct {
	rem []byte
}

func (r *sshReader) readString() ([]byte, error) {
	if len(r.rem) < 4 {
		return nil, errors.New("truncated length prefix")
	}
	length := binary.BigEndian.Uint32(r.rem[:4])
	r.rem = r.rem[4:]
	if uint64(length) > uint64(len(r.rem)) {
		return nil, errors.New("truncated string payload")
	}
	out := r.rem[:length]
	r.rem = r.rem[length:]
	return out, nil
}

func cutWhitespace(s string) (head, tail string, found bool) {
	for i := range len(s) {
		if isASCIIWhitespace(s[i]) {
			head = s[:i]
			j := i
			for j < len(s) && isASCIIWhitespace(s[j]) {
				j++
			}
			return head, s[j:], true
		}
	}
	return s, "", false
}

func isASCIIWhitespace(b byte) bool {
	switch b {
	case ' ', '\t':
		return true
	default:
		return false
	}
}
