package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"SmartRun/internal/repository"
)

// MessageSender интерфейс для абстракции от конкретного брокера сообщений
type MessageSender interface {
	PublishRaw(ctx context.Context, exchange, routingKey string, eventID int64, body []byte) error
}

type OutboxRelay struct {
	outboxRepo   repository.OutboxEventRepository
	sender       MessageSender
	batchSize    int
	pollInterval time.Duration
	log          *slog.Logger
}

func NewOutboxRelay(
	repo repository.OutboxEventRepository,
	sender MessageSender,
	batchSize int,
	pollInterval time.Duration,
	log *slog.Logger,
) *OutboxRelay {
	if batchSize <= 0 {
		batchSize = 50
	}
	if pollInterval <= 0 {
		pollInterval = 500 * time.Millisecond
	}
	if log == nil {
		log = slog.Default()
	}
	log = log.With("component", "outbox_relay")

	return &OutboxRelay{
		outboxRepo:   repo,
		sender:       sender,
		batchSize:    batchSize,
		pollInterval: pollInterval,
		log:          log,
	}
}

func (r *OutboxRelay) Start(ctx context.Context, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() {
		defer wg.Done()

		ticker := time.NewTicker(r.pollInterval)
		defer ticker.Stop()

		r.log.Info("outbox relay started", "poll_interval", r.pollInterval, "batch_size", r.batchSize)

		for {
			select {
			case <-ctx.Done():
				r.log.Info("outbox relay stopping gracefully")
				return
			case <-ticker.C:
				r.processBatch(ctx)
			}
		}
	}()
}

// processBatch вычитывает пачку событий и отправляет их в брокер
func (r *OutboxRelay) processBatch(ctx context.Context) {
	events, err := r.outboxRepo.FetchPending(ctx, r.batchSize)
	if err != nil {
		r.log.Error("outbox relay: fetch pending error", "error", err)
		return
	}

	if len(events) == 0 {
		return
	}

	for _, event := range events {
		err := r.sender.PublishRaw(ctx, event.ExchangeName, event.RoutingKey, event.ID, event.Payload)
		if err == nil {
			if markErr := r.outboxRepo.MarkAsPublished(ctx, event.ID); markErr != nil {
				r.log.Error("outbox relay: mark published error", "id", event.ID, "error", markErr)
			}
		} else {
			backoff := r.calculateBackoff(event.RetryCount)
			r.log.Warn("outbox relay: publish failed, scheduled retry",
				"id", event.ID,
				"retry", event.RetryCount+1,
				"backoff", backoff,
				"error", err,
			)
			_ = r.outboxRepo.MarkAsFailed(ctx, event.ID, err.Error(), backoff)
		}
	}
}

// calculateBackoff рассчитывает экспоненциальную задержку (например, 1s * 2^retryCount, но не более 60s)
func (r *OutboxRelay) calculateBackoff(retryCount int32) time.Duration {
	baseDelay := 1 * time.Second
	maxDelay := 60 * time.Second

	if retryCount <= 0 {
		return baseDelay
	}
	// Защита от переполнения: если попыток больше 6, сразу отдаем максимум (2^6 = 64s)
	if retryCount > 6 {
		return maxDelay
	}

	delay := baseDelay * time.Duration(1<<retryCount)
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}
