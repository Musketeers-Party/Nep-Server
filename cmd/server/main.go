package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/internal/config"
	"nep-server/internal/database"
)

// @title Nép API
// @version 1.0
// @description Discover, unlock and share location-based Gems.
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Enter Bearer followed by a space and your access token.
func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger, os.Args[1:]); err != nil {
		logger.Error("server stopped with an error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := database.Open(cfg.SupabaseURL, cfg.SupabaseKey)
	if err != nil {
		return errors.New("could not initialize the Supabase client")
	}
	container := &app.Container{Config: cfg, Logger: logger, DB: db}
	if len(args) != 0 {
		if len(args) != 2 || args[0] != "create-user" {
			return errors.New("usage: server [create-user USERNAME (password on stdin)]")
		}
		password, err := bufio.NewReader(io.LimitReader(os.Stdin, 75)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		password = strings.TrimSuffix(strings.TrimSuffix(password, "\n"), "\r")
		identity, err := auth.NewModule(container)
		if err != nil {
			return err
		}
		return identity.CreateAccount(ctx, args[1], []byte(password))
	}
	handler, err := endpointLoad(container)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	exited := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", server.Addr)
		exited <- server.ListenAndServe()
	}()
	select {
	case err := <-exited:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
	}
	return nil
}
