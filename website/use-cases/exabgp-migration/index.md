# ExaBGP Migration

Ze provides tools for converting ExaBGP configurations and running existing ExaBGP plugins with Ze as the BGP engine.
<!-- source: internal/plugins/exabgp/main.go -- Run; internal/exabgp/migration/ -- config conversion; internal/exabgp/bridge/ -- plugin bridge -->

**RFC completion:** the [BGP core coverage page](../../quality/rfc-compliance/profiles/bgp-core/) shows which requirements have passed the recorded test checks for this use case.

## Config Migration

Convert an ExaBGP configuration file to Ze-native format:

```bash
ze exabgp migrate exabgp.conf > ze.conf
ze config validate ze.conf              # Validate the result
```

### What Gets Converted

| ExaBGP | Ze |
|--------|-----|
| `neighbor <ip> { ... }` | `peer peer-1 { connection { remote { ip <ip>; } } ... }` |
| `local-as`, `peer-as` | `session { asn { local ... } }` / `session { asn { remote ... } }` |
| `router-id` | `session { router-id ... }` (same keyword, moved under `session`) |
| `family { ... }` | `session { family { ... } }` |
| `capability { ... }` | `session { capability { ... } }` |
| `static { route ... }` | Static route config or update commands |
| Template inheritance | Group-based inheritance |
<!-- source: internal/exabgp/migration/migrate.go -- MigrateFromExaBGPWithOptions, migrateSingleNeighbor, migrateCapability, expandInheritance -->

The converter derives a peer name from the neighbour description when possible
and otherwise assigns a name such as `peer-1`. The address goes under
`connection remote ip` in either case.
<!-- source: internal/exabgp/migration/migrate.go -- derivePeerName, uniquePeerName -->

### Limitations

- Complex ExaBGP features (watchdog groups, split configurations) may need manual adjustment
- Process scripts need the compatibility bridge (see below)
- Migration is one-time; the output is Ze-native config

## Plugin Compatibility Bridge

Replace `/path/to/my-plugin.py` with your executable script and make sure
`ze` is on the command path before validating the bridge configuration.

```ze
bus {
    endpoint my-exabgp-plugin {
        external {
            run "ze exabgp plugin --family ipv4/unicast --encoder json /path/to/my-plugin.py";
        }
        encoding json;
        receive {
            allow [ bgp:update bgp:state ];
            from  [ /bgp/peer/upstream1 ];
        }
        send {
            to [ /bgp/peer/upstream1 ];
        }
    }
}

bgp {
    router-id 10.0.0.2;
    session { asn { local 65000; } }
    filter {
        import { final accept; }
        export { final accept; }
    }

    peer upstream1 {
        connection {
            remote { ip 10.0.0.1; }
            local { ip 10.0.0.2; }
        }
        session {
            asn { remote 65001; }
            family {
                ipv4/unicast {
                    prefix { maximum 10000; }
                }
            }
        }
    }
}
```

### How It Works

The bridge translates bidirectionally:

| Direction | From | To |
|-----------|------|----|
| Events (to plugin) | Ze JSON events | ExaBGP JSON format |
| Commands (from plugin) | ExaBGP text commands | Ze command format |

<!-- source: internal/exabgp/bridge/bridge_event.go -- zebgpToExabgpJSON -->
<!-- source: internal/exabgp/bridge/bridge_command.go -- TranslateLine -->

When Ze's process manager launches the bridge, the bridge detects `ZE_PLUGIN_HUB_TOKEN` and
connects back via TLS using the SDK. The SDK handles the 5-stage startup protocol
and MuxConn multiplexing automatically. In standalone mode (no env var), the bridge
uses stdin/stdout with inline MuxConn framing.

The bridge takes the lines a script writes in batches. It hands Ze the commands
of a batch, then sends one `request peer <selector> flush` for each peer
selector its route commands address. It waits until those peers' forward pools
drain, and only then answers the script.
<!-- source: internal/exabgp/bridge/bridge_lines.go -- ScriptLines.Batch, ScriptLines.dispatch -->
<!-- source: internal/exabgp/bridge/bridge_batch.go -- BatchSelectors -->
<!-- source: internal/exabgp/bridge/bridge_muxconn.go -- formatFlushRequest -->

<!-- source: internal/plugins/exabgp/main_sdk.go -- runSDKMode TLS connect-back -->

### Bridge Flags

| Flag | Description |
|------|-------------|
| `--family <family>` | Specify at least one address family. Repeat the flag for each additional family. |
| `--encoder <format>` | The script receives `text` by default. Use `json` for the examples on this page. |
| `--route-refresh` | Enable route refresh capability |
| `--add-path <mode>` | ADD-PATH mode: `receive`, `send`, or `both` |
<!-- source: internal/plugins/exabgp/main.go -- cmdPlugin flags -->

Example with flags:

```
run "ze exabgp plugin --family ipv4/unicast --family ipv6/unicast --encoder json /path/to/plugin.py"
```

### Automatic Prefix Defaults

The migration tool adds `prefix { maximum 10000; }` to every converted address family. Ze requires per-family prefix limits (RFC 4486), and ExaBGP configs do not have them. The default of 10,000 is a conservative starting point; adjust per-peer based on expected route counts. For a peer that sends a full IPv4 table, use about 1,300,000: the table held [1,083,585 routes on 10 October 2026](https://seclists.org/nanog/2026/Oct/13).
<!-- source: internal/exabgp/migration/migrate_family.go -- convertFamilyToList -->

## Migration Workflow

1. **Convert config:** `ze exabgp migrate old.conf > new.conf`
2. **Review prefix limits:** Check `prefix { maximum ... }` values match expected route counts
3. **Validate:** `ze config validate new.conf`
4. **Bridge plugins:** Update `run` directives to use `ze exabgp plugin` with a `--family` for each address family
5. **Test:** Run Ze with the new config and verify sessions establish
6. **Port plugins:** Gradually rewrite plugins to use the Ze SDK directly

## Worked migration

Consider an ExaBGP process that receives updates from two transit sessions and
writes route commands to stdout:

```text
process inject-routes {
    run python3 /opt/scripts/inject.py;
    encoder json;
}

neighbor 10.0.0.1 {
    description "transit-a";
    router-id 10.0.0.2;
    local-address 10.0.0.2;
    local-as 65000;
    peer-as 65001;
    api {
        processes [ inject-routes ];
        receive {
            parsed;
            update;
        }
    }
}

neighbor 10.0.1.1 {
    description "transit-b";
    router-id 10.0.0.2;
    local-address 10.0.1.2;
    local-as 65000;
    peer-as 65002;
    api {
        processes [ inject-routes ];
        receive {
            parsed;
            update;
        }
    }
}
```

Convert the complete configuration, retain the original as a read-only
reference, and validate the generated Ze file:

```bash
cp exabgp.conf exabgp.conf.before-ze
ze exabgp migrate exabgp.conf > ze.conf
ze config validate ze.conf
```

Review the generated file before starting. In particular:

1. Give each peer a stable, meaningful name.
2. Confirm every local and remote address and ASN.
3. Adjust the generated per-family prefix maximum. The migration default is a
   starting point, not a full-table recommendation.
4. Confirm which peers bind the converted process.
5. Review static announcements and next-hop handling.
6. Remove capabilities that the remote peer should not negotiate.

Add this external endpoint to the converted configuration. Supply the installed
script path and check the peer paths against the generated file. A peer in a
group has a path such as `/bgp/group/default/peer/peer-1`. The excerpt below
assumes two peers directly under `bgp`.

```ze-exabgp
bus {
    endpoint inject-routes {
        external {
            run "ze exabgp plugin --family ipv4/unicast --encoder json python3 /opt/scripts/inject.py";
        }
        encoding json;
        receive {
            from [ /bgp/peer/transit-a /bgp/peer/transit-b ];
        }
        send {
            to [ /bgp/peer/transit-a /bgp/peer/transit-b ];
        }
    }
}
```

Scope the endpoint with `receive > from` and `send > to` to the peers whose
events it should see and announce toward. The translator keeps the ExaBGP JSON
and text-command contract at the script boundary while Ze uses its native
message bus internally.

Start Ze and verify each boundary rather than treating an Established session
as sufficient proof:

```console
ze start ze.conf
ze cli -c "show bgp peer"
ze cli -c "show bgp peer | limit name transit-a"
ze cli -c "show rib bgp | status"
ze cli -c "show warnings"
ze cli -c "show errors"
```

Trigger one representative announcement and withdrawal through the existing
script. Confirm the route appears in the expected peer's outbound RIB, reaches
the adjacent router, and disappears after withdrawal.

### Cutover checklist

- The converted configuration validates.
- Every intended address family and capability is negotiated.
- Received and advertised prefix counts match the old deployment.
- Existing process scripts receive the events they depend on.
- Announcements, withdrawals, and watchdog actions behave as before.
- Warnings, errors, and operational reports contain no unexpected entries.
- The old ExaBGP configuration and binary remain available for rollback during
  the first maintenance window.

Port scripts to the native SDK one at a time after the bridge deployment is
stable. This avoids combining a routing-engine migration with an application
rewrite.

## When to Port Plugins

The compatibility bridge adds translation overhead. Consider porting to native Ze plugins when:
- You need access to Ze-specific features (RPKI events, cache commands, commit workflow)
- Performance matters (native plugins skip the translation layer)
- You want to use the Go SDK for direct in-process execution
<!-- source: internal/exabgp/bridge/ -- bidirectional translation; internal/exabgp/migration/ -- config converter -->
