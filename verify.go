package fixture

import (
	"fmt"
	"sort"
	"strings"
)

// Reason classifies why a published sequence is rejected.
type Reason string

const (
	ReasonOK Reason = "ok"
	// ReasonHistoryIllegal: the declared complete history itself is invalid
	// (bad fixed edge, cycle, broken batch plan, planned empty batch, ...).
	ReasonHistoryIllegal Reason = "history_illegal"
	// ReasonDeletedAction: a mandatory record (or the token it projects to)
	// is absent — some action class was deleted from the receipt.
	ReasonDeletedAction Reason = "deleted_action"
	// ReasonAnchorCrossed: tokens on the two sides of an anchor change sides,
	// so the equivalent swap would cross a protected state-change point.
	ReasonAnchorCrossed Reason = "anchor_crossed"
	// ReasonExtraPublished: every mandatory token found a place, but the
	// receipt keeps tokens no legal history can produce.
	ReasonExtraPublished Reason = "extra_published"
)

// Counterexample is the shortest public prefix witnessing the rejection.
type Counterexample struct {
	Reason Reason `json:"reason"`
	Detail string `json:"detail"`
	// Prefix is the shortest prefix of the public sequence that already fails.
	Prefix []string `json:"prefix"`
	// Action names the missing mandatory action class, when applicable.
	Action string `json:"action,omitempty"`
	// AnchorEvent is the event index of the crossed/missing anchor, -1 otherwise.
	AnchorEvent int `json:"anchorEvent,omitempty"`
	// AnchorAction is the label of the crossed/missing anchor.
	AnchorAction string `json:"anchorAction,omitempty"`
}

// Verdict is the result of verifying one case.
type Verdict struct {
	CaseID string `json:"caseId"`
	Legal  bool   `json:"legal"`
	// ConfirmedAnchors counts anchor tokens whose position relative to every
	// kept non-anchor event is re-confirmed by the public sequence.
	ConfirmedAnchors int `json:"confirmedAnchors"`
	// CanonicalReceipt is the receipt produced by keeping the given history in
	// its canonical order (no reordering); useful for diagnostics.
	CanonicalReceipt []string        `json:"canonicalReceipt"`
	Counterexample   *Counterexample `json:"counterexample,omitempty"`
}

// coalesceKey identifies consecutive kept synthetic records that compress to
// one receipt token: same action label inside the same batch.
type coalesceKey struct {
	action string
	batch  string
}

// Verify answers the read-only verification question for one case.
func Verify(c Case) *Verdict {
	m, err := build(&c)
	if err != nil {
		return &Verdict{
			CaseID: c.ID,
			Legal:  false,
			Counterexample: &Counterexample{
				Reason:      ReasonHistoryIllegal,
				Detail:      err.Error(),
				AnchorEvent: -1,
			},
		}
	}
	canonical := project(c, m, canonicalOrder(m))

	// states are the public positions reachable after the segments processed
	// so far. A set (rather than one position) models every equivalent swap.
	states := map[int]bool{0: true}
	confirmed := 0
	var failure *Counterexample

	shortestPrefix := func(pos int) []string {
		if pos > len(c.Public) {
			pos = len(c.Public)
		}
		if pos < 0 {
			pos = 0
		}
		out := make([]string, pos)
		copy(out, c.Public[:pos])
		return out
	}

	for s := 0; s < len(m.segments) && failure == nil; s++ {
		ids := m.segments[s]

		if len(ids) == 1 && c.Events[ids[0]].IsAnchor(m.anchorName) {
			anchor := ids[0]
			next := map[int]bool{}
			for pos := range states {
				if pos < len(c.Public) && c.Public[pos] == m.anchorName {
					next[pos+1] = true
				}
			}
			if len(next) == 0 {
				furthest := maxPosition(states)
				failure = anchorFailure(c, anchor, m.anchorName, furthest, shortestPrefix)
				break
			}
			states = next
			confirmed++
			continue
		}

		next := map[int]bool{}
		earliestFail := -1
		var missingEvents []int
		for pos := range states {
			ends, failAt, missing := matchSegment(c, m, ids, pos)
			for _, e := range ends {
				next[e] = true
			}
			if len(ends) == 0 && (earliestFail < 0 || failAt < earliestFail) {
				earliestFail = failAt
				missingEvents = missing
			}
		}
		if len(next) == 0 {
			pos := earliestFail
			if pos < 0 {
				pos = maxPosition(states)
			}
			token := tokenOrEnd(c.Public, pos)
			// Anchor crossing, form one: an event belonging to a later segment
			// shows up before the current segment can be projected.
			if laterEvent, ok := m.laterSegmentHasAction(s, token); ok {
				anchorIdx := m.nextAnchorAfter(s)
				failure = &Counterexample{
					Reason: ReasonAnchorCrossed,
					Detail: fmt.Sprintf(
						"token %q (event %d) is projected before the anchor barrier of segment %d",
						token, laterEvent, s),
					Prefix:       shortestPrefix(pos + 1),
					AnchorEvent:  anchorIdx,
					AnchorAction: m.anchorName,
				}
				break
			}
			// Anchor crossing, form two: the next anchor token appears early.
			if token == m.anchorName {
				anchorIdx := m.nextAnchorAfter(s)
				failure = &Counterexample{
					Reason:       ReasonAnchorCrossed,
					Detail:       "an anchor token appears before all events of its protected side are projected",
					Prefix:       shortestPrefix(pos + 1),
					AnchorEvent:  anchorIdx,
					AnchorAction: m.anchorName,
				}
				break
			}
			deleted := ""
			if len(missingEvents) > 0 {
				deleted = c.Events[missingEvents[0]].Action
			}
			failure = &Counterexample{
				Reason: ReasonDeletedAction,
				Detail: fmt.Sprintf(
					"a mandatory action cannot be placed without violating the fixed order (first failing public token %q)",
					token),
				Prefix:      shortestPrefix(pos + 1),
				Action:      deleted,
				AnchorEvent: -1,
			}
			break
		}
		states = next
	}

	v := &Verdict{
		CaseID:           c.ID,
		ConfirmedAnchors: confirmed,
		CanonicalReceipt: canonical,
	}
	if failure == nil && !states[len(c.Public)] {
		furthest := maxPosition(states)
		failure = &Counterexample{
			Reason: ReasonExtraPublished,
			Detail: fmt.Sprintf(
				"the receipt keeps %d extra token(s) after the full legal projection; a prefix cannot prove completeness",
				len(c.Public)-furthest),
			Prefix:      shortestPrefix(furthest + 1),
			AnchorEvent: -1,
		}
	}
	if failure == nil {
		v.Legal = true
		return v
	}
	v.Legal = false
	v.Counterexample = failure
	return v
}

// anchorFailure distinguishes a deleted anchor from an anchor crossed by a swap.
func anchorFailure(c Case, anchor int, anchorName string, furthest int, prefix func(int) []string) *Counterexample {
	if !containsAtOrAfter(c.Public, furthest, anchorName) {
		return &Counterexample{
			Reason:       ReasonDeletedAction,
			Detail:       fmt.Sprintf("mandatory anchor action %q was deleted from the receipt", anchorName),
			Prefix:       prefix(furthest),
			Action:       anchorName,
			AnchorEvent:  anchor,
			AnchorAction: anchorName,
		}
	}
	return &Counterexample{
		Reason: ReasonAnchorCrossed,
		Detail: fmt.Sprintf(
			"a token is projected across anchor event %d (%q): an equivalent swap may not move an event from one protected side to the other",
			anchor, anchorName),
		Prefix:       prefix(furthest),
		AnchorEvent:  anchor,
		AnchorAction: anchorName,
	}
}

func maxPosition(set map[int]bool) int {
	best := -1
	for p := range set {
		if p > best {
			best = p
		}
	}
	return best
}

func containsAtOrAfter(tokens []string, from int, want string) bool {
	if from < 0 {
		from = 0
	}
	for i := from; i < len(tokens); i++ {
		if tokens[i] == want {
			return true
		}
	}
	return false
}

func tokenOrEnd(tokens []string, pos int) string {
	if pos < 0 || pos >= len(tokens) {
		return "<end>"
	}
	return tokens[pos]
}

// matchSegment returns every public position reachable after projecting the
// events of one anchor-bounded segment in some segment-local topological order,
// together with the earliest public position at which an attempt gets stuck.
func matchSegment(c Case, m *poset, ids []int, startPos int) (ends []int, failAt int, missing []int) {
	n := len(ids)
	localIndex := make(map[int]int, n)
	for i, e := range ids {
		localIndex[e] = i
	}
	localPred := make([]uint64, n) // bitmask of segment-local predecessors
	for i, e := range ids {
		for _, p := range m.pred[e] {
			if lp, ok := localIndex[p]; ok {
				localPred[i] |= 1 << uint(lp)
			}
		}
	}
	full := (uint64(1) << uint(n)) - 1

	var step func(consumed uint64, pos int, last *coalesceKey) []int
	var run func(consumed uint64, pos int, last *coalesceKey) []int
	if n <= 64 {
		type memoState struct {
			consumed uint64
			pos      int
			last     coalesceKey
			hasLast  bool
		}
		memo := map[memoState][]int{}
		run = func(consumed uint64, pos int, last *coalesceKey) []int {
			st := memoState{consumed: consumed, pos: pos}
			if last != nil {
				st.last = *last
				st.hasLast = true
			}
			if got, ok := memo[st]; ok {
				return got
			}
			got := step(consumed, pos, last)
			memo[st] = got
			return got
		}
	} else {
		run = func(consumed uint64, pos int, last *coalesceKey) []int {
			return step(consumed, pos, last)
		}
	}

	step = func(consumed uint64, pos int, last *coalesceKey) []int {
		if consumed == full {
			return []int{pos}
		}
		var out []int
		available := (^consumed) & full
		for bits := available; bits != 0; bits &= bits - 1 {
			bit := bits & -bits
			i := bitLen(bit) - 1
			if localPred[i]&^consumed != 0 {
				continue
			}
			e := c.Events[ids[i]]
			nextConsumed := consumed | bit

			// Branch 1: a droppable record is omitted; it emits nothing and
			// breaks any coalescing chain.
			if c.Policy.DroppableAction(e.Batch, e.Action) {
				out = append(out, run(nextConsumed, pos, nil)...)
			}

			// Branch 2: keep the record and project its action label.
			k := coalesceKey{e.Action, e.Batch}
			if e.Synthetic && last != nil && *last == k {
				// Consecutive kept synthetic duplicate inside one batch:
				// it adds no new receipt token and the key persists.
				out = append(out, run(nextConsumed, pos, last)...)
				continue
			}
			if pos >= len(c.Public) || c.Public[pos] != e.Action {
				continue
			}
			out = append(out, run(nextConsumed, pos+1, &k)...)
		}
		return out
	}

	raw := run(0, startPos, nil)
	endSet := map[int]bool{}
	for _, p := range raw {
		endSet[p] = true
	}
	for p := range endSet {
		ends = append(ends, p)
	}
	if len(ends) == 0 {
		failAt, missing = earliestFailure(c, ids, localPred, full, startPos)
	}
	return ends, failAt, missing
}

// earliestFailure finds the smallest public position at which every
// continuation is exhausted, using the same transition rules as matchSegment.
// It also reports the mandatory events that remain unconsumed on the stuck
// paths, ordered by their canonical event index, so the counterexample can name
// the deleted action class rather than the offending token.
func earliestFailure(c Case, ids []int, localPred []uint64, full uint64, startPos int) (int, []int) {
	best := len(c.Public) + 1
	missingSet := map[int]bool{}
	var walk func(consumed uint64, pos int, last *coalesceKey)
	walk = func(consumed uint64, pos int, last *coalesceKey) {
		if consumed == full {
			return
		}
		moved := false
		available := (^consumed) & full
		for bits := available; bits != 0; bits &= bits - 1 {
			bit := bits & -bits
			i := bitLen(bit) - 1
			if localPred[i]&^consumed != 0 {
				continue
			}
			e := c.Events[ids[i]]
			nextConsumed := consumed | bit

			if c.Policy.DroppableAction(e.Batch, e.Action) {
				moved = true
				walk(nextConsumed, pos, nil)
			}
			k := coalesceKey{e.Action, e.Batch}
			if e.Synthetic && last != nil && *last == k {
				moved = true
				walk(nextConsumed, pos, last)
				continue
			}
			if pos < len(c.Public) && c.Public[pos] == e.Action {
				moved = true
				walk(nextConsumed, pos+1, &k)
			}
		}
		if !moved {
			if pos < best {
				best = pos
			}
			for i, eIdx := range ids {
				if consumed&(1<<uint(i)) == 0 &&
					!c.Policy.DroppableAction(c.Events[eIdx].Batch, c.Events[eIdx].Action) {
					missingSet[eIdx] = true
				}
			}
		}
	}
	walk(0, startPos, nil)
	if best > len(c.Public) {
		best = startPos
	}
	var missing []int
	for eIdx := range missingSet {
		missing = append(missing, eIdx)
	}
	sort.Ints(missing)
	return best, missing
}

func bitLen(x uint64) int {
	n := 0
	for x != 0 {
		x >>= 1
		n++
	}
	return n
}

// canonicalOrder returns event indices in declared order.
func canonicalOrder(m *poset) []int {
	order := make([]int, len(m.c.Events))
	for i := range order {
		order[i] = i
	}
	return order
}

// project renders the receipt disclosed by an event order.
func project(c Case, m *poset, order []int) []string {
	var out []string
	var last *coalesceKey
	for _, idx := range order {
		e := c.Events[idx]
		if c.Policy.DroppableAction(e.Batch, e.Action) {
			last = nil
			continue
		}
		k := coalesceKey{e.Action, e.Batch}
		if e.Synthetic && last != nil && *last == k {
			continue
		}
		out = append(out, e.Action)
		last = &k
	}
	return out
}

// String renders a compact human-readable counterexample line.
func (ce *Counterexample) String() string {
	if ce == nil {
		return "ok"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s", ce.Reason, ce.Detail)
	if len(ce.Prefix) > 0 {
		fmt.Fprintf(&b, " | shortest failing prefix: %v", ce.Prefix)
	}
	return b.String()
}
