// Design: docs/architecture/appliance/self-update.md -- OpenSSH SSHSIG signature verification.
// Related: statement.go, sign.go -- statement schemas and SSHSIG signature generation.

package updatesig

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const (
	// KeyTypeECDSAP384 is the OpenSSH ECDSA NIST P-384 key type accepted for update signatures.
	KeyTypeECDSAP384 = "ecdsa-sha2-nistp384"
	// KeyTypeMLDSA87 is the OpenSSH pure ML-DSA-87 key type accepted for update signatures.
	KeyTypeMLDSA87 = "ssh-mldsa-87"
	// SupportedKeyTypesSummary names every accepted SSH key type for user-facing messages.
	SupportedKeyTypesSummary = KeyTypeECDSAP384 + " or " + KeyTypeMLDSA87

	ecdsaCurveNISTP384  = "nistp384"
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
	// ErrSignatureInvalid is returned when signature verification fails.
	ErrSignatureInvalid = errors.New("SSH signature verification failed")
	// ErrUnknownKey is wrapped by UnknownKeyError so callers can match with errors.Is.
	ErrUnknownKey = errors.New("signing key is not trusted")
)

// IsSupportedKeyType reports whether keyType is accepted for Ze update signatures.
// Future composite types such as OpenSSH's ssh-mldsa87-p384 register here alongside
// a matching publicKeyImpl implementation.
func IsSupportedKeyType(keyType string) bool {
	switch keyType {
	case KeyTypeECDSAP384, KeyTypeMLDSA87:
		return true
	default:
		return false
	}
}

// UnsupportedKeyTypeError reports an OpenSSH key or signature type outside the
// accepted set (ecdsa-sha2-nistp384 and ssh-mldsa-87).
type UnsupportedKeyTypeError struct {
	KeyType string
}

// Error implements error.
func (e *UnsupportedKeyTypeError) Error() string {
	return "unsupported SSH key type " + e.KeyType + ": only " + SupportedKeyTypesSummary + " is accepted"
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

// UnknownKeyError reports a signature created by a supported key that is absent
// from the trusted key set.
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

// publicKeyImpl is the sealed per-algorithm verifier carried inside PublicKey.
// Adding a new algorithm (such as composite ssh-mldsa87-p384 once x/crypto/ssh
// ships it) adds one implementation here and one arm in parsePublicKeyWireBlob.
type publicKeyImpl interface {
	keyType() string
	validateSignatureBlob(sigBlob []byte) error
	verifyPreimage(preimage, sigBlob []byte) error
}

type ecdsaP384Key struct {
	key *ecdsa.PublicKey
}

func (k ecdsaP384Key) keyType() string {
	return KeyTypeECDSAP384
}

func (k ecdsaP384Key) validateSignatureBlob(sigBlob []byte) error {
	_, _, err := parseECDSAP384SignatureBlob(sigBlob)
	return err
}

func (k ecdsaP384Key) verifyPreimage(preimage, sigBlob []byte) error {
	r, s, err := parseECDSAP384SignatureBlob(sigBlob)
	if err != nil {
		return err
	}
	digest := sha512.Sum384(preimage)
	if !ecdsa.Verify(k.key, digest[:], r, s) {
		return ErrSignatureInvalid
	}
	return nil
}

type mldsa87Key struct {
	key *mldsa.PublicKey
}

func (k mldsa87Key) keyType() string {
	return KeyTypeMLDSA87
}

func (k mldsa87Key) validateSignatureBlob(sigBlob []byte) error {
	want := mldsa.MLDSA87().SignatureSize()
	if len(sigBlob) != want {
		return fmt.Errorf("%w: expected %d-byte ML-DSA-87 signature, got %d", ErrMalformedSignature, want, len(sigBlob))
	}
	return nil
}

func (k mldsa87Key) verifyPreimage(preimage, sigBlob []byte) error {
	if err := k.validateSignatureBlob(sigBlob); err != nil {
		return err
	}
	// Pure ML-DSA-87 with empty context per draft-sfluhrer-ssh-mldsa-08 Sections 6 and 8.
	if err := mldsa.Verify(k.key, preimage, sigBlob, nil); err != nil {
		return ErrSignatureInvalid
	}
	return nil
}

// PublicKey is a validated OpenSSH public key of an accepted update signing
// algorithm (ecdsa-sha2-nistp384 or ssh-mldsa-87).
//
// Zero contract: the zero value PublicKey{} is invalid (IsValid reports false)
// and is never accepted by SignWith or matched by Verify. Construct values
// through ParsePublicKey, ParseAuthorizedKeys, PublicKeyFromECDSA,
// PublicKeyFromMLDSA87, GenerateKey, or GenerateMLDSA87Key. Safe for
// concurrent read use.
type PublicKey struct {
	impl        publicKeyImpl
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

// PublicKeyFromECDSA constructs a validated PublicKey from a NIST P-384 ECDSA
// public key and an optional single-line comment.
func PublicKeyFromECDSA(pub *ecdsa.PublicKey, comment string) (PublicKey, error) {
	if pub == nil {
		return PublicKey{}, fmt.Errorf("%w: ECDSA public key is nil", ErrMalformedPublicKey)
	}
	if pub.Curve != elliptic.P384() {
		return PublicKey{}, &UnsupportedKeyTypeError{KeyType: sshECDSAKeyTypeName(pub.Curve)}
	}
	if strings.ContainsAny(comment, "\r\n") {
		return PublicKey{}, fmt.Errorf("%w: comment must be a single line", ErrMalformedPublicKey)
	}
	qBytes, err := pub.Bytes()
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: invalid P-384 public key: %w", ErrMalformedPublicKey, err)
	}
	keyCopy, err := ecdsa.ParseUncompressedPublicKey(elliptic.P384(), qBytes)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: invalid P-384 public key: %w", ErrMalformedPublicKey, err)
	}

	blob := make([]byte, 0, 4+len(KeyTypeECDSAP384)+4+len(ecdsaCurveNISTP384)+4+len(qBytes))
	blob = appendSSHString(blob, []byte(KeyTypeECDSAP384))
	blob = appendSSHString(blob, []byte(ecdsaCurveNISTP384))
	blob = appendSSHString(blob, qBytes)

	return newValidatedPublicKey(ecdsaP384Key{key: keyCopy}, blob, comment), nil
}

// PublicKeyFromMLDSA87 constructs a validated PublicKey from a FIPS 204
// ML-DSA-87 public key and an optional single-line comment.
func PublicKeyFromMLDSA87(pub *mldsa.PublicKey, comment string) (PublicKey, error) {
	if pub == nil {
		return PublicKey{}, fmt.Errorf("%w: ML-DSA public key is nil", ErrMalformedPublicKey)
	}
	if pub.Parameters() != mldsa.MLDSA87() {
		return PublicKey{}, &UnsupportedKeyTypeError{KeyType: sshMLDSAKeyTypeName(pub.Parameters())}
	}
	if strings.ContainsAny(comment, "\r\n") {
		return PublicKey{}, fmt.Errorf("%w: comment must be a single line", ErrMalformedPublicKey)
	}
	raw := pub.Bytes()
	keyCopy, err := mldsa.NewPublicKey(mldsa.MLDSA87(), raw)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: invalid ML-DSA-87 public key: %w", ErrMalformedPublicKey, err)
	}

	blob := make([]byte, 0, 4+len(KeyTypeMLDSA87)+4+len(raw))
	blob = appendSSHString(blob, []byte(KeyTypeMLDSA87))
	blob = appendSSHString(blob, raw)

	return newValidatedPublicKey(mldsa87Key{key: keyCopy}, blob, comment), nil
}

func sshECDSAKeyTypeName(curve elliptic.Curve) string {
	switch curve {
	case elliptic.P256():
		return "ecdsa-sha2-nistp256"
	case elliptic.P384():
		return KeyTypeECDSAP384
	case elliptic.P521():
		return "ecdsa-sha2-nistp521"
	case nil:
		return "ecdsa-unknown"
	default:
		return "ecdsa-" + curve.Params().Name
	}
}

func sshMLDSAKeyTypeName(params mldsa.Parameters) string {
	switch params {
	case mldsa.MLDSA44():
		return "ssh-mldsa-44"
	case mldsa.MLDSA65():
		return "ssh-mldsa-65"
	case mldsa.MLDSA87():
		return KeyTypeMLDSA87
	default:
		return params.String()
	}
}

func newValidatedPublicKey(impl publicKeyImpl, blob []byte, comment string) PublicKey {
	sum := sha256.Sum256(blob)
	fp := fingerprintPrefix + base64.RawStdEncoding.EncodeToString(sum[:])
	return PublicKey{
		impl:        impl,
		blob:        blob,
		fingerprint: fp,
		comment:     strings.TrimSpace(comment),
	}
}

// WithComment returns a copy of k carrying the single-line comment.
func (k PublicKey) WithComment(comment string) (PublicKey, error) {
	if !k.IsValid() {
		return PublicKey{}, fmt.Errorf("%w: public key is invalid", ErrMalformedPublicKey)
	}
	if strings.ContainsAny(comment, "\r\n") {
		return PublicKey{}, fmt.Errorf("%w: comment must be a single line", ErrMalformedPublicKey)
	}
	out := k
	out.comment = strings.TrimSpace(comment)
	return out, nil
}

// ParsePublicKey parses a single plain OpenSSH public key line of the form
// "<type> <base64> [comment]". Multi-line input, authorized_keys options, and
// any key type other than ecdsa-sha2-nistp384 or ssh-mldsa-87 are refused.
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

	if !IsSupportedKeyType(keyType) {
		return PublicKey{}, classifyUnsupportedKeyLine(keyType, blobB64)
	}

	blob, err := base64.StdEncoding.DecodeString(blobB64)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: invalid base64 key blob: %w", ErrMalformedPublicKey, err)
	}
	pk, err := parsePublicKeyWireBlob(blob)
	if err != nil {
		return PublicKey{}, err
	}
	if pk.Type() != keyType {
		return PublicKey{}, fmt.Errorf("%w: key line type %q does not match wire blob type %q", ErrMalformedPublicKey, keyType, pk.Type())
	}
	pk.comment = strings.TrimSpace(comment)
	return pk, nil
}

// ParseAuthorizedKeys parses newline-separated OpenSSH public keys, skipping
// blank lines and '#' comment lines. Any malformed line, option-bearing line,
// or unsupported key type refuses the entire input without returning partial
// keys.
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

// IsValid reports whether k holds a validated public key.
func (k PublicKey) IsValid() bool {
	return k.impl != nil && len(k.blob) > 0
}

// Fingerprint returns the OpenSSH SHA256 fingerprint ("SHA256:<base64>").
func (k PublicKey) Fingerprint() string {
	return k.fingerprint
}

// Type returns the OpenSSH algorithm identifier for a valid key, or "" for the
// zero value.
func (k PublicKey) Type() string {
	if !k.IsValid() {
		return ""
	}
	return k.impl.keyType()
}

// Comment returns the optional single-line key comment.
func (k PublicKey) Comment() string {
	return k.comment
}

// WireBlob returns a fresh copy of the SSH wire public-key blob.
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
	b.WriteString(k.impl.keyType())
	b.WriteByte(' ')
	b.WriteString(base64.StdEncoding.EncodeToString(k.blob))
	if k.comment != "" {
		b.WriteByte(' ')
		b.WriteString(k.comment)
	}
	return b.String()
}

// Equal reports whether k and other represent the same valid public key.
// Two invalid zero keys are never considered equal.
func (k PublicKey) Equal(other PublicKey) bool {
	if !k.IsValid() {
		return false
	}
	if !other.IsValid() {
		return false
	}
	return subtle.ConstantTimeCompare(k.blob, other.blob) == 1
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
// RFC 5656 ecdsa-sha2-nistp384 public key blob:
//   string("ecdsa-sha2-nistp384") || string("nistp384") || string(Q[97])
//
// RFC 5656 ecdsa-sha2-nistp384 signature blob:
//   string("ecdsa-sha2-nistp384") || string(mpint(r) || mpint(s))
//
// draft-sfluhrer-ssh-mldsa-08 ssh-mldsa-87 public key blob:
//   string("ssh-mldsa-87") || string(mldsa87_pubkey[2592])
//
// draft-sfluhrer-ssh-mldsa-08 ssh-mldsa-87 signature blob:
//   string("ssh-mldsa-87") || string(mldsa87_signature[4627])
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
// Only ecdsa-sha2-nistp384 and ssh-mldsa-87 keys with sha512 outer hashing are
// accepted.

// Verify verifies an armored OpenSSH SSHSIG over message under
// expectedNamespace against trusted. It accepts only ecdsa-sha2-nistp384 and
// ssh-mldsa-87 keys with sha512 outer hashing and fails closed when trusted
// contains no valid keys.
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
	if err := matched.impl.verifyPreimage(preimage, parsed.sigBytes); err != nil {
		return PublicKey{}, err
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

	sigBytes, err := parseSignatureWireBlob(sigBlob, signer)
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

	switch keyType {
	case KeyTypeECDSAP384:
		return parseECDSAP384PublicKeyTail(&r)
	case KeyTypeMLDSA87:
		return parseMLDSA87PublicKeyTail(&r)
	default:
		return PublicKey{}, &UnsupportedKeyTypeError{KeyType: keyType}
	}
}

func parseECDSAP384PublicKeyTail(r *sshReader) (PublicKey, error) {
	curveBytes, err := r.readString()
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: missing ECDSA curve name: %w", ErrMalformedPublicKey, err)
	}
	if string(curveBytes) != ecdsaCurveNISTP384 {
		return PublicKey{}, fmt.Errorf("%w: expected ECDSA curve %q, got %q", ErrMalformedPublicKey, ecdsaCurveNISTP384, string(curveBytes))
	}
	qBytes, err := r.readString()
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: missing ECDSA public point: %w", ErrMalformedPublicKey, err)
	}
	if len(r.rem) != 0 {
		return PublicKey{}, fmt.Errorf("%w: trailing bytes in public key blob", ErrMalformedPublicKey)
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P384(), qBytes)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: invalid P-384 public point: %w", ErrMalformedPublicKey, err)
	}
	return PublicKeyFromECDSA(pub, "")
}

func parseMLDSA87PublicKeyTail(r *sshReader) (PublicKey, error) {
	rawKey, err := r.readString()
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: missing ML-DSA-87 key bytes: %w", ErrMalformedPublicKey, err)
	}
	if len(r.rem) != 0 {
		return PublicKey{}, fmt.Errorf("%w: trailing bytes in public key blob", ErrMalformedPublicKey)
	}
	pub, err := mldsa.NewPublicKey(mldsa.MLDSA87(), rawKey)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: invalid ML-DSA-87 public key: %w", ErrMalformedPublicKey, err)
	}
	return PublicKeyFromMLDSA87(pub, "")
}

func parseSignatureWireBlob(blob []byte, signer PublicKey) ([]byte, error) {
	r := sshReader{rem: blob}
	sigTypeBytes, err := r.readString()
	if err != nil {
		return nil, fmt.Errorf("%w: missing signature algorithm: %w", ErrMalformedSignature, err)
	}
	sigType := string(sigTypeBytes)
	if sigType == "" {
		return nil, fmt.Errorf("%w: empty signature algorithm", ErrMalformedSignature)
	}
	if !IsSupportedKeyType(sigType) {
		return nil, &UnsupportedKeyTypeError{KeyType: sigType}
	}
	if sigType != signer.Type() {
		return nil, fmt.Errorf("%w: signature algorithm %q does not match signer key type %q", ErrMalformedSignature, sigType, signer.Type())
	}
	sigBytes, err := r.readString()
	if err != nil {
		return nil, fmt.Errorf("%w: missing signature bytes: %w", ErrMalformedSignature, err)
	}
	if len(r.rem) != 0 {
		return nil, fmt.Errorf("%w: trailing bytes in signature blob", ErrMalformedSignature)
	}
	if err := signer.impl.validateSignatureBlob(sigBytes); err != nil {
		return nil, err
	}
	return sigBytes, nil
}

func parseECDSAP384SignatureBlob(blob []byte) (rVal, sVal *big.Int, err error) {
	sr := sshReader{rem: blob}
	rVal, err = sr.readPositiveMPInt()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: ECDSA r: %w", ErrMalformedSignature, err)
	}
	sVal, err = sr.readPositiveMPInt()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: ECDSA s: %w", ErrMalformedSignature, err)
	}
	if len(sr.rem) != 0 {
		return nil, nil, fmt.Errorf("%w: trailing bytes in ECDSA signature", ErrMalformedSignature)
	}
	order := elliptic.P384().Params().N
	if rVal.Cmp(order) >= 0 {
		return nil, nil, fmt.Errorf("%w: ECDSA r out of curve order range", ErrMalformedSignature)
	}
	if sVal.Cmp(order) >= 0 {
		return nil, nil, fmt.Errorf("%w: ECDSA s out of curve order range", ErrMalformedSignature)
	}
	return rVal, sVal, nil
}

func classifyUnsupportedKeyLine(keyType, blobB64 string) error {
	if strings.ContainsAny(keyType, "=,\\\"") {
		return fmt.Errorf("%w: authorized_keys options are not allowed", ErrMalformedPublicKey)
	}
	if isKnownUnsupportedKeyType(keyType) {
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

func isKnownUnsupportedKeyType(keyType string) bool {
	switch keyType {
	case "ssh-ed25519", "ssh-rsa", "ssh-dss",
		"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp521",
		"ssh-mldsa-44", "ssh-mldsa-65",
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

func appendSSHMPInt(dst []byte, v *big.Int) []byte {
	raw := v.Bytes()
	if len(raw) == 0 {
		return appendSSHString(dst, nil)
	}
	if raw[0]&0x80 != 0 {
		dst = binary.BigEndian.AppendUint32(dst, uint32(len(raw)+1))
		dst = append(dst, 0x00)
		return append(dst, raw...)
	}
	return appendSSHString(dst, raw)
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

// readPositiveMPInt decodes a strictly positive RFC 4251 Section 5 mpint.
func (r *sshReader) readPositiveMPInt() (*big.Int, error) {
	raw, err := r.readString()
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, errors.New("zero mpint")
	}
	if raw[0]&0x80 != 0 {
		return nil, errors.New("negative mpint")
	}
	if raw[0] == 0x00 {
		if len(raw) < 2 {
			return nil, errors.New("non-minimal mpint")
		}
		if raw[1]&0x80 == 0 {
			return nil, errors.New("non-minimal mpint")
		}
	}
	v := new(big.Int).SetBytes(raw)
	if v.Sign() <= 0 {
		return nil, errors.New("non-positive mpint")
	}
	return v, nil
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
