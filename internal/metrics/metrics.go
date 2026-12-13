// Package metrics exposes Botkube-specific Prometheus metrics.
//
// All metrics use the "botkube_" prefix:
//
//   - botkube_configured_communications (gauge, label: id)
//     One series per configured communication group, value 1.
//   - botkube_configured_sources (gauge, label: id)
//     One series per configured source, value 1. The id is the source
//     name (alias) from the configuration, e.g. "k8s-all-events".
//   - botkube_configured_executors (gauge, label: id)
//     One series per configured executor, value 1. The id is the executor
//     name (alias) from the configuration, e.g. "k8s-default-tools".
//   - botkube_total_evaluated_events_count (counter)
//     Total number of events evaluated by Botkube (received from sources).
//   - botkube_source_evaluated_events_count (counter, label: source)
//     Number of events evaluated by a single source, labeled by the
//     source name (alias) from the configuration. Configured sources are
//     pre-initialized to 0 so that silent sources are visible in metrics.
//   - botkube_total_executed_commands_count (counter)
//     Total number of commands executed by Botkube.
//   - botkube_executor_executed_commands_count (counter, label: executor)
//     Number of commands executed by a single configured executor, labeled
//     by the executor name (alias) from the configuration. If a command is
//     executed with configs from multiple executor configurations, it is
//     attributed to each of them. Configured executors are
//     pre-initialized to 0. Built-in commands (e.g. ping) have no executor
//     configuration and are counted only in the total counter. Help
//     requests are not counted as executed commands.
//
// The zero value is not usable; use New. A nil *Metrics is safe to use:
// all methods become no-ops, which allows callers to treat metrics as
// optional (e.g. in tests).
package metrics

import (
	"fmt"
	"sync"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/kubeshop/botkube/pkg/config"
	"github.com/kubeshop/botkube/pkg/maputil"
)

// Metrics holds Botkube-specific Prometheus collectors.
type Metrics struct {
	mu sync.Mutex

	configuredCommunications *prometheus.GaugeVec
	configuredSources        *prometheus.GaugeVec
	configuredExecutors      *prometheus.GaugeVec

	totalEvaluatedEvents     prometheus.Counter
	sourceEvaluatedEvents    *prometheus.CounterVec
	totalExecutedCommands    prometheus.Counter
	executorExecutedCommands *prometheus.CounterVec

	// ids of the currently exposed configured series, used to delete
	// stale series when the configuration changes.
	communications map[string]struct{}
	sources        map[string]struct{}
	executors      map[string]struct{}
}

// New creates and registers Botkube-specific metrics on the given registerer.
// If reg is nil, the default Prometheus registerer is used, which is also
// the one served by promhttp.Handler() on the /metrics endpoint.
func New(reg prometheus.Registerer) (*Metrics, error) {
	if reg == nil {
		reg = prometheus.DefaultRegisterer
	}

	m := &Metrics{
		configuredCommunications: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "botkube_configured_communications",
			Help: "Number of configured communications. One series per configured communication group (label: id).",
		}, []string{"id"}),
		configuredSources: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "botkube_configured_sources",
			Help: "Number of configured sources. One series per configured source (label: id).",
		}, []string{"id"}),
		configuredExecutors: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "botkube_configured_executors",
			Help: "Number of configured executors. One series per configured executor (label: id).",
		}, []string{"id"}),
		totalEvaluatedEvents: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "botkube_total_evaluated_events_count",
			Help: "Total number of events evaluated by Botkube.",
		}),
		sourceEvaluatedEvents: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "botkube_source_evaluated_events_count",
			Help: "Number of events evaluated by a single source (label: source).",
		}, []string{"source"}),
		totalExecutedCommands: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "botkube_total_executed_commands_count",
			Help: "Total number of commands executed by Botkube.",
		}),
		executorExecutedCommands: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "botkube_executor_executed_commands_count",
			Help: "Number of commands executed by a single executor (label: executor).",
		}, []string{"executor"}),
		communications: map[string]struct{}{},
		sources:        map[string]struct{}{},
		executors:      map[string]struct{}{},
	}

	collectors := []prometheus.Collector{
		m.configuredCommunications,
		m.configuredSources,
		m.configuredExecutors,
		m.totalEvaluatedEvents,
		m.sourceEvaluatedEvents,
		m.totalExecutedCommands,
		m.executorExecutedCommands,
	}
	for _, c := range collectors {
		if err := reg.Register(c); err != nil {
			return nil, fmt.Errorf("while registering Botkube metric: %w", err)
		}
	}

	return m, nil
}

// SetConfigured (re)sets the configured_* gauges from the given configuration.
// Each configured communication group, source and executor gets a series with
// value 1. Series for entries that are no longer configured are removed.
// The per-source and per-executor counters for configured entries are created
// with value 0 if they do not exist yet, so idle sources/executors are visible.
func (m *Metrics) SetConfigured(cfg *config.Config) {
	if m == nil || cfg == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.communications = m.setConfiguredIDs(m.configuredCommunications, m.communications, maputil.SortKeys(cfg.Communications))

	sourceIDs := maputil.SortKeys(cfg.Sources)
	m.sources = m.setConfiguredIDs(m.configuredSources, m.sources, sourceIDs)
	for _, id := range sourceIDs {
		// Pre-initialize so the series exists (at 0) even before the
		// first event is evaluated by this source.
		m.sourceEvaluatedEvents.WithLabelValues(id)
	}

	executorIDs := maputil.SortKeys(cfg.Executors)
	m.executors = m.setConfiguredIDs(m.configuredExecutors, m.executors, executorIDs)
	for _, id := range executorIDs {
		m.executorExecutedCommands.WithLabelValues(id)
	}
}

// setConfiguredIDs sets gauge series with the given label name "id" to 1 for
// every id and deletes series that are not in ids anymore. It returns the new
// set of ids. Callers must hold m.mu.
func (m *Metrics) setConfiguredIDs(vec *prometheus.GaugeVec, previous map[string]struct{}, ids []string) map[string]struct{} {
	current := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		vec.WithLabelValues(id).Set(1)
		current[id] = struct{}{}
	}

	for id := range previous {
		if _, ok := current[id]; !ok {
			vec.DeleteLabelValues(id)
		}
	}

	return current
}

// RecordEvaluatedEvent records one event evaluated by Botkube. The source is
// the name (alias) of the source that produced the event, as defined in the
// configuration. An empty source increments only the total counter.
func (m *Metrics) RecordEvaluatedEvent(source string) {
	if m == nil {
		return
	}

	m.totalEvaluatedEvents.Inc()
	if source != "" {
		m.sourceEvaluatedEvents.WithLabelValues(source).Inc()
	}
}

// RecordExecutedCommand records one command executed by Botkube. Every
// non-empty executor name (alias from the configuration) is attributed one
// executed command; duplicates are counted only once. Calling it without any
// executor (e.g. for built-in commands) increments only the total counter.
func (m *Metrics) RecordExecutedCommand(executors ...string) {
	if m == nil {
		return
	}

	m.totalExecutedCommands.Inc()

	seen := make(map[string]struct{}, len(executors))
	for _, executor := range executors {
		if executor == "" {
			continue
		}
		if _, ok := seen[executor]; ok {
			continue
		}
		seen[executor] = struct{}{}
		m.executorExecutedCommands.WithLabelValues(executor).Inc()
	}
}
