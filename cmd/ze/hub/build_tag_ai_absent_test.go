// Design: docs/architecture/ai-assistant.md -- ze_ai absent (compile-out) validation
//
//go:build !ze_ai

package hub

// VALIDATES: a build with ze_core and ze_ssh and without ze_ai links the
// always-on internal/component/ai seam and zero charm.land/fantasy or
// internal/component/ai/runner symbols.
// PREVENTS: Fantasy or runner code leaking into default shipped ze builds
// through an always-on import or ungated registration.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildTag_AI_AbsentBinaryDropsFantasySymbols(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	bin := filepath.Join(t.TempDir(), "ze-core-ssh")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "ze_core ze_ssh", "-o", bin, "./cmd/ze")
	build.Dir = repoRoot
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ze_core ze_ssh failed: %v\n%s", err, out)
	}

	out, err := exec.CommandContext(t.Context(), "go", "tool", "nm", bin).CombinedOutput()
	if err != nil {
		t.Fatalf("go tool nm failed: %v\n%s", err, out)
	}

	const (
		seamSymbol      = "internal/component/ai."
		runnerSymbol    = "internal/component/ai/runner"
		fantasySymbol   = "charm.land/fantasy"
		anthropicSymbol = "github.com/anthropics/anthropic-sdk-go"
		awsSDKSymbol    = "github.com/aws/aws-sdk-go-v2"
		googleOAuthSym  = "golang.org/x/oauth2/google"
	)

	// The always-on seam must be linked, or the absence of runner and Fantasy
	// symbols says nothing about the compile-out gate.
	seamLinked := false
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.Contains(line, runnerSymbol) {
			t.Fatalf("ze_core ze_ssh binary retained runner symbol %q", line)
		}
		if strings.Contains(line, fantasySymbol) {
			t.Fatalf("ze_core ze_ssh binary retained fantasy symbol %q", line)
		}
		if strings.Contains(line, anthropicSymbol) {
			t.Fatalf("ze_core ze_ssh binary retained anthropic SDK symbol %q", line)
		}
		if strings.Contains(line, awsSDKSymbol) {
			t.Fatalf("ze_core ze_ssh binary retained AWS SDK symbol %q", line)
		}
		if strings.Contains(line, googleOAuthSym) {
			t.Fatalf("ze_core ze_ssh binary retained Google OAuth symbol %q", line)
		}
		if strings.Contains(line, seamSymbol) {
			seamLinked = true
		}
	}
	if !seamLinked {
		t.Fatal("ze_core ze_ssh binary links no internal/component/ai seam symbol, so the compile-out check read nothing")
	}
}
