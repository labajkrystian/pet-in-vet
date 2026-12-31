// Command worker runs the scheduled petInVet jobs: the daily reminder job (ADR-006).
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/labajkrystian/pet-in-vet/api/internal/config"
	"github.com/labajkrystian/pet-in-vet/api/internal/db"
	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/push"
	"github.com/labajkrystian/pet-in-vet/api/internal/reminders"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Getenv, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		stop()
		os.Exit(1)
	}
}

// run blocks until ctx is cancelled. Configuration errors are returned before anything starts.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer) error {
	cfg, err := config.LoadWorker(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(cfg, logOut)
	slog.SetDefault(logger)

	pool, err := db.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	sender, err := mail.NewSMTPSender(mail.SMTPConfig{
		Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.MailFrom,
	})
	if err != nil {
		return err
	}
	pushSender, err := push.SenderFromConfig(cfg)
	if err != nil {
		return err
	}
	pushSvc := push.NewService(push.NewPgStore(pool), pushSender, logger)
	runner := reminders.NewRunner(reminders.NewPgStore(pool), sender, cfg.AppBaseURL, logger, reminders.WithNotifier(pushSvc))

	runOnce := func() {
		if _, err := runner.Run(ctx, time.Now()); err != nil && ctx.Err() == nil {
			logger.Error("reminder job failed", slog.String("error", err.Error()))
		}
	}
	if cfg.ReminderRunOnStart {
		runOnce()
	}
	for {
		next := reminders.NextRun(time.Now(), cfg.ReminderHourUTC)
		logger.Info("next reminder job", slog.Time("at", next))
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			logger.Info("worker stopped")
			return nil
		case <-timer.C:
			runOnce()
			// Move past the scheduled minute so one run is never repeated.
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
			}
		}
	}
}

func newLogger(cfg config.Config, out io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(out, opts))
	}
	return slog.New(slog.NewJSONHandler(out, opts))
}
