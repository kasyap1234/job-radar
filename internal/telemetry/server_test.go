package telemetry

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAdminServer(t *testing.T) {
	reg := NewRegistry()
	handler := NewAdminHandler(reg, nil)
	addr := ":9090"
	server := NewAdminServer(addr, handler)
	require.NotNil(t, server)
	require.Equal(t, addr, server.Addr)
	require.Equal(t, 5*time.Second, server.ReadHeaderTimeout)
	require.Equal(t, 5*time.Second, server.ReadTimeout)
	require.Equal(t, 15*time.Second, server.WriteTimeout)
	require.Equal(t, 60*time.Second, server.IdleTimeout)
}
