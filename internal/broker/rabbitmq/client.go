package rabbitmq

import (
	"SmartRun/internal/broker"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	MetricsQueue       = broker.QueueMetricsRecalculation
	PasswordResetQueue = broker.QueuePasswordReset
	AICoachQueue       = broker.QueueAICoachGenerate

	// DeadLetterExchange принимает все отклоненные (Nack с requeue=false) и протухшие сообщения
	DeadLetterExchange = "smartrun.dlx"
	// DeadLetterQueue хранит «отравленные сообщения» (Poison Pills) для диагностики и ручного перепрогона
	DeadLetterQueue = "smartrun.dlq"
)

// Publisher структура для потокобезопасной публикации сообщений в RabbitMQ с Publisher Confirms и авто-переподключением
type Publisher struct {
	url  string
	mu   sync.Mutex
	conn *amqp.Connection
	ch   *amqp.Channel
}

// NewPublisher создает нового издателя RabbitMQ, объявляет топологию (очереди + DLX/DLQ) и включает Publisher Confirms
func NewPublisher(url string) (*Publisher, error) {
	p := &Publisher{url: url}
	if err := p.connectLocked(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Publisher) connectLocked() error {
	conn, err := amqp.Dial(p.url)
	if err != nil {
		return fmt.Errorf("failed to connect to RabbitMQ: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("failed to open a channel: %w", err)
	}

	if err := declareTopology(ch); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return err
	}

	// Включаем режим Publisher Confirms: брокер подтверждает запись сообщения на диск
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return fmt.Errorf("failed to enable publisher confirms: %w", err)
	}

	p.conn = conn
	p.ch = ch
	return nil
}

func (p *Publisher) ensureConnectedLocked() error {
	if p.conn != nil && !p.conn.IsClosed() && p.ch != nil && !p.ch.IsClosed() {
		return nil
	}

	// Закрываем устаревшие хендлы перед переподключением
	if p.ch != nil {
		_ = p.ch.Close()
		p.ch = nil
	}
	if p.conn != nil {
		_ = p.conn.Close()
		p.conn = nil
	}

	if err := p.connectLocked(); err != nil {
		return fmt.Errorf("rabbitmq reconnect: %w", err)
	}
	slog.Info("rabbitmq publisher reconnected successfully")
	return nil
}

// declareTopology объявляет Dead Letter Exchange, Dead Letter Queue и основные рабочие очереди с привязкой к DLX
func declareTopology(ch *amqp.Channel) error {
	// 1. Объявляем Dead Letter Exchange типа topic (сохраняет исходный routing_key для диагностики)
	if err := ch.ExchangeDeclare(
		DeadLetterExchange,
		"topic",
		true,  // durable
		false, // auto-deleted
		false, // internal
		false, // no-wait
		nil,
	); err != nil {
		return fmt.Errorf("failed to declare dead letter exchange %s: %w", DeadLetterExchange, err)
	}

	// 2. Объявляем Dead Letter Queue
	if _, err := ch.QueueDeclare(
		DeadLetterQueue,
		true,  // durable
		false, // delete when unused
		false, // exclusive
		false, // no-wait
		nil,
	); err != nil {
		return fmt.Errorf("failed to declare dead letter queue %s: %w", DeadLetterQueue, err)
	}

	// 3. Привязываем DLQ к DLX по маске "#", чтобы перехватывать сообщения из любых рабочих очередей
	if err := ch.QueueBind(
		DeadLetterQueue,
		"#",
		DeadLetterExchange,
		false,
		nil,
	); err != nil {
		return fmt.Errorf("failed to bind dead letter queue %s to %s: %w", DeadLetterQueue, DeadLetterExchange, err)
	}

	// 4. Объявляем рабочие очереди с аргументом x-dead-letter-exchange
	queueArgs := amqp.Table{
		"x-dead-letter-exchange": DeadLetterExchange,
	}

	queues := []string{MetricsQueue, PasswordResetQueue, AICoachQueue}
	for _, q := range queues {
		if _, err := ch.QueueDeclare(
			q,
			true,  // durable
			false, // delete when unused
			false, // exclusive
			false, // no-wait
			queueArgs,
		); err != nil {
			return fmt.Errorf("failed to declare queue %s: %w", q, err)
		}
	}

	return nil
}

// Close безопасно закрывает канал и соединение с RabbitMQ
func (p *Publisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.ch != nil {
		_ = p.ch.Close()
		p.ch = nil
	}
	if p.conn != nil {
		err := p.conn.Close()
		p.conn = nil
		return err
	}
	return nil
}

// PublishRaw потокобезопасно отправляет сырое сообщение и ждет Publisher Confirm от брокера (с авто-реконнектом)
func (p *Publisher) PublishRaw(ctx context.Context, exchange, routingKey string, eventID int64, body []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.ensureConnectedLocked(); err != nil {
		return err
	}

	confirmation, err := p.ch.PublishWithDeferredConfirmWithContext(
		ctx,
		exchange,
		routingKey,
		false, // mandatory
		false, // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			MessageId:    strconv.FormatInt(eventID, 10),
			Headers:      amqp.Table{"event_id": eventID},
			DeliveryMode: amqp.Persistent,
			Body:         body,
		},
	)
	if err != nil {
		// Сбрасываем канал, чтобы следующая попытка гарантированно переподключилась
		_ = p.ch.Close()
		p.ch = nil
		return fmt.Errorf("rabbitmq publish: %w", err)
	}

	if confirmation != nil {
		acked, waitErr := confirmation.WaitContext(ctx)
		if waitErr != nil {
			return fmt.Errorf("rabbitmq confirm wait: %w", waitErr)
		}
		if !acked {
			return fmt.Errorf("rabbitmq broker nacked message event_id=%d", eventID)
		}
	}

	return nil
}

// publish отправляет сообщение в указанную очередь через default exchange
func (p *Publisher) publish(ctx context.Context, queueName string, body []byte) error {
	return p.PublishRaw(ctx, "", queueName, -1, body)
}

// PublishMetricsRecalculation публикует событие перерасчета метрик
func (p *Publisher) PublishMetricsRecalculation(ctx context.Context, event broker.MetricsRecalculationEvent) error {
	b, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("PublishMetricsRecalculation: %w", err)
	}
	slog.Debug("publishing metrics recalculation event", "user_id", event.UserID, "date", event.Date)
	return p.publish(ctx, MetricsQueue, b)
}

// PublishPasswordReset публикует событие сброса пароля
func (p *Publisher) PublishPasswordReset(ctx context.Context, event broker.PasswordResetEvent) error {
	b, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("PublishPasswordReset: %w", err)
	}
	slog.Debug("publishing password reset event", "to", event.To)
	return p.publish(ctx, PasswordResetQueue, b)
}

// PublishAICoachEvent публикует событие для генерации советов ИИ-тренера
func (p *Publisher) PublishAICoachEvent(ctx context.Context, event broker.MetricsRecalculationEvent) error {
	b, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("PublishAICoachEvent: %w", err)
	}
	slog.Debug("publishing ai coach event", "user_id", event.UserID, "date", event.Date)
	return p.publish(ctx, AICoachQueue, b)
}
