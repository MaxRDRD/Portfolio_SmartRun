package repository

import "context"

type ProcessedEventRepository interface {
	HasProcessed(ctx context.Context, eventID int64, consumerName string) (bool, error)
	MarkProcessed(ctx context.Context, eventID int64, consumerName string) error
}
