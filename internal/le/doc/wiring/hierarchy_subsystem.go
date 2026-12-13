// Design: docs/contributing/navigating-the-code.md -- subsystem README.md hierarchy check
// Overview: hierarchy.go -- documentation hierarchy gate orchestrator
//
// hierarchy_subsystem.go validates local subsystem README.md files under
// internal/component/, internal/plugins/, internal/component/bgp/plugins/,
// and internal/core/ for `le doc check hierarchy`.
package docwiring

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/opererr"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
)

// checkSubsystemReadmes verifies every required subsystem code directory
// carries a valid README.md naming its dedicated primary design doc under
// docs/architecture/ (never catch-all core-design.md). An existing README.md
// is always validated unconditionally; a missing README.md is reported unless
// ai/doc-coverage-baseline.txt explicitly lists that directory.
func checkSubsystemReadmes(root string) ([]HierarchyFinding, error) {
	dirs, err := docindex.RequiredSubsystemDirs(root)
	if err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	baselineList, _, err := docindex.BaselineEntries(root)
	if err != nil {
		return nil, err
	}
	baselineSet := make(map[string]bool, len(baselineList))
	for _, entry := range baselineList {
		baselineSet[entry] = true
	}

	var findings []HierarchyFinding
	for _, dir := range dirs {
		readmeRel := dir + "/" + readmeFileName
		abs := filepath.Join(root, filepath.FromSlash(readmeRel))
		info, statErr := os.Stat(abs)
		if statErr != nil {
			if !errors.Is(statErr, os.ErrNotExist) {
				return nil, fmt.Errorf("inspecting %s: %w", readmeRel, statErr)
			}
			if baselineSet[dir] {
				continue
			}
			findings = append(findings, HierarchyFinding{
				Check: hierarchyCheckSubsystemReadme,
				Path:  dir,
				Message: opererr.New(
					"required subsystem directory lacks README.md",
					whySubsystemReadme,
					"create "+readmeRel+" naming its primary docs/architecture/ design doc, then run ./le doc check hierarchy",
				).Error(),
			})
			continue
		}
		if info.IsDir() {
			findings = append(findings, HierarchyFinding{
				Check: hierarchyCheckSubsystemReadme,
				Path:  dir,
				Message: opererr.New(
					readmeRel+" is a directory, not a README.md file",
					whySubsystemReadme,
					"replace "+readmeRel+" with a valid subsystem README.md and run ./le doc check hierarchy",
				).Error(),
			})
			continue
		}
		parsed, parseErr := docindex.ParseSubsystemReadme(root, readmeRel)
		if parseErr != nil {
			return nil, parseErr
		}
		for _, prob := range parsed.Problems {
			line := prob.Line
			if line <= 0 {
				line = 1
			}
			findings = append(findings, HierarchyFinding{
				Check: hierarchyCheckSubsystemReadme,
				Path:  withLine(readmeRel, line),
				Message: opererr.New(
					prob.Message,
					whySubsystemReadme,
					"update "+readmeRel+" to follow the subsystem README.md format and run ./le doc check hierarchy",
				).Error(),
			})
		}
	}
	return findings, nil
}
