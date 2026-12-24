package hub

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: newRescueRequest admits configuration text refusals and excludes
// stdin, nil causes, host verdicts, and starts owned by ConfigRefused.
func TestRescueRequestFilters(t *testing.T) {
	origRefused := ConfigRefused
	t.Cleanup(func() { ConfigRefused = origRefused })
	ConfigRefused = nil

	textErr := errors.New("parse config: invalid uint32")
	if got := newRescueRequest("router.conf", RescueReasonLoadConfig, nil); got != nil {
		t.Fatalf("expected nil for nil cause, got %+v", got)
	}
	if got := newRescueRequest("-", RescueReasonLoadConfig, textErr); got != nil {
		t.Fatalf("expected nil for stdin config, got %+v", got)
	}
	hostErr := diagnostic.HostVerdict(errors.New("dataplane unavailable"))
	if got := newRescueRequest("router.conf", RescueReasonLoadConfig, hostErr); got != nil {
		t.Fatalf("expected nil for host verdict, got %+v", got)
	}
	req := newRescueRequest("router.conf", RescueReasonPluginHub, textErr)
	if req == nil {
		t.Fatal("expected RescueRequest for eligible text refusal, got nil")
	}
	if req.ConfigPath != "router.conf" {
		t.Fatalf("expected ConfigPath router.conf, got %q", req.ConfigPath)
	}
	if req.Reason != RescueReasonPluginHub {
		t.Fatalf("expected Reason %v, got %v", RescueReasonPluginHub, req.Reason)
	}
	if !errors.Is(req.Cause, textErr) {
		t.Fatalf("expected Cause %v, got %v", textErr, req.Cause)
	}

	ConfigRefused = func(error) {}
	if got := newRescueRequest("router.conf", RescueReasonLoadConfig, textErr); got != nil {
		t.Fatalf("expected nil when ConfigRefused is set, got %+v", got)
	}
}

// VALIDATES: each startup text-refusal reason produces a rescue request,
// non-text exits are excluded, and BuildRescueMark omits refused values.
func TestRescueTriggersAreTheText(t *testing.T) {
	origRefused := ConfigRefused
	t.Cleanup(func() { ConfigRefused = origRefused })
	ConfigRefused = nil

	reasons := []RescueReason{
		RescueReasonLocalCA,
		RescueReasonPluginSchema,
		RescueReasonLoadConfig,
		RescueReasonPluginHub,
		RescueReasonSchemaEvolution,
	}
	for _, reason := range reasons {
		req := newRescueRequest("/etc/ze/router.conf", reason, errors.New("refused"))
		if req == nil {
			t.Fatalf("expected rescue request for reason %d, got nil", reason)
		}
		if req.Reason != reason {
			t.Fatalf("expected reason %d, got %d", reason, req.Reason)
		}
	}

	// Non-triggers: stdin, host verdict, ConfigRefused set, nil cause.
	if newRescueRequest("-", RescueReasonLoadConfig, errors.New("bad")) != nil {
		t.Fatal("stdin must not trigger rescue")
	}
	if newRescueRequest("router.conf", RescueReasonLoadConfig, diagnostic.HostVerdict(errors.New("no vpp"))) != nil {
		t.Fatal("host verdict must not trigger rescue")
	}
	if newRescueRequest("router.conf", RescueReasonLoadConfig, nil) != nil {
		t.Fatal("nil cause must not trigger rescue")
	}
	ConfigRefused = func(error) {}
	if newRescueRequest("router.conf", RescueReasonLoadConfig, errors.New("bad")) != nil {
		t.Fatal("ConfigRefused must suppress rescue")
	}
	ConfigRefused = nil

	// BuildRescueMark keeps path and line but never copies the refused secret value.
	const secret = "s3cr3t-passphrase-value"
	valErr := &yang.ValidationError{
		Path:       "bgp/peer/md5/password",
		Message:    "bad value " + secret,
		Got:        secret,
		LineNumber: 14,
	}
	mark := BuildRescueMark(RescueRequest{
		ConfigPath: "/etc/ze/router.conf",
		Reason:     RescueReasonLoadConfig,
		Cause:      valErr,
	})
	if mark.Line != 14 {
		t.Fatalf("expected line 14, got %d", mark.Line)
	}
	if mark.SettingPath != "bgp/peer/md5/password" {
		t.Fatalf("unexpected setting path %q", mark.SettingPath)
	}
	encoded, err := MarshalRescueMark(mark)
	if err != nil {
		t.Fatalf("MarshalRescueMark: %v", err)
	}
	if strings.Contains(encoded, secret) {
		t.Fatalf("rescue mark leaked secret value: %s", encoded)
	}
	if got, ok := extractInvalidValueField(`invalid value for order: invalid uint32: "ten"`); !ok || got != "order" {
		t.Fatalf("extractInvalidValueField = (%q, %v), want (order, true)", got, ok)
	}
	if got, ok := extractInvalidValueField(`unexpected secret ` + secret); ok || got != "" {
		t.Fatalf("extractInvalidValueField leaked (%q, %v)", got, ok)
	}

	// EnvConfigRescueMark must be Private so ze env list never displays it.
	for _, entry := range env.Entries() {
		if entry.Key == EnvConfigRescueMark {
			t.Fatalf("%s must be Private and absent from env.Entries()", EnvConfigRescueMark)
		}
	}

	// stopSignalWaiting detects a queued stop signal without discarding it.
	stopCh := make(chan os.Signal, 1)
	if stopSignalWaiting(stopCh) {
		t.Fatal("empty stopCh reported waiting signal")
	}
	stopCh <- syscall.SIGTERM
	if !stopSignalWaiting(stopCh) {
		t.Fatal("queued SIGTERM not reported")
	}
	select {
	case sig := <-stopCh:
		if sig != syscall.SIGTERM {
			t.Fatalf("got signal %v, want SIGTERM", sig)
		}
	default:
		t.Fatal("stopSignalWaiting discarded the queued SIGTERM")
	}
}

// VALIDATES: hasFailedDeclaration distinguishes a plugin that failed to send a
// declaration from one that declared with no YANG schema.
func TestHasFailedDeclaration(t *testing.T) {
	if hasFailedDeclaration(nil) {
		t.Fatal("expected false for nil declarations")
	}
	okOnly := []pluginserver.EarlyDeclaration{{Plugin: "p1"}}
	if hasFailedDeclaration(okOnly) {
		t.Fatal("expected false when every declaration succeeded")
	}
	withErr := []pluginserver.EarlyDeclaration{
		{Plugin: "p1"},
		{Plugin: "p2", Err: errors.New("exit status 1")},
	}
	if !hasFailedDeclaration(withErr) {
		t.Fatal("expected true when a declaration failed")
	}
}
