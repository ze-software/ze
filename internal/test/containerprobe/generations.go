// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: hostcheck.go -- the table that names the layers, volume-kept and image-delete modes
// Related: stored.go -- the writable layer folders of the image store (docs/architecture/container/image-store.md)
// Related: stages.go -- zeCLI, listingRow and the image listing these modes read

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The bounds of the waits of this file: an update or a rollback restarts the
// container, and the listing follows within them.
const (
	generationStep  = 250 * time.Millisecond
	generationSteps = 120
)

// The records the modes of this file leave in the test's work directory, for
// the next step: the writable layer of the first image and of the second.
const (
	firstLayerRecord  = "v1-layer"
	secondLayerRecord = "v2-layer"
)

// The persistent volume the volume-kept mode writes into, and what it writes.
const (
	keptVolume     = "data"
	keptVolumeFile = "vol-marker"
	keptVolumeText = "keep-me\n"
	storeVolumes   = "container/volumes"
)

// The listing's state of a container's previous image (storeseam_operations.go,
// ImageState.MarshalText): the probe links no ze package.
const listingPrevious = "previous"

// The command that deletes every image no container holds, and the prefix of
// the one that deletes one image by digest.
const (
	commandDeleteAll    = "delete container image all | json"
	commandDeleteDigest = "delete container image digest "
	digestAlgorithm     = "sha256:"
)

// layers judges the writable layers of container name under the image store
// data directory DATA across an image update and its rollback:
//
//   - mark: one layer; MARKER is written in it, and the layer recorded.
//   - updated: a second layer beside the recorded one, holding the report of
//     the restarted container, MARKER only in the first, the second image
//     current and the first previous, both used by name; the second recorded.
//   - rolled-back: the first layer started at least twice and keeps MARKER,
//     and the first image is current again, the second previous.
//   - cleared: no layer holds MARKER.
//
// updated and rolled-back wait for the restart; mark and cleared do not.
func layers(args []string) bool {
	action, data, name, marker := args[0], args[1], args[2], args[3]
	switch action {
	case "mark":
		return untilHolds(1, func() (string, error) { return markLayer(data, name, marker) })
	case "updated":
		return untilHolds(generationSteps, func() (string, error) { return layersUpdated(data, name, marker) })
	case "rolled-back":
		return untilHolds(generationSteps, func() (string, error) { return layersRolledBack(name, marker) })
	case "cleared":
		return untilHolds(1, func() (string, error) { return layersCleared(data, name, marker) })
	}
	fail("probe layers: no action " + strconv.Quote(action) + ": mark, updated, rolled-back or cleared")
	return false
}

// volumeKept judges the volume keptVolume of container name under DATA
// across an image update and its rollback:
//
//   - write: one layer, recorded; keptVolumeText is written in the volume.
//   - updated: a second layer beside the recorded one, holding the report of
//     the restarted container, and the volume holds keptVolumeText.
//   - rolled-back: the first layer started at least twice, and the volume
//     still holds keptVolumeText.
func volumeKept(args []string) bool {
	action, data, name := args[0], args[1], args[2]
	switch action {
	case "write":
		return untilHolds(1, func() (string, error) { return writeVolume(data, name) })
	case "updated":
		return untilHolds(generationSteps, func() (string, error) { return volumeUpdated(data, name) })
	case "rolled-back":
		return untilHolds(generationSteps, func() (string, error) { return volumeRolledBack(data, name) })
	}
	fail("probe volume-kept: no action " + strconv.Quote(action) + ": write, updated or rolled-back")
	return false
}

// untilHolds runs attempt up to attempts times, generationStep apart, until
// it holds, and prints what it answered, or why the last attempt failed.
func untilHolds(attempts int, attempt func() (string, error)) bool {
	var failure error
	for tried := range attempts {
		if tried > 0 {
			time.Sleep(generationStep)
		}
		held, err := attempt()
		if err == nil {
			fmt.Println("probe: " + held)
			return true
		}
		failure = err
	}
	fmt.Println("probe: FAIL " + failure.Error())
	return false
}

// layerDirs answers the writable layer folders of container name under data,
// sorted; none when the container has no layer folder yet.
func layerDirs(data, name string) ([]string, error) {
	root := filepath.Join(data, storeLayersFolder, name)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), layerDigestPrefix) {
			dirs = append(dirs, filepath.Join(root, entry.Name()))
		}
	}
	slices.Sort(dirs)
	return dirs, nil
}

// layerDigest answers the image digest a layer folder is named by.
func layerDigest(dir string) string {
	return digestAlgorithm + strings.TrimPrefix(filepath.Base(dir), layerDigestPrefix)
}

// onlyLayer answers the one writable layer of container name, before an
// update, and records it in firstLayerRecord.
func onlyLayer(data, name string) (string, error) {
	dirs, err := layerDirs(data, name)
	if err != nil {
		return "", err
	}
	if len(dirs) != 1 {
		return "", errors.New("expected 1 layer before the update, got [" + strings.Join(dirs, " ") + "]")
	}
	if err := os.WriteFile(firstLayerRecord, []byte(dirs[0]), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe records the first layer for a later step
		return "", err
	}
	return dirs[0], nil
}

// secondLayer answers the layer beside first after an update: there are two,
// and the new one holds the report of the restarted container.
func secondLayer(data, name, first string) (string, error) {
	dirs, err := layerDirs(data, name)
	if err != nil {
		return "", err
	}
	if len(dirs) != 2 {
		return "", errors.New("expected 2 layers after the update, got [" + strings.Join(dirs, " ") + "]")
	}
	fresh := slices.DeleteFunc(slices.Clone(dirs), func(dir string) bool { return dir == first })
	if len(fresh) != 1 {
		return "", errors.New("expected 1 new layer beside " + first + ", got [" + strings.Join(dirs, " ") + "]")
	}
	report := filepath.Join(fresh[0], "upper", strings.TrimPrefix(reportPath, "/"))
	if !isRegularFile(report) {
		return "", errors.New("the report of the updated container is missing at " + report)
	}
	return fresh[0], nil
}

// startedTwice requires the layer dir to record at least two starts.
func startedTwice(dir string) error {
	path := filepath.Join(dir, "upper", strings.TrimPrefix(startsPath, "/"))
	lines, err := readLines(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(lines) < 2 {
		return errors.New("expected at least 2 starts in " + path + ", got " + strconv.Itoa(len(lines)))
	}
	return nil
}

// markLayer writes the marker of a first generation into the one layer.
func markLayer(data, name, marker string) (string, error) {
	first, err := onlyLayer(data, name)
	if err != nil {
		return "", err
	}
	path := filepath.Join(first, "upper", marker)
	if err := os.WriteFile(path, []byte("gen1\n"), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe writes a marker into the test's writable layer
		return "", err
	}
	return "marked " + path, nil
}

// layersUpdated judges the layers and the listing after an update.
func layersUpdated(data, name, marker string) (string, error) {
	first, err := readRecord(firstLayerRecord)
	if err != nil {
		return "", err
	}
	second, err := secondLayer(data, name, first)
	if err != nil {
		return "", err
	}
	if !isRegularFile(filepath.Join(first, "upper", marker)) {
		return "", errors.New(marker + " is missing from the previous layer " + first)
	}
	if _, err := os.Lstat(filepath.Join(second, "upper", marker)); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New(marker + " leaked into the new layer " + second)
	}
	if err := generationsListed(name, layerDigest(second), layerDigest(first)); err != nil {
		return "", err
	}
	if err := os.WriteFile(secondLayerRecord, []byte(second), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe records the second layer for a later step
		return "", err
	}
	return "updated " + layerDigest(first) + " -> " + layerDigest(second), nil
}

// layersRolledBack judges the layers and the listing after a rollback.
func layersRolledBack(name, marker string) (string, error) {
	first, err := readRecord(firstLayerRecord)
	if err != nil {
		return "", err
	}
	second, err := readRecord(secondLayerRecord)
	if err != nil {
		return "", err
	}
	if err := startedTwice(first); err != nil {
		return "", err
	}
	if !isRegularFile(filepath.Join(first, "upper", marker)) {
		return "", errors.New(marker + " was lost from the active layer " + first + " after the rollback")
	}
	if err := generationsListed(name, layerDigest(first), layerDigest(second)); err != nil {
		return "", err
	}
	return "rolled back " + layerDigest(second) + " -> " + layerDigest(first), nil
}

// layersCleared requires that no layer of container name holds marker.
func layersCleared(data, name, marker string) (string, error) {
	dirs, err := layerDirs(data, name)
	if err != nil {
		return "", err
	}
	for _, dir := range dirs {
		if _, err := os.Lstat(filepath.Join(dir, "upper", marker)); !errors.Is(err, os.ErrNotExist) {
			return "", errors.New(marker + " survived the clear in " + dir)
		}
	}
	return "no writable layer of " + name + " holds " + marker, nil
}

// volumeFile is the file the volume-kept mode writes in the volume.
func volumeFile(data, name string) string {
	return filepath.Join(data, storeVolumes, name, keptVolume, keptVolumeFile)
}

// volumeHolds requires the volume file to hold keptVolumeText exactly.
func volumeHolds(data, name string) error {
	path := volumeFile(data, name)
	content, err := os.ReadFile(path) //nolint:gosec // cliio:allow containerprobe reads the volume file it wrote
	if err != nil {
		return errors.New("the volume marker is missing at " + path + ": " + err.Error())
	}
	if string(content) != keptVolumeText {
		return errors.New("the volume marker holds " + strconv.Quote(string(content)) + ", want " + strconv.Quote(keptVolumeText))
	}
	return nil
}

// writeVolume records the one layer and writes the volume file.
func writeVolume(data, name string) (string, error) {
	if _, err := onlyLayer(data, name); err != nil {
		return "", err
	}
	path := volumeFile(data, name)
	if err := os.WriteFile(path, []byte(keptVolumeText), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe writes a marker into the test's volume
		return "", err
	}
	return "wrote " + path, nil
}

// volumeUpdated judges the layers and the volume after an update.
func volumeUpdated(data, name string) (string, error) {
	first, err := readRecord(firstLayerRecord)
	if err != nil {
		return "", err
	}
	if _, err := secondLayer(data, name, first); err != nil {
		return "", err
	}
	if err := volumeHolds(data, name); err != nil {
		return "", err
	}
	return "volume survived update", nil
}

// volumeRolledBack judges the first layer and the volume after a rollback.
func volumeRolledBack(data, name string) (string, error) {
	first, err := readRecord(firstLayerRecord)
	if err != nil {
		return "", err
	}
	if err := startedTwice(first); err != nil {
		return "", err
	}
	if err := volumeHolds(data, name); err != nil {
		return "", err
	}
	return "volume survived rollback", nil
}

// readRecord answers the content of a record an earlier step left.
func readRecord(path string) (string, error) {
	content, err := os.ReadFile(path) //nolint:gosec // cliio:allow containerprobe reads the record an earlier step wrote
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(content)), nil
}

// isRegularFile says whether path names a regular file.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// imageRows answers the rows of the image listing.
func imageRows() ([]listingRow, error) {
	answer, err := zeCLI(commandImageList)
	if err != nil {
		return nil, err
	}
	return decodeImageRows(answer)
}

// decodeImageRows reads the image listing: a list of rows, or an object
// holding them under images, none when it holds no such key.
func decodeImageRows(answer []byte) ([]listingRow, error) {
	var rows []listingRow
	if err := json.Unmarshal(answer, &rows); err == nil {
		return rows, nil
	}
	var wrapped struct {
		Images []listingRow `json:"images"`
	}
	if err := json.Unmarshal(answer, &wrapped); err != nil {
		return nil, errors.New("the image listing is neither a list nor an object of images: " + oneLine(answer))
	}
	return wrapped.Images, nil
}

// generationsListed requires the listing to show current as the present
// image and previous as the previous one, both used by container name.
func generationsListed(name, current, previous string) error {
	rows, err := imageRows()
	if err != nil {
		return err
	}
	return judgeGenerations(rows, name, current, previous)
}

// judgeGenerations is generationsListed over the rows of one listing. The last
// row of a digest is the one judged.
func judgeGenerations(rows []listingRow, name, current, previous string) error {
	byDigest := make(map[string]listingRow, len(rows))
	for _, row := range rows {
		byDigest[row.Digest] = row
	}
	if err := generationRow(byDigest[current], current, listingPresent, name); err != nil {
		return err
	}
	return generationRow(byDigest[previous], previous, listingPrevious, name)
}

// generationRow requires row, the listing's row of digest, to be in state
// and used by container name.
func generationRow(row listingRow, digest, state, name string) error {
	seen := "the row of " + digest + " holds state " + strconv.Quote(row.State) + ", used by [" + strings.Join(row.UsedBy, " ") + "]"
	if row.State != state {
		return errors.New(seen + ", want state " + state)
	}
	if !slices.Contains(row.UsedBy, name) {
		return errors.New(seen + ", want used by " + name)
	}
	return nil
}

// imageDigests are the three images of the image-delete mode.
type imageDigests struct {
	unused, current, previous string
}

// findImageDigests answers the one present image of unused, and the present
// and previous images of used, from the rows of one listing.
func findImageDigests(rows []listingRow, unused, used string) (imageDigests, error) {
	var unusedRows, currentRows, previousRows []string
	for _, row := range rows {
		switch {
		case row.Reference == unused && row.State == listingPresent:
			unusedRows = append(unusedRows, row.Digest)
		case row.Reference == used && row.State == listingPresent:
			currentRows = append(currentRows, row.Digest)
		case row.Reference == used && row.State == listingPrevious:
			previousRows = append(previousRows, row.Digest)
		}
	}
	seen := "unused [" + strings.Join(unusedRows, " ") + "] current [" + strings.Join(currentRows, " ") + "] previous [" + strings.Join(previousRows, " ") + "]"
	one := len(unusedRows) == 1 && len(currentRows) == 1 && len(previousRows) == 1
	if !one {
		return imageDigests{}, errors.New("expected one unused, current and previous row, got " + seen)
	}
	if currentRows[0] == previousRows[0] {
		return imageDigests{}, errors.New("the current and previous digest are equal: " + currentRows[0])
	}
	return imageDigests{unused: unusedRows[0], current: currentRows[0], previous: previousRows[0]}, nil
}

// deleteAllAnswer is the part of the answer of commandDeleteAll the
// image-delete mode reads.
type deleteAllAnswer struct {
	Deleted []struct {
		Digest string `json:"digest"`
	} `json:"deleted"`
	Kept []struct {
		Digest string `json:"digest"`
		Reason string `json:"reason"`
	} `json:"kept"`
}

// judgeDeleteAll requires the answer to delete the unused image and only it,
// and to keep the current and previous images, each with a reason naming
// container name and its generation.
func judgeDeleteAll(answer deleteAllAnswer, name string, digests imageDigests) error {
	deleted := make(map[string]bool, len(answer.Deleted))
	for _, row := range answer.Deleted {
		deleted[row.Digest] = true
	}
	kept := make(map[string]string, len(answer.Kept))
	for _, row := range answer.Kept {
		kept[row.Digest] = row.Reason
	}
	if !deleted[digests.unused] {
		return errors.New("the unused image " + digests.unused + " is not deleted")
	}
	if deleted[digests.current] {
		return errors.New("the current image " + digests.current + " is deleted")
	}
	if deleted[digests.previous] {
		return errors.New("the previous image " + digests.previous + " is deleted")
	}
	for _, held := range []struct{ digest, generation string }{{digests.current, "current"}, {digests.previous, "previous"}} {
		reason, found := kept[held.digest]
		if !found {
			return errors.New("the " + held.generation + " image " + held.digest + " is not kept")
		}
		if !strings.Contains(reason, name) {
			return errors.New("the " + held.generation + " image is kept for " + strconv.Quote(reason) + ", which does not name " + name)
		}
		if !strings.Contains(reason, held.generation) {
			return errors.New("the " + held.generation + " image is kept for " + strconv.Quote(reason) + ", which does not name its generation")
		}
	}
	return nil
}

// imageDelete judges the deletion of images a container holds:
//
//   - ready: waits until the listing holds one present image of UNUSED, and
//     a present and a previous image of USED.
//   - check: deleting the present or the previous image of USED by digest is
//     refused naming NAME and the generation; deleting every image deletes
//     the unused one and keeps the other two, naming why; the listing then
//     holds the two and not the unused one.
func imageDelete(args []string) bool {
	action, unused, used, name := args[0], args[1], args[2], args[3]
	switch action {
	case "ready":
		return untilHolds(generationSteps, func() (string, error) {
			digests, err := listedImageDigests(unused, used)
			if err != nil {
				return "", err
			}
			return "ready: unused=" + digests.unused + " current=" + digests.current + " previous=" + digests.previous, nil
		})
	case "check":
		return untilHolds(1, func() (string, error) { return checkImageDelete(unused, used, name) })
	}
	fail("probe image-delete: no action " + strconv.Quote(action) + ": ready or check")
	return false
}

// listedImageDigests reads the listing once and finds the three images.
func listedImageDigests(unused, used string) (imageDigests, error) {
	rows, err := imageRows()
	if err != nil {
		return imageDigests{}, err
	}
	return findImageDigests(rows, unused, used)
}

// checkImageDelete is the check action of imageDelete.
func checkImageDelete(unused, used, name string) (string, error) {
	digests, err := listedImageDigests(unused, used)
	if err != nil {
		return "", err
	}
	for _, digest := range []string{digests.unused, digests.current, digests.previous} {
		if !strings.HasPrefix(digest, digestAlgorithm) {
			return "", errors.New("the digest " + strconv.Quote(digest) + " is not a " + digestAlgorithm + " digest")
		}
	}
	if err := deleteRefused(digests.current, "current", name); err != nil {
		return "", err
	}
	if err := deleteRefused(digests.previous, "previous", name); err != nil {
		return "", err
	}
	answer, err := zeCLI(commandDeleteAll)
	if err != nil {
		return "", err
	}
	var all deleteAllAnswer
	if err := json.Unmarshal(answer, &all); err != nil {
		return "", errors.New("the answer of " + commandDeleteAll + " is not read: " + err.Error() + ": " + oneLine(answer))
	}
	if err := judgeDeleteAll(all, name, digests); err != nil {
		return "", err
	}
	rows, err := imageRows()
	if err != nil {
		return "", err
	}
	listed := make(map[string]bool, len(rows))
	for _, row := range rows {
		listed[row.Digest] = true
	}
	if listed[digests.unused] {
		return "", errors.New("the deleted image " + digests.unused + " is still listed")
	}
	if !listed[digests.current] {
		return "", errors.New("the kept current image " + digests.current + " is missing from the listing")
	}
	if !listed[digests.previous] {
		return "", errors.New("the kept previous image " + digests.previous + " is missing from the listing")
	}
	return "deleted " + digests.unused + " and kept " + digests.current + " (current) and " + digests.previous + " (previous)", nil
}

// deleteRefused requires deleting digest to exit 1 with an error naming
// container name and the generation.
func deleteRefused(digest, generation, name string) error {
	code, stderr, err := zeCLIStatus(commandDeleteDigest + digest)
	if err != nil {
		return err
	}
	if code != 1 {
		return errors.New("deleting the " + generation + " image " + digest + " exited " + strconv.Itoa(code) + ", want 1; stderr " + oneLine(stderr))
	}
	if !bytes.Contains(stderr, []byte(name)) {
		return errors.New("deleting the " + generation + " image " + digest + " was refused without naming " + name + ": " + oneLine(stderr))
	}
	if !bytes.Contains(stderr, []byte(generation)) {
		return errors.New("deleting the " + generation + " image " + digest + " was refused without naming " + generation + ": " + oneLine(stderr))
	}
	return nil
}

// zeCLIStatus runs `ze cli -c command`, bounded by cliTimeout, and answers
// its exit status and its standard error, whatever the status. An error is a
// run that could not start or did not exit.
func zeCLIStatus(command string) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cliTimeout)
	defer cancel()
	run := exec.CommandContext(ctx, "ze", "cli", "-c", command) // #nosec G204 G702 -- the program is ze, found on the PATH the functional runner gives the step, and command is this file's constant and a listed digest.
	var stderr bytes.Buffer
	run.Stderr = &stderr
	err := run.Run()
	if exited, isExit := errors.AsType[*exec.ExitError](err); isExit {
		return exited.ExitCode(), stderr.Bytes(), nil
	}
	if err != nil {
		return 0, nil, err
	}
	return 0, stderr.Bytes(), nil
}
