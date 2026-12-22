// Design: docs/contributing/preview-artifacts.md -- portable daemon archives.
package buildpreview

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/installlayout"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

// licenseName names the licence file in the checkout a preview is built from, and in each
// archive, which carries that file under the same name.
const licenseName = "LICENSE"

const archiveReadme = `Ze preview: an identified evaluation build, not a signed stable release.

The archive stores its files at their installed paths: the launcher at
usr/local/bin/ze, and this version in its own directory under
usr/local/lib/ze. The enclosing manifest records architecture, features and
exact source identity.

Check the archive against a trusted copy of SHA256SUMS before extracting it:
  sha256sum --check --ignore-missing SHA256SUMS

On the matching Linux architecture, extract it at / and set up the service:
  sudo tar -C / -xzf <archive>
  /usr/local/bin/ze version
  sudo /usr/local/bin/ze install

To update, run the same commands with a newer archive. A version with another
number stays installed beside the new one, a build with the same number replaces
the one you have, and the launcher starts the newest.

To remove the service, the launcher and every installed version:
  sudo systemctl stop ze.service
  sudo /usr/local/bin/ze uninstall all

Review the initial configuration and provision authentication before exposing
management access. Native installation uses systemd, and removal preserves
configuration and persistent state. See docs/guide/ubuntu-build-install.md and
docs/guide/docker.md in the corresponding source checkout.

This archive carries no credentials. Publication requires complete corresponding
source and the project's release signing and publication gates.
`

func fileSum(path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // G304: the caller names a build output, a checkout input, or a bundle entry safeName confines to the bundle directory
	if err != nil {
		return "", err
	}
	defer file.Close() //nolint:errcheck // read-only file
	return readerSum(file)
}

func readerSum(reader io.Reader) (string, error) {
	sum := sha256.New()
	if _, err := io.Copy(sum, reader); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// archiveMembers names the four members of a preview archive for one release.
type archiveMembers struct {
	launcher string
	license  string
	readme   string
	binary   string
}

// archiveMemberCount is how many members archiveMembers names.
const archiveMemberCount = 4

// membersOf answers the member names the release writer gives release: the
// installed paths under /usr/local, without the leading slash.
func membersOf(release string) archiveMembers {
	const prefix = "/usr/local"
	member := func(path string) string { return strings.TrimPrefix(filepath.ToSlash(path), "/") }
	dir := installlayout.VersionDir(prefix, release)
	return archiveMembers{
		launcher: member(installlayout.LauncherPath(prefix)),
		license:  member(filepath.Join(dir, licenseName)),
		readme:   member(filepath.Join(dir, "README.md")),
		binary:   member(filepath.Join(dir, installlayout.BinaryName)),
	}
}

// writeArchive writes the archive of one architecture with the release's own
// writer, so a preview unpacks into the layout every Ze installation has. The
// version directory takes the numeric release name the Debian package has.
func writeArchive(root, binary, output, version, arch string, source Source) error {
	license, err := os.ReadFile(filepath.Join(root, licenseName)) //nolint:gosec // G304: a fixed name under the checkout root the action located
	if err != nil {
		return err
	}
	stamp, err := time.Parse(time.RFC3339, source.BuildDate)
	if err != nil {
		return err
	}
	target, err := buildrelease.LookupTarget(targetOS, arch)
	if err != nil {
		return err
	}
	return buildrelease.WriteTarGzArchive(output, &buildrelease.ArchiveInput{
		Tag:        packageVersion(version),
		Target:     target,
		BinaryPath: binary,
		License:    license,
		Readme:     []byte(archiveReadme),
		Launcher:   installlayout.LauncherScript,
		CommitTime: stamp,
	})
}
