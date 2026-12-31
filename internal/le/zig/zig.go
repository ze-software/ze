// Design: docs/guide/developer-setup.md -- the one version of zig, and who needs it
//
// Package zig holds the one version of zig that this repository uses, and the
// one place it comes from. `zig cc` is the only C compiler of the tree: it
// carries the C library and the target of each architecture, so any host
// compiles for both without a container.
//
// Only `./le setup install` downloads it (Store.Install). A build asks Store.Find
// and never downloads.
package zig

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/ze-software/ze/internal/core/opererr"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// Version is the one release of zig this repository uses. Another release gives
// other bytes, so raising it means a new digest for each host platform below and
// `./le build memory-library update`.
const Version = "0.17.1"

// InstallCommand is what puts the pinned zig in the Ze cache.
const InstallCommand = "./le setup install"

const (
	releaseURL = "https://ziglang.org/download/" + Version + "/"
	program    = "zig"

	// archiveBytesMax bounds the download, about 60 MB, and filesBytesMax what
	// it unpacks to, about 400 MB.
	archiveBytesMax int64 = 1 << 28
	filesBytesMax   int64 = 1 << 31

	// installTimeout bounds one download, and versionTimeout one `zig version`.
	installTimeout = 20 * time.Minute
	versionTimeout = 30 * time.Second
)

// archive is the official zig of one host platform.
type archive struct {
	platform string // as ziglang.org spells it
	sha256   string // of the .tar.xz, from https://ziglang.org/download/index.json
}

// archives is keyed by <GOOS>/<GOARCH>.
var archives = map[string]archive{
	"darwin/amd64": {"x86_64-macos", "9af07b20319fbd0c92ee46ad23e81d6a782b1aaea2cfb8dcbff35f1d2c7ddbb7"},
	"darwin/arm64": {"aarch64-macos", "75f1bc7a1e9852f17ec9a0c1895f767c4ec56d46bc8a834920eece1d0359dd8d"},
	"linux/amd64":  {"x86_64-linux", "3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a"},
	"linux/arm64":  {"aarch64-linux", "a1546d5646eb184437918d6635ca6b762a0e889eac09cef720ee7a1ed3fe7795"},
}

// Store is where the zig of this host is looked for and kept.
type Store struct {
	dir     string // the zig folder of the Ze cache
	archive archive
	baseURL string
	client  *http.Client
	// look finds a program on PATH, and version asks one which release it is.
	look    func(name string) (string, error)
	version func(ctx context.Context, path string) (string, error)
}

// Host answers the store of this host. It touches no file.
func Host() (Store, error) {
	cache, err := gotoolchain.UserCacheHome()
	if err != nil {
		return Store{}, fmt.Errorf("find the Ze cache: %w", err)
	}
	// A platform without an official archive has an empty digest, and Install
	// refuses it. A zig on PATH still serves such a host.
	return Store{
		dir:     filepath.Join(cache, "ze", program),
		archive: archives[runtime.GOOS+"/"+runtime.GOARCH],
		baseURL: releaseURL,
		client:  &http.Client{},
		look:    exec.LookPath,
		version: askVersion,
	}, nil
}

// askVersion runs `<path> version`.
func askVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output() //nolint:gosec // G204: the zig this host found
	if err != nil {
		return "", fmt.Errorf("run %s version: %w", path, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// installed is the folder of the pinned zig. Install renames it into place once
// every file is written, so the folder exists only when it is complete. Its name
// holds the digest, so a corrected digest never finds an older folder.
func (s Store) installed() string {
	return filepath.Join(s.dir, Version+"-"+s.archive.platform+"-"+s.archive.sha256[:12])
}

// Find answers the path of the pinned zig: the one of the Ze cache, or one on
// PATH of the same version. It downloads nothing. Its refusal is an operator
// error that names the command which installs the pinned one.
func (s Store) Find(ctx context.Context) (string, error) {
	if s.archive.sha256 != "" {
		path := filepath.Join(s.installed(), program)
		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", opererr.Wrap(err, "the zig of the Ze cache cannot be read",
				"The memory library is compiled with it", "ls -l "+path)
		}
	}
	path, err := s.look(program)
	if err != nil {
		return "", opererr.Wrap(err, "zig "+Version+" is not installed",
			"The memory library is compiled with this one version. Building ze does not need it", InstallCommand)
	}
	found, err := s.version(ctx, path)
	if err != nil {
		return "", opererr.Wrap(err, path+" does not say which version of zig it is",
			"The memory library is compiled with zig "+Version+" alone", InstallCommand)
	}
	if found != Version {
		return "", opererr.New(path+" is zig "+found+", and the memory library needs zig "+Version,
			"Another version compiles the library to other bytes", InstallCommand)
	}
	return path, nil
}

// Install downloads the official archive of this host, compares it with the
// recorded SHA-256 and unpacks it into the Ze cache. Nothing is kept when it
// fails.
func (s Store) Install(ctx context.Context) error {
	if s.archive.sha256 == "" {
		return fmt.Errorf("the tree records no zig for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return fmt.Errorf("create the zig folder of the Ze cache: %w", err)
	}
	staging, err := os.MkdirTemp(s.dir, ".partial-")
	if err != nil {
		return fmt.Errorf("create a folder for the download: %w", err)
	}
	defer os.RemoveAll(staging) //nolint:errcheck // a leftover of a failed run, and gone after a rename

	top := "zig-" + s.archive.platform + "-" + Version
	packed := filepath.Join(staging, "zig.tar.xz")
	if err := s.download(ctx, s.baseURL+top+".tar.xz", packed); err != nil {
		return err
	}
	if err := unpack(ctx, packed, staging, top); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(staging, top, program)); err != nil {
		return fmt.Errorf("the zig archive holds no zig program: %w", err)
	}
	err = os.Rename(filepath.Join(staging, top), s.installed())
	if errors.Is(err, fs.ErrExist) {
		return nil // another run installed the same bytes first
	}
	if err != nil {
		return fmt.Errorf("move zig into the Ze cache: %w", err)
	}
	return nil
}

// download writes url to path and refuses bytes with another SHA-256.
func (s Store) download(ctx context.Context, url, path string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return fmt.Errorf("download zig: %w", err)
	}
	defer response.Body.Close() //nolint:errcheck // a body that is only read
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: the server answered %s", url, response.Status)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: in the staging folder
	if err != nil {
		return fmt.Errorf("keep the zig archive: %w", err)
	}
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, archiveBytesMax+1))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	if size > archiveBytesMax {
		return fmt.Errorf("download %s: the archive is larger than %d bytes", url, archiveBytesMax)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != s.archive.sha256 {
		return fmt.Errorf("the SHA-256 of %s is %s, and the tree records %s, so the archive was not kept", url, got, s.archive.sha256)
	}
	return nil
}

// unpack writes the folders and regular files of a .tar.xz that lie under top.
// The official archives hold nothing else, so any other entry is refused.
func unpack(ctx context.Context, packed, to, top string) error {
	file, err := os.Open(packed) //nolint:gosec // G304: in the staging folder
	if err != nil {
		return fmt.Errorf("open the zig archive: %w", err)
	}
	defer file.Close() //nolint:errcheck // read-only
	stream, err := xz.NewReader(file)
	if err != nil {
		return fmt.Errorf("read the zig archive: %w", err)
	}
	entries := tar.NewReader(stream)
	left := filesBytesMax
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("unpack zig: %w", err)
		}
		entry, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the zig archive: %w", err)
		}
		name := filepath.Clean(filepath.FromSlash(entry.Name))
		if name != top && !strings.HasPrefix(name, top+string(filepath.Separator)) {
			return fmt.Errorf("the zig archive holds %q, which is outside %s", entry.Name, top)
		}
		target := filepath.Join(to, name)
		if entry.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o750); err != nil {
				return fmt.Errorf("unpack zig: %w", err)
			}
			continue
		}
		if entry.Typeflag != tar.TypeReg {
			return fmt.Errorf("the zig archive holds %q, which is no regular file", entry.Name)
		}
		if entry.Size > left {
			return fmt.Errorf("the zig archive unpacks to more than %d bytes", filesBytesMax)
		}
		left -= entry.Size
		if err := writeEntry(target, entries, entry.FileInfo().Mode().Perm()); err != nil {
			return err
		}
	}
}

func writeEntry(path string, content io.Reader, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("unpack zig: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) //nolint:gosec // G304: unpack checked the name
	if err != nil {
		return fmt.Errorf("unpack zig: %w", err)
	}
	_, copyErr := io.Copy(file, content) //nolint:gosec // G110: unpack bounds the size of each entry
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return fmt.Errorf("unpack %s: %w", path, err)
	}
	return nil
}
