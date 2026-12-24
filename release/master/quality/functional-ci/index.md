# Functional `.ci` Tests

`.ci` is Ze's process and protocol test format. Use it when correctness is visible through a real command, daemon, socket, HTTP request, syslog line, file artifact, process exit, or BGP wire message.

A `.ci` file is an executable transcript. The runner reads key-value directives, creates a temporary workspace, writes embedded files, allocates ports, starts foreground and background commands, waits for readiness, and checks the observable result. That makes the test close to the debugging session a developer would run by hand, and repeatable enough to run automatically during verification.

## Where it belongs

| Behavior | Files | Narrow run | Native suite |
| --- | --- | --- | --- |
| BGP encode and route output | `test/encode/*.ci` | `./le test bgp encode NAME -v` | `./le test functional encode` |
| BGP plugin behavior | `test/plugin/*.ci` | `./le test bgp plugin NAME -v` | `./le test functional plugin` |
| Config parsing | `test/parse/*.ci` | `./le test bgp parse NAME -v` | `./le test functional parse` |
| Decode command output | `test/decode/*.ci` | `./le test bgp decode NAME -v` | `./le test functional decode` |
| Reload behavior | `test/reload/*.ci` | `./le test bgp reload NAME -v` | `./le test functional reload` |
| CLI output | `test/ui/*.ci` | `./le test ui NAME -v` | `./le test functional ui` |
| L2TP, firewall, policy, LDP, RSVP-TE, IS-IS, OSPF, OSPFv3, static, traffic, VPP, and install flows | `test/<suite>/*.ci` | `./le test <suite> NAME -v` | `./le test functional <suite>-test` |

Run `./le test bgp plugin --list` or the equivalent suite command before picking an id. The list output gives the exact test name, id, status, and command for running it again.

## Execution model

The runner has five stages. It parses the file into records, writes embedded files in a temporary directory, starts background processes, waits for readiness, and then executes foreground commands and expectations in order. Each test has its own temporary directory and ports, so parallel runs cannot change each other's files or connections.

Background commands are for daemons and peers. Foreground commands are for assertions that should complete, such as `ze cli`, `ze config`, `curl`, helper scripts, or packet checks. A foreground process can assert stdout, stderr, exit code, files, JSON, HTTP, and BGP messages without adding a second test harness.

## A small example

This test checks that Ze accepts a configuration with a FIB and no BGP:

```
stdin=config:terminator=EOF_CONF
fib {
    kernel {
    }
}
EOF_CONF

cmd=foreground:seq=1:exec=ze config validate -:stdin=config
expect=exit:code=0
expect=stdout:contains=valid
```

Use embedded blocks for configs, fixtures, plugin payloads, and helper scripts. Use the port variables the runner sets, such as `$PORT`, rather than fixed ports, so that tests can run at the same time.

## Expectations

| Expectation | Use it for | Example |
| --- | --- | --- |
| `expect=stdout` and `reject=stdout` | CLI-visible text | `contains=Established` |
| `expect=stderr` | Warnings and validation errors | `contains=invalid prefix` |
| `expect=exit` | Process status | `code=1` |
| `expect=file` | Generated files and state dumps | `path=out.json:contains=neighbor` |
| `expect=json` | A BGP message decoded to JSON | `conn=1:seq=1:json={...}` |
| `http=get` and `http=post` | HTTP status and body checks | `seq=1:url=http://127.0.0.1:$PORT/health:status=200` |
| `http=wait` | Polling until an HTTP endpoint gives the expected answer | `seq=1:url=http://127.0.0.1:$PORT/health:status=200:timeout=15s` |
| `expect=bgp` | Exact BGP messages | `conn=1:seq=1:hex=...` |

Prefer the narrowest expectation that expresses the contract. For BGP, assert the decoded protocol behavior or the exact wire message. For JSON, remove known volatile fields instead of asserting a loose substring. For CLI output, assert the user-visible line that would catch a regression.

## Linux behavior

A `.ci` file that needs netlink sockets, nftables, eBPF, PPP, L2TP, namespaces, kernel routing, or Linux-only sockets should say so directly:

```
option=needs-linux
```

On macOS that test reports SKIP. Inside QEMU the option is inert and the same file runs for real. Use `./le test qemu netns` for the curated Linux kernel suites. For one command or an interactive investigation, use `./le test qemu run command '...' keep-alive`.

## Failure reading

A good `.ci` failure tells you the file, step, line, assertion, process output, and rerun command. With `-v`, the runner keeps enough detail to see command stdout and stderr. BGP mismatches are decoded before display, which turns a wire failure into protocol fields.

```
./le test bgp plugin 42 -v
ze.log.bgp.reactor.peer=debug ./le test bgp plugin 42 -v
```

If the failure only reproduces under Linux, rerun it through `./le test qemu run` rather than adding sleeps or Darwin-only skips.
