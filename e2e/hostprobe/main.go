// Command hostprobe is the two ends of one gRPC stream, for `just qa-host-probe`:
// the hub's side on the Mac and the daemon's side on the Linux machine, with the
// keepalive and reconnect settings of internal/platform/grpcapi (ADR 0022). It uses gRPC's own health
// service, whose Watch is a server stream, so nothing has to be generated.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
)

const (
	pingEvery   = 20 * time.Second
	pingTimeout = 10 * time.Second
	minPing     = 10 * time.Second
	maxRedial   = 10 * time.Second
)

func main() {
	if len(os.Args) != 3 {
		fail("usage: hostprobe serve|watch 127.0.0.1:PORT")
	}

	var err error

	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2])
	case "watch":
		err = watch(os.Args[2])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}

	if err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "hostprobe:", msg)
	os.Exit(2)
}

// say writes one line with the time in seconds, which the probe script compares.
func say(format string, args ...any) {
	fmt.Printf("%d %s\n", time.Now().Unix(), fmt.Sprintf(format, args...))
}

// serve answers Watch; SIGUSR1 flips the status, which sends one message down
// every open stream. SIGTERM ends it.
func serve(addr string) error {
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return err
	}

	srv := grpc.NewServer(
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: pingEvery, Timeout: pingTimeout}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: minPing, PermitWithoutStream: true}),
	)
	h := health.NewServer()
	healthpb.RegisterHealthServer(srv, h)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGUSR1, syscall.SIGTERM, os.Interrupt)

	go func() {
		next := healthpb.HealthCheckResponse_NOT_SERVING

		for s := range sig {
			if s != syscall.SIGUSR1 {
				srv.Stop()
				return
			}

			say("sent %s", next)
			h.SetServingStatus("", next)

			if next == healthpb.HealthCheckResponse_SERVING {
				next = healthpb.HealthCheckResponse_NOT_SERVING
			} else {
				next = healthpb.HealthCheckResponse_SERVING
			}
		}
	}()

	say("listening %s", lis.Addr())

	return srv.Serve(lis)
}

// watch keeps one stream open and says when it opens, what arrives and when it breaks.
func watch(addr string) error {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: pingEvery, Timeout: pingTimeout, PermitWithoutStream: true}),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff:           backoff.Config{BaseDelay: time.Second, Multiplier: 1.6, Jitter: 0.2, MaxDelay: maxRedial},
			MinConnectTimeout: maxRedial,
		}))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	for {
		// Not the health client's own ctx deadline: the stream lives as long as the link.
		stream, err := healthpb.NewHealthClient(conn).Watch(context.Background(), &healthpb.HealthCheckRequest{}, grpc.WaitForReady(true))
		first := true

		for err == nil {
			var msg *healthpb.HealthCheckResponse
			if msg, err = stream.Recv(); err != nil {
				break
			}

			if first {
				say("open")

				first = false
			}

			say("got %s", msg.GetStatus())
		}

		say("broken %v", err)
		time.Sleep(time.Second)
	}
}
