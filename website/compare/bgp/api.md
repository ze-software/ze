# API and programmability

## API & Programmability

<!-- comparison:api -->

<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->
<!-- source: internal/component/gnmi/server.go -- NewServer -->
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer -->
<!-- source: internal/component/api/rest/server.go -- registerRoutes -->
<!-- source: internal/plugins/help/help_command.go -- answerHelpCommand -->

[OpenBGPD's bgplgd][ob-lg] exposes queries. [bgpctl][ob-cli] adds and removes
announced networks at runtime. [rustbgpd's gNMI service][rust-gnmi] supports
Capabilities, Get and Subscribe for selected BGP state. Set covers a subset of
static neighbor, peer group and dynamic prefix configuration. [RustyBGP][rusty]
uses the GoBGP client. [SIGHUP reload][rusty-conf] requires `-f`. Without that option, SIGHUP stops RustyBGP.
A running daemon can reset a peer session when a setting changes.
[freeRtr][nos] exposes NETCONF, generates YANG from CLI help and offers JSON table
output. Its HTTP server can run show, exec and config commands when the operator allows it. Generated schema and structured logging are separate capabilities.

Ze's gNMI service reads and changes configuration. It does not report operational
state. Its REST API listens on the loopback address only, so remote use needs a
proxy that adds TLS.
