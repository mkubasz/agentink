package enrollhost

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// JoinRPC is Join as the machine calls it.
func (h *Handler) JoinRPC(ctx context.Context, req *hostpb.JoinRequest) (*hostpb.JoinReply, error) {
	t, err := h.Join(ctx, Join{Code: req.GetCode(), InstallID: req.GetInstallId(), Version: req.GetVersion()})

	switch {
	case err == nil:
		grpcapi.NameHost(ctx, t.Host)

		return &hostpb.JoinReply{Host: t.Host, Token: t.Token, Projects: t.Projects}, nil
	case errors.Is(err, domain.ErrCode):
		return nil, grpcapi.Fail(codes.InvalidArgument, grpcapi.ReasonCodeInvalid, err.Error())
	case errors.Is(err, domain.ErrBadInstall):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrOtherInstall), errors.Is(err, domain.ErrOtherName):
		return nil, grpcapi.Fail(codes.PermissionDenied, grpcapi.ReasonInstallMismatch, err.Error())
	default:
		h.logger.Error("a machine's registration was not stored", slog.Any("error", err))

		return nil, status.Error(codes.Internal, "the hub could not store the registration")
	}
}

// Authorize lets a call of a joined machine in (grpcapi.Guard). The order
// matters: a machine learns that it is revoked whatever else is wrong with it,
// and one with another's token learns nothing about the protocol.
func (h *Handler) Authorize(ctx context.Context, _ string) (context.Context, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	token, bearer := strings.CutPrefix(only(md, grpcapi.MetaAuthorization), "Bearer ")

	r, revoked, ok := h.hosts.ByToken(token)
	if !ok || !bearer {
		return ctx, grpcapi.Fail(codes.Unauthenticated, grpcapi.ReasonTokenUnknown, "this hub does not know the token")
	}

	grpcapi.NameHost(ctx, r.Name)

	if revoked {
		return ctx, grpcapi.Fail(codes.PermissionDenied, grpcapi.ReasonHostRevoked, "the machine was revoked")
	}

	if only(md, grpcapi.MetaInstall) != r.InstallID {
		h.hosts.SawOtherInstall(r.Name)

		return ctx, grpcapi.Fail(codes.PermissionDenied, grpcapi.ReasonInstallMismatch, "the token belongs to another installation")
	}

	protocol, _ := strconv.Atoi(only(md, grpcapi.MetaProtocol)) // 0 is no protocol
	h.hosts.SawProtocol(r.Name, protocol, protocol == grpcapi.Protocol)

	if protocol != grpcapi.Protocol {
		return ctx, grpcapi.Fail(codes.FailedPrecondition, grpcapi.ReasonProtocolMismatch, "the hub speaks protocol "+strconv.Itoa(grpcapi.Protocol))
	}

	return domain.WithHost(ctx, r.Name), nil
}

// only returns a metadata value sent exactly once: two of them may be read
// differently by whoever passes the call on.
func only(md metadata.MD, key string) string {
	if v := md.Get(key); len(v) == 1 {
		return v[0]
	}

	return ""
}
