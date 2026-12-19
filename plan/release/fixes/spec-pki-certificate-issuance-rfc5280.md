# Spec: pki-certificate-issuance-rfc5280

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | mgmt-security |
| Release reason | Ze issues certificates (the self-signed web certificate, the local CA leaf for the appliance and the web server) that break RFC 5280 MUSTs on the issuer side; vpn-endpoint reaches RFC 5280, and a non-conformant certificate is refused by strict validators |
| RFC gaps | RFC5280-4.1.2.4-1, RFC5280-4.2.1.6-8, RFC5280-4.2.1.6-9, RFC5280-4.2.1.6-11 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Close the RFC 5280 gaps the 2026-10-26 summary walk recorded for certificates
Ze ISSUES. Each is a defect in a shipped capability. Both were read at the
producer on 2026-12-07 and still hold; neither was run.

| Row | Producer | What is missing |
|-----|----------|-----------------|
| RFC5280-4.1.2.4-1 | `internal/core/selfcert/selfcert.go` `GenerateWebCertWithNames` | The template sets no Subject and the certificate is signed with itself as parent, so the issuer field is an empty DN. The pki CA names its issuer `CN=Ze Local CA` and is not affected |
| RFC5280-4.2.1.6-8, -9, -11 | `internal/component/pki/ca.go` `Root.IssueLeafFor`, `GenerateWebCertWithNames` | Every host that does not parse as an IP address becomes a dNSName SAN unchecked. Operator-typed names reach it from the appliance build config (`tls.cert-name`, `device.address`) and from `ze init --web-cert-name` |

RFC 5280 text, `standards/rfc/full/rfc5280.txt`:

- Section 4.1.2.4: "The issuer field MUST contain a non-empty distinguished name (DN)."
- Section 4.2.1.6: "The name MUST be in the "preferred name syntax", as specified by Section 3.5 of [RFC1034] and as modified by Section 2.1 of [RFC1123]."; "In addition, while the string " " is a legal domain name, subjectAltName extensions with a dNSName of " " MUST NOT be used."; "Unlike the subject field, conforming CAs MUST NOT issue certificates with subjectAltNames containing empty GeneralName fields."

Fix. Every self-signed certificate Ze writes names itself: its subject, and so
its issuer, is `CN=Ze Self-Signed Certificate`. Both issuers classify a host
through one function that answers "IP address", "DNS name" or a refusal, and
the refusal names the value and the rule it breaks. The two places an operator
types a DNS name refuse it there, before anything is written, with the field
or the flag named.

## Required Reading

- [ ] `ai/doors/core.md` - core leaves
  → Constraint: `internal/core/` imports no component. The host name check of `internal/component/config/system` cannot be called from `internal/core/selfcert`, so the shared label rule lives in core and the component reads it.
- [ ] `ai/doors/access-security.md` - PKI and its outside parties
  → Constraint: an external plugin process verifies the hub's TLS leaf against the local CA root, and every TLS client of web, API, looking glass, DoT and DoH receives these certificates. A name the issuers accept today and a client matches today MUST stay accepted.
- [ ] `ai/doors/appliance.md` - the build host tooling
  → Constraint: an instruction the appliance prints names the host driver (`kernelbuilder.HostDriver`), never `./ze appliance`. An image option is validated at the CLI and proven by a `.ci` through `ze appliance init`, not only at a helper.
- [ ] `docs/architecture/pki/pki-store.md`, `docs/architecture/pki/tls-listeners.md`, `docs/architecture/web-interface.md` - the configured store, the local CA, the listeners
  → Decision: the local CA issues leaves in process, at every start, to Ze components that name their own listener hosts. The self-signed generator serves `ze init`, the web listener with no stored pair, and the DNS server's ephemeral fallback.
- [ ] `standards/rfc/full/rfc1034.txt` Section 3.5, `standards/rfc/full/rfc1123.txt` Section 2.1, `standards/rfc/full/rfc1035.txt` Section 2.3.4
  → Constraint: RFC 1034: "<label> ::= <letter> [ [ <ldh-str> ] <let-dig> ]" and "Labels must be 63 characters or less." RFC 1123: "the restriction on the first character is relaxed to allow either a letter or a digit." RFC 1035: "names 255 octets or less".
- [ ] `standards/rfc/full/rfc5280.txt` Sections 4.1.2.6, 4.2.1.6 and 7.2
  → Constraint: Section 4.2.1.6: "the semantics of subject alternative names that include wildcard characters (e.g., as a placeholder for a set of names) are not addressed by this specification. Applications with specific requirements MAY use such names, but they must define the semantics."
  → Constraint: Section 7.2: "conforming implementations MUST convert internationalized domain names to the ASCII Compatible Encoding (ACE) format as specified in Section 4 of RFC 3490 before storage in the dNSName field."

## Current Behavior

**Source files read:**
- [ ] `internal/core/selfcert/selfcert.go` - `GenerateWebCertWithNames` builds a template with no Subject and passes it as its own parent. Its loop puts a host that parses as an IP address into the IP SANs and every other host into the DNS SANs. `WebCertHosts` appends the extra names as given.
- [ ] `internal/component/pki/ca.go` - `Root.IssueLeafFor` refuses an empty common name, a common name equal to the CA's, an empty host list and a non-positive validity. Its loop classifies hosts the same way as the self-signed generator, unchecked.
- [ ] `internal/appliance/ca.go` - `issueWebLeaf` passes `tls.cert-name` and `device.address`, when set, as extra names.
- [ ] `internal/appliance/config.go` - `applianceConfig.Validate` checks the identity name, the ports, the image and the TLS validity. It does not check `tls.cert-name` or `device.address`.
- [ ] `internal/plugins/init/main.go` - `--web-cert-name` goes to `GenerateWebCertWithNames` inside `runInitStore`, after the store was created and the initial config written.
- [ ] `internal/core/dnsserver/tlsmaterial.go` - `LoadTLSMaterial` calls `GenerateWebCertWithNames` with the listener addresses as extra names. `internal/core/dnsserver/secure.go` `ApplyWithSecure` builds that list from IP addresses only.
- [ ] `cmd/ze/hub/service_tls.go` - `listenerTLSMaterial` calls `LoadOrGenerateCert` with the listen address.
- [ ] `internal/component/plugin/acceptor.go` - `hubLeafHosts` passes the loopback host and the hub server's host when it is one specific host.
- [ ] `internal/component/plugin/server/managed_serve.go` - `managedLeafHosts` passes the host part of each managed listener address.
- [ ] `internal/test/fixture/plugin_fixture_09_shell.go` - a fixture generates a certificate for `127.0.0.1`.
- [ ] `internal/component/config/system/hostname.go` - `ValidateHostName` and `validateHostLabel` already judge a label by the RFC 1123 rule (letters, digits, hyphens, no hyphen first or last, 63 octets), for the kernel host name, with a 64-octet bound on the whole name.
- [ ] `internal/core/naming/validate.go` - `ValidateNodeName` judges a config node name. It is the core package that holds name syntax checks.
- [ ] `internal/core/selfcert/rfc5280_alt_name_only_test.go` - `TestRFC5280AltNameOnlyCertificateMarksTheExtensionCritical` asserts the self-signed certificate's subject is the empty sequence and its subjectAltName is critical. Its comment says that closing RFC5280-4.1.2.4-1 turns its first assertion red and that rows RFC5280-4.1.2.6-3, RFC5280-4.2.1.6-3 and RFC5280-4.2-5 then need re-judging.

**Where a DNS name can reach an issuer** (from a search of non-test Go sources for the callers of `GenerateWebCertWithNames`, `GenerateWebCertWithAddr`, `LoadOrGenerateCert`, `IssueLeaf`, `IssueLeafFor` and `WebCertHosts`; control: the search finds `internal/appliance/ca.go`, the known caller):

| Caller | Names it passes | Operator-typed DNS name possible |
|--------|-----------------|----------------------------------|
| `internal/appliance/ca.go` `issueWebLeaf` | `tls.cert-name`, `device.address`, the host of `ssh.host` when it is an IP address | yes: `tls.cert-name`, `device.address` |
| `internal/plugins/init/main.go` `runInitStore` | `--web-cert-name`, the host of `--web-cert` when it is an IP address | yes: `--web-cert-name` |
| `cmd/ze/hub/service_tls.go` `listenerTLSMaterial` | the host of the listen address when it is an IP address | no |
| `internal/core/dnsserver/tlsmaterial.go` `LoadTLSMaterial` | IP addresses | no |
| `internal/component/plugin/acceptor.go` `hubLeafHosts` | the loopback host and the hub server's `ip` leaf | the leaf's YANG type was not read; see A-2 |
| `internal/component/plugin/server/managed_serve.go` `managedLeafHosts` | the host part of each managed listener address | the address's YANG type was not read; see A-2 |
| `internal/test/fixture/plugin_fixture_09_shell.go` | `127.0.0.1` | no |

**Behavior to preserve:**
- Every name that is a valid DNS name is issued as it is today, with its case kept, and every IP address stays an IP SAN.
- A wildcard name such as `*.example.com` is issued. It is accepted today and TLS clients match it.
- The local CA root keeps `CN=Ze Local CA`, and a leaf keeps the common name its caller gave.
- `ValidateHostName` refuses and accepts the same names with the same messages.
- A stored certificate pair is loaded as it is (`LoadOrGenerateCert`).

**Behavior to change:**
- A self-signed certificate has an empty issuer.
- An empty, space-only or malformed name is issued as a dNSName.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Host name label rule | `internal/component/config/system/hostname.go` `validateHostLabel` | Judges one label by RFC 1123 for the kernel host name | extends: the label rule moves to `internal/core/naming`, where core can read it, and `ValidateHostName` calls it there. One rule, two readers, no second copy |
| Name syntax checks in core | `internal/core/naming/validate.go` `ValidateNodeName` | Judges a config node name | extends: the DNS name judge is a second function of that package |
| Host classification | `internal/core/selfcert/selfcert.go` `GenerateWebCertWithNames` and `internal/component/pki/ca.go` `Root.IssueLeafFor`, the two loops | Each decides "IP SAN or DNS SAN" with the same two lines | replaces: one function in `internal/core/selfcert` classifies a host, and both issuers call it |
| The set of web certificate hosts | `internal/core/selfcert/selfcert.go` `WebCertHosts` | The one declaration of the names a web certificate carries | does not apply a change: it still builds the list; the classification judges each entry |
| Leaf refusals with a named cause | `internal/component/pki/ca.go` `ErrIssueLeafNamesTheRoot`, `errIssueLeafNoHosts` | Sentinel errors a caller turns into a message naming the operator's field | extends: a refused DNS name is one more sentinel, carrying the value |
| Appliance config validation | `internal/appliance/config.go` `applianceConfig.Validate` | Refuses a bad field by name before a build | extends: it judges `tls.cert-name` and `device.address` |
| CA subject constant | `internal/component/pki/ca.go` `rootSubjectCN` | Names the generated root `Ze Local CA` | does not apply: the self-signed certificate gets a constant of its own in `internal/core/selfcert`, in the same style, because it is not a CA |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | refuse to start Looking Glass unless auth-mode | agrees | The fix touches no looking-glass start or authentication. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | Login form + session cookie (matching the web UI) | agrees | The fix touches no login. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | Gate the JSON API under the same per-user authentication as HTML pages | agrees | The fix touches no API route. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | Enforce each authenticated user's RBAC profile | agrees | The fix dispatches no command. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | is sent to the login page and returned to the page it asked for after login | agrees | The fix touches no HTTP answer. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | are both named `secret` on every surface with an `auth-mode` leaf | agrees | The fix names no authentication mode. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | The looking glass is a public service that needs neither TLS nor authentication | agrees | The fix changes what a self-signed certificate holds, not when a listener uses TLS. |
| `docs/architecture/web-interface.md` | Design decisions | `internal/core/selfcert` | The RFC 8522 API follows the same rule as the rest of the looking glass | agrees | The fix changes no transport rule. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/core/selfcert`, `internal/component/pki` | The looking glass may serve plain HTTP, because what it publishes is public | agrees | The fix changes what a certificate holds, not which protocol a listener serves. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/core/selfcert`, `internal/component/pki` | The web and looking glass use the shared `listenerTLSMaterial` precedence | agrees | `listenerTLSMaterial` keeps its precedence. The self-signed pair it generates gains a subject. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/core/selfcert`, `internal/component/pki` | A certificate that cannot be presented never stops ze from starting | agrees | The names an issuer gets at a daemon start are `localhost`, loopback and listener IP addresses, which the judge accepts, so the new refusal stops no start (R-5, A-2). A named certificate is still never replaced by a self-signed one. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/core/selfcert`, `internal/component/pki` | In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener | agrees | The fix changes no transport rule. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/naming` | we should use/store the hash of the yang we pre-compiled | agrees | The fix changes no YANG and no schema cache. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/naming` | A fresh download generates the built-in YANG cache on its first build | agrees | The fix adds no generated file. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/naming` | The interactive CLI and config editor follow shell key conventions | agrees | The fix touches no editor key. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | A commit fails when it configures a feature that programs only the Linux kernel | agrees | The fix adds no configuration and no data-plane feature. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | by one verdict that is the same at each | agrees | The fix adds no commit verdict. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | The VPP firewall verifier, not a YANG annotation, decides | agrees | The fix touches no firewall code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | Every data-plane selector names the plane it programs | agrees | The fix adds no selector. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | BGP egress next-hop rewriting belongs exclusively in the export filter chain | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | are BGP engine steps compiled into `policychain.Chain` | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | use standard last-write-wins folding | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | support both IPv4 (attr 3) and IPv6/MP_REACH | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | applies only to forwarded routes and preserves the originator-chosen next hop | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | is published through one queryable implied-filter seam | agrees | The fix inserts no filter. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | Ze always starts. The configuration of one service never makes `ze start` exit | agrees | The refusals an operator meets are in `ze init` and the appliance build, which are commands and not a daemon start. At a start the issuers get loopback and IP hosts, which the judge accepts (R-5). |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | is superseded for the start: ze starts, that feature stays off | agrees | The fix adds no start-time refusal. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | hold for the additional services only | agrees | The fix changes no service's boot class. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | ze keeps only the management plane running | agrees | The fix changes no plugin start or failure path. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | reaches the peers without the reactor lock `r.mu` | agrees | The fix touches no reactor code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | An incomplete BGP peer definition, an undecodable peer family | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | An accepted configuration commit retries every BGP neighbour | agrees | The fix touches no BGP code. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | are leaf-lists, so the config editor adds, removes and places one member at a time | agrees | The fix touches no firewall configuration. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` | agrees | The fix touches no route path. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/pki` | The proposed alarm defaults apply together | agrees | The fix touches no fleet alarm. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/pki` | Thomas chose the following rule for Resource high at reconnect | agrees | The fix touches no fleet alarm. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/pki` | When a critical alarm becomes visible again after its cause clears | agrees | The fix touches no fleet alarm. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/pki` | For Force complete on a staged rollout | agrees | The fix touches no rollout. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/pki` | The post-release device page offers the same authorized alarm rows | agrees | The fix touches no fleet page. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/pki` | Do not build the fleet interface in ze by default | agrees | The fix changes no build tag and links no fleet package. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | Every engine operation names the message it carries or `none` with a reason | agrees | The fix adds no engine operation. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | Engine-to-plugin event delivery never drops events on queue overflow | agrees | The fix touches no event delivery. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | a plugin that only an optional dependency edge loads | agrees | The fix adds no plugin dependency. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/pki`, `internal/component/config/system` | mints one internal, non-wire boolean grant | agrees | The fix adds no grant. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/pki`, `internal/plugins/init` | installs it on the running listener at that reload | agrees | A managed listener's leaf is issued as today for the hosts it has today; the fix changes no reload path. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/pki`, `internal/plugins/init` | An authorized operator can commit the first or a later version of a declared device | agrees | The fix touches no fleet surface. |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config/system` | A Ze release is named by calendar version with a two-digit year | agrees | The fix names no release. In that package it changes only where the host label rule is read from. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/system` | The short form at the edge of the tree is a screen display only | agrees | The fix prints no configuration. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/system` | A list the printer groups into one multi-entry block prints its entry on the list's own line | agrees | The fix prints no configuration. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/system` | A validation hint whose line is the line that opens a context | agrees | The fix adds no validation hint; the host name check keeps its messages. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/system` | A deactivated list entry never shares its key with another entry of the same list | agrees | The fix reads no configuration list. |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config/system` | The automatic update is for Linux only | agrees | The fix touches no update backend. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | run on a disk that already holds a finished Ze install, updates it | agrees | The fix touches no installer. It refuses a bad name in the build config before a build. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | The ext4 format of the persistent partition carries metadata checksums | agrees | The fix formats nothing. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | installs the A/B layout: a boot partition, two root slots and one shared persistent partition | agrees | The fix changes no layout. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | An installer never reformats the persistent partition without telling the operator first | agrees | The fix adds no install option and no reformat. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write | agrees | The fix writes and grows no partition table. |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `internal/appliance` | it warns and still starts VPP | agrees | The fix touches no VPP check. |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/init` | `ze init` claims every discovered device by default | agrees | The fix changes no device discovery. It refuses a bad `--web-cert-name` before `ze init` starts its work. |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/init` | `ze init --confirm` takes only an explicit answer | agrees | The name check runs while the flags are parsed, before any question is asked, and changes no answer handling. |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/init` | no `request interface` mutation command | agrees | The fix adds no command. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/plugins/init` | Configuration restore uses the active saved filter records in an existing backup | agrees | The fix touches no restore. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/plugins/init` | During a live configuration restore, stage the selected configuration with its filter inputs | agrees | The fix touches no restore. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/plugins/init` | Keep the BGP graceful-restart marker beside the database | agrees | The fix writes nothing beside the database. A refused `ze init` leaves the store directory as it was. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | An install of Ze that is not a package lives under /usr/local | agrees | The fix changes no install layout. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | The launcher runs the latest installed version | agrees | The fix touches no launcher. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | The systemd unit that ze install systemd writes runs the launcher | agrees | The fix writes no unit. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | Old versions are kept: installing a version removes no other | agrees | The fix installs and removes nothing. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | The version commands take the spelling the CLI grammar requires | agrees | The fix adds no command and no flag. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | There is no install.sh | agrees | The fix adds no script. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | Ze does not require root to run | agrees | The fix needs no privilege. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | A first-release version directory holds ze alone | agrees | The fix adds no file to a version directory. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/plugins/init` | emits the root-privileged kernel-module loading pre-step | agrees | The fix writes no unit and loads no module. |

## Data Flow

### Entry Point
- `ze init --web-cert-name <name>` and `--web-cert <addr>`.
- The appliance build config: `tls.cert-name`, `device.address`.
- A daemon start that issues a hub leaf, a managed-listener leaf, a web certificate with no stored pair, or the DNS server's ephemeral certificate.

### Transformation Path
1. The entry point that holds an operator-typed name judges it with the DNS name judge and refuses it with its field or flag named. `ze init` does this while it parses its flags, before it creates or changes the store. The appliance does it in `Validate`.
2. The issuer builds its host list (`WebCertHosts`, or the caller's list).
3. The issuer classifies each host: an IP address is an IP SAN; a name the judge accepts is a DNS SAN; any other value stops the issuance with an error that carries the value and the rule. No key is generated for a refused request.
4. The self-signed generator sets the subject to the constant name, so the certificate it signs with itself carries that name as issuer.
5. `x509.CreateCertificate` encodes the certificate, as today.

### The DNS name judge

| Rule | Source |
|------|--------|
| The name is not empty | RFC 5280 Section 4.2.1.6, no empty GeneralName |
| The name is not `" "` | RFC 5280 Section 4.2.1.6 |
| The name is one or more labels separated by single dots, with no dot first or last | RFC 1034 Section 3.5, `<subdomain> ::= <label> \| <subdomain> "." <label>` |
| A label holds ASCII letters, digits and hyphens, starts with a letter or a digit and ends with a letter or a digit | RFC 1034 Section 3.5 and RFC 1123 Section 2.1 |
| A label is 63 octets or less | RFC 1034 Section 3.5 |
| The name is 253 octets or less, which is 255 octets in wire form | RFC 1035 Section 2.3.4 |
| The first label alone may be `*` | RFC 5280 Section 4.2.1.6 lets an application use a wildcard name. Ze issues one today, and a fix does not remove it (`ai/rules/rfc-compliance.md`) |

A name with a character outside ASCII is refused, and the message says to
write its A-label form (`xn--...`), which is the form RFC 5280 Section 7.2
stores. The judge converts nothing.

### Message contract

| Where | Example input | Message says |
|-------|---------------|--------------|
| `ze init` | `--web-cert-name "my_router.lan"` | `--web-cert-name "my_router.lan"` is not a DNS name; it has `_` in the label `my_router`, and a label holds only letters, digits and hyphens; run it again with a name such as `router.example.com` |
| Appliance config | `"cert-name": " "` | `tls.cert-name " "` is not a DNS name, with the rule it breaks; set it to a name such as `router.local` in the file given to the host driver's `appliance init --config` |
| An issuer called with a bad host by Ze's own code | a caller bug | the issuer's error with the value and the rule, wrapped by the caller as today |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator input to entry point | flag string, JSON field | No |
| Entry point to issuer | host list of strings | No |
| Issuer to `crypto/x509` | certificate template | No |

### Integration Points
- `internal/core/naming`: the label rule and the DNS name judge.
- `internal/core/selfcert`: the host classification, the subject constant.
- `internal/component/pki` `Root.IssueLeafFor`: calls the classification.
- `internal/component/config/system` `ValidateHostName`: reads the label rule from core.
- `internal/appliance` `applianceConfig.Validate` and `internal/plugins/init` flag parsing: call the judge.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | OpenSSL in strict mode refuses a certificate with an empty issuer and accepts one with a named issuer | Not read: no OpenSSL source is in the checkout | Before the interop check is written, read the strict-mode issuer check in `crypto/x509/x509_vfy.c` at the version the lab image runs and name the function in the scenario. If OpenSSL does not refuse it, the scenario asserts the issuer line of `openssl x509 -noout -issuer` instead | unvalidated |
| A-2 | No YANG config leaf feeds a DNS name to an issuer: the hub server host comes from a leaf named `ip`, and the managed listener addresses are IP literals | `extractHubServerConfig` reads the `ip` leaf; the YANG type of that leaf and of the managed listener address was not read | Read both leaf types. If one accepts a host name, its commit-time validation calls the DNS name judge, and that leaf's package joins `## Subsystems changed` | unvalidated |
| A-3 | No test or fixture in the tree issues a certificate for a name the judge refuses | Not searched | The scoped tests of the changed packages and `./le test functional managed` show it. A fixture with such a name is corrected in the same work | unvalidated |
| R-1 | A stored appliance config already holds a name the new check refuses | The appliance build refuses the config | The refusal names the field, the value and the file to edit (`ai/rules/user-facing-errors.md`) | open |
| R-2 | A self-signed pair stored before the fix keeps its empty issuer, because a stored pair is loaded as it is | A strict client still refuses that listener | Ze is pre-release and converts no stored state (`ai/META-DECISIONS.md`, "Ze is pre-release"). The web certificate page says how to generate a new pair | open |
| R-3 | A client that pinned "empty subject, critical subjectAltName" | None known in the tree except the tagged test | The test is rewritten through `ze-test-judge`. With a named subject, `crypto/x509` writes the extension non-critical, which RFC 5280 Section 4.2.1.6 recommends | open |
| R-4 | Moving the label rule changes a kernel host name message | `ValidateHostName` tests and the `.ci` tests that assert its text | The moved rule returns the same texts; the existing tests pass unchanged (AC-6) | open |
| R-5 | A refusal at issuance stops a daemon service at start | `docs/architecture/pki/tls-listeners.md`, the decision that a certificate never stops ze from starting | No operator-typed DNS name reaches an issuer at daemon start (the caller table, A-2). The refusals an operator meets are in `ze init` and the appliance build, which are commands | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze init --web-cert-name " "` | → | flag check, DNS name judge | `test/managed/init-web-cert-name-refused.ci` |
| `ze init --web-cert-name router.example.com` | → | self-signed generator, subject | `test/managed/init-web-cert-names-its-issuer.ci` |
| `appliance init` with a bad `tls.cert-name` | → | `applianceConfig.Validate` | `test/appliance/init-cert-name-refused.ci` |
| `Root.IssueLeafFor` with a bad host | → | host classification | `TestRFC5280Section4216DNSNameSyntax` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Any self-signed certificate Ze generates: `ze init --web-cert`, a web listener with no stored pair, the DNS server's fallback | Subject and issuer are both `CN=Ze Self-Signed Certificate`, and the subjectAltName holds every listener name. Survivor: the local CA root keeps `CN=Ze Local CA` and its leaves keep their callers' common names, because they are not self-signed leaves |
| AC-2 | Hosts `router.example.com`, `Router-1.local`, `xn--mnchen-3ya.de`, `*.example.com`, `192.0.2.7`, `2001:db8::1`, through both issuers | Each DNS name is a dNSName exactly as typed, and each address is an iPAddress. Survivor: all of them, because each is in the preferred name syntax or is an address |
| AC-3 | Hosts `""`, `" "`, `my_router.lan`, `-a.example`, `a-.example`, `a..b`, `.a`, `a.`, a label of 64 octets, a name of 254 octets, `münchen.de`, `a.*.b`, `*a.example`, through both issuers | Each is refused before a key is generated, and the error carries the value and the rule it breaks. Survivor: a label of 63 octets and a name of 253 octets are issued, the last valid sizes |
| AC-4 | `ze init --web-cert-name` with a name of AC-3 | Exit code not 0, the message of the contract table, and the store directory is unchanged: not created, or left as it was. Survivor: with a valid name `ze init` behaves as today |
| AC-5 | An appliance config whose `tls.cert-name` or `device.address` is a name of AC-3 | `Validate` refuses it and names the field, the value, the rule and the file to edit. Survivor: an empty field means unset and is accepted; `device.address` as an IP literal is accepted |
| AC-6 | The kernel host name check | Every existing `ValidateHostName` test passes unchanged, with the same message texts. Survivor: none changes |
| AC-7 | The RFC summary and its tests | `standards/rfc/short/rfc5280.md` loses the four `{gap}` annotations. Each of the four rows has a positive and a negative tagged test with a discrimination record. Rows RFC5280-4.1.2.6-3, RFC5280-4.2.1.6-3 and RFC5280-4.2-5 are re-judged, and `TestRFC5280AltNameOnlyCertificateMarksTheExtensionCritical` is changed through `ze-test-judge`. The two journal rows this spec owns are closed |
| AC-8 | The pages | The page that documents the web certificate states the subject of a self-signed certificate, the names it accepts, and how to generate a new pair. Survivor: the pages about the configured store and the local CA change only where they describe host names |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRFC5280Section4124SelfSignedIssuerNonEmpty` (`selfcert`) | AC-1; red today: the issuer is the empty sequence | |
| `TestRFC5280Section4216DNSNameSyntax` (`pki`) | AC-2 and AC-3 through `Root.IssueLeafFor`; red today: the bad names are issued | |
| `TestRFC5280Section4216SelfSignedDNSNameSyntax` (`selfcert`) | AC-2 and AC-3 through `GenerateWebCertWithNames` | |
| `TestDNSNamePreferredSyntax` (`naming`) | Every row of the judge's rule table, with the boundary sizes | |
| `TestSelfSignedCertificateVerifiesItsNames` (`selfcert`) | AC-1: `crypto/x509` verification of the certificate against itself as root succeeds for a listener name | |
| `TestApplianceConfigRefusesBadCertName` (`appliance`) | AC-5 | |
| `TestInitRefusesBadWebCertNameBeforeTheStore` (`init`) | AC-4, at the function the command calls | |
| The existing `ValidateHostName` tests (`config/system`) | AC-6, green before and after | |
| `TestRFC5280AltNameOnlyCertificateMarksTheExtensionCritical` (`selfcert`, changed) | AC-7: what the three re-judged rows still prove | |

Each tagged unit carries a discrimination record, taken in the same commit as
the code.

### Boundary Tests
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Label length, octets | 1 to 63 | 63 | 0 (empty label) | 64 |
| Name length, octets | 1 to 253 | 253 | 0 (empty name) | 254 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `init-web-cert-name-refused` | `test/managed/init-web-cert-name-refused.ci` | `ze init --web-cert-name " "` fails with the message and leaves no store | |
| `init-web-cert-names-its-issuer` | `test/managed/init-web-cert-names-its-issuer.ci` | `ze init --web-cert-name router.example.com` writes a certificate whose issuer is `CN=Ze Self-Signed Certificate` | |
| `init-cert-name-refused` | `test/appliance/init-cert-name-refused.ci` | `appliance init --config` with `"cert-name": "my_router.lan"` fails and names `tls.cert-name` | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `tls-self-signed-certificate-openssl` | `test/interop/scenarios/` | OpenSSL, as the validating implementation | A certificate `ze init` wrote verifies under OpenSSL's strict checks with itself as trust anchor, for the name it was issued for. Red before the fix: the empty issuer (A-1) | |

## Subsystems changed
- `internal/core/naming` - the host label rule and the DNS name judge
- `internal/core/selfcert` - the host classification both issuers call; the subject of a self-signed certificate
- `internal/component/pki` - `Root.IssueLeafFor` classifies hosts through `selfcert`
- `internal/component/config/system` - `ValidateHostName` reads the label rule from `internal/core/naming`
- `internal/appliance` - `applianceConfig.Validate` judges `tls.cert-name` and `device.address`
- `internal/plugins/init` - `--web-cert-name` is judged while the flags are parsed

### Integration Checklist
- [ ] Applicable surfaces checked. YANG schema and validators: N-A unless A-2 finds a leaf. CLI grammar, completion: N-A, no flag or command is added. Env var: N-A. Doctor check: N-A, no runtime dependency; the refusals are at command time. Prometheus counter: N-A.

### Documentation Update Checklist
- [ ] The web certificate section of `docs/architecture/web-interface.md` and the pages `./le spec citation anchors spec plan/release/fixes/spec-pki-certificate-issuance-rfc5280.md` lists for the changed files: the self-signed subject, the accepted names, how to generate a new pair.
- [ ] `standards/rfc/short/rfc5280.md`: the four gap rows and the three re-judged rows.
- [ ] `plan/journal/library-default-left-in-place.md`: the two rows of 2026-10-26.

## Design presentation

### What changes
- A self-signed certificate names itself as subject and issuer, and no certificate Ze issues carries a DNS name that is empty, a space, or outside the preferred name syntax.

### Before and after
- **Before:** `ze init --web-cert 192.0.2.7:443` writes a certificate, and `openssl x509 -noout -issuer` prints `issuer=` with nothing after it.
- **After:** the same command prints `issuer=CN=Ze Self-Signed Certificate`.
- **Before:** `ze init --web-cert-name "my_router.lan"` succeeds and writes a certificate with the dNSName `my_router.lan`.
- **After:** it stops before it writes anything and says that `--web-cert-name "my_router.lan"` is not a DNS name, that `_` is not allowed in the label `my_router`, and to run it again with a name such as `router.example.com`.
- **Before and after, unchanged:** `ze init --web-cert-name router.example.com` and `--web-cert-name "*.example.com"` write a certificate with that dNSName.

### Alternatives set aside
- Keep the self-signed subject empty and write only an issuer. A certificate whose issuer differs from its subject is not self-issued, so a client that trusts the certificate file as its own anchor no longer builds a path to it.
- Issue every web certificate from the local CA and delete the self-signed generator. It is a correct design and a far larger change: `ze init`, the web listener and the DNS server would each need a root store. The defect is two missing checks.
- Check names only at the two entry points. Ze's own callers would still reach the issuers unchecked, and Section 4.2.1.6 binds the CA.
- Copy the label rule into `internal/core/selfcert`. The rule would then be declared twice, in the host name check and in the certificate check.

### Documents departed from
none

### Choices for Thomas
- **A ruling the RFC proof gate needs.** Rows RFC5280-4.1.2.6-3, RFC5280-4.2.1.6-3 and RFC5280-4.2-5 are proven today by the one certificate Ze writes with an empty subject. Section 4.1.2.4 forbids that certificate's empty issuer, so after the fix Ze writes no certificate whose only identity is an alternative name, and the three rows lose the positive proof they have. `checkCoverageRatchet` accepts a lost proof only when the owner ruled it (`docs/contributing/rfc-conformance-gates.md`, "Proof is monotonic").
  - Option (a): rule the loss. `openssl x509 -noout -issuer` on a new web certificate prints `issuer=CN=Ze Self-Signed Certificate`, and the three rows say Ze issues no alternative-name-only certificate.
  - Option (b): keep the empty subject. The same command prints `issuer=`, RFC5280-4.1.2.4-1 stays a gap, and a strict validator keeps refusing the certificate.
  - Recommendation: (a). Section 4.1.2.4 is unconditional, and the three rows are conditional on a kind of certificate Ze has no need to issue.

## Implementation Steps

1. **Phase: Fix and prove** -- write the failing tests of the TDD plan; move the label rule to `internal/core/naming` and add the DNS name judge; add the host classification and the subject constant in `internal/core/selfcert`; call the classification from `Root.IssueLeafFor`; judge the two operator inputs; settle A-2; edit the RFC summary rows, the pages and the two journal rows. The tagged-test change goes through `ze-test-judge`. The main thread runs the scoped tests, the lint, `./le rfc record` for each tagged unit and `./le rfc check`. The interop scenario is written after A-1 is settled.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `library-default-left-in-place.md` | 2026-10-26 | `GenerateWebCertWithNames` self-signed issuer is an empty DN |
| `library-default-left-in-place.md` | 2026-10-26 | `IssueLeafFor` and selfcert issue unchecked DNS SANs |

## RFC Documentation (Scope: protocol)

Add `// RFC 5280 Section X.Y: "<quoted requirement>"` above the subject
constant's use and above each rule of the DNS name judge, with the RFC 1034,
RFC 1123 and RFC 1035 sentences the rule table cites.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 5280 Section 4.1.2.4 | Every self-signed certificate Ze generates has a non-empty issuer | none: no option sets the subject | `TestRFC5280Section4124SelfSignedIssuerNonEmpty` | N-A |
| RFC 5280 Section 4.2.1.6 | Both issuers refuse an empty, space-only or malformed dNSName | A wildcard first label, which Section 4.2.1.6 allows an application to use and Ze issues today | `TestRFC5280Section4216DNSNameSyntax`, `TestRFC5280Section4216SelfSignedDNSNameSyntax` | The `*.example.com` case of the same tests |

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | ab1b1789a4 |
| Verdict | CURRENT |
| Evidence | `GenerateWebCertWithNames` still builds a template with no Subject and signs it with itself |
| Evidence | Both issuers still put every host that is not an IP address into the DNS SANs unchecked |
| Evidence | `standards/rfc/short/rfc5280.md` still carries the four `{gap}` rows; the paths the skeleton cited under `rfc/` are now under `standards/rfc/` |

## Review Gate

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Fixes applied

### Run 2+ (re-runs until clean)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path <dir>/` and `./le go lint run scope "<dir>"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
