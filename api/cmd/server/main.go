// Command server runs the petInVet HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/clinics"
	"github.com/labajkrystian/pet-in-vet/api/internal/config"
	"github.com/labajkrystian/pet-in-vet/api/internal/db"
	"github.com/labajkrystian/pet-in-vet/api/internal/documents"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/push"
	"github.com/labajkrystian/pet-in-vet/api/internal/remindersapi"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
	"github.com/labajkrystian/pet-in-vet/api/internal/storage"
	"github.com/labajkrystian/pet-in-vet/api/internal/timeline"
	"github.com/labajkrystian/pet-in-vet/api/internal/vaccinations"
	"github.com/labajkrystian/pet-in-vet/api/internal/visits"
	"github.com/labajkrystian/pet-in-vet/api/internal/weights"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Getenv, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		stop()
		os.Exit(1)
	}
}

// run starts the API and blocks until ctx is cancelled, then shuts down gracefully.
// Configuration errors are returned before anything is started.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer) error {
	cfg, err := config.Load(getenv)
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
	tokens := auth.NewTokens(cfg.JWTSecret)
	authSvc, err := auth.NewService(repository.New(pool), tokens,
		auth.WithMailer(sender, cfg.AppBaseURL), auth.WithLogger(logger))
	if err != nil {
		return err
	}
	authHandler := auth.NewHandler(authSvc, cfg.CookieSecure, auth.WithProtection(auth.NewProtection(auth.ProtectionConfig{})))
	petsStore := pets.NewPgStore(pool)
	petsSvc := pets.NewService(petsStore)
	petsHandler := pets.NewHandler(petsSvc, tokens)
	membersHandler := pets.NewMemberHandler(pets.NewMemberService(petsSvc, petsStore,
		pets.WithMailer(sender, cfg.AppBaseURL), pets.WithLogger(logger)), tokens)

	clinicsHandler := clinics.NewHandler(clinics.NewService(clinics.NewPgStore(pool)), tokens)

	visitsHandler := visits.NewHandler(visits.NewService(visits.NewPgStore(pool)), petsSvc, tokens)

	docsStorage := storage.New(storage.Config{
		Endpoint: cfg.S3Endpoint, PublicEndpoint: cfg.S3PublicEndpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey,
	})
	documentsHandler := documents.NewHandler(documents.NewService(documents.NewPgStore(pool), docsStorage), petsSvc, tokens)

	weightsHandler := weights.NewHandler(weights.NewService(weights.NewPgStore(pool)), petsSvc, tokens)

	remindersHandler := remindersapi.NewHandler(remindersapi.NewAPIService(remindersapi.NewPgAPIStore(pool)), tokens)

	vaccinationsHandler := vaccinations.NewHandler(vaccinations.NewService(vaccinations.NewPgStore(pool)), petsSvc, tokens)

	timelineHandler := timeline.NewHandler(timeline.NewService(timeline.NewPgStore(pool)), petsSvc, tokens)

	pushHandler := push.NewHandler(push.NewService(push.NewPgStore(pool), nil, logger), tokens)

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpserver.NewRouter(logger, httpserver.WithRoutes(authHandler.Routes), httpserver.WithRoutes(petsHandler.Routes),
			httpserver.WithRoutes(membersHandler.Routes), httpserver.WithRoutes(clinicsHandler.Routes),
			httpserver.WithRoutes(visitsHandler.Routes), httpserver.WithRoutes(weightsHandler.Routes),
			httpserver.WithRoutes(vaccinationsHandler.Routes), httpserver.WithRoutes(timelineHandler.Routes),
			httpserver.WithRoutes(documentsHandler.Routes), httpserver.WithRoutes(pushHandler.Routes),
			httpserver.WithRoutes(remindersHandler.Routes)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", slog.String("addr", cfg.HTTPAddr))
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down", slog.Duration("timeout", cfg.ShutdownTimeout))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	logger.Info("server stopped")
	return nil
}

func newLogger(cfg config.Config, out io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(out, opts))
	}
	return slog.New(slog.NewJSONHandler(out, opts))
}
