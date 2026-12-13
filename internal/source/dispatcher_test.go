package source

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
	"github.com/kubeshop/botkube/pkg/action"
	"github.com/kubeshop/botkube/pkg/api/source"
	"github.com/kubeshop/botkube/pkg/bot/interactive"
)

type fakeAnalyticsReporter struct{}

func (fakeAnalyticsReporter) ReportHandledEventSuccess(analytics.ReportEventInput) error { return nil }
func (fakeAnalyticsReporter) ReportHandledEventError(analytics.ReportEventInput, error) error {
	return nil
}
func (fakeAnalyticsReporter) ReportFatalError(error) error { return nil }
func (fakeAnalyticsReporter) Close() error                 { return nil }

type fakeAuditReporter struct{}

func (fakeAuditReporter) ReportExecutorAuditEvent(context.Context, audit.ExecutorAuditEvent) error {
	return nil
}
func (fakeAuditReporter) ReportSourceAuditEvent(context.Context, audit.SourceAuditEvent) error {
	return nil
}

type fakeActionProvider struct{}

func (fakeActionProvider) RenderedActions(any, []string) ([]action.Action, error) { return nil, nil }
func (fakeActionProvider) ExecuteAction(context.Context, action.Action) interactive.CoreMessage {
	return interactive.CoreMessage{}
}

func TestDispatcherDispatchMsgRecordsEvaluatedEvent(t *testing.T) {
	reg := prometheus.NewRegistry()
	botkubeMetrics, err := metrics.New(reg)
	require.NoError(t, err)

	log := logrus.New()
	log.SetOutput(io.Discard)

	d := NewDispatcher(
		log,
		"test-cluster",
		nil,
		nil,
		nil,
		fakeActionProvider{},
		fakeAnalyticsReporter{},
		fakeAuditReporter{},
		nil,
		botkubeMetrics,
	)

	dispatch := PluginDispatch{
		pluginName:        "botkube/kubernetes",
		sourceName:        "k8s-all-events",
		sourceDisplayName: "Kubernetes Events",
	}

	d.dispatchMsg(context.Background(), source.Event{RawObject: map[string]string{"foo": "bar"}}, dispatch)
	d.dispatchMsg(context.Background(), source.Event{RawObject: map[string]string{"foo": "bar"}}, dispatch)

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

	assert.Equal(t, float64(2), values["botkube_total_evaluated_events_count"])
	assert.Equal(t, float64(2), values["botkube_source_evaluated_events_count|source=k8s-all-events"])
}
