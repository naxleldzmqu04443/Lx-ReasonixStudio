package agent

import "testing"

// An output budget larger than the window it shares must never change the
// sole compact_ratio trigger. Output is clipped only at send time.
func TestCompactTriggerIndependentOfOutputBudget(t *testing.T) {
	a := &Agent{
		svc:         agentServices{prov: &sharedWindowTestProvider{budget: 131_072, shared: true}},
		agentConfig: agentConfig{contextWindow: 128_000, compactRatio: defaultCompactRatio},
		sess:        sessionRuntime{output: outputBudgetState{outputBudget: 131_072}},
	}
	trigger := a.compactTrigger()
	want := int(float64(128_000) * defaultCompactRatio)
	if trigger != want {
		t.Fatalf("trigger = %d, want %d (compact_ratio only)", trigger, want)
	}
	// Oversized output budget must not lower the trigger.
	a.sess.output.outputBudget = 200_000
	if got := a.compactTrigger(); got != want {
		t.Fatalf("trigger after larger output budget = %d, want %d", got, want)
	}
	hard := a.hardInputCeiling()
	if hard != 128_000-protocolReserveTokens {
		t.Fatalf("hard ceiling = %d, want window-protocolReserve", hard)
	}
}

func TestRecentTailBudgetScalesFromUserThreshold(t *testing.T) {
	cases := []struct {
		window int
		want   int
	}{
		{128_000, 10_880},
		{400_000, 34_000},
		{1_000_000, 85_000},
		{2_000_000, 170_000},
	}
	for _, tc := range cases {
		a := &Agent{agentConfig: agentConfig{contextWindow: tc.window, compactRatio: defaultCompactRatio}}
		if got := a.recentTailBudget(); got != tc.want {
			t.Fatalf("window %d: recentTailBudget = %d, want %d", tc.window, got, tc.want)
		}
	}
}

func TestCustomRatioScalesAllBudgetsFromTrigger(t *testing.T) {
	for _, tc := range []struct {
		window, trigger, tail, user, recall, target int
	}{
		{1_000_000, 240_000, 24_000, 12_000, 24_000, 96_000},
		{30_000, 7_200, 720, 360, 720, 2_880},
	} {
		a := &Agent{agentConfig: agentConfig{contextWindow: tc.window, compactRatio: 0.24}}
		if got := a.compactTrigger(); got != tc.trigger {
			t.Errorf("window %d trigger = %d, want %d", tc.window, got, tc.trigger)
		}
		if got := a.recentTailBudget(); got != tc.tail {
			t.Errorf("window %d tail = %d, want %d", tc.window, got, tc.tail)
		}
		if got := a.keptUserTurnsBudget(); got != tc.user {
			t.Errorf("window %d user = %d, want %d", tc.window, got, tc.user)
		}
		if got := a.recallBudget(); got != tc.recall {
			t.Errorf("window %d recall = %d, want %d", tc.window, got, tc.recall)
		}
		if got := a.checkpointCeiling(); got != tc.target {
			t.Errorf("window %d target = %d, want %d", tc.window, got, tc.target)
		}
	}
}

func TestCheckpointTargetScalesFromTrigger(t *testing.T) {
	a := &Agent{agentConfig: agentConfig{contextWindow: 1_000_000, compactRatio: 0.85}}
	if got := a.checkpointCeiling(); got != 340_000 {
		t.Fatalf("checkpointCeiling = %d, want 340000", got)
	}
	if got := a.compactTrigger(); got != 850_000 {
		t.Fatalf("compactTrigger = %d, want 850000", got)
	}
}

func TestAcceptCheckpointCandidateRules(t *testing.T) {
	a := &Agent{agentConfig: agentConfig{contextWindow: 1_000_000, compactRatio: 0.85}}
	// 20% candidate under normal path: accept.
	if err := a.acceptCheckpointCandidate(CompactionTriggerPressure, false, 850_000, 180_000, 50_000); err != nil {
		t.Fatalf("20%% candidate: %v", err)
	}
	// Protected complete units may exceed the 40% target when still below the trigger.
	if err := a.acceptCheckpointCandidate(CompactionTriggerPressure, false, 850_000, 510_000, 50_000); err != nil {
		t.Fatalf("protected candidate over target: %v", err)
	}
	// A large fixed prefix is not an economic rejection.
	if err := a.acceptCheckpointCandidate(CompactionTriggerPressure, false, 900_000, 600_000, 520_000); err != nil {
		t.Fatalf("large fixed prefix: %v", err)
	}
	// A result still above the trigger is rejected for capacity, not economics.
	if err := a.acceptCheckpointCandidate(CompactionTriggerPressure, false, 900_000, 860_000, 520_000); err == nil {
		t.Fatal("candidate above trigger should reject")
	}
	// Manual below trigger: accept any reduction.
	if err := a.acceptCheckpointCandidate(CompactionTriggerManual, false, 100_000, 80_000, 10_000); err != nil {
		t.Fatalf("manual below trigger: %v", err)
	}
}
