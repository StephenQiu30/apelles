// Package tasks persists Agent steps and their transactional outbox.
package tasks

import (
	"context"
	"errors"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/agent/application/tasks"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	Pool *pgxpool.Pool
}

const taskColumns = `t.id,s.id,s.status,s.result,s.failure,s.attempts,t.created_at,s.finished_at`

func scanTask(row pgx.Row) (t tasks.Task, err error) {
	err = row.Scan(&t.ID, &t.StepID, &t.Status, &t.Result, &t.Failure, &t.Attempts, &t.CreatedAt, &t.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tasks.ErrNotFound
	}
	return t, err
}

func (s Store) Create(ctx context.Context, requestID, prompt string) (tasks.Task, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return tasks.Task{}, err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO agent_tasks(request_id,prompt) VALUES ($1,$2)
 ON CONFLICT (request_id) DO UPDATE SET request_id=EXCLUDED.request_id
 WHERE agent_tasks.prompt=EXCLUDED.prompt RETURNING id`, requestID, prompt).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return tasks.Task{}, tasks.ErrConflict
	}
	if err != nil {
		return tasks.Task{}, err
	}
	_, err = tx.Exec(ctx, `WITH inserted AS (
 INSERT INTO agent_task_steps(task_id) VALUES ($1) ON CONFLICT (task_id) DO NOTHING RETURNING id
 ) INSERT INTO agent_task_outbox(step_id) SELECT id FROM inserted`, id)
	if err != nil {
		return tasks.Task{}, err
	}
	task, err := scanTask(tx.QueryRow(ctx, `SELECT `+taskColumns+` FROM agent_tasks t JOIN agent_task_steps s ON s.task_id=t.id WHERE t.id=$1`, id))
	if err != nil {
		return tasks.Task{}, err
	}
	return task, tx.Commit(ctx)
}

func (s Store) Get(ctx context.Context, id string) (tasks.Task, error) {
	return scanTask(s.Pool.QueryRow(ctx, `SELECT `+taskColumns+` FROM agent_tasks t JOIN agent_task_steps s ON s.task_id=t.id WHERE t.id=$1`, id))
}

func (s Store) Claim(ctx context.Context, event tasks.Dispatch, lease time.Duration) (tasks.Claim, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return tasks.Claim{}, err
	}
	defer tx.Rollback(ctx)
	var claim tasks.Claim
	var expired bool
	err = tx.QueryRow(ctx, `SELECT s.status,t.prompt,COALESCE(s.lease_until<=clock_timestamp(),false)
 FROM agent_task_steps s JOIN agent_tasks t ON t.id=s.task_id JOIN agent_task_outbox o ON o.step_id=s.id
 WHERE t.id=$1 AND s.id=$2 AND o.id=$3 FOR UPDATE OF s`, event.RunID, event.StepID, event.EventID).Scan(&claim.Status, &claim.Prompt, &expired)
	if errors.Is(err, pgx.ErrNoRows) {
		return tasks.Claim{}, tasks.ErrNotFound
	}
	if err != nil {
		return tasks.Claim{}, err
	}
	switch claim.Status {
	case tasks.Pending:
		claim.Status = "execute"
		claim.LeaseMs = lease.Milliseconds()
		err = tx.QueryRow(ctx, `UPDATE agent_task_steps SET status='running',attempts=attempts+1,
  claim_token=gen_random_uuid(),lease_until=clock_timestamp()+($2::bigint * interval '1 millisecond')
  WHERE id=$1 RETURNING claim_token`, event.StepID, claim.LeaseMs).Scan(&claim.Token)
	case tasks.Running:
		if !expired {
			return tasks.Claim{}, tasks.ErrConflict
		}
		// The provider may have received the request. Record the unknown outcome before acknowledging Kafka.
		_, err = tx.Exec(ctx, `UPDATE agent_task_steps SET status='failed',failure='execution_unknown',
  finished_at=clock_timestamp() WHERE id=$1`, event.StepID)
		fallthrough
	default:
		claim = tasks.Claim{Status: "settled"}
	}
	if err != nil {
		return tasks.Claim{}, err
	}
	return claim, tx.Commit(ctx)
}

func (s Store) Complete(ctx context.Context, runID, stepID string, receipt tasks.Receipt) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE agent_task_steps SET status=$4,result=$5,failure=$6,finished_at=clock_timestamp()
 WHERE task_id=$1 AND id=$2 AND claim_token=$3 AND status='running' AND lease_until>clock_timestamp()`,
		runID, stepID, receipt.Token, receipt.Status, receipt.Result, receipt.Failure)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var same bool
	err = s.Pool.QueryRow(ctx, `SELECT COALESCE(claim_token=$3,false) AND status=$4 AND result=$5 AND failure=$6
 FROM agent_task_steps WHERE task_id=$1 AND id=$2`, runID, stepID, receipt.Token, receipt.Status, receipt.Result, receipt.Failure).Scan(&same)
	if errors.Is(err, pgx.ErrNoRows) {
		return tasks.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !same {
		return tasks.ErrConflict
	}
	return nil
}

func (s Store) Pending(ctx context.Context) ([]tasks.Dispatch, error) {
	rows, err := s.Pool.Query(ctx, `SELECT o.id,s.task_id,s.id FROM agent_task_outbox o
 JOIN agent_task_steps s ON s.id=o.step_id WHERE o.published_at IS NULL ORDER BY o.created_at,o.id LIMIT 32`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []tasks.Dispatch
	for rows.Next() {
		event := tasks.Dispatch{Version: 1}
		if err := rows.Scan(&event.EventID, &event.RunID, &event.StepID); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s Store) MarkPublished(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE agent_task_outbox SET published_at=clock_timestamp() WHERE id=$1 AND published_at IS NULL`, id)
	return err
}
