package panel

import (
	"testing"

	"github.com/wangsirco/berth/internal/change"
)

func TestPanelGuard(t *testing.T) {
	for _, c := range []struct {
		unit, project, action string
		risk                  change.Risk
		refused               bool
	}{
		{"", "berth-edge", "remove", "", true},
		{"", "berth-edge", "down", "", true},
		{"", "berth-edge", "stop", "", true},
		{"berth-agent.service", "", "stop", "", true},
		{"berth-panel.service", "", "disable", "", true},
		{"berth-panel.service", "", "restart", change.RiskHigh, false},
		{"", "berth-edge", "restart", change.RiskHigh, false},
		{"", "berth-proxy", "down", change.RiskHigh, false}, // an extension may stop
		{"", "berth-proxy", "restart", "", false},
		{"", "my-app", "remove", "", false},
		{"nginx.service", "", "stop", "", false},
	} {
		r, err := panelGuard(c.unit, c.project, c.action)
		if (err != nil) != c.refused || r != c.risk {
			t.Errorf("%s%s %s: risk %q err %v", c.unit, c.project, c.action, r, err)
		}
	}
}
