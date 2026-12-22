// Design: docs/architecture/testing/runner-architecture.md -- a plugin that is down on demand
// Related: register.go -- the registration that runs this engine

package fakefibwriter

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/configvalue"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// errRefusesStart is the answer to a start whose configuration sets refuse-start.
var errRefusesStart = errors.New("fib-fake refuses to start: `fib fake refuse-start` is true, " +
	"which makes this test plugin fail its start; remove the leaf from the configuration")

// loggerPtr holds the logger the engine hands the plugin. Safe for concurrent use.
var loggerPtr atomic.Pointer[slog.Logger]

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func logger() *slog.Logger {
	if l := loggerPtr.Load(); l != nil {
		return l
	}
	return slog.Default()
}

// configureStart is the Stage 2 handler. It refuses a section that sets
// refuse-start, and accepts every other one.
func configureStart(sections []sdk.ConfigSection) error {
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		var delivered map[string]any
		if err := json.Unmarshal([]byte(section.Data), &delivered); err != nil {
			return fmt.Errorf("fib-fake: invalid config JSON: %w", err)
		}
		block := configvalue.Section(configRoot, delivered)
		if refuse, written := configvalue.Bool(block["refuse-start"]); written && refuse {
			return errRefusesStart
		}
	}
	return nil
}

// acceptCommit is the commit handler. It accepts every section, refuse-start
// included: the gap between the two is what the plugin exists for.
func acceptCommit([]sdk.ConfigSection) error { return nil }

// runPlugin runs the writer until the daemon stops it. It subscribes to no
// route and programs none.
func runPlugin(conn net.Conn) int {
	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	p.OnConfigure(configureStart)
	p.OnConfigVerify(acceptCommit)
	p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  1,
	}); err != nil {
		logger().Warn("fib-fake stopped on an error", "error", err)
		return 1
	}
	return 0
}
