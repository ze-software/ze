// Design: docs/architecture/container/image-store.md -- registry list lookup without built-in fallback (cross-platform)
// Related: registry_list.go, registry_list_test.go -- listedClientConfig under test

package imagestore

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container/registry"
)

// VALIDATES: AC-8 of spec-no-built-in-servers: listedClientConfig refuses an
// unlisted registry under both an empty registryList and a list holding only
// another registry, reporting listed == false and an *opererr.Error naming
// `set container registry <host> source-address auto`. A listed entry whose
// source-address was closed at start reports listed == true with the same fix.
// PREVENTS: unlisted registries silently falling back to a built-in default
// client configuration on any platform.
func TestUnlistedRegistryRefusedAcrossEmptyAndOtherLists(t *testing.T) {
	other := mustParseRegistries(t, registryBody(
		`{"registry.example":{"source-address":"auto","transport":"http","mirror":{"address":"127.0.0.1","source-address":"auto"},"authentication":{"username":"u","password":"p"}}}`))
	wantFix := "set container registry " + registry.HubName + " source-address auto"

	for _, rawRef := range []string{"docker.io/library/nginx:latest", "redis"} {
		reference, err := registry.ParseReference(rawRef)
		if err != nil {
			t.Fatalf("ParseReference(%q): %v", rawRef, err)
		}
		for name, list := range map[string]registryList{
			"the zero list":            {},
			"another registry's entry": other,
		} {
			reached, listed, err := listedClientConfig(list, reference)
			if listed {
				t.Errorf("%s (%s): listed = true, want false", name, rawRef)
			}
			if !reflect.DeepEqual(reached, registry.Config{}) {
				t.Errorf("%s (%s): reached = %#v, want zero Config", name, rawRef, reached)
			}
			op, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("%s (%s): err = %T (%v), want *opererr.Error", name, rawRef, err, err)
			}
			if op.Fix() != wantFix {
				t.Errorf("%s (%s): fix = %q, want %q", name, rawRef, op.Fix(), wantFix)
			}
		}
	}

	closedSource := mustParseRegistries(t, registryBody(`{"docker.io":{"transport":"https"}}`))
	ref, err := registry.ParseReference("docker.io/library/nginx:latest")
	if err != nil {
		t.Fatal(err)
	}
	reached, listed, err := listedClientConfig(closedSource, ref)
	if !listed {
		t.Error("closed-source docker.io: listed = false, want true")
	}
	if !reflect.DeepEqual(reached, registry.Config{}) {
		t.Errorf("closed-source docker.io: reached = %#v, want zero Config", reached)
	}
	op, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("closed-source docker.io: err = %T (%v), want *opererr.Error", err, err)
	}
	if op.Fix() != wantFix {
		t.Errorf("closed-source docker.io: fix = %q, want %q", op.Fix(), wantFix)
	}
}

// VALIDATES: AC-8 and AC-9 of spec-no-built-in-servers: all three spellings of
// the hub ("redis", "docker.io/library/redis:7", "index.docker.io/library/redis")
// resolve to the configured "docker.io" entry with its transport, mirror,
// credentials, and source addresses, producing a valid registry.Client; any
// unlisted host ("ghcr.io/team/app:1") returns listed == false and an
// *opererr.Error naming `set container registry ghcr.io source-address auto`.
// PREVENTS: a configured entry failing to match hub aliases or an unlisted
// registry falling back to a default client.
func TestConfiguredRegistryEntryDecidesClient(t *testing.T) {
	list := mustParseRegistries(t, registryBody(`{"docker.io":{
		"source-address":"auto",
		"transport":"http",
		"mirror":{"address":"127.0.0.1","port":"5000","source-address":"auto"},
		"authentication":{"username":"operator","password":"hub-secret"}}}`))

	for _, text := range []string{"redis", "docker.io/library/redis:7", "index.docker.io/library/redis"} {
		reference, err := registry.ParseReference(text)
		if err != nil {
			t.Fatal(err)
		}
		want, err := defaultClientConfig(reference)
		if err != nil {
			t.Fatal(err)
		}
		want.SourceAddress = network.SourceAddressAuto()
		want.Transport = registry.TransportHTTP
		want.Mirror = "127.0.0.1:5000"
		want.MirrorPath = "/"
		want.MirrorSourceAddress = network.SourceAddressAuto()
		want.Credentials = registry.NewCredentials("operator", "hub-secret")

		reached, listed, err := listedClientConfig(list, reference)
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if !listed {
			t.Errorf("%s: the docker.io entry did not apply", text)
		}
		if !reflect.DeepEqual(reached, want) {
			t.Errorf("%s: configuration %#v, want %#v", text, reached, want)
		}
		client, err := registry.New(reached)
		if err != nil {
			t.Fatalf("%s: the registry client refuses the configuration: %v", text, err)
		}
		client.Close()
	}

	elsewhere, err := registry.ParseReference("ghcr.io/team/app:1")
	if err != nil {
		t.Fatal(err)
	}
	reached, listed, err := listedClientConfig(list, elsewhere)
	if listed {
		t.Error("the docker.io entry applied to a reference of ghcr.io")
	}
	if !reflect.DeepEqual(reached, registry.Config{}) {
		t.Errorf("ghcr.io reached = %#v, want zero Config", reached)
	}
	op, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("ghcr.io: err = %T (%v), want *opererr.Error", err, err)
	}
	const wantFix = "set container registry ghcr.io source-address auto"
	if op.Fix() != wantFix {
		t.Errorf("ghcr.io fix = %q, want %q", op.Fix(), wantFix)
	}
}
