package repository

import (
	"context"
	"time"
)

type ProcessedEventRepository interface {
	HasProcessed(ctx context.Context, eventID int64, consumerName string) (bool, error)
	MarkProcessed(ctx context.Context, eventID int64, consumerName string) error
	DeleteOlderThan(ctx context.Context, olderThan time.Duration) (int64, error)
}
