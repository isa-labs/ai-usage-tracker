// Comando api: serviço HTTP que registra e consulta eventos de consumo de
// ferramentas de IA (Devin, Copilot, Bedrock) usando DynamoDB.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/config"
	"github.com/isa/ai-usage-tracker/api/internal/handler"
	"github.com/isa/ai-usage-tracker/api/internal/repository"
	"github.com/isa/ai-usage-tracker/api/internal/service"
)

func main() {
	// `api -healthcheck` consulta o próprio /health e sai com 0 ou 1. É usado
	// pelo healthcheck do Docker (a imagem final não tem shell nem curl).
	healthcheck := flag.Bool("healthcheck", false, "consulta /health local e sai")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "configuração inválida:", err)
		os.Exit(1)
	}
	if *healthcheck {
		os.Exit(runHealthcheck(cfg.Port))
	}

	log := newLogger(cfg.LogLevel)
	if err := run(cfg, log); err != nil {
		log.Error("encerrando com erro", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(cfg config.Config, log *slog.Logger) error {
	// ctx é cancelado quando o processo recebe SIGINT/SIGTERM (docker stop).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	repo, err := repository.New(ctx, cfg)
	if err != nil {
		return err
	}
	svc := service.New(repo, time.Now)

	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: handler.New(svc, log),
		// Prazos contra conexões lentas (slowloris) e respostas penduradas.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("API iniciada",
			slog.String("addr", srv.Addr), slog.String("table", cfg.Table),
			slog.String("endpoint", cfg.Endpoint), slog.String("region", cfg.Region))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		// Graceful shutdown: para de aceitar conexões novas e espera as
		// requisições em andamento terminarem (até 10 s).
		log.Info("sinal recebido, encerrando")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
}

func runHealthcheck(port string) int {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/health")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
