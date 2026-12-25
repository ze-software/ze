// Design: docs/architecture/address-group-owner.md -- RIR statistics HTTP/HTTPS fetch and TOCTOU-safe local file import
// Design: docs/architecture/resolve.md -- ValidateFetchURL, redact.URL, and no /etc/resolv.conf
// Related: rir_parse.go -- parses downloaded/imported RIR statistics and companion .md5 files
// Related: rir_store.go -- persists validated RIR files into chunked state keys

package addressgroup

import (
	"context"
	"crypto/md5" //nolint:gosec // RIR Statistics Exchange Format Section 7 transfer-consistency checksum alongside HTTPS TLS
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const rirImportSubdir = "rir-import"

var errRIRNotRegularFile = errors.New("address-group: local RIR import path is not a regular file")

func defaultRIRImportDir() string {
	return filepath.Join(resolve.StoreDir(""), rirImportSubdir)
}

// fetchRIRSource reads one RIR delegated-extended statistics file either from
// its configured/default HTTPS (or loopback HTTP) URL or from a local file
// under <config-dir>/rir-import/ opened via os.Root + O_NOFOLLOW, verifying the
// companion .md5 digest when spec.VerifyMD5 is true.
func fetchRIRSource(ctx context.Context, fetcher *urlFetcher, importDir string, spec rirSourceSpec) (body []byte, outcome string, err error) {
	if spec.File != "" {
		return fetchRIRLocal(importDir, spec)
	}
	return fetchRIRHTTP(ctx, fetcher, spec)
}

func fetchRIRHTTP(ctx context.Context, fetcher *urlFetcher, spec rirSourceSpec) (body []byte, outcome string, err error) {
	if err := config.ValidateFetchURL(spec.URL); err != nil {
		return nil, outcomeFailedTransport, err
	}
	if spec.SourceErr != nil {
		return nil, outcomeFailedTransport, spec.SourceErr
	}
	if fetcher == nil {
		return nil, outcomeFailedTransport, errors.New("address-group: HTTP fetcher is not wired")
	}

	raw, fetchOutcome, fetchErr := fetcher.fetchBounded(ctx, spec.URL, spec.SourceAddress, rirMaxFileBytes, rirFetchTimeout)
	if fetchErr != nil {
		return nil, fetchOutcome, redactRIRFetchError(spec, fetchErr)
	}

	if spec.VerifyMD5 {
		md5URL := spec.URL + ".md5"
		md5Raw, md5Outcome, md5Err := fetcher.fetchBounded(ctx, md5URL, spec.SourceAddress, maxRIRMD5Bytes, fetchRequestTimeout)
		if md5Err != nil {
			var tb textbuf.Buffer
			tb.Str("address-group: RIR ").Str(spec.Registry).Str(" companion MD5 fetch ").Str(redact.URL(md5URL)).Str(": ").Err(redact.URLError(md5Err))
			if md5Outcome == outcomeFailedStatus {
				return nil, outcomeFailedChecksum, errors.Join(errRIRMD5Malformed, errors.New(tb.String()))
			}
			if md5Outcome == outcomeFailedTruncated {
				return nil, outcomeFailedChecksum, errors.Join(errRIRMD5Malformed, errors.New(tb.String()))
			}
			return nil, md5Outcome, errors.New(tb.String())
		}
		if err := verifyRIRCompanionMD5(spec, raw, md5Raw); err != nil {
			return nil, outcomeFailedChecksum, err
		}
	}

	return raw, outcomeUpdated, nil
}

func fetchRIRLocal(importDir string, spec rirSourceSpec) (body []byte, outcome string, err error) {
	if err := validateRIRImportFilename(spec.Registry, spec.File); err != nil {
		return nil, outcomeFailedTransport, err
	}
	dir := importDir
	if dir == "" {
		dir = defaultRIRImportDir()
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("address-group: RIR ").Str(spec.Registry).Str(" local import directory ").Str(dir).Str(": ").Err(err)
		return nil, outcomeFailedTransport, errors.New(tb.String())
	}
	defer func() { _ = root.Close() }()

	raw, readOutcome, readErr := readRootRegularFile(root, spec.File, rirMaxFileBytes)
	if readErr != nil {
		var tb textbuf.Buffer
		tb.Str("address-group: RIR ").Str(spec.Registry).Str(" local file ").Str(spec.File).Str(": ").Err(readErr)
		return nil, readOutcome, errors.Join(readErr, errors.New(tb.String()))
	}

	if spec.VerifyMD5 {
		md5File := spec.File + ".md5"
		md5Raw, md5Outcome, md5Err := readRootRegularFile(root, md5File, maxRIRMD5Bytes)
		if md5Err != nil {
			var tb textbuf.Buffer
			tb.Str("address-group: RIR ").Str(spec.Registry).Str(" local MD5 file ").Str(md5File).Str(": ").Err(md5Err)
			if md5Outcome == outcomeFailedTruncated {
				return nil, outcomeFailedChecksum, errors.Join(errRIRMD5Malformed, errors.New(tb.String()))
			}
			return nil, outcomeFailedChecksum, errors.Join(md5Err, errors.New(tb.String()))
		}
		if err := verifyRIRCompanionMD5(spec, raw, md5Raw); err != nil {
			return nil, outcomeFailedChecksum, err
		}
	}

	return raw, outcomeUpdated, nil
}

// readRootRegularFile opens name inside root with O_NOFOLLOW, verifies the
// opened descriptor is a regular file, and reads at most maxBytes bytes.
func readRootRegularFile(root *os.Root, name string, maxBytes int) ([]byte, string, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, outcomeFailedTransport, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, outcomeFailedTransport, err
	}
	if !info.Mode().IsRegular() {
		return nil, outcomeFailedTransport, errRIRNotRegularFile
	}

	capBytes := int64(maxBytes)
	data, err := io.ReadAll(io.LimitReader(f, capBytes+1))
	if err != nil {
		return nil, outcomeFailedTransport, err
	}
	if int64(len(data)) > capBytes {
		return nil, outcomeFailedTruncated, errBodyTruncated
	}
	return data, outcomeUpdated, nil
}

func verifyRIRCompanionMD5(spec rirSourceSpec, body, md5Raw []byte) error {
	expected, err := parseCompanionMD5(md5Raw)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("address-group: RIR ").Str(spec.Registry).Str(" companion MD5 (").Str(spec.redactedLocation()).Str("): ").Err(err)
		return errors.Join(errRIRMD5Malformed, errors.New(tb.String()))
	}
	actual := md5.Sum(body) //nolint:gosec // RIR Statistics Exchange Format Section 7 transfer-consistency checksum
	if actual != expected {
		var tb textbuf.Buffer
		tb.Str("address-group: RIR ").Str(spec.Registry).Str(" MD5 mismatch for ").Str(spec.redactedLocation())
		return errors.Join(errRIRMD5Mismatch, errors.New(tb.String()))
	}
	return nil
}

// rirError carries a redacted single-line message while unwrapping to the
// redacted underlying error so errors.Is/errors.As work without leaking raw URLs.
type rirError struct {
	msg   string
	cause error
}

func (e *rirError) Error() string { return e.msg }
func (e *rirError) Unwrap() error { return e.cause }

func redactRIRFetchError(spec rirSourceSpec, err error) error {
	redactedErr := redact.URLError(err)
	var tb textbuf.Buffer
	tb.Str("address-group: RIR ").Str(spec.Registry).Str(" fetch ").Str(spec.redactedLocation()).Str(": ").Err(redactedErr)
	return &rirError{msg: tb.String(), cause: redactedErr}
}
