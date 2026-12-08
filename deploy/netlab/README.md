# Ze as a netlab device

[netlab](https://netlab.tools) builds a lab from a YAML topology and runs each
node under containerlab. This directory holds everything netlab needs to run ze
as one of those nodes. It is also the source the upstream pull request to
`ipspace/netlab` copies from.

It lives in the ze tree, and not only upstream, because the templates emit ze
configuration syntax. Beside that syntax, a ze test renders them and feeds the
result to the ze parser. Upstream, no test has the parser to do it with.

## What is here

| File | What it is |
|------|-----------|
| `ze.yml` | The daemon definition. Mirrors `netsim/daemons/ze.yml` |
| `ze/ze.j2` | The whole running configuration. Mirrors `netsim/daemons/ze/ze.j2` |
| `ze/initial.j2` | Linux interface setup and the startup completion marker |
| `ze/{bgp,ospf,isis,bfd,routing}.j2` | One stub per declared module, writing an ignore file |
| `ze/Dockerfile.j2` | The image recipe, for the day netlab builds the image itself |
| `topology.yml` | The reference topology, three nodes, every declared module |
| `golden/*.conf` | The committed render of that topology, one file per node |

## One config file, five ignore files

netlab decides which templates a node needs from the `daemon_config` map in
`ze.yml`, one entry per module. A module a node uses with no entry fails
`netlab create` with `Cannot find <module> configuration template`.

Ze has no `include` directive, so it cannot read one file per module. `ze.j2`
therefore renders the WHOLE running configuration into `/etc/ze/ze.conf`, and
every other key points at an `.ignore` file that nothing reads. This is the
dnsmasq pattern (`netsim/daemons/dnsmasq.yml` upstream), and the stub templates
say so where a reader will meet them.

## The image

netlab daemons usually build their own image. Ze does not, and `ze.yml` sets
`clab.build: False` with `image: netlab/ze:latest`. Build that image from the ze
tree first:

    docker build -f deploy/docker/Dockerfile.lab -t netlab/ze:latest .

It is a SECOND image, not the deployment one. `deploy/docker/Dockerfile` stays a static
binary on a scratch base. The lab image adds a shell and `iproute2`, because
containerlab and netlab drive a node from the outside and exec `sh` and `ip`
inside it. Both derive their feature tags from `feature-gates.txt`, so a defect
cannot reproduce in a lab and vanish in production.

## Installing it into a netlab checkout

Copy the two artifacts into the netlab package:

    cp deploy/netlab/ze.yml  <netlab>/netsim/daemons/ze.yml
    cp -R deploy/netlab/ze   <netlab>/netsim/daemons/ze

Or keep them out of the install and let a topology carry them. This is what
`./le test netlab check` does. It needs two files beside the topology:

- `topology-defaults.yml`, holding the contents of `ze.yml` under a `daemons: ze:` key
- a `templates/ze/` directory, holding the templates

netlab searches both by default (`netsim/defaults/paths.yml`,
`netsim/utils/read.py`).

## Running the reference topology

Export a complete working directory from a source checkout. The export includes
the local daemon definition and templates, so the installed netlab package needs
no changes. The destination must not already exist:

    ./le test netlab package directory /tmp/ze-lab
    docker build -f deploy/docker/Dockerfile.lab -t netlab/ze:latest .
    cd /tmp/ze-lab
    netlab up topology.yml

Use networklab 26.10 and containerlab 0.83.0 with Docker on a Linux host. The
exported directory also works away from the source checkout once the lab image
has been built or loaded into that host's Docker daemon. Stop it with
`netlab down --cleanup` from the same directory.

For the automated live proof, run `./le test netlab run` against the Ze Docker
host. It builds the local lab image and a tool container carrying those pinned
upstream versions and Ansible Core 2.22.0, which requires Python 3.13 or later.
The tool build prints its Python and tool versions and checks Python dependency compatibility.
Host Python and containerlab installations are unnecessary.
The tools run in the Docker host's PID and network namespaces, so a forwarded
socket works through Ze's QEMU Docker host transport. A tool process running on
another host with only a remote Docker socket does not have those namespaces.

The native runner checks all configured BGP, OSPF, IS-IS and BFD adjacencies,
the two static routes in the kernel, and sourced loopback pings between every
pair of nodes. It polls state with bounded deadlines and always attempts
teardown, including partial startup. A failed assertion or cleanup fails the
command. Before cleanup, a failed proof saves generated configuration, the
topology snapshot, Docker inspection, and bounded node logs in a private
`diagnostics-*` directory under the retained lab directory.
It also retains addresses, kernel routes, protocol adjacencies, OSPF and IS-IS
interfaces, databases and routes, the system RIB, and plugin state. Essential
address, kernel route and adjacency queries run across every node before the
detailed queries. Capture has a two-minute total deadline and a five-second
deadline for each command. A failed query produces an `.error.txt` artifact
with the command, failure and process output instead of a success artifact.
Cleanup runs after capture even when a diagnostic command fails.
JSON artifacts keep stdout and use private `.stderr.txt` sidecars for stderr.
The runner requests a YAML topology snapshot in addition to netlab 26.10's
normal pickle, provider, and configuration outputs. It uses the YAML inventory
for checks, diagnostics, and cleanup, including a partial startup failure.
Each run uses its build's retained image tag, checked against the immutable image
ID before startup. Concurrent runs cannot change the selected node image by
moving `netlab/ze:latest`. A directory lease prevents a second host-runtime run
from starting or cleaning up an existing deployment.

The node runs netlab's `dataplane-wait` script under `tini`. The script waits
until `netlab initial` completes Linux interface setup and writes
`/var/run/initial.done`, then replaces itself with Ze. Ze starts after its BGP
local addresses exist, and its output and exit status reach Docker directly.

The rendered empty `interface {}` block activates interface monitoring for
`connected`. netlab owns the addresses, and this block declares no managed
addresses. Applying it still clears Ze's IPv6 reverse-path checks and interface
IPv6 forwarding default. Each peer's redistribution attachment receives `state` and
can send `update`, so establishment triggers replay of the connected prefixes.

The topology is three ze nodes:

    r1 ---- internal ---- r2      AS 65001, iBGP + OSPF + IS-IS + BFD
     \
      ---- external ---- r3       AS 65002, eBGP only

netlab runs an IGP only on internal links, so the eBGP peer sits on its own
link. r3 also covers what `ze.j2` renders for a node whose modules are a subset
of the declared set.

## The lab login

The rendered configuration declares one user, `netlab`, with the password
`netlab`. `ze.yml` puts the same pair in the container environment, so
`netlab validate` reaches the CLI. This is a well-known credential in a
throwaway container. It is not a deployment credential, nothing in ze defaults
to it, and no image ships it. It exists only in a config a lab tool rendered.

Override both with `netlab_lab_user` and `netlab_lab_password` in the topology.
Change them and change `clab.node.env` in `ze.yml` to match, because the CLI
inside the node reads its credential from there.

The configuration carries the password in plain text, under
`plaintext-password`. Ze hashes it when it loads the file, so the running tree
holds a bcrypt hash and the file holds what the template wrote. The daemon warns
once, naming the file, because the secret is still in it.

## Keeping this from drifting

    ./le test netlab check

It renders these templates with a real netlab, compares the result against
`golden/`, and runs `ze config validate` on each golden file. A missing netlab is
an error, never a skip. `./le test netlab update` rewrites the golden files.
Review the diff.

`test/plugin/netlab-lab-profile.ci` is the other half, and it needs no netlab. It
starts a daemon from `golden/r3.conf`, logs in as the user that render declared,
and parses the output of the show command `netlab_show_command` runs. The render
check proves the templates still emit what ze accepts. The functional test proves
ze still RUNS what they emitted.

## Known limitations

- **Validation scope.** `./le test netlab check` proves rendering and parsing.
  `./le test netlab run` performs the live protocol, route and traffic checks
  above. A render check alone provides no evidence that adjacencies formed.
- **No LLDP.** Ze sends and receives no LLDP frame, so a netlab validation that
  reads an LLDP table cannot pass. containerlab does not need LLDP. Its links
  are veths the topology names.
- **No published image.** `docker build -f deploy/docker/Dockerfile.lab -t
  netlab/ze:latest .` builds it locally. There is nothing to pull.
