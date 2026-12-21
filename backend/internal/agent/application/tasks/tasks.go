// Package tasks defines the persisted Agent task and delivery contracts.
package tasks

import (
	"errors"
	"time"
)

const (
	Pending   = "pending"
	Running   = "running"
	Succeeded = "succeeded"
	Failed    = "failed"

	DefaultTopic = "apelles.agent.steps"
)

var (
	ErrNotFound = errors.New("agent task not found")
	ErrConflict = errors.New("agent task state conflict")
)

type Task struct {
	ID         string     `json:"id"`
	StepID     string     `json:"stepId"`
	Status     string     `json:"status"`
	Result     string     `json:"result,omitempty"`
	Failure    string     `json:"failure,omitempty"`
	Attempts   int        `json:"attempts"`
	CreatedAt  time.Time  `json:"createdAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type Dispatch struct {
	Version int    `json:"version"`
	EventID string `json:"eventId"`
	RunID   string `json:"runId"`
	StepID  string `json:"stepId"`
}

type Claim struct {
	Status  string `json:"status"`
	Token   string `json:"token,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
	LeaseMs int64  `json:"leaseMs,omitempty"`
}

type Receipt struct {
	Token   string `json:"token" binding:"required,uuid"`
	Status  string `json:"status" binding:"required,oneof=succeeded failed"`
	Result  string `json:"result" binding:"max=16384"`
	Failure string `json:"failure" binding:"omitempty,oneof=model_failed timeout"`
}
