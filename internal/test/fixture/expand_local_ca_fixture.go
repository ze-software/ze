// Design: docs/functional-tests.md -- process orchestration, a file that carries the local CA's PEM
// Related: register_expand_local_ca.go -- the registration of this writer

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// localCACertificateFile and localCAKeyFile are the names Ze gives the two
	// halves of a local CA in its location directory.
	localCACertificateFile = "ca-cert.pem"
	localCAKeyFile         = "ca-key.pem"

	localCACertificateWord       = "@CA-CERTIFICATE@"
	localCACertificateQuotedWord = "@CA-CERTIFICATE-QUOTED@"
	localCABundleWord            = "@CA-BUNDLE@"
	localCABundleQuotedWord      = "@CA-BUNDLE-QUOTED@"
)

// expandLocalCA implements
// `le test fixture runner/expand-local-ca <directory> <src> <dst>`: it writes
// src to dst with each word replaced by the PEM the local CA directory holds.
// A bundle is the certificate, then the signing key. A quoted word becomes one
// double-quoted string whose newlines are \n, which is how JSON and a set line
// spell it.
func expandLocalCA(_ context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: runner/expand-local-ca <directory> <src> <dst>")
	}
	directory, source, destination := args[0], args[1], args[2]
	certificate, err := readLocalCAPEM(directory, localCACertificateFile, "BEGIN CERTIFICATE")
	if err != nil {
		return err
	}
	key, err := readLocalCAPEM(directory, localCAKeyFile, "PRIVATE KEY")
	if err != nil {
		return err
	}
	content, err := os.ReadFile(source) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return fmt.Errorf("read the source: %w", err)
	}
	bundle := certificate + key
	expanded := strings.NewReplacer(
		localCACertificateWord, certificate,
		localCACertificateQuotedWord, strconv.Quote(certificate),
		localCABundleWord, bundle,
		localCABundleQuotedWord, strconv.Quote(bundle),
	).Replace(string(content))
	if expanded == string(content) {
		return fmt.Errorf("%s holds no local CA word, so there is nothing to expand", source)
	}
	if err := busWriteAtomicFile(destination, expanded); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: wrote ").Str(destination).Byte('\n').StdOut()
}

// readLocalCAPEM answers one half of the CA, and refuses a file without the
// text its PEM header carries: an empty half would expand to nothing.
func readLocalCAPEM(directory, name, header string) (string, error) {
	content, err := os.ReadFile(filepath.Join(directory, name)) //nolint:gosec // the .ci names a directory of its own work directory
	if err != nil {
		return "", fmt.Errorf("read the local CA: %w", err)
	}
	if !strings.Contains(string(content), header) {
		return "", fmt.Errorf("%s in %s holds no %q", name, directory, header)
	}
	return string(content), nil
}
