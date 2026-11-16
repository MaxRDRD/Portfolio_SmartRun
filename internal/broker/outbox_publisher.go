package broker

import (
	"SmartRun/internal/model"
	"SmartRun/internal/repository"
	"context"
	"encoding/json"
	"fmt"
)

var _ Publisher = (*OutboxPublisher)(nil)

// OutboxPublisher реализует broker.Publisher через паттерн Transactional Outbox.
// События сериализуются и сохраняются в таблицу outbox_events в рамках текущей транзакции БД.
type OutboxPublisher struct {
	outboxRepo repository.OutboxEventRepository
}

func NewOutboxPublisher(repo repository.OutboxEventRepository) *OutboxPublisher {
	return &OutboxPublisher{outboxRepo: repo}
}

func (p *OutboxPublisher) storeEvent(ctx context.Context, eventType, exchange, routingKey string, event any) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal %s event: %w", eventType, err)
	}

	outboxEvent := model.OutboxEvent{
		EventType:    eventType,
		ExchangeName: exchange,
		RoutingKey:   routingKey,
		Payload:      payload,
		Status:       model.StatusPending,
		MaxRetries:   5,
	}

	if err := p.outboxRepo.Add(ctx, &outboxEvent); err != nil {
		return fmt.Errorf("store %s outbox event: %w", eventType, err)
	}

	return nil
}

// PublishMetricsRecalculation сохраняет событие перерасчета метрик в outbox
func (p *OutboxPublisher) PublishMetricsRecalculation(ctx context.Context, event MetricsRecalculationEvent) error {
	return p.storeEvent(ctx, EventTypeMetricsRecalculation, "", QueueMetricsRecalculation, event)
}

// PublishPasswordReset сохраняет событие сброса пароля в outbox
func (p *OutboxPublisher) PublishPasswordReset(ctx context.Context, event PasswordResetEvent) error {
	return p.storeEvent(ctx, EventTypePasswordReset, "", QueuePasswordReset, event)
}

// PublishAICoachEvent сохраняет событие генерации совета ИИ-тренера в outbox
func (p *OutboxPublisher) PublishAICoachEvent(ctx context.Context, event MetricsRecalculationEvent) error {
	return p.storeEvent(ctx, EventTypeAICoachGenerate, "", QueueAICoachGenerate, event)
}

// Close заглушка для совместимости при остановке ресурсов
func (p *OutboxPublisher) Close() error {
	return nil
}
