package execute

import (
	"context"
	"io"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kubeshop/botkube/internal/analytics"
	"github.com/kubeshop/botkube/internal/audit"
	"github.com/kubeshop/botkube/internal/metrics"
	"github.com/kubeshop/botkube/pkg/config"
)

type fakeAnalyticsReporter struct{}

func (fakeAnalyticsReporter) ReportCommand(analytics.ReportCommandInput) error { return nil }

type fakeAuditReporter struct{}

func (fakeAuditReporter) ReportExecutorAuditEvent(context.Context, audit.ExecutorAuditEvent) error {
	return nil
}
func (fakeAuditReporter) ReportSourceAuditEvent(context.Context, audit.SourceAuditEvent) error {
	return nil
}

func counterValues(t *testing.T, reg *prometheus.Registry) map[string]float64 {
	t.Helper()

	families, err := reg.Gather()
	require.NoError(t, err)

	values := map[string]float64{}
	for _, fam := range families {
		for _, metric := range fam.GetMetric() {
			if metric.GetCounter() == nil {
				continue
			}
			key := fam.GetName()
			for _, lp := range metric.GetLabel() {
				key += "|" + lp.GetName() + "=" + lp.GetValue()
			}
			values[key] = metric.GetCounter().GetValue()
		}
	}
	return values
}

func newExecutorForMetricsTest(t *testing.T, message string) (*DefaultExecutor, *prometheus.Registry) {
	t.Helper()

	log := logrus.New()
	log.SetOutput(io.Discard)

	cfg := config.Config{
		Settings: config.Settings{ClusterName: "test-cluster"},
	}

	reg := prometheus.NewRegistry()
	botkubeMetrics, err := metrics.New(reg)
	require.NoError(t, err)

	mapping, err := NewCmdsMapping([]CommandExecutor{
		NewPingExecutor(log, "v1.0.0"),
	})
	require.NoError(t, err)

	e := &DefaultExecutor{
		log:               log,
		cfg:               cfg,
		analyticsReporter: fakeAnalyticsReporter{},
		auditReporter:     fakeAuditReporter{},
		pluginExecutor:    NewPluginExecutor(log, cfg, nil, nil),
		cmdsMapping:       mapping,
		conversation:      Conversation{IsKnown: true},
		message:           message,
		platform:          config.SocketSlackCommPlatformIntegration,
		metrics:           botkubeMetrics,
	}

	return e, reg
}

func TestDefaultExecutorExecuteBuiltinCommandRecordsExecutedCommand(t *testing.T) {
	e, reg := newExecutorForMetricsTest(t, "ping")

	msg := e.Execute(context.Background())
	require.NotEmpty(t, msg.Message.BaseBody.CodeBlock)

	values := counterValues(t, reg)
	assert.Equal(t, float64(1), values["botkube_total_executed_commands_count"])
	// Built-in commands have no configured executor, so no per-executor series.
	_, hasExecutorSeries := values["botkube_executor_executed_commands_count"]
	assert.False(t, hasExecutorSeries)
}

func TestDefaultExecutorExecuteUnknownCommandDoesNotRecordExecutedCommand(t *testing.T) {
	e, reg := newExecutorForMetricsTest(t, "nonexistentverb")

	e.Execute(context.Background())

	values := counterValues(t, reg)
	assert.Equal(t, float64(0), values["botkube_total_executed_commands_count"])
}
