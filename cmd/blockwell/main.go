// Command blockwell serves a 3D falling-block game for one player.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/chavo1/substrate-blockwell/internal/server"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	data := flag.String("data", "./data", "directory for the saved game")
	nameFile := flag.String("actor-name-file", "/run/ate/actor-name", "file holding the actor's name")
	wait := flag.Bool("wait-on-sigterm", false, "stay alive on SIGTERM so Substrate can suspend the actor")
	flag.Parse()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	if err := run(*addr, *data, *nameFile, *wait); err != nil {
		slog.Error("blockwell stopped", "error", err)
		os.Exit(1)
	}
}

func run(addr, data, nameFile string, wait bool) error {
	game, err := server.New(server.Config{DataDir: data, ActorNameFile: nameFile})
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           game.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		for sig := range sigs {
			if sig == syscall.SIGTERM && wait {
				game.Drain()
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := srv.Shutdown(ctx); err != nil {
				slog.Warn("shutdown", "error", err)
			}
			return
		}
	}()

	slog.Info("listening", "addr", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
