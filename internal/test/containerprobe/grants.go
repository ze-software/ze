// Design: docs/architecture/container/runtime.md -- Phase 6 probe modes for defaults, mounts, grants and image user
// Related: main.go -- dispatches these probe modes
// Related: ../../plugins/container/storeseam_zetest.go -- selects probe modes by container name prefix

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// observeDefaults reads default confinement details from inside the container:
// NoNewPrivs, masked paths, read-only path write refusal, and /dev entries.
func observeDefaults() (string, error) {
	var b strings.Builder

	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(status), "\n") {
		if key, val, ok := strings.Cut(line, ":"); ok && key == "NoNewPrivs" {
			b.WriteString("no-new-privs=")
			b.WriteString(strings.TrimSpace(val))
			b.WriteByte('\n')
		}
	}

	// Masked file must read empty; masked directory must hold no entries.
	kcore, err := os.ReadFile("/proc/kcore")
	if err != nil {
		b.WriteString("masked-kcore-err=")
		b.WriteString(err.Error())
		b.WriteByte('\n')
	} else {
		b.WriteString("masked-kcore-len=")
		b.WriteString(strconv.Itoa(len(kcore)))
		b.WriteByte('\n')
	}
	fwEntries, err := os.ReadDir("/sys/firmware")
	if err != nil {
		b.WriteString("masked-firmware-err=")
		b.WriteString(err.Error())
		b.WriteByte('\n')
	} else {
		b.WriteString("masked-firmware-count=")
		b.WriteString(strconv.Itoa(len(fwEntries)))
		b.WriteByte('\n')
	}

	// Attempt harmless open for write on read-only path /proc/sysrq-trigger.
	roFile, roErr := os.OpenFile("/proc/sysrq-trigger", os.O_WRONLY, 0)
	if roErr == nil {
		roFile.Close() //nolint:errcheck // best-effort close after unexpected success
		b.WriteString("ro-sysrq=writable\n")
	} else {
		b.WriteString("ro-sysrq=refused\n")
	}

	// Collect character/block device node names under /dev.
	devEntries, err := os.ReadDir("/dev")
	if err != nil {
		return "", err
	}
	var devNodes []string
	for _, entry := range devEntries {
		info, statErr := os.Lstat("/dev/" + entry.Name())
		if statErr != nil {
			continue
		}
		if info.Mode()&os.ModeDevice != 0 {
			devNodes = append(devNodes, entry.Name())
		}
	}
	slices.Sort(devNodes)
	b.WriteString("dev-nodes=")
	b.WriteString(strings.Join(devNodes, ","))
	b.WriteByte('\n')

	// Record UID and GID for AC-21.
	b.WriteString("uid=")
	b.WriteString(strconv.Itoa(os.Getuid()))
	b.WriteByte('\n')
	b.WriteString("gid=")
	b.WriteString(strconv.Itoa(os.Getgid()))
	b.WriteByte('\n')

	// Record configured grant test device and sysctl if present.
	if _, err := os.Stat("/dev/grant-dev"); err == nil {
		f, openErr := os.Open("/dev/grant-dev")
		if openErr == nil {
			f.Close() //nolint:errcheck // read-only probe open
			b.WriteString("grant-dev=opened\n")
		} else {
			b.WriteString("grant-dev=denied\n")
		}
	} else {
		b.WriteString("grant-dev=absent\n")
	}
	if data, err := os.ReadFile("/proc/sys/kernel/shmmax"); err == nil {
		b.WriteString("sysctl-shmmax=")
		b.WriteString(strings.TrimSpace(string(data)))
		b.WriteByte('\n')
	}

	return b.String(), nil
}

// runVolumes writes marker files to /, /declared-vol, and /scratch (tmpfs),
// then falls through to standard run mode so a restart can inspect persistence.
func runVolumes() error {
	if err := os.WriteFile("/root-marker", []byte("persisted\n"), 0o644); err != nil { //nolint:gosec // test marker in container root
		return err
	}
	if err := os.MkdirAll("/declared-vol", 0o750); err != nil {
		return err
	}
	if err := os.WriteFile("/declared-vol/marker", []byte("persisted\n"), 0o644); err != nil { //nolint:gosec // test marker in declared volume
		return err
	}
	// Check whether /scratch already held a marker before overwriting it.
	scratchExisted := "no"
	if _, err := os.Stat("/scratch/marker"); err == nil {
		scratchExisted = "yes"
	}
	if err := os.MkdirAll("/scratch", 0o750); err != nil {
		return err
	}
	if err := os.WriteFile("/scratch/marker", []byte("ephemeral\n"), 0o644); err != nil { //nolint:gosec // test marker in tmpfs
		return err
	}
	if err := os.WriteFile("/scratch-existed", []byte(scratchExisted+"\n"), 0o644); err != nil { //nolint:gosec // test observation file
		return err
	}
	return run(entrypoint{})
}

// defaults judges AC-8 facts from container name's report in store.
func defaults(store, name, wantHost string) bool {
	facts, err := awaitReport(filepath.Join(store, "layer", name, "upper", "report"))
	// refuse-by-default: guards main -- prints probe: FAIL and returns false so main exits 1
	if err != nil {
		fmt.Println("probe: FAIL " + err.Error())
		return false
	}
	passed := judge("no-new-privileges is set", facts["no-new-privs"] == "1", facts["no-new-privs"])
	passed = judge("/proc/kcore reads empty", facts["masked-kcore-len"] == "0", facts["masked-kcore-len"]) && passed
	passed = judge("/sys/firmware reads empty", facts["masked-firmware-count"] == "0", facts["masked-firmware-count"]) && passed
	passed = judge("/proc/sysrq-trigger refuses writes", facts["ro-sysrq"] == "refused", facts["ro-sysrq"]) && passed
	passed = judge("/dev holds exactly the default devices", facts["dev-nodes"] == "full,null,random,tty,urandom,zero", facts["dev-nodes"]) && passed
	passed = judge("hostname matches expected", facts["hostname"] == wantHost, facts["hostname"]) && passed
	return passed
}

// grants judges AC-6 facts for a granted container (wantGranted=true) or a
// baseline container without grants (wantGranted=false).
func grants(store, name, wantShmmax string, wantGranted bool) bool {
	facts, err := awaitReport(filepath.Join(store, "layer", name, "upper", "report"))
	// refuse-by-default: guards main -- prints probe: FAIL and returns false so main exits 1
	if err != nil {
		fmt.Println("probe: FAIL " + err.Error())
		return false
	}
	procCount := len(strings.Split(facts["processes"], ","))
	var passed bool
	if wantGranted {
		passed = judge("host pid namespace shows multiple processes", procCount > 1, facts["processes"])
		passed = judge("granted device opens", facts["grant-dev"] == "opened", facts["grant-dev"]) && passed
		passed = judge("configured sysctl is visible", facts["sysctl-shmmax"] == wantShmmax, facts["sysctl-shmmax"]) && passed
	} else {
		passed = judge("private pid namespace shows only pid 1", facts["processes"] == "1", facts["processes"])
		passed = judge("ungranted device is absent", facts["grant-dev"] == "absent", facts["grant-dev"]) && passed
		passed = judge("default sysctl differs from granted value", facts["sysctl-shmmax"] != wantShmmax, facts["sysctl-shmmax"]) && passed
	}
	return passed
}

// volumesOK verifies AC-9 persistence: root-marker and declared-vol/marker
// are in the writable layer while scratch (tmpfs) was empty at start.
func volumesOK(store, name string) bool {
	upper := testStoreUpper(store, name)
	// refuse-by-default: guards main -- prints probe: FAIL and returns false so main exits 1
	if _, err := awaitReport(filepath.Join(upper, "report")); err != nil {
		fmt.Println("probe: FAIL " + err.Error())
		return false
	}
	_, rootErr := os.Stat(filepath.Join(upper, "root-marker"))
	_, declErr := os.Stat(filepath.Join(upper, "declared-vol", "marker"))
	scratchBytes, scratchErr := os.ReadFile(filepath.Join(upper, "scratch-existed")) //nolint:gosec // test fixture observation path under test store
	scratchWasEmpty := scratchErr == nil && strings.TrimSpace(string(scratchBytes)) == "no"

	passed := judge("root write landed in writable layer", rootErr == nil, fmt.Sprint(rootErr))
	passed = judge("undeclared volume write landed in writable layer", declErr == nil, fmt.Sprint(declErr)) && passed
	passed = judge("tmpfs started empty", scratchWasEmpty, strings.TrimSpace(string(scratchBytes))) && passed
	return passed
}

// imageUserOK checks AC-21 resolved UID and GID in the container report.
func imageUserOK(store, name, wantUID, wantGID string) bool {
	facts, err := awaitReport(filepath.Join(store, "layer", name, "upper", "report"))
	// refuse-by-default: guards main -- prints probe: FAIL and returns false so main exits 1
	if err != nil {
		fmt.Println("probe: FAIL " + err.Error())
		return false
	}
	passed := judge("resolved uid matches passwd", facts["uid"] == wantUID, facts["uid"])
	passed = judge("resolved gid matches passwd", facts["gid"] == wantGID, facts["gid"]) && passed
	return passed
}
