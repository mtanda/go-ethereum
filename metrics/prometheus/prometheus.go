// Copyright 2019 The go-ethereum Authors
// This file is part of the go-ethereum library.
//
// The go-ethereum library is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// The go-ethereum library is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with the go-ethereum library. If not, see <http://www.gnu.org/licenses/>.

// Package prometheus exposes go-metrics into a Prometheus format using client_golang.
package prometheus

import (
	"net/http"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/log"
	"github.com/ethereum/go-ethereum/metrics"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	// DefaultRegistry is the default registry used for metrics collection
	DefaultRegistry = prometheus.NewRegistry()

	// DefaultRegisterer is the default registerer that registers metrics with DefaultRegistry
	DefaultRegisterer = prometheus.WrapRegistererWith(prometheus.Labels{}, DefaultRegistry)

	// DefaultGatherer is the default gatherer that gathers metrics from DefaultRegistry
	DefaultGatherer = DefaultRegistry

	// ensure each metric is registered only once
	registeredMetrics = make(map[string]bool)
	registrationMutex sync.Mutex
)

// Handler returns an HTTP handler which exposes metrics in Prometheus format.
func Handler(reg metrics.Registry) http.Handler {
	// Use the prometheus registry and handler
	collector := NewCollector(reg)
	err := DefaultRegisterer.Register(collector)
	if err != nil {
		// If already registered, this is fine
		if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
			log.Warn("Failed to register metrics collector", "err", err)
		}
	}

	// Return the prometheus HTTP handler
	return promhttp.HandlerFor(DefaultGatherer, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
		Timeout:           30 * time.Second,
	})
}
