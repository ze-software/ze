// Design: docs/contributing/preview-artifacts.md -- compiler-selected provenance.
package buildcompile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/appliance"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// DaemonInputs asks the activated compiler for the population of each daemon a
// preview builds: both targets with VPP, and the arm64 one without it, which the
// website's router lab runs. tags are those of a daemon with VPP. The two VPP
// files a build embeds are not in paths, because the checkout does not hold them:
// the VPP pin names their digests, and the caller records the pin.
// Standard-library provenance is the exact toolchain pin and stdpatch inputs;
// nonstandard dependencies MUST be local vendored source, so no source read
// from an arbitrary module cache can disappear from the manifest.
func DaemonInputs(ctx context.Context, root string) (paths, tags []string, pin string, err error) {
	yangInputs, err := yangglue.EnsureBuildCache(ctx, root)
	if err != nil {
		return nil, nil, "", err
	}
	tc, err := gotoolchain.New(root)
	if err != nil {
		return nil, nil, "", err
	}
	tagText, err := repofeaturetags.DaemonBuildTags(root, repofeaturetags.DaemonBase)
	if err != nil {
		return nil, nil, "", err
	}
	selected := make(map[string]bool, len(yangInputs.Sources))
	// The compiler sees derived Go. A source export reproduces those files
	// from the exact YANG inputs and generator code recorded here.
	for _, path := range yangInputs.Sources {
		selected[path] = true
	}
	work, err := os.MkdirTemp("", "ze-preview-inputs-*")
	if err != nil {
		return nil, nil, "", err
	}
	defer os.RemoveAll(work) //nolint:errcheck // disposable overlay outside the checkout
	overlay, err := listingOverlay(work)
	if err != nil {
		return nil, nil, "", err
	}
	withVPP := vppTags(tagText)
	for _, target := range []struct{ arch, tags, overlay string }{
		{archAMD64, withVPP, overlay},
		{archARM64, withVPP, overlay},
		{archARM64, tagText, ""},
	} {
		arch := target.arch
		argv := []string{"go", "list", "-mod=vendor", "-deps", "-json", goTagsFlag, target.tags, "./cmd/ze"}
		if target.overlay != "" {
			argv = withOverlay(argv, target.overlay)
		}
		environ := previewEnvironment(tc.EnvironmentContext(ctx, gotoolchain.EnvOptions{GOOS: linuxOS, GOARCH: arch}))
		command := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // G204: fixed go list argv; the tags come from the checkout's feature-gates.txt via repofeaturetags.DaemonBuildTags.
		command.Dir, command.Env = root, environ
		var stderr bytes.Buffer
		command.Stderr = &stderr
		body, err := command.Output()
		if err != nil {
			return nil, nil, "", fmt.Errorf("select Linux %s preview inputs: %w: %s", arch, err, stderr.String())
		}
		if err := selectedInputs(root, body, selected); err != nil {
			return nil, nil, "", err
		}
	}
	for _, path := range yangInputs.Artifacts {
		delete(selected, path)
	}
	manifest, archive := appliance.VPPEmbedPaths()
	for _, path := range []string{manifest, archive} {
		if !selected[path] {
			return nil, nil, "", fmt.Errorf("a preview daemon with the tag %s does not embed %s, so it would carry no VPP", appliance.VPPRuntimeBuildTag, path)
		}
		delete(selected, path)
	}
	for path := range selected {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths, strings.Fields(withVPP), tc.GoToolchain, nil
}

// listingOverlay writes an overlay that puts an empty file at each path the VPP
// tag embeds. The listing needs those files to exist and never reads them, so
// the population can be listed without the bundles.
func listingOverlay(work string) (string, error) {
	empty := filepath.Join(work, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		return "", err
	}
	overlay := filepath.Join(work, "overlay.json")
	entry := appliance.VPPBundleEntry{ManifestPath: empty, ArchivePath: empty}
	if err := appliance.WriteVPPOverlay(overlay, entry); err != nil {
		return "", err
	}
	return overlay, nil
}

func selectedInputs(root string, body []byte, selected map[string]bool) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	count := 0
	for {
		var pkg struct {
			Dir, ImportPath                                                                                                     string
			Standard, Incomplete                                                                                                bool
			Error                                                                                                               *struct{ Err string }
			GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles, SwigFiles, SwigCXXFiles, SysoFiles, EmbedFiles []string
		}
		if err := decoder.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("decode preview input population: %w", err)
		}
		if pkg.Incomplete || pkg.Error != nil {
			return fmt.Errorf("incomplete preview dependency %s", pkg.ImportPath)
		}
		count++
		if pkg.Standard {
			continue
		}
		if !filepath.IsAbs(pkg.Dir) {
			return fmt.Errorf("dependency %s has no absolute source directory", pkg.ImportPath)
		}
		for _, files := range [][]string{pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles, pkg.MFiles, pkg.HFiles, pkg.FFiles, pkg.SFiles, pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles, pkg.EmbedFiles} {
			for _, name := range files {
				rel, err := filepath.Rel(root, filepath.Join(pkg.Dir, name))
				if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					return fmt.Errorf("dependency %s reads source outside checkout", pkg.ImportPath)
				}
				selected[filepath.ToSlash(rel)] = true
			}
		}
	}
	if count == 0 || len(selected) == 0 {
		return errors.New("compiler selected no preview source inputs")
	}
	return nil
}
