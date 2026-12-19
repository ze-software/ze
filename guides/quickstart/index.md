# Quick Start

Run two Ze peers on one Linux host and verify that each receives a route. The
supplied lab uses loopback addresses and ports above 1024. It needs no external
router or development test peer. Ze is pre-release software; use an isolated lab.
<!-- source: examples/quickstart/r1.conf -- local lab endpoints and originated prefix -->
<!-- source: examples/quickstart/r2.conf -- local lab endpoints and originated prefix -->

To run Ze as a service, in a container or as an appliance instead, see
[Choose a deployment path](../ze-install/index.md#choose-a-deployment-path).

## Install

> **Pre-release note:** Ze has not published any prebuilt packages or GitHub
> Releases yet; official packages will be published starting with the first
> release. Until then, [build from source](#build-from-source) below, or build
> your own local `.deb`, `.rpm`, tarball, and Homebrew formula from this
> repository using `./le build release` (see
> [docs/contributing/releasing.md](https://github.com/ze-software/ze/blob/main/docs/contributing/releasing.md)).

Every Linux and macOS release channel (whether built locally or downloaded from
[GitHub Releases](https://github.com/ze-software/ze/releases) once the first
version ships, named `YY.WW.DR`: ISO week-year, ISO week, ISO weekday, release within the day) uses the same versioned
layout: a POSIX sh launcher at `<prefix>/bin/ze` and one directory per release
under `<prefix>/lib/ze/<release>/ze`.

### Debian and Ubuntu (`.deb`)

Download `ze_<release>_<arch>.deb` (`amd64` or `arm64`) from the release page:

```bash
sudo apt install ./ze_<release>_amd64.deb
ze version
sudo ze init
sudo systemctl enable --now ze
```

The package creates a locked `ze` user and group, creates `/etc/ze` (mode
`0700`, owned by `ze`), installs `/usr/bin/ze`, `/usr/lib/ze/<release>/ze`,
`/usr/lib/systemd/system/ze.service`, and `/usr/share/ze/install-method`
(`deb`), and leaves the service stopped until you run `ze init`. Future
upgrades use `sudo apt install ./ze_<new>_<arch>.deb`; removing the package
(`sudo apt remove ze`) keeps `/etc/ze` and the `ze` user intact.

### Fedora and RPM-based Linux (`.rpm`)

Import the Ze release GPG signing key once, then install the signed `.rpm`
(`x86_64` or `aarch64`):

```bash
sudo rpm --import https://ze-software.net/release/ze-release.asc
sudo dnf install ./ze-<release>-1.x86_64.rpm
ze version
sudo ze init
sudo systemctl enable --now ze
```

Fedora 45 and RPM 6.0 enforce package signature checks by default and refuse
unsigned `.rpm` files. Package installation creates the locked `ze` account and
`/etc/ze`, leaves `ze.service` stopped until `ze init`, and keeps `/etc/ze` on
removal (`sudo dnf remove ze`).

### Linux and macOS tarball (direct versioned install)

Release archives contain final paths under `usr/local/` (`usr/local/bin/ze`
and `usr/local/lib/ze/<release>/ze`, `LICENSE`, `README.md`).

On a fresh host with no Ze installed yet, download the release archive,
`checksums.txt`, `checksums.txt.asc`, and the release GPG key, and verify both
signature and SHA-256 before extracting:

```bash
curl -fsSLO https://ze-software.net/release/ze-release.asc
gpg --dearmor -o ze-release.gpg ze-release.asc
gpgv --keyring ./ze-release.gpg checksums.txt.asc checksums.txt
sha256sum --ignore-missing -c checksums.txt
```

Once both checks succeed, extract the archive at `/` (before the first start,
or while `ze.service` is stopped) and run `ze version`:

```bash
sudo tar -C / -xzf ze_<release>_linux_amd64.tar.gz
ze version
```

Once one Ze release is installed, you can install subsequent releases through
the launcher so the installed `ze` verifies the release before placing it:

```bash
sudo ze install release ze_<new>_linux_amd64.tar.gz
```

Multiple releases stay side by side under `/usr/local/lib/ze/`; `ze` always
runs the newest release unless `ZE_VERSION=<release>` selects another installed
release. To set up the `ze` service account, systemd unit, and writable Ze home
for automatic updates, run `sudo ze init` followed by `sudo ze install systemd`.

> **macOS note:** Direct macOS tarball downloads are not notarized by Apple and
> are quarantined by macOS Gatekeeper when fetched via a browser. Prefer
> Homebrew below, or clear the quarantine attribute after verifying the
> checksum (`xattr -dr com.apple.quarantine /usr/local/lib/ze/<release>/ze`).

### Homebrew (macOS and Linux)

```bash
brew install ze-software/tap/ze
ze version
ze init
brew services start ze
```

Homebrew formula downloads are not quarantined by macOS Gatekeeper. Ze resolves
its configuration directory to `<brew>/etc/ze` (outside the versioned Cellar
keg, so upgrades preserve configuration), and `ZE_CONFIG_DIR` still overrides
it. Upgrade with `brew upgrade ze`.
<!-- source: internal/core/installlayout/layout.go -- LauncherScript, ZeHome, InstallMethod -->
<!-- source: internal/core/paths/paths.go -- ConfigDirFromBinary, homebrewPrefix -->
<!-- source: internal/le/site/build.go -- publishReleaseKey -->

## Build (from source)

```bash
git clone https://github.com/ze-software/ze.git
cd ze
./ze version
```

Install Go and Git first. The Go version in `go.mod` is the supported toolchain;
the launcher selects that version and builds `bin/ze` with Ze's patched standard
library when the binary is absent. A first build takes longer than starting an
existing binary. Windows is not a supported runtime platform.
<!-- source: ze -- first-build bootstrap -->
<!-- source: launcher-lib -- launcher_build: toolchain pin and patched GOROOT -->
<!-- source: go.mod -- Go version -->

### Optional: install the built command on PATH

From the same checkout, select the patched toolchain before using `go install`.
This installs the daemon on your Go binary path; it does not create a system
service. The default feature tags below are derived from `feature-gates.txt`.
<!-- source: internal/le/repo/featuretags/daemontags.go -- DaemonTags -->
<!-- source: internal/le/go/stdpatch/gen/stdpatch.go -- patched toolchain generation -->

```bash
GOROOT="$(go run ./internal/le/go/stdpatch/goroot)"
export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH"
CGO_ENABLED=0 go install -tags 'ze_core ze_distro ze_anomaly ze_as112 ze_bfd ze_bgp ze_bmp ze_container ze_copp ze_cos ze_ddos ze_dhcpserver ze_exabgp ze_flowexport ze_geodns ze_gnmi ze_grpc ze_ike ze_isis ze_l2tp ze_ldp ze_lg ze_mcp ze_mpls ze_ntp ze_ospf ze_policyroute ze_pxe ze_radius ze_rest ze_rsvpte ze_ssh ze_tacacs ze_telemetry ze_trafficusage ze_vpp ze_vrrp ze_web' ./cmd/ze
```

The remaining commands use `./ze` from the checkout. For a Linux service, follow
[Linux installation](../ubuntu-build-install/index.md). For a container, use
[Docker](../docker/index.md). For an immutable VM or hardware image, use
[VM Appliance](../appliance/index.md).
<!-- source: ze -- checkout launcher and executable path -->

## Local two-peer lab

The files `examples/quickstart/r1.conf` and `r2.conf` declare both ends of the
session, explicit import/export policy, and a BGP RIB. Each announces one prefix:
`192.0.2.0/24` from r1 and `198.51.100.0/24` from r2. SSH listens on
`127.0.0.1:2221` and `127.0.0.1:2222`. Both peers use AS 65001 for iBGP.
The BGP transport uses `127.0.0.1:1179` and `127.0.0.2:2179`; advertised
next hops are the documentation addresses `192.0.2.1` and `192.0.2.2`.
These next hops support route inspection in this control-plane lab; they do
not establish forwarding connectivity.
<!-- source: examples/quickstart/r1.conf -- r1 endpoints, policy and update -->
<!-- source: examples/quickstart/r2.conf -- r2 endpoints, policy and update -->

These files contain the known lab username and password `lab` / `lab`. They bind
management to loopback and disable resolver file output. Do not use these
credentials on a production system.
Explicit-file startup creates the private store beside each file, so each peer
must have its own directory. No `ze init` step is needed for this configured-user
lab; the later initialization section covers a real installation.
<!-- source: examples/quickstart/r1.conf -- lab authentication, management binding and disabled resolver output -->
<!-- source: cmd/ze/ze_core_start.go -- explicit configuration path -->

Run the following from the repository root in one shell:

```bash
mkdir -p tmp
ZE_LAB_DIR="$(mktemp -d "$PWD/tmp/quickstart.XXXXXX")"
mkdir "$ZE_LAB_DIR/r1" "$ZE_LAB_DIR/r2"
cp examples/quickstart/r1.conf "$ZE_LAB_DIR/r1/ze.conf"
cp examples/quickstart/r2.conf "$ZE_LAB_DIR/r2/ze.conf"
./ze config validate "$ZE_LAB_DIR/r1/ze.conf"
./ze config validate "$ZE_LAB_DIR/r2/ze.conf"

./ze start "$ZE_LAB_DIR/r1/ze.conf" >"$ZE_LAB_DIR/r1.log" 2>&1 &
R1_PID=$!
./ze start "$ZE_LAB_DIR/r2/ze.conf" >"$ZE_LAB_DIR/r2.log" 2>&1 &
R2_PID=$!
```
<!-- source: examples/quickstart/r1.conf -- first peer configuration -->
<!-- source: examples/quickstart/r2.conf -- second peer configuration -->
<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->

On Linux, both loopback addresses are available. On macOS, add the second
address once before starting the peers: `sudo ifconfig lo0 alias 127.0.0.2`.
<!-- source: internal/le/setup/system.go -- loopbackAddArgv -->

### Verify a session and received routes

Run these commands in the same shell. If a listener is still starting, inspect
the log files and retry the command after it is ready.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show bgp peer"
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show rib bgp | received"
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2222 --user lab -c "show rib bgp | received"
```
<!-- source: internal/component/cli/client/main.go -- remote SSH command execution -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProvider -->

The peer list must show an established session. The r1 received RIB must contain
`198.51.100.0/24`; r2 must contain `192.0.2.0/24`. A configured peer or an open
management port alone is not this success check. This lab verifies control-plane
route exchange; it does not install forwarding routes on the host.
<!-- source: examples/quickstart/r1.conf -- r1 advertised documentation prefix -->
<!-- source: examples/quickstart/r2.conf -- r2 advertised documentation prefix -->

### Stop and keep or remove the lab

```bash
kill -TERM "$R1_PID" "$R2_PID"
wait "$R1_PID" "$R2_PID"
printf 'Lab files and stores: %s\n' "$ZE_LAB_DIR"
```

SIGTERM uses Ze's normal shutdown path. Keep the directory if you want to inspect
the stores and logs or restart the lab. To discard this lab after both processes
stop, remove the directory printed above. It contains only this run's copies.
<!-- source: cmd/ze/hub/main.go -- daemon shutdown signal handling -->

## Use an existing router as the peer

The remainder shows initialization and a configuration for an external peer.
Replace the addresses and ASNs with your network's values and configure the
other router's BGP session as well. The local lab above supplies both ends when
you do not have another router.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer connection and session settings -->

## Initialize

Ze runs an SSH server on localhost for CLI access (`ze cli`, `ze show`, `ze signal`). This keeps the control plane authenticated even in multi-user environments. Initialize the folder that will hold the example config:

```bash
export ZE_CONFIG_DIR="$PWD"
./ze init
```

This prompts for username, password, SSH host (default `127.0.0.1`), port (default `2222`), and node name (default: hostname). Credentials are stored locally with bcrypt-hashed passwords. The host must be an IP address: `ze init` also writes the initial config a bare `ze start` reads, which opens with the SSH listener on that host and port, followed by the discovered interfaces, so `ze cli` reaches the daemon it starts. For scripting (later fields fall back to their defaults):
<!-- source: internal/plugins/init/main.go -- Run, defaultHost, defaultPort, bcrypt hashing, checkListenerEndpoint, writeInitialConfig -->

```bash
printf 'admin\nREPLACE_WITH_A_STRONG_PASSWORD\n' | ./ze init
```

The initial config holds every interface discovery finds, including the ones another
program owns, such as Docker's `docker0`. To decide one by one, run `./ze init --confirm`:
after the node name it asks about each interface, and writes only the ones you answer
`yes`. Only `yes`, `y`, `no` or `n` answers: an empty line or anything else asks
the same question again.
<!-- source: internal/plugins/init/main.go -- confirmInterfaces, readAnswer -->

Initialization creates a private `database/` tree in the selected folder.
Every directory under the store is 0700 and every frame file 0600, owned by the
caller. Running `ze init` a second time refuses either an existing tree or a
`database.zefs` seed. To reinitialize, use `--force`; this preserves the old tree
as `database.replaced-<stamp>` before publishing the fully seeded replacement.

```bash
./ze signal stop             # stop daemon first
./ze init --force            # prompts for confirmation, then backs up and reinitializes
```
<!-- source: internal/plugins/init/main.go -- forceFlag -->

`--force --yes` confirms replacement in a script. Replacement refuses while any
process owns the store, regardless of the selected SSH target. Ordinary startup
refuses an existing blob without converting it. The diagnostic names
`ze init --from <blob>`, which imports a local blob; the URL form is storage-2.
Appliance first boot already imports its seed. `ze init --seed` writes an
explicit blob artifact for appliance builders.
<!-- source: internal/plugins/init/main.go -- Run -->
<!-- source: internal/component/config/storage/open.go -- detect -->
<!-- source: cmd/ze/ze_core_autoinit.go -- gokrazyAutoInit -->

### Demo: Save your first router setting

We’ll set up ZeFS, where Ze stores its configuration. Then we’ll connect over Secure Shell (SSH), change how Ze displays a report and run it again to check the result.

[Download the asciicast recording](../../assets/demos/zefs-config.cast?v=efff51174e) · [Plain-text transcript](../../assets/demos/zefs-config.txt?v=f3fd9f09d3)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 2 minutes 24 seconds.

```console
$ ze init
username: admin
password: ***
host [127.0.0.1]: 
port [2222]: 
name [ze]: 
discovered 1 interface(s), wrote initial config
initialized /src/tmp/terminal-demos/state/zefs-config/config/database
$ ze config list
ze.conf
$ ze data check

$ ssh ze-demo 'show bgp | summary'

$ ssh ze-demo
ze> configure
ze# set environment cli format default table
ze# show | compare
ze# commit now
Session committed
ze# exit
ze> exit
$ ze cli -c 'show bgp | summary'
$ ze cli -c 'show bgp | summary | text'
$ ze cli -c 'show bgp | select router-id local-as peers-established'
$ ze cli -c 'show bgp | select router-id | fill alpha'
$ ze cli -c 'show bgp peer'
$ ze cli -c 'show bgp | raw' | head -14
$ ze cli -c 'show bgp | summary | raw' | ze pipe text

`ze init` asks for the operator account, the SSH address and port, and the instance name. The password is not echoed, and Enter accepts the default shown in brackets. The instance name defaults to the hostname, here `ze`, so Ze reads `ze.conf`, the configuration `ze init` writes. `ze init` creates `database.zefs`. The first BGP summary, `show bgp | summary`, uses the default text format. The SSH editor commits the format setting back to ZeFS, not to a second flat file, and the same operational command immediately uses the committed default. The last commands show the two ways to override that default, and they are different pipes. `| text` is Ze's own operator, inside the quoted command, and it wins over the committed setting. Then `| raw` on its own shows what every one of these renderings is made from: the payload as the daemon holds it, unrendered. The last command sends that same payload across a real shell pipe, and `ze pipe text` formats it on this side, which is how output captured earlier is formatted later. The command is `ze pipe` rather than `ze format` because the operator language also carries `match`, `count`, `first`, `last` and `resolve`, so `format` would name one clause of it. Every command answers with structured data, so `text`, `table`, `json`, `yaml` and `ndjson` all render the same payload. Two commands in the middle choose WHICH of that payload to read. `select` names the fields wanted, in the order wanted, and shows those alone. `fill` brings back the fields it did not name, and `alpha` orders them by field name. The peers are their own subject, so `show bgp peer` answers the per-peer rows without the totals beside them. Each command declares its own column order, so a table leads with the fields an operator reads first rather than with the alphabet.
```


## Minimal Config

Save as `example.conf`:

```ze
environment {
    ssh {
        enabled true;
        server local {
            ip 127.0.0.1;
            port 2222;
        }
    }
}

static {
    table default {
        route 172.16.0.0/24 {
            next {
                hop 10.0.0.1 {
                }
            }
        }
    }
}

redistribute {
    destination bgp {
        import static
    }
}

bgp {
    router-id 10.0.0.1
    session {
        asn {
            local 65000
        }
    }

    peer test-peer {
        connection {
            remote {
                ip 10.0.0.2
            }
            local {
                ip 10.0.0.1
            }
        }

        session {
            asn {
                local 65000
                remote 65001
            }
            family {
                ipv4/unicast {
                    prefix {
                        maximum 1000000
                    }
                }
            }
        }

        filter {
            export {
                final accept
            }
        }

        update {
            attribute {
                origin igp
                next-hop 10.0.0.1
            }
            nlri {
                ipv4/unicast add 192.168.1.0/24
            }
        }
    }
}
```

The `environment` block is the SSH listener `ze init` wrote into its own initial config,
on the endpoint it saved for the CLI. `ze start example.conf` reads this file instead of
that config, so the file carries the listener itself; without it the daemon starts no SSH
server and every `ze cli` command below is refused. Change both if you gave `ze init`
another host or port.
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment ssh enabled, default false -->

This advertises two prefixes to `test-peer`, one by each of the routes Ze gives you to get
a prefix into BGP:

- **Redistribution** (`172.16.0.0/24`): a `static` route pulled into BGP by the top-level
  `redistribute { destination bgp { import static } }` block. Every source protocol
  (`static`, `connected`, `kernel`, `ospf`, `isis`, ...) redistributes into any destination
  the same way -- this is how interface and interior-gateway routes reach your peers.
  <!-- source: internal/plugins/static/register.go -- registerStaticSources; internal/component/config/loader_redistribute.go -- ExtractRedistributeRules -->
- **Direct announcement** (`192.168.1.0/24`): a prefix declared inline on the peer in its
  `update {}` block, sent when the session establishes. The automatic End-of-RIB
  marker follows Ze's own routes and the separate peer-up registration barrier,
  not a plugin's session-ready route report (owner ruling, 2026-09-18).
  `behavior { manual-eor true }` suppresses that automatic marker, not the routes.
  <!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendInitialRoutes, the marker follows the routes the peer owns -->

The `filter { export { final accept } }` block is required: `test-peer` is an EBGP peer
(AS 65001), and with no export policy Ze sends an EBGP peer no routes at all (RFC 8212
Section 3), originated ones included. See [BGP policy](../bgp-policy/index.md).
<!-- source: internal/component/bgp/reactor/peer_session_factory.go -- newSession -->

> Advanced: a `process` binding attaches a plugin or your own external program to a peer (the
> ExaBGP-style event API), including making a peer RIB-backed so it stores and re-advertises
> received routes. It is not needed for the config above; see [Plugins](../plugins/index.md).

## Validate

```bash
./ze config validate example.conf
```
<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->

Expected output:

```
configuration valid: example.conf
```

## Start

```bash
./ze start example.conf
```
<!-- source: cmd/ze/ze_core_dispatch.go -- registerLocalCommands, "start" root handler; cmd/ze/ze_core_start.go -- cmdStart, startConfigPath -->

With no file, `ze start` uses the config the store names, and refuses with exit 1 if the store's instance name cannot be read; `ze doctor` checks the store.

The config path goes behind the `start` keyword. A bare `./ze example.conf` is rejected with `unknown command: example.conf` (exit 1); global flags such as `-d` are consumed before the keyword, so they stay ahead of it.

An explicit path selects the store in that file's folder, before
`ZE_CONFIG_DIR` or the default path. If neither a tree nor a seed exists there,
startup creates a private tree. Every explicit-file start reads the supplied file;
daemon commits update that file and stored history. Bare `ze start` uses the
stored active config instead. Keep `ZE_CONFIG_DIR` set in the second terminal so
CLI commands read the credentials from the same folder.

Ze logs to stderr. You should see something like:

```
level=INFO  msg="hub ready" subsystem=hub plugins=1 peers=1 listen=":179"
level=INFO  msg="peer connecting" subsystem=bgp.reactor peer=test-peer address=10.0.0.2
```

Silence means the default log level (`warn`) has nothing to report -- that's normal. To see all activity:

```bash
./ze -d start example.conf  # debug logging
```
<!-- source: cmd/ze/main.go -- "-d" debug flag sets ze.log=debug -->

## Verify

In another terminal:

```bash
# Check daemon is running
./ze status

# List peers
./ze cli -c "show bgp peer"

# Show one peer's details
./ze cli -c "show bgp peer test-peer"

# Watch live events (streams until Ctrl-C)
./ze cli -c "monitor event"
```
<!-- source: internal/component/cli/client/main.go -- Execute, StreamMonitor -->

## Test Without a Real Peer

Use the local two-peer lab above for route verification. Developers who only need
a protocol sink can start the repository's test peer through the `le` launcher:

```bash
# Terminal 1: start a sink peer (accepts sessions, replies keepalive)
./le test peer --mode sink --port 1179 --asn 65001
```
<!-- source: internal/test/cli/cmd_peer.go -- le test peer command -->

For this optional sink, copy the external-peer configuration to its own directory
and change its peer's `connection` block to dial `127.0.0.1:1179`:

```
        connection {
            remote {
                ip 127.0.0.1
                port 1179
            }
            local {
                ip 127.0.0.2
            }
        }
```

The sink's `--asn 65001` matches the peer's `session { asn { remote 65001 } }`.

**The two ends carry different addresses on purpose, even here.** One machine can
hold both, so a loopback demo is the one place a session can be written with one
address at each end, and BGP does not work that way: `next-hop self` then puts the
peer's OWN address on the wire, and Ze refuses to advertise that, because RFC 4271
Section 5.1.3 forbids telling a peer to reach a destination through itself. The
session still establishes, so the symptom is routes that never arrive rather than
an error. On Linux the whole 127.0.0.0/8 range is available; on macOS add the
alias once with `sudo ifconfig lo0 alias 127.0.0.2`, which `./le setup install` also
does. The refusal is `originatedNextHopIsPeerOwn`
(`internal/component/bgp/reactor/forward_next_hop.go`), and `precomputeNextHop`
(`internal/component/bgp/reactor/peer_forward_facts.go`) is what resolves
self next-hop rewriting (`next-hop:self` / `next-hop:auto`) to the local address.

The sink accepts whatever it is sent, so this demo works either way until you
announce a route; the address split is what keeps it working when you do.

## Stop

```bash
./ze signal stop             # graceful shutdown
./ze signal restart          # graceful restart (preserves routes via GR)
```
<!-- source: internal/plugins/signal/main.go -- Run -->

## Next Steps

- [Use Ze with an AI agent](../ai-agent/index.md) -- `ze create agent skill` sets Claude Code or Codex up to test Ze
- [Configuration](../configuration-model/index.md) -- peer groups, capabilities, static routes
- [Plugins](../plugins/index.md) -- RIB, route server, RPKI, graceful restart
- [CLI Reference](../cli/index.md) -- interactive CLI, route injection, monitoring
- [Logging](../logging/index.md) -- log levels, backends, per-subsystem tuning
- [Operations](../operations/index.md) -- SSH setup, signals, health checks, troubleshooting
- [Lifecycle](../lifecycle/index.md) -- configuration rollback, software updates, recovery order
- [Choose a deployment path](../ze-install/index.md#choose-a-deployment-path) -- a lasting installation, with its upgrade and removal steps
