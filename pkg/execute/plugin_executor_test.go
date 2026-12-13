package execute

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/kubeshop/botkube/pkg/config"
)

func TestPluginExecutor_GetCommandPrefix(t *testing.T) {
	testCases := []struct {
		Name     string
		In       []string
		Expected string
	}{
		{
			Name:     "Single command",
			In:       []string{"kubectl"},
			Expected: "kubectl",
		},
		{
			Name:     "Single verb",
			In:       []string{"kubectl", "get"},
			Expected: "kubectl get",
		},
		{
			Name:     "Multiple args",
			In:       []string{"kubectl", "get", "pods", "-n", "default"},
			Expected: "kubectl get",
		},
		{
			Name:     "Multi-word verb",
			In:       []string{"doctor", "can I ask a question"},
			Expected: "doctor {multi-word arg}",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Name, func(t *testing.T) {
			p := &PluginExecutor{}

			// when
			out := p.GetCommandPrefix(tc.In)

			// then
			assert.Equal(t, tc.Expected, out)
		})
	}
}

func TestPluginExecutor_MatchingExecutorBindings(t *testing.T) {
	testCases := []struct {
		Name     string
		Bindings []string
		CmdName  string
		Expected []string
	}{
		{
			Name:     "single matching binding",
			Bindings: []string{"kubectl-read-only"},
			CmdName:  "kubectl",
			Expected: []string{"kubectl-read-only"},
		},
		{
			Name:     "multiple matching bindings are deduplicated",
			Bindings: []string{"kubectl-read-only", "kubectl-admin", "kubectl-read-only", "unknown"},
			CmdName:  "kubectl",
			Expected: []string{"kubectl-read-only", "kubectl-admin"},
		},
		{
			Name:     "disabled plugin does not match",
			Bindings: []string{"kubectl-disabled"},
			CmdName:  "kubectl",
			Expected: nil,
		},
		{
			Name:     "unknown command does not match",
			Bindings: []string{"kubectl-read-only"},
			CmdName:  "doctor",
			Expected: nil,
		},
	}

	p := &PluginExecutor{
		cfg: config.Config{
			Executors: map[string]config.Executors{
				"kubectl-read-only": {
					Plugins: config.Plugins{
						"botkube/kubectl@v1.0.0": {Enabled: true},
					},
				},
				"kubectl-admin": {
					Plugins: config.Plugins{
						"botkube/kubectl@v1.0.0": {Enabled: true},
						"botkube/doctor@v1.0.0":  {Enabled: true},
					},
				},
				"kubectl-disabled": {
					Plugins: config.Plugins{
						"botkube/kubectl@v1.0.0": {Enabled: false},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Name, func(t *testing.T) {
			assert.Equal(t, tc.Expected, p.matchingExecutorBindings(tc.Bindings, tc.CmdName))
		})
	}
}
