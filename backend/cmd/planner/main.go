// Команда planner — сервис планировщика: HTTP API, вебхук Telegram, уведомления и статика WebApp.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // часовые пояса внутри бинарника: в образе их может не быть

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/bot"
	"github.com/arrowwhi/planer_bot/backend/internal/config"
	"github.com/arrowwhi/planer_bot/backend/internal/httpapi"
	"github.com/arrowwhi/planer_bot/backend/internal/migrate"
	"github.com/arrowwhi/planer_bot/backend/internal/notify"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
)

func main() {
	if err := run(); err != nil {
		slog.Error("сервис остановлен с ошибкой", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(cfg.AllowedIDs) == 0 {
		slog.Warn("ALLOWED_TELEGRAM_IDS пуст: доступ закрыт всем")
	}
	db, err := app.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := migrate.Up(ctx, db); err != nil {
		return err
	}

	svc := app.New(db, cfg.AllowedIDs)
	tg := telegram.NewClient(cfg.BotToken)
	b := &bot.Bot{Service: svc, Telegram: tg, PublicURL: cfg.PublicURL}
	n := &notify.Notifier{Service: svc, Telegram: tg, PublicURL: cfg.PublicURL}

	srv := &http.Server{
		Addr: ":" + cfg.Port,
		Handler: httpapi.New(httpapi.Options{
			Service: svc, BotToken: cfg.BotToken, WebhookSecret: cfg.WebhookSecret,
			StaticDir: cfg.StaticDir, OnUpdate: b.Handle,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	var wg sync.WaitGroup
	wg.Go(func() { n.Run(ctx) })
	if cfg.PublicURL != "" {
		wg.Go(func() { registerBot(ctx, tg, cfg) })
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("сервис запущен", "port", cfg.Port)

	select {
	case err = <-failed:
	case <-ctx.Done():
		slog.Info("остановка")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err = srv.Shutdown(shutdownCtx)
	}
	stop()
	wg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// registerBot сообщает Telegram адрес вебхука и меню команд. Сбой не мешает работе API.
func registerBot(ctx context.Context, tg telegram.Client, cfg *config.Config) {
	if err := tg.SetWebhook(ctx, cfg.PublicURL+"/telegram/webhook/"+cfg.WebhookSecret); err != nil {
		slog.Warn("не удалось установить вебхук", "err", err)
	}
	if err := tg.SetMyCommands(ctx, bot.Commands); err != nil {
		slog.Warn("не удалось задать команды бота", "err", err)
	}
}
