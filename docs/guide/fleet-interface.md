# Fleet Interface

The fleet interface is a set of web pages for the devices a hub manages. A
[hub](fleet-config.md) is a Ze that holds the configuration of other Ze devices.
The pages show each device the hub declares, whether it is connected, and its
labels.
<!-- source: internal/component/web/fleetui/estate/estate.go -- Part -->

> **Status:** Experimental / post-release, and still being built. A page, or a
> part of one, can answer that it is not available on this hub yet.

## Open the Pages

You need two things:

- **A build with the fleet interface.** The default `ze` does not contain it. In a
  checkout of the source, `./zem` builds and starts a fleet manager that does.
- **At least one declared device.** Declare it as a client under
  `bus hub server` in the hub's configuration, as
  [Set up the hub](fleet-config.md#1-set-up-the-hub) shows, and commit. The device
  does not have to be connected.

Start the web interface with the daemon, for example `ze start --web 3443`. Then
open `/fleet/` on that address, or choose **Fleet** in the **Services** menu of the
YANG editor. `./zem` prints the address of its own pages when it starts:
`https://127.0.0.1:7443/fleet/`.
<!-- source: zem -- zem_tags, manager_start -->
<!-- source: internal/component/web/fleetui/register.go -- init -->

## When the Pages Are Not Served

A hub that declares no device answers 404 at every fleet address, and the menu
has no **Fleet** entry. The answer follows the running configuration: commit the
first device and the pages are served, remove the last one and they are not. No
restart is needed. A page that is already open keeps what it shows until its next
request.

| Message | What to do |
|---------|------------|
| `This hub declares no managed device, so it serves no fleet page.` | Declare a client under `bus hub server` and commit |
| `This Ze runs no configuration, so it serves no fleet page.` | The web interface was started with `--web-only`, which starts no daemon. Use `ze start --web 3443`. If the daemon is still starting, reload the page when it has started |
| `The list of managed devices cannot be read, so this hub serves no fleet page.` | Run `ze show doctor` |

A 404 at `/fleet/` itself with none of these messages means that the build does not
contain the fleet interface.
<!-- source: cmd/ze/hub/register_fleet_ui_declared.go -- fleetDevicesDeclared, fleetNoConfiguration -->
<!-- source: internal/component/web/fleetui/served.go -- whileServed, servedNow -->
<!-- test: cmd/ze/hub/fleet_ui_declared_test.go TestFleetServedOnlyWithDeclaredDevices -->
