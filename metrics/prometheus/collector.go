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
	"time"

	"github.com/ethereum/go-ethereum/metrics"
)

var (
	typeGaugeTpl           = "# TYPE %s gauge\n"
	typeCounterTpl         = "# TYPE %s counter\n"
	typeSummaryTpl         = "# TYPE %s summary\n"
	typeHistogramTpl       = "# TYPE %s histogram\n"
	keyValueTpl            = "%s %v\n\n"
	keyQuantileTagValueTpl = "%s {quantile=\"%s\"} %v\n"
	keyBucketTagValueTpl   = "%s_bucket {le=\"%s\"} %v\n"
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
	name = mutateKey(name)
	// Prometheusのhistogram形式に変換
	c.buff.WriteString(fmt.Sprintf(typeHistogramTpl, name))

	// 標準的なPrometheusのバケット境界値
	buckets := []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

	// バケットごとに適切なパーセンタイル値を計算して累積カウントを近似
	count := m.Count()
	for _, upperBound := range buckets {
		// 境界値がMin以下ならMin未満の値はないので0
		// 境界値がMax以上なら全ての値が含まれるのでcount
		// それ以外はパーセンタイルから概算
		var bucketCount int64

		if float64(m.Min()) > upperBound {
			// このバケット境界値はすべての値より小さい
			bucketCount = 0
		} else if float64(m.Max()) <= upperBound {
			// このバケット境界値はすべての値を含む
			bucketCount = count
		} else {
			// パーセンタイルを使用して累積カウントを概算
			// upperBoundに対応するパーセンタイルを見つける
			// （値がちょうどupperBound以下になる位置を見つける）
			p := 0.0
			for i := 0.0; i <= 1.0; i += 0.01 {
				if float64(m.Percentile(i)) <= upperBound {
					p = i
				} else {
					break
				}
			}
			bucketCount = int64(float64(count) * p)
		}

		c.buff.WriteString(fmt.Sprintf(keyBucketTagValueTpl, name, strconv.FormatFloat(upperBound, 'f', -1, 64), bucketCount))
	}

	// +Infバケット（総カウント）
	c.buff.WriteString(fmt.Sprintf(keyBucketTagValueTpl, name, "+Inf", count))

	// カウントと合計値
	c.buff.WriteString(fmt.Sprintf("%s_count %d
", name, count))
	c.buff.WriteString(fmt.Sprintf("%s_sum %d
", name, m.Sum()))

	c.buff.WriteRune('
')func (c *collector) addMeter(name string, m *metrics.MeterSnapshot) {
	c.writeGaugeCounter(name, m.Count())
}

func (c *collector) addTimer(name string, m *metrics.TimerSnapshot) {
	name = mutateKey(name)
	// Prometheusのhistogram形式に変換
	c.buff.WriteString(fmt.Sprintf(typeHistogramTpl, name))

	// 標準的なPrometheusのバケット境界値（ナノ秒単位のタイマー用）
	buckets := []float64{1000000, 2500000, 5000000, 10000000, 25000000, 50000000, 100000000, 250000000, 500000000, 1000000000}

	// パーセンタイルからバケットを計算
	pv := []float64{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 0.95, 0.99}
	ps := m.Percentiles(pv)

	count := int64(m.Count())
	for _, upperBound := range buckets {
		// バケットの累積カウントを計算
		var bucketCount int64
		found := false

		for i, percentile := range pv {
			if ps[i] <= upperBound {
				bucketCount = int64(float64(count) * percentile)
				found = true
			} else {
				break
			}
		}

		if !found {
			bucketCount = 0
		} else if ps[len(ps)-1] <= upperBound {
			bucketCount = count
		}

		c.buff.WriteString(fmt.Sprintf(keyBucketTagValueTpl, name, strconv.FormatFloat(upperBound, 'f', -1, 64), bucketCount))
	}

	// +Infバケット（総カウント）
	c.buff.WriteString(fmt.Sprintf(keyBucketTagValueTpl, name, "+Inf", count))

	// カウントと合計値
	c.buff.WriteString(fmt.Sprintf("%s_count %d\n", name, count))
	c.buff.WriteString(fmt.Sprintf("%s_sum %v\n", name, float64(m.Sum())/float64(time.Second)))

	c.buff.WriteRune('\n')
}

func (c *collector) addResettingTimer(name string, m *metrics.ResettingTimerSnapshot) {
	if m.Count() <= 0 {
		return
	}

	name = mutateKey(name)
	// Prometheusのhistogram形式に変換
	c.buff.WriteString(fmt.Sprintf(typeHistogramTpl, name))

	// 標準的なPrometheusのバケット境界値（ナノ秒単位のタイマー用）
	buckets := []float64{1000000, 2500000, 5000000, 10000000, 25000000, 50000000, 100000000, 250000000, 500000000, 1000000000}

	// パーセンタイルからバケットを計算
	pv := []float64{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 0.95, 0.99}
	ps := m.Percentiles(pv)

	count := int64(m.Count())
	for _, upperBound := range buckets {
		// バケットの累積カウントを計算
		var bucketCount int64
		found := false

		for i, percentile := range pv {
			if ps[i] <= upperBound {
				bucketCount = int64(float64(count) * percentile)
				found = true
			} else {
				break
			}
		}

		if !found {
			bucketCount = 0
		} else if ps[len(ps)-1] <= upperBound {
			bucketCount = count
		}

		c.buff.WriteString(fmt.Sprintf(keyBucketTagValueTpl, name, strconv.FormatFloat(upperBound, 'f', -1, 64), bucketCount))
	}

	// +Infバケット（総カウント）
	c.buff.WriteString(fmt.Sprintf(keyBucketTagValueTpl, name, "+Inf", count))

	// カウントと合計値
	c.buff.WriteString(fmt.Sprintf("%s_count %d\n", name, count))
	// ResettingTimerSnapshotにはSum()メソッドがないためMean()とCount()から概算
	totalTime := int64(m.Mean() * float64(m.Count()))
	c.buff.WriteString(fmt.Sprintf("%s_sum %v\n", name, float64(totalTime)/float64(time.Second)))

	c.buff.WriteRune('\n')
}func (c *collector) writeGaugeInfo(name string, value metrics.GaugeInfoValue) {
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

// writeSummaryCounter は旧来のSummaryカウンタを出力します
// 注：現在はヒストグラム形式に移行したため、この関数は内部実装上保持していますが使用していません
func (c *collector) writeSummaryCounter(name string, value interface{}) {
	name = mutateKey(name + "_count")
	c.buff.WriteString(fmt.Sprintf(typeCounterTpl, name))
	c.buff.WriteString(fmt.Sprintf(keyValueTpl, name, value))
}

// writeSummaryPercentile は旧来のSummaryパーセンタイルを出力します
// 注：現在はヒストグラム形式に移行したため、この関数は内部実装上保持していますが使用していません
func (c *collector) writeSummaryPercentile(name, p string, value interface{}) {
	name = mutateKey(name)
	c.buff.WriteString(fmt.Sprintf(keyQuantileTagValueTpl, name, p, value))
}

func mutateKey(key string) string {
	return strings.ReplaceAll(key, "/", "_")
}
