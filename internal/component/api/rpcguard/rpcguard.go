// Design: docs/architecture/api/architecture.md -- what a gRPC caller can use before its login is checked
//
// Package rpcguard bounds what a client of Ze's gRPC and gNMI servers can make
// Ze hold. grpc-go decodes the request of a unary call before it runs the
// interceptors, so a login check in an interceptor starts only after the whole
// message arrived. A caller with no login could then keep a goroutine and a
// message buffer for each call it opened and never finished.

package rpcguard

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
)

const (
	// headerOctetsMax bounds the metadata of one call, which a client sends
	// before its credential is checked. grpc-go accepts 16 MB when nothing is
	// set. Ze reads a username and a password, or a token. The other headers of
	// a call (path, content type, user agent, timeout) take a few hundred octets,
	// so 16 KiB leaves room for a long token and for what a proxy adds.
	headerOctetsMax = 16 << 10
	// callsPerConnectionMax bounds the calls that run at once on one connection.
	// grpc-go has no limit when nothing is set. A client that wants more waits
	// for one of its calls to end, as HTTP/2 tells it to.
	callsPerConnectionMax = 256
	// idleConnectionMax closes a connection that runs no call. A client library
	// connects again when it needs to.
	idleConnectionMax = 15 * time.Minute
	// StopGrace is how long StopServer waits for running calls to end.
	StopGrace = 5 * time.Second
	// handshakeMax is how long a connection may take to open. grpc-go allows two
	// minutes when nothing is set, and a stop waits for every opening connection
	// before it closes any other, so this must not pass StopGrace.
	handshakeMax = StopGrace
)

// ServerOptions answers the limits that every gRPC server of Ze sets.
func ServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.MaxHeaderListSize(headerOctetsMax),
		grpc.MaxConcurrentStreams(callsPerConnectionMax),
		grpc.ConnectionTimeout(handshakeMax),
		grpc.KeepaliveParams(keepalive.ServerParameters{MaxConnectionIdle: idleConnectionMax}),
	}
}

// InterceptBeforeDecode answers a copy of desc whose unary methods run the
// server's interceptors before they read the request, so a login check refuses a
// call while its message is still unread. The interceptors get a nil request.
// Streaming methods need no change: grpc-go runs their interceptors first.
func InterceptBeforeDecode(desc *grpc.ServiceDesc) *grpc.ServiceDesc {
	guarded := *desc
	guarded.Methods = make([]grpc.MethodDesc, len(desc.Methods))
	for index, method := range desc.Methods {
		decodeThenServe := method.Handler
		info := grpc.UnaryServerInfo{FullMethod: "/" + desc.ServiceName + "/" + method.MethodName}
		guarded.Methods[index] = grpc.MethodDesc{
			MethodName: method.MethodName,
			Handler: func(srv any, ctx context.Context, decode func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
				if interceptor == nil {
					return decodeThenServe(srv, ctx, decode, nil)
				}
				served := info
				served.Server = srv
				return interceptor(ctx, nil, &served, func(ctx context.Context, _ any) (any, error) {
					return decodeThenServe(srv, ctx, decode, nil)
				})
			},
		}
	}
	return &guarded
}

// StopServer stops srv. It lets running calls end for grace, then closes their
// connections. GracefulStop alone waits for a client that never finishes its
// call, and the rest of the daemon's stop waits behind it.
func StopServer(srv *grpc.Server, grace time.Duration) {
	done := make(chan struct{})
	go stopGracefully(srv, done)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
		return
	case <-timer.C:
	}
	// Stop ends the calls, and GracefulStop returns with them.
	srv.Stop()
	<-done
}

// stopGracefully closes done when the calls of srv ended. StopServer starts it and
// waits for it: srv.Stop ends the calls that it waits for.
func stopGracefully(srv *grpc.Server, done chan<- struct{}) {
	srv.GracefulStop()
	close(done)
}
