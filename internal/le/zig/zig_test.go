package zig

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulikunitz/xz"
)

const testPlatform = "test-host"

// packedZig answers a .tar.xz with one entry for each name, holding its name.
func packedZig(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var packed bytes.Buffer
	stream, err := xz.NewWriter(&packed)
	if err != nil {
		t.Fatal(err)
	}
	entries := tar.NewWriter(stream)
	for i := range headers {
		header := &headers[i]
		if header.Typeflag == tar.TypeReg {
			header.Size = int64(len(header.Name))
		}
		if err := entries.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		if _, err := entries.Write([]byte(header.Name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(entries.Close(), stream.Close()); err != nil {
		t.Fatal(err)
	}
	return packed.Bytes()
}

func officialEntries() []tar.Header {
	top := "zig-" + testPlatform + "-" + Version
	return []tar.Header{
		{Name: top + "/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: top + "/zig", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: top + "/lib/std.zig", Typeflag: tar.TypeReg, Mode: 0o644},
	}
}

// testStore serves body, records digest for it, and has pathVersion on PATH, or
// no zig there when it is empty.
func testStore(t *testing.T, body []byte, digest, pathVersion string) (Store, *int) {
	t.Helper()
	downloads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads++
		if r.URL.Path != "/zig-"+testPlatform+"-"+Version+".tar.xz" {
			http.NotFound(w, r)
			return
		}
		if _, err := w.Write(body); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	return Store{
		dir:     filepath.Join(t.TempDir(), "zig"),
		archive: archive{platform: testPlatform, sha256: digest},
		baseURL: server.URL + "/",
		client:  server.Client(),
		look: func(string) (string, error) {
			if pathVersion == "" {
				return "", errors.New("no zig on PATH")
			}
			return "/path/zig", nil
		},
		version: func(context.Context, string) (string, error) { return pathVersion, nil },
	}, &downloads
}

func digestOf(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// VALIDATES: an archive whose SHA-256 is the recorded one is unpacked into the
// cache, and Find then answers its program without a download. One with another
// SHA-256 is refused by name, and nothing of it is kept.
// PREVENTS: compiling a file that ships in ze with a compiler nobody checked.
func TestSetupChecksZigArchive(t *testing.T) {
	body := packedZig(t, officialEntries()...)

	t.Run("the recorded archive is installed", func(t *testing.T) {
		store, downloads := testStore(t, body, digestOf(body), "")
		if _, err := store.Find(t.Context()); err == nil {
			t.Fatal("Find answered a zig before any was installed")
		}
		if *downloads != 0 {
			t.Fatal("Find downloaded zig")
		}
		if err := store.Install(t.Context()); err != nil {
			t.Fatal(err)
		}
		path, err := store.Find(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o100 == 0 {
			t.Errorf("%s has mode %v and cannot run", path, info.Mode())
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), "lib", "std.zig")); err != nil {
			t.Error(err)
		}
		if err := store.Install(t.Context()); err != nil {
			t.Errorf("a second install failed: %v", err)
		}
		requireNoStaging(t, store)
	})

	t.Run("an altered archive is refused", func(t *testing.T) {
		wrong := digestOf([]byte("another archive"))
		store, _ := testStore(t, body, wrong, "")
		err := store.Install(t.Context())
		if err == nil {
			t.Fatal("an archive with another SHA-256 was installed")
		}
		for _, want := range []string{"zig-" + testPlatform, digestOf(body), wrong} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the refusal lacks %q: %v", want, err)
			}
		}
		if _, err := store.Find(t.Context()); err == nil {
			t.Error("the refused zig can be found")
		}
		requireNoStaging(t, store)
	})

	top := officialEntries()[0].Name
	for name, extra := range map[string]tar.Header{
		"a file outside its folder": {Name: top + "../../escape", Typeflag: tar.TypeReg, Mode: 0o644},
		"a link":                    {Name: top + "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	} {
		t.Run(name, func(t *testing.T) {
			body := packedZig(t, append(officialEntries(), extra)...)
			store, _ := testStore(t, body, digestOf(body), "")
			if err := store.Install(t.Context()); err == nil {
				t.Fatal("the archive was unpacked")
			}
			requireNoStaging(t, store)
		})
	}
}

func requireNoStaging(t *testing.T, store Store) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(store.dir, ".partial-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("a download was left behind: %v", left)
	}
}

// VALIDATES: a zig on PATH is accepted when it is the pinned version, and the
// refusal of another one names both versions and the install command.
func TestFindAcceptsOnlyThePinnedVersion(t *testing.T) {
	for version, accepted := range map[string]bool{Version: true, "0.17.10": false, "0.16.0": false, "": false} {
		store, _ := testStore(t, nil, digestOf(nil), version)
		path, err := store.Find(t.Context())
		if accepted {
			if err != nil || path != "/path/zig" {
				t.Errorf("zig %s on PATH: got %q, %v", version, path, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("zig %q on PATH was accepted", version)
			continue
		}
		for _, want := range []string{version, Version, "fix: " + InstallCommand} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the refusal of zig %q lacks %q: %v", version, want, err)
			}
		}
	}
}

// VALIDATES: each host Ze is developed on has an archive with a whole digest.
func TestEachHostPlatformHasAnArchive(t *testing.T) {
	for _, host := range []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"} {
		if got := archives[host]; got.platform == "" || len(got.sha256) != 2*sha256.Size {
			t.Errorf("%s: %+v", host, got)
		}
	}
}
