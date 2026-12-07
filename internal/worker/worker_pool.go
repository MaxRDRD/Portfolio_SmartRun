package worker

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type Worker interface {
	ProcessMessage(msg amqp.Delivery) error
}

type WorkerPool struct {
	url    string
	mu     sync.Mutex
	conn   *amqp.Connection
	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc
	log    *slog.Logger
}

func NewWorkerPool(url string, log *slog.Logger) (*WorkerPool, error) {
	if log == nil {
		log = slog.Default()
	}
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("NewWorkerPool: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &WorkerPool{
		url:    url,
		conn:   conn,
		ctx:    ctx,
		cancel: cancel,
		log:    log.With("component", "worker_pool"),
	}, nil
}

// openConsumerChannel открывает отдельный канал AMQP с QoS=10 для конкретного консьюмера (с авто-реконнектом соединения)
func (wp *WorkerPool) openConsumerChannel() (*amqp.Channel, error) {
	wp.mu.Lock()
	defer wp.mu.Unlock()

	if wp.conn == nil || wp.conn.IsClosed() {
		conn, err := amqp.Dial(wp.url)
		if err != nil {
			return nil, fmt.Errorf("reconnect dial: %w", err)
		}
		wp.conn = conn
		wp.log.Info("rabbitmq worker pool reconnected")
	}

	ch, err := wp.conn.Channel()
	if err != nil {
		return nil, fmt.Errorf("open channel: %w", err)
	}

	// Prefetch count = 10: ограничиваем число неподтвержденных сообщений на воркер
	if err := ch.Qos(10, 0, false); err != nil {
		_ = ch.Close()
		return nil, fmt.Errorf("set qos: %w", err)
	}

	return ch, nil
}

func (wp *WorkerPool) StartConsumer(queueName string, worker Worker) error {
	ch, err := wp.openConsumerChannel()
	if err != nil {
		return fmt.Errorf("StartConsumer(%s): %w", queueName, err)
	}

	msgs, err := ch.Consume(
		queueName,
		"",    // consumer tag
		false, // auto-ack (подтверждаем вручную)
		false, // exclusive
		false, // no-local
		false, // no-wait
		nil,   // args
	)
	if err != nil {
		_ = ch.Close()
		return fmt.Errorf("StartConsumer(%s): %w", queueName, err)
	}

	wp.wg.Add(1)
	go func() {
		defer wp.wg.Done()
		currentCh := ch
		currentMsgs := msgs
		backoff := 1 * time.Second
		const maxBackoff = 30 * time.Second

		defer func() {
			if currentCh != nil {
				_ = currentCh.Close()
			}
		}()

		for {
			select {
			case <-wp.ctx.Done():
				wp.log.Info("consumer context cancelled, stopping loop", "queue", queueName)
				return
			case d, ok := <-currentMsgs:
				if !ok {
					if wp.ctx.Err() != nil {
						return
					}
					wp.log.Warn("messages channel closed, attempting reconnect", "queue", queueName, "backoff", backoff)
					if currentCh != nil {
						_ = currentCh.Close()
						currentCh = nil
					}

					// Авто-переподключение с экспоненциальной задержкой до восстановления RabbitMQ или остановки приложения
					select {
					case <-wp.ctx.Done():
						return
					case <-time.After(backoff):
					}

					newCh, reconnErr := wp.openConsumerChannel()
					if reconnErr != nil {
						wp.log.Error("consumer reconnect failed", "queue", queueName, "error", reconnErr)
						backoff *= 2
						if backoff > maxBackoff {
							backoff = maxBackoff
						}
						continue
					}

					newMsgs, consErr := newCh.Consume(queueName, "", false, false, false, false, nil)
					if consErr != nil {
						_ = newCh.Close()
						wp.log.Error("consumer re-subscribe failed", "queue", queueName, "error", consErr)
						backoff *= 2
						if backoff > maxBackoff {
							backoff = maxBackoff
						}
						continue
					}

					currentCh = newCh
					currentMsgs = newMsgs
					backoff = 1 * time.Second
					wp.log.Info("consumer re-subscribed successfully", "queue", queueName)
					continue
				}

				if err := worker.ProcessMessage(d); err != nil {
					wp.log.Error("worker failed to process message (routing to DLX)", "queue", queueName, "message_id", d.MessageId, "error", err)
					// requeue=false -> RabbitMQ автоматически перенаправит «отравленное сообщение» в smartrun.dlx -> smartrun.dlq
					_ = d.Nack(false, false)
				} else {
					_ = d.Ack(false)
				}
			}
		}
	}()

	wp.log.Info("started consumer", "queue", queueName)
	return nil
}

func (wp *WorkerPool) Close() {
	if wp.cancel != nil {
		wp.cancel()
	}

	wp.mu.Lock()
	if wp.conn != nil {
		_ = wp.conn.Close()
		wp.conn = nil
	}
	wp.mu.Unlock()

	wp.wg.Wait()
}
