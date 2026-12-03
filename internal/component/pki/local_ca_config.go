// Design: docs/architecture/pki/pki-store.md -- configured local CA sources.
// Related: local_ca_source.go -- inspects and activates a parsed source.

package pki

import (
	"bytes"
	"encoding/pem"
	"errors"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// localCAMaterialMax bounds the PEM read from a CA file or inline bundle.
const localCAMaterialMax = 1 << 20

type localCASourceKind uint8

const (
	localCASourceUnknown localCASourceKind = iota
	localCASourceDefault
	localCASourceDirectory
	localCASourceInline
)

// LocalCASource is the active selection in a configuration tree. Callers MUST
// obtain it through ParseLocalCASource before inspecting or comparing it.
type LocalCASource struct {
	kind      localCASourceKind
	directory string
	inline    *Root
}

const (
	localCAConfigPath = "pki local-ca"
	localCATypeFix    = "set pki local-ca type location or set pki local-ca type blob"
	localCABlobFix    = "set pki local-ca blob to one matching CA certificate and ECDSA PKCS#8 private key, both in PEM"
)

// ParseLocalCASource checks the declaration without opening any file or
// activating an issuer. An absent declaration selects the daemon's default.
func ParseLocalCASource(tree *config.Tree) (LocalCASource, error) {
	if tree == nil {
		return LocalCASource{kind: localCASourceDefault}, nil
	}
	pki := tree.GetContainer("pki")
	if pki == nil {
		return LocalCASource{kind: localCASourceDefault}, nil
	}
	if pki.IsInactive() {
		return LocalCASource{kind: localCASourceDefault}, nil
	}
	if _, scalar := activeLocalCAPart(pki, "local-ca"); scalar {
		return LocalCASource{}, opererr.New(localCAConfigPath+" requires a source type",
			"the CA source is a configuration block", localCATypeFix)
	}
	selection := pki.GetContainer("local-ca")
	if selection == nil {
		return LocalCASource{kind: localCASourceDefault}, nil
	}
	if selection.IsInactive() {
		return LocalCASource{kind: localCASourceDefault}, nil
	}

	mode, _ := activeLocalCAPart(selection, "type")
	location, hasLocation := activeLocalCAPart(selection, "location")
	bundle, hasBundle := activeLocalCAPart(selection, "blob")
	switch mode {
	case "location":
		if hasBundle {
			return LocalCASource{}, opererr.New(localCAConfigPath+" has both location and blob settings",
				"source type location accepts a directory path", "delete pki local-ca blob")
		}
		return parseLocalCADirectory(location)
	case "blob":
		if hasLocation {
			return LocalCASource{}, opererr.New(localCAConfigPath+" has both blob and location settings",
				"source type blob accepts an inline PEM bundle", "delete pki local-ca location")
		}
		return parseLocalCAInline(bundle)
	case "":
		return LocalCASource{}, opererr.New(localCAConfigPath+" requires a source type",
			"an explicit CA block must select location or blob", localCATypeFix)
	default:
		return LocalCASource{}, opererr.New(localCAConfigPath+" has an unknown source type",
			"the supported CA source types are location and blob", localCATypeFix)
	}
}

func activeLocalCAPart(node *config.Tree, name string) (string, bool) {
	if node.IsLeafInactive(name) {
		return "", false // Parsed-config doctor may read before inactive leaves are pruned.
	}
	return node.Get(name)
}

func parseLocalCADirectory(location string) (LocalCASource, error) {
	const fix = "set pki local-ca location to the absolute path of a private CA directory"
	if !filepath.IsAbs(location) {
		return LocalCASource{}, opererr.New(localCAConfigPath+" location requires an absolute directory",
			"the CA location must resolve independently of the working directory", fix)
	}
	for part := range strings.SplitSeq(location, string(filepath.Separator)) {
		if part == ".." {
			return LocalCASource{}, opererr.New(localCAConfigPath+" location contains a parent-directory component",
				"the CA directory must open without traversing links or parent directories", fix)
		}
	}
	if strings.ContainsRune(location, '\x00') {
		return LocalCASource{}, opererr.New(localCAConfigPath+" location contains a NUL byte",
			"a NUL byte cannot appear in a filesystem path", fix)
	}
	return LocalCASource{kind: localCASourceDirectory, directory: filepath.Clean(location)}, nil
}

func parseLocalCAInline(bundle string) (LocalCASource, error) {
	if len(bundle) > localCAMaterialMax {
		return LocalCASource{}, opererr.New(localCAConfigPath+" blob is too large",
			"the inline CA bundle must fit within 1 MiB", localCABlobFix)
	}
	root, err := decodeLocalCABundle([]byte(bundle))
	if err != nil {
		// The detailed X.509 error can reproduce bytes from the key or certificate.
		return LocalCASource{}, opererr.New(localCAConfigPath+" blob cannot supply a signing pair",
			"the bundle must contain exactly one CA certificate and its matching ECDSA PKCS#8 private key", localCABlobFix)
	}
	return LocalCASource{kind: localCASourceInline, inline: root}, nil
}

func decodeLocalCABundle(bundle []byte) (*Root, error) {
	var errTwoBlocks = errors.New("expected two PEM blocks")
	first, rest := decodeLocalCAPEM(bundle)
	if first == nil {
		return nil, errTwoBlocks
	}
	second, rest := decodeLocalCAPEM(rest)
	if second == nil {
		return nil, errTwoBlocks
	}
	if len(bytes.TrimSpace(rest)) != 0 {
		return nil, errTwoBlocks
	}
	if first.Type == pemBlockPrivateKey {
		first, second = second, first
	}
	if first.Type != pemBlockCertificate {
		return nil, errRootCertNotPEM
	}
	if second.Type != pemBlockPrivateKey {
		return nil, errRootKeyNotPEM
	}
	return parseRootBlocks(first, second)
}

// decodeLocalCAPEM accepts one plain block at the start of its trimmed input.
// pem.Decode alone can skip malformed leading blocks and resume at a later one.
func decodeLocalCAPEM(data []byte) (*pem.Block, []byte) {
	data = bytes.TrimSpace(data)
	block, rest := pem.Decode(data)
	if block == nil {
		return nil, nil
	}
	if len(block.Headers) != 0 {
		return nil, nil
	}
	consumed := data[:len(data)-len(rest)]
	header, _, _ := bytes.Cut(consumed, []byte{'\n'})
	if string(bytes.TrimSuffix(header, []byte{'\r'})) != "-----BEGIN "+block.Type+"-----" {
		return nil, nil
	}
	if bytes.Count(consumed, []byte("-----BEGIN ")) != 1 {
		return nil, nil
	}
	return block, rest
}

func expectedLocalCABlock(block *pem.Block, rest []byte, kind string) bool {
	return block != nil && block.Type == kind && len(bytes.TrimSpace(rest)) == 0
}

// Equal answers whether both declarations select the same source. For inline
// material the certificate identifies the already matched key pair.
func (s LocalCASource) Equal(other LocalCASource) bool {
	if s.kind != other.kind {
		return false
	}
	switch s.kind {
	case localCASourceUnknown:
		return false
	case localCASourceDefault:
		return true
	case localCASourceDirectory:
		return s.directory == other.directory
	case localCASourceInline:
		return bytes.Equal(s.inline.cert.Raw, other.inline.cert.Raw)
	}
	return false
}

// Description names the selected source without revealing inline material.
func (s LocalCASource) Description() string {
	switch s.kind {
	case localCASourceUnknown:
		return "unresolved local CA source"
	case localCASourceDefault:
		return "daemon store (or process memory for storeless stdin)"
	case localCASourceDirectory:
		return s.directory
	case localCASourceInline:
		return "pki local-ca blob"
	}
	return "unresolved local CA source"
}

// UsesInline reports whether the CA key is carried in the configuration.
func (s LocalCASource) UsesInline() bool { return s.kind == localCASourceInline }

// UsesLocation reports whether inspecting the source opens a configured directory.
func (s LocalCASource) UsesLocation() bool { return s.kind == localCASourceDirectory }
