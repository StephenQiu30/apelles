// Package kafka publishes persisted Agent step dispatches.
package kafka

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/agent/application/tasks"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	basePollInterval = time.Second
	maxRetryBackoff  = 30 * time.Second
)

type Outbox interface {
	Pending(context.Context) ([]tasks.Dispatch, error)
	MarkPublished(context.Context, string) error
}

func Publish(ctx context.Context, client *kgo.Client, topic string, outbox Outbox) {
	interval := basePollInterval
	consecutiveFailures := 0
	for ctx.Err() == nil {
		err := publishBatch(ctx, client, topic, outbox)
		if err != nil && ctx.Err() == nil {
			consecutiveFailures++
			if consecutiveFailures == 1 || interval >= maxRetryBackoff {
				slog.Warn("Agent outbox publish failed", "error", err, "retryIn", interval.String())
			}
			interval = min(interval*2, maxRetryBackoff)
		} else {
			if consecutiveFailures > 0 {
				slog.Info("Agent outbox publish recovered")
			}
			consecutiveFailures = 0
			interval = basePollInterval
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

func publishBatch(ctx context.Context, client *kgo.Client, topic string, outbox Outbox) error {
	events, err := outbox.Pending(ctx)
	if err != nil {
		return err
	}
	for _, event := range events {
		value, err := json.Marshal(event)
		if err != nil {
			return err
		}
		record := &kgo.Record{Topic: topic, Key: []byte(event.RunID), Value: value}
		if err = client.ProduceSync(ctx, record).FirstErr(); err != nil {
			return err
		}
		if err = outbox.MarkPublished(ctx, event.EventID); err != nil {
			return err
		}
	}
	return nil
}
