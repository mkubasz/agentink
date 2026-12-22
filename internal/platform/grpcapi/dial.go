package grpcapi

import (
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	"github.com/mkubasz/agentink/internal/platform/config"
)

// maxRedial is the longest pause before a machine dials again. After a silent cut
// sshd on the machine lets the old port go only when nobody knocks on it for its
// ClientAliveInterval (5 s by our installer), so a shorter pause would hold the
// port for good (ADR 0022).
const maxRedial = 10 * time.Second

// Dial returns a connection to a hub on a loopback address, through no proxy. It
// connects on the first call and dials again by itself when the link breaks.
func Dial(addr string) (*grpc.ClientConn, error) {
	local, err := config.LoopbackAddr(addr)
	if err != nil {
		return nil, err
	}

	conn, err := grpc.NewClient("passthrough:///"+local,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithNoProxy(),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(MaxMessage), grpc.MaxCallSendMsgSize(MaxMessage)),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: pingEvery, Timeout: pingTimeout, PermitWithoutStream: true}),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff:           backoff.Config{BaseDelay: time.Second, Multiplier: 1.6, Jitter: 0.2, MaxDelay: maxRedial},
			MinConnectTimeout: maxRedial,
		}))
	if err != nil {
		return nil, fmt.Errorf("grpcapi: dial %s: %w", local, err)
	}

	return conn, nil
}
