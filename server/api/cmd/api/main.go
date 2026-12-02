package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"kanshan.local/api/internal/envfile"
	"kanshan.local/api/internal/handler"
	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	envFile := flag.String("env-file-if-exists", "", "从可选的本地 .env 文件读取服务端配置")
	flag.Parse()
	if *envFile != "" {
		err := envfile.Load(*envFile, func(key string) bool {
			return strings.HasPrefix(key, "DEEPSEEK_") || strings.HasPrefix(key, "LLM_") || strings.HasPrefix(key, "ZHIHU_") ||
				key == "HTTP_ADDR" || key == "SQLITE_PATH" || key == "COOKIE_SECURE"
		})
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dbPath := os.Getenv("SQLITE_PATH")
	if dbPath == "" {
		dbPath = "data/kanshan.db"
	}
	db, err := repository.OpenSQLite(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := repository.RecoverInterrupted(ctx, db); err != nil {
		return err
	}

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18080"
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           handler.NewRouter(db, provider.FromEnv()),
		ReadHeaderTimeout: 5 * time.Second,
	}
	stopped := make(chan error, 1)
	go func() {
		log.Printf("API listening on %s", addr)
		stopped <- server.ListenAndServe()
	}()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
