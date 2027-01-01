// Design: docs/architecture/vpp-direct-start.md -- the limit of what VPP prints without systemd.
package vpp

import (
	"bytes"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// printedLines answers at least size bytes of numbered lines, so that a lost or repeated
// part shows.
func printedLines(size int) []byte {
	var text bytes.Buffer
	for number := 0; text.Len() < size; number++ {
		text.WriteString("vpp[197]: interface: line ")
		text.WriteString(strconv.Itoa(number))
		text.WriteByte('\n')
	}
	return text.Bytes()
}

func readOutput(t *testing.T, path string) []byte {
	t.Helper()
	text, err := os.ReadFile(path) //nolint:gosec // a file of the test
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// VALIDATES: the file that takes what VPP prints keeps its last part when it passes the
// limit, and is left alone up to the limit. VPP holds it open all the time, and its next
// line follows that part.
// PREVENTS: a full /run, an emptied file, and a file that begins with a hole because VPP
// writes on at its old place.
func TestVPPOutputIsCutWhileVPPWrites(t *testing.T) {
	m := newLifecycleTestManager(t, testRecoverySettings())
	output, err := m.openVPPOutput()
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close() //nolint:errcheck // The test reads the file by its path.
	printed := printedLines(vppOutputBytesMax)
	within, beyond := printed[:vppOutputBytesMax], []byte("one more line\n")

	if _, err := output.Write(within); err != nil {
		t.Fatal(err)
	}
	m.limitVPPOutput()
	if got := readOutput(t, output.Name()); !bytes.Equal(got, within) {
		t.Fatalf("a file of %d bytes, which is the limit, has %d bytes after the check", len(within), len(got))
	}

	if _, err := output.Write(beyond); err != nil {
		t.Fatal(err)
	}
	m.limitVPPOutput()
	whole := append(bytes.Clone(within), beyond...)
	want := whole[len(whole)-vppOutputBytesKept:]
	if got := readOutput(t, output.Name()); !bytes.Equal(got, want) {
		t.Fatalf("beyond the limit the file keeps %d bytes, want the last %d", len(got), len(want))
	}

	if _, err := output.WriteString("after the cut\n"); err != nil {
		t.Fatal(err)
	}
	want = append(bytes.Clone(want), "after the cut\n"...)
	if got := readOutput(t, output.Name()); !bytes.Equal(got, want) {
		t.Errorf("after the next line of VPP the file has %d bytes, want %d", len(got), len(want))
	}
}

// VALIDATES: Ze holds the output of a VPP that it adopted to the limit while that VPP
// answers. Once VPP ended, Ze leaves its last output as it is, however long it is.
// PREVENTS: a limit that only a VPP started by this ze has, and a crash without its last
// words.
func TestOutputOfAnAdoptedVPPIsLimited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newOldVPPRig(t)
		path := rig.files.path(vppOutputFile)
		printed := printedLines(2 * vppOutputBytesMax)
		if err := os.WriteFile(path, printed, 0o600); err != nil {
			t.Fatal(err)
		}
		used, err := rig.m.settleOldVPP(t.Context())
		if err != nil || !used {
			t.Fatalf("the running VPP gives %v and %v, want that it is used", used, err)
		}
		defer rig.m.connector.Close()
		time.Sleep(2 * connectionProbeInterval)
		synctest.Wait()
		if got := readOutput(t, path); !bytes.Equal(got, printed[len(printed)-vppOutputBytesKept:]) {
			t.Errorf("the output of the adopted VPP has %d bytes, want the last %d", len(got), vppOutputBytesKept)
		}

		rig.old.markDead()
		if err := os.WriteFile(path, printed, 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * connectionProbeInterval)
		synctest.Wait()
		if got := readOutput(t, path); !bytes.Equal(got, printed) {
			t.Errorf("the output of a VPP that ended has %d bytes, want all %d", len(got), len(printed))
		}
	})
}

// VALIDATES: a file that Ze cannot cut is one warning with its path, and not one each
// second. With no file, as with systemd, there is nothing to say.
// PREVENTS: a limit that fails in silence, and a log that it fills.
func TestOutputThatCannotBeCutIsReportedOnce(t *testing.T) {
	m := newLifecycleTestManager(t, testRecoverySettings())
	before := logger()
	t.Cleanup(func() { setVPPLogger(before) })
	var log bytes.Buffer
	setVPPLogger(slog.New(slog.NewTextHandler(&log, nil)))
	m.limitVPPOutput()
	if log.Len() != 0 {
		t.Errorf("without a file the log says %s", log.String())
	}
	path := vppStartFiles{dir: m.confDir}.path(vppOutputFile)
	if err := os.Mkdir(path, 0o700); err != nil { // Nobody can write to a folder, root included.
		t.Fatal(err)
	}
	m.limitVPPOutput()
	m.limitVPPOutput()
	if got := strings.Count(log.String(), "level=WARN"); got != 1 {
		t.Errorf("the log holds %d warnings, want one:\n%s", got, log.String())
	}
	if !strings.Contains(log.String(), path) {
		t.Errorf("the warning does not name %s:\n%s", path, log.String())
	}
}
