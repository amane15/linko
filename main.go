package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"boot.dev/linko/internal/store"
)

type closeFunc func() error

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	httpPort := flag.Int("port", 8899, "port to listen on")
	dataDir := flag.String("data", "./data", "directory to store data")
	flag.Parse()

	status := run(ctx, cancel, *httpPort, *dataDir)
	cancel()
	os.Exit(status)
}

func run(ctx context.Context, cancel context.CancelFunc, httpPort int, dataDir string) int {
	logger, closeFunc, err := initializeLogger(os.Getenv("LINKO_LOG_FILE"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize logger: %v\n", err)
		return 1
	}
	defer func() {
		err := closeFunc()
		if err != nil {
			fmt.Errorf("failed to close logger: %w", err)
		}
	}()

	st, err := store.New(dataDir, logger)
	if err != nil {
		logger.Error("Failed to create store", slog.String("error", err.Error()))
		return 1
	}
	s := newServer(*st, httpPort, cancel, logger)
	var serverErr error
	go func() {
		serverErr = s.start()
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := s.shutdown(shutdownCtx); err != nil {
		// logger.Error(fmt.Sprintf("failed to shutdown server: %v\n", err))
		logger.Error("failed to shutdown server", slog.String("error", err.Error()))
		return 1
	}
	logger.Debug("Linko is shutting down")
	if serverErr != nil {
		logger.Error("server error", slog.String("error", serverErr.Error()))
		return 1
	}
	return 0
}

func initializeLogger(logFile string) (*slog.Logger, closeFunc, error) {
	closeFunc := func() error { return nil }

	var handlers []slog.Handler

	slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})

	handlers = append(handlers,
		slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
			Level: slog.LevelDebug,
		}))

	if logFile != "" {
		file, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
		if err != nil {
			return nil, closeFunc, fmt.Errorf("failed to open log file: %w", err)
		}

		bufferedFile := bufio.NewWriterSize(file, 8192)

		closeFunc = func() error {
			if err := bufferedFile.Flush(); err != nil {
				file.Close()
				return fmt.Errorf("failed to flush log buffer: %w", err)
			}

			if err := file.Close(); err != nil {
				return fmt.Errorf("failed to close log file: %w", err)
			}

			return nil
		}

		handlers = append(handlers,
			slog.NewJSONHandler(bufferedFile, &slog.HandlerOptions{
				Level: slog.LevelInfo,
			}))
	}

	logger := slog.New(slog.NewMultiHandler(handlers...))

	return logger, closeFunc, nil
}
