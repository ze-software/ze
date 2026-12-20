// Design: docs/plugin-development/protocol.md -- external plugin interactive command fixture
// Overview: register_interactive.go -- the fixture name this file serves
// Related: plugin_fixture_external_yang.go -- RunOrDeclare pattern
// Related: ../../../pkg/plugin/sdk/interactive.go -- plugin-side interactive session API

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	interactiveEchoName      = "interactive-echo"
	interactiveEchoCommand   = "request interactive-echo run"
	interactiveEchoModule    = "interactive-echo-cmd"
	interactiveEchoNamespace = "urn:ze:test:interactive-echo:cmd"
	interactiveEchoIdle      = 60 * time.Second
	interactiveEchoAbsolute  = 120 * time.Second
)

const interactiveEchoYANG = `module interactive-echo-cmd {
    namespace "urn:ze:test:interactive-echo:cmd";
    prefix iecho;
    import ze-extensions { prefix ze; }

    revision "2026-12-20" {
        description "Interactive echo test plugin command schema.";
    }

    description "Interactive echo command for functional testing.";

    container request {
        config false;

        container interactive-echo {
            config false;
            ze:help "Exercise an interactive external plugin.";
            description "Run the interactive echo fixture command.";

            container run {
                config false;
                ze:command "iecho:run";
                ze:help "Run an interactive echo session.";
                description "Echoes input back on stdout until end of input.";

                leaf input {
                    type string;
                    ze:help "Optional input text sent to the session.";
                    description "Input bytes forwarded to the plugin session before EOF.";
                }

                leaf timeout {
                    type uint32 {
                        range "1..600";
                    }
                    ze:help "Maximum run time in seconds.";
                    description "Upper bound in seconds for a bounded one-shot run.";
                }
            }
        }
    }
}
`

func interactiveEchoDeclaration() *sdk.Registration {
	return &sdk.Registration{
		FailurePolicy: sdk.FailureIgnore,
		Commands: []sdk.CommandDecl{{
			Name:               interactiveEchoCommand,
			Interactive:        true,
			InteractiveOneShot: rpc.InteractiveOneShotBounded,
		}},
		Schemas: []sdk.SchemaDecl{{
			Module:    interactiveEchoModule,
			Namespace: interactiveEchoNamespace,
			YANGText:  interactiveEchoYANG,
		}},
	}
}

func interactiveEchoSay(msg string) {
	var line textbuf.Buffer
	line.Str("FIXTURE: interactive-echo ").Str(msg).Byte('\n')
	line.StdErr() //nolint:errcheck // fixture progress output
}

func interactiveEchoServe(ctx context.Context, dieOnInput bool) error {
	plugin, err := newObserver(interactiveEchoName)
	if err != nil {
		return fmt.Errorf("connect %s: %w", interactiveEchoName, err)
	}
	defer plugin.Close() //nolint:errcheck // the run result carries the useful transport error

	plugin.OnAllPluginsReady(func() error {
		interactiveEchoSay("ready")
		return nil
	})
	plugin.OnInteractiveOpen(func(_ context.Context, session *sdk.InteractiveSession, req sdk.InteractiveRequest) (sdk.InteractiveLimits, error) {
		interactiveEchoSay("open command=" + req.Command)
		session.OnInput(func(data []byte, eof bool) error {
			if len(data) > 0 {
				if dieOnInput {
					interactiveEchoSay("dying-on-input")
					if killErr := syscall.Kill(os.Getpid(), syscall.SIGKILL); killErr != nil {
						return fmt.Errorf("kill self: %w", killErr)
					}
					return errors.New("plugin terminating on input")
				}
				out := make([]byte, 0, len("echo:")+len(data))
				out = append(out, "echo:"...)
				out = append(out, data...)
				if writeErr := session.WriteOutput("stdout", out); writeErr != nil {
					return writeErr
				}
			}
			if eof {
				status := 0
				return session.SendExit(sdk.InteractiveExit{
					ExitStatus: &status,
					Reason:     "exited",
				})
			}
			return nil
		})
		return sdk.InteractiveLimits{
			IdleTimeout:     interactiveEchoIdle,
			AbsoluteTimeout: interactiveEchoAbsolute,
		}, nil
	})

	return plugin.Run(ctx, interactiveEchoDeclaration())
}

// interactiveEchoDriver serves the plugin/interactive-echo fixture. Under
// ZE_PLUGIN_MODE=declare it writes its Stage 1 declaration and starts nothing.
func interactiveEchoDriver(ctx context.Context, args []string) error {
	dieOnInput := false
	switch len(args) {
	case 0:
	case 1:
		if args[0] != "die-on-input" {
			return fmt.Errorf("plugin/interactive-echo: unknown argument %q (want empty or die-on-input)", args[0])
		}
		dieOnInput = true
	default:
		return errors.New("plugin/interactive-echo accepts at most one argument (die-on-input)")
	}

	var serveErr error
	code := sdk.RunOrDeclare(interactiveEchoDeclaration(), func() int {
		serveErr = interactiveEchoServe(ctx, dieOnInput)
		if serveErr != nil {
			return 1
		}
		return 0
	})
	if serveErr != nil {
		return serveErr
	}
	if code != 0 {
		return fmt.Errorf("declaration query failed with exit code %d", code)
	}
	return nil
}
