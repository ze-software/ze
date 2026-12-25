// Design: docs/architecture/container/image-store.md -- the registry the fetch's functional tests reach
// Related: register_container_registry.go -- the container/registry fixture under test

package fixture

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/test/ociregistry"
)

// writeSyntheticSeed writes an OCI layout folder at cache/container-seed/<name>
// with the given imageName annotation and platform architectures.
func writeSyntheticSeed(t *testing.T, root, name, imageName string, architectures ...string) {
	t.Helper()
	dir, err := ociregistry.SeedLayoutDirFor(root, name)
	if err != nil {
		t.Fatal(err)
	}
	writeBlob := func(mediaType string, body []byte) ociregistry.Descriptor {
		sum := sha256.Sum256(body)
		desc := ociregistry.Descriptor{
			MediaType: mediaType,
			Digest:    "sha256:" + hex.EncodeToString(sum[:]),
			Size:      int64(len(body)),
		}
		rel, err := ociregistry.LayoutBlobPath(desc.Digest)
		if err != nil {
			t.Fatal(err)
		}
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, body, 0o600); err != nil {
			t.Fatal(err)
		}
		return desc
	}
	var manifests []ociregistry.Descriptor
	for _, arch := range architectures {
		layer := writeBlob(ociregistry.MediaOCILayerTar, []byte("layer-"+name+"-"+arch))
		cfg := writeBlob(ociregistry.MediaOCIConfig, []byte(`{"os":"linux","architecture":"`+arch+`"}`))
		manifestBody, err := json.Marshal(map[string]any{
			"schemaVersion": 2,
			"mediaType":     ociregistry.MediaOCIManifest,
			"config":        cfg,
			"layers":        []ociregistry.Descriptor{layer},
		})
		if err != nil {
			t.Fatal(err)
		}
		manifest := writeBlob(ociregistry.MediaOCIManifest, manifestBody)
		manifest.Platform = &ociregistry.Platform{OS: "linux", Architecture: arch}
		manifests = append(manifests, manifest)
	}
	indexBody, err := json.Marshal(map[string]any{
		"schemaVersion": 2,
		"mediaType":     ociregistry.MediaOCIIndex,
		"manifests":     manifests,
	})
	if err != nil {
		t.Fatal(err)
	}
	indexDesc := writeBlob(ociregistry.MediaOCIIndex, indexBody)
	indexDesc.Annotations = map[string]string{ociregistry.AnnotationRefName: containerRegistryTag}
	if imageName != "" {
		indexDesc.Annotations[ociregistry.AnnotationImageName] = imageName
	}
	listing, err := json.Marshal(map[string]any{
		"schemaVersion": 2,
		"mediaType":     ociregistry.MediaOCIIndex,
		"manifests":     []ociregistry.Descriptor{indexDesc},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ociregistry.LayoutIndexFile), listing, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ociregistry.LayoutMarkerFile), []byte(ociregistry.LayoutMarker), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fetchManifestStatus requests /v2/<repo>/manifests/latest with the registry's
// bearer token and returns the HTTP status code.
func fetchManifestStatus(t *testing.T, server *ociregistry.Registry, repository string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL()+"/v2/"+repository+"/manifests/"+containerRegistryTag, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+server.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close() //nolint:errcheck // status-only check
	return resp.StatusCode
}

// TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat proves
// containerRegistryWords accepts bare redis, v2, and repeatable seed:<name>
// arguments while rejecting malformed inputs, and proves
// containerRegistryLoadSeeds derives each repository from
// io.containerd.image.name and fails naming ociregistry.SeedCommand when a
// required seed is missing, malformed, or lacks runtime.GOARCH.
//
// Method: parse representative argument lists, load multiple synthetic seed
// layouts into an in-process ociregistry, verify served repositories over HTTP,
// and exercise missing, unannotated, and wrong-arch refusal paths.
func TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat(t *testing.T) {
	t.Run("argument parsing", func(t *testing.T) {
		cases := []struct {
			name        string
			args        []string
			wantSeeds   []string
			wantV2      bool
			wantPeerLog string
			wantErr     bool
		}{
			{name: "port only", args: []string{"5000"}, wantSeeds: nil, wantV2: false},
			{name: "redis compat", args: []string{"5000", "redis"}, wantSeeds: []string{"redis"}},
			{name: "v2 compat", args: []string{"5000", "v2"}, wantV2: true},
			{name: "multiple seeds and v2", args: []string{"5000", "seed:alpha", "v2", "seed:beta-2", "seed:alpha"}, wantSeeds: []string{"alpha", "beta-2"}, wantV2: true},
			{name: "peer log", args: []string{"5000", "peer-log:reg-peers.log"}, wantPeerLog: "reg-peers.log"},
			{name: "missing port", args: nil, wantErr: true},
			{name: "unknown word", args: []string{"5000", "bogus"}, wantErr: true},
			{name: "empty seed name", args: []string{"5000", "seed:"}, wantErr: true},
			{name: "empty peer log path", args: []string{"5000", "peer-log:"}, wantErr: true},
			{name: "traversal seed name", args: []string{"5000", "seed:../escape"}, wantErr: true},
			{name: "uppercase seed name", args: []string{"5000", "seed:Alpha"}, wantErr: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				seeds, v2, peerLog, err := containerRegistryWords(tc.args)
				if tc.wantErr {
					if err == nil {
						t.Fatalf("containerRegistryWords(%v) succeeded, want error", tc.args)
					}
					return
				}
				if err != nil {
					t.Fatalf("containerRegistryWords(%v) unexpected error: %v", tc.args, err)
				}
				if !slices.Equal(seeds, tc.wantSeeds) {
					t.Fatalf("seeds = %v, want %v", seeds, tc.wantSeeds)
				}
				if v2 != tc.wantV2 {
					t.Fatalf("probeV2 = %v, want %v", v2, tc.wantV2)
				}
				if peerLog != tc.wantPeerLog {
					t.Fatalf("peerLog = %q, want %q", peerLog, tc.wantPeerLog)
				}
			})
		}
	})

	t.Run("serves multiple seeds from annotation", func(t *testing.T) {
		root := t.TempDir()
		writeSyntheticSeed(t, root, "redis", "docker.io/library/redis:latest", runtime.GOARCH)
		writeSyntheticSeed(t, root, "alpha", "registry.example.test:5000/team/alpha:latest", runtime.GOARCH)

		server, err := ociregistry.Start(ociregistry.Options{Auth: ociregistry.AuthBearer})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(server.Close)

		if err := containerRegistryLoadSeeds(server, root, []string{"redis", "alpha"}); err != nil {
			t.Fatalf("containerRegistryLoadSeeds: %v", err)
		}
		if status := fetchManifestStatus(t, server, "library/redis"); status != http.StatusOK {
			t.Fatalf("library/redis status = %d, want 200", status)
		}
		if status := fetchManifestStatus(t, server, "team/alpha"); status != http.StatusOK {
			t.Fatalf("team/alpha status = %d, want 200", status)
		}
	})

	t.Run("missing optional redis allowed", func(t *testing.T) {
		root := t.TempDir()
		server, err := ociregistry.Start(ociregistry.Options{Auth: ociregistry.AuthBearer})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(server.Close)

		if err := containerRegistryLoadSeeds(server, root, nil); err != nil {
			t.Fatalf("optional redis should be skipped when absent: %v", err)
		}
	})

	t.Run("missing required seed fails naming SeedCommand", func(t *testing.T) {
		root := t.TempDir()
		server, err := ociregistry.Start(ociregistry.Options{Auth: ociregistry.AuthBearer})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(server.Close)

		err = containerRegistryLoadSeeds(server, root, []string{"alpha"})
		if err == nil {
			t.Fatal("expected error for missing required seed")
		}
		if !strings.Contains(err.Error(), ociregistry.SeedCommand) {
			t.Fatalf("error %q does not name %q", err, ociregistry.SeedCommand)
		}
	})

	t.Run("missing image name annotation fails naming SeedCommand", func(t *testing.T) {
		root := t.TempDir()
		writeSyntheticSeed(t, root, "alpha", "", runtime.GOARCH)
		server, err := ociregistry.Start(ociregistry.Options{Auth: ociregistry.AuthBearer})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(server.Close)

		err = containerRegistryLoadSeeds(server, root, []string{"alpha"})
		if err == nil {
			t.Fatal("expected error for missing io.containerd.image.name annotation")
		}
		if !strings.Contains(err.Error(), ociregistry.SeedCommand) {
			t.Fatalf("error %q does not name %q", err, ociregistry.SeedCommand)
		}
	})

	t.Run("wrong arch fails naming SeedCommand", func(t *testing.T) {
		wrongArch := "riscv64"
		root := t.TempDir()
		writeSyntheticSeed(t, root, "alpha", "registry.example.test/team/alpha:latest", wrongArch)
		server, err := ociregistry.Start(ociregistry.Options{Auth: ociregistry.AuthBearer})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(server.Close)

		err = containerRegistryLoadSeeds(server, root, []string{"alpha"})
		if err == nil {
			t.Fatal("expected error for wrong architecture")
		}
		if !strings.Contains(err.Error(), ociregistry.SeedCommand) {
			t.Fatalf("error %q does not name %q", err, ociregistry.SeedCommand)
		}
		if !strings.Contains(err.Error(), runtime.GOARCH) {
			t.Fatalf("error %q does not name %q", err, runtime.GOARCH)
		}
	})
}
