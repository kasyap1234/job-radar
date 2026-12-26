package admin

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kasyap1234/job-radar/internal/telemetry"
)

func TestAdminServer(t *testing.T) {
	reg := telemetry.NewRegistry()
	handler := NewAdminHandler(reg, nil)
	addr := ":9090"
	server := NewAdminServer(addr, handler)
	require.NotNil(t, server)
	require.Equal(t, addr, server.Addr)
	require.Same(t, handler, server.Handler)
	require.Equal(t, 1<<20, server.MaxHeaderBytes)
	require.Equal(t, 5*time.Second, server.ReadHeaderTimeout)
	require.Equal(t, 5*time.Second, server.ReadTimeout)
	require.Equal(t, 15*time.Second, server.WriteTimeout)
	require.Equal(t, 60*time.Second, server.IdleTimeout)
}

func TestRunAdminServerStartFailure(t *testing.T) {
	server := NewAdminServer("invalid-address", http.NewServeMux())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	require.Error(t, RunAdminServer(ctx, server))
}

func TestRunAdminServerCancellation(t *testing.T) {
	server := NewAdminServer("127.0.0.1:0", http.NewServeMux())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.NoError(t, RunAdminServer(ctx, server))
}

func TestRunAdminServerGracefulShutdown(t *testing.T) {
	testRunAdminServerActiveRequest(t, false)
}

func TestRunAdminServerShutdownTimeout(t *testing.T) {
	testRunAdminServerActiveRequest(t, true)
}

func testRunAdminServerActiveRequest(t *testing.T, timeout bool) {
	// Reserve an ephemeral address, then release it for ListenAndServe.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := listener.Addr().String()
	require.NoError(t, listener.Close())

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		entered <- struct{}{}
		select {
		case <-release:
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	})

	server := NewAdminServer(addr, handler)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer server.Close()

	done := make(chan error, 1)
	go func() {
		done <- RunAdminServer(ctx, server)
	}()

	client := &http.Client{Timeout: 15 * time.Second}
	defer client.CloseIdleConnections()
	url := "http://" + addr

	require.Eventually(t, func() bool {
		resp, err := client.Get(url + "/healthz")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}, 3*time.Second, 20*time.Millisecond)

	type result struct {
		status int
		err    error
	}
	requestDone := make(chan result, 1)
	go func() {
		resp, err := client.Get(url + "/work")
		if err != nil {
			requestDone <- result{err: err}
			return
		}
		defer resp.Body.Close()
		requestDone <- result{status: resp.StatusCode}
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not reach handler")
	}

	cancel()

	if !timeout {
		// Wait until shutdown has closed the listening socket.
		require.Eventually(t, func() bool {
			conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
			if err != nil {
				return true
			}
			conn.Close()
			return false
		}, 3*time.Second, 20*time.Millisecond)

		select {
		case err := <-done:
			t.Fatalf("server returned before active request completed: %v", err)
		default:
		}
		close(release)
	}

	select {
	case err := <-done:
		if timeout {
			require.ErrorIs(t, err, context.DeadlineExceeded)
		} else {
			require.NoError(t, err)
		}
	case <-time.After(13 * time.Second):
		t.Fatal("server did not shut down")
	}

	select {
	case res := <-requestDone:
		if timeout {
			require.Error(t, res.err)
		} else {
			require.NoError(t, res.err)
			require.Equal(t, http.StatusOK, res.status)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request did not finish")
	}
}
