package grpcapi

import (
	"fmt"
	"log/slog"
	"os"

	"google.golang.org/grpc/grpclog"
)

// UseLogger sends gRPC's own messages to logger. The setting is global and not
// guarded, so the program calls it once, before it serves or dials.
func UseLogger(logger *slog.Logger) {
	grpclog.SetLoggerV2(slogAdapter{logger.With(slog.String("component", "grpc"))})
}

// slogAdapter lowers gRPC's levels: its warnings are links that broke, which
// is what links over a tunnel do.
type slogAdapter struct{ log *slog.Logger }

func (a slogAdapter) Info(args ...any)                    { a.log.Debug(fmt.Sprint(args...)) }
func (a slogAdapter) Infoln(args ...any)                  { a.log.Debug(fmt.Sprint(args...)) }
func (a slogAdapter) Infof(format string, args ...any)    { a.log.Debug(fmt.Sprintf(format, args...)) }
func (a slogAdapter) Warning(args ...any)                 { a.log.Info(fmt.Sprint(args...)) }
func (a slogAdapter) Warningln(args ...any)               { a.log.Info(fmt.Sprint(args...)) }
func (a slogAdapter) Warningf(format string, args ...any) { a.log.Info(fmt.Sprintf(format, args...)) }
func (a slogAdapter) Error(args ...any)                   { a.log.Error(fmt.Sprint(args...)) }
func (a slogAdapter) Errorln(args ...any)                 { a.log.Error(fmt.Sprint(args...)) }
func (a slogAdapter) Errorf(format string, args ...any)   { a.log.Error(fmt.Sprintf(format, args...)) }
func (a slogAdapter) Fatal(args ...any)                   { a.fatal(fmt.Sprint(args...)) }
func (a slogAdapter) Fatalln(args ...any)                 { a.fatal(fmt.Sprint(args...)) }
func (a slogAdapter) Fatalf(format string, args ...any)   { a.fatal(fmt.Sprintf(format, args...)) }

// V reports whether a verbosity is logged: gRPC's details are not.
func (a slogAdapter) V(level int) bool { return level <= 0 }

// fatal ends the program, as gRPC requires of its logger.
func (a slogAdapter) fatal(msg string) {
	a.log.Error(msg)
	os.Exit(1)
}
