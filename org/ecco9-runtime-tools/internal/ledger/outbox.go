package ledger

import (
	"context"
	"fmt"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

// OutboxPublisher dispatches redacted echo.tools.* events (e.g., to NATS JetStream).
type OutboxPublisher interface {
	PublishRedacted(ctx context.Context, topic string, event *toolsv1.RedactedToolEvent) error
}

// OutboxRelay drains unpublished transactional outbox rows idempotently.
type OutboxRelay struct {
	store     Ledger
	publisher OutboxPublisher
	batchSize int
}

func NewOutboxRelay(store Ledger, publisher OutboxPublisher, batchSize int) *OutboxRelay {
	if batchSize <= 0 {
		batchSize = 32
	}
	return &OutboxRelay{
		store:     store,
		publisher: publisher,
		batchSize: batchSize,
	}
}

// RelayOnce publishes up to batchSize pending echo.tools.* outbox entries.
// Failed publications increment attempt_count and remain unpublished for safe idempotent retry.
func (r *OutboxRelay) RelayOnce(ctx context.Context) (published int, failed int, err error) {
	pending, err := r.store.ListUnpublishedOutbox(ctx, r.batchSize)
	if err != nil {
		return 0, 0, err
	}
	for _, msg := range pending {
		if err := ValidateOutboxTopic(msg.Topic); err != nil {
			_ = r.store.IncrementOutboxAttempt(ctx, msg.OutboxID)
			failed++
			continue
		}
		if err := r.publisher.PublishRedacted(ctx, msg.Topic, msg.Event); err != nil {
			_ = r.store.IncrementOutboxAttempt(ctx, msg.OutboxID)
			failed++
			continue
		}
		if err := r.store.MarkOutboxPublished(ctx, msg.OutboxID); err != nil {
			return published, failed, fmt.Errorf("mark outbox published %s: %w", msg.OutboxID, err)
		}
		published++
	}
	return published, failed, nil
}
