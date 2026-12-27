package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/config"
	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/store"
	"github.com/thiagoa261/container-control/internal/web"
)

const shutdownTimeout = 30 * time.Second

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("ler o .env: %w", err)
	}

	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}

	switch command {
	case "serve":
		cfg, err := config.Load(os.Getenv)
		if err != nil {
			return err
		}

		return serve(cfg)
	case "healthcheck":
		return healthcheck(cmp.Or(os.Getenv("PORT"), "3000"))
	case "disable-2fa":
		cfg, err := config.Load(os.Getenv)
		if err != nil {
			return err
		}

		return disableTwoFactor(cfg)
	default:
		return errors.New("uso: container-control [serve | healthcheck | disable-2fa]")
	}
}

// disableTwoFactor é a saída para quem perdeu o celular e os códigos de recuperação.
func disableTwoFactor(cfg config.Config) error {
	ctx := context.Background()

	db, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()

	user, err := db.UserByName(ctx, cfg.AdminUser)
	if err != nil {
		return err
	}

	if err := db.DisableTwoFactor(ctx, user.ID); err != nil {
		return err
	}

	fmt.Println("Login em dois fatores desligado para", user.Username)

	return nil
}

// healthcheck existe porque a imagem final não tem curl nem wget.
func healthcheck(port string) error {
	client := http.Client{Timeout: 3 * time.Second}

	response, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("o painel respondeu %s", response.Status)
	}

	return nil
}

func serve(cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := auth.SyncAdmin(ctx, db, cfg.AdminUser, cfg.AdminPassword); err != nil {
		return fmt.Errorf("preparar o usuário do painel: %w", err)
	}

	engine, err := docker.New(db)
	if err != nil {
		return err
	}
	defer engine.Close()

	if err := engine.RecoverInterrupted(ctx); err != nil {
		slog.Warn("não foi possível conferir trocas interrompidas", "erro", err)
	}

	service := containers.New(engine, db)

	var background sync.WaitGroup
	background.Go(func() { engine.KeepRemembering(ctx) })
	background.Go(func() { schedule.NewRunner(db, service, cfg.Location).Run(ctx) })
	defer func() {
		stop()
		background.Wait()
	}()

	server := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Port),
		Handler: web.NewServer(web.Deps{
			Store:        db,
			Sessions:     auth.NewSessions(db),
			ServerName:   cfg.ServerName,
			CookieSecure: cfg.CookieSecure,
			TrustProxy:   cfg.TrustProxy,
			Location:     cfg.Location,
			Containers:   service,

			EncryptionKey: cfg.EncryptionKey,
		}),
		// Encerra as conexões de tempo real no desligamento; as ações em andamento continuam até o fim.
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
	}

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("painel no ar", "porta", cfg.Port)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	deadline, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := server.Shutdown(deadline); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	return nil
}
