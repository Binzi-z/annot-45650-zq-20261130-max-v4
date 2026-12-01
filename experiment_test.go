package fixture

import "testing"

// On the large deterministic fixture, flipping one local retention rule must
// make the strict receipt longer while every anchor barrier is re-confirmed.
func TestRetentionExperiment(t *testing.T) {
	lf := GenerateLargeFixture(LargeFixtureConfig{
		Batches:           24,
		EventsPerBatch:    5,
		AnchorEvery:       6,
		EmptyBatchIndices: map[int]bool{7: true, 19: true},
		Seed:              3,
	})
	if lf.TotalAnchors < 5 {
		t.Fatalf("too few anchors generated: %d", lf.TotalAnchors)
	}

	res := RunRetentionExperiment(lf)
	if !res.Baseline.Legal || !res.Strict.Legal {
		t.Fatalf("both canonical receipts must verify: baseline=%v strict=%v",
			res.Baseline.Counterexample, res.Strict.Counterexample)
	}
	if res.ReconfirmedAnchors != res.TotalAnchors {
		t.Fatalf("re-confirmed anchors = %d, want %d", res.ReconfirmedAnchors, res.TotalAnchors)
	}
	if res.AnchorCountChanged {
		t.Fatal("a retention-only flip must not disturb anchor barriers")
	}
	if !(res.StrictReceiptLen > res.BaselineReceiptLen) {
		t.Fatalf("strict receipt len %d must exceed baseline len %d after mandating monitored events",
			res.StrictReceiptLen, res.BaselineReceiptLen)
	}
	if res.RejectedReceipt == nil || res.RejectedReceipt.Legal {
		t.Fatal("the tampered receipt must be rejected")
	}
	if res.RejectedReceipt.Counterexample.Reason != ReasonAnchorCrossed {
		t.Fatalf("tampered reason = %s, want anchor_crossed",
			res.RejectedReceipt.Counterexample.Reason)
	}
	t.Logf("large fixture: events=%d anchors=%d baselineReceipt=%d strictReceipt=%d reconfirmedAnchors=%d",
		res.Events, res.TotalAnchors, res.BaselineReceiptLen, res.StrictReceiptLen, res.ReconfirmedAnchors)
}

// Determinism: regenerating the same configuration yields the same history.
func TestLargeFixtureDeterministic(t *testing.T) {
	cfg := LargeFixtureConfig{Batches: 8, EventsPerBatch: 4, AnchorEvery: 5, Seed: 1}
	a := GenerateLargeFixture(cfg)
	b := GenerateLargeFixture(cfg)
	if len(a.Case.Events) != len(b.Case.Events) {
		t.Fatal("regenerated fixture changed length")
	}
	for i := range a.Case.Events {
		if a.Case.Events[i] != b.Case.Events[i] {
			t.Fatalf("event %d differs across regenerations", i)
		}
	}
}
