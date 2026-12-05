package worker

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"

	"SmartRun/internal/repository"

	amqp "github.com/rabbitmq/amqp091-go"
)

var _ Worker = (*IdempotentWorker)(nil)

// IdempotentWorker оборачивает любой Worker и обеспечивает дедупликацию событий через processed_events
type IdempotentWorker struct {
	consumerName string
	repo         repository.ProcessedEventRepository
	next         Worker
	log          *slog.Logger
}

// NewIdempotentWorker создает новый декоратор идемпотентности
func NewIdempotentWorker(
	consumerName string,
	repo repository.ProcessedEventRepository,
	next Worker,
	log *slog.Logger,
) *IdempotentWorker {
	if log == nil {
		log = slog.Default()
	}
	return &IdempotentWorker{
		consumerName: consumerName,
		repo:         repo,
		next:         next,
		log:          log.With("component", "idempotent_worker", "consumer", consumerName),
	}
}

// ProcessMessage обрабатывает входящее сообщение брокера с проверкой на дубликаты
func (w *IdempotentWorker) ProcessMessage(msg amqp.Delivery) error {
	ctx := context.Background()

	// 1. Извлекаем eventID из сообщения (из MessageId или Headers)
	eventID := w.extractEventID(msg)
	if eventID <= 0 {
		w.log.Warn("message without valid event_id, skipping idempotency check")
		return w.next.ProcessMessage(msg)
	}

	// 2. Проверяем, было ли это событие уже обработано этим консьюмером
	alreadyProcessed, err := w.repo.HasProcessed(ctx, eventID, w.consumerName)
	if err != nil {
		w.log.Error("failed to check event idempotency", "event_id", eventID, "error", err)
		return fmt.Errorf("idempotent check: %w", err)
	}

	if alreadyProcessed {
		w.log.Info("duplicate event detected, skipping execution", "event_id", eventID)
		// Возвращаем nil, чтобы WorkerPool подтвердил сообщение (Ack) и удалил дубликат из очереди
		return nil
	}

	// 3. Вызываем целевой воркер (бизнес-логику)
	if err := w.next.ProcessMessage(msg); err != nil {
		// При ошибке НЕ помечаем событие как обработанное, чтобы брокер мог повторить доставку позже
		return err
	}

	// 4. После успешного выполнения бизнес-логики сохраняем факт обработки
	if err := w.repo.MarkProcessed(ctx, eventID, w.consumerName); err != nil {
		w.log.Error("failed to mark event as processed", "event_id", eventID, "error", err)
	}

	return nil
}

// extractEventID достает event_id из MessageId или заголовков сообщения
func (w *IdempotentWorker) extractEventID(msg amqp.Delivery) int64 {
	if msg.MessageId != "" {
		if id, err := strconv.ParseInt(msg.MessageId, 10, 64); err == nil && id > 0 {
			return id
		}
	}

	if msg.Headers != nil {
		if rawID, ok := msg.Headers["event_id"]; ok {
			switch v := rawID.(type) {
			case int64:
				return v
			case int32:
				return int64(v)
			case int:
				return int64(v)
			case float64:
				return int64(v)
			}
		}
	}

	return -1
}
