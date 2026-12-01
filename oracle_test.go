package fixture

import (
	"os"
	"testing"
)

// The two independent enumerators must count the same linear extensions, and
// Verify must agree with the receipt-set oracle on every string over the
// action alphabet up to the history length.
func TestOracleAgreementOnScenarios(t *testing.T) {
	cases := loadScenarios(t)
	for _, id := range []string{
		"two-retries",
		"same-label-different-role",
		"prefix-is-not-proof",
		"planned-empty-batch",
		"synthetic-compression",
	} {
		c := cases[id]
		rep, err := ExhaustiveOracle(c, 10, 200000)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if !rep.Agreement {
			t.Fatalf("%s: enumerator/verifier mismatch: %v", id, rep.Mismatches)
		}
		if rep.TopoOrders != rep.SwapOrders || rep.TopoOrders < 1 {
			t.Fatalf("%s: topo=%d swap=%d", id, rep.TopoOrders, rep.SwapOrders)
		}
		if rep.LegalReceipts < 1 || rep.TestedStrings < 1 {
			t.Fatalf("%s: empty enumeration: %+v", id, rep)
		}
		t.Logf("%s: topoOrders=%d swapOrders=%d legalReceipts=%d testedStrings=%d",
			id, rep.TopoOrders, rep.SwapOrders, rep.LegalReceipts, rep.TestedStrings)
	}
}

// A deliberately unconstrained segment shows that adjacent-swap BFS really
// explores every permutation (n! linear extensions), while a fixed chain has
// exactly one.
func TestSwapBFSCoversAllPermutations(t *testing.T) {
	free := Case{
		ID: "free-three",
		Events: []Event{
			{ID: "a", Action: "alpha"},
			{ID: "b", Action: "beta"},
			{ID: "c", Action: "gamma"},
		},
		Public: []string{"alpha", "beta", "gamma"},
	}
	m, err := build(&free)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(m.enumerateTopoOrders()); got != 6 {
		t.Fatalf("free segment topo orders = %d, want 6", got)
	}
	if got := len(m.enumerateSwapOrders()); got != 6 {
		t.Fatalf("free segment swap orders = %d, want 6", got)
	}

	chained := free
	chained.Fixed = [][2]int{{0, 1}, {1, 2}}
	m2, err := build(&chained)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(m2.enumerateSwapOrders()); got != 1 {
		t.Fatalf("fully chained swap orders = %d, want 1", got)
	}
}

// The shipped fixture.json: reference projection verifies, the reversed
// boundary projection is rejected with an anchor crossing.
func TestReferenceAndBoundaryFixture(t *testing.T) {
	data, err := os.ReadFile("fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := LoadCases(data)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Case{}
	for _, c := range cases {
		byID[c.ID] = c
	}

	ref := Verify(byID["reference"])
	if !ref.Legal {
		t.Fatalf("reference projection must verify: %s", ref.Counterexample)
	}
	if ref.ConfirmedAnchors != 1 {
		t.Fatalf("reference confirmed anchors = %d, want 1", ref.ConfirmedAnchors)
	}

	boundary := Verify(byID["boundary"])
	if boundary.Legal {
		t.Fatal("the reversed boundary projection must not verify")
	}
	if boundary.Counterexample.Reason != ReasonAnchorCrossed {
		t.Fatalf("boundary reason = %s, want anchor_crossed", boundary.Counterexample.Reason)
	}

	// The exercise phrase from the fixture stays honest: multiset equality
	// alone never establishes order legality.
	rep, err := ExhaustiveOracle(byID["reference"], 6, 10000)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Agreement {
		t.Fatalf("reference oracle disagreement: %v", rep.Mismatches)
	}
}
