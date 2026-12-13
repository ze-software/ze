// Design: docs/architecture/traffic/README.md -- kernel traffic control backend plugin

// Package trafficnetlink implements the traffic control backend using
// vishvananda/netlink. It translates ze's InterfaceQoS types to
// tc qdiscs, classes, and filters on Linux network interfaces.
package trafficnetlink
