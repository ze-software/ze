// Design: docs/guide/ze-install.md -- the automatic bootstrap a package runs
// Related: register_init_automatic.go -- the registration of these steps

package fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	initDatabase = "database"
	initLock     = "database.lock"
	initCrash    = "crash"
	initHostKey  = "ssh_host_ed25519_key"

	// initFix opens the line that tells the operator what to run, and
	// initFixMode the one for a directory others can read.
	initFix     = "fix: "
	initFixMode = "fix: chmod 0700 "
)

// requireMode compares the type and every mode bit of a node, and does not
// follow a link: a link to a private directory is not one.
func requireMode(path string, want fs.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode() != want {
		return fmt.Errorf("%s mode=%s want %s", path, info.Mode(), want)
	}
	return nil
}

// initAutomaticBootstrap implements
// `le test fixture install/init-automatic-bootstrap <directory>`. It judges a
// directory a first run made: private nodes, a loopback-only configuration, and
// nothing else.
func initAutomaticBootstrap(_ context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: install/init-automatic-bootstrap <directory>")
	}
	directory := args[0]
	if err := errors.Join(
		requireMode(directory, modePrivateDirectory),
		requireMode(filepath.Join(directory, initDatabase), modePrivateDirectory),
		requireMode(filepath.Join(directory, initLock), 0o600),
	); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		switch entry.Name() {
		case initDatabase, initLock:
		case initCrash:
			if err := requireMode(filepath.Join(directory, initCrash), modePrivateDirectory); err != nil {
				return err
			}
		default: // the run may write any name, and each other one is a leftover
			return fmt.Errorf("unexpected entry in %s: %s", directory, entry.Name())
		}
	}
	if err := checkBootstrapConfigs(filepath.Join(directory, initDatabase, "file", "active")); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("VERIFY_BOOTSTRAP_OK\n").StdOut()
}

// checkBootstrapConfigs judges every configuration under root, and requires one.
func checkBootstrapConfigs(root string) error {
	configs := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if filepath.Ext(path) != ".conf" {
			return nil
		}
		configs++
		content, err := os.ReadFile(path) //nolint:gosec // a file of the store this test made
		if err != nil {
			return err
		}
		if err := judgeBootstrapConfig(string(content)); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if configs == 0 {
		return fmt.Errorf("no active configuration under %s", root)
	}
	return nil
}

func judgeBootstrapConfig(config string) error {
	for _, want := range []string{"ip 127.0.0.1;", "port 2222;"} {
		if !strings.Contains(config, want) {
			return fmt.Errorf("the configuration lacks %q", want)
		}
	}
	if strings.Contains(config, "interface {") {
		return errors.New("the configuration claims a host interface")
	}
	return nil
}

// initAutomaticSnapshot implements
// `le test fixture install/init-automatic-snapshot <directory> <file>`. It
// writes one line a node of the directory's store: its path, its type and mode,
// and the digest of what it holds. The walk is in lexical order, so two
// snapshots of one state are the same octets.
func initAutomaticSnapshot(_ context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: install/init-automatic-snapshot <directory> <file>")
	}
	directory, output := args[0], args[1]
	var tb textbuf.Buffer
	for _, root := range []string{filepath.Join(directory, initDatabase), filepath.Join(directory, initLock)} {
		err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return snapshotNode(&tb, path)
		})
		if err != nil {
			return fmt.Errorf("snapshot the store: %w", err)
		}
	}
	if err := snapshotNode(&tb, directory); err != nil {
		return fmt.Errorf("snapshot the directory: %w", err)
	}
	return busWriteAtomicFile(output, tb.String())
}

func snapshotNode(tb *textbuf.Buffer, path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	tb.Str(path).Byte('|').Str(info.Mode().String()).Byte('|')
	if info.Mode().IsRegular() {
		content, err := os.ReadFile(path) //nolint:gosec // a file of the store this test made
		if err != nil {
			return err
		}
		digest := sha256.Sum256(content)
		tb.Str(hex.EncodeToString(digest[:]))
	}
	tb.Byte('\n')
	return nil
}

// runInitAutomatic runs `ze init --automatic` on one directory, and answers its
// standard error and whether it succeeded. A run that did not end by itself is
// an error, never a refusal.
func runInitAutomatic(ctx context.Context, ze, directory string) (stderr string, initialized bool, err error) {
	// Every inherited spelling goes first: env.Get prefers a dotted one.
	const configRoot = "ZE_CONFIG_DIR"
	command := exec.CommandContext(ctx, ze, "init", "--automatic") //nolint:gosec // the ze this run built
	command.Env = append(env.Without(os.Environ(), configRoot), configRoot+"="+directory)
	var output strings.Builder
	command.Stderr = &output
	runErr := command.Run()
	if runErr == nil {
		return output.String(), true, nil
	}
	if _, exited := errors.AsType[*exec.ExitError](runErr); !exited {
		return "", false, fmt.Errorf("run ze init --automatic: %w", runErr)
	}
	if command.ProcessState.ExitCode() < 1 {
		return "", false, fmt.Errorf("ze init --automatic ended with %s", command.ProcessState)
	}
	return output.String(), false, nil
}

// initRefusal is one unsafe directory `ze init --automatic` must refuse and
// leave as it found it.
type initRefusal struct {
	name string
	// fresh leaves the directory for prepare to make: no first run fills it.
	fresh bool
	// prepare spoils the directory. base is the work directory.
	prepare func(base, directory string) error
	// fix is the text the refusal must carry.
	fix string
	// untouched judges the spoiled node after the refusal.
	untouched func(base, directory string) error
}

func requireSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("the link was removed: %w", err)
	}
	if info.Mode().Type() != fs.ModeSymlink {
		return fmt.Errorf("the link %s became %s", path, info.Mode())
	}
	return nil
}

func requireContent(path, want string) error {
	content, err := os.ReadFile(path) //nolint:gosec // a file this test wrote
	if err != nil {
		return err
	}
	if string(content) != want {
		return fmt.Errorf("%s was overwritten", path)
	}
	return nil
}

// initLinkTarget is the directory the first case makes and links to, and the
// last case links to again.
func initLinkTarget(base string) string {
	return filepath.Join(base, "sym-target")
}

// initStoreFrame is one key of a store a first run made.
func initStoreFrame(directory string) string {
	return filepath.Join(directory, initDatabase, "meta", "ssh", "default")
}

var initRefusals = []initRefusal{
	{
		name:  "sym-dir",
		fresh: true,
		prepare: func(base, directory string) error {
			return errors.Join(os.Mkdir(initLinkTarget(base), 0o700), os.Symlink(initLinkTarget(base), directory))
		},
		fix: initFix,
		untouched: func(base, directory string) error {
			// A crash directory there is no store: ze may open its crash log under
			// the directory it was named before it judges that directory.
			for _, name := range []string{initDatabase, initLock} {
				if _, err := os.Lstat(filepath.Join(initLinkTarget(base), name)); !errors.Is(err, fs.ErrNotExist) {
					return errors.Join(fmt.Errorf("the link's target received %s", name), err)
				}
			}
			return requireSymlink(directory)
		},
	},
	{
		name: "sym-file-dir",
		prepare: func(base, directory string) error {
			outside := filepath.Join(base, "outside.txt")
			return errors.Join(os.WriteFile(outside, []byte("outside\n"), 0o600), os.Symlink(outside, filepath.Join(directory, initHostKey)))
		},
		fix: initFix,
		untouched: func(base, directory string) error {
			return errors.Join(requireSymlink(filepath.Join(directory, initHostKey)), requireContent(filepath.Join(base, "outside.txt"), "outside\n"))
		},
	},
	{
		name: "bad-mode-dir",
		prepare: func(_, directory string) error {
			return os.Chmod(directory, 0o755) //nolint:gosec // the mode ze must refuse
		},
		fix: initFixMode,
		untouched: func(_, directory string) error {
			return requireMode(directory, fs.ModeDir|0o755)
		},
	},
	{
		name: "corrupt-dir",
		prepare: func(_, directory string) error {
			return os.WriteFile(initStoreFrame(directory), []byte("corrupt-bytes"), 0o600)
		},
		fix: initFix,
		untouched: func(_, directory string) error {
			return requireContent(initStoreFrame(directory), "corrupt-bytes")
		},
	},
	{
		name: "stray-dir",
		prepare: func(_, directory string) error {
			return os.WriteFile(filepath.Join(directory, "stray.txt"), []byte("stray\n"), 0o600)
		},
		fix: initFix,
		untouched: func(_, directory string) error {
			return requireContent(filepath.Join(directory, "stray.txt"), "stray\n")
		},
	},
	{
		name: "bad-crash-dir",
		prepare: func(_, directory string) error {
			return os.Chmod(filepath.Join(directory, initCrash), 0o755) //nolint:gosec // the mode ze must refuse
		},
		fix: initFixMode,
		untouched: func(_, directory string) error {
			return requireMode(filepath.Join(directory, initCrash), fs.ModeDir|0o755)
		},
	},
	{
		name: "sym-crash-dir",
		prepare: func(base, directory string) error {
			crash := filepath.Join(directory, initCrash)
			return errors.Join(os.RemoveAll(crash), os.Symlink(initLinkTarget(base), crash))
		},
		fix: initFix,
		untouched: func(_, directory string) error {
			return requireSymlink(filepath.Join(directory, initCrash))
		},
	},
}

// initAutomaticSafety implements
// `le test fixture install/init-automatic-safety`. It runs the cases in order:
// the last links to the directory the first one makes.
func initAutomaticSafety(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: install/init-automatic-safety")
	}
	base, err := linkFreeWorkdir()
	if err != nil {
		return err
	}
	ze, err := uiZEBinary()
	if err != nil {
		return err
	}
	for i := range initRefusals {
		if err := runInitRefusal(ctx, ze, base, &initRefusals[i]); err != nil {
			return fmt.Errorf("%s: %w", initRefusals[i].name, err)
		}
	}
	var tb textbuf.Buffer
	return tb.Str("SAFETY_CHECKS_OK\n").StdOut()
}

func runInitRefusal(ctx context.Context, ze, base string, refusal *initRefusal) error {
	directory := filepath.Join(base, refusal.name)
	if !refusal.fresh {
		stderr, initialized, err := runInitAutomatic(ctx, ze, directory)
		if err != nil {
			return err
		}
		if !initialized {
			return fmt.Errorf("the first run failed: %s", stderr)
		}
	}
	if err := refusal.prepare(base, directory); err != nil {
		return fmt.Errorf("spoil the directory: %w", err)
	}
	stderr, initialized, err := runInitAutomatic(ctx, ze, directory)
	if err != nil {
		return err
	}
	if initialized {
		return errors.New("ze init --automatic accepted the directory")
	}
	if !strings.Contains(stderr, refusal.fix) {
		return fmt.Errorf("the refusal holds no %q: %s", refusal.fix, stderr)
	}
	return refusal.untouched(base, directory)
}
