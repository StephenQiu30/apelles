// Command apelles runs the apelles modular backend.
package main

//go:generate go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g main.go --parseInternal --parseDependencyLevel 3 -o ../../api --outputTypes go,json --quiet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	_ "github.com/StephenQiu30/apelles/backend/api" // Register the generated Swagger document.
	"github.com/StephenQiu30/apelles/backend/internal/agent"
	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/creation"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/config"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
	"github.com/gin-gonic/gin"
)

// @title apelles API
// @version 0.1.0
// @description Modular backend for apelles. Sign in through POST /api/identity/sessions.
// @description Browser requests use the HttpOnly ai2_session cookie. Each response includes X-Request-ID.
// @BasePath /
// @securityDefinitions.apikey SessionCookie
// @in header
// @name Cookie
// @description On the wire: ai2_session=<opaque token>. Browsers send this cookie automatically.
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		slog.Error("Server stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load server configuration: %w", err)
	}
	agentCfg, err := agent.LoadConfig()
	if err != nil {
		return fmt.Errorf("load agent configuration: %w", err)
	}
	var taskCfg *agent.TaskConfig
	if !agentCfg.Disabled {
		taskCfg, err = agent.LoadTaskConfig()
		if err != nil {
			return fmt.Errorf("load Agent task configuration: %w", err)
		}
	}
	assetStorage, err := creation.LoadAssetStorage()
	if err != nil {
		return fmt.Errorf("load asset storage: %w", err)
	}
	startupCtx, cancelStartup := context.WithTimeout(ctx, 15*time.Second)
	defer cancelStartup()
	db, err := postgres.Open(startupCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	pool := db.Pool
	taskModule, err := agent.NewTasks(pool, taskCfg)
	if err != nil {
		return fmt.Errorf("initialize Agent task module: %w", err)
	}
	if taskModule != nil {
		defer taskModule.Close()
	}

	accounts := identity.New(pool, db.GORM, identity.Config{
		CookieSecure:    cfg.CookieSecure,
		DevExposeTokens: cfg.DevExposeTokens,
		AuthLimit:       cfg.RateLimitAuthMax,
		MailLimit:       cfg.RateLimitMailMax,
		RateLimitWindow: cfg.RateLimitWindow,
		SMTP: identity.SMTPConfig{
			Host:     cfg.SMTPHost,
			Port:     cfg.SMTPPort,
			User:     cfg.SMTPUser,
			Password: cfg.SMTPPassword,
			From:     cfg.SMTPFrom,
			Timeout:  cfg.HTTPTimeout,
		},
	})
	if cfg.BootstrapAdminEmail != "" {
		if _, err := accounts.BootstrapAdmin(startupCtx, cfg.BootstrapAdminEmail, cfg.BootstrapAdminPassword); err != nil {
			return fmt.Errorf("initialize admin account: %w", err)
		}
	}
	cancelStartup()

	gin.SetMode(gin.ReleaseMode)
	var workers sync.WaitGroup
	lifecycle, stopWorkers := context.WithCancel(ctx)
	defer func() { stopWorkers(); workers.Wait() }()
	router := app.New(pool, accounts, app.Options{
		Lifecycle:             lifecycle,
		Background:            &workers,
		Agent:                 *agentCfg,
		AgentTasks:            taskModule,
		AssetStorage:          assetStorage,
		PlaybackSigningSecret: cfg.PlaybackSigningSecret,
		PaymentWebhookSecret:  cfg.PaymentWebhookSecret,
		SwaggerEnabled:        cfg.SwaggerEnabled,
	})

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: cfg.HTTPTimeout,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       time.Minute,
	}
	return serve(ctx, httpServer, cfg.ShutdownTimeout)
}

func serve(ctx context.Context, httpServer *http.Server, shutdownTimeout time.Duration) error {
	var listenerConfig net.ListenConfig
	listener, err := listenerConfig.Listen(ctx, "tcp", httpServer.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", httpServer.Addr, err)
	}
	serving, stop := context.WithCancel(ctx)
	shutdown := make(chan error, 1)
	go func() {
		<-serving.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			shutdown <- errors.Join(fmt.Errorf("shut down HTTP server: %w", err), httpServer.Close())
			return
		}
		shutdown <- nil
	}()

	slog.Info("HTTP server listening", "address", listener.Addr())
	err = httpServer.Serve(listener)
	stop()
	shutdownErr := <-shutdown
	if !errors.Is(err, http.ErrServerClosed) {
		return errors.Join(fmt.Errorf("serve HTTP: %w", err), shutdownErr)
	}
	return shutdownErr
}
