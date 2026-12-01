package fixture

import (
	"os"
	"testing"
)

func loadScenarios(t *testing.T) map[string]Case {
	t.Helper()
	data, err := os.ReadFile("testdata/scenarios.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := LoadFixture(data)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Case{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	return byID
}

// Scenario 1: two consecutive retries are both mandatory; deleting one of them
// must produce a deleted_action counterexample naming the retry class.
func TestTwoConsecutiveRetries(t *testing.T) {
	cases := loadScenarios(t)

	good := Verify(cases["two-retries"])
	if !good.Legal {
		t.Fatalf("two-retries should verify, got %s", good.Counterexample)
	}
	if len(good.CanonicalReceipt) != 3 {
		t.Fatalf("canonical receipt = %v", good.CanonicalReceipt)
	}

	bad := Verify(cases["two-retries-missing-one"])
	if bad.Legal {
		t.Fatal("a receipt hiding one mandatory retry must not verify")
	}
	if bad.Counterexample.Reason != ReasonDeletedAction {
		t.Fatalf("reason = %s, want deleted_action", bad.Counterexample.Reason)
	}
	if bad.Counterexample.Action != "retry" {
		t.Fatalf("deleted action class = %q, want retry", bad.Counterexample.Action)
	}
	if len(bad.Counterexample.Prefix) == 0 {
		t.Fatal("counterexample must carry the shortest failing prefix")
	}
	t.Logf("two-retries counterexample: %s", bad.Counterexample)
}

// Scenario 2: two events share an action label but have different roles. The
// receipt can show the label twice, yet moving either record across the anchor
// is still illegal: labels do not erase identity-based barriers.
func TestSameLabelDifferentRole(t *testing.T) {
	cases := loadScenarios(t)

	good := Verify(cases["same-label-different-role"])
	if !good.Legal {
		t.Fatalf("legal same-label receipt rejected: %s", good.Counterexample)
	}
	if good.ConfirmedAnchors != 1 {
		t.Fatalf("confirmed anchors = %d, want 1", good.ConfirmedAnchors)
	}

	crossed := Verify(cases["same-label-different-role-crossed"])
	if crossed.Legal {
		t.Fatal("a same-label swap across an anchor must not verify")
	}
	if crossed.Counterexample.Reason != ReasonAnchorCrossed {
		t.Fatalf("reason = %s, want anchor_crossed", crossed.Counterexample.Reason)
	}
	if crossed.Counterexample.AnchorEvent != 1 {
		t.Fatalf("crossed anchor event = %d, want 1", crossed.Counterexample.AnchorEvent)
	}
}

// Scenario 3: matching a legal prefix never proves the receipt is complete.
func TestPrefixCannotProveCompleteness(t *testing.T) {
	cases := loadScenarios(t)
	v := Verify(cases["prefix-is-not-proof"])
	if v.Legal {
		t.Fatal("a legal prefix plus a surplus token must not verify")
	}
	if v.Counterexample.Reason != ReasonExtraPublished {
		t.Fatalf("reason = %s, want extra_published", v.Counterexample.Reason)
	}
	if v.ConfirmedAnchors != 1 {
		t.Fatalf("anchors before the surplus tail = %d, want 1", v.ConfirmedAnchors)
	}

	// The same prefix without the surplus token is genuinely legal.
	c := cases["prefix-is-not-proof"]
	c.Public = c.Public[:3]
	if !Verify(c).Legal {
		t.Fatal("the underlying prefix should verify on its own")
	}
}

// Scenario 4: a planned empty batch is legal while absent, but any record
// filed under it makes the complete history illegal.
func TestPlannedEmptyBatch(t *testing.T) {
	cases := loadScenarios(t)

	good := Verify(cases["planned-empty-batch"])
	if !good.Legal {
		t.Fatalf("planned empty batch should verify: %s", good.Counterexample)
	}

	bad := Verify(cases["planned-empty-batch-violated"])
	if bad.Legal {
		t.Fatal("a history with an event in a planned-empty batch must be illegal")
	}
	if bad.Counterexample.Reason != ReasonHistoryIllegal {
		t.Fatalf("reason = %s, want history_illegal", bad.Counterexample.Reason)
	}
}

// Synthetic records of one handling pass compress into one disclosed token,
// but only while they stay adjacent in the kept, coalesced projection.
func TestSyntheticCompression(t *testing.T) {
	cases := loadScenarios(t)
	v := Verify(cases["synthetic-compression"])
	if !v.Legal {
		t.Fatalf("synthetic compression should verify: %s", v.Counterexample)
	}
	if got := len(v.CanonicalReceipt); got != 3 {
		t.Fatalf("canonical receipt length = %d, want 3 (scan, anchor, scan)", got)
	}
	if v.ConfirmedAnchors != 1 {
		t.Fatalf("confirmed anchors = %d, want 1", v.ConfirmedAnchors)
	}
}
