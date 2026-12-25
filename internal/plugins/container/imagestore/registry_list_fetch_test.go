//go:build linux

// Design: docs/architecture/container/image-store.md -- the registry list, applied: a fetch reaches the registry as its entry says

package imagestore

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/test/ociregistry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// applyRegistries makes the registry list of entries, the JSON object of the
// list, the running one, through the parse and the apply the config
// transaction calls, and restores the list with no entry when the test ends.
// A test that calls it MUST NOT run in parallel with another: the running
// list is the process's.
func applyRegistries(t *testing.T, entries string) {
	t.Helper()
	list := mustParseRegistries(t, registryBody(entries))
	if err := appliedRegistries.apply(context.Background(), list); err != nil {
		t.Fatalf("apply the registry list: %v", err)
	}
	t.Cleanup(func() {
		if err := appliedRegistries.apply(context.Background(), registryList{}); err != nil {
			t.Errorf("restore the registry list: %v", err)
		}
	})
}

// newConfiguredFetchFixture is newFetchFixture whose store reaches each
// registry as the running registry list says, the way the plugin's store
// does: nothing of the fixture's own client configuration remains.
func newConfiguredFetchFixture(t *testing.T, options ociregistry.Options) fetchFixture {
	t.Helper()
	f := newFetchFixture(t, options)
	f.store.clientConfig = engineClientConfig
	return f
}

// mirrorStatements answers the mirror node, as delivered JSON, that names
// the test registry server by its loopback address and port.
func mirrorStatements(t *testing.T, server *ociregistry.Registry) string {
	t.Helper()
	address, port, err := net.SplitHostPort(server.Host())
	if err != nil {
		t.Fatalf("the test registry's host %q: %v", server.Host(), err)
	}
	return `"mirror":{"address":"` + address + `","port":"` + port + `","source-address":"auto"}`
}

// TestRegistryEntryMirrorIsAskedFirstOverHTTP proves the configuration alone
// sends a fetch of the hub's short name to a mirror on a loopback address
// and port, over plain HTTP, and that a changed list reaches the next fetch
// of the same store.
//
// Method: two test registries each serve library/redis:latest, with
// different content. The store's client configuration is the plugin's own,
// which reads the running list. With an entry for docker.io whose mirror is
// the first registry, redis is fetched from it. The entry is then replaced
// by one whose mirror is the second, and the same store fetches the second
// registry's image. Without an entry the fetch would dial the public hub
// over TLS.
func TestRegistryEntryMirrorIsAskedFirstOverHTTP(t *testing.T) {
	const whole = "docker.io/library/redis:latest"
	first := newConfiguredFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthBearer})
	image := first.put(t, "library/redis", "latest", "redis from the first mirror\n")
	second := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	moved := second.put(t, "library/redis", "latest", "redis from the second mirror\n")
	if moved.digest == image.digest {
		t.Fatalf("the two mirrors serve the same digest %s", image.digest)
	}

	applyRegistries(t, `{"docker.io":{"source-address":"auto","transport":"http",`+mirrorStatements(t, first.registry)+`}}`)
	answer, err := first.store.FetchImage(first.ctx, "redis")
	if err != nil {
		t.Fatalf("fetch redis through the configured mirror: %v", err)
	}
	if answer.Reference != whole || answer.Digest != image.digest {
		t.Fatalf("answer %+v, want %s at %s", answer, whole, image.digest)
	}
	if len(first.registry.Requests()) == 0 {
		t.Fatal("the configured mirror was never asked")
	}
	if asked := len(second.registry.Requests()); asked != 0 {
		t.Fatalf("the registry of no entry was asked %d times", asked)
	}

	applyRegistries(t, `{"docker.io":{"source-address":"auto","transport":"http",`+mirrorStatements(t, second.registry)+`}}`)
	again, err := first.store.FetchImage(first.ctx, "redis")
	if err != nil {
		t.Fatalf("fetch redis after the mirror changed: %v", err)
	}
	if !again.Created || again.Digest != moved.digest {
		t.Errorf("after the list changed the fetch answered %+v, want %s, created", again, moved.digest)
	}
	if len(second.registry.Requests()) == 0 {
		t.Error("the mirror of the changed list was never asked")
	}
}

// TestRegistryCredentialsReachTheRegistryNeverItsMirror proves the
// authentication node's credentials are sent to the registry and never to
// its mirror, through the store's own client configuration.
//
// Method: the registry demands basic credentials and holds the image; the
// mirror is anonymous and holds nothing, so every request goes to the mirror
// first and then to the registry. The entry is named by the registry's host
// and port, as the reference writes it. The fetch succeeds, the mirror saw
// no authorization header, and the registry saw the configured credentials.
// Without the entry's credentials the registry refuses the fetch.
func TestRegistryCredentialsReachTheRegistryNeverItsMirror(t *testing.T) {
	const username, password = "operator", "registry-secret"
	guarded := newConfiguredFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthBasic, Username: username, Password: password})
	image := guarded.put(t, "app", "1", "guarded\n")
	mirror := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})

	applyRegistries(t, `{"`+guarded.registry.Host()+`":{"source-address":"auto","transport":"http",`+mirrorStatements(t, mirror.registry)+
		`,"authentication":{"username":"`+username+`","password":"`+password+`"}}}`)
	answer, err := guarded.store.FetchImage(guarded.ctx, image.reference)
	if err != nil {
		t.Fatalf("fetch %s with the configured credentials: %v", image.reference, err)
	}
	if answer.Digest != image.digest {
		t.Fatalf("answer %+v, want %s", answer, image.digest)
	}

	asked := mirror.registry.Requests()
	if len(asked) == 0 {
		t.Fatal("the mirror was never asked, so the test proves nothing about it")
	}
	for _, request := range asked {
		if request.Authorization != "" {
			t.Errorf("the mirror received %q for %s", request.Authorization, request.Path)
		}
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
	sent := false
	for _, request := range guarded.registry.Requests() {
		if request.Authorization == want {
			sent = true
		}
	}
	if !sent {
		t.Error("the registry never received the configured credentials")
	}
}

// TestRegistryTrustAnchorResolvedFromPKI proves a TLS fetch succeeds when the
// registry's trust-anchor resolves from the delivered pki ca section, and
// fails with CodeRegistryUnreachable and the trust-anchor fix without it.
func TestRegistryTrustAnchorResolvedFromPKI(t *testing.T) {
	f := newConfiguredFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone, TLS: true})
	image := f.put(t, "team/tlsapp", "1", "tls payload\n")
	cert := f.registry.Certificate()
	if cert == nil {
		t.Fatal("TLS registry returned nil certificate")
	}

	// Without trust-anchor (registry configured over HTTPS), TLS verification fails with trust-anchor fix.
	applyRegistries(t, `{"`+f.registry.Host()+`":{"source-address":"auto","transport":"https"}}`)
	_, err := f.store.FetchImage(f.ctx, image.reference)
	f.requireFailure(t, image.reference, err, container.CodeRegistryUnreachable,
		"set container registry "+f.registry.Host()+" trust-anchor CA")

	// With trust-anchor resolved from pki ca, TLS fetch succeeds.
	b64Cert := base64.StdEncoding.EncodeToString(cert.Raw)
	sections := []sdk.ConfigSection{
		{Root: containerRoot, Data: registryBody(`{"` + f.registry.Host() + `":{"source-address":"auto","transport":"https","trust-anchor":"test-ca"}}`)},
		{Root: pkiRoot, Data: `{"pki":{"ca":{"test-ca":{"certificate":"` + b64Cert + `"}}}}`},
	}
	list, err := parseRegistrySections(sections)
	if err != nil {
		t.Fatalf("parseRegistrySections with pki ca: %v", err)
	}
	if err := appliedRegistries.apply(context.Background(), list); err != nil {
		t.Fatalf("apply registry list: %v", err)
	}
	t.Cleanup(func() {
		_ = appliedRegistries.apply(context.Background(), registryList{})
	})

	answer, err := f.store.FetchImage(f.ctx, image.reference)
	if err != nil {
		t.Fatalf("fetch with trust-anchor failed: %v", err)
	}
	if answer.Digest != image.digest {
		t.Errorf("digest = %s, want %s", answer.Digest, image.digest)
	}
}

// TestLargestImageConfigApplied proves store largest-image accepts 1..65536
// MiB, defaults empty config to 1024 MiB (zero configSnapshot), refuses 0 and
// 65537 with container.FixLargestImage, and enforces a lowered limit on fetch.
func TestLargestImageConfigApplied(t *testing.T) {
	empty, err := parseConfigSnapshotSections(registrySections(`{"container":{}}`))
	if err != nil {
		t.Fatalf("empty container config refused: %v", err)
	}
	if !reflect.DeepEqual(empty, configSnapshot{}) {
		t.Fatalf("empty config = %#v, want zero configSnapshot", empty)
	}
	var snap appliedConfigSnapshot
	if got := snap.largestImageBytes(); got != largestImageDefault {
		t.Errorf("default largestImageBytes = %d, want %d", got, largestImageDefault)
	}

	for _, okVal := range []string{"1", "65536"} {
		parsed, parseErr := parseConfigSnapshotSections(registrySections(`{"container":{"store":{"largest-image":"` + okVal + `"}}}`))
		if parseErr != nil {
			t.Errorf("largest-image %s refused: %v", okVal, parseErr)
		}
		if err := snap.apply(context.Background(), parsed); err != nil {
			t.Fatalf("apply %s: %v", okVal, err)
		}
	}
	if got, want := snap.largestImageBytes(), uint64(65536)<<20; got != want {
		t.Errorf("largestImageBytes for 65536 = %d, want %d", got, want)
	}

	for _, badVal := range []string{"0", "65537"} {
		_, badErr := parseConfigSnapshotSections(registrySections(`{"container":{"store":{"largest-image":"` + badVal + `"}}}`))
		refusal, ok := errors.AsType[*opererr.Error](badErr)
		if !ok {
			t.Errorf("largest-image %s got %v, want *opererr.Error", badVal, badErr)
			continue
		}
		if refusal.Fix() != container.FixLargestImage {
			t.Errorf("largest-image %s fix = %q, want %q", badVal, refusal.Fix(), container.FixLargestImage)
		}
	}

	// Lowered limit (1 MiB) refuses an image whose expanded layer exceeds 1 MiB.
	f := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	cfg := &appliedConfigSnapshot{}
	f.store.config = cfg
	low, err := parseConfigSnapshotSections(registrySections(`{"container":{"store":{"largest-image":"1"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.apply(context.Background(), low); err != nil {
		t.Fatal(err)
	}
	tooBig := f.put(t, "team/big", "1", strings.Repeat("x", (1<<20)+4096))
	_, err = f.store.FetchImage(f.ctx, tooBig.reference)
	f.requireFailure(t, tooBig.reference, err, container.CodeImageRefused, container.FixLargestImage)
}
