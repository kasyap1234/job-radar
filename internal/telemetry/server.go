package telemetry

import (
	"net/http"
	"time"
)

func NewAdminServer(addr string, handler http.Handler) *http.Server {

	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadTimeout:       5 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	return server
}
