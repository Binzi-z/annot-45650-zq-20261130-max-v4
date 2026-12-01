package fixture

import (
	"fmt"
)

// LargeFixtureConfig sizes the deterministic big drill used for the local
// retention-rule experiment.
type LargeFixtureConfig struct {
	// Batches is the number of handling batches.
	Batches int
	// EventsPerBatch events are generated per non-empty batch.
	EventsPerBatch int
	// AnchorEvery places one anchor every N events inside a batch.
	AnchorEvery int
	// EmptyBatchIndices declares batches the drill planned as empty.
	EmptyBatchIndices map[int]bool
	// Seed makes generation deterministic; no math/rand is needed.
	Seed int
}

// LargeFixture is the generated drill plus the two policies compared in the
// experiment.
type LargeFixture struct {
	Case         Case
	Baseline     Policy // monitored records are droppable
	Strict       Policy // one local rule flips monitored to required
	FlippedRule  LocalRule
	TotalAnchors int
	Monitored    string
}

// GenerateLargeFixture builds a fully deterministic history: every batch
// cycles prepare/scan/monitored/retry labels, anchors split the batches into
// anchor-bounded segments, and some scan records are synthetic duplicates.
func GenerateLargeFixture(cfg LargeFixtureConfig) *LargeFixture {
	if cfg.Batches <= 0 {
		cfg.Batches = 24
	}
	if cfg.EventsPerBatch <= 0 {
		cfg.EventsPerBatch = 5
	}
	if cfg.AnchorEvery <= 0 {
		cfg.AnchorEvery = 6
	}
	labels := []string{"prepare", "scan", "monitored", "retry"}
	monitored := "monitored"

	c := Case{ID: "large-drill", Policy: Policy{
		AnchorLabel: "anchor",
		// Baseline: monitored records may be compressed away everywhere;
		// the strict policy below re-mandates them inside one batch.
		Droppable: []string{"scan", "retry", "monitored"},
		BatchPlan: map[string]int{},
	}}
	anchorCount := 0
	eventIndex := -1
	batchCounts := map[string]int{}
	addFixed := func(before, after int) {
		c.Fixed = append(c.Fixed, [2]int{before, after})
	}

	for b := 0; b < cfg.Batches; b++ {
		batchID := fmt.Sprintf("B%02d", b)
		if cfg.EmptyBatchIndices[b] {
			c.Policy.BatchPlan[batchID] = 0
			continue
		}
		prevInBatch := -1
		for k := 0; k < cfg.EventsPerBatch; k++ {
			// An anchor opens the batch every AnchorEvery events of global work.
			if eventIndex >= 0 && (eventIndex+1)%cfg.AnchorEvery == 0 {
				eventIndex++
				c.Events = append(c.Events, Event{
					ID:     fmt.Sprintf("e%d-anchor", eventIndex),
					Action: "anchor",
					Anchor: true,
					Batch:  batchID,
					Role:   "supervisor",
				})
				anchorCount++
				batchCounts[batchID]++
				if prevInBatch >= 0 {
					addFixed(prevInBatch, eventIndex)
				}
				prevInBatch = eventIndex
			}
			eventIndex++
			label := labels[(k+b+cfg.Seed)%len(labels)]
			e := Event{
				ID:      fmt.Sprintf("e%d", eventIndex),
				Action:  label,
				Batch:   batchID,
				Role:    roleFor(label),
				Station: fmt.Sprintf("W%d", (b+k+cfg.Seed)%7),
			}
			// Every second scan is a synthetic duplicate eligible for coalescing.
			if label == "scan" && k%2 == 1 {
				e.Synthetic = true
			}
			c.Events = append(c.Events, e)
			batchCounts[batchID]++
			if prevInBatch >= 0 {
				addFixed(prevInBatch, eventIndex)
			}
			prevInBatch = eventIndex
		}
	}
	// The plan records the exact realized counts, including inserted anchors.
	for batchID, n := range batchCounts {
		c.Policy.BatchPlan[batchID] = n
	}

	strict := c.Policy
	flip := LocalRule{Batch: "B00", Action: monitored, Required: true}
	strict.LocalRules = append([]LocalRule(nil), c.Policy.LocalRules...)
	strict.LocalRules = append(strict.LocalRules, flip)

	return &LargeFixture{
		Case:         c,
		Baseline:     c.Policy,
		Strict:       strict,
		FlippedRule:  flip,
		TotalAnchors: anchorCount,
		Monitored:    monitored,
	}
}

func roleFor(action string) string {
	switch action {
	case "prepare":
		return "operator"
	case "scan":
		return "sensor"
	case "monitored":
		return "analyst"
	case "retry":
		return "responder"
	default:
		return "operator"
	}
}

// ExperimentResult records the measured effect of flipping one local
// retention rule on the big fixture.
type ExperimentResult struct {
	Events       int       `json:"events"`
	TotalAnchors int       `json:"totalAnchors"`
	Baseline     *Verdict  `json:"baseline"`
	Strict       *Verdict  `json:"strict"`
	FlippedRule  LocalRule `json:"flippedRule"`
	// BaselineReceiptLen / StrictReceiptLen show the observable effect of the
	// flipped local retention rule.
	BaselineReceiptLen int `json:"baselineReceiptLen"`
	StrictReceiptLen   int `json:"strictReceiptLen"`
	// ReconfirmedAnchors is the anchor count re-confirmed after the flip.
	ReconfirmedAnchors int `json:"reconfirmedAnchors"`
	// AnchorCountChanged reports whether the flip disturbed any anchor barrier.
	AnchorCountChanged bool `json:"anchorCountChanged"`
	// RejectedReceipt demonstrates the shortest anchor-crossing counterexample
	// on a deliberately tampered receipt of the big fixture.
	RejectedReceipt *Verdict `json:"rejectedReceipt"`
}

// RunRetentionExperiment verifies the canonical receipt under both policies
// and, additionally, a tampered receipt whose first two anchor-bounded tokens
// are swapped across an anchor.
func RunRetentionExperiment(lf *LargeFixture) *ExperimentResult {
	baselineCase := lf.Case
	baselineCase.Policy = lf.Baseline
	m, err := build(&baselineCase)
	if err != nil {
		panic(err) // generated fixtures are valid by construction
	}
	baselineCase.Public = project(baselineCase, m, canonicalOrder(m))
	baseline := Verify(baselineCase)

	strictCase := lf.Case
	strictCase.Policy = lf.Strict
	m2, err := build(&strictCase)
	if err != nil {
		panic(err)
	}
	strictCase.Public = project(strictCase, m2, canonicalOrder(m2))
	strict := Verify(strictCase)

	// Tampered receipt: take the strict canonical receipt and move the first
	// anchor token one position later. The anchor is a protected state-change
	// point, so its displacement cannot be explained by label aliasing.
	tampered := append([]string(nil), strictCase.Public...)
	anchorPos := -1
	for i, tok := range tampered {
		if tok == lf.Case.Policy.AnchorName() {
			anchorPos = i
			break
		}
	}
	rejected := &Verdict{}
	if anchorPos >= 0 && anchorPos+1 < len(tampered) && tampered[anchorPos+1] != lf.Case.Policy.AnchorName() {
		tampered[anchorPos], tampered[anchorPos+1] = tampered[anchorPos+1], tampered[anchorPos]
		rejectCase := strictCase
		rejectCase.Public = tampered
		rejected = Verify(rejectCase)
	}

	return &ExperimentResult{
		Events:             len(lf.Case.Events),
		TotalAnchors:       lf.TotalAnchors,
		Baseline:           baseline,
		Strict:             strict,
		FlippedRule:        lf.FlippedRule,
		BaselineReceiptLen: len(baseline.CanonicalReceipt),
		StrictReceiptLen:   len(strict.CanonicalReceipt),
		ReconfirmedAnchors: strict.ConfirmedAnchors,
		AnchorCountChanged: baseline.ConfirmedAnchors != strict.ConfirmedAnchors,
		RejectedReceipt:    rejected,
	}
}
