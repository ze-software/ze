package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// launcherGo stands in for the go command of the launcher: it answers the
// overlay program as the case asks, and records the command line of the build.
const launcherGo = `#!/bin/sh
if [ "$1" = run ]; then
	case $2 in
	*/vpp/overlay)
		echo asked >> "$RECORD.asked"
		case $VPP_ANSWER in
		vpp) echo '{}' > "$3"; echo vpp ;;
		none) echo 'no VPP, says the program' >&2 ;;
		fail) echo 'broken' >&2; exit 1 ;;
		esac ;;
	*/stdpatch/goroot)
		mkdir -p "$PWD/goroot/bin"
		cp "$0" "$PWD/goroot/bin/go"
		echo "$PWD/goroot" ;;
	esac
	exit 0
fi
if [ "$1" = build ]; then
	echo "$PWD" > "$RECORD.cwd"
	printf '%s\n' "$@" > "$RECORD"
	while [ "$1" != -o ]; do shift; done
	printf '#!/bin/sh\necho started\n' > "$2"
	chmod +x "$2"
fi
`

// launchTwice runs the real ./ze with the real launcher-lib in a fixture
// checkout, twice: the first start builds, the second finds the binary.
func launchTwice(t *testing.T, system, answer string) (root, record, stdout, stderr string) {
	t.Helper()
	root = t.TempDir()
	write := func(path, content string, mode os.FileMode) {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	checkout := filepath.Join("..", "..", "..", "..", "..")
	for _, name := range []string{"ze", "launcher-lib", "feature-tags"} {
		body, err := os.ReadFile(filepath.Join(checkout, name))
		if err != nil {
			t.Fatal(err)
		}
		write(name, string(body), 0o755)
	}
	write("go.mod", "module fixture\n\ngo 1.27.5\n", 0o600)
	write("feature-gates.txt", "ze_alpha internal/alpha\n", 0o600)
	write("fakebin/go", launcherGo, 0o755)
	write("fakebin/uname", "#!/bin/sh\necho "+system+"\n", 0o755)
	record = filepath.Join(root, "record")
	var out, errOut strings.Builder
	for range 2 {
		cmd := exec.CommandContext(t.Context(), filepath.Join(root, "ze"), "version")
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(),
			"PATH="+filepath.Join(root, "fakebin")+string(os.PathListSeparator)+os.Getenv("PATH"),
			"XDG_CACHE_HOME="+filepath.Join(root, "xdg"), "RECORD="+record, "VPP_ANSWER="+answer)
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("./ze: %v\n%s", err, errOut.String())
		}
	}
	return root, record, out.String(), errOut.String()
}

// VALIDATES: on Linux ./ze embeds the cached VPP through the overlay and its
// tag. Without VPP the build line is the plain one, the build succeeds, and
// standard error says that this ze has no VPP. Another system is told once that
// VPP runs on Linux, with no command. Only the build says any of it.
// PREVENTS: a ze without VPP that says nothing, a missing VPP that stops the
// build, and a message on each start or on standard output.
func TestLauncherEmbedsTheCachedVPP(t *testing.T) {
	const tags = "ze_core,ze_distro,ze_alpha"
	for _, tc := range []struct {
		name, system, answer string
		embeds, asks         bool
		says                 string
	}{
		{name: "Linux with VPP", system: "Linux", answer: "vpp", embeds: true, asks: true},
		{name: "Linux without VPP", system: "Linux", answer: "none", asks: true, says: "no VPP, says the program\n"},
		{name: "Linux, check fails", system: "Linux", answer: "fail", asks: true, says: "this ze has no VPP"},
		{name: "macOS", system: "Darwin", says: "ze: VPP runs on Linux only, so this ze has no VPP.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, record, stdout, stderr := launchTwice(t, tc.system, tc.answer)
			body, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"build", "-tags", tags}
			if tc.embeds {
				want = []string{"build", "-overlay", filepath.Join(root, "bin", "ze-vpp-overlay.json"), "-tags", tags + "," + appliance.VPPRuntimeBuildTag}
			}
			want = append(want, "-o", filepath.Join(root, "bin", "ze"), "./cmd/ze")
			if got := strings.TrimSpace(string(body)); got != strings.Join(want, "\n") {
				t.Errorf("the build ran go with\n%s\nwant\n%s", got, strings.Join(want, "\n"))
			}
			if got := strings.Count(stderr, "VPP"); tc.says == "" && got != 0 {
				t.Errorf("a build with VPP talks about it:\n%s", stderr)
			}
			if tc.says != "" && strings.Count(stderr, tc.says) != 1 {
				t.Errorf("two starts said %q other than once:\n%s", tc.says, stderr)
			}
			if tc.system == "Darwin" && strings.Contains(stderr, "./le") {
				t.Errorf("macOS is given a command:\n%s", stderr)
			}
			if stdout != "started\nstarted\n" {
				t.Errorf("standard output holds more than ze's own: %q", stdout)
			}
			_, err = os.Stat(record + ".asked")
			if asked := err == nil; asked != tc.asks {
				t.Errorf("the overlay program ran = %v, want %v", asked, tc.asks)
			}
		})
	}
}

// VALIDATES: the message says what this ze cannot do, why, the command that
// gets VPP and the command that builds again, each on a line of its own.
func TestNoVPPMessageNamesBothCommands(t *testing.T) {
	cold := opererr.New("the VPP bundle for amd64 (default) is not in the cache", "no built bundle", "./le build vpp bundle arch amd64")
	for _, tc := range []struct {
		name    string
		missing error
		command string
	}{
		{"cold cache", cold, "./le build vpp bundle arch amd64"},
		{"unreadable input", errors.New("open Dockerfile: permission denied"), "./le build vpp bundle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := noVPPMessage("/src/ze", tc.missing)
			for _, want := range []string{
				"ze: this ze has no VPP, so it forwards packets with the Linux kernel only.\n",
				"over an hour", "/src/ze", "\n" + tc.command + "\n", "\nrm -f bin/ze && ./ze version\n",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("the message lacks %q:\n%s", want, text)
				}
			}
			if strings.Contains(text, "./le setup install") {
				t.Errorf("no pin exists, and the message offers a download:\n%s", text)
			}
		})
	}
}

// VALIDATES: go:embed reads the two files through the overlay
// WriteVPPOverlay writes, with the toolchain that builds ze, and the checkout
// gains no file.
// PREVENTS: a toolchain whose embed ignores -overlay going unnoticed.
func TestGoEmbedReadsTheOverlay(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	pkg := filepath.Join(root, "internal", "component", "vpp")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	entry := appliance.VPPBundleEntry{
		ManifestPath: filepath.Join(cache, appliance.VPPBundleManifestName),
		ArchivePath:  filepath.Join(cache, appliance.VPPBundleArchiveName),
	}
	for path, content := range map[string]string{
		filepath.Join(root, "go.mod"): "module fixture\n\ngo 1.27\n",
		filepath.Join(pkg, "main.go"): "package main\n\nimport _ \"embed\"\n\n//go:embed embedded/manifest.json\nvar m string\n\n" +
			"//go:embed embedded/vpp-bundle.tar.zst\nvar a string\n\nfunc main() { print(m, \" \", a) }\n",
		entry.ManifestPath: "manifest-bytes",
		entry.ArchivePath:  "archive-bytes",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	overlay := filepath.Join(cache, "overlay.json")
	if err := appliance.WriteVPPOverlay(overlay, entry); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(cache, "program")
	build := exec.CommandContext(t.Context(), "go", "build", "-overlay", overlay, "-o", program, "./internal/component/vpp")
	build.Dir = root
	build.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), program).CombinedOutput()
	if err != nil {
		t.Fatalf("the program: %v\n%s", err, out)
	}
	if string(out) != "manifest-bytes archive-bytes" {
		t.Errorf("the program embeds %q", out)
	}
	if _, err := os.Stat(filepath.Join(pkg, "embedded")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the build left files in the checkout: %v", err)
	}
}
