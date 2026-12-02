Dataplane lab

# VPP Dataplane Evidence

Ze programs FIB, traffic, and firewall state into a real VPP daemon over GoVPP. VPP works, but it is not supported in the first release, which supports only the Linux kernel data plane.

`Daemon`

Runs a real VPP (FD.io Vector Packet Processor) daemon in Docker and tests Ze's `fib-vpp` plugin programs routes from Ze's system RIB directly into VPP's FIB via the GoVPP binary API, that per-interface and system-wide stats come back through the VPP stats segment, and that firewall state applies correctly.

This lab is evidence for the later release that supports VPP; the first release does not support it. It proves that Ze programs VPP correctly, not how fast VPP forwards: the throughput figures in the VPP guide are IPng Networks' measurements of VPP itself on the hardware they run in production on AS8298.

- **What this lab tests:** FIB, traffic, and firewall state applied to the VPP daemon through GoVPP
- **Peer:** Real VPP daemon in a Docker container
- **Requires:** Docker with a privileged container
- **Source:** [docs/guide/vpp.md](https://github.com/ze-software/ze/blob/main/docs/guide/vpp.md)

```
# real VPP daemon in Docker, privileged container
$ ./le test deployment vpp
```

`Prerequisites`

Docker with a privileged container (VPP needs DPDK-class access to devices).

- [VPP deployment reference IPng Networks production numbers](https://github.com/ze-software/ze/blob/main/docs/research/vpp-deployment-reference.md)
