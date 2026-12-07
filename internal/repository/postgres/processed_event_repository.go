package postgres

import (
	"SmartRun/internal/repository"
	"context"
	"fmt"
	"time"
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

// DeleteOlderThan удаляет старые записи дедупликации (Retention Policy)
func (p *ProcessedEventRepository) DeleteOlderThan(ctx context.Context, olderThan time.Duration) (int64, error) {
	cutoff := time.Now().UTC().Add(-olderThan)
	query := `
		DELETE FROM processed_events
		WHERE processed_at < $1;
	`

	cmdTag, err := p.db.Exec(ctx, query, cutoff)
	if err != nil {
		return 0, fmt.Errorf("processedEventRepo.DeleteOlderThan: %w", err)
	}

	return cmdTag.RowsAffected(), nil
}
