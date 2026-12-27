package grpctransport

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func LoggingUnaryInterceptor(log *slog.Logger) grpc.UnaryServerInterceptor {
	if log == nil {
		log = slog.Default()
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		start := time.Now()
		reqID := getRequestID(ctx)

		resp, err = handler(ctx, req)

		code := status.Code(err)
		duration := time.Since(start)
		if err != nil {
			log.Error("grpc unary request failed",
				"method", info.FullMethod,
				"code", code.String(),
				"duration", duration,
				"request_id", reqID,
				"error", err,
			)
		} else {
			log.Info("grpc unary request completed",
				"method", info.FullMethod,
				"code", code.String(),
				"duration", duration,
				"request_id", reqID,
			)
		}

		return resp, err
	}

}

func RecoveryUnaryInterceptor(log *slog.Logger) grpc.UnaryServerInterceptor {
	if log == nil {
		log = slog.Default()
	}

	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Error("grpc unary panic recovered",
					"method", info.FullMethod,
					"panic", r,
					"stack", string(debug.Stack()),
				)
				err = status.Error(codes.Internal, "internal server error")
			}
		}()

		return handler(ctx, req)
	}
}

func LoggingStreamInterceptor(log *slog.Logger) grpc.StreamServerInterceptor {
	if log == nil {
		log = slog.Default()
	}
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		ctx := ss.Context()
		reqID := getRequestID(ctx)
		err := handler(srv, ss)

		code := status.Code(err)
		duration := time.Since(start)
		if err != nil {
			log.Error("grpc stream request failed",
				"method", info.FullMethod,
				"code", code.String(),
				"duration", duration,
				"request_id", reqID,
				"error", err,
			)
		} else {
			log.Info("grpc stream request completed",
				"method", info.FullMethod,
				"code", code.String(),
				"duration", duration,
				"request_id", reqID,
			)
		}

		return err
	}

}

func RecoveryStreamInterceptor(log *slog.Logger) grpc.StreamServerInterceptor {
	if log == nil {
		log = slog.Default()
	}

	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Error("grpc stream panic recovered",
					"method", info.FullMethod,
					"panic", r,
					"stack", string(debug.Stack()),
				)
				err = status.Error(codes.Internal, "internal server error")
			}
		}()

		return handler(srv, ss)
	}
}

func getRequestID(ctx context.Context) string {
	// Извлекаем метаданные из входящего контекста
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}

	// Метод Get сам приводит ключ к нижнему регистру и возвращает []string
	values := md.Get("x-request-id")
	if len(values) == 0 {
		return ""
	}

	return values[0]
}
