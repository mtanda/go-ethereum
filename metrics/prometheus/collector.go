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
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/metrics"
)

var (
	typeGaugeTpl           = "# TYPE %s gauge\n"
	typeCounterTpl         = "# TYPE %s counter\n"
	typeSummaryTpl         = "# TYPE %s summary\n"
	typeHistogramTpl       = "# TYPE %s histogram\n"
	keyValueTpl            = "%s %v\n\n"
	keyQuantileTagValueTpl = "%s {quantile=\"%s\"} %v\n"
	keyBucketTagValueTpl   = "%s {le=\"%s\"} %v\n"
)

// collector is a collection of byte buffers that aggregate Prometheus reports
// for different metric types.
type collector struct {
	buff *bytes.Buffer
}

// newCollector creates a new Prometheus metric aggregator.
func newCollector() *collector {
	return &collector{
		buff: &bytes.Buffer{},
	}
}

// Add adds the metric i to the collector. This method returns an error if the
// metric type is not supported/known.
func (c *collector) Add(name string, i any) error {
	switch m := i.(type) {
	case *metrics.Counter:
		c.addCounter(name, m.Snapshot())
	case *metrics.CounterFloat64:
		c.addCounterFloat64(name, m.Snapshot())
	case *metrics.Gauge:
		c.addGauge(name, m.Snapshot())
	case *metrics.GaugeFloat64:
		c.addGaugeFloat64(name, m.Snapshot())
	case *metrics.GaugeInfo:
		c.addGaugeInfo(name, m.Snapshot())
	case metrics.Histogram:
		c.addHistogram(name, m.Snapshot())
	case *metrics.Meter:
		c.addMeter(name, m.Snapshot())
	case *metrics.Timer:
		c.addTimer(name, m.Snapshot())
	case *metrics.ResettingTimer:
		c.addResettingTimer(name, m.Snapshot())
	default:
		return fmt.Errorf("unknown prometheus metric type %T", i)
	}
	return nil
}

func (c *collector) addCounter(name string, m metrics.CounterSnapshot) {
	c.writeGaugeCounter(name, m.Count())
}

func (c *collector) addCounterFloat64(name string, m metrics.CounterFloat64Snapshot) {
	c.writeGaugeCounter(name, m.Count())
}

func (c *collector) addGauge(name string, m metrics.GaugeSnapshot) {
	c.writeGaugeCounter(name, m.Value())
}

func (c *collector) addGaugeFloat64(name string, m metrics.GaugeFloat64Snapshot) {
	c.writeGaugeCounter(name, m.Value())
}

func (c *collector) addGaugeInfo(name string, m metrics.GaugeInfoSnapshot) {
	c.writeGaugeInfo(name, m.Value())
}

func (c *collector) addHistogram(name string, m metrics.HistogramSnapshot) {
	// Define bucket upper bounds - using standard Prometheus exponential buckets
	buckets := []float64{1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000, 10000}
	
	// Write histogram metric type and counters
	c.writeHistogramCounter(name, m.Count(), m.Sum())
	c.buff.WriteString(fmt.Sprintf(typeHistogramTpl, mutateKey(name)))
	
	// Calculate cumulative counts for each bucket
	if m.Count() > 0 {
		for _, upperBound := range buckets {
			// For each bucket upper bound, we need to determine what fraction of the data is <= this value
			// The percentile functions return the data value at a given percentile
			// We need to do the reverse: find what percentile corresponds to a given data value
			
			// Binary search to find the percentile for this upper bound
			// The percentile will tell us what fraction of values are below upperBound
			left, right := 0.0, 1.0
			var bucketCount int64
			
			// If smallest value is already > upperBound, bucket is empty
			if float64(m.Min()) > upperBound {
				bucketCount = 0
			} else if float64(m.Max()) <= upperBound {
				// If largest value is <= upperBound, all values are in this bucket
				bucketCount = m.Count()
			} else {
				// Binary search for approximate percentile
				for i := 0; i < 10 && right-left > 0.001; i++ {
					mid := left + (right-left)/2
					value := m.Percentile(mid * 100) // Convert to percentile range [0-100]
					
					if value <= upperBound {
						left = mid
					} else {
						right = mid
					}
				}
				
				// Calculate count based on the percentile we found
				// left now contains the approximate percentile for values <= upperBound
				bucketCount = int64(float64(m.Count()) * left)
			}
			
			c.writeHistogramBucket(name, strconv.FormatFloat(upperBound, 'f', -1, 64), bucketCount)
		}
	} else {
		// If count is 0, all buckets have 0 samples
		for _, upperBound := range buckets {
			c.writeHistogramBucket(name, strconv.FormatFloat(upperBound, 'f', -1, 64), 0)
		}
	}
	
	// Add the +Inf bucket which includes all values
	c.writeHistogramBucket(name, "+Inf", m.Count())
	
	c.buff.WriteRune('\n')
}

func (c *collector) addMeter(name string, m *metrics.MeterSnapshot) {
	c.writeGaugeCounter(name, m.Count())
}

func (c *collector) addTimer(name string, m *metrics.TimerSnapshot) {
	pv := []float64{0.5, 0.75, 0.95, 0.99, 0.999, 0.9999}
	ps := m.Percentiles(pv)
	c.writeSummaryCounter(name, m.Count())
	c.buff.WriteString(fmt.Sprintf(typeSummaryTpl, mutateKey(name)))
	for i := range pv {
		c.writeSummaryPercentile(name, strconv.FormatFloat(pv[i], 'f', -1, 64), ps[i])
	}
	c.buff.WriteRune('\n')
}

func (c *collector) addResettingTimer(name string, m *metrics.ResettingTimerSnapshot) {
	if m.Count() <= 0 {
		return
	}
	pv := []float64{0.5, 0.75, 0.95, 0.99, 0.999, 0.9999}
	ps := m.Percentiles(pv)
	c.writeSummaryCounter(name, m.Count())
	c.buff.WriteString(fmt.Sprintf(typeSummaryTpl, mutateKey(name)))
	for i := range pv {
		c.writeSummaryPercentile(name, strconv.FormatFloat(pv[i], 'f', -1, 64), ps[i])
	}
	c.buff.WriteRune('\n')
}

func (c *collector) writeGaugeInfo(name string, value metrics.GaugeInfoValue) {
	name = mutateKey(name)
	c.buff.WriteString(fmt.Sprintf(typeGaugeTpl, name))
	c.buff.WriteString(name)
	c.buff.WriteString(" ")
	var kvs []string
	for k, v := range value {
		kvs = append(kvs, fmt.Sprintf("%v=%q", k, v))
	}
	sort.Strings(kvs)
	c.buff.WriteString(fmt.Sprintf("{%v} 1\n\n", strings.Join(kvs, ", ")))
}

func (c *collector) writeGaugeCounter(name string, value interface{}) {
	name = mutateKey(name)
	c.buff.WriteString(fmt.Sprintf(typeGaugeTpl, name))
	c.buff.WriteString(fmt.Sprintf(keyValueTpl, name, value))
}

func (c *collector) writeSummaryCounter(name string, value interface{}) {
	name = mutateKey(name + "_count")
	c.buff.WriteString(fmt.Sprintf(typeCounterTpl, name))
	c.buff.WriteString(fmt.Sprintf(keyValueTpl, name, value))
}

func (c *collector) writeSummaryPercentile(name, p string, value interface{}) {
	name = mutateKey(name)
	c.buff.WriteString(fmt.Sprintf(keyQuantileTagValueTpl, name, p, value))
}

func (c *collector) writeHistogramCounter(name string, count, sum interface{}) {
	// Write histogram count
	countName := mutateKey(name + "_count")
	c.buff.WriteString(fmt.Sprintf(typeCounterTpl, countName))
	c.buff.WriteString(fmt.Sprintf(keyValueTpl, countName, count))
	
	// Write histogram sum
	sumName := mutateKey(name + "_sum")
	c.buff.WriteString(fmt.Sprintf(typeCounterTpl, sumName))
	c.buff.WriteString(fmt.Sprintf(keyValueTpl, sumName, sum))
}

func (c *collector) writeHistogramBucket(name, le string, value interface{}) {
	name = mutateKey(name + "_bucket")
	c.buff.WriteString(fmt.Sprintf(keyBucketTagValueTpl, name, le, value))
}

func mutateKey(key string) string {
	return strings.ReplaceAll(key, "/", "_")
}
