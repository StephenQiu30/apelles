package agent

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	taskhttp "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/http/tasks"
	kafkadispatch "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/kafka"
	taskdb "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/tasks"
	"github.com/StephenQiu30/apelles/backend/internal/agent/application/tasks"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

type TaskConfig struct {
	token   string
	topic   string
	lease   time.Duration
	brokers []string
}

func LoadTaskConfig() (*TaskConfig, error) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("AGENT_ENABLED")), "false") {
		return nil, nil
	}
	switch os.Getenv("AGENT_TASKS_ENABLED") {
	case "", "false":
		return nil, nil
	case "true":
	default:
		return nil, errors.New("AGENT_TASKS_ENABLED must be true or false")
	}
	cfg := &TaskConfig{
		token: strings.TrimSpace(os.Getenv("AGENT_SERVICE_TOKEN")),
		topic: strings.TrimSpace(os.Getenv("AGENT_TASK_TOPIC")),
		lease: 2 * time.Minute,
	}
	if cfg.token == "" {
		return nil, errors.New("Agent tasks require AGENT_SERVICE_TOKEN")
	}
	if cfg.topic == "" {
		cfg.topic = tasks.DefaultTopic
	}
	for _, broker := range strings.Split(os.Getenv("KAFKA_BROKERS"), ",") {
		if broker = strings.TrimSpace(broker); broker == "" {
			return nil, errors.New("Agent tasks require KAFKA_BROKERS")
		}
		cfg.brokers = append(cfg.brokers, broker)
	}
	if raw := os.Getenv("AGENT_STEP_LEASE"); raw != "" {
		lease, err := time.ParseDuration(raw)
		if err != nil || lease < 10*time.Second || lease > time.Hour {
			return nil, errors.New("AGENT_STEP_LEASE must be between 10s and 1h")
		}
		cfg.lease = lease
	}
	return cfg, nil
}

type TaskModule struct {
	cfg    *TaskConfig
	store  taskdb.Store
	client *kgo.Client
}

func NewTasks(pool *pgxpool.Pool, cfg *TaskConfig) (*TaskModule, error) {
	if cfg == nil {
		return nil, nil
	}
	client, err := kgo.NewClient(kgo.SeedBrokers(cfg.brokers...), kgo.RecordDeliveryTimeout(10*time.Second))
	if err != nil {
		return nil, err
	}
	return &TaskModule{cfg: cfg, store: taskdb.Store{Pool: pool}, client: client}, nil
}

func (m *TaskModule) RegisterRoutes(router *gin.Engine) {
	taskhttp.Register(router, m.store, m.cfg.token, m.cfg.lease)
}

func (m *TaskModule) Run(ctx context.Context) {
	kafkadispatch.Publish(ctx, m.client, m.cfg.topic, m.store)
}

func (m *TaskModule) Close() { m.client.Close() }
