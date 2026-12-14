package telemetry

import (
	"io"
	"log/slog"
)

func NewLogger(output io.Writer, service string, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(output, &slog.HandlerOptions{
		Level: level,
	})

	logger := slog.New(handler)
	return logger.With("service", service)
}
