package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kubeshop/botkube/pkg/config"
)

func testConfig() *config.Config {
	return &config.Config{
		Communications: map[string]config.Communications{
			"default-group": {},
			"other-group":   {},
		},
		Sources: map[string]config.Sources{
			"k8s-all-events": {},
			"k8s-errors":     {},
		},
		Executors: map[string]config.Executors{
			"k8s-default-tools": {},
		},
	}
}

func newTestMetrics(t *testing.T) (*Metrics, *prometheus.Registry) {
	t.Helper()

	reg := prometheus.NewRegistry()
	m, err := New(reg)
	require.NoError(t, err)
	return m, reg
}

func metricValues(t *testing.T, reg *prometheus.Registry, name string) map[string]float64 {
	t.Helper()

	families, err := reg.Gather()
	require.NoError(t, err)

	out := map[string]float64{}
	for _, fam := range families {
		if fam.GetName() != name {
			continue
		}
		for _, metric := range fam.GetMetric() {
			labels := ""
			for _, lp := range metric.GetLabel() {
				labels += lp.GetName() + "=" + lp.GetValue() + ","
			}
			var value float64
			switch {
			case metric.GetGauge() != nil:
				value = metric.GetGauge().GetValue()
			case metric.GetCounter() != nil:
				value = metric.GetCounter().GetValue()
			}
			out[labels] = value
		}
	}
	return out
}

func TestSetConfigured(t *testing.T) {
	m, reg := newTestMetrics(t)

	m.SetConfigured(testConfig())

	assert.Equal(t, map[string]float64{
		"id=default-group,": 1,
		"id=other-group,":   1,
	}, metricValues(t, reg, "botkube_configured_communications"))

	assert.Equal(t, map[string]float64{
		"id=k8s-all-events,": 1,
		"id=k8s-errors,":     1,
	}, metricValues(t, reg, "botkube_configured_sources"))

	assert.Equal(t, map[string]float64{
		"id=k8s-default-tools,": 1,
	}, metricValues(t, reg, "botkube_configured_executors"))

	// Per-source/executor counters are pre-initialized to 0 for configured ids.
	assert.Equal(t, map[string]float64{
		"source=k8s-all-events,": 0,
		"source=k8s-errors,":     0,
	}, metricValues(t, reg, "botkube_source_evaluated_events_count"))

	assert.Equal(t, map[string]float64{
		"executor=k8s-default-tools,": 0,
	}, metricValues(t, reg, "botkube_executor_executed_commands_count"))
}

func TestSetConfiguredRemovesStaleSeries(t *testing.T) {
	m, reg := newTestMetrics(t)
	m.SetConfigured(testConfig())

	m.SetConfigured(&config.Config{
		Communications: map[string]config.Communications{
			"default-group": {},
		},
		Sources: map[string]config.Sources{
			"k8s-errors": {},
		},
		Executors: map[string]config.Executors{},
	})

	assert.Equal(t, map[string]float64{
		"id=default-group,": 1,
	}, metricValues(t, reg, "botkube_configured_communications"))

	assert.Equal(t, map[string]float64{
		"id=k8s-errors,": 1,
	}, metricValues(t, reg, "botkube_configured_sources"))

	assert.Empty(t, metricValues(t, reg, "botkube_configured_executors"))
}

func TestRecordEvaluatedEvent(t *testing.T) {
	m, _ := newTestMetrics(t)
	m.SetConfigured(testConfig())

	m.RecordEvaluatedEvent("k8s-all-events")
	m.RecordEvaluatedEvent("k8s-all-events")
	m.RecordEvaluatedEvent("k8s-errors")
	m.RecordEvaluatedEvent("unknown-source")
	// Empty source increments only the total counter.
	m.RecordEvaluatedEvent("")

	assert.Equal(t, float64(5), testutil.ToFloat64(m.totalEvaluatedEvents))
	assert.Equal(t, float64(2), testutil.ToFloat64(m.sourceEvaluatedEvents.WithLabelValues("k8s-all-events")))
	assert.Equal(t, float64(1), testutil.ToFloat64(m.sourceEvaluatedEvents.WithLabelValues("k8s-errors")))
	assert.Equal(t, float64(1), testutil.ToFloat64(m.sourceEvaluatedEvents.WithLabelValues("unknown-source")))
}

func TestRecordExecutedCommand(t *testing.T) {
	m, _ := newTestMetrics(t)
	m.SetConfigured(testConfig())

	m.RecordExecutedCommand("k8s-default-tools")
	// Duplicates and empty labels are counted only once in per-executor series;
	// the total counter is incremented once per call.
	m.RecordExecutedCommand("k8s-default-tools", "k8s-default-tools", "")
	// No executor (e.g. built-in command): only the total counter.
	m.RecordExecutedCommand()

	assert.Equal(t, float64(3), testutil.ToFloat64(m.totalExecutedCommands))
	assert.Equal(t, float64(2), testutil.ToFloat64(m.executorExecutedCommands.WithLabelValues("k8s-default-tools")))
}

func TestNewDuplicateRegistrationFails(t *testing.T) {
	reg := prometheus.NewRegistry()

	_, err := New(reg)
	require.NoError(t, err)

	_, err = New(reg)
	require.Error(t, err)
}

func TestNilMetricsIsNoop(t *testing.T) {
	var m *Metrics

	assert.NotPanics(t, func() {
		m.SetConfigured(testConfig())
		m.RecordEvaluatedEvent("k8s-all-events")
		m.RecordExecutedCommand("k8s-default-tools")
	})
}
