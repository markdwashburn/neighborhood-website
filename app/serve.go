package main

// The serve and health commands: running the editor's web server, and asking a
// running one whether it answers.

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
	_ "time/tzdata" // time zone data built in, so the program doesn't need the image's
)

// serve runs the editor until the program is told to stop (Docker sends SIGTERM),
// then lets requests in progress finish.
func serve(ctx context.Context, st *Store, data, out *os.Root, keysDir, listen, editorURL string, log io.Writer) error {
	sealer, err := OpenSealer(keysDir)
	if err != nil {
		return err
	}
	// Made now, not at the first failed sign-in, which would otherwise take twice
	// as long as the rest and so tell an unknown address from a known one.
	dummyHash()
	logger := slog.New(slog.NewJSONHandler(log, nil))
	editor, err := NewServer(st, sealer, editorURL, data, out, logger)
	if err != nil {
		return err
	}
	// The limits keep a slow or stuck connection from holding the server up.
	srv := &http.Server{
		Addr:              listen,
		Handler:           editor.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		stopped <- srv.Shutdown(wait)
	}()
	logger.InfoContext(ctx, "editor listening", "address", listen, "url", editorURL)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("editor: %w", err)
	}
	return <-stopped
}

// health asks the editor running in this container whether it answers.
func health(ctx context.Context, listen string) error {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("health: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+"/health", nil)
	if err != nil {
		return fmt.Errorf("health: %w", err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("health: %w", err)
	}
	_ = res.Body.Close() // only the status matters
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health: the editor answered %s", res.Status)
	}
	return nil
}
