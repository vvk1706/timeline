package cc

import (
	"testing"
	"time"

	"chronomap/internal/bus"
)

func TestAgentStatusesJoinHeartbeatAndTokens(t *testing.T) {
	now := time.Now().UTC()
	beats := []beat{
		{at: now.Add(-10 * time.Second), instance: "agents-1", model: "m", types: []string{"concierge", "researcher"}},
		{at: now.Add(-5 * time.Minute), instance: "agents-0", model: "old", types: []string{"researcher", "resolver"}},
	}
	usage := []bus.AgentUsageRow{{Agent: "researcher", Tokens: 120, TokensToday: 20}}
	got := map[string]AgentStatus{}
	var order []string
	for _, s := range agentStatuses(beats, usage, now) {
		got[s.Name] = s
		order = append(order, s.Name)
	}
	if len(order) != 4 || order[0] != "concierge" || order[1] != "researcher" || order[2] != "resolver" || order[3] != "connector" {
		t.Fatalf("roster order: %v", order)
	}
	if s := got["concierge"]; !s.Online || s.Instance != "agents-1" || s.Tokens != 0 {
		t.Errorf("concierge: %+v", s)
	}
	if s := got["researcher"]; !s.Online || s.Instance != "agents-1" || s.Tokens != 120 || s.TokensToday != 20 {
		t.Errorf("researcher takes the newest heartbeat: %+v", s)
	}
	if s := got["resolver"]; s.Online || s.LastSeen.IsZero() {
		t.Errorf("resolver beat 5 min ago must be offline but seen: %+v", s)
	}
	if s := agentStatuses(nil, nil, now)[0]; s.Online || !s.LastSeen.IsZero() {
		t.Errorf("no heartbeat must be offline: %+v", s)
	}
}
