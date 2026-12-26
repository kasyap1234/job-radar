package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kasyap1234/job-radar/internal/telemetry"
)

func TestHealthz(t *testing.T) {
	reg := telemetry.NewRegistry()
	handler := NewAdminHandler(reg, nil)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestMetrics(t *testing.T) {
	// Arrange
	reg := telemetry.NewRegistry()
	handler := NewAdminHandler(reg, nil)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "go_goroutines")
}

func TestReadyz(t *testing.T) {
	tests := []struct {
		name  string
		check ReadinessCheck
		want  int
	}{
		{
			name: "ready",
			check: func(_ context.Context) error {
				return nil
			},
			want: http.StatusOK,
		},
		{
			name: "not ready",
			check: func(_ context.Context) error {
				return errors.New("database unavailable")
			},
			want: http.StatusServiceUnavailable,
		},
		{
			name: "missing check",
			want: http.StatusServiceUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewAdminHandler(telemetry.NewRegistry(), tt.check)
			req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code)
		})
	}
}

func TestReadyzTimeout(t *testing.T) {
	check := func(ctx context.Context) error {
		// Bound the test even if the handler stops setting a deadline.
		select {
		case <-ctx.Done():
			require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
			return ctx.Err()
		case <-time.After(5 * time.Second):
			t.Error("readiness check context was not cancelled")
			return errors.New("test timeout")
		}
	}

	handler := NewAdminHandler(telemetry.NewRegistry(), check)
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}
