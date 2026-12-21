// Design: docs/architecture/appliance/on-device-installer.md -- interactive TTY prompt seam for ze.reformat=ask

//go:build linux

package disk

import (
	"bufio"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func sysPromptReformat(prompt string) (accepted, interactive bool) {
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
		return false, false
	}
	_, _ = os.Stdout.WriteString(prompt + " ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		if line == "" {
			return false, true
		}
	}
	return parsePromptAnswer(line), true
}

func parsePromptAnswer(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}
