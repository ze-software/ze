// Design: docs/guide/command-reference.md -- request plugin restart, the command this fixture is restarted by
// Overview: plugin_fixture_restart_generation.go -- the driver that runs one of these before it connects
// Related: bus_send_fixtures.go -- busWriteAtomicFile, and the steps that write and await the marker files

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	restartGenerationExitWhen    = "exit-when"
	restartGenerationStallSecond = "stall-second"
	restartGenerationUsage       = "usage: plugin/restart-generation [ignore-first-stop | exit-when <file> <code> | stall-second <name>]"

	// restartGenerationReleaseDelay and restartGenerationReleaseAttempts bound
	// the stall at 28 seconds, under the 30 seconds the daemon waits for a
	// connect-back, so a release that never comes is named by this process and
	// not by the daemon's kill.
	restartGenerationReleaseDelay    = 50 * time.Millisecond
	restartGenerationReleaseAttempts = 560
)

// restartGenerationCall is one parsed command line. beforeConnect runs at a
// live start, before the process connects back to the daemon, and is nil when
// the words ask for nothing there.
type restartGenerationCall struct {
	ignoreFirstStop bool
	beforeConnect   func(context.Context) error
}

// restartGenerationStarts holds the modes that act before the process connects
// back, by the word that asks for each.
var restartGenerationStarts = map[string]func([]string) (restartGenerationCall, error){
	restartGenerationExitWhen:    parseRestartGenerationExit,
	restartGenerationStallSecond: parseRestartGenerationStall,
}

// parseRestartGeneration answers what the arguments ask of the plugin.
func parseRestartGeneration(args []string) (restartGenerationCall, error) {
	if len(args) > 0 {
		if parse, held := restartGenerationStarts[args[0]]; held {
			return parse(args[1:])
		}
	}
	ignoreFirstStop, err := restartGenerationMode(args)
	if err != nil {
		return restartGenerationCall{}, fmt.Errorf("%w; %s", err, restartGenerationUsage)
	}
	return restartGenerationCall{ignoreFirstStop: ignoreFirstStop}, nil
}

func parseRestartGenerationExit(args []string) (restartGenerationCall, error) {
	if len(args) != 2 {
		return restartGenerationCall{}, errors.New(restartGenerationUsage)
	}
	path := args[0]
	if path == "" {
		return restartGenerationCall{}, errors.New(restartGenerationUsage)
	}
	// Status 0 is no failure, and a process cannot report more than 255.
	code, err := strconv.ParseUint(args[1], 10, 8)
	if err != nil {
		return restartGenerationCall{}, fmt.Errorf("exit code: %w; %s", err, restartGenerationUsage)
	}
	if code == 0 {
		return restartGenerationCall{}, fmt.Errorf("exit code 0 is no failure; %s", restartGenerationUsage)
	}
	return restartGenerationCall{beforeConnect: func(context.Context) error {
		exits, err := markerFileExists(path)
		if err != nil {
			return err
		}
		if exits {
			os.Exit(int(code))
		}
		return nil
	}}, nil
}

func parseRestartGenerationStall(args []string) (restartGenerationCall, error) {
	if len(args) != 1 {
		return restartGenerationCall{}, errors.New(restartGenerationUsage)
	}
	name := args[0]
	// The name starts file names in the plugin's working directory.
	if !plainFileName(name) {
		return restartGenerationCall{}, fmt.Errorf("name %q is no plain file name; %s", name, restartGenerationUsage)
	}
	return restartGenerationCall{beforeConnect: func(ctx context.Context) error {
		return restartGenerationStall(ctx, name, restartGenerationReleaseAttempts)
	}}, nil
}

// plainFileName answers whether name stays in the directory it is used in.
// filepath.Base answers "." for an empty name, so an empty name does not.
func plainFileName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return false
	}
	return name == filepath.Base(name)
}

// markerFileExists answers whether path exists. A path that cannot be looked
// at is an error, never an absence.
func markerFileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("look at the marker file %s: %w", path, err)
}

// restartGenerationStall counts the live starts by two files, because each
// start is a new process. The first start writes <name>.started and goes on.
// The second writes <name>.stalled and holds its connect-back until
// <name>.release exists. A start that finds <name>.stalled goes on.
func restartGenerationStall(ctx context.Context, name string, attempts int) error {
	started, stalled, release := name+".started", name+".stalled", name+".release"
	held, err := markerFileExists(started)
	if err != nil {
		return err
	}
	if !held {
		return busWriteAtomicFile(started, "started\n")
	}
	done, err := markerFileExists(stalled)
	if err != nil {
		return err
	}
	if done {
		return nil
	}
	if err := busWriteAtomicFile(stalled, "stalled\n"); err != nil {
		return err
	}
	var lookErr error
	released := Poll(ctx, attempts, restartGenerationReleaseDelay, func() bool {
		var exists bool
		exists, lookErr = markerFileExists(release)
		return exists
	})
	if released {
		return nil
	}
	if lookErr != nil {
		return lookErr
	}
	var tb textbuf.Buffer
	return errors.New(tb.Str("the second start held its connect-back, and no step wrote ").Str(release).String())
}
