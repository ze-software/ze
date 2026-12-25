//go:build docker

// Design: docs/architecture/container/image-store.md -- real Distribution registry interoperability tests
// Design: docs/architecture/testing/interop.md -- labtest server containers for package interop tests
// Related: ../../../../test/interop-container/Dockerfile.registry -- pinned CNCF Distribution v3.1.4 peer
// Related: ../../../../test/interop-container/Dockerfile.hello -- minimal runnable Go hello fixture image
// Related: client.go, auth.go, manifest.go, blob.go -- registry client under test

package registry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/labtest"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

const (
	interopRegistryImage      = "ze-container-registry-interop:test"
	interopRegistryDockerfile = "test/interop-container/Dockerfile.registry"
	interopRegistryPort       = 5000
	interopBasicConfig        = "/etc/registry/config-basic.yml"
	interopBasicUser          = "zeuser"
	interopBasicPassword      = "zepass"

	interopHelloImage      = "ze-container-hello-interop:test"
	interopHelloDockerfile = "test/interop-container/Dockerfile.hello"
	interopHelloPort       = 8080
	interopHelloGreeting   = "hello\n"

	interopReadyTimeout = 120 * time.Second
	interopLogLines     = 200
	interopHTTPTimeout  = 15 * time.Second
)

type ociDescriptor struct {
	MediaType string            `json:"mediaType"`
	Digest    string            `json:"digest"`
	Size      int64             `json:"size"`
	Platform  *wirePlatform     `json:"platform,omitempty"`
	Anno      map[string]string `json:"annotations,omitempty"`
}

type ociManifestDoc struct {
	SchemaVersion int             `json:"schemaVersion"`
	MediaType     string          `json:"mediaType"`
	Config        ociDescriptor   `json:"config"`
	Layers        []ociDescriptor `json:"layers"`
}

type ociIndexDoc struct {
	SchemaVersion int             `json:"schemaVersion"`
	MediaType     string          `json:"mediaType"`
	Manifests     []ociDescriptor `json:"manifests"`
}

type ociConfigDoc struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	RootFS       struct {
		Type    string   `json:"type"`
		DiffIDs []string `json:"diff_ids"`
	} `json:"rootfs"`
}

func startDistribution(t *testing.T, name string, command []string) netip.AddrPort {
	t.Helper()
	return labtest.Start(t, labtest.Spec{
		Name:         name,
		Image:        interopRegistryImage,
		Dockerfile:   interopRegistryDockerfile,
		Command:      command,
		Port:         interoplab.TCPPort(interopRegistryPort),
		Ready:        registryReady,
		ReadyTimeout: interopReadyTimeout,
		LogLines:     interopLogLines,
	})
}

func registryReady(ctx context.Context, address netip.AddrPort) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address.String()+"/v2/", http.NoBody)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // readiness probe
	if resp.Header.Get("Docker-Distribution-Api-Version") != "registry/2.0" {
		return fmt.Errorf("missing Distribution v2 API header (status %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("unexpected /v2/ status %d", resp.StatusCode)
	}
	return nil
}

func helloReady(ctx context.Context, address netip.AddrPort) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address.String()+"/", http.NoBody)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // readiness probe
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected / status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if string(body) != interopHelloGreeting {
		return fmt.Errorf("body = %q, want %q", string(body), interopHelloGreeting)
	}
	return nil
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate go.mod above working directory")
		}
		dir = parent
	}
}

func pushBlobReader(t *testing.T, ctx context.Context, baseURL, repo, digestStr string, size int64, openBody func() (io.ReadCloser, error), creds Credentials) {
	t.Helper()
	httpClient := &http.Client{Timeout: 2 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v2/"+repo+"/blobs/uploads/", http.NoBody)
	if err != nil {
		t.Fatalf("build upload POST: %v", err)
	}
	if !creds.IsZero() {
		req.Header.Set("Authorization", creds.basic())
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("upload POST %s/%s: %v", repo, digestStr, err)
	}
	location := resp.Header.Get("Location")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload POST %s status = %d, want 202", repo, resp.StatusCode)
	}
	if location == "" {
		t.Fatalf("upload POST %s returned empty Location header", repo)
	}
	if strings.HasPrefix(location, "/") {
		location = baseURL + location
	}
	sep := "?"
	if strings.Contains(location, "?") {
		sep = "&"
	}
	putURL := location + sep + "digest=" + digestStr

	body, err := openBody()
	if err != nil {
		t.Fatalf("open blob %s: %v", digestStr, err)
	}
	defer body.Close() //nolint:errcheck // upload complete

	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, putURL, body)
	if err != nil {
		t.Fatalf("build upload PUT: %v", err)
	}
	putReq.ContentLength = size
	putReq.Header.Set("Content-Type", "application/octet-stream")
	if !creds.IsZero() {
		putReq.Header.Set("Authorization", creds.basic())
	}
	putResp, err := httpClient.Do(putReq)
	if err != nil {
		t.Fatalf("upload PUT %s/%s: %v", repo, digestStr, err)
	}
	putBody, _ := io.ReadAll(putResp.Body)
	_ = putResp.Body.Close()
	if putResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload PUT %s status = %d body=%s, want 201", digestStr, putResp.StatusCode, strings.TrimSpace(string(putBody)))
	}
}

func pushBlobBytes(t *testing.T, ctx context.Context, baseURL, repo, digestStr string, data []byte, creds Credentials) {
	t.Helper()
	pushBlobReader(t, ctx, baseURL, repo, digestStr, int64(len(data)), func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}, creds)
}

func pushManifest(t *testing.T, ctx context.Context, baseURL, repo, ref, mediaType string, data []byte, creds Credentials) {
	t.Helper()
	httpClient := &http.Client{Timeout: interopHTTPTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, baseURL+"/v2/"+repo+"/manifests/"+ref, bytes.NewReader(data))
	if err != nil {
		t.Fatalf("build manifest PUT: %v", err)
	}
	req.Header.Set("Content-Type", mediaType)
	if !creds.IsZero() {
		req.Header.Set("Authorization", creds.basic())
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("manifest PUT %s:%s: %v", repo, ref, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("manifest PUT %s:%s status = %d body=%s, want 201", repo, ref, resp.StatusCode, strings.TrimSpace(string(body)))
	}
}

func buildTarLayer(t *testing.T, name string, content []byte, mode int64, compress bool) (blobBytes []byte, diffID, mediaType string) {
	t.Helper()
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	hdr := &tar.Header{
		Name: name,
		Mode: mode,
		Size: int64(len(content)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("tar header %s: %v", name, err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatalf("tar write %s: %v", name, err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	diffSum := sha256.Sum256(tarBuf.Bytes())
	diffID = "sha256:" + hex.EncodeToString(diffSum[:])
	if !compress {
		return tarBuf.Bytes(), diffID, "application/vnd.oci.image.layer.v1.tar"
	}
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(tarBuf.Bytes()); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return gzBuf.Bytes(), diffID, "application/vnd.oci.image.layer.v1.tar+gzip"
}

type builtLayer struct {
	data      []byte
	digest    string
	diffID    string
	mediaType string
}

func pushSyntheticImage(t *testing.T, ctx context.Context, baseURL, repo, tag string, layers []builtLayer, creds Credentials) (manifestDigest string, configBytes []byte, layerDescs []ociDescriptor) {
	t.Helper()
	arch, err := RunningArchitecture()
	if err != nil {
		t.Fatalf("running architecture: %v", err)
	}
	var cfg ociConfigDoc
	cfg.OS = "linux"
	cfg.Architecture = arch.String()
	cfg.RootFS.Type = "layers"
	for _, l := range layers {
		pushBlobBytes(t, ctx, baseURL, repo, l.digest, l.data, creds)
		cfg.RootFS.DiffIDs = append(cfg.RootFS.DiffIDs, l.diffID)
		layerDescs = append(layerDescs, ociDescriptor{
			MediaType: l.mediaType,
			Digest:    l.digest,
			Size:      int64(len(l.data)),
		})
	}
	configBytes, err = json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	cfgDigest := digestOf(configBytes).String()
	pushBlobBytes(t, ctx, baseURL, repo, cfgDigest, configBytes, creds)

	manifest := ociManifestDoc{
		SchemaVersion: 2,
		MediaType:     mediaOCIManifest,
		Config: ociDescriptor{
			MediaType: mediaOCIConfig,
			Digest:    cfgDigest,
			Size:      int64(len(configBytes)),
		},
		Layers: layerDescs,
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	manifestDigest = digestOf(manifestBytes).String()
	pushManifest(t, ctx, baseURL, repo, tag, mediaOCIManifest, manifestBytes, creds)
	return manifestDigest, configBytes, layerDescs
}

func makeLayer(t *testing.T, name string, content []byte, mode int64, compress bool) builtLayer {
	t.Helper()
	data, diffID, mediaType := buildTarLayer(t, name, content, mode, compress)
	return builtLayer{
		data:      data,
		digest:    digestOf(data).String(),
		diffID:    diffID,
		mediaType: mediaType,
	}
}

func compileHelloBinary(t *testing.T) []byte {
	t.Helper()
	root := repoRoot(t)
	out := filepath.Join(t.TempDir(), "hello")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, filepath.Join(root, "test", "interop-container", "hello", "main.go"))
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile hello binary: %v\n%s", err, string(output))
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read compiled hello binary: %v", err)
	}
	return data
}

func newInteropClient(t *testing.T, host string, creds Credentials) *Client {
	t.Helper()
	arch, err := RunningArchitecture()
	if err != nil {
		t.Fatalf("running architecture: %v", err)
	}
	c, err := New(Config{
		Registry:      host,
		Transport:     TransportHTTP,
		Credentials:   creds,
		Architecture:  arch,
		SourceAddress: network.SourceAddressAuto(),
	})
	if err != nil {
		t.Fatalf("registry.New: %v", err)
	}
	c.retryDelay = 10 * time.Millisecond
	t.Cleanup(c.Close)
	return c
}

// VALIDATES: AC-1, AC-2, AC-6 of spec-container-9-registry-interop: builds and
// runs the minimal Go hello container on :8080 serving "hello\n", then proves
// registry.Client against a real CNCF Distribution v3.1.4 container for
// anonymous pull (synthetic multi-layer + compiled hello binary image),
// htpasswd bcrypt Basic auth (refuse missing/wrong, accept valid, redact
// secrets), and digest/size mismatch refusal leaving destination files empty.
// PREVENTS: registry client regressions visible only against a real Distribution
// server rather than Ze's in-process ociregistry mock.
func TestRegistryInteropDistribution(t *testing.T) {
	t.Run("hello-container", func(t *testing.T) {
		addr := labtest.Start(t, labtest.Spec{
			Name:         "ze-hello",
			Image:        interopHelloImage,
			Dockerfile:   interopHelloDockerfile,
			Port:         interoplab.TCPPort(interopHelloPort),
			Ready:        helloReady,
			ReadyTimeout: interopReadyTimeout,
			LogLines:     interopLogLines,
		})
		if err := helloReady(t.Context(), addr); err != nil {
			t.Fatalf("hello container GET / failed: %v", err)
		}
	})

	t.Run("anonymous-and-mismatch", func(t *testing.T) {
		addr := startDistribution(t, "dist-anon", nil)
		host := addr.String()
		baseURL := "http://" + host

		helloBin := compileHelloBinary(t)
		cases := []struct {
			name   string
			repo   string
			layers []builtLayer
		}{
			{
				name: "synthetic-multi-layer",
				repo: "ze/multi",
				layers: []builtLayer{
					makeLayer(t, "etc/first.txt", []byte("first layer payload\n"), 0o644, false),
					makeLayer(t, "etc/second.txt", []byte("second compressed payload\n"), 0o644, true),
				},
			},
			{
				name: "hello-binary-image",
				repo: "ze/hello",
				layers: []builtLayer{
					makeLayer(t, "hello", helloBin, 0o755, true),
				},
			},
		}

		client := newInteropClient(t, host, Credentials{})
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				wantManifestDigest, wantConfig, wantLayers := pushSyntheticImage(t, t.Context(), baseURL, tc.repo, "v1", tc.layers, Credentials{})
				ref := mustReference(t, host+"/"+tc.repo+":v1")
				img, err := client.Resolve(t.Context(), ref)
				if err != nil {
					t.Fatalf("Resolve(%s): %v", ref, err)
				}
				if img.Digest().String() != wantManifestDigest {
					t.Fatalf("manifest digest = %s, want %s", img.Digest(), wantManifestDigest)
				}
				if !bytes.Equal(img.Config(), wantConfig) {
					t.Fatalf("config mismatch: got %d bytes, want %d bytes", len(img.Config()), len(wantConfig))
				}
				gotLayers := img.Layers()
				if len(gotLayers) != len(wantLayers) {
					t.Fatalf("layers count = %d, want %d", len(gotLayers), len(wantLayers))
				}
				for i, layer := range gotLayers {
					if layer.Blob().Digest().String() != wantLayers[i].Digest || layer.Blob().Size() != wantLayers[i].Size {
						t.Fatalf("layer %d descriptor mismatch: got (%s, %d), want (%s, %d)",
							i, layer.Blob().Digest(), layer.Blob().Size(), wantLayers[i].Digest, wantLayers[i].Size)
					}
					gotBytes, fetchErr := fetchToFile(t, t.Context(), client, ref, layer.Blob())
					if fetchErr != nil {
						t.Fatalf("FetchBlob layer %d: %v", i, fetchErr)
					}
					if !bytes.Equal(gotBytes, tc.layers[i].data) {
						t.Fatalf("layer %d bytes mismatch: got %d, want %d", i, len(gotBytes), len(tc.layers[i].data))
					}
				}
			})
		}

		t.Run("digest-and-size-mismatch", func(t *testing.T) {
			layer := makeLayer(t, "tamper.txt", []byte("authentic payload bytes"), 0o644, true)
			_, _, wantLayers := pushSyntheticImage(t, t.Context(), baseURL, "ze/mismatch", "v1", []builtLayer{layer}, Credentials{})
			ref := mustReference(t, host+"/ze/mismatch:v1")
			img, err := client.Resolve(t.Context(), ref)
			if err != nil {
				t.Fatalf("Resolve mismatch fixture: %v", err)
			}
			genuineBlob := img.Layers()[0].Blob()

			// Same size, wrong SHA-256: proxy the real Distribution blob response
			// while flipping one byte in transit so copyVerified's hash check
			// rejects the bytes even though Distribution served HTTP 200.
			upstream, err := url.Parse(baseURL)
			if err != nil {
				t.Fatalf("parse baseURL: %v", err)
			}
			proxy := httputil.NewSingleHostReverseProxy(upstream)
			proxy.ModifyResponse = func(resp *http.Response) error {
				if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Request.URL.Path, "/blobs/") {
					return nil
				}
				body, readErr := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if readErr != nil {
					return readErr
				}
				if len(body) > 0 {
					body[len(body)-1] ^= 0xff
				}
				resp.Body = io.NopCloser(bytes.NewReader(body))
				resp.ContentLength = int64(len(body))
				resp.Header.Set("Content-Length", fmt.Sprint(len(body)))
				return nil
			}
			tamperServer := httptest.NewServer(proxy)
			t.Cleanup(tamperServer.Close)
			tamperHost := strings.TrimPrefix(tamperServer.URL, "http://")
			tamperClient := newInteropClient(t, tamperHost, Credentials{})
			tamperRef := mustReference(t, tamperHost+"/ze/mismatch:v1")

			content, fetchErr := fetchToFile(t, t.Context(), tamperClient, tamperRef, Blob{digest: genuineBlob.Digest(), size: wantLayers[0].Size})
			checkFailure(t, fetchErr, FailureDigestMismatch)
			if len(content) != 0 {
				t.Fatalf("digest mismatch left %d bytes in destination file", len(content))
			}

			// Right digest, smaller declared size directly from Distribution.
			content, fetchErr = fetchToFile(t, t.Context(), client, ref, Blob{digest: genuineBlob.Digest(), size: genuineBlob.Size() - 1})
			checkFailure(t, fetchErr, FailureDigestMismatch)
			if len(content) != 0 {
				t.Fatalf("size mismatch left %d bytes in destination file", len(content))
			}
		})
	})

	t.Run("basic-auth", func(t *testing.T) {
		addr := startDistribution(t, "dist-basic", []string{interopBasicConfig})
		host := addr.String()
		baseURL := "http://" + host

		creds := NewCredentials(interopBasicUser, interopBasicPassword)
		layer := makeLayer(t, "secret.txt", []byte("protected layer\n"), 0o644, true)
		wantManifestDigest, _, _ := pushSyntheticImage(t, t.Context(), baseURL, "ze/private", "v1", []builtLayer{layer}, creds)
		ref := mustReference(t, host+"/ze/private:v1")

		// Anonymous client refused.
		anon := newInteropClient(t, host, Credentials{})
		_, err := anon.Resolve(t.Context(), ref)
		checkFailure(t, err, FailureAuthRefused)

		// Wrong password refused without leaking secret or Authorization header.
		wrong := newInteropClient(t, host, NewCredentials(interopBasicUser, "wrong-secret-value"))
		_, err = wrong.Resolve(t.Context(), ref)
		checkFailure(t, err, FailureAuthRefused)
		if strings.Contains(err.Error(), "wrong-secret-value") || strings.Contains(err.Error(), "Basic ") {
			t.Fatalf("auth failure leaked credential material: %v", err)
		}

		// Valid credentials succeed and verify layer bytes.
		authed := newInteropClient(t, host, creds)
		img, err := authed.Resolve(t.Context(), ref)
		if err != nil {
			t.Fatalf("authenticated Resolve: %v", err)
		}
		if img.Digest().String() != wantManifestDigest {
			t.Fatalf("authenticated manifest digest = %s, want %s", img.Digest(), wantManifestDigest)
		}
		gotBytes, err := fetchToFile(t, t.Context(), authed, ref, img.Layers()[0].Blob())
		if err != nil {
			t.Fatalf("authenticated FetchBlob: %v", err)
		}
		if !bytes.Equal(gotBytes, layer.data) {
			t.Fatalf("authenticated layer bytes mismatch: got %d, want %d", len(gotBytes), len(layer.data))
		}
	})
}

func requireRedisSeed(root string) (string, error) {
	dir := ociregistry.SeedLayoutDir(root)
	if _, err := os.Stat(filepath.Join(dir, ociregistry.LayoutIndexFile)); err != nil {
		return "", fmt.Errorf("container seed missing at %s (%w); run %s", dir, err, ociregistry.SeedCommand)
	}
	return dir, nil
}

func readLayoutBlob(layout *os.Root, digestStr string) ([]byte, error) {
	rel, err := ociregistry.LayoutBlobPath(digestStr)
	if err != nil {
		return nil, err
	}
	return layout.ReadFile(rel)
}

func pushLayoutBlob(t *testing.T, ctx context.Context, layout *os.Root, baseURL, repo string, desc ociDescriptor) {
	t.Helper()
	rel, err := ociregistry.LayoutBlobPath(desc.Digest)
	if err != nil {
		t.Fatalf("layout blob path %s: %v", desc.Digest, err)
	}
	pushBlobReader(t, ctx, baseURL, repo, desc.Digest, desc.Size, func() (io.ReadCloser, error) {
		return layout.Open(rel)
	}, Credentials{})
}

// VALIDATES: AC-3 of spec-container-9-registry-interop: fails loudly naming
// `./le test container-seed fetch` when the seed is absent (never skips), then
// pushes the running-architecture Redis manifest/config/layers wrapped in a
// single-entry OCI index from cache/container-seed/redis into real CNCF
// Distribution v3.1.4 and verifies every resolved object matches the seed.
// PREVENTS: silent skips when the seed is missing and real-world manifest or
// multi-layer blob bugs missed by in-process fixtures.
func TestRegistryInteropRedis(t *testing.T) {
	// Verify missing seed fails loudly naming the fetch command.
	if _, err := requireRedisSeed(t.TempDir()); err == nil || !strings.Contains(err.Error(), ociregistry.SeedCommand) {
		t.Fatalf("missing seed err = %v, want error naming %q", err, ociregistry.SeedCommand)
	}

	root := repoRoot(t)
	seedDir, err := requireRedisSeed(root)
	if err != nil {
		t.Fatal(err)
	}

	arch, err := RunningArchitecture()
	if err != nil {
		t.Fatalf("running architecture: %v", err)
	}

	layout, err := os.OpenRoot(seedDir)
	if err != nil {
		t.Fatalf("open seed layout %s: %v", seedDir, err)
	}
	defer layout.Close() //nolint:errcheck // read-only seed root

	indexJSON, err := layout.ReadFile(ociregistry.LayoutIndexFile)
	if err != nil {
		t.Fatalf("read seed index.json: %v", err)
	}
	var rootIndex ociIndexDoc
	if err := json.Unmarshal(indexJSON, &rootIndex); err != nil {
		t.Fatalf("decode seed index.json: %v", err)
	}
	if len(rootIndex.Manifests) == 0 {
		t.Fatalf("seed index.json holds no manifest entry")
	}
	pinnedIndexDesc := rootIndex.Manifests[0]
	pinPath := filepath.Join(root, "test", "interop-container", "redis.pin")
	pinRaw, err := os.ReadFile(pinPath)
	if err != nil {
		t.Fatalf("read redis pin %s: %v", pinPath, err)
	}
	pinRef, err := ParseReference(strings.TrimSpace(string(pinRaw)))
	if err != nil {
		t.Fatalf("ParseReference(%q) from %s: %v", strings.TrimSpace(string(pinRaw)), pinPath, err)
	}
	pinDigest, ok := pinRef.Digest()
	if !ok {
		t.Fatalf("redis pin %s has no digest: %s", pinPath, pinRef)
	}
	if pinnedIndexDesc.Digest != pinDigest.String() {
		t.Fatalf("seed index.json digest = %s, want %s from %s; run %s", pinnedIndexDesc.Digest, pinDigest, pinPath, ociregistry.SeedCommand)
	}
	pinnedIndexBytes, err := readLayoutBlob(layout, pinnedIndexDesc.Digest)
	if err != nil {
		t.Fatalf("read pinned index %s: %v", pinnedIndexDesc.Digest, err)
	}
	var pinnedIndex ociIndexDoc
	if err := json.Unmarshal(pinnedIndexBytes, &pinnedIndex); err != nil {
		t.Fatalf("decode pinned index: %v", err)
	}

	var chosen *ociDescriptor
	for i := range pinnedIndex.Manifests {
		m := &pinnedIndex.Manifests[i]
		if m.Platform != nil && m.Platform.OS == "linux" && m.Platform.Architecture == arch.String() {
			chosen = m
			break
		}
	}
	if chosen == nil {
		t.Fatalf("pinned Redis index %s has no linux/%s entry", pinnedIndexDesc.Digest, arch.String())
	}

	manifestBytes, err := readLayoutBlob(layout, chosen.Digest)
	if err != nil {
		t.Fatalf("read platform manifest %s: %v", chosen.Digest, err)
	}
	var manifestDoc ociManifestDoc
	if err := json.Unmarshal(manifestBytes, &manifestDoc); err != nil {
		t.Fatalf("decode platform manifest: %v", err)
	}

	addr := startDistribution(t, "dist-redis", nil)
	host := addr.String()
	baseURL := "http://" + host
	const repo = "library/redis"

	pushLayoutBlob(t, t.Context(), layout, baseURL, repo, manifestDoc.Config)
	for _, layer := range manifestDoc.Layers {
		pushLayoutBlob(t, t.Context(), layout, baseURL, repo, layer)
	}
	manifestType := chosen.MediaType
	if manifestType == "" {
		manifestType = manifestDoc.MediaType
	}
	pushManifest(t, t.Context(), baseURL, repo, chosen.Digest, manifestType, manifestBytes, Credentials{})

	singleIndex := ociIndexDoc{
		SchemaVersion: 2,
		MediaType:     mediaOCIIndex,
		Manifests:     []ociDescriptor{*chosen},
	}
	singleIndexBytes, err := json.Marshal(singleIndex)
	if err != nil {
		t.Fatalf("marshal single-entry index: %v", err)
	}
	pushManifest(t, t.Context(), baseURL, repo, "latest", mediaOCIIndex, singleIndexBytes, Credentials{})

	client := newInteropClient(t, host, Credentials{})
	ref := mustReference(t, host+"/"+repo+":latest")
	img, err := client.Resolve(t.Context(), ref)
	if err != nil {
		t.Fatalf("Resolve(%s): %v", ref, err)
	}
	if img.Digest().String() != chosen.Digest {
		t.Fatalf("resolved platform manifest digest = %s, want %s", img.Digest(), chosen.Digest)
	}
	wantConfig, err := readLayoutBlob(layout, manifestDoc.Config.Digest)
	if err != nil {
		t.Fatalf("read seed config %s: %v", manifestDoc.Config.Digest, err)
	}
	if !bytes.Equal(img.Config(), wantConfig) {
		t.Fatalf("resolved config mismatch: got %d bytes, want %d bytes", len(img.Config()), len(wantConfig))
	}
	gotLayers := img.Layers()
	if len(gotLayers) != len(manifestDoc.Layers) {
		t.Fatalf("resolved layer count = %d, want %d", len(gotLayers), len(manifestDoc.Layers))
	}
	for i, layer := range gotLayers {
		want := manifestDoc.Layers[i]
		if layer.Blob().Digest().String() != want.Digest || layer.Blob().Size() != want.Size {
			t.Fatalf("layer %d descriptor mismatch: got (%s, %d), want (%s, %d)",
				i, layer.Blob().Digest(), layer.Blob().Size(), want.Digest, want.Size)
		}
		tmpFile, err := os.Create(filepath.Join(t.TempDir(), fmt.Sprintf("layer-%d", i)))
		if err != nil {
			t.Fatalf("create layer temp file: %v", err)
		}
		fetchErr := client.FetchBlob(t.Context(), ref, layer.Blob(), tmpFile)
		_ = tmpFile.Close()
		if fetchErr != nil {
			t.Fatalf("FetchBlob Redis layer %d (%s): %v", i, want.Digest, fetchErr)
		}
		if _, err := verifyFileDigestAndSize(tmpFile.Name(), want.Digest, want.Size); err != nil {
			t.Fatalf("Redis layer %d verify: %v", i, err)
		}
	}
}

func verifyFileDigestAndSize(path, wantDigest string, wantSize int64) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close() //nolint:errcheck // read-only check
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, err
	}
	if n != wantSize {
		return n, fmt.Errorf("size = %d, want %d", n, wantSize)
	}
	got := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if got != wantDigest {
		return n, fmt.Errorf("digest = %s, want %s", got, wantDigest)
	}
	return n, nil
}
