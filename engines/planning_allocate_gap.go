package engines

// Item 323.30 (ask 379): the measurement the optimal allocator waits on.
//
// allocate is greedy: it serves needs in priority order, and each takes its
// best donor first. So an early need can take the only donor a later need
// could have used, and the later piece gets bought instead. allocBestFill
// works out the most pieces any assignment could move from stock under the
// same rules (allocFit, allocDonorsBySKU). For each item it is a maximum flow
// from donors to needs. Each run records the pieces the greedy pass left
// short of that best as counts.allocator_gap, shown in the run's Details.
//
// If the gap stays at nothing on real runs, the optimiser is not needed.
// Only a steady gap is a case for building it. The gap counts pieces only;
// an optimiser could also choose cheaper lanes, which this does not measure.

import "math"

// allocBestFill is the most pieces the donors could move to the needs. It
// reads the donors' Spare and never changes it, so it runs before allocate.
func allocBestFill(needs []allocNeed, donors []allocDonor, lane allocLane) float64 {
	bySKU := allocDonorsBySKU(needs, donors)
	needsBySKU := map[string][]allocNeed{}
	for _, n := range needs {
		if math.Floor(n.Qty+1e-9) >= 1 && len(bySKU[n.SKU]) > 0 {
			needsBySKU[n.SKU] = append(needsBySKU[n.SKU], n)
		}
	}
	total := 0.0
	for sku, ns := range needsBySKU {
		ds := bySKU[sku]
		// Nodes: 0 the source, then the donors, then the needs, last the sink.
		src, sink := 0, len(ds)+len(ns)+1
		g := newFlowGraph(sink + 1)
		for i, d := range ds {
			g.add(src, 1+i, math.Floor(d.Spare))
		}
		for j, n := range ns {
			at := 1 + len(ds) + j
			g.add(at, sink, math.Floor(n.Qty+1e-9))
			for i, d := range ds {
				if _, _, _, _, _, ok := allocFit(n, d, lane); ok {
					g.add(1+i, at, math.Inf(1))
				}
			}
		}
		total += g.maxFlow(src, sink)
	}
	return total
}

// allocGap is the pieces the greedy moves fall short of the best fill.
func allocGap(best float64, moves []allocMove) float64 {
	moved := 0.0
	for _, m := range moves {
		moved += m.Qty
	}
	return math.Max(0, best-moved)
}

// flowGraph is a small residual graph for Edmonds-Karp. Edges are added in
// pairs, so e^1 is the reverse of edge e.
type flowGraph struct {
	head, next, to []int
	cap            []float64
}

func newFlowGraph(n int) *flowGraph {
	g := &flowGraph{head: make([]int, n)}
	for i := range g.head {
		g.head[i] = -1
	}
	return g
}

func (g *flowGraph) add(u, v int, c float64) {
	g.to = append(g.to, v, u)
	g.cap = append(g.cap, c, 0)
	g.next = append(g.next, g.head[u], g.head[v])
	g.head[u], g.head[v] = len(g.to)-2, len(g.to)-1
}

// maxFlow pushes along shortest augmenting paths until none is left. The
// capacities are whole pieces, so every push is exact.
func (g *flowGraph) maxFlow(s, t int) float64 {
	total := 0.0
	via := make([]int, len(g.head)) // the edge each node was reached by
	for {
		for i := range via {
			via[i] = -1
		}
		via[s] = -2
		queue := []int{s}
		for len(queue) > 0 && via[t] == -1 {
			u := queue[0]
			queue = queue[1:]
			for e := g.head[u]; e != -1; e = g.next[e] {
				if v := g.to[e]; via[v] == -1 && g.cap[e] > 1e-9 {
					via[v] = e
					queue = append(queue, v)
				}
			}
		}
		if via[t] == -1 {
			return total
		}
		push := math.Inf(1)
		for v := t; v != s; v = g.to[via[v]^1] {
			push = math.Min(push, g.cap[via[v]])
		}
		for v := t; v != s; v = g.to[via[v]^1] {
			g.cap[via[v]] -= push
			g.cap[via[v]^1] += push
		}
		total += push
	}
}
