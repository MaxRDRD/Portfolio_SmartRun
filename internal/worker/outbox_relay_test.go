package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"SmartRun/internal/model"
)

// MockOutboxRepository мок для repository.OutboxEventRepository
type MockOutboxRepository struct {
	mock.Mock
}

func (m *MockOutboxRepository) Add(ctx context.Context, outboxEvent *model.OutboxEvent) error {
	args := m.Called(ctx, outboxEvent)
	return args.Error(0)
}

func (m *MockOutboxRepository) FetchPending(ctx context.Context, batchSize int) ([]model.OutboxEvent, error) {
	args := m.Called(ctx, batchSize)
	if events, ok := args.Get(0).([]model.OutboxEvent); ok {
		return events, args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *MockOutboxRepository) MarkAsPublished(ctx context.Context, id int64) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *MockOutboxRepository) MarkAsFailed(ctx context.Context, id int64, errStr string, retryIn time.Duration) error {
	args := m.Called(ctx, id, errStr, retryIn)
	return args.Error(0)
}

func (m *MockOutboxRepository) DeletePublishedOlderThan(ctx context.Context, olderThan time.Duration) (int64, error) {
	args := m.Called(ctx, olderThan)
	return args.Get(0).(int64), args.Error(1)
}

// MockMessageSender мок для MessageSender
type MockMessageSender struct {
	mock.Mock
}

func (m *MockMessageSender) PublishRaw(ctx context.Context, exchange, routingKey string, eventID int64, body []byte) error {
	args := m.Called(ctx, exchange, routingKey, eventID, body)
	return args.Error(0)
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestOutboxRelay_CalculateBackoff(t *testing.T) {
	relay := NewOutboxRelay(nil, nil, 0, 0, testLogger())

	tests := []struct {
		name       string
		retryCount int32
		expected   time.Duration
	}{
		{"zero retries", 0, 1 * time.Second},
		{"negative retries", -1, 1 * time.Second},
		{"1 retry", 1, 2 * time.Second},
		{"2 retries", 2, 4 * time.Second},
		{"3 retries", 3, 8 * time.Second},
		{"4 retries", 4, 16 * time.Second},
		{"5 retries", 5, 32 * time.Second},
		{"6 retries (capped at 60s)", 6, 60 * time.Second},
		{"10 retries (capped at 60s)", 10, 60 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := relay.calculateBackoff(tt.retryCount)
			assert.Equal(t, tt.expected, actual)
		})
	}
}

func TestOutboxRelay_ProcessBatch_Success(t *testing.T) {
	ctx := context.Background()
	mockRepo := new(MockOutboxRepository)
	mockSender := new(MockMessageSender)

	relay := NewOutboxRelay(mockRepo, mockSender, 10, 100*time.Millisecond, testLogger())

	events := []model.OutboxEvent{
		{
			ID:           1,
			EventType:    "user.registered",
			ExchangeName: "amq.direct",
			RoutingKey:   "users",
			Payload:      []byte(`{"user_id": 42}`),
			RetryCount:   0,
		},
	}

	mockRepo.On("FetchPending", ctx, 10).Return(events, nil).Once()
	mockSender.On("PublishRaw", ctx, "amq.direct", "users", int64(1), []byte(`{"user_id": 42}`)).Return(nil).Once()
	mockRepo.On("MarkAsPublished", ctx, int64(1)).Return(nil).Once()

	relay.processBatch(ctx)

	mockRepo.AssertExpectations(t)
	mockSender.AssertExpectations(t)
}

func TestOutboxRelay_ProcessBatch_PublishFailed(t *testing.T) {
	ctx := context.Background()
	mockRepo := new(MockOutboxRepository)
	mockSender := new(MockMessageSender)

	relay := NewOutboxRelay(mockRepo, mockSender, 10, 100*time.Millisecond, testLogger())

	events := []model.OutboxEvent{
		{
			ID:           2,
			EventType:    "workout.created",
			ExchangeName: "",
			RoutingKey:   "metrics",
			Payload:      []byte(`{"workout_id": 100}`),
			RetryCount:   1,
		},
	}

	publishErr := errors.New("rabbitmq connection lost")
	mockRepo.On("FetchPending", ctx, 10).Return(events, nil).Once()
	mockSender.On("PublishRaw", ctx, "", "metrics", int64(2), []byte(`{"workout_id": 100}`)).Return(publishErr).Once()
	mockRepo.On("MarkAsFailed", ctx, int64(2), publishErr.Error(), 2*time.Second).Return(nil).Once()

	relay.processBatch(ctx)

	mockRepo.AssertExpectations(t)
	mockSender.AssertExpectations(t)
}

func TestOutboxRelay_ProcessBatch_FetchError(t *testing.T) {
	ctx := context.Background()
	mockRepo := new(MockOutboxRepository)
	mockSender := new(MockMessageSender)

	relay := NewOutboxRelay(mockRepo, mockSender, 10, 100*time.Millisecond, testLogger())

	mockRepo.On("FetchPending", ctx, 10).Return(nil, errors.New("db error")).Once()

	relay.processBatch(ctx)

	mockRepo.AssertExpectations(t)
	mockSender.AssertNotCalled(t, "PublishRaw", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestOutboxRelay_StartAndGracefulShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	mockRepo := new(MockOutboxRepository)
	mockSender := new(MockMessageSender)

	relay := NewOutboxRelay(mockRepo, mockSender, 10, 50*time.Millisecond, testLogger())

	mockRepo.On("FetchPending", mock.Anything, 10).Return([]model.OutboxEvent{}, nil).Maybe()

	var wg sync.WaitGroup
	relay.Start(ctx, &wg)

	time.Sleep(120 * time.Millisecond)
	cancel()
	wg.Wait()
}
