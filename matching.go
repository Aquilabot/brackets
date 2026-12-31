package brackets

// matcher finds rematch-free pairings with Edmonds' blossom algorithm. The
// participants are positions in the ranking order and two of them can be
// paired unless they already met. It takes polynomial time whatever the
// history, unlike the backtracking search it backs up.
type matcher struct {
	order []int32 // position -> table row
	pos   []int32 // table row -> position, or -1
	h     *history

	mate   []int32 // partner, or -1
	paired []bool  // already in the result; out of the graph

	// Scratch of one search.
	parent []int32 // previous vertex on the alternating path, or -1
	base   []int32 // base of the blossom a vertex belongs to
	outer  []bool  // reached at even distance from the root, so queued
	queue  []int32

	inBlossom []bool
	onPath    []bool
	met       []int32 // met[u] == v+1: u already met v, see stampMet
}

func (m *matcher) reset(order []int32, h *history) {
	n := len(order)
	m.order, m.h = order, h
	m.pos = resize(m.pos, len(h.start)-1)
	for i := range m.pos {
		m.pos[i] = -1 // the participant with the bye is not in order
	}
	for i, row := range order {
		m.pos[row] = int32(i)
	}
	m.mate, m.parent, m.base = resize(m.mate, n), resize(m.parent, n), resize(m.base, n)
	m.paired, m.outer = resize(m.paired, n), resize(m.outer, n)
	m.inBlossom, m.onPath = resize(m.inBlossom, n), resize(m.onPath, n)
	m.met = resize(m.met, n)
	for i := range m.mate {
		m.mate[i] = -1
	}
	clear(m.paired)
	clear(m.met)
}

// stampMet marks the opponents v already met in m.met.
func (m *matcher) stampMet(v int32) {
	row := m.order[v]
	for _, o := range m.h.adj[m.h.start[row]:m.h.start[row+1]] {
		if u := m.pos[o]; u >= 0 {
			m.met[u] = v + 1
		}
	}
}

// pair appends to pairs the rematch-free pairing that comes first in ranking
// order: the first participant gets the highest-ranked opponent that still
// lets everyone else avoid a rematch, and so on. That is the pairing an
// unbounded backtracking search would return. It reports false when every
// pairing has a rematch.
func (m *matcher) pair(pairs [][2]int32) ([][2]int32, bool) {
	n := int32(len(m.order))
	// Any rematch-free pairing will do to begin with. Starting from the
	// greedy one leaves few participants to place.
	for a := range n {
		if m.mate[a] >= 0 {
			continue
		}
		m.stampMet(a)
		for q := a + 1; q < n; q++ {
			if m.mate[q] < 0 && m.met[q] != a+1 {
				m.mate[a], m.mate[q] = q, a
				break
			}
		}
	}
	for a := range n {
		if m.mate[a] < 0 && !m.augment(a) {
			return pairs, false
		}
	}
	// Then move each participant to its best possible opponent.
	for a := range n {
		if m.paired[a] {
			continue
		}
		q := m.improve(a)
		m.paired[a], m.paired[q] = true, true
		pairs = append(pairs, [2]int32{m.order[a], m.order[q]})
	}
	return pairs, true
}

// improve gives a the highest-ranked partner that still lets everyone else
// be placed without a rematch, and returns it. Everyone must have a partner.
//
// Without a, its partner x is left alone. The opponents a could take are the
// ones that can be freed by moving partners along an alternating path from
// x, that is, the outer vertices of one search from x.
func (m *matcher) improve(a int32) int32 {
	x := m.mate[a]
	best := m.nextOpponent(a, a)
	if best == x {
		return x
	}
	m.paired[a] = true
	m.mate[x] = -1
	m.search(x, best)
	q := best
	for !m.outer[q] { // ends at x at the latest
		q = m.nextOpponent(a, q)
	}
	if q != x {
		m.flip(m.mate[q])
	}
	m.mate[a], m.mate[q] = q, a
	return q
}

// nextOpponent returns the first unpaired participant after q that a has not
// met.
func (m *matcher) nextOpponent(a, q int32) int32 {
	for q++; m.paired[q] || m.h.met(m.order[a], m.order[q]); q++ {
	}
	return q
}

// augment gives root, which has no partner, one by moving partners along an
// alternating path to another participant without one. If there is no such
// path it reports false and changes nothing.
func (m *matcher) augment(root int32) bool {
	end := m.search(root, -1)
	if end < 0 {
		return false
	}
	m.flip(end)
	return true
}

// search grows alternating paths from root, which has no partner. It stops
// at the first other participant without one and returns it, or returns -1
// once it has reached all it can or want is an outer vertex.
func (m *matcher) search(root, want int32) int32 {
	for i := range m.base {
		m.base[i], m.parent[i] = int32(i), -1
	}
	clear(m.outer)
	m.outer[root] = true
	m.queue = append(m.queue[:0], root)
	for head := 0; head < len(m.queue); head++ {
		v := m.queue[head]
		m.stampMet(v)
		for u := range int32(len(m.order)) {
			if want >= 0 && m.outer[want] {
				return -1
			}
			if m.paired[u] || m.met[u] == v+1 || m.base[u] == m.base[v] || m.mate[v] == u {
				continue
			}
			switch {
			case m.outer[u]:
				m.contract(v, u)
			case m.parent[u] >= 0:
				// Already reached at odd distance.
			case m.mate[u] < 0:
				m.parent[u] = v
				return u
			default:
				m.parent[u] = v
				w := m.mate[u]
				m.outer[w] = true
				m.queue = append(m.queue, w)
			}
		}
	}
	return -1
}

// flip swaps matched and unmatched edges on the path that ends at u.
func (m *matcher) flip(u int32) {
	for u >= 0 {
		v := m.parent[u]
		next := m.mate[v]
		m.mate[u], m.mate[v] = v, u
		u = next
	}
}

// contract merges the odd cycle closed by the edge between v and u, both at
// even distance from the root, into one blossom.
func (m *matcher) contract(v, u int32) {
	base := m.commonBase(v, u)
	clear(m.inBlossom)
	m.markPath(v, base, u)
	m.markPath(u, base, v)
	for i := range m.base {
		if !m.inBlossom[m.base[i]] {
			continue
		}
		m.base[i] = base
		if !m.outer[i] {
			m.outer[i] = true
			m.queue = append(m.queue, int32(i))
		}
	}
}

// commonBase returns the closest blossom base on both paths to the root.
func (m *matcher) commonBase(a, b int32) int32 {
	clear(m.onPath)
	for {
		a = m.base[a]
		m.onPath[a] = true
		if m.mate[a] < 0 {
			break // the root
		}
		a = m.parent[m.mate[a]]
	}
	for {
		b = m.base[b]
		if m.onPath[b] {
			return b
		}
		b = m.parent[m.mate[b]]
	}
}

// markPath marks the blossoms from v up to base and points the path at
// child, so that flip can walk the cycle in either direction.
func (m *matcher) markPath(v, base, child int32) {
	for m.base[v] != base {
		w := m.mate[v]
		m.inBlossom[m.base[v]], m.inBlossom[m.base[w]] = true, true
		m.parent[v] = child
		child = w
		v = m.parent[w]
	}
}
