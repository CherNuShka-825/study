package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/network"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/session"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/ui"
)

const (
	logPath        = "snake.log"
	logPermissions = 0o600
)

func run() (err error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, logPermissions)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	defer func() {
		if e := logFile.Close(); e != nil {
			err = errors.Join(err, fmt.Errorf("close log file: %w", e))
		}
	}()
	logger := slog.New(slog.NewTextHandler(logFile, &slog.HandlerOptions{Level: slog.LevelInfo}))

	transport, err := network.Open(ctx)
	if err != nil {
		return fmt.Errorf("initialize network: %w", err)
	}
	s := session.New(transport, logger)
	var wg sync.WaitGroup
	wg.Go(func() { s.Run(ctx) })
	wg.Go(func() { s.ResolveCourse(ctx) })
	defer func() {
		cancel()
		wg.Wait()
		if e := transport.Close(); e != nil {
			err = errors.Join(err, fmt.Errorf("close network: %w", e))
		}
	}()

	if _, e := tea.NewProgram(ui.New(s)).Run(); e != nil {
		return fmt.Errorf("run terminal UI: %w", e)
	}
	return nil
}
