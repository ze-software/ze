// Design: docs/architecture/traffic/README.md -- Per-OS default backend for traffic control

//go:build linux

package traffic

// defaultBackendName is the traffic backend used when the config does not
// specify one. Linux ships with the kernel (iproute2) backend.
const defaultBackendName = "kernel"
