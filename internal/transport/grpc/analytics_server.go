package grpctransport

import (
	analyticsv1 "SmartRun/api/proto/analytics/v1"
	"SmartRun/internal/ports/outgoing/importer"
	"SmartRun/pkg/conv"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	maxFitSize = 5 << 20 // 5 МБ
	riegelExp  = 1.06
)

var standardRaceDistancesKm = []float64{5.0, 10.0, 21.0975, 42.195}

type AnalyticsServer struct {
	analyticsv1.UnimplementedAnalyticsServiceServer
	fitParser importer.FitParser
	log       *slog.Logger
}

func NewAnalyticsServer(fitParser importer.FitParser, log *slog.Logger) *AnalyticsServer {
	if log == nil {
		log = slog.Default()
	}
	return &AnalyticsServer{
		fitParser: fitParser,
		log:       log.With("component", "analytics_grpc_server"),
	}
}

// ParseFitStream принимает .fit файл потоком чанков, собирает его с защитой от OOM и парсит через FitParser
func (s *AnalyticsServer) ParseFitStream(stream analyticsv1.AnalyticsService_ParseFitStreamServer) error {
	var fileBuffer bytes.Buffer

	// Шаг 1: вычитываем ВСЕ чанки от клиента до io.EOF
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break // клиент закончил передачу — выходим из цикла и переходим к парсингу!
		}
		if err != nil {
			return status.Errorf(codes.Internal, "failed to receive fit chunk: %v", err)
		}

		// Проверяем лимит ДО записи, чтобы не допустить OOM на одном огромном чанке
		if fileBuffer.Len()+len(chunk.GetData()) > maxFitSize {
			return status.Error(codes.ResourceExhausted, "fit file exceeds 5MB limit")
		}

		if _, err := fileBuffer.Write(chunk.GetData()); err != nil {
			return status.Errorf(codes.Internal, "failed to buffer fit chunk: %v", err)
		}
	}

	// Шаг 2: проверяем, что файл не пустой
	if fileBuffer.Len() == 0 {
		return status.Error(codes.InvalidArgument, "empty fit payload")
	}

	// Шаг 3: парсим собранный целиком .fit файл
	data, err := s.fitParser.Parse(stream.Context(), fileBuffer.Bytes())
	if err != nil {
		s.log.Warn("failed to parse fit payload", "size_bytes", fileBuffer.Len(), "error", err)
		return status.Errorf(codes.InvalidArgument, "parse fit: %v", err)
	}
	if data == nil {
		return status.Error(codes.Internal, "fit parser returned empty activity data")
	}

	// Шаг 4: маппим доменную структуру ActivityData в Protobuf и закрываем поток ответом
	resp := mapActivityDataToProto(data)
	return stream.SendAndClose(resp)
}

// PredictRaceTimes рассчитывает прогноз результатов на 5к, 10к, полумарафон и марафон по формуле Ригеля
func (s *AnalyticsServer) PredictRaceTimes(_ context.Context, req *analyticsv1.PredictRaceRequest) (*analyticsv1.PredictRaceResponse, error) {
	refDist := req.GetReferenceDistanceKm()
	refSec := req.GetReferenceDurationSec()

	if refDist <= 0 || refSec <= 0 {
		return nil, status.Error(codes.InvalidArgument, "reference_distance_km and reference_duration_sec must be > 0")
	}

	predictions := make([]*analyticsv1.RacePrediction, 0, len(standardRaceDistancesKm))
	for _, targetDist := range standardRaceDistancesKm {
		// Формула Ригеля: T2 = T1 * (D2 / D1)^1.06
		predictedSec := float64(refSec) * math.Pow(targetDist/refDist, riegelExp)
		roundedSec := int32(math.Round(predictedSec))
		if roundedSec < 1 {
			roundedSec = 1
		}

		paceMinKm := (float64(roundedSec) / 60.0) / targetDist
		paceMinKm = math.Round(paceMinKm*100) / 100

		predictions = append(predictions, &analyticsv1.RacePrediction{
			DistanceKm:           targetDist,
			PredictedDurationSec: roundedSec,
			PredictedPaceMinKm:   paceMinKm,
		})
	}

	return &analyticsv1.PredictRaceResponse{
		Predictions: predictions,
	}, nil
}

func mapActivityDataToProto(d *importer.ActivityData) *analyticsv1.ParseFitResponse {
	resp := &analyticsv1.ParseFitResponse{
		Distance:                d.Distance,
		Duration:                int32(d.Duration),
		TypeActivity:            d.TypeActivity,
		AvgHr:                   conv.IntPtr[int32](d.AvgHR),
		MaxHr:                   conv.IntPtr[int32](d.MaxHR),
		AvgCadence:              conv.IntPtr[int32](d.AvgCadence),
		MaxCadence:              conv.IntPtr[int32](d.MaxCadence),
		ElevationGain:           d.ElevationGain,
		ElevationLoss:           d.ElevationLoss,
		Calories:                conv.IntPtr[int32](d.Calories),
		TrainingLoad:            d.TrainingLoad,
		TrainingStressScore:     d.TrainingStressScore,
		IntensityFactor:         d.IntensityFactor,
		RecoveryTime:            conv.IntPtr[int32](d.RecoveryTime),
		Vo2MaxEstimate:          d.VO2MaxEstimate,
		AerobicTrainingEffect:   d.AerobicTrainingEffect,
		AnaerobicTrainingEffect: d.AnaerobicTrainingEffect,
		Rpe:                     conv.IntPtr[int32](d.RPE),
		AvgStress:               conv.IntPtr[int32](d.AvgStress),
		SdrrHrv:                 conv.IntPtr[int32](d.SdrrHrv),
		RmssdHrv:                conv.IntPtr[int32](d.RmssdHrv),
		Notes:                   d.Notes,
		Shoes:                   d.Shoes,
		TimeInHrZoneSeconds:     conv.IntSlice[int32](d.TimeInHrZone),
	}

	if !d.StartTime.IsZero() {
		resp.StartTime = timestamppb.New(d.StartTime)
	}

	return resp
}
