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

type EmailWorker struct {
	emailService service.EmailService
	log          *slog.Logger
}

func NewEmailWorker(emailService service.EmailService, log *slog.Logger) *EmailWorker {
	if log == nil {
		log = slog.Default()
	}
	return &EmailWorker{
		emailService: emailService,
		log:          log.With("component", "email_worker"),
	}
}

func (w *EmailWorker) ProcessMessage(msg amqp.Delivery) error {
	var event broker.PasswordResetEvent
	if err := json.Unmarshal(msg.Body, &event); err != nil {
		return fmt.Errorf("ProcessMessage: %w", err)
	}

	w.log.Info("processing password reset email", "to", event.To)

	ctx := logger.WithContext(context.Background(), w.log)
	return w.emailService.SendPasswordResetEmail(ctx, event.To, event.ResetLink, event.UserName)
}
