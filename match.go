package minipair

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"slices"

	mwm "github.com/std000/mvm-go"
)

// Cost is a lexicographic cost: Cost[0] is the most important tier, and
// each tier strictly dominates every tier after it. When totals are
// compared, no amount of improvement in a later tier makes up for a worse
// total in an earlier one. Values must be non-negative. Costs of different
// lengths compare as if padded with zeros at the end.
type Cost []int64

// Edge is a pairing Match may choose: nodes A and B, at a cost.
type Edge struct {
	A, B int
	Cost Cost
}

// ErrCostOverflow is returned when the costs are too large to combine into
// the single 128-bit weights the matcher works with. The room needed grows
// with the number of nodes, the number of tiers, and the values in them.
// PairRound also returns it for histories with too many distinct scores.
var ErrCostOverflow = errors.New("pairing costs too large to combine")

// Match is the general pairing engine underneath PairRound, for callers
// with their own pairing rules. It finds a matching on nodes 0..n-1, using
// only the given edges, that first pairs as many nodes as possible and then
// has the smallest total cost (summed tier by tier, compared
// lexicographically).
//
// A pair that must never be made gets no edge. Pairs are returned with the
// lower node first, sorted by that node. unmatched lists, in ascending
// order, the nodes left without a partner: none when the edges allow every
// node to be paired (n even), one when n is odd, more only when missing
// edges leave no other way.
//
// To give one player a bye (or a sit-out), add a phantom node that every
// player has an edge to, priced by how acceptable a bye is for them;
// whoever is paired with the phantom gets the bye.
func Match(n int, edges []Edge) (pairs [][2]int, unmatched []int, err error) {
	if n < 0 {
		return nil, nil, fmt.Errorf("negative node count %d", n)
	}
	seen := make(map[[2]int]bool, len(edges))
	for i, e := range edges {
		a, b := min(e.A, e.B), max(e.A, e.B)
		switch {
		case a < 0 || b >= n:
			return nil, nil, fmt.Errorf("edge %d: node out of range [0, %d)", i, n)
		case a == b:
			return nil, nil, fmt.Errorf("edge %d: node %d paired with itself", i, a)
		case seen[[2]int{a, b}]:
			return nil, nil, fmt.Errorf("edge %d: duplicate edge %d-%d", i, a, b)
		}
		seen[[2]int{a, b}] = true
		for _, v := range e.Cost {
			if v < 0 {
				return nil, nil, fmt.Errorf("edge %d: negative cost", i)
			}
		}
	}

	if len(edges) > 0 {
		totals, err := flatten(edges, n/2)
		if err != nil {
			return nil, nil, err
		}
		// The matcher maximizes weight, so invert costs. The +1 keeps
		// every weight positive; maxCardinality pairs as many nodes as the
		// (possibly incomplete) graph allows before weighing costs.
		maxCost := maxOf(totals)
		g := make([]mwm.GraphEdge, len(edges))
		for k, e := range edges {
			g[k] = mwm.GraphEdge{Node1: int64(e.A), Node2: int64(e.B), Weight: maxCost.Sub(totals[k]).Add(mwm.NewWeight(1))}
		}
		for _, r := range mwm.NewMaximumWeightedMatching().MaxWeightMatching(g, true) {
			pairs = append(pairs, [2]int{int(min(r.First, r.Second)), int(max(r.First, r.Second))})
		}
	}

	slices.SortFunc(pairs, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	paired := make([]bool, n)
	for _, p := range pairs {
		paired[p[0]], paired[p[1]] = true, true
	}
	for i, ok := range paired {
		if !ok {
			unmatched = append(unmatched, i)
		}
	}
	return pairs, unmatched, nil
}

// maxWeight keeps the matcher's internal dual arithmetic clear of overflow.
var maxWeight = mwm.Weight{Hi: math.MaxInt64 / 16}

// mul returns a*v for non-negative a and v, and whether it is below maxWeight.
func mul(a mwm.Weight, v int64) (mwm.Weight, bool) {
	h1, l := bits.Mul64(a.Lo, uint64(v))
	h2, l2 := bits.Mul64(uint64(a.Hi), uint64(v))
	hi, c := bits.Add64(h1, l2, 0)
	w := mwm.Weight{Hi: int64(hi), Lo: l}
	return w, h2 == 0 && c == 0 && hi <= math.MaxInt64 && w.Less(maxWeight)
}

// maxOf returns the largest of the non-negative weights ws.
func maxOf(ws []mwm.Weight) (m mwm.Weight) {
	for _, w := range ws {
		if m.Less(w) {
			m = w
		}
	}
	return m
}

// flatten collapses tiered costs into single integers that preserve
// lexicographic order for any matching of at most k edges. Each tier's unit
// is chosen larger than the worst possible sum of all lower tiers over k
// edges.
func flatten(edges []Edge, k int) ([]mwm.Weight, error) {
	k = max(k, 1)
	tiers := 0
	for _, e := range edges {
		tiers = max(tiers, len(e.Cost))
	}
	totals := make([]mwm.Weight, len(edges))
	for t := tiers - 1; t >= 0; t-- {
		unit, ok := mul(maxOf(totals), int64(k))
		if !ok {
			return nil, ErrCostOverflow
		}
		unit = unit.Add(mwm.NewWeight(1))
		for i, e := range edges {
			if t >= len(e.Cost) || e.Cost[t] == 0 {
				continue
			}
			x, ok := mul(unit, e.Cost[t])
			if !ok {
				return nil, ErrCostOverflow
			}
			totals[i] = totals[i].Add(x)
			if !totals[i].Less(maxWeight) {
				return nil, ErrCostOverflow
			}
		}
	}
	return totals, nil
}
