package fixture

import (
	"fmt"
	"sort"
)

// poset is the validated internal form of a case.
//
// Anchors split the canonical event order into segments. An anchor may never
// be crossed by an equivalent swap, so every event in segment i must be
// projected before every event in segment i+1: reordering is only possible
// inside one segment, where fixed predecessor pairs act as the poset edges.
type poset struct {
	c          *Case
	anchorName string
	// segmentOf[eventIndex] is the segment the event belongs to.
	segmentOf []int
	// segments lists event indices per segment. Anchors are singleton segments.
	segments [][]int
	// pred[e] holds the segment-local predecessors of event e.
	pred [][]int
	// anchors lists anchor event indices in canonical order.
	anchors []int
}

// build validates the declared history and compiles the anchor-bounded poset.
func build(c *Case) (*poset, error) {
	if len(c.Events) == 0 {
		return nil, fmt.Errorf("case %q: empty history", c.ID)
	}
	anchorName := c.Policy.AnchorName()

	m := &poset{c: c, anchorName: anchorName}
	m.segmentOf = make([]int, len(c.Events))
	m.pred = make([][]int, len(c.Events))

	// Segment assignment: anchors open their own singleton segment.
	seg := 0
	for i, e := range c.Events {
		if e.IsAnchor(anchorName) {
			// Flush the current non-anchor segment, then the anchor segment.
			if len(m.segments) == seg {
				m.segments = append(m.segments, nil)
			}
			seg = len(m.segments)
			m.segmentOf[i] = seg
			m.segments = append(m.segments, []int{i})
			m.anchors = append(m.anchors, i)
			seg++
			m.segments = append(m.segments, nil)
			continue
		}
		if len(m.segments) == seg {
			m.segments = append(m.segments, nil)
		}
		m.segmentOf[i] = seg
		m.segments[seg] = append(m.segments[seg], i)
	}
	// Drop trailing/empty placeholders while preserving segment numbering.
	compact := make([][]int, 0, len(m.segments))
	renumber := make([]int, len(m.segments))
	for s, ids := range m.segments {
		if len(ids) == 0 {
			renumber[s] = -1
			continue
		}
		renumber[s] = len(compact)
		compact = append(compact, ids)
	}
	for i := range c.Events {
		if renumber[m.segmentOf[i]] < 0 {
			return nil, fmt.Errorf("case %q: internal segment error", c.ID)
		}
		m.segmentOf[i] = renumber[m.segmentOf[i]]
	}
	m.segments = compact

	// Fixed ordering constraints.
	for _, pair := range c.Fixed {
		before, after := pair[0], pair[1]
		if before == after {
			return nil, fmt.Errorf("case %q: fixed pair %v is a self loop", c.ID, pair)
		}
		sb, sa := m.segmentOf[before], m.segmentOf[after]
		if sb == sa {
			if c.Events[before].IsAnchor(anchorName) {
				// Singleton anchor segment: same segment means same event,
				// already rejected as a self loop.
				continue
			}
			m.pred[after] = append(m.pred[after], before)
			continue
		}
		// A cross-segment edge is consistent with the anchor barriers only
		// when it points forward. A backward edge demands crossing an anchor.
		if sb > sa {
			return nil, fmt.Errorf(
				"case %q: fixed ordering %s(%d) < %s(%d) crosses an anchor barrier",
				c.ID, c.Events[before].Action, before, c.Events[after].Action, after)
		}
	}

	// Validate each segment-local poset and canonicalize predecessor lists.
	for _, ids := range m.segments {
		if err := checkAcyclic(ids, m.pred); err != nil {
			return nil, fmt.Errorf("case %q: %w", c.ID, err)
		}
	}
	for e := range m.pred {
		sort.Ints(m.pred[e])
	}

	if err := m.checkPlan(); err != nil {
		return nil, err
	}
	return m, nil
}

func checkAcyclic(ids []int, pred [][]int) error {
	index := make(map[int]int, len(ids))
	for i, e := range ids {
		index[e] = i
	}
	state := make([]uint8, len(ids)) // 0 unseen, 1 stack, 2 done
	var visit func(local int) error
	visit = func(local int) error {
		if state[local] == 1 {
			return fmt.Errorf("fixed ordering contains a cycle at event %d", ids[local])
		}
		if state[local] == 2 {
			return nil
		}
		state[local] = 1
		for _, p := range pred[ids[local]] {
			lp, ok := index[p]
			if !ok {
				continue // cross-segment edges are checked elsewhere
			}
			if err := visit(lp); err != nil {
				return err
			}
		}
		state[local] = 2
		return nil
	}
	for i := range ids {
		if err := visit(i); err != nil {
			return err
		}
	}
	return nil
}

// checkPlan enforces the planned batch sizes, including planned empty batches.
func (m *poset) checkPlan() error {
	if len(m.c.Policy.BatchPlan) == 0 {
		return nil
	}
	got := make(map[string]int)
	for _, e := range m.c.Events {
		got[e.Batch]++
	}
	batches := make([]string, 0, len(m.c.Policy.BatchPlan))
	for b := range m.c.Policy.BatchPlan {
		batches = append(batches, b)
	}
	sort.Strings(batches)
	for _, b := range batches {
		want := m.c.Policy.BatchPlan[b]
		if want == 0 && got[b] > 0 {
			return fmt.Errorf("case %q: batch %q was planned empty but contains %d event(s)",
				m.c.ID, b, got[b])
		}
		if want != got[b] {
			return fmt.Errorf("case %q: batch %q planned %d event(s), history has %d",
				m.c.ID, b, want, got[b])
		}
	}
	return nil
}

// laterSegmentHasAction reports whether a mandatory event with the given
// action label lives in a segment strictly after seg. Such a token appearing
// at the current position proves an equivalent swap crossed an anchor.
func (m *poset) laterSegmentHasAction(seg int, action string) (int, bool) {
	for t := seg + 1; t < len(m.segments); t++ {
		for _, eIdx := range m.segments[t] {
			e := m.c.Events[eIdx]
			if e.Action == action && !m.c.Policy.DroppableAction(e.Batch, e.Action) {
				return eIdx, true
			}
		}
	}
	return -1, false
}

// nextAnchorAfter returns the event index of the first anchor segment after seg.
func (m *poset) nextAnchorAfter(seg int) int {
	for t := seg + 1; t < len(m.segments); t++ {
		if len(m.segments[t]) == 1 && m.c.Events[m.segments[t][0]].IsAnchor(m.anchorName) {
			return m.segments[t][0]
		}
	}
	return -1
}

// reachable returns the transitive closure of segment-local predecessors.
// Only needed by the exhaustive oracle, which works on small models.
func (m *poset) reachable() []map[int]bool {
	n := len(m.c.Events)
	reach := make([]map[int]bool, n)
	for i := range reach {
		reach[i] = map[int]bool{}
	}
	for s, ids := range m.segments {
		_ = s
		index := make(map[int]int, len(ids))
		for i, e := range ids {
			index[e] = i
		}
		// ids are emitted in canonical order; every predecessor has a lower
		// local index, so a forward sweep closes the relation.
		for _, e := range ids {
			for _, p := range m.pred[e] {
				if _, ok := index[p]; !ok {
					continue
				}
				reach[e][p] = true
				for q := range reach[p] {
					reach[e][q] = true
				}
			}
		}
	}
	return reach
}
