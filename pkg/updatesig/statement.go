// Design: docs/architecture/appliance/self-update.md -- signed binary and image update statements.
// Related: verify.go, sign.go -- OpenSSH SSHSIG verification and signing over exact statement bytes.

// Package updatesig implements OpenSSH SSHSIG signing and verification over
// exact-bytes JSON update statements for Ze daemon binaries and appliance
// images. It imports only the Go standard library so it can be bridged into
// the minimal gokrazy appliance init without external module dependencies.
package updatesig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	// FormatBinary identifies a signed binary self-update statement.
	FormatBinary = "ze-update-statement-1"
	// FormatImage identifies a signed appliance image update statement.
	FormatImage = "ze-image-statement-1"

	// NamespaceBinary is the SSHSIG namespace for binary self-update statements.
	NamespaceBinary = "ze-update@ze-software.net"
	// NamespaceImage is the SSHSIG namespace for appliance image statements.
	NamespaceImage = "ze-image@ze-software.net"

	// FlavorDistro identifies a standalone Linux distribution binary.
	FlavorDistro = "distro"
	// FlavorAppliance identifies an appliance image binary.
	FlavorAppliance = "appliance"

	// MaxBinarySize is the maximum binary payload size accepted in a BinaryStatement (500 MiB).
	MaxBinarySize int64 = 500 * 1024 * 1024
	// MaxStatementBytes bounds raw statement JSON input before decoding.
	MaxStatementBytes = 64 * 1024
	// MaxSignatureBytes bounds armored SSHSIG input before PEM decoding.
	MaxSignatureBytes = 16 * 1024

	// maxMBRSize bounds the MBR boot-code payload to one 512-byte disk sector.
	maxMBRSize int64 = 512
	// sha256HexLen is the exact length of a lowercase hex-encoded SHA-256 digest.
	sha256HexLen = 64
)

// ErrInvalidStatement is wrapped by errors returned when statement bytes fail
// strict JSON decoding or field validation.
var ErrInvalidStatement = errors.New("invalid update statement")

// BinaryManifest is the JSON wire envelope served at version.json.
// Statement holds the base64-encoded exact bytes of a BinaryStatement JSON
// document, and Signature holds the armored SSHSIG over those exact bytes.
// Paused and DownloadURL remain unsigned because a server can always withhold
// updates and the signed digest gates acceptance of any downloaded binary.
type BinaryManifest struct {
	Statement   string `json:"statement"`
	Signature   string `json:"signature"`
	Paused      bool   `json:"paused,omitempty"`
	DownloadURL string `json:"download-url,omitempty"`
}

// BinaryStatement is the signed payload describing one Ze daemon binary release.
type BinaryStatement struct {
	Format         string    `json:"format"`
	Version        string    `json:"version"`
	OS             string    `json:"os"`
	Arch           string    `json:"arch"`
	Flavor         string    `json:"flavor"`
	SHA256         string    `json:"sha256"`
	Size           int64     `json:"size"`
	MinimumVersion string    `json:"minimum-version,omitempty"`
	Issued         time.Time `json:"issued"`
}

// PartDigest holds the lowercase hex SHA-256 digest and exact byte size of an
// image or partition payload.
type PartDigest struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// SBOMDigest binds an ImageStatement to the SPDX 2.3 SBOM file shipped beside
// the appliance disk image.
type SBOMDigest struct {
	SHA256 string `json:"sha256"`
	Name   string `json:"name"`
}

// ImageStatement is the signed payload describing one Ze appliance disk image
// and the push payloads extracted from it.
type ImageStatement struct {
	Format    string     `json:"format"`
	Version   string     `json:"version"`
	Appliance string     `json:"appliance"`
	Arch      string     `json:"arch"`
	Issued    time.Time  `json:"issued"`
	Image     PartDigest `json:"image"`
	Root      PartDigest `json:"root"`
	Boot      PartDigest `json:"boot"`
	MBR       PartDigest `json:"mbr"`
	SBOM      SBOMDigest `json:"sbom"`
}

// ParseBinaryStatement strictly decodes and validates raw JSON bytes as a
// BinaryStatement. Unknown fields, trailing tokens, missing required fields,
// invalid SHA-256 digests, and out-of-range sizes are refused.
func ParseBinaryStatement(raw []byte) (BinaryStatement, error) {
	var stmt BinaryStatement
	if err := decodeStrictJSON(raw, &stmt); err != nil {
		return BinaryStatement{}, err
	}
	if stmt.Format != FormatBinary {
		return BinaryStatement{}, fmt.Errorf("%w: format %q, want %q", ErrInvalidStatement, stmt.Format, FormatBinary)
	}
	if stmt.Version == "" {
		return BinaryStatement{}, fmt.Errorf("%w: version is required", ErrInvalidStatement)
	}
	if stmt.OS == "" {
		return BinaryStatement{}, fmt.Errorf("%w: os is required", ErrInvalidStatement)
	}
	if stmt.Arch == "" {
		return BinaryStatement{}, fmt.Errorf("%w: arch is required", ErrInvalidStatement)
	}
	switch stmt.Flavor {
	case FlavorDistro, FlavorAppliance:
	default:
		return BinaryStatement{}, fmt.Errorf("%w: unsupported flavor %q", ErrInvalidStatement, stmt.Flavor)
	}
	if err := validateSHA256("binary", stmt.SHA256); err != nil {
		return BinaryStatement{}, err
	}
	if stmt.Size < 1 {
		return BinaryStatement{}, fmt.Errorf("%w: binary size %d must be at least 1", ErrInvalidStatement, stmt.Size)
	}
	if stmt.Size > MaxBinarySize {
		return BinaryStatement{}, fmt.Errorf("%w: binary size %d exceeds maximum %d", ErrInvalidStatement, stmt.Size, MaxBinarySize)
	}
	if stmt.Issued.IsZero() {
		return BinaryStatement{}, fmt.Errorf("%w: issued timestamp is required", ErrInvalidStatement)
	}
	stmt.Issued = stmt.Issued.UTC()
	return stmt, nil
}

// ParseImageStatement strictly decodes and validates raw JSON bytes as an
// ImageStatement. Unknown fields, trailing tokens, missing required fields,
// invalid SHA-256 digests, and non-positive part sizes are refused.
func ParseImageStatement(raw []byte) (ImageStatement, error) {
	var stmt ImageStatement
	if err := decodeStrictJSON(raw, &stmt); err != nil {
		return ImageStatement{}, err
	}
	if stmt.Format != FormatImage {
		return ImageStatement{}, fmt.Errorf("%w: format %q, want %q", ErrInvalidStatement, stmt.Format, FormatImage)
	}
	if stmt.Version == "" {
		return ImageStatement{}, fmt.Errorf("%w: version is required", ErrInvalidStatement)
	}
	if stmt.Appliance == "" {
		return ImageStatement{}, fmt.Errorf("%w: appliance is required", ErrInvalidStatement)
	}
	if stmt.Arch == "" {
		return ImageStatement{}, fmt.Errorf("%w: arch is required", ErrInvalidStatement)
	}
	if stmt.Issued.IsZero() {
		return ImageStatement{}, fmt.Errorf("%w: issued timestamp is required", ErrInvalidStatement)
	}
	stmt.Issued = stmt.Issued.UTC()
	if err := validatePartDigest("image", stmt.Image); err != nil {
		return ImageStatement{}, err
	}
	if err := validatePartDigest("root", stmt.Root); err != nil {
		return ImageStatement{}, err
	}
	if err := validatePartDigest("boot", stmt.Boot); err != nil {
		return ImageStatement{}, err
	}
	if err := validatePartDigest("mbr", stmt.MBR); err != nil {
		return ImageStatement{}, err
	}
	if stmt.MBR.Size > maxMBRSize {
		return ImageStatement{}, fmt.Errorf("%w: mbr size %d exceeds maximum %d", ErrInvalidStatement, stmt.MBR.Size, maxMBRSize)
	}
	if err := validateSBOMDigest(stmt.SBOM); err != nil {
		return ImageStatement{}, err
	}
	return stmt, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	if len(raw) == 0 {
		return fmt.Errorf("%w: statement is empty", ErrInvalidStatement)
	}
	if len(raw) > MaxStatementBytes {
		return fmt.Errorf("%w: statement size %d exceeds maximum %d", ErrInvalidStatement, len(raw), MaxStatementBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidStatement, err)
	}
	var trailing any
	err := dec.Decode(&trailing)
	if err == nil {
		return fmt.Errorf("%w: unexpected trailing JSON value", ErrInvalidStatement)
	}
	if !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: trailing data: %w", ErrInvalidStatement, err)
	}
	return nil
}

func validatePartDigest(field string, part PartDigest) error {
	if err := validateSHA256(field, part.SHA256); err != nil {
		return err
	}
	if part.Size < 1 {
		return fmt.Errorf("%w: %s size %d must be positive", ErrInvalidStatement, field, part.Size)
	}
	return nil
}

func validateSBOMDigest(sbom SBOMDigest) error {
	if sbom.Name == "" {
		return fmt.Errorf("%w: sbom name is required", ErrInvalidStatement)
	}
	if strings.ContainsAny(sbom.Name, "/\\") {
		return fmt.Errorf("%w: sbom name %q must be a file name without path separators", ErrInvalidStatement, sbom.Name)
	}
	if sbom.Name == "." {
		return fmt.Errorf("%w: sbom name %q is invalid", ErrInvalidStatement, sbom.Name)
	}
	if sbom.Name == ".." {
		return fmt.Errorf("%w: sbom name %q is invalid", ErrInvalidStatement, sbom.Name)
	}
	return validateSHA256("sbom", sbom.SHA256)
}

func validateSHA256(field, digest string) error {
	if len(digest) != sha256HexLen {
		return fmt.Errorf("%w: %s sha256 must be %d lowercase hex characters", ErrInvalidStatement, field, sha256HexLen)
	}
	for i := range len(digest) {
		if !isLowerHexByte(digest[i]) {
			return fmt.Errorf("%w: %s sha256 must contain only lowercase hex characters", ErrInvalidStatement, field)
		}
	}
	return nil
}

func isLowerHexByte(b byte) bool {
	switch {
	case b >= '0' && b <= '9':
		return true
	case b >= 'a' && b <= 'f':
		return true
	default:
		return false
	}
}
