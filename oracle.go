package fixture

import (
	"fmt"
	"sort"
	"strings"
)

// OracleReport summarizes the independent exhaustive enumeration on a small
// model. Two structurally different enumerators must agree, and every string
// over the action alphabet up to the history length must be classified the
// same way by Verify and by set membership.
type OracleReport struct {
	CaseID string
	// TopoOrders is the number of anchor-bounded topological orders.
	TopoOrders int
	// SwapOrders is the number of distinct orders reached from the canonical
	// order by adjacent legal equivalent swaps.
	SwapOrders int
	// LegalReceipts is the number of distinct legal receipt strings.
	LegalReceipts int
	// TestedStrings is the number of published strings differentially tested.
	TestedStrings int
	Agreement     bool
	Mismatches    []string
}

// permKey renders an event order as a stable string key.
func permKey(perm []int) string {
	parts := make([]string, len(perm))
	for i, e := range perm {
		parts[i] = fmt.Sprintf("%d", e)
	}
	return strings.Join(parts, ",")
}

func receiptKey(tokens []string) string { return strings.Join(tokens, "|") }

// enumerateTopoOrders lists every anchor-bounded topological order by
// enumerating segment-local topological orders independently and concatenating
// them with the singleton anchor segments in fixed places.
func (m *poset) enumerateTopoOrders() [][]int {
	// Per segment, Kahn-style DFS over remaining events.
	segmentOrders := make([][][]int, len(m.segments))
	for s, ids := range m.segments {
		index := make(map[int]int, len(ids))
		for i, e := range ids {
			index[e] = i
		}
		predMask := make([]uint64, len(ids))
		for i, e := range ids {
			for _, p := range m.pred[e] {
				if lp, ok := index[p]; ok {
					predMask[i] |= 1 << uint(lp)
				}
			}
		}
		var orders [][]int
		full := (uint64(1) << uint(len(ids))) - 1
		var dfs func(consumed uint64, cur []int)
		dfs = func(consumed uint64, cur []int) {
			if consumed == full {
				cp := make([]int, len(cur))
				copy(cp, cur)
				orders = append(orders, cp)
				return
			}
			avail := (^consumed) & full
			for bits := avail; bits != 0; bits &= bits - 1 {
				bit := bits & -bits
				i := bitLen(bit) - 1
				if predMask[i]&^consumed != 0 {
					continue
				}
				dfs(consumed|bit, append(cur, ids[i]))
			}
		}
		dfs(0, nil)
		segmentOrders[s] = orders
	}

	var combine func(seg int, prefix []int) [][]int
	combine = func(seg int, prefix []int) [][]int {
		if seg == len(m.segments) {
			cp := make([]int, len(prefix))
			copy(cp, prefix)
			return [][]int{cp}
		}
		var out [][]int
		for _, order := range segmentOrders[seg] {
			out = append(out, combine(seg+1, append(append([]int{}, prefix...), order...))...)
		}
		return out
	}
	return combine(0, nil)
}

// enumerateSwapOrders reaches linear extensions the way the drill statement
// does: start at the canonical order and repeatedly apply adjacent swaps of
// two non-anchor events inside one segment that no fixed ordering forbids.
func (m *poset) enumerateSwapOrders() [][]int {
	n := len(m.c.Events)
	reach := m.reachable()

	start := make([]int, n)
	for i := range start {
		start[i] = i
	}
	seen := map[string]bool{permKey(start): true}
	queue := [][]int{start}
	var all [][]int
	all = append(all, append([]int{}, start...))

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for k := 0; k+1 < n; k++ {
			a, b := cur[k], cur[k+1]
			if m.segmentOf[a] != m.segmentOf[b] {
				continue // would cross an anchor barrier
			}
			if m.c.Events[a].IsAnchor(m.anchorName) || m.c.Events[b].IsAnchor(m.anchorName) {
				continue
			}
			// Forbidden when the fixed order requires a before b, since the
			// swap would put b first.
			if reach[b][a] {
				continue
			}
			swapped := append([]int{}, cur...)
			swapped[k], swapped[k+1] = swapped[k+1], swapped[k]
			key := permKey(swapped)
			if seen[key] {
				continue
			}
			seen[key] = true
			all = append(all, swapped)
			queue = append(queue, swapped)
		}
	}
	return all
}

// projectWith renders the receipt of an order where droppable event indices in
// the drop set are omitted; synthetic coalescing is applied.
func (m *poset) projectWith(order []int, drop map[int]bool) []string {
	c := m.c
	var out []string
	var last *coalesceKey
	for _, idx := range order {
		e := c.Events[idx]
		if drop[idx] {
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

// legalReceiptSet builds the full set of legal receipts via explicit drop
// subsets and projection over every given linear extension.
func (m *poset) legalReceiptSet(orders [][]int) map[string][]string {
	c := m.c
	var droppableIdx []int
	for i, e := range c.Events {
		if c.Policy.DroppableAction(e.Batch, e.Action) {
			droppableIdx = append(droppableIdx, i)
		}
	}
	set := map[string][]string{}
	for _, order := range orders {
		for mask := 0; mask < (1 << uint(len(droppableIdx))); mask++ {
			drop := map[int]bool{}
			for j, idx := range droppableIdx {
				if mask&(1<<uint(j)) != 0 {
					drop[idx] = true
				}
			}
			tokens := m.projectWith(order, drop)
			set[receiptKey(tokens)] = tokens
		}
	}
	return set
}

// allStrings enumerates every token string of length 0..n over the distinct
// action alphabet. Bounded by the caller to small models.
func allStrings(alphabet []string, n int) [][]string {
	var out [][]string
	out = append(out, []string{})
	var grow func(prefix []string, depth int)
	grow = func(prefix []string, depth int) {
		if depth == n {
			return
		}
		for _, a := range alphabet {
			next := append(append([]string{}, prefix...), a)
			cp := make([]string, len(next))
			copy(cp, next)
			out = append(out, cp)
			grow(cp, depth+1)
		}
	}
	grow(nil, 0)
	return out
}

// ExhaustiveOracle runs the independent small-model enumeration and
// differentially tests Verify. It refuses large models so it stays exhaustive.
func ExhaustiveOracle(c Case, maxEvents, maxStrings int) (*OracleReport, error) {
	m, err := build(&c)
	if err != nil {
		return nil, fmt.Errorf("history is illegal: %w", err)
	}
	if n := len(c.Events); n > maxEvents {
		return nil, fmt.Errorf("model too large for exhaustive enumeration: %d events > %d", n, maxEvents)
	}

	topo := m.enumerateTopoOrders()
	swaps := m.enumerateSwapOrders()

	topoSet := map[string]bool{}
	for _, o := range topo {
		topoSet[permKey(o)] = true
	}
	swapSet := map[string]bool{}
	for _, o := range swaps {
		swapSet[permKey(o)] = true
	}
	rep := &OracleReport{CaseID: c.ID, Agreement: true}
	if len(topoSet) != len(swapSet) {
		rep.Agreement = false
		rep.Mismatches = append(rep.Mismatches,
			fmt.Sprintf("topological enumeration gives %d orders but adjacent-swap BFS gives %d",
				len(topoSet), len(swapSet)))
	}
	for key := range topoSet {
		if !swapSet[key] {
			rep.Agreement = false
			rep.Mismatches = append(rep.Mismatches, "swap BFS never reaches topological order "+key)
		}
	}

	legal := m.legalReceiptSet(topo)
	rep.TopoOrders = len(topoSet)
	rep.SwapOrders = len(swapSet)
	rep.LegalReceipts = len(legal)

	alphabetSet := map[string]bool{}
	for _, e := range c.Events {
		alphabetSet[e.Action] = true
	}
	var alphabet []string
	for a := range alphabetSet {
		alphabet = append(alphabet, a)
	}
	sort.Strings(alphabet)
	candidates := allStrings(alphabet, len(c.Events))
	if len(candidates) > maxStrings {
		return nil, fmt.Errorf("string space too large: %d > %d", len(candidates), maxStrings)
	}
	for _, tokens := range candidates {
		rep.TestedStrings++
		probe := c
		probe.Public = tokens
		v := Verify(probe)
		_, want := legal[receiptKey(tokens)]
		if v.Legal != want {
			rep.Agreement = false
			rep.Mismatches = append(rep.Mismatches,
				fmt.Sprintf("Verify(%v)=%v but oracle membership=%v", tokens, v.Legal, want))
		}
	}
	return rep, nil
}
