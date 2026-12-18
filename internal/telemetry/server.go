package telemetry

import (
	"context"
	"errors"
	"net/http"
	"time"
)

func NewAdminServer(addr string, handler http.Handler) *http.Server {

	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadTimeout:       5 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    1 << 20,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

}

func RunAdminServer(ctx context.Context, server *http.Server) error {
	errCh := make(chan error, 1)

	go func() {
		errCh <- server.ListenAndServe()
	}()

	var err error

	select {
	case err = <-errCh:

	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			return errors.Join(shutdownErr, server.Close())
		}

		err = <-errCh
	}

	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return err
}
