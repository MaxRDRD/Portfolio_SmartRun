package main

import (
	analyticsv1 "SmartRun/api/proto/analytics/v1"
	"SmartRun/internal/adapter/importer/fit"
	"SmartRun/internal/config"
	"SmartRun/internal/logger"
	grpctransport "SmartRun/internal/transport/grpc"
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}
	port := cfg.Analytics.GRPCPort

	log, logCloser := logger.NewLogger(cfg.Logger)
	defer func() {
		_ = logCloser()
	}()
	err = run(log, port)
	if err != nil {
		log.Error("failed to start app", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, port string) error {
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return fmt.Errorf("listen tcp :%s: %w", port, err)
	}

	grpcServer := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			grpctransport.LoggingUnaryInterceptor(log),
			grpctransport.RecoveryUnaryInterceptor(log),
		),
		grpc.ChainStreamInterceptor(
			grpctransport.LoggingStreamInterceptor(log),
			grpctransport.RecoveryStreamInterceptor(log),
		),
	)

	fitParser := fit.NewMuktihariFitParser()
	analyticsSrv := grpctransport.NewAnalyticsServer(fitParser, log)
	analyticsv1.RegisterAnalyticsServiceServer(grpcServer, analyticsSrv)

	// Стандартный gRPC Health Check (для Docker / Kubernetes)
	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", grpc_health_v1.HealthCheckResponse_SERVING)
	grpc_health_v1.RegisterHealthServer(grpcServer, healthSrv)

	// Server Reflection (чтобы Postman и grpcurl сами видели список методов)
	reflection.Register(grpcServer)

	serverErrors := make(chan error, 1)
	go func() {
		log.Info("starting analytics gRPC server", "addr", lis.Addr().String())
		if err := grpcServer.Serve(lis); err != nil {
			serverErrors <- err
		}
	}()

	// Ждём сигнала завершения (Ctrl+C или SIGTERM)
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-serverErrors:
		log.Error("fail to start server: %v", "error", err)
		return err
	case sig := <-quit:
		log.Info("received shutdown signal", "signal", sig)
	}

	// Graceful shutdown с таймаутом 30 сек
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	stopped := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
		log.Info("gRPC сервер успешно и плавно остановлен")
	case <-shutdownCtx.Done():
		log.Info("Таймаут ожидания истек, принудительная остановка (Stop)")
		grpcServer.Stop()
	}

	log.Info("GRPC server shutdown successfully")
	return nil
}
