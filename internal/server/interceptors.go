package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"runtime/debug"
	"strings"

	"buf.build/go/protovalidate"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/logging"
	protovalidatemw "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/protovalidate"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/recovery"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/tap"
)

const bearerScheme = "bearer"

type interceptorChain struct {
	unary  []grpc.UnaryServerInterceptor
	stream []grpc.StreamServerInterceptor
}

func newInterceptorChain(logger *slog.Logger, validator protovalidate.Validator) interceptorChain {
	callLogger := logging.LoggerFunc(func(ctx context.Context, level logging.Level, msg string, fields ...any) {
		logger.Log(ctx, slog.Level(level), msg, fields...)
	})
	finishedCalls := logging.WithLogOnEvents(logging.FinishCall)
	chain := interceptorChain{
		unary:  []grpc.UnaryServerInterceptor{logging.UnaryServerInterceptor(callLogger, finishedCalls)},
		stream: []grpc.StreamServerInterceptor{logging.StreamServerInterceptor(callLogger, finishedCalls)},
	}

	panicHandler := recovery.WithRecoveryHandlerContext(recoverPanic(logger))
	chain.unary = append(chain.unary,
		protovalidatemw.UnaryServerInterceptor(validator),
		recovery.UnaryServerInterceptor(panicHandler),
	)
	chain.stream = append(chain.stream,
		protovalidatemw.StreamServerInterceptor(validator),
		recovery.StreamServerInterceptor(panicHandler),
	)
	return chain
}

func bearerAuth(token string) tap.ServerInHandle {
	want := sha256.Sum256([]byte(token))
	healthMethods := "/" + healthpb.Health_ServiceDesc.ServiceName + "/"
	return func(ctx context.Context, info *tap.Info) (context.Context, error) {
		if strings.HasPrefix(info.FullMethodName, healthMethods) {
			return ctx, nil
		}
		presented, err := auth.AuthFromMD(metadata.NewIncomingContext(ctx, info.Header), bearerScheme)
		if err != nil {
			return nil, err
		}
		got := sha256.Sum256([]byte(presented))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			return nil, status.Error(codes.Unauthenticated, "invalid bearer token")
		}
		return ctx, nil
	}
}

func recoverPanic(logger *slog.Logger) recovery.RecoveryHandlerFuncContext {
	return func(ctx context.Context, p any) error {
		method, _ := grpc.Method(ctx)
		logger.ErrorContext(ctx, "grpc handler panicked",
			"method", method,
			"panic", p,
			"stack", string(debug.Stack()),
		)
		return status.Error(codes.Internal, internalMessage)
	}
}
