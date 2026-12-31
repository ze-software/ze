// Design: docs/architecture/appliance/build-artifacts.md -- embedding the cached VPP bundle in a local build of ze.
//
// Command overlay tells the ./ze launcher whether this build of ze can carry
// VPP. The launcher runs it on Linux with
// `go run ./internal/le/build/vpp/overlay <overlay file>` from the root of the
// checkout, before le or ze exist.
//
// When the cache holds the bundle of this checkout for this host, it writes the
// overlay file and prints "vpp" on standard output. When not, it prints nothing
// there, says on standard error that this ze has no VPP and how to get it, and
// exits 0 all the same: a build without VPP is a good build. It exits 1 only
// when it cannot answer.
package main

import (
	"errors"
	"io"
	"os"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// embedAnswer is the line the launcher tests for.
const embedAnswer = "vpp\n"

func main() {
	if len(os.Args) != 2 {
		fail(errors.New("usage: overlay <overlay file>"))
	}
	root, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	entry, err := appliance.CachedVPPBundle(root, "", "")
	if err != nil {
		if _, err := io.WriteString(os.Stderr, noVPPMessage(root, err)); err != nil {
			fail(err)
		}
		return
	}
	if err := appliance.WriteVPPOverlay(os.Args[1], entry); err != nil {
		fail(err)
	}
	if _, err := io.WriteString(os.Stdout, embedAnswer); err != nil {
		fail(err)
	}
}

// noVPPMessage says that this ze has no VPP, why, and the two commands that
// change it. missing is the refusal of the bundle cache.
func noVPPMessage(root string, missing error) string {
	var text textbuf.Buffer
	text.Str("ze: this ze has no VPP, so it forwards packets with the Linux kernel only.\n")
	if arch := kernelbuilder.HostArch(); !kernelbuilder.ArchSupported(arch) {
		return text.Str("Ze has no VPP for ").Str(arch).Str(" hosts.\n").String()
	}

	command := appliance.VPPBundleBuildCommand("", "")
	if refusal, ok := errors.AsType[*opererr.Error](missing); ok {
		text.Str("Reason: ").Str(refusal.Problem()).Str(".\n")
		command = refusal.Fix()
	} else {
		text.Str("Reason: ").Err(missing).Byte('\n')
	}
	text.Str("To add VPP, go to ").Str(root)
	if _, err := appliance.PinnedVPPBundle(root, ""); err == nil {
		text.Str(" and download the ready-built one:\n./le setup install\n")
	} else {
		text.Str(" and compile it, which needs Docker and can take over an hour:\n").Str(command).Byte('\n')
	}
	return text.Str("Then build ze again:\nrm -f bin/ze && ./ze version\n").String()
}

// fail reports err and exits 1.
func fail(err error) {
	_, _ = io.WriteString(os.Stderr, "ze: "+err.Error()+"\n") //nolint:errcheck // nothing is left to report a failed write to
	os.Exit(1)
}
