// Design: docs/research/vpp-deployment-reference.md -- places the VPP bundle in the prepared gokrazy instance config.json.
// Related: prepare.go -- Prepare calls addVPPBundle when VPPBundleArchive is provided.

package instance

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// VPPBundlePackage names the Ze daemon package in gokrazy PackageConfig.
	VPPBundlePackage = "github.com/ze-software/ze/cmd/ze"
	// VPPBundleDest is the read-only appliance root path carrying the VPP bundle.
	VPPBundleDest = "/usr/lib/ze/vpp"
	// VPPBundleFolderEnv points Ze at the folder holding the VPP bundle on the appliance.
	VPPBundleFolderEnv = "ZE_FOLDER=/usr/lib/ze"

	vppBundleFolderValue   = "/usr/lib/ze"
	vppBundleArchiveSuffix = ".tar.zst"
)

func addVPPBundle(configData []byte, configPath, archivePath string) ([]byte, error) {
	if !strings.HasSuffix(archivePath, vppBundleArchiveSuffix) {
		return nil, fmt.Errorf("unexpected VPP bundle archive filename %q (want suffix %s)", archivePath, vppBundleArchiveSuffix)
	}
	archivePrefix := strings.TrimSuffix(archivePath, vppBundleArchiveSuffix)
	if archivePrefix == "" {
		return nil, errors.New("empty VPP bundle archive prefix")
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(configData, &obj); err != nil {
		return nil, fmt.Errorf("parse instance config: %w", err)
	}
	packages := make(map[string]map[string]json.RawMessage)
	if raw, ok := obj["PackageConfig"]; ok {
		if err := json.Unmarshal(raw, &packages); err != nil {
			return nil, fmt.Errorf("parse PackageConfig: %w", err)
		}
	}
	pkg := packages[VPPBundlePackage]
	if pkg == nil {
		pkg = make(map[string]json.RawMessage)
	}

	extraPaths := make(map[string]string)
	if raw, ok := pkg["ExtraFilePaths"]; ok {
		if err := json.Unmarshal(raw, &extraPaths); err != nil {
			return nil, fmt.Errorf("parse ExtraFilePaths of %s: %w", VPPBundlePackage, err)
		}
	}
	if existing, taken := extraPaths[VPPBundleDest]; taken {
		var problem textbuf.Buffer
		problem.Str(configPath).Str(" already places a file at ").Str(VPPBundleDest)
		var why textbuf.Buffer
		why.Str("Ze writes the image's VPP bundle at ").Str(VPPBundleDest).
			Str(", so the image would ship ").Quoted(existing).Str(" instead")
		var fix textbuf.Buffer
		fix.Str("remove PackageConfig[").Quoted(VPPBundlePackage).Str("].ExtraFilePaths[").
			Quoted(VPPBundleDest).Str("] from ").Str(configPath)
		return nil, opererr.New(problem.String(), why.String(), fix.String())
	}
	extraPaths[VPPBundleDest] = archivePrefix

	var envList []string
	if raw, ok := pkg["Environment"]; ok {
		if err := json.Unmarshal(raw, &envList); err != nil {
			return nil, fmt.Errorf("parse Environment of %s: %w", VPPBundlePackage, err)
		}
	}
	updatedEnv, err := mergeVPPBundleFolderEnv(envList, configPath)
	if err != nil {
		return nil, err
	}

	if pkg["ExtraFilePaths"], err = json.Marshal(extraPaths); err != nil {
		return nil, fmt.Errorf("encode ExtraFilePaths: %w", err)
	}
	if pkg["Environment"], err = json.Marshal(updatedEnv); err != nil {
		return nil, fmt.Errorf("encode Environment: %w", err)
	}
	packages[VPPBundlePackage] = pkg
	if obj["PackageConfig"], err = json.Marshal(packages); err != nil {
		return nil, fmt.Errorf("encode PackageConfig: %w", err)
	}
	out, err := json.MarshalIndent(obj, "", "    ")
	if err != nil {
		return nil, fmt.Errorf("encode instance config: %w", err)
	}
	return out, nil
}

func mergeVPPBundleFolderEnv(existing []string, configPath string) ([]string, error) {
	out := slices.Clone(existing)
	hasFolder := false
	for _, entry := range existing {
		key, val, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if !isZeFolderEnvKey(key) {
			continue
		}
		if val != vppBundleFolderValue {
			var problem textbuf.Buffer
			problem.Str(configPath).Str(" already sets ").Str(key).Byte('=').Str(val)
			var why textbuf.Buffer
			why.Str("Ze's appliance image places the VPP bundle under ").Str(vppBundleFolderValue)
			var fix textbuf.Buffer
			fix.Str("remove ").Str(key).Str(" or set ").Str(VPPBundleFolderEnv).Str(" in ").Str(configPath)
			return nil, opererr.New(problem.String(), why.String(), fix.String())
		}
		hasFolder = true
	}
	if !hasFolder {
		out = append(out, VPPBundleFolderEnv)
	}
	return out, nil
}

func isZeFolderEnvKey(key string) bool {
	if strings.EqualFold(key, "ZE_FOLDER") {
		return true
	}
	return strings.EqualFold(key, "ze.folder")
}
