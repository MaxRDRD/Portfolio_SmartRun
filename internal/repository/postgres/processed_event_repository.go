package postgres

import (
	"SmartRun/internal/repository"
	"context"
	"fmt"
)

var _ repository.ProcessedEventRepository = (*ProcessedEventRepository)(nil)

type ProcessedEventRepository struct {
	db repository.DB
}

func NewProcessedEventRepository(db repository.DB) repository.ProcessedEventRepository {
	return &ProcessedEventRepository{db: db}
}

func (p *ProcessedEventRepository) HasProcessed(ctx context.Context, eventID int64, consumerName string) (bool, error) {
	query := `
		SELECT EXISTS(
			SELECT 1 FROM processed_events 
			WHERE event_id = $1 AND consumer_name = $2
		);
	`
	var exists bool
	err := p.db.QueryRow(ctx, query, eventID, consumerName).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("processedEventRepo.HasProcessed: %w", err)
	}
	return exists, nil
}

func (p *ProcessedEventRepository) MarkProcessed(ctx context.Context, eventID int64, consumerName string) error {
	query := `
		INSERT INTO processed_events (event_id, consumer_name) 
		VALUES ($1, $2) 
		ON CONFLICT (event_id, consumer_name) DO NOTHING;
	`
	_, err := p.db.Exec(ctx, query, eventID, consumerName)
	if err != nil {
		return fmt.Errorf("processedEventRepo.MarkProcessed: %w", err)
	}
	return nil
}
