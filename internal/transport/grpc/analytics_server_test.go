package grpctransport

import (
	analyticsv1 "SmartRun/api/proto/analytics/v1"
	"SmartRun/internal/ports/outgoing/importer"
	"SmartRun/pkg/conv"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type mockFitParser struct {
	mock.Mock
}

func (m *mockFitParser) Parse(ctx context.Context, data []byte) (*importer.ActivityData, error) {
	args := m.Called(ctx, data)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*importer.ActivityData), args.Error(1)
}

func setupBufconnGRPC(t *testing.T, parser importer.FitParser) (analyticsv1.AnalyticsServiceClient, grpc_health_v1.HealthClient) {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))

	srv := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			LoggingUnaryInterceptor(discardLog),
			RecoveryUnaryInterceptor(discardLog),
		),
		grpc.ChainStreamInterceptor(
			LoggingStreamInterceptor(discardLog),
			RecoveryStreamInterceptor(discardLog),
		),
	)

	analyticsv1.RegisterAnalyticsServiceServer(srv, NewAnalyticsServer(parser, discardLog))

	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", grpc_health_v1.HealthCheckResponse_SERVING)
	grpc_health_v1.RegisterHealthServer(srv, healthSrv)

	go func() {
		_ = srv.Serve(lis)
	}()

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = conn.Close()
		srv.GracefulStop()
		_ = lis.Close()
	})

	return analyticsv1.NewAnalyticsServiceClient(conn), grpc_health_v1.NewHealthClient(conn)
}

func TestAnalyticsServer_ParseFitStream(t *testing.T) {
	t.Run("success multi-chunk streaming and full field mapping", func(t *testing.T) {
		parser := new(mockFitParser)
		client, _ := setupBufconnGRPC(t, parser)

		// Генерируем 150 КБ данных — будет отправлено в 3 чанка по 64 КБ
		payload := make([]byte, 150*1024)
		for i := range payload {
			payload[i] = byte(i % 251)
		}

		startTime := time.Date(2026, 12, 8, 9, 30, 0, 0, time.UTC)
		expected := &importer.ActivityData{
			StartTime:               startTime,
			Distance:                10.5,
			Duration:                3150,
			TypeActivity:            "running",
			AvgHR:                   conv.Ptr(152),
			MaxHR:                   conv.Ptr(178),
			AvgCadence:              conv.Ptr(174),
			ElevationGain:           conv.Ptr(125.5),
			Calories:                conv.Ptr(680),
			TrainingLoad:            conv.Ptr(82.4),
			VO2MaxEstimate:          conv.Ptr(54.2),
			RPE:                     conv.Ptr(7),
			Notes:                   conv.Ptr("Morning tempo"),
			Shoes:                   conv.Ptr("Pegasus 41"),
			TimeInHrZone:            []int{120, 600, 1500, 800, 130},
		}

		parser.On("Parse", mock.Anything, payload).Return(expected, nil).Once()

		ctx := metadata.AppendToOutgoingContext(context.Background(), "x-request-id", "req-test-123")
		stream, err := client.ParseFitStream(ctx)
		require.NoError(t, err)

		const chunkSize = 64 * 1024
		for offset := 0; offset < len(payload); offset += chunkSize {
			end := offset + chunkSize
			if end > len(payload) {
				end = len(payload)
			}
			require.NoError(t, stream.Send(&analyticsv1.ParseFitChunkRequest{Data: payload[offset:end]}))
		}

		resp, err := stream.CloseAndRecv()
		require.NoError(t, err)
		require.NotNil(t, resp)

		assert.True(t, resp.GetStartTime().AsTime().Equal(startTime))
		assert.InDelta(t, 10.5, resp.GetDistance(), 0.001)
		assert.Equal(t, int32(3150), resp.GetDuration())
		assert.Equal(t, "running", resp.GetTypeActivity())
		assert.Equal(t, int32(152), resp.GetAvgHr())
		assert.Equal(t, int32(178), resp.GetMaxHr())
		assert.Equal(t, int32(174), resp.GetAvgCadence())
		assert.InDelta(t, 125.5, resp.GetElevationGain(), 0.001)
		assert.Equal(t, int32(680), resp.GetCalories())
		assert.InDelta(t, 54.2, resp.GetVo2MaxEstimate(), 0.001)
		assert.Equal(t, "Morning tempo", resp.GetNotes())
		assert.Equal(t, "Pegasus 41", resp.GetShoes())
		assert.Equal(t, []int32{120, 600, 1500, 800, 130}, resp.GetTimeInHrZoneSeconds())
		parser.AssertExpectations(t)
	})

	t.Run("empty payload returns InvalidArgument", func(t *testing.T) {
		parser := new(mockFitParser)
		client, _ := setupBufconnGRPC(t, parser)

		stream, err := client.ParseFitStream(context.Background())
		require.NoError(t, err)

		_, err = stream.CloseAndRecv()
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		parser.AssertNotCalled(t, "Parse", mock.Anything, mock.Anything)
	})

	t.Run("payload over 5MB returns ResourceExhausted", func(t *testing.T) {
		parser := new(mockFitParser)
		client, _ := setupBufconnGRPC(t, parser)

		stream, err := client.ParseFitStream(context.Background())
		require.NoError(t, err)

		// Отправляем 6 МБ чанками по 1 МБ (лимит сервера — 5 МБ)
		chunk := make([]byte, 1<<20)
		var sendErr error
		for i := 0; i < 6; i++ {
			if err := stream.Send(&analyticsv1.ParseFitChunkRequest{Data: chunk}); err != nil {
				sendErr = err
				break
			}
		}

		_, recvErr := stream.CloseAndRecv()
		finalErr := recvErr
		if finalErr == nil {
			finalErr = sendErr
		}
		require.Error(t, finalErr)
		assert.Equal(t, codes.ResourceExhausted, status.Code(finalErr))
		parser.AssertNotCalled(t, "Parse", mock.Anything, mock.Anything)
	})

	t.Run("parser error returns InvalidArgument", func(t *testing.T) {
		parser := new(mockFitParser)
		client, _ := setupBufconnGRPC(t, parser)

		badBytes := []byte("not-a-fit-file")
		parser.On("Parse", mock.Anything, badBytes).Return(nil, errors.New("corrupted header")).Once()

		stream, err := client.ParseFitStream(context.Background())
		require.NoError(t, err)
		require.NoError(t, stream.Send(&analyticsv1.ParseFitChunkRequest{Data: badBytes}))

		_, err = stream.CloseAndRecv()
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		parser.AssertExpectations(t)
	})

	t.Run("panic in parser is caught by RecoveryStreamInterceptor", func(t *testing.T) {
		parser := new(mockFitParser)
		client, _ := setupBufconnGRPC(t, parser)

		raw := []byte("trigger-panic")
		parser.On("Parse", mock.Anything, raw).Run(func(args mock.Arguments) {
			panic("unexpected parser crash")
		}).Return(nil, nil).Once()

		stream, err := client.ParseFitStream(context.Background())
		require.NoError(t, err)
		require.NoError(t, stream.Send(&analyticsv1.ParseFitChunkRequest{Data: raw}))

		_, err = stream.CloseAndRecv()
		require.Error(t, err)
		assert.Equal(t, codes.Internal, status.Code(err))
	})
}

func TestAnalyticsServer_PredictRaceTimes(t *testing.T) {
	parser := new(mockFitParser)
	client, healthClient := setupBufconnGRPC(t, parser)

	t.Run("health check returns SERVING", func(t *testing.T) {
		resp, err := healthClient.Check(context.Background(), &grpc_health_v1.HealthCheckRequest{})
		require.NoError(t, err)
		assert.Equal(t, grpc_health_v1.HealthCheckResponse_SERVING, resp.GetStatus())
	})

	t.Run("valid 10k reference predicts all 4 standard distances", func(t *testing.T) {
		// 10 км за 50 минут (3000 сек, темп 5.00 мин/км)
		resp, err := client.PredictRaceTimes(context.Background(), &analyticsv1.PredictRaceRequest{
			ReferenceDistanceKm:  10.0,
			ReferenceDurationSec: 3000,
		})
		require.NoError(t, err)
		require.Len(t, resp.GetPredictions(), 4)

		// 5 км должно быть быстрее половины (из-за показателя Ригеля 1.06)
		assert.Equal(t, 5.0, resp.Predictions[0].GetDistanceKm())
		assert.Less(t, resp.Predictions[0].GetPredictedDurationSec(), int32(1500))

		// 10 км должно точно совпасть с эталоном 3000 сек и темпом 5.00
		assert.Equal(t, 10.0, resp.Predictions[1].GetDistanceKm())
		assert.Equal(t, int32(3000), resp.Predictions[1].GetPredictedDurationSec())
		assert.InDelta(t, 5.0, resp.Predictions[1].GetPredictedPaceMinKm(), 0.01)

		// Полумарафон и марафон
		assert.InDelta(t, 21.0975, resp.Predictions[2].GetDistanceKm(), 0.001)
		assert.Greater(t, resp.Predictions[2].GetPredictedDurationSec(), int32(6000))
		assert.InDelta(t, 42.195, resp.Predictions[3].GetDistanceKm(), 0.001)
		assert.Greater(t, resp.Predictions[3].GetPredictedDurationSec(), int32(13000))
	})

	t.Run("invalid arguments return InvalidArgument", func(t *testing.T) {
		_, err := client.PredictRaceTimes(context.Background(), &analyticsv1.PredictRaceRequest{
			ReferenceDistanceKm:  0,
			ReferenceDurationSec: 3000,
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))

		_, err = client.PredictRaceTimes(context.Background(), &analyticsv1.PredictRaceRequest{
			ReferenceDistanceKm:  10,
			ReferenceDurationSec: -5,
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})
}
