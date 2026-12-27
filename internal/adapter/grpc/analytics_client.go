package grpcadapter

import (
	analyticsv1 "SmartRun/api/proto/analytics/v1"
	"SmartRun/internal/ports/outgoing/importer"
	"SmartRun/pkg/conv"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

var _ importer.FitParser = (*AnalyticsClient)(nil)

type AnalyticsClient struct {
	conn   *grpc.ClientConn                   // HTTP/2 соединение
	client analyticsv1.AnalyticsServiceClient // сгенерированный клиент из analytics_grpc.pb.go
	log    *slog.Logger
}

func NewAnalyticsClient(addr string, log *slog.Logger) (*AnalyticsClient, error) {
	if log == nil {
		log = slog.Default()
	}
	log = log.With("component", "analytics_grpc_client")

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Error("grpc new analytics client failed", "addr", addr, "error", err)
		return nil, fmt.Errorf("new analytics grpc client: %w", err)
	}

	client := analyticsv1.NewAnalyticsServiceClient(conn)
	return &AnalyticsClient{
		conn:   conn,
		client: client,
		log:    log,
	}, nil
}

func (c *AnalyticsClient) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func (c *AnalyticsClient) Parse(ctx context.Context, data []byte) (*importer.ActivityData, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if reqID := middleware.GetReqID(ctx); reqID != "" {
		rpcCtx = metadata.AppendToOutgoingContext(rpcCtx, "x-request-id", reqID)
	}

	stream, err := c.client.ParseFitStream(rpcCtx)
	if err != nil {
		c.log.Error("Parse: failed to open stream", "error", err)
		return nil, fmt.Errorf("analytics client open stream: %w", err)
	}

	const chunkSize = 64 * 1024
	for offset := 0; offset < len(data); offset += chunkSize {
		end := offset + chunkSize
		if end > len(data) {
			end = len(data)
		}
		if err := stream.Send(&analyticsv1.ParseFitChunkRequest{Data: data[offset:end]}); err != nil {
			// Если сервер прервал стрим раньше (например, ResourceExhausted > 5MB),
			// Send возвращает io.EOF — реальный gRPC статус лежит в CloseAndRecv()
			if errors.Is(err, io.EOF) {
				if _, recvErr := stream.CloseAndRecv(); recvErr != nil {
					return nil, fmt.Errorf("analytics client parse fit: %w", recvErr)
				}
			}
			return nil, fmt.Errorf("analytics client send chunk: %w", err)
		}
	}

	resp, err := stream.CloseAndRecv()
	if err != nil {
		c.log.Error("Parse: failed to receive response", "error", err)
		return nil, fmt.Errorf("analytics client close and recv: %w", err)
	}

	return mapProtoToActivityData(resp), nil
}

func (c *AnalyticsClient) PredictRaceTimes(ctx context.Context, referenceDistanceKm float64, referenceDurationSec int) (*analyticsv1.PredictRaceResponse, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if reqID := middleware.GetReqID(ctx); reqID != "" {
		rpcCtx = metadata.AppendToOutgoingContext(rpcCtx, "x-request-id", reqID)
	}

	resp, err := c.client.PredictRaceTimes(rpcCtx, &analyticsv1.PredictRaceRequest{
		ReferenceDistanceKm:  referenceDistanceKm,
		ReferenceDurationSec: int32(referenceDurationSec),
	})
	if err != nil {
		c.log.Error("PredictRaceTimes: rpc failed", "error", err)
		return nil, fmt.Errorf("analytics client predict race times: %w", err)
	}

	return resp, nil
}

func mapProtoToActivityData(resp *analyticsv1.ParseFitResponse) *importer.ActivityData {
	if resp == nil {
		return nil
	}

	act := &importer.ActivityData{
		Distance:                resp.GetDistance(),
		Duration:                int(resp.GetDuration()),
		TypeActivity:            resp.GetTypeActivity(),
		AvgHR:                   conv.IntPtr[int](resp.AvgHr),
		MaxHR:                   conv.IntPtr[int](resp.MaxHr),
		AvgCadence:              conv.IntPtr[int](resp.AvgCadence),
		MaxCadence:              conv.IntPtr[int](resp.MaxCadence),
		ElevationGain:           resp.ElevationGain,
		ElevationLoss:           resp.ElevationLoss,
		Calories:                conv.IntPtr[int](resp.Calories),
		TrainingLoad:            resp.TrainingLoad,
		TrainingStressScore:     resp.TrainingStressScore,
		IntensityFactor:         resp.IntensityFactor,
		RecoveryTime:            conv.IntPtr[int](resp.RecoveryTime),
		VO2MaxEstimate:          resp.Vo2MaxEstimate,
		AerobicTrainingEffect:   resp.AerobicTrainingEffect,
		AnaerobicTrainingEffect: resp.AnaerobicTrainingEffect,
		RPE:                     conv.IntPtr[int](resp.Rpe),
		AvgStress:               conv.IntPtr[int](resp.AvgStress),
		SdrrHrv:                 conv.IntPtr[int](resp.SdrrHrv),
		RmssdHrv:                conv.IntPtr[int](resp.RmssdHrv),
		Notes:                   resp.Notes,
		Shoes:                   resp.Shoes,
		TimeInHrZone:            conv.IntSlice[int](resp.GetTimeInHrZoneSeconds()),
	}

	if resp.StartTime != nil {
		act.StartTime = resp.StartTime.AsTime()
	}

	return act
}
