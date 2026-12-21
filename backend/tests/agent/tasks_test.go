package agent_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	taskdb "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/tasks"
	"github.com/StephenQiu30/apelles/backend/internal/agent/application/tasks"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTaskReceiptIsIdempotent(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated PostgreSQL TEST_DATABASE_URL required")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := taskdb.Store{Pool: pool}
	requestID := t.Name() + time.Now().Format(time.RFC3339Nano)
	task, err := store.Create(ctx, requestID, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := pool.Exec(context.WithoutCancel(ctx), `DELETE FROM agent_tasks WHERE id=$1`, task.ID); err != nil {
			t.Error(err)
		}
	}()
	duplicate, err := store.Create(ctx, requestID, "test")
	if err != nil || duplicate.ID != task.ID {
		t.Fatalf("duplicate: %+v, %v", duplicate, err)
	}
	if _, err := store.Create(ctx, requestID, "different"); !errors.Is(err, tasks.ErrConflict) {
		t.Fatalf("request conflict: %v", err)
	}
	event := tasks.Dispatch{Version: 1, RunID: task.ID, StepID: task.StepID}
	if err := pool.QueryRow(ctx, `SELECT id FROM agent_task_outbox WHERE step_id=$1`, task.StepID).Scan(&event.EventID); err != nil {
		t.Fatal(err)
	}

	claims := make(chan tasks.Claim, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			claim, err := store.Claim(ctx, event, time.Minute)
			if errors.Is(err, tasks.ErrConflict) {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			claims <- claim
		})
	}
	group.Wait()
	if len(claims) != 1 {
		t.Fatalf("got %d claims", len(claims))
	}
	claim := <-claims
	receipt := tasks.Receipt{Status: tasks.Succeeded, Result: "answer", Token: claim.Token}
	if err := store.Complete(ctx, task.ID, task.StepID, receipt); err != nil {
		t.Fatal(err)
	}
	first, err := store.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Complete(ctx, task.ID, task.StepID, receipt); err != nil {
		t.Fatal(err)
	}
	receipt.Result = "conflicting answer"
	if err := store.Complete(ctx, task.ID, task.StepID, receipt); !errors.Is(err, tasks.ErrConflict) {
		t.Fatalf("receipt conflict: %v", err)
	}
	replay, err := store.Claim(ctx, event, time.Minute)
	if err != nil || replay.Status != "settled" {
		t.Fatalf("replayed dispatch: %+v, %v", replay, err)
	}
	last, err := store.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if last.Attempts != 1 || last.Status != tasks.Succeeded || last.Result != "answer" || first.FinishedAt == nil ||
		last.FinishedAt == nil || !first.FinishedAt.Equal(*last.FinishedAt) {
		t.Fatalf("result changed: %+v -> %+v", first, last)
	}
}
