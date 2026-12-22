// Design: website/AI.md -- a producer review can start from an older documentation layout.
// Related: buildproducer.go reads the previous claims and records the migrated routes.
package site

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// versionSelection includes the files that refer to many pages and the assets
// that move with a page. Other producers keep their recorded content. In
// particular, moving the RFC pages must not run a fresh compliance check.
func versionSelection(names []string) (producerSelection, error) {
	for _, producer := range registeredProducers {
		if producer.OnVersionChange {
			names = append(names, producer.Name)
		}
	}
	for _, producer := range derivedProducers {
		names = append(names, producer.Name)
	}
	return selectProducers(names)
}

// migrateVersionedPages relinks the pages of producers that did not run.
// Global pages also link into the documentation. Only the old build's own
// claims authorize a move, and a frozen deck has no shared shell or mirror.
func migrateVersionedPages(output string, recorded []Claim, ran []string) error {
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // The per-file operations own the read verdict.
	for index := range recorded {
		claim := &recorded[index]
		if isReleasePath(claim.Route) {
			continue
		}
		if slices.ContainsFunc(claim.Producers, func(name string) bool { return slices.Contains(ran, name) }) {
			continue
		}
		dest := routeHTML(claim.Route)
		if isFrozenTalkPath(dest) {
			continue
		}
		if err := migratePage(root, output, dest); err != nil {
			return fmt.Errorf("move %s to the new documentation layout: %w", claim.Route, err)
		}
		claim.Route = versionRoute(claim.Route)
	}
	return nil
}

func migratePage(root *os.Root, output, dest string) error {
	page, err := readArtifactPage(root, dest)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if moved := versionPath(dest); moved != dest {
			// A previous attempt can have published this pair before another
			// page failed. Confirm both files before removing the old mirror.
			if err := checkMovedPage(root, filepath.FromSlash(moved)); err != nil {
				return err
			}
			return retirePreviousPages(root, moved)
		}
		return err
	}
	mirror, err := readArtifactPage(root, path.Join(path.Dir(dest), pageMirrorFile))
	if err != nil {
		return err
	}
	return writePublishedPage(output, dest, string(page), string(mirror))
}

func checkMovedPage(root *os.Root, name string) error {
	directory := filepath.Dir(name)
	if err := checkCopyParent(root, directory); err != nil {
		return err
	}
	for _, file := range []string{name, filepath.Join(directory, pageMirrorFile)} {
		info, err := root.Lstat(file)
		if err != nil {
			return fmt.Errorf("previous page is missing and its replacement is incomplete, rebuild with ./le site build: %w", err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file, rebuild with ./le site build", file)
		}
	}
	return nil
}

// retirePreviousPages runs only after the new HTML and mirror both exist. A
// seed can contain either the first preview or the original unversioned page.
func retirePreviousPages(root *os.Root, published string) error {
	name := filepath.FromSlash(strings.TrimPrefix(logicalRoute("/"+published), "/"))
	if err := retireOldPage(root, filepath.Join(documentationBranch, name)); err != nil {
		return err
	}
	return retireOldPage(root, name)
}

// retireOldPage removes only a published page pair. Never clean its directory,
// which can contain another producer's pages and unrelated assets.
func retireOldPage(root *os.Root, name string) error {
	directory := filepath.Dir(name)
	if err := checkCopyParent(root, directory); err != nil {
		return err
	}
	for _, file := range []string{name, filepath.Join(directory, pageMirrorFile)} {
		if err := root.Remove(file); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove previous documentation file %s: %w", file, err)
		}
	}
	return nil
}

// retiredDirectories answers the page directories of a collection whose name is
// not live, under its current address and under both earlier ones. The seed can
// still hold a page at an earlier address, and a page withdrawn before the
// move has no replacement whose publication would retire it.
func retiredDirectories(output, collection string, live map[string]bool) ([]string, error) {
	var retired []string
	for _, address := range []string{versionPath(collection), documentationBranch + "/" + collection, collection} {
		root := filepath.Join(output, filepath.FromSlash(address))
		entries, err := os.ReadDir(root)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() && !live[entry.Name()] {
				retired = append(retired, filepath.Join(root, entry.Name()))
			}
		}
	}
	return retired, nil
}

// retireAssetCopies removes only identical copies of a file the producer
// just published. A different file at an old address may be unpublished work.
func retireAssetCopies(output, published string) error {
	name, moved := strings.CutPrefix("/"+published, documentationPrefix+"/")
	// refuse-by-default: guards copyReferencedImages -- a file outside the documentation never moved, so it has no old copy.
	if !moved {
		return nil
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // Each file operation owns its verdict.
	for _, old := range []string{name, documentationBranch + "/" + name} {
		previous, err := readArtifactPage(root, old)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		current, err := readArtifactPage(root, published)
		if err != nil {
			return err
		}
		if bytes.Equal(current, previous) {
			if err := root.Remove(filepath.FromSlash(old)); err != nil {
				return err
			}
		}
	}
	return nil
}
