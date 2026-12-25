//go:build linux

// Design: docs/architecture/container/image-store.md -- no built-in registry default and mirror-without-source degradation
// Related: registry_list.go, registry_config.go, store.go -- registry configuration and lookup under test

package imagestore

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container/registry"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

// VALIDATES: AC-8 of spec-no-built-in-servers: fetching an image whose registry
// host has no configured container registry entry (for both a short name that
// completes to docker.io and an explicit host) or whose entry has no usable
// source-address is refused with `set container registry <host> source-address
// auto` and sends zero requests. UpdateImage refuses identically.
// PREVENTS: silent fallback to Docker Hub or an unconfigured host on fetch or update.
func TestUnconfiguredRegistryIsRefused(t *testing.T) {
	f := newConfiguredFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	f.put(t, "library/nginx", "latest", "nginx payload\n")
	applyRegistries(t, `{}`)

	for _, tc := range []struct {
		name      string
		reference string
		wantHost  string
	}{
		{"short-name-hub", "nginx", registry.HubName},
		{"explicit-host", "registry.example.net/app:1", "registry.example.net"},
		{"loopback-host", f.registry.Host() + "/library/nginx:latest", f.registry.Host()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.store.FetchImage(f.ctx, tc.reference)
			if err == nil {
				t.Fatalf("FetchImage(%q) succeeded without a registry entry", tc.reference)
			}
			op, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("FetchImage(%q) error is %T (%v), want *opererr.Error", tc.reference, err, err)
			}
			wantFix := "set container registry " + tc.wantHost + " source-address auto"
			if op.Fix() != wantFix {
				t.Errorf("fix = %q, want %q", op.Fix(), wantFix)
			}
		})
	}

	// Entry present without a usable source-address (closed leaf at start) is
	// refused with the same fix line and sends zero requests.
	applyRegistries(t, `{"`+f.registry.Host()+`":{"transport":"http"}}`)
	_, err := f.store.FetchImage(f.ctx, f.registry.Host()+"/library/nginx:latest")
	op, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("closed-source FetchImage error is %T (%v), want *opererr.Error", err, err)
	}
	wantFix := "set container registry " + f.registry.Host() + " source-address auto"
	if op.Fix() != wantFix {
		t.Errorf("closed-source fix = %q, want %q", op.Fix(), wantFix)
	}
	if got := len(f.registry.Requests()); got != 0 {
		t.Fatalf("registry received %d requests while unconfigured/closed, want 0", got)
	}

	// UpdateImage also refuses when the registry entry is removed after initial
	// fetch: configure an instance referencing the loopback registry so
	// Store.UpdateImage passes instance checks and reaches listedClientConfig.
	const instance = "web"
	imgRef := f.registry.Host() + "/library/nginx:latest"
	cfg := &appliedConfigSnapshot{}
	f.store.config = cfg
	f.store.notices = &genNotices{engine: f.engine, instance: instance, wasRunning: true}
	if err := cfg.apply(f.ctx, configSnapshot{
		instances: []configuredInstance{{
			name:             instance,
			reference:        imgRef,
			storageMebibytes: storageSizeMiBDefault,
		}},
	}); err != nil {
		t.Fatalf("apply config snapshot: %v", err)
	}
	applyRegistries(t, `{"`+f.registry.Host()+`":{"transport":"http","source-address":"auto"}}`)
	if _, err := f.store.FetchImage(f.ctx, imgRef); err != nil {
		t.Fatalf("initial FetchImage with configured registry: %v", err)
	}
	before := len(f.registry.Requests())
	applyRegistries(t, `{}`)
	_, err = f.store.UpdateImage(f.ctx, instance)
	op, ok = errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("UpdateImage without registry error is %T (%v), want *opererr.Error", err, err)
	}
	if op.Fix() != wantFix {
		t.Errorf("UpdateImage fix = %q, want %q", op.Fix(), wantFix)
	}
	if got := len(f.registry.Requests()); got != before {
		t.Fatalf("registry received %d requests during refused UpdateImage, want 0", got-before)
	}
}

// VALIDATES: AC-26 of spec-no-built-in-servers: when a registry entry has a
// valid source-address and its mirror has no usable source-address (closed
// leaf at start), the mirror is skipped (receives zero requests) and the image
// is fetched from the registry itself using the registry's own source-address.
// PREVENTS: a closed mirror source-address breaking fetches from a healthy
// registry or dialing the mirror without a source-address.
func TestMirrorWithoutSourceSkippedAtStart(t *testing.T) {
	reg := newConfiguredFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	want := reg.put(t, "library/probe", "latest", "from primary registry\n")

	mirror := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	mirror.put(t, "library/probe", "latest", "from skipped mirror\n")

	mirrorAddr, mirrorPort, ok := strings.Cut(mirror.registry.Host(), ":")
	if !ok {
		t.Fatalf("split mirror host %q", mirror.registry.Host())
	}
	// Mirror omits source-address to model a closed leaf surviving ze start.
	applyRegistries(t, `{
		"`+reg.registry.Host()+`": {
			"transport": "http",
			"source-address": "127.0.0.1",
			"mirror": {
				"address": "`+mirrorAddr+`",
				"port": "`+mirrorPort+`"
			}
		}
	}`)

	answer, err := reg.store.FetchImage(reg.ctx, reg.registry.Host()+"/library/probe:latest")
	if err != nil {
		t.Fatalf("FetchImage with mirror missing source-address failed: %v", err)
	}
	if answer.Digest != want.digest {
		t.Errorf("digest = %s, want %s (from registry, not mirror)", answer.Digest, want.digest)
	}
	if got := len(mirror.registry.Requests()); got != 0 {
		t.Errorf("mirror without source-address received %d requests, want 0", got)
	}
	if got := len(reg.registry.Requests()); got == 0 {
		t.Error("registry received 0 requests, want fetch from registry")
	}
}

// VALIDATES: AC-16 of spec-no-built-in-servers: (*Store).RegistryConfigured
// reports true only when the registry host has a configured entry with a
// usable source-address.
// PREVENTS: doctor reporting `ze create container image` instead of
// `set container registry <host> source-address auto` when no usable entry exists.
func TestRegistryConfiguredReportsUsableEntries(t *testing.T) {
	f := newConfiguredFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	applyRegistries(t, `{}`)
	if f.store.RegistryConfigured(registry.HubName) {
		t.Fatal("RegistryConfigured(docker.io) = true with empty registry list, want false")
	}

	applyRegistries(t, `{"`+registry.HubName+`":{"transport":"https"}}`)
	if f.store.RegistryConfigured(registry.HubName) {
		t.Fatal("RegistryConfigured(docker.io) = true without source-address, want false")
	}

	applyRegistries(t, `{"`+registry.HubName+`":{"source-address":"auto"}}`)
	if !f.store.RegistryConfigured(registry.HubName) {
		t.Fatal("RegistryConfigured(docker.io) = false with usable source-address, want true")
	}
	if f.store.RegistryConfigured("ghcr.io") {
		t.Fatal("RegistryConfigured(ghcr.io) = true when only docker.io is configured, want false")
	}
}
