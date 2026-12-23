# Image server

The image server publishes what a bare-metal install needs over HTTP: gokrazy
disk images, installer boot files, the iPXE boot script, and a pre-provisioned
ZeFS database.

<!-- source: internal/plugins/imageserver/register.go -- plugin registration and listener lifecycle -->
<!-- source: internal/plugins/imageserver/handler.go -- newMux, serveImage, serveBoot, serveBootIPXE, serveZefs -->
<!-- source: internal/plugins/imageserver/config.go -- config parsing and verification -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| An enabled image server names the interfaces it listens on, one or several, and Ze refuses the configuration when it names none. Asked whether Ze should refuse to start the image server until an install interface or a list of allowed addresses is configured, Thomas answered: "yes we should force it to be explicit for security, as a rule of thumb setting MUST not allow something to be configured with unknown or unexpected side effects. Not setting the interface(s) - make sure we can setup multiple - explicitely would allow this kind of issues". An allowed-address list does not replace the interface: this is the agent's reading of those words, because the port would still be bound on every address | An enabled image server that binds every address of the host because no interface was named; a configuration that accepts one interface only | ai/META-DECISIONS.md "Code and dependencies" | 2026-12-22 |

## Decisions

- **Its own HTTP listener, not the web component.** Image transfers are large
  and long, and they must not compete with the web UI. The two have independent
  lifecycles, so provisioning can run with no web UI at all.
- **One listener for each `listen-interface` entry.** The leaf is a `leaf-list`,
  and the TFTP server and the DHCP server bind one listener for each entry of
  the same leaf. A host that provisions two install networks names two
  interfaces and gets HTTP on both. At boot, an entry that does not resolve is
  logged and skipped, so one wrong name does not stop the others; when nothing
  binds, the plugin logs `no interfaces bound` rather than `started`.
- **An interface whose selector names no single device is never served.**
  `resolveInterfaceIPv4` takes the kernel device from `iface.ListenDevice`
  before it reads an address. A name with no `os-name` or `mac match` is its own
  device. A selector that names no present device, or several, is refused: the
  configured name can be another card, and the server answers without a login.
  A device name over 15 bytes, the longest Linux allows, is refused too. When
  the host cannot be read, the refusal blames the read and not the selector.
  When `iface.Addresses` cannot answer, as in the install run where no interface
  backend is loaded, the direct kernel read covers only the device that was
  resolved. The selector table lives in the daemon, so the plugin runs in
  process only.
  <!-- source: internal/plugins/imageserver/register.go -- init, resolveInterfaceIPv4, interfaceIPv4Direct -->
  <!-- source: internal/component/iface/listen_device.go -- ListenDevice -->
- **One tree validator answers every refusal of the block.** Ze refuses an
  enabled server that names no `listen-interface` (an `allow-from` list does
  not replace it), one with neither `image-directory` nor `boot-directory`, one
  with only half of the SSH credentials, an `ssh-password-hash` that is not a
  bcrypt hash, and a `rescue-auth` value it cannot read. It refuses an unknown
  `reformat` value on a disabled server too. `verifyConfig` judges them, and the
  scoped tree validator `validateImageServerTree` runs it on the values the
  plugin's own reader gives, so an empty `listen-interface` counts as none. The
  plugin's static verifier leaves these refusals out, because it runs beside the
  validator and each would print twice. The plugin's own transaction runs
  `verifyConfig` too, so no delivery makes it bind a refused configuration.
- **The port and the access lists are refused without the tree validator.** A
  start does not run the static verifier. The parse refuses a port outside its
  YANG range, and the reference walk refuses a wrong `allow-from` or `deny-from`
  member and leaves out this block alone. The tree validator says nothing about
  them, because a second answer would print the same refusal twice.
  <!-- source: internal/plugins/imageserver/listen_interface.go -- validateImageServerTree, errNoListenInterface -->
  <!-- source: internal/component/policy/address_group.go -- addressGroupReference -->
  <!-- source: internal/plugins/imageserver/config.go -- verifyConfig -->
  <!-- source: internal/plugins/imageserver/config_tx.go -- parseImageSections, readImageSections -->
  <!-- source: internal/plugins/imageserver/register.go -- init, verifyImageConfig -->
- **A refused block stops the image server at start, never Ze.** `ze config
  validate`, a commit and a reload refuse the configuration, and a running
  server keeps what it serves. `ze start` runs the validator before any plugin:
  it leaves the `service image-server` block out of memory, reports it once
  with its fix in the log and in `ze doctor` under `doctor-service-not-started`,
  and starts everything else. The file is not changed. A refusal from the
  plugin's own boot configure would stop the whole daemon.
  <!-- source: internal/component/config/service_blocks.go -- excludeInvalidServiceBlocks -->
  <!-- source: cmd/ze/hub/service_not_started.go -- excludedBlockReport, reportServiceNotStarted -->
- **`ze doctor` probes the addresses the server binds.** It tries the port on
  the first IPv4 address of each named interface. A named interface that is
  absent or has no IPv4 address is reported under `doctor-image-listen`, and so
  is one whose selector names no single device.
  <!-- source: internal/component/doctor/checks_listener_image.go -- imageListeners, namedInterfaceListeners -->
- **Each listener serves a boot script naming its own address.** The mux is
  built for the address it binds, so `/install/boot/boot.ipxe` sends the client
  back to the interface it reached. One mux shared by every listener would send
  a client on the second network to the first network's address.
- **Reformat policy travels on every generated iPXE script.** The `reformat`
  leaf in `ze-image-server-conf.yang` accepts `accept`, `refuse`, or `ask`
  (default `refuse`), validated through `internal/core/installarg`, and
  `serveBootIPXE` emits `ze.reformat=<mode>` on the installer kernel command
  line. A static `boot.ipxe` overrides the generated script, and an omitted
  `ze.reformat` on the kernel line reads as `refuse`. The answer covers an
  unusable `/perm` and a disk that holds data other than a Ze install, so under
  the default a machine that ran another system is refused. `ze-host install
  remote` writes this leaf from its own `--reformat` flag.
  <!-- source: internal/plugins/imageserver/yang/ze-image-server-conf.yang -- leaf reformat -->
  <!-- source: internal/plugins/imageserver/config.go -- parseConfigMap, verifyConfig -->
  <!-- source: internal/plugins/imageserver/handler.go -- serveBootIPXE -->
  <!-- source: internal/plugins/provision/main.go -- Run, generateConfig -->
  <!-- source: internal/core/installarg/installarg.go -- DefaultPXE, ParseFlag, FormatCmdline -->
- **`http.ServeFile` does the serving.** Range requests, content type, and
  conditional requests come from the standard library. No manual file I/O.
- **Path traversal is prevented by rejecting the filename, not by cleaning it.**
  A name containing a separator, a null byte, a dot segment, or any name that
  `filepath.Clean` would change is refused. Only flat names inside the
  configured directories are served.
- **The ZeFS database is built when the server is configured**, not per request,
  and only when both an SSH username and a password hash are configured. It is
  written to a temporary directory that is removed on stop and on reconfigure.
  It is an artifact, so `buildZefsDB` writes every key and data slot exact-fit
  (`zefs.Spare(0)`, `docs/architecture/zefs-format.md`): the installer copies
  it whole, and padding would only enlarge the download. A running device can
  take the same file with `ze init --from http://<server>/install/database.zefs`,
  which fetches it through the installer's helper (`internal/core/fetch`).
- The plugin imports no other provisioning plugin. It is independent of the web
  component, the DHCP server, and the TFTP server.
- Server timeouts are set explicitly (read, write, and header size) so a
  provisioning listener is not trivially held open.

## Config reload

A reload that changes nothing under `service image-server` (and nothing in any
`policy address-group` its source access lists reference) leaves the server
alone: `sdk.ConfigTx` finds the parsed config equal to the running one and
installs nothing. A reload that changes only `allow-from`, `deny-from`, or a
referenced address group swaps the `sourceaccess.Policy` atomically on every
running HTTP listener without rebinding sockets or interrupting downloads in
flight. A reload that changes any other setting first builds the zefs database
in a new temporary directory, then closes every HTTP server and starts new ones
for the new config, and logs `imageserver: config applied`. `http.Server.Close`
closes the active connections as well, so a download in flight is cut and the
client has to fetch it again. The old zefs directory is removed once the new
servers serve.

A reload resolves and binds every `listen-interface` or none. When one cannot
be resolved or bound, or the zefs database cannot be built, the apply returns
an error naming the cause and the fix, so the commit fails and rolls back, and
the replaced config's servers are bound again, each on the address it served
with no new resolve, one by one, so when another process takes the port of one of them in that
window, the others still serve. The error then wraps
`sdk.ErrRunningConfigLost`, says how many of the interfaces that served are
lost and names each one with its address and cause, and is the operator error
`sdk.RunningConfigLost` builds (problem, why, fix), whose why and fix the SDK
defines: the rollback binds the running config again and
restarts the plugin if that fails too, the reload answer's `Rollback:` line
says which happened, and the fix is to free the port, then, for a listener a
restarted plugin could not bind, to stop the whole daemon and start it again,
which restarts every protocol and drops every session. The text names the
restart routes of `sdk.RestartSteps()`, one per line: no command restarts one
plugin, and `ze signal restart` leaves ze stopped. A commit of the running
config is no fix: it has no diff, so no apply reaches the plugin. The
transaction is broken: its rollback installs the running config again, and when
that fails too it answers an error, so the bridge acks `CodeBroken` and the
engine restarts the plugin; until an install succeeds, a later apply of the
running config installs it rather than skipping it as unchanged. The boot
configure is not strict: a configure error at boot fails the plugin and aborts
the whole daemon start, and an interface's IPv4 address may arrive later
through DHCP, so it logs `resolve interface failed` or `listen failed` for an
interface and serves on the others, or logs `no interfaces bound`. For an
interface `iface.ListenDevice` refuses, the `resolve interface failed` line
carries the code `doctor-image-listen` and a fix. The fix ends in a restart of
Ze, unless the correction changes `service image-server`, because that commit
binds again. A VLAN,
bridge or dummy that ze's own `interface {}` config creates exists by then,
because the server starts after the interface plugin (`StartAfter:
["interface"]`). An address or an interface that appears later is not bound
until the next reload.
<!-- source: internal/plugins/imageserver/config_tx.go -- imageServer.install, imageServer.restore, lostImageTarget, prepareZefs, imageServer.stop; pkg/plugin/sdk/config_tx.go -- ConfigTx.Apply, ConfigTx.Rollback -->
<!-- source: internal/plugins/imageserver/register.go -- bindImage, listenTargets, startTargets -->
<!-- source: test/install/image-multi-interface.ci -- every absent interface is named at boot -->
<!-- source: test/install/image-resolve-failure.ci -- no false "started" when nothing resolves -->

## Traps

- **The ZeFS host and port constants must match what the hub reads back.** They
  are the `ze init` defaults. Change one side alone and the credentials are
  written under a key nothing looks up.
- **`http.ServeFile` redirects a trailing slash to the directory**, which then
  404s. The mux pattern for the database endpoint carries no trailing slash for
  that reason.
- Registration is already proven by the plugin-availability test. A separate
  "is it registered" test duplicates that coverage.

## Related

- `pxe-staging.md` for the dynamic boot-script endpoint and the iPXE chain
- `tftp-server.md` for the first stage of the same boot
