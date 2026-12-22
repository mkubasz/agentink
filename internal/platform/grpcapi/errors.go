package grpcapi

import (
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Reasons tell apart refusals that share a gRPC code. They travel as ErrorInfo
// and the daemon acts on them, so a value never changes.
const (
	ReasonTokenUnknown      = "TOKEN_UNKNOWN"
	ReasonHostRevoked       = "HOST_REVOKED"
	ReasonInstallMismatch   = "INSTALL_MISMATCH"
	ReasonProjectNotGranted = "PROJECT_NOT_GRANTED"
	ReasonProtocolMismatch  = "PROTOCOL_MISMATCH"
	ReasonCodeInvalid       = "CODE_INVALID"
	ReasonTooLarge          = "TOO_LARGE"
)

const errorDomain = "agentink"

// Fail is a refusal with its reason.
func Fail(code codes.Code, reason, msg string) error {
	st := status.New(code, msg)

	detailed, err := st.WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: errorDomain})
	if err != nil {
		return st.Err()
	}

	return detailed.Err()
}

// Reason is the reason of a refusal, or "" for any other error.
func Reason(err error) string {
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetDomain() == errorDomain {
			return info.GetReason()
		}
	}

	return ""
}
