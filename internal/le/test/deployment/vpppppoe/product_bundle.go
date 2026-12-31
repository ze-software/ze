// Design: docs/labs/pppoe-interop.md -- managed VPP bundle staging and lab observers.
// Related: product_plan.go -- mounts /product/folder into vppPeer and /run/ze-vpp diagnostics.
package testvpppppoe

import (
	"archive/tar"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	productFolderTarget     = "/product/folder"
	productPortsCLIEvidence = "product-ports.cli"
	productRunDir           = "/run/ze-vpp"
	productAPISocket        = productRunDir + "/api.sock"
	productCLIPath          = productRunDir + "/cli.sock"
	productStatsSocket      = productRunDir + "/stats.sock"
	productVPPLog           = "/var/log/ze-vpp/vpp.log"
	hostVLANAccessInterface = "host-eth0.100"
	productLogLevelInfo     = "info"
)

const vppMainPIDCommand = `for p in /proc/[0-9]*; do c=$(cat "$p/comm" 2>/dev/null || true); if [ "$c" = "vpp_main" ]; then echo "${p##*/}"; fi; done`

type productWarningRow struct {
	Code    string `json:"code"`
	Source  string `json:"source"`
	Subject string `json:"subject"`
	Message string `json:"message"`
}

func productCLI(ctx context.Context, lab interoplab.CheckerLab, args ...string) (string, error) {
	return query(ctx, lab, vppPeer, append([]string{vppctlCommand, "-s", productCLIPath}, args...)...)
}

func prepareProductBundle(root, work string) error {
	arch := kernelbuilder.HostArch()
	entry, err := appliance.CachedVPPBundle(root, arch, appliance.VPPBundlePlatformDefault)
	if err != nil {
		return opererr.Wrap(err,
			"cached VPP bundle for "+arch+" is absent",
			"Build and cache the self-contained VPP bundle before running the product PPPoE lab.",
			appliance.VPPBundleBuildCommand(arch, appliance.VPPBundlePlatformDefault))
	}
	if _, err := programbundle.ValidateArchive(entry.ArchivePath); err != nil {
		return err
	}
	return unpackProductBundleArchive(entry.ArchivePath, filepath.Join(work, "folder", "vpp", "runtime"))
}

func unpackProductBundleArchive(archivePath, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0o755); err != nil { //nolint:gosec // G301: read-only container bundle mount
		return err
	}
	f, err := os.Open(archivePath) //nolint:gosec // G304: verified cached VPP bundle archive
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	zr, err := zstd.NewReader(bufio.NewReader(f))
	if err != nil {
		return err
	}
	defer zr.Close()

	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := extractProductBundleEntry(tr, hdr, dstDir); err != nil {
			return err
		}
	}
}

func extractProductBundleEntry(tr *tar.Reader, hdr *tar.Header, dstDir string) error {
	rel := strings.TrimPrefix(hdr.Name, "./")
	if rel == "" {
		return nil
	}
	if rel == "." {
		return nil
	}
	target := filepath.Join(dstDir, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, filepath.Clean(dstDir)+string(filepath.Separator)) {
		return fmt.Errorf("archive entry %q escapes %s", hdr.Name, dstDir)
	}
	mode := os.FileMode(hdr.Mode & 0o777) //nolint:gosec // G115: masked to POSIX permission bits
	switch hdr.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(target, mode|0o755)
	case tar.TypeSymlink:
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // G301: bundle directory hierarchy
			return err
		}
		_ = os.Remove(target)
		return os.Symlink(hdr.Linkname, target)
	case tar.TypeReg:
		return writeProductBundleFile(tr, target, mode)
	default:
		return fmt.Errorf("unexpected tar entry type %q for %s", hdr.Typeflag, hdr.Name)
	}
}

func writeProductBundleFile(tr *tar.Reader, target string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // G301: bundle directory hierarchy
		return err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode) //nolint:gosec // G304: validated relative bundle destination
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, tr); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func parseProductVPPPID(out string) (int, error) {
	var pids []int
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		pid, err := strconv.Atoi(trimmed)
		if err != nil {
			return 0, fmt.Errorf("parse vpp_main pid %q: %w", trimmed, err)
		}
		if pid <= 0 {
			return 0, fmt.Errorf("invalid vpp_main pid %d", pid)
		}
		pids = append(pids, pid)
	}
	if len(pids) == 0 {
		return 0, fmt.Errorf("vpp_main process not found")
	}
	if len(pids) > 1 {
		return 0, fmt.Errorf("multiple vpp_main processes found: %v", pids)
	}
	return pids[0], nil
}

func waitProductVPPPID(ctx context.Context, lab interoplab.CheckerLab, excludePID int) (int, error) {
	pid := 0
	_, _, err := interoplab.Wait(ctx, productWait("vpp_main PID"), func(ctx context.Context) (int, error) {
		out, err := query(ctx, lab, vppPeer, "sh", "-c", vppMainPIDCommand)
		if err != nil {
			return 0, err
		}
		return parseProductVPPPID(out)
	}, func(got int) bool {
		if got <= 0 {
			return false
		}
		if got == excludePID {
			return false
		}
		pid = got
		return true
	})
	return pid, err
}

func parseProductWarnings(raw json.RawMessage) ([]productWarningRow, error) {
	var envelope struct {
		Warnings []productWarningRow `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	return envelope.Warnings, nil
}

func productHasWarningCode(rows []productWarningRow, codes ...string) bool {
	for _, row := range rows {
		if slices.Contains(codes, row.Code) {
			return true
		}
	}
	return false
}

// parseProductPolicerCIR parses VPP `show policer` output for a named
// policer (`Name "<name>"`) and returns its committed information rate in kbps.
func parseProductPolicerCIR(text, policerName string) (uint64, bool) {
	clean := strings.ReplaceAll(text, "\r\n", "\n")
	target := `Name "` + policerName + `"`
	inBlock := false
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "---") {
			inBlock = false
			continue
		}
		if strings.HasPrefix(trimmed, "Name ") {
			inBlock = strings.Contains(trimmed, target)
		}
		if !inBlock {
			continue
		}
		fields := strings.Fields(trimmed)
		for index := 0; index+1 < len(fields); index++ {
			if fields[index] != "cir" {
				continue
			}
			rate, err := strconv.ParseUint(strings.TrimRight(fields[index+1], ","), 10, 64)
			if err == nil {
				return rate, true
			}
		}
	}
	return 0, false
}
