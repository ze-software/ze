// Design: docs/architecture/config/system-update.md -- periodic version check against remote manifest

package system

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/fetch"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	reportFieldRemoteVersion  = "remote"
	reportFieldRunningVersion = "running"
)

const (
	updateSource       = "system"
	updateCode         = "update-available"
	updateSubject      = "firmware"
	updateFetchTimeout = 30 * time.Second
	updateMaxBody      = 64 << 10 // 64 KiB
)

// UpdateStatus holds the last update check result.
type UpdateStatus struct {
	LastCheck             time.Time
	RunningVersion        string
	RemoteVersion         string
	UpdateAvailable       bool
	LastError             string
	SigningKeyFingerprint string
}

// UpdateChecker periodically fetches a remote signed version manifest and
// reports when a newer version is available via the report bus.
type UpdateChecker struct {
	url         string
	interval    time.Duration
	client      *http.Client
	trustedKeys []string
	running     string // override for testing; empty means use version.Release()
	flavor      string // override for testing; empty means use version.Flavor()

	mu     sync.RWMutex
	status UpdateStatus

	cancel context.CancelFunc
	done   chan struct{}
}

// newUpdateChecker creates a checker. Call Start to begin periodic checks.
// URL must use HTTPS; HTTP is accepted only for localhost (testing).
// sourceAddress must be an IP address or "auto" matching the URL host family.
func newUpdateChecker(url, sourceAddress string, intervalSecs uint32, trustedKeys []string) (*UpdateChecker, error) {
	client, err := newUpdateClientFrom(url, sourceAddress)
	if err != nil {
		return nil, err
	}
	return &UpdateChecker{
		url:         url,
		interval:    time.Duration(intervalSecs) * time.Second,
		client:      client,
		trustedKeys: slices.Clone(trustedKeys),
		done:        make(chan struct{}),
	}, nil
}

// urlTargetHost returns the hostname or IP literal of rawURL for family
// checking, or empty string for empty, unparseable, or file:// URLs.
func urlTargetHost(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	if parsed.Scheme == config.ArchiveSchemeFile {
		return ""
	}
	return parsed.Hostname()
}

// parseUpdateCheckSource parses and validates rawSource against rawURL.
func parseUpdateCheckSource(rawURL, rawSource string) (network.SourceAddress, error) {
	const cliPath = "system update-check"
	if rawSource == "" {
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address is not set",
			"Ze opens this connection, so the configuration states the address it sends from",
			"set "+cliPath+" source-address auto",
		)
	}
	src, err := network.ParseSourceAddress(rawSource)
	if err != nil {
		if errors.Is(err, network.ErrUnspecifiedSource) {
			return network.SourceAddress{}, opererr.New(
				cliPath+": source-address "+rawSource+" is not an address Ze can send from",
				"it means any address, and the word for that is auto",
				"set "+cliPath+" source-address auto, or give an address of this router",
			)
		}
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address "+rawSource+" is not a valid source address",
			err.Error(),
			"set "+cliPath+" source-address auto, or give an address of this router",
		)
	}
	if src.IsListener() {
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address listener is not supported on update-check",
			"update-check binds no listener of its own to reuse as an outbound source address",
			"set "+cliPath+" source-address auto, or give an address of this router",
		)
	}
	target := urlTargetHost(rawURL)
	if err := network.CheckSourceFamily(src, target); err != nil {
		return network.SourceAddress{}, opererr.New(
			cliPath+": "+err.Error(),
			"source-address and target must use the same IP address family",
			"set "+cliPath+" source-address auto, or give an address of the same family as "+target,
		)
	}
	return src, nil
}

// newUpdateClientFrom validates rawSource against rawURL and returns an HTTP
// client bound to that source address.
func newUpdateClientFrom(rawURL, rawSource string) (*http.Client, error) {
	src, err := parseUpdateCheckSource(rawURL, rawSource)
	if err != nil {
		return nil, err
	}
	return newUpdateClient(src)
}

// newUpdateClient builds the HTTP client every update request goes through:
// the version check's manifest, and the self-updater's manifest and binary
// (selfupdate.go). It binds outbound TCP connections according to src and
// refuses unstated, listener, invalid, and unspecified values. It follows a
// redirect only within the scheme and host of the first request
// (fetch.SameOrigin). The default client follows one to any host and from
// https to http, so a server, or anyone able to answer for it, could send the
// request with the userinfo of the configured url to a host nobody configured,
// or take the TLS away from the manifest and the binary.
func newUpdateClient(src network.SourceAddress) (*http.Client, error) {
	var dialer network.RealDialer
	if err := dialer.SetSourceAddress(src); err != nil {
		return nil, err
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("default HTTP transport is not *http.Transport")
	}
	cloned := base.Clone()
	cloned.DialContext = dialer.DialContext
	return &http.Client{
		Timeout:       updateFetchTimeout,
		CheckRedirect: fetch.SameOrigin,
		Transport:     cloned,
	}, nil
}

// manifestFetchError is the error a failed manifest request answers. A
// redirect fetch.SameOrigin refused becomes an operator error naming the
// redirect target and the fix; any other error keeps its text, with the URL
// net/http attaches to it redacted.
func manifestFetchError(err error, manifestURL string) error {
	var refused *fetch.RedirectRefused
	if !errors.As(err, &refused) {
		return redact.URLError(err)
	}
	return opererr.New(
		"the update manifest at "+redact.URL(manifestURL)+" redirects to "+refused.Target()+
			", and Ze did not follow it",
		updateRedirectWhy(refused),
		manifestRedirectFix(refused, manifestURL))
}

// manifestRedirectFix names the url that reaches the manifest with no
// redirect. A target over http is no url to configure: Ze refuses a plain
// http update url to any host but this one (ValidateUpdateCheckURL), so the
// server has to answer over https where it is.
func manifestRedirectFix(refused *fetch.RedirectRefused, manifestURL string) string {
	if refused.TargetScheme() == "https" {
		return "set system update-check url " + refused.Target()
	}
	return "serve the manifest at " + redact.URL(manifestURL) + " over https, with no redirect"
}

// updateRedirectWhy says why an update request refused a redirect, for the
// manifest and the binary alike.
func updateRedirectWhy(refused *fetch.RedirectRefused) string {
	return "an update request follows a redirect only within the scheme and host it started at, " +
		"and this one leaves " + refused.Left() + ": another host is a server nobody configured, " +
		"and http drops the TLS that authenticates the server"
}

// ValidateUpdateCheckURL returns an error if the URL is not acceptable.
// HTTPS is required; HTTP is permitted only from the host itself.
//
// The rule is config.ValidateFetchURL, which every URL Ze reads a file from
// answers to. This function held its own copy until 2026-09-03, and that copy
// compared the host by PREFIX: "http://127.0.0.1.example.com/" passed it, and
// reached this function from a self-update manifest's download URL
// (selfupdate.go) as well as from the operator's own leaf.
func ValidateUpdateCheckURL(rawURL string) error {
	if err := config.ValidateFetchURL(rawURL); err != nil {
		return fmt.Errorf("update-check url: %w", err)
	}
	return nil
}

// Start begins the periodic check loop. Safe to call once.
func (uc *UpdateChecker) Start(ctx context.Context) {
	ctx, uc.cancel = context.WithCancel(ctx)
	go uc.run(ctx)
}

// Stop halts the checker and waits for the goroutine to exit.
func (uc *UpdateChecker) Stop() {
	if uc.cancel != nil {
		uc.cancel()
	}
	<-uc.done
}

// Status returns the most recent check result.
func (uc *UpdateChecker) Status() UpdateStatus {
	uc.mu.RLock()
	defer uc.mu.RUnlock()
	return uc.status
}

func (uc *UpdateChecker) run(ctx context.Context) {
	defer close(uc.done)

	uc.check(ctx)

	ticker := time.NewTicker(uc.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			report.ClearWarning(updateSource, updateCode, updateSubject)
			report.ClearWarning(updateSource, codeUpdateSignatureInvalid, updateSubject)
			return
		case <-ticker.C:
			uc.check(ctx)
		}
	}
}

func (uc *UpdateChecker) runningVersion() string {
	if uc.running != "" {
		return uc.running
	}
	return version.Release()
}

func (uc *UpdateChecker) runningFlavor() string {
	if uc.flavor != "" {
		return uc.flavor
	}
	return version.Flavor()
}

func (uc *UpdateChecker) check(ctx context.Context) {
	logger := slogutil.Logger("update-check")
	running := uc.runningVersion()

	verified, errKind, err := uc.fetchVerifiedManifest(ctx)
	if err != nil {
		if errKind == manifestErrSignature {
			logger.Warn("manifest signature verification failed",
				"code", codeUpdateSignatureInvalid, "url", redact.URL(uc.url), "error", err)
			report.ClearWarning(updateSource, updateCode, updateSubject)
			raiseSignatureInvalidWarning(err)
		} else {
			logger.Warn("fetch failed",
				"code", codeUpdateCheckUnreachable, "url", redact.URL(uc.url), "error", err)
		}
		uc.mu.Lock()
		uc.status = UpdateStatus{
			LastCheck:      time.Now(),
			RunningVersion: running,
			LastError:      err.Error(),
		}
		uc.mu.Unlock()
		return
	}

	report.ClearWarning(updateSource, codeUpdateSignatureInvalid, updateSubject)
	remoteVer := verified.statement.Version
	available := isNewerRelease(remoteVer, running)

	uc.mu.Lock()
	uc.status = UpdateStatus{
		LastCheck:             time.Now(),
		RunningVersion:        running,
		RemoteVersion:         remoteVer,
		UpdateAvailable:       available,
		SigningKeyFingerprint: verified.signer.Fingerprint(),
	}
	uc.mu.Unlock()

	if available {
		report.RaiseWarning(updateSource, updateCode, updateSubject,
			"newer firmware available: "+remoteVer+" (running "+running+")",
			map[string]any{reportFieldRemoteVersion: remoteVer, reportFieldRunningVersion: running})
	} else {
		report.ClearWarning(updateSource, updateCode, updateSubject)
	}
}

// UpdateCheckConfig holds the extracted update-check config from a map tree.
type UpdateCheckConfig struct {
	URL           string
	SourceAddress string
	Interval      uint32
	TrustedKeys   []string
	SelfUpdate    SelfUpdateConfig
}

// ExtractUpdateCheckFromMap extracts update-check config from a map tree
// (used by the reload path which has no *config.Tree).
func ExtractUpdateCheckFromMap(tree map[string]any) UpdateCheckConfig {
	sys, _ := tree["system"].(map[string]any)
	if sys == nil {
		return UpdateCheckConfig{}
	}
	uc, _ := sys["update-check"].(map[string]any)
	if uc == nil {
		return UpdateCheckConfig{}
	}
	cfg := UpdateCheckConfig{Interval: 86400}
	if url, _ := uc["url"].(string); url != "" {
		cfg.URL = url
	}
	if src, _ := uc["source-address"].(string); src != "" {
		cfg.SourceAddress = src
	}
	if v, _ := uc["interval"].(string); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 60 && n <= 604800 {
			cfg.Interval = uint32(n) //nolint:gosec // Bounded by range check above
		}
	}
	trustedKeys := configvalue.LeafList(uc["trusted-key"])
	cfg.TrustedKeys = trustedKeys
	cfg.SelfUpdate = extractSelfUpdateFromMap(uc)
	cfg.SelfUpdate.TrustedKeys = slices.Clone(trustedKeys)
	return cfg
}

func extractSelfUpdateFromMap(uc map[string]any) SelfUpdateConfig {
	var cfg SelfUpdateConfig

	if v, _ := uc["auto-apply"].(string); v == "true" {
		cfg.AutoApply = true
	}

	cfg.Spread = 3600
	if v, _ := uc["spread"].(string); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 && n <= 86400 {
			cfg.Spread = uint32(n) //nolint:gosec // Bounded by range check above
		}
	}

	if mw, _ := uc["maintenance-window"].(map[string]any); mw != nil {
		if v, _ := mw["start"].(string); v != "" {
			cfg.MaintenanceStart = v
		}
		if v, _ := mw["end"].(string); v != "" {
			cfg.MaintenanceEnd = v
		}
	}

	if restart, _ := uc["restart"].(map[string]any); restart != nil {
		if _, ok := restart["immediate"]; ok {
			cfg.RestartImmediate = true
		}
		if v, _ := restart["time"].(string); v != "" {
			cfg.RestartTime = v
		}
	}

	return cfg
}

func (uc *UpdateChecker) fetchVerifiedManifest(ctx context.Context) (verifiedManifest, manifestErrorKind, error) {
	return fetchAndVerifyManifest(ctx, uc.client, uc.url, uc.trustedKeys, uc.runningFlavor())
}

func (uc *UpdateChecker) fetchVersion(ctx context.Context) (string, error) {
	verified, _, err := uc.fetchVerifiedManifest(ctx)
	if err != nil {
		return "", err
	}
	return verified.statement.Version, nil
}
