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

package prometheus

import (
	"fmt"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/log"
	"github.com/ethereum/go-ethereum/metrics"
	prom "github.com/prometheus/client_golang/prometheus"
)

// Collector implements prometheus.Collector interface and collects ethereum metrics.
type Collector struct {
	registry      metrics.Registry
	namespace     string
	subsystem     string
	promRegistry  *prom.Registry
	mutex         sync.Mutex
	gauges        map[string]prom.Gauge
	gaugeVecs     map[string]*prom.GaugeVec
	counters      map[string]prom.Counter
	histograms    map[string]prom.Histogram
	histogramVecs map[string]*prom.HistogramVec
	summaries     map[string]prom.Summary
	summaryVecs   map[string]*prom.SummaryVec
}

// NewCollector creates a new instance of the Collector with the given metrics registry.
func NewCollector(registry metrics.Registry) *Collector {
	return &Collector{
		registry:      registry,
		namespace:     "ethereum",
		promRegistry:  prom.NewRegistry(),
		gauges:        make(map[string]prom.Gauge),
		gaugeVecs:     make(map[string]*prom.GaugeVec),
		counters:      make(map[string]prom.Counter),
		histograms:    make(map[string]prom.Histogram),
		histogramVecs: make(map[string]*prom.HistogramVec),
		summaries:     make(map[string]prom.Summary),
		summaryVecs:   make(map[string]*prom.SummaryVec),
	}
}

// SetNamespace sets the namespace for metrics.
func (c *Collector) SetNamespace(namespace string) {
	c.namespace = namespace
}

// SetSubsystem sets the subsystem for metrics.
func (c *Collector) SetSubsystem(subsystem string) {
	c.subsystem = subsystem
}

// Describe implements prometheus.Collector interface.
func (c *Collector) Describe(ch chan<- *prom.Desc) {
	// We don't pre-describe metrics since they are created dynamically
}

// Collect implements prometheus.Collector interface.
func (c *Collector) Collect(ch chan<- prom.Metric) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	// Clear previous metrics to avoid stale values
	c.clearMetrics()

	// Process all metrics from the registry
	c.registry.Each(func(name string, i interface{}) {
		metricName := c.normalizeMetricName(name)

		switch metric := i.(type) {
		case *metrics.Counter:
			c.collectCounter(ch, metricName, metric.Snapshot())
		case *metrics.CounterFloat64:
			c.collectCounterFloat64(ch, metricName, metric.Snapshot())
		case *metrics.Gauge:
			c.collectGauge(ch, metricName, metric.Snapshot())
		case *metrics.GaugeFloat64:
			c.collectGaugeFloat64(ch, metricName, metric.Snapshot())
		case *metrics.GaugeInfo:
			c.collectGaugeInfo(ch, metricName, metric.Snapshot())
		case metrics.Histogram:
			c.collectHistogram(ch, metricName, metric.Snapshot())
		case *metrics.Meter:
			c.collectMeter(ch, metricName, metric.Snapshot())
		//case *metrics.Timer:
		//	c.collectTimer(ch, metricName, metric.Snapshot())
		case *metrics.ResettingTimer:
			c.collectResettingTimer(ch, metricName, metric.Snapshot())
		default:
			log.Debug("Unsupported prometheus metric type", "type", fmt.Sprintf("%T", i))
		}
	})
}

// clearMetrics clears all metric maps to avoid stale values
func (c *Collector) clearMetrics() {
	c.gauges = make(map[string]prom.Gauge)
	c.gaugeVecs = make(map[string]*prom.GaugeVec)
	c.counters = make(map[string]prom.Counter)
	c.histograms = make(map[string]prom.Histogram)
	c.histogramVecs = make(map[string]*prom.HistogramVec)
	c.summaries = make(map[string]prom.Summary)
	c.summaryVecs = make(map[string]*prom.SummaryVec)
}

func (c *Collector) collectCounter(ch chan<- prom.Metric, name string, metric metrics.CounterSnapshot) {
	counter := prom.NewCounter(prom.CounterOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name,
		Help:      fmt.Sprintf("Ethereum metric %s", name),
	})
	counter.Add(float64(metric.Count()))
	ch <- counter
}

func (c *Collector) collectCounterFloat64(ch chan<- prom.Metric, name string, metric metrics.CounterFloat64Snapshot) {
	counter := prom.NewCounter(prom.CounterOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name,
		Help:      fmt.Sprintf("Ethereum metric %s", name),
	})
	counter.Add(metric.Count())
	ch <- counter
}

func (c *Collector) collectGauge(ch chan<- prom.Metric, name string, metric metrics.GaugeSnapshot) {
	gauge := prom.NewGauge(prom.GaugeOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name,
		Help:      fmt.Sprintf("Ethereum metric %s", name),
	})
	gauge.Set(float64(metric.Value()))
	ch <- gauge
}

func (c *Collector) collectGaugeFloat64(ch chan<- prom.Metric, name string, metric metrics.GaugeFloat64Snapshot) {
	gauge := prom.NewGauge(prom.GaugeOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name,
		Help:      fmt.Sprintf("Ethereum metric %s", name),
	})
	gauge.Set(metric.Value())
	ch <- gauge
}

func (c *Collector) collectGaugeInfo(ch chan<- prom.Metric, name string, metric metrics.GaugeInfoSnapshot) {
	value := metric.Value()
	labelNames := make([]string, 0, len(value))
	for k := range value {
		labelNames = append(labelNames, k)
	}

	gaugeVec := prom.NewGaugeVec(
		prom.GaugeOpts{
			Namespace: c.namespace,
			Subsystem: c.subsystem,
			Name:      name,
			Help:      fmt.Sprintf("Ethereum metric %s", name),
		},
		labelNames,
	)

	labelValues := make([]string, len(labelNames))
	for i, label := range labelNames {
		labelValues[i] = fmt.Sprintf("%v", value[label])
	}

	gaugeVec.WithLabelValues(labelValues...).Set(1)
	gaugeVec.Collect(ch)
}

func (c *Collector) collectHistogram(ch chan<- prom.Metric, name string, metric metrics.HistogramSnapshot) {
	// Define standard buckets
	buckets := []float64{1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000, 10000}

	histogram := prom.NewHistogram(prom.HistogramOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name,
		Help:      fmt.Sprintf("Ethereum metric %s", name),
		Buckets:   buckets,
	})

	if metric.Count() > 0 {
		// Since we can't access raw samples, we approximate the histogram from percentiles
		// For each bucket, find how many values are less than or equal to the bucket's upper bound
		for p := 0.0; p <= 100.0; p += 1.0 {
			value := metric.Percentile(p)
			histogram.Observe(value)
		}
	}

	ch <- histogram
}

func (c *Collector) collectMeter(ch chan<- prom.Metric, name string, metric *metrics.MeterSnapshot) {
	// Count
	gauge := prom.NewGauge(prom.GaugeOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name + "_count",
		Help:      fmt.Sprintf("Ethereum metric %s count", name),
	})
	gauge.Set(float64(metric.Count()))
	ch <- gauge

	// Rate1
	gauge1m := prom.NewGauge(prom.GaugeOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name + "_rate1m",
		Help:      fmt.Sprintf("Ethereum metric %s 1 minute rate", name),
	})
	gauge1m.Set(metric.Rate1())
	ch <- gauge1m

	// Rate5
	gauge5m := prom.NewGauge(prom.GaugeOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name + "_rate5m",
		Help:      fmt.Sprintf("Ethereum metric %s 5 minute rate", name),
	})
	gauge5m.Set(metric.Rate5())
	ch <- gauge5m

	// Rate15
	gauge15m := prom.NewGauge(prom.GaugeOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name + "_rate15m",
		Help:      fmt.Sprintf("Ethereum metric %s 15 minute rate", name),
	})
	gauge15m.Set(metric.Rate15())
	ch <- gauge15m
}

func (c *Collector) collectTimer(ch chan<- prom.Metric, name string, metric *metrics.TimerSnapshot) {
	// Use summary for timer percentiles
	objectives := map[float64]float64{
		0.5:    0.05,
		0.75:   0.05,
		0.95:   0.01,
		0.99:   0.001,
		0.999:  0.0001,
		0.9999: 0.00001,
	}

	summary := prom.NewSummary(prom.SummaryOpts{
		Namespace:  c.namespace,
		Subsystem:  c.subsystem,
		Name:       name,
		Help:       fmt.Sprintf("Ethereum metric %s", name),
		Objectives: objectives,
	})

	// Add values to summary
	pv := []float64{0.5, 0.75, 0.95, 0.99, 0.999, 0.9999}
	ps := metric.Percentiles(pv)

	for _, p := range ps {
		summary.Observe(p)
	}

	ch <- summary

	// Count
	counter := prom.NewCounter(prom.CounterOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name + "_count",
		Help:      fmt.Sprintf("Ethereum metric %s count", name),
	})
	counter.Add(float64(metric.Count()))
	ch <- counter
}

func (c *Collector) collectResettingTimer(ch chan<- prom.Metric, name string, metric *metrics.ResettingTimerSnapshot) {
	if metric.Count() <= 0 {
		return
	}

	// Use summary for timer percentiles
	objectives := map[float64]float64{
		0.5:    0.05,
		0.75:   0.05,
		0.95:   0.01,
		0.99:   0.001,
		0.999:  0.0001,
		0.9999: 0.00001,
	}

	summary := prom.NewSummary(prom.SummaryOpts{
		Namespace:  c.namespace,
		Subsystem:  c.subsystem,
		Name:       name,
		Help:       fmt.Sprintf("Ethereum metric %s", name),
		Objectives: objectives,
	})

	// Add values to summary
	pv := []float64{0.5, 0.75, 0.95, 0.99, 0.999, 0.9999}
	ps := metric.Percentiles(pv)

	for _, p := range ps {
		summary.Observe(p)
	}

	ch <- summary

	// Count
	counter := prom.NewCounter(prom.CounterOpts{
		Namespace: c.namespace,
		Subsystem: c.subsystem,
		Name:      name + "_count",
		Help:      fmt.Sprintf("Ethereum metric %s count", name),
	})
	counter.Add(float64(metric.Count()))
	ch <- counter
}

// normalizeMetricName converts metric name to a format suitable for Prometheus
func (c *Collector) normalizeMetricName(name string) string {
	// Replace slashes with underscores
	return strings.ReplaceAll(name, "/", "_")
}
