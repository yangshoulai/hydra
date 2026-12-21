package metrics

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Prometheus 以 Prometheus 文本格式输出累计指标（无外部依赖）。
//
// 标签只使用模型名、渠道名、端点类型等有限集合，避免基数膨胀。
type Prometheus struct {
	mu         sync.Mutex
	counters   map[string]*counterVec
	histograms map[string]*histogramVec
	order      []string
	help       map[string]string
	kinds      map[string]string
}

type counterVec struct {
	labels []string
	values map[string]float64
}

type histogramVec struct {
	labels  []string
	buckets []float64
	series  map[string]*histogramSeries
}

type histogramSeries struct {
	counts []uint64
	sum    float64
	count  uint64
}

var (
	durationBuckets   = []float64{0.25, 0.5, 1, 2, 5, 10, 20, 30, 60, 120, 300}
	firstTokenBuckets = []float64{0.1, 0.25, 0.5, 1, 2, 3, 5, 10, 20, 30}
)

// NewPrometheus 创建指标注册表并声明 Hydra 的指标
func NewPrometheus() *Prometheus {
	p := &Prometheus{
		counters:   map[string]*counterVec{},
		histograms: map[string]*histogramVec{},
		help:       map[string]string{},
		kinds:      map[string]string{},
	}
	p.counter("hydra_requests_total", "代理请求总数（按最终结果）", "endpoint", "model", "channel", "outcome")
	p.counter("hydra_request_retries_total", "代理请求的重试次数", "model")
	p.counter("hydra_tokens_total", "Token 用量", "model", "type")
	p.counter("hydra_cost_usd_total", "估算费用（美元）", "model")
	p.counter("hydra_circuit_events_total", "熔断状态变更事件", "kind", "event")
	p.histogram("hydra_request_duration_seconds", "代理请求总耗时", durationBuckets, "endpoint", "model")
	p.histogram("hydra_first_content_seconds", "首字（首个内容）延迟", firstTokenBuckets, "model")
	return p
}

func (p *Prometheus) counter(name, help string, labels ...string) {
	p.counters[name] = &counterVec{labels: labels, values: map[string]float64{}}
	p.order = append(p.order, name)
	p.help[name] = help
	p.kinds[name] = "counter"
}

func (p *Prometheus) histogram(name, help string, buckets []float64, labels ...string) {
	p.histograms[name] = &histogramVec{labels: labels, buckets: buckets, series: map[string]*histogramSeries{}}
	p.order = append(p.order, name)
	p.help[name] = help
	p.kinds[name] = "histogram"
}

// Add 累加计数器
func (p *Prometheus) Add(name string, value float64, labelValues ...string) {
	if p == nil || value <= 0 || math.IsNaN(value) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	vec := p.counters[name]
	if vec == nil || len(labelValues) != len(vec.labels) {
		return
	}
	vec.values[joinLabels(labelValues)] += value
}

// Observe 记录直方图观测值
func (p *Prometheus) Observe(name string, value float64, labelValues ...string) {
	if p == nil || value < 0 || math.IsNaN(value) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	vec := p.histograms[name]
	if vec == nil || len(labelValues) != len(vec.labels) {
		return
	}
	key := joinLabels(labelValues)
	series := vec.series[key]
	if series == nil {
		series = &histogramSeries{counts: make([]uint64, len(vec.buckets))}
		vec.series[key] = series
	}
	for i, bound := range vec.buckets {
		if value <= bound {
			series.counts[i]++
		}
	}
	series.sum += value
	series.count++
}

// RequestObservation 一次代理请求的最终结果
type RequestObservation struct {
	Endpoint         string
	Model            string
	Channel          string
	Outcome          string // success / failed / cancelled
	DurationMS       int64
	FirstContentMS   *int64
	Retries          int
	PromptTokens     int64
	CompletionTokens int64
	CostUSD          *float64
}

// ObserveRequest 记录一次请求
func (p *Prometheus) ObserveRequest(o RequestObservation) {
	if p == nil {
		return
	}
	p.Add("hydra_requests_total", 1, o.Endpoint, o.Model, o.Channel, o.Outcome)
	p.Add("hydra_request_retries_total", float64(o.Retries), o.Model)
	p.Add("hydra_tokens_total", float64(o.PromptTokens), o.Model, "prompt")
	p.Add("hydra_tokens_total", float64(o.CompletionTokens), o.Model, "completion")
	if o.CostUSD != nil {
		p.Add("hydra_cost_usd_total", *o.CostUSD, o.Model)
	}
	if o.Outcome != "cancelled" {
		p.Observe("hydra_request_duration_seconds", float64(o.DurationMS)/1000, o.Endpoint, o.Model)
	}
	if o.FirstContentMS != nil && o.Outcome == "success" {
		p.Observe("hydra_first_content_seconds", float64(*o.FirstContentMS)/1000, o.Model)
	}
}

// Gauge 抓取时计算的瞬时指标
type Gauge struct {
	Name   string
	Help   string
	Labels map[string]string
	Value  float64
}

// Write 输出全部累计指标与传入的瞬时指标
func (p *Prometheus) Write(w io.Writer, gauges []Gauge) {
	p.mu.Lock()
	for _, name := range p.order {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, p.help[name], name, p.kinds[name])
		if vec := p.counters[name]; vec != nil {
			for _, key := range sortedKeys(vec.values) {
				fmt.Fprintf(w, "%s%s %s\n", name, renderLabels(vec.labels, splitLabels(key), ""), formatFloat(vec.values[key]))
			}
			continue
		}
		vec := p.histograms[name]
		keys := make([]string, 0, len(vec.series))
		for key := range vec.series {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			series := vec.series[key]
			values := splitLabels(key)
			for i, bound := range vec.buckets {
				fmt.Fprintf(w, "%s_bucket%s %d\n", name, renderLabels(vec.labels, values, formatFloat(bound)), series.counts[i])
			}
			fmt.Fprintf(w, "%s_bucket%s %d\n", name, renderLabels(vec.labels, values, "+Inf"), series.count)
			fmt.Fprintf(w, "%s_sum%s %s\n", name, renderLabels(vec.labels, values, ""), formatFloat(series.sum))
			fmt.Fprintf(w, "%s_count%s %d\n", name, renderLabels(vec.labels, values, ""), series.count)
		}
	}
	p.mu.Unlock()

	declared := map[string]bool{}
	for _, gauge := range gauges {
		if !declared[gauge.Name] {
			declared[gauge.Name] = true
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", gauge.Name, gauge.Help, gauge.Name)
		}
		names := make([]string, 0, len(gauge.Labels))
		for k := range gauge.Labels {
			names = append(names, k)
		}
		sort.Strings(names)
		values := make([]string, len(names))
		for i, k := range names {
			values[i] = gauge.Labels[k]
		}
		fmt.Fprintf(w, "%s%s %s\n", gauge.Name, renderLabels(names, values, ""), formatFloat(gauge.Value))
	}
}

const labelSep = "\x1f"

func joinLabels(values []string) string { return strings.Join(values, labelSep) }

func splitLabels(key string) []string { return strings.Split(key, labelSep) }

func sortedKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func renderLabels(names, values []string, le string) string {
	if len(names) == 0 && le == "" {
		return ""
	}
	parts := make([]string, 0, len(names)+1)
	for i, name := range names {
		value := ""
		if i < len(values) {
			value = values[i]
		}
		parts = append(parts, name+`="`+escapeLabel(value)+`"`)
	}
	if le != "" {
		parts = append(parts, `le="`+le+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func escapeLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return strings.ReplaceAll(v, `"`, `\"`)
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}
