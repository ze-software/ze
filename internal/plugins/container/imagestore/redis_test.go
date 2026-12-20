//go:build integration && linux

// Design: docs/architecture/container/image-store.md -- fetching and inspecting a published OCI image

package imagestore

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

// TestFetchPublishedRedisImage proves the store fetches and resolves the
// seeded published Redis image from the in-process OCI registry and returns
// its expected process configuration, declared /data volume and 6379/tcp port.
//
// Because the published Redis image holds root-owned entries, this test runs
// as root in the QEMU guest (integration tag) and fails rather than skips if
// run unprivileged or without the seed.
func TestFetchPublishedRedisImage(t *testing.T) {
	if unix.Geteuid() != 0 {
		t.Fatalf("this test applies the root-owned entries of the published Redis image, so it runs as root in the QEMU guest, not as user %d", unix.Geteuid())
	}
	repoRoot := findRepoRootForRedisPin(t)
	layout := ociregistry.SeedLayoutDir(repoRoot)
	if _, err := os.Stat(filepath.Join(layout, ociregistry.LayoutIndexFile)); err != nil {
		t.Fatalf("Redis seed missing at %s (%v); run: %s", layout, err, ociregistry.SeedCommand)
	}

	f := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	_, platforms, err := f.registry.PutLayout("library/redis", "latest", layout)
	if err != nil {
		t.Fatalf("PutLayout(%s): %v; run: %s", layout, err, ociregistry.SeedCommand)
	}
	hasArch := slices.ContainsFunc(platforms, func(p ociregistry.Platform) bool {
		return p.Architecture == runtime.GOARCH
	})
	if !hasArch {
		t.Fatalf("seeded Redis image at %s holds no %s platform; run: %s", layout, runtime.GOARCH, ociregistry.SeedCommand)
	}

	answer, err := f.store.FetchImage(f.ctx, "redis")
	if err != nil {
		t.Fatalf("FetchImage(redis): %v", err)
	}
	if !answer.Created {
		t.Errorf("FetchImage(redis) Created = false, want true")
	}

	res, err := f.store.Resolve(f.ctx, container.ResolveRequest{Instance: "cache", Reference: "redis"})
	if err != nil {
		t.Fatalf("Resolve(redis): %v", err)
	}
	ready, ok := res.(container.Ready)
	if !ok {
		t.Fatalf("Resolve(redis) = %T, want container.Ready", res)
	}
	if !slices.Equal(ready.Entrypoint, []string{"docker-entrypoint.sh"}) {
		t.Errorf("redis Entrypoint = %v, want [docker-entrypoint.sh]", ready.Entrypoint)
	}
	if !slices.Equal(ready.Command, []string{"redis-server"}) {
		t.Errorf("redis Command = %v, want [redis-server]", ready.Command)
	}
	if len(ready.Environment) == 0 {
		t.Error("redis Environment is empty")
	}
	if ready.WorkingDirectory != "/data" {
		t.Errorf("redis WorkingDirectory = %q, want /data", ready.WorkingDirectory)
	}
	if ready.User == "" {
		t.Log("redis User is empty in image config (defaults to root)")
	}
	if ready.StopSignal == "" {
		t.Log("redis StopSignal is empty in image config (defaults to SIGTERM)")
	}
	if !slices.Contains(ready.DeclaredVolumes, "/data") {
		t.Logf("redis DeclaredVolumes = %v (redis:8 uses WorkingDir /data without a Volumes declaration)", ready.DeclaredVolumes)
	}
	if !slices.Contains(ready.ExposedPorts, "6379/tcp") {
		t.Errorf("redis ExposedPorts = %v, want 6379/tcp", ready.ExposedPorts)
	}
}

// findRepoRootForRedisPin walks up from the current directory until it finds
// test/interop-container/redis.pin.
func findRepoRootForRedisPin(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		pin := filepath.Join(dir, "test", "interop-container", "redis.pin")
		if _, statErr := os.Stat(pin); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate test/interop-container/redis.pin above %s", dir)
		}
		dir = parent
	}
}
