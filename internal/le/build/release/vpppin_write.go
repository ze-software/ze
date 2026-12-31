// Design: docs/architecture/appliance/release-build.md -- writes the VPP pin from the built bundles of both architectures.
// Related: vpppin.go -- reads and checks the pin this file writes; actions.go -- registers the action.
package buildrelease

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	kwBaseURL = "base-url"
	kwAssets  = "assets"
	kwBundle  = "bundle"

	vppPinHelpCommand = "./le build release vpp-pin help"
)

// VPPPinOptions configures WriteVPPBundlePin.
type VPPPinOptions struct {
	RepoRoot string
	// BaseURL is the https:// or file:// location that will serve every file
	// of AssetsDir under its own name.
	BaseURL string
	// AssetsDir receives the files to upload. It MUST be absent or empty.
	AssetsDir string
	// BundleDirs are bundle cache entries copied from other hosts. An
	// architecture none of them holds comes from this host's cache.
	BundleDirs []string
}

// VPPPinAsset is one file to upload, at the URL the pin records for it.
type VPPPinAsset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// VPPPinResult is the structured answer of `le build release vpp-pin`.
type VPPPinResult struct {
	Pin          string        `json:"pin"`
	Version      string        `json:"version"`
	SourceCommit string        `json:"source-commit"`
	PatchDigest  string        `json:"patch-digest"`
	AssetsDir    string        `json:"assets-dir"`
	Assets       []VPPPinAsset `json:"assets"`
}

var vppPinAction = leaction.Action{
	Verb:    "vpp-pin",
	Does:    "update",
	Writes:  true,
	Summary: "write the VPP pin of the Linux release targets",
	Why:     "Write " + VPPBundlePinFile + " from the built VPP bundles of both Linux architectures, and copy the files to upload into one directory under the names the pin gives them. It uploads nothing.",
	Parameters: []leaction.Parameter{
		{
			Keyword:     kwBaseURL,
			Kind:        leaction.KindLabel,
			Value:       "url",
			Help:        "https:// location that will serve the uploaded files",
			Requirement: leaction.Required,
		},
		{
			Keyword:     kwAssets,
			Kind:        leaction.KindPath,
			Value:       valDirectory,
			Help:        "new directory that receives the files to upload",
			Requirement: leaction.Required,
		},
		{
			Keyword:     kwBundle,
			Kind:        leaction.KindPath,
			Value:       valDirectory,
			Help:        "bundle cache entry copied from another host, name unchanged",
			Requirement: leaction.Optional,
			Repeat:      true,
		},
	},
	AnswerArgs: answerVPPPin,
}

func answerVPPPin(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(
			err,
			"the VPP pin cannot be written: no Ze repository checkout here",
			"The pin is a file of the checkout, and is checked against its VPP patches. Change to the checkout containing go.mod.",
			vppPinHelpCommand,
		))
		return nil, 1
	}
	result, err := WriteVPPBundlePin(&VPPPinOptions{
		RepoRoot:   root,
		BaseURL:    args.One(kwBaseURL),
		AssetsDir:  args.One(kwAssets),
		BundleDirs: args.Values(kwBundle),
	})
	if err != nil {
		leaction.ReportError(asOperatorError(
			err,
			"the VPP pin could not be written",
			"Repair the reported bundle or directory before retrying.",
			vppPinHelpCommand,
		))
		return nil, 1
	}
	return result, 0
}

// pinWriter collects one pin while it copies the pinned files into assetsDir.
type pinWriter struct {
	baseURL   string
	assetsDir string
	pin       VPPBundlePin
	assets    []VPPPinAsset
}

// WriteVPPBundlePin validates the VPP bundle of every supported Linux target
// against the checkout, copies the files to publish into AssetsDir, and then
// writes the pin by atomic rename. A refused run leaves the pin as it was.
func WriteVPPBundlePin(opts *VPPPinOptions) (VPPPinResult, error) {
	baseURL, err := parsePinBaseURL(opts.BaseURL)
	if err != nil {
		return VPPPinResult{}, err
	}
	if err := checkPinAssetsDir(opts.AssetsDir); err != nil {
		return VPPPinResult{}, err
	}
	supplied, err := suppliedBundles(opts.RepoRoot, opts.BundleDirs)
	if err != nil {
		return VPPPinResult{}, err
	}
	writer := pinWriter{baseURL: baseURL, assetsDir: opts.AssetsDir, pin: VPPBundlePin{Bundles: map[string]VPPPinnedBundle{}}}
	targets := SupportedTargets()
	for i := range targets {
		if targets[i].OS != osLinux {
			continue
		}
		entry, ok := supplied[targets[i].Arch]
		if !ok {
			entry, err = cachedPinBundle(opts.RepoRoot, targets[i])
			if err != nil {
				return VPPPinResult{}, err
			}
		}
		if err := writer.addBundle(entry, targets[i]); err != nil {
			return VPPPinResult{}, err
		}
	}
	slices.SortFunc(writer.pin.Sources, func(a, b VPPPinnedSource) int { return cmp.Compare(a.Name, b.Name) })
	if err := validateVPPBundlePin(&writer.pin); err != nil {
		return VPPPinResult{}, err
	}

	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false) // licence texts hold <addresses>
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(&writer.pin); err != nil {
		return VPPPinResult{}, err
	}
	pinPath := filepath.Join(opts.RepoRoot, filepath.FromSlash(VPPBundlePinFile))
	if err := writeFileAtomically(pinPath, func(w io.Writer) error {
		_, writeErr := w.Write(body.Bytes())
		return writeErr
	}); err != nil {
		return VPPPinResult{}, err
	}
	return VPPPinResult{
		Pin:          pinPath,
		Version:      writer.pin.Version,
		SourceCommit: writer.pin.SourceCommit,
		PatchDigest:  writer.pin.PatchDigest,
		AssetsDir:    opts.AssetsDir,
		Assets:       writer.assets,
	}, nil
}

// parsePinBaseURL accepts what DefaultVPPAssetFetcher can fetch from, and
// answers it without a trailing slash.
func parsePinBaseURL(raw string) (string, error) {
	refuse := func(cause error) (string, error) {
		return "", opererr.Wrap(
			cause,
			"the base URL "+raw+" cannot serve the VPP files",
			"The release build adds a file name to it, and fetches only from https:// with a host, or from file:// with an absolute path for a rehearsal on one host. It takes no query and no fragment.",
			vppPinHelpCommand,
		)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return refuse(err)
	}
	if parsed.RawQuery != "" {
		return refuse(nil)
	}
	if parsed.Fragment != "" {
		return refuse(nil)
	}
	switch parsed.Scheme {
	case "https":
		if parsed.Host == "" {
			return refuse(nil)
		}
	case "file":
		if !path.IsAbs(parsed.Path) {
			return refuse(nil)
		}
	default: // Open set: the operator typed the scheme.
		return refuse(nil)
	}
	return strings.TrimRight(raw, "/"), nil
}

func checkPinAssetsDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return opererr.Wrap(err, "cannot use "+dir+" as the assets directory",
			"The files to upload are written into a new or empty directory.", "ls -ld "+dir)
	}
	if len(entries) > 0 {
		return opererr.New("the assets directory "+dir+" is not empty",
			"Files of an earlier run would be uploaded with the new ones. Name a new directory with 'assets'.", "ls -A "+dir)
	}
	return nil
}

// suppliedBundles validates the bundle directories the operator named and
// answers them by architecture.
func suppliedBundles(root string, dirs []string) (map[string]appliance.VPPBundleEntry, error) {
	entries := make(map[string]appliance.VPPBundleEntry, len(dirs))
	for _, dir := range dirs {
		entry, err := suppliedBundle(root, dir)
		if err != nil {
			return nil, err
		}
		if earlier, ok := entries[entry.Key.Arch]; ok {
			return nil, opererr.New(
				"two bundle directories hold VPP for linux/"+entry.Key.Arch+": "+filepath.Dir(earlier.ArchivePath)+" and "+dir,
				"The pin names one bundle for each architecture. Give 'bundle' once for each.",
				vppPinHelpCommand,
			)
		}
		entries[entry.Key.Arch] = entry
	}
	return entries, nil
}

func suppliedBundle(root, dir string) (appliance.VPPBundleEntry, error) {
	manifest, err := readBundleManifest(filepath.Join(dir, appliance.VPPBundleManifestName))
	if err != nil {
		return appliance.VPPBundleEntry{}, opererr.Wrap(err, dir+" is not a VPP bundle directory",
			"It must hold manifest.json, vpp-bundle.tar.zst and sources/, as the bundle cache does.",
			"ls -l "+dir)
	}
	key, err := appliance.VPPBundleCacheKey(root, manifest.Arch, "")
	if err != nil {
		return appliance.VPPBundleEntry{}, err
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return appliance.VPPBundleEntry{}, err
	}
	// The manifest records the commit and the patches, not the recipe or the
	// plugin list. The cache entry's name carries the key of all of them.
	want := filepath.Base(key.CacheDir)
	if filepath.Base(absolute) != want {
		return appliance.VPPBundleEntry{}, opererr.New(
			"the VPP bundle in "+dir+" was not built from this checkout's VPP inputs",
			"A bundle of this checkout is in a directory named "+want+", and the copy must keep that name. Build it on a host of its architecture, at this commit.",
			appliance.VPPBundleBuildCommand(key.Arch, ""),
		)
	}
	key.CacheDir = absolute
	entry := appliance.EntryForKey(key)
	if err := appliance.ValidateVPPBundleDir(entry, absolute); err != nil {
		return appliance.VPPBundleEntry{}, opererr.Wrap(err, "the VPP bundle in "+dir+" is incomplete or damaged",
			"Every file must match the manifest. Copy the directory again from the host that built it, or build it again there.",
			appliance.VPPBundleBuildCommand(key.Arch, ""))
	}
	return entry, nil
}

func cachedPinBundle(root string, target Target) (appliance.VPPBundleEntry, error) {
	entry, err := appliance.CachedVPPBundle(root, target.Arch, "")
	if err != nil {
		return appliance.VPPBundleEntry{}, opererr.Wrap(err,
			"the pin needs the VPP bundle for "+target.Pair()+", and this host's cache has no usable one",
			"Build it on a host of that architecture. When that is another host, copy its cache entry here under the same name and name the copy with 'bundle'",
			appliance.VPPBundleBuildCommand(target.Arch, ""))
	}
	return entry, nil
}

func readBundleManifest(manifestPath string) (*programbundle.Manifest, error) {
	body, err := os.ReadFile(manifestPath) //nolint:gosec // G304: manifest of a bundle directory the operator named
	if err != nil {
		return nil, err
	}
	return programbundle.ParseManifest(body)
}

func (w *pinWriter) addBundle(entry appliance.VPPBundleEntry, target Target) error {
	manifest, err := readBundleManifest(entry.ManifestPath)
	if err != nil {
		return err
	}
	if w.pin.Version == "" {
		w.pin.Version = manifest.Version
		w.pin.SourceCommit = manifest.SourceCommit
		w.pin.PatchDigest = manifest.PatchDigest
	}
	if err := checkPinnedManifestIdentity(manifest, &w.pin, target); err != nil {
		return err
	}
	// Both architectures cache their files under the same names, so the
	// published names add the cache entry's own.
	prefix := "vpp-bundle-" + filepath.Base(entry.Key.CacheDir)
	archive, err := w.addAsset(entry.ArchivePath, prefix+".tar.zst")
	if err != nil {
		return err
	}
	sidecar, err := w.addAsset(entry.ManifestPath, prefix+".json")
	if err != nil {
		return err
	}
	w.pin.Bundles[target.Pair()] = VPPPinnedBundle{
		Key:           entry.Key.Key,
		ArchiveName:   archive.Name,
		ArchiveURL:    archive.URL,
		ArchiveSHA256: archive.SHA256,

		ManifestName:   sidecar.Name,
		ManifestURL:    sidecar.URL,
		ManifestSHA256: sidecar.SHA256,
	}
	if err := w.addSources(entry.SourcesDir, manifest.Licences); err != nil {
		return err
	}
	return w.addLicenses(entry.ArchivePath, manifest)
}

// addAsset copies the file at from into the assets directory as name.
func (w *pinWriter) addAsset(from, name string) (VPPPinAsset, error) {
	if err := validatePayloadFilename(name); err != nil {
		return VPPPinAsset{}, err
	}
	if _, err := lstatRegularFile(from); err != nil {
		return VPPPinAsset{}, err
	}
	in, err := os.Open(from) //nolint:gosec // G304: file of a validated bundle directory
	if err != nil {
		return VPPPinAsset{}, err
	}
	defer in.Close() //nolint:errcheck // read-only input
	dest := filepath.Join(w.assetsDir, name)
	if err := writeFileAtomically(dest, func(out io.Writer) error {
		_, copyErr := io.Copy(out, in)
		return copyErr
	}); err != nil {
		return VPPPinAsset{}, err
	}
	sum, err := FileSHA256(dest)
	if err != nil {
		return VPPPinAsset{}, err
	}
	asset := VPPPinAsset{Name: name, URL: w.baseURL + "/" + url.PathEscape(name), SHA256: sum}
	w.assets = append(w.assets, asset)
	return asset, nil
}

// addSources pins every file of a bundle's sources directory once. Both
// architectures usually ship the same files. A file name that carries two
// contents is refused, because a release holds one file of each name.
func (w *pinWriter) addSources(dir string, licences []programbundle.ManifestLicence) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	licenceOf := sourceLicences(licences)
	present := make(map[string]bool, len(files))
	for _, file := range files {
		name := file.Name()
		present[name] = true
		from := filepath.Join(dir, name)
		component := sourcePackage(name)
		licence, ok := licenceOf[component]
		if !ok {
			return opererr.New("no VPP component claims the source file "+from,
				"The pin publishes only the sources of components the bundle's manifest lists. Remove the file if the copy added it.",
				"ls -lA "+dir)
		}
		known := slices.IndexFunc(w.pin.Sources, func(s VPPPinnedSource) bool { return s.Name == name })
		if known >= 0 {
			sum, err := FileSHA256(from)
			if err != nil {
				return err
			}
			if sum != w.pin.Sources[known].SHA256 {
				return opererr.New("the two VPP bundles hold different source files named "+name,
					"A release publishes one file of each name. Build both bundles again, close together, so both take the same Ubuntu source packages.",
					"ls -l "+from)
			}
			continue
		}
		asset, err := w.addAsset(from, name)
		if err != nil {
			return err
		}
		w.pin.Sources = append(w.pin.Sources, VPPPinnedSource{
			Name: asset.Name, Component: component, License: licence, URL: asset.URL, SHA256: asset.SHA256,
		})
	}
	for _, licence := range licences {
		if licence.SourceTar == "" {
			continue
		}
		if !present[path.Base(licence.SourceTar)] {
			return opererr.New("the VPP bundle has no source archive for "+licence.Component,
				"Its licence requires "+licence.SourceTar+" to be published beside the binary, and "+dir+" does not hold it. Copy the bundle again from the host that built it.",
				"ls -l "+dir)
		}
	}
	return nil
}

// sourceLicences maps a Debian source package to the licence of the components
// built from it.
func sourceLicences(licences []programbundle.ManifestLicence) map[string]string {
	byPackage := make(map[string]string, len(licences))
	for _, licence := range licences {
		if licence.SourceTar == "" {
			continue
		}
		name := sourcePackage(path.Base(licence.SourceTar))
		known, ok := byPackage[name]
		if !ok {
			byPackage[name] = licence.Licence
			continue
		}
		if !slices.Contains(strings.Split(known, " AND "), licence.Licence) {
			byPackage[name] = known + " AND " + licence.Licence
		}
	}
	return byPackage
}

// sourcePackage reads the package out of a Debian source file name,
// <package>_<version>.<suffix>.
func sourcePackage(name string) string {
	component, _, _ := strings.Cut(name, "_")
	return component
}

// addLicenses copies the licence text of each bundled component out of the
// archive. A text both architectures hold is recorded once.
func (w *pinWriter) addLicenses(archivePath string, manifest *programbundle.Manifest) error {
	workDir, err := os.MkdirTemp("", "ze-vpp-pin-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // temporary unpack directory
	unpacked, err := programbundle.UnpackFile(workDir, archivePath, manifest, programbundle.UnpackOptions{})
	if err != nil {
		return err
	}
	for _, licence := range manifest.Licences {
		text, err := os.ReadFile(filepath.Join(unpacked, filepath.FromSlash(licence.TextPath))) //nolint:gosec // G304: manifest-validated relative path in our own unpack directory
		if err != nil {
			return err
		}
		if !utf8.Valid(text) {
			return errors.New("licence text of " + licence.Component + " is not UTF-8, so the pin cannot hold it unchanged")
		}
		license := VPPComponentLicense{Component: licence.Component, License: licence.Licence, Text: string(text)}
		if slices.Contains(w.pin.Licenses, license) {
			continue
		}
		w.pin.Licenses = append(w.pin.Licenses, license)
	}
	return nil
}
