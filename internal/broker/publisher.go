package broker

import (
	"context"
	"time"
)

// Константы очередей брокера сообщений
const (
	QueueMetricsRecalculation = "metrics_recalculation"
	QueuePasswordReset        = "password_reset"
	QueueAICoachGenerate      = "ai_coach_generate"

	EventTypeMetricsRecalculation = "metrics.recalculate"
	EventTypePasswordReset        = "password.reset"
	EventTypeAICoachGenerate      = "ai_coach.generate"
)

// MetricsRecalculationEvent структура события для перерасчета ежедневных метрик
type MetricsRecalculationEvent struct {
	UserID int64     `json:"user_id"`
	Date   time.Time `json:"date"`
}

// PasswordResetEvent структура события для отправки письма сброса пароля
type PasswordResetEvent struct {
	To        string `json:"to"`
	ResetLink string `json:"reset_link"`
	UserName  string `json:"user_name"`
}

// Publisher интерфейс для публикации доменных событий в брокер сообщений
type Publisher interface {
	// PublishMetricsRecalculation публикует событие перерасчета метрик
	PublishMetricsRecalculation(ctx context.Context, event MetricsRecalculationEvent) error
	// PublishPasswordReset публикует событие сброса пароля
	PublishPasswordReset(ctx context.Context, event PasswordResetEvent) error
	// PublishAICoachEvent публикует событие для генерации советов ИИ-тренера
	PublishAICoachEvent(ctx context.Context, event MetricsRecalculationEvent) error
}

// NoopPublisher заглушка для запуска без брокера RabbitMQ
type NoopPublisher struct{}

func NewNoopPublisher() *NoopPublisher {
	return &NoopPublisher{}
}

func (p *NoopPublisher) PublishMetricsRecalculation(ctx context.Context, event MetricsRecalculationEvent) error {
	return nil
}

func (p *NoopPublisher) PublishPasswordReset(ctx context.Context, event PasswordResetEvent) error {
	return nil
}

func (p *NoopPublisher) PublishAICoachEvent(ctx context.Context, event MetricsRecalculationEvent) error {
	return nil
}

func (p *NoopPublisher) Close() error {
	return nil
}
