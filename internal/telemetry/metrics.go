package telemetry

import "github.com/prometheus/client_golang/prometheus"

func NewRegistry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	return reg
}
