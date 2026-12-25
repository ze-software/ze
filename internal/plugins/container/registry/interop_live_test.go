//go:build live

// Design: docs/architecture/container/image-store.md -- live public registry pull verification
// Related: ../../../../test/interop-container/redis.pin -- fallback pinned public image digest
// Related: client.go, auth.go, manifest.go, blob.go -- registry client under test

package registry

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

func livePinPath(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			helloPin := filepath.Join(dir, "test", "interop-container", "hello.pin")
			if _, err := os.Stat(helloPin); err == nil {
				return helloPin
			}
			return filepath.Join(dir, "test", "interop-container", "redis.pin")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate go.mod above working directory")
		}
		dir = parent
	}
}

// VALIDATES: AC-4 of spec-container-9-registry-interop: pulls the pinned image
// from test/interop-container/hello.pin (when published) or redis.pin against
// its live public registry over HTTPS, exercising bearer token exchange,
// cross-host CDN blob redirect, running-platform selection, and SHA-256 + size
// verification. Skips on unreachable/DNS errors during ad-hoc runs unless
// ZE_REQUIRE_DOCKER=1 is set, when it fails loudly.
// PREVENTS: live public registry incompatibilities missed by local fixtures.
func TestRegistryLivePublicPull(t *testing.T) {
	pinPath := livePinPath(t)
	raw, err := os.ReadFile(pinPath)
	if err != nil {
		t.Fatalf("read pin %s: %v", pinPath, err)
	}
	refText := strings.TrimSpace(string(raw))
	ref, err := ParseReference(refText)
	if err != nil {
		t.Fatalf("ParseReference(%q) from %s: %v", refText, pinPath, err)
	}
	arch, err := RunningArchitecture()
	if err != nil {
		t.Fatalf("running architecture: %v", err)
	}
	client, err := New(Config{
		Registry:      ref.Registry(),
		Transport:     TransportHTTPS,
		SourceAddress: network.SourceAddressAuto(),
		Architecture:  arch,
	})
	if err != nil {
		t.Fatalf("registry.New: %v", err)
	}
	t.Cleanup(client.Close)

	img, err := client.Resolve(t.Context(), ref)
	if err != nil {
		var regErr *Error
		if errors.As(err, &regErr) && regErr.Failure() == FailureUnreachable && os.Getenv("ZE_REQUIRE_DOCKER") != "1" {
			t.Skipf("live registry unreachable in ad-hoc run (set ZE_REQUIRE_DOCKER=1 to fail): %v", err)
		}
		t.Fatalf("Resolve(%s): %v", ref, err)
	}
	layers := img.Layers()
	if len(layers) == 0 {
		t.Fatalf("resolved image %s has no layers", ref)
	}
	tmpDir := t.TempDir()
	for i, layer := range layers {
		file, err := os.Create(filepath.Join(tmpDir, "layer"))
		if err != nil {
			t.Fatalf("create layer file: %v", err)
		}
		fetchErr := client.FetchBlob(t.Context(), ref, layer.Blob(), file)
		_ = file.Close()
		if fetchErr != nil {
			t.Fatalf("FetchBlob layer %d (%s): %v", i, layer.Blob().Digest(), fetchErr)
		}
		_ = os.Remove(file.Name())
	}
	t.Logf("live pull verified %s -> %s (%d layers)", ref, img.Digest(), len(layers))
}
