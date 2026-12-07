package worker

import (
	"SmartRun/internal/broker"
	"SmartRun/internal/logger"
	"SmartRun/internal/usecase/service"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	amqp "github.com/rabbitmq/amqp091-go"
)

type MetricsWorker struct {
	workoutService service.WorkoutService
	log            *slog.Logger
}

func NewMetricsWorker(workoutService service.WorkoutService, log *slog.Logger) *MetricsWorker {
	if log == nil {
		log = slog.Default()
	}
	return &MetricsWorker{
		workoutService: workoutService,
		log:            log.With("component", "metrics_worker"),
	}
}

func (w *MetricsWorker) ProcessMessage(msg amqp.Delivery) error {
	var event broker.MetricsRecalculationEvent
	if err := json.Unmarshal(msg.Body, &event); err != nil {
		return fmt.Errorf("ProcessMessage: %w", err)
	}

	w.log.Info("processing metrics recalculation event", "user_id", event.UserID, "date", event.Date)

	ctx := logger.WithContext(context.Background(), w.log)
	return w.workoutService.RecalculateDailyMetricsForDate(ctx, event.UserID, event.Date)
}
