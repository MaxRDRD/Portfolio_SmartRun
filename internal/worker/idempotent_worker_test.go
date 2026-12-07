package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	amqp "github.com/rabbitmq/amqp091-go"
)

// MockProcessedEventRepository мок для repository.ProcessedEventRepository
type MockProcessedEventRepository struct {
	mock.Mock
}

func (m *MockProcessedEventRepository) HasProcessed(ctx context.Context, eventID int64, consumerName string) (bool, error) {
	args := m.Called(ctx, eventID, consumerName)
	return args.Bool(0), args.Error(1)
}

func (m *MockProcessedEventRepository) MarkProcessed(ctx context.Context, eventID int64, consumerName string) error {
	args := m.Called(ctx, eventID, consumerName)
	return args.Error(0)
}

func (m *MockProcessedEventRepository) DeleteOlderThan(ctx context.Context, olderThan time.Duration) (int64, error) {
	args := m.Called(ctx, olderThan)
	return args.Get(0).(int64), args.Error(1)
}

// MockWorker мок для интерфейса Worker
type MockWorker struct {
	mock.Mock
}

func (m *MockWorker) ProcessMessage(msg amqp.Delivery) error {
	args := m.Called(msg)
	return args.Error(0)
}

func testIdempotentLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestIdempotentWorker_ProcessMessage_Success(t *testing.T) {
	mockRepo := new(MockProcessedEventRepository)
	mockNext := new(MockWorker)
	iw := NewIdempotentWorker("test_consumer", mockRepo, mockNext, testIdempotentLogger())

	msg := amqp.Delivery{
		MessageId: "101",
		Body:      []byte(`{"user_id": 42}`),
	}

	mockRepo.On("HasProcessed", mock.Anything, int64(101), "test_consumer").Return(false, nil).Once()
	mockNext.On("ProcessMessage", msg).Return(nil).Once()
	mockRepo.On("MarkProcessed", mock.Anything, int64(101), "test_consumer").Return(nil).Once()

	err := iw.ProcessMessage(msg)
	assert.NoError(t, err)

	mockRepo.AssertExpectations(t)
	mockNext.AssertExpectations(t)
}

func TestIdempotentWorker_ProcessMessage_DuplicateSkipped(t *testing.T) {
	mockRepo := new(MockProcessedEventRepository)
	mockNext := new(MockWorker)
	iw := NewIdempotentWorker("test_consumer", mockRepo, mockNext, testIdempotentLogger())

	msg := amqp.Delivery{
		MessageId: "101",
		Body:      []byte(`{"user_id": 42}`),
	}

	// Событие уже было обработано
	mockRepo.On("HasProcessed", mock.Anything, int64(101), "test_consumer").Return(true, nil).Once()

	err := iw.ProcessMessage(msg)
	assert.NoError(t, err)

	// Целевой воркер и повторная запись НЕ должны вызываться!
	mockNext.AssertNotCalled(t, "ProcessMessage", mock.Anything)
	mockRepo.AssertNotCalled(t, "MarkProcessed", mock.Anything, mock.Anything, mock.Anything)
	mockRepo.AssertExpectations(t)
}

func TestIdempotentWorker_ProcessMessage_TargetWorkerError(t *testing.T) {
	mockRepo := new(MockProcessedEventRepository)
	mockNext := new(MockWorker)
	iw := NewIdempotentWorker("test_consumer", mockRepo, mockNext, testIdempotentLogger())

	msg := amqp.Delivery{
		MessageId: "102",
		Body:      []byte(`{"user_id": 42}`),
	}

	bizErr := errors.New("database connection refused")
	mockRepo.On("HasProcessed", mock.Anything, int64(102), "test_consumer").Return(false, nil).Once()
	mockNext.On("ProcessMessage", msg).Return(bizErr).Once()

	err := iw.ProcessMessage(msg)
	assert.ErrorIs(t, err, bizErr)

	// При сбое MarkProcessed НЕ должен вызываться, чтобы брокер смог повторить доставку!
	mockRepo.AssertNotCalled(t, "MarkProcessed", mock.Anything, mock.Anything, mock.Anything)
	mockRepo.AssertExpectations(t)
	mockNext.AssertExpectations(t)
}

func TestIdempotentWorker_ProcessMessage_NoEventID(t *testing.T) {
	mockRepo := new(MockProcessedEventRepository)
	mockNext := new(MockWorker)
	iw := NewIdempotentWorker("test_consumer", mockRepo, mockNext, testIdempotentLogger())

	msg := amqp.Delivery{
		MessageId: "",
		Body:      []byte(`{"user_id": 42}`),
	}

	mockNext.On("ProcessMessage", msg).Return(nil).Once()

	err := iw.ProcessMessage(msg)
	assert.NoError(t, err)

	// При отсутствии ID дедупликация безопасно пропускается
	mockRepo.AssertNotCalled(t, "HasProcessed", mock.Anything, mock.Anything, mock.Anything)
	mockRepo.AssertNotCalled(t, "MarkProcessed", mock.Anything, mock.Anything, mock.Anything)
	mockNext.AssertExpectations(t)
}

func TestIdempotentWorker_ExtractEventID(t *testing.T) {
	iw := NewIdempotentWorker("test", nil, nil, testIdempotentLogger())

	tests := []struct {
		name     string
		msg      amqp.Delivery
		expected int64
	}{
		{
			name:     "from MessageId string",
			msg:      amqp.Delivery{MessageId: "555"},
			expected: 555,
		},
		{
			name: "from Headers int64",
			msg: amqp.Delivery{
				Headers: amqp.Table{"event_id": int64(777)},
			},
			expected: 777,
		},
		{
			name: "from Headers int32",
			msg: amqp.Delivery{
				Headers: amqp.Table{"event_id": int32(888)},
			},
			expected: 888,
		},
		{
			name:     "missing id",
			msg:      amqp.Delivery{},
			expected: -1,
		},
		{
			name:     "invalid MessageId string",
			msg:      amqp.Delivery{MessageId: "not-a-number"},
			expected: -1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := iw.extractEventID(tt.msg)
			assert.Equal(t, tt.expected, actual)
		})
	}
}
