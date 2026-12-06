// Design: docs/architecture/appliance/self-update.md -- shared signed binary manifest verification.
// Related: update.go, selfupdate.go -- version checker and self-updater consumers.

package system

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/pkg/updatesig"
	"github.com/ze-software/ze/pkg/updatesig/releasekeys"
)

const (
	fixSignBinary = "On the update server: ze appliance sign binary <path> version <v>"
	fixTrustedKey = `set system update-check trusted-key "<key line>"`
)

// releaseUpdateKeys returns the compiled-in Ze release public keys.
// Overridden only by unit tests to prove configured trusted-key entries replace
// compiled-in release keys instead of adding to them.
var releaseUpdateKeys = releasekeys.Keys

// manifestErrorKind classifies why fetching or verifying a manifest failed so
// callers record failed-signature and raise doctor-update-signature-invalid
// only on authenticity failures rather than network outages.
type manifestErrorKind uint8

const (
	manifestErrNone manifestErrorKind = iota
	manifestErrFetch
	manifestErrSignature
	manifestErrTarget
)

// verifiedManifest holds a verified binary update statement, the trusted public
// key that verified it, and the unsigned operational envelope fields.
type verifiedManifest struct {
	statement   updatesig.BinaryStatement
	signer      updatesig.PublicKey
	paused      bool
	downloadURL string
}

// fetchAndVerifyManifest fetches the remote version.json manifest with the
// shared same-origin client and verifies its SSHSIG signature and
// target compatibility before returning the parsed statement.
func fetchAndVerifyManifest(
	ctx context.Context,
	client *http.Client,
	manifestURL string,
	configuredKeys []string,
	runningFlavor string,
) (verifiedManifest, manifestErrorKind, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, http.NoBody)
	if err != nil {
		return verifiedManifest{}, manifestErrFetch, redact.URLError(err)
	}
	req.Header.Set("User-Agent", version.HTTPHeader())
	req.Header.Set("X-Ze-Arch", runtime.GOOS+"/"+runtime.GOARCH)

	// The URL is operator-supplied and may carry userinfo, and every error on
	// this path reaches the operator's terminal through UpdateStatus.LastError
	// as well as the log, so each one names the URL through redact.
	resp, err := client.Do(req)
	if err != nil {
		return verifiedManifest{}, manifestErrFetch, manifestFetchError(err, manifestURL)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort close on read path

	if resp.StatusCode != http.StatusOK {
		return verifiedManifest{}, manifestErrFetch, fmt.Errorf("HTTP %d from %s", resp.StatusCode, redact.URL(manifestURL))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, updateMaxBody))
	if err != nil {
		return verifiedManifest{}, manifestErrFetch, err
	}

	return verifyManifestResponse(body, manifestURL, configuredKeys, runningFlavor)
}

// verifyManifestResponse decodes rawBody as a BinaryManifest envelope, resolves
// the trusted key set, verifies the SSHSIG signature under
// NamespaceBinary, and validates that OS, arch, and flavor match the running
// binary. Untrusted statement bytes are never parsed before signature
// verification succeeds.
func verifyManifestResponse(
	rawBody []byte,
	manifestURL string,
	configuredKeys []string,
	runningFlavor string,
) (verifiedManifest, manifestErrorKind, error) {
	var manifest updatesig.BinaryManifest
	if err := json.Unmarshal(rawBody, &manifest); err != nil {
		return verifiedManifest{}, manifestErrFetch, opererr.Wrap(
			err,
			"the update server "+redact.URL(manifestURL)+" sent a malformed update manifest",
			"Ze requires a valid JSON manifest carrying a base64 statement and an SSHSIG signature",
			fixSignBinary,
		)
	}

	if strings.TrimSpace(manifest.Statement) == "" {
		return verifiedManifest{}, manifestErrSignature, unsignedManifestError(manifestURL)
	}
	if strings.TrimSpace(manifest.Signature) == "" {
		return verifiedManifest{}, manifestErrSignature, unsignedManifestError(manifestURL)
	}

	if len(manifest.Statement) > base64.StdEncoding.EncodedLen(updatesig.MaxStatementBytes) {
		return verifiedManifest{}, manifestErrSignature, opererr.New(
			"the update manifest from "+redact.URL(manifestURL)+" exceeds the maximum signed statement size",
			"oversized statements are refused before decoding to bound memory use",
			fixSignBinary,
		)
	}
	stmtBytes, err := base64.StdEncoding.DecodeString(manifest.Statement)
	if err != nil {
		return verifiedManifest{}, manifestErrSignature, opererr.Wrap(
			err,
			"the update manifest from "+redact.URL(manifestURL)+" carries invalid base64 statement data",
			"the manifest statement field must be standard base64-encoded bytes of the signed statement",
			fixSignBinary,
		)
	}

	trusted, err := resolveTrustedKeys(configuredKeys)
	if err != nil {
		return verifiedManifest{}, manifestErrSignature, err
	}

	verified, err := updatesig.VerifyBinary(stmtBytes, []byte(manifest.Signature), trusted)
	if err != nil {
		return verifiedManifest{}, manifestErrSignature, mapVerifyBinaryError(err, manifestURL)
	}

	stmt := verified.Statement
	if stmt.OS != runtime.GOOS {
		return verifiedManifest{}, manifestErrTarget, targetMismatchError(
			"the signed update is built for "+stmt.OS+"/"+stmt.Arch+", not "+runtime.GOOS+"/"+runtime.GOARCH,
			"installing a binary for another operating system or architecture would break the router",
			"serve a signed "+runtime.GOOS+"/"+runtime.GOARCH+" binary at "+redact.URL(manifestURL),
		)
	}
	if stmt.Arch != runtime.GOARCH {
		return verifiedManifest{}, manifestErrTarget, targetMismatchError(
			"the signed update is built for "+stmt.OS+"/"+stmt.Arch+", not "+runtime.GOOS+"/"+runtime.GOARCH,
			"installing a binary for another operating system or architecture would break the router",
			"serve a signed "+runtime.GOOS+"/"+runtime.GOARCH+" binary at "+redact.URL(manifestURL),
		)
	}
	if stmt.Flavor != runningFlavor {
		return verifiedManifest{}, manifestErrTarget, targetMismatchError(
			"the signed update is built for flavor "+stmt.Flavor+", not "+runningFlavor,
			"installing a binary built for another flavor would change the router personality",
			"serve a signed "+runningFlavor+" binary at "+redact.URL(manifestURL),
		)
	}

	return verifiedManifest{
		statement:   stmt,
		signer:      verified.Signer,
		paused:      manifest.Paused,
		downloadURL: manifest.DownloadURL,
	}, manifestErrNone, nil
}

// resolveTrustedKeys returns the active trusted key set. When configuredKeys is
// non-empty, it replaces the compiled-in Ze release keys rather than adding to
// them. An empty resulting set fails closed with an operator error.
func resolveTrustedKeys(configuredKeys []string) ([]updatesig.PublicKey, error) {
	if len(configuredKeys) > 0 {
		keys := make([]updatesig.PublicKey, 0, len(configuredKeys))
		for _, line := range configuredKeys {
			pub, err := updatesig.ParsePublicKey(line)
			if err != nil {
				if ktErr, ok := errors.AsType[*updatesig.UnsupportedKeyTypeError](err); ok {
					return nil, opererr.New(
						"configured trusted-key uses unsupported SSH key type "+ktErr.KeyType,
						"Ze accepts only "+updatesig.SupportedKeyTypesSummary+" public keys for update verification",
						fixTrustedKey,
					)
				}
				return nil, opererr.Wrap(
					err,
					"configured trusted-key is not a valid OpenSSH "+updatesig.SupportedKeyTypesSummary+" public key line",
					"Ze cannot verify update signatures with a malformed trusted key",
					fixTrustedKey,
				)
			}
			keys = append(keys, pub)
		}
		return keys, nil
	}

	keys := releaseUpdateKeys()
	if len(keys) == 0 {
		return nil, noTrustedKeysError()
	}
	return keys, nil
}

func unsignedManifestError(manifestURL string) *opererr.Error {
	return opererr.New(
		"the update server "+redact.URL(manifestURL)+" sent no signature, so Ze did not download the update",
		"Ze installs only binaries signed by a key it trusts",
		fixSignBinary,
	)
}

func noTrustedKeysError() *opererr.Error {
	return opererr.New(
		"no update key is trusted, so Ze cannot check any update",
		"without a key every update is refused",
		fixTrustedKey,
	)
}

func targetMismatchError(problem, why, fix string) *opererr.Error {
	return opererr.New(problem, why, fix)
}

func mapVerifyBinaryError(err error, manifestURL string) *opererr.Error {
	if unknownErr, ok := errors.AsType[*updatesig.UnknownKeyError](err); ok {
		return opererr.New(
			"the update from "+redact.URL(manifestURL)+" is signed by key "+unknownErr.Fingerprint+", which this router does not trust",
			"anyone can sign; only listed keys count",
			fixTrustedKey,
		)
	}
	if nsErr, ok := errors.AsType[*updatesig.NamespaceMismatchError](err); ok {
		return opererr.New(
			"the update signature from "+redact.URL(manifestURL)+" uses namespace "+nsErr.Got+", expected "+nsErr.Want,
			"binary updates accept only signatures created in the binary update namespace",
			fixSignBinary,
		)
	}
	if ktErr, ok := errors.AsType[*updatesig.UnsupportedKeyTypeError](err); ok {
		return opererr.New(
			"the update signature from "+redact.URL(manifestURL)+" uses unsupported key type "+ktErr.KeyType,
			"Ze accepts only "+updatesig.SupportedKeyTypesSummary+" signatures for update verification",
			fixSignBinary,
		)
	}
	if errors.Is(err, updatesig.ErrNoTrustedKeys) {
		return noTrustedKeysError()
	}
	if errors.Is(err, updatesig.ErrSignatureInvalid) {
		return opererr.Wrap(
			err,
			"update manifest signature verification failed for "+redact.URL(manifestURL),
			"the statement bytes do not match the signature",
			fixSignBinary,
		)
	}
	if errors.Is(err, updatesig.ErrInvalidStatement) {
		return opererr.Wrap(
			err,
			"the signed update statement from "+redact.URL(manifestURL)+" is invalid",
			"the statement failed strict schema validation",
			fixSignBinary,
		)
	}
	return opererr.Wrap(
		err,
		"the update server "+redact.URL(manifestURL)+" sent a malformed signature",
		"Ze installs only binaries signed with a valid OpenSSH SSHSIG signature",
		fixSignBinary,
	)
}

// isNewerRelease reports whether remote is a strictly newer valid Ze release
// than running using version.IsValidRelease and version.CompareReleases.
// Non-release builds (such as "dev", "dev-YY.MM.DD", or "unknown") and invalid
// calendar dates return false so development and test builds never self-upgrade
// unless overridden via ze.test.update.running.version.
func isNewerRelease(remote, running string) bool {
	if !version.IsValidRelease(running) {
		return false
	}
	if !version.IsValidRelease(remote) {
		return false
	}
	return version.CompareReleases(remote, running) > 0
}

// raiseSignatureInvalidWarning publishes the manifest signature failure onto
// the report bus under the registered doctor-update-signature-invalid event
// code so show warnings and show doctor surface it with its fix.
func raiseSignatureInvalidWarning(err error) {
	msg := err.Error()
	fix := fixTrustedKey
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		msg = opErr.Problem()
		fix = opErr.Fix()
	}
	report.RaiseWarningFix(
		updateSource,
		codeUpdateSignatureInvalid,
		updateSubject,
		report.FitMessage(msg),
		fix,
	)
}
