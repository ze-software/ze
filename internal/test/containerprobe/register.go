// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: hostcheck.go -- extraModes table populated here
// Related: shell_modes.go -- container-side mini-shell handler
// Related: shell_client.go -- host-side SSH, CLI, REST, MCP, and web probe handlers
// Related: health.go -- host-side health-check verification handlers
//
// Registers the container-5 shell and container-6 health-check probe modes into
// extraModes without editing hostcheck.go, keeping init() inside register.go
// as Ze requires.

package main

func init() {
	extraModes["shell-run"] = extraMode{
		usage:   "[COMMAND [ARG...]]",
		argsMin: 0,
		argsMax: argsUnbounded,
		run:     runProbeShell,
	}
	extraModes["ssh-tty"] = extraMode{
		usage:   "ADDR USER PASS [-cmd CMD] [-resize COLSxROWS] [-send LINE]... [-send-eof] [-expect-exit N] [-timeout DUR] [-term TERM]",
		argsMin: 3,
		argsMax: argsUnbounded,
		run:     runSSHTTY,
	}
	extraModes["ssh-pipe"] = extraMode{
		usage:   "ADDR USER PASS -cmd CMD [-stdin DATA] [-timeout DUR] [-expect-exit N]",
		argsMin: 3,
		argsMax: argsUnbounded,
		run:     runSSHPipe,
	}
	extraModes["cli-tty"] = extraMode{
		usage:   "PORT USER PASS -send CMD [-inner LINES] [-after CMD] [-prompt STR] [-timeout DUR] [-host HOST]",
		argsMin: 3,
		argsMax: argsUnbounded,
		run:     runCLITTY,
	}
	extraModes["ssh-hold"] = extraMode{
		usage:   "ADDR USER PASS -cmd CMD -ready-file PATH [-timeout DUR] [-wait-text TEXT]",
		argsMin: 3,
		argsMax: argsUnbounded,
		run:     runSSHHold,
	}
	extraModes["rest-bounded"] = extraMode{
		usage:   "URL USER PASS COMMAND [-timeout DUR]",
		argsMin: 4,
		argsMax: argsUnbounded,
		run:     runRESTBounded,
	}
	extraModes["mcp-bounded"] = extraMode{
		usage:   "URL TOKEN COMMAND [-timeout DUR]",
		argsMin: 3,
		argsMax: argsUnbounded,
		run:     runMCPBounded,
	}
	extraModes["web-bounded"] = extraMode{
		usage:   "URL USER PASS COMMAND [-timeout DUR]",
		argsMin: 4,
		argsMax: argsUnbounded,
		run:     runWebBounded,
	}
	extraModes["wait-file"] = extraMode{
		usage:   "PATH SECONDS",
		argsMin: 2,
		argsMax: 2,
		run:     runWaitFile,
	}
	extraModes["health-wait"] = extraMode{
		usage:   "NAME SECONDS [KEY=VALUE...]",
		argsMin: 2,
		argsMax: argsUnbounded,
		run:     runHealthWait,
	}
	extraModes["doctor-absent"] = extraMode{
		usage:   "CODE NAME SECONDS",
		argsMin: 3,
		argsMax: 3,
		run:     runDoctorAbsent,
	}
	extraModes["session-count"] = extraMode{
		usage:   "COUNT CONTAINER",
		argsMin: 2,
		argsMax: 2,
		run:     runSessionCount,
	}
	extraModes["metrics-wait"] = extraMode{
		usage:   "URL SECONDS SUBSTR...",
		argsMin: 3,
		argsMax: argsUnbounded,
		run:     runMetricsWait,
	}
	extraModes["metrics-absent"] = extraMode{
		usage:   "URL SECONDS SUBSTR...",
		argsMin: 3,
		argsMax: argsUnbounded,
		run:     runMetricsAbsent,
	}
}
