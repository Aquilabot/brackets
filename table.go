package brackets

import (
	"hash/maphash"
	"math/bits"
	"slices"
	"sync"
)

// table accumulates per-participant records by row index. Rows start as the
// stage's participants in seed order, so a row index is also the row's
// Standing.Order.
//
// Tables hold only scratch memory and are recycled through tablePool:
// everything handed to callers is copied out first. A recycled table often
// serves the same stage again (one Advance per reported match), so it keeps
// what it learned about IDs: the index, reused when the participants are
// the same, and the guesses. Both are checked against the actual IDs before
// use, so what a table did before never changes a result.
type table struct {
	ids  []string // row -> participant ID
	recs []record

	// index is an open-addressing hash set of rows keyed by ID, built on
	// first use. An entry is the upper half of the ID's hash and row+1 in
	// the lower half; 0 is empty.
	index    []uint64
	indexed  bool
	distinct bool // no ID is repeated; set with the index

	// guesses[i] is the row of the i-th ref resolved the last time.
	guesses []int32
	refs    int // refs resolved so far

	perm []int32  // rows in ranking order, see rank
	keys []uint64 // packed sort keys

	// Pairs that already met: as row pairs, or as ref pairs while a side
	// has no row yet.
	met     []int32
	metRefs []string

	// Scratch of the Swiss pairing.
	hist    history
	fill    []int32
	hadBye  []bool
	order   []int32
	pairer  pairer
	matcher matcher
}

// record is the accumulated part of a Standing.
type record struct {
	played, wins, losses, draws, byes int
	pointsFor, pointsAgainst          int
}

func (r *record) diff() int { return r.pointsFor - r.pointsAgainst }

var (
	tablePool = sync.Pool{New: func() any { return new(table) }}
	// The seed only affects probe order inside index, never results.
	hashSeed = maphash.MakeSeed()
)

func newTable(participants []string, byes []Bye) *table {
	t := tablePool.Get().(*table)
	n := len(participants)
	if !slices.Equal(t.ids, participants) {
		clear(t.ids)
		t.ids = append(t.ids[:0], participants...)
		t.indexed = false
	}
	t.refs = 0
	t.recs = resize(t.recs, n)
	clear(t.recs)
	for _, b := range byes {
		if i := t.find(b.Participant); i >= 0 {
			t.recs[i].wins++
			t.recs[i].byes++
		}
	}
	return t
}

// release recycles the table. It must not be used afterwards.
func (t *table) release() {
	t.perm = t.perm[:0]
	t.met = t.met[:0]
	clear(t.metRefs)
	t.metRefs = t.metRefs[:0]
	tablePool.Put(t)
}

// resize returns s with length n, reusing its memory when it fits. The
// contents are unspecified.
func resize[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

// buildIndex indexes every row, with room for the given number of rows. The
// first row of a repeated ID wins.
func (t *table) buildIndex(rows int) {
	size := NextPowerOfTwo(max(2*rows, 8))
	t.index = resize(t.index, size)
	clear(t.index)
	t.indexed, t.distinct = true, true
	for i, id := range t.ids {
		at, row := t.probe(id)
		if row >= 0 {
			t.distinct = false
			continue
		}
		t.index[at.pos] = at.hash | uint64(i+1)
	}
}

// vacancy is where a missing ID would be inserted in the index.
type vacancy struct {
	pos  int
	hash uint64
}

func (t *table) probe(id string) (vacancy, int32) {
	const upper = uint64(0xffffffff) << 32
	h := maphash.String(hashSeed, id)
	mask := len(t.index) - 1
	pos := int(uint32(h)) & mask
	h &= upper
	for {
		e := t.index[pos]
		if e == 0 {
			return vacancy{pos, h}, -1
		}
		if e&upper == h {
			if row := int32(uint32(e) - 1); t.ids[row] == id {
				return vacancy{}, row
			}
		}
		pos = (pos + 1) & mask
	}
}

// find returns the row of id, or -1. Tables that never look anything up
// (fresh plans) skip building the index.
func (t *table) find(id string) int32 {
	if !t.indexed {
		t.buildIndex(len(t.ids))
	}
	_, row := t.probe(id)
	return row
}

// resolve is find for the refs of a match, trying the guess first. With add
// set, unknown participant IDs get a new row. Placeholders and empty refs
// never do (-1).
func (t *table) resolve(ref string, add bool) int32 {
	if !t.indexed {
		t.buildIndex(len(t.ids))
	}
	i := t.refs
	t.refs++
	if i >= len(t.guesses) {
		t.guesses = append(t.guesses, -1)
	} else if g := t.guesses[i]; uint(g) < uint(len(t.ids)) && t.ids[g] == ref && t.distinct {
		// With repeated IDs only the index knows which row counts.
		return g
	}
	at, row := t.probe(ref)
	if row < 0 && add && ref != "" && !IsPlaceholder(ref) {
		row = t.addRow(ref, at)
	}
	t.guesses[i] = row
	return row
}

func (t *table) addRow(id string, at vacancy) int32 {
	row := int32(len(t.ids))
	t.ids = append(t.ids, id)
	t.recs = append(t.recs, record{})
	if 2*len(t.ids) > len(t.index) {
		t.buildIndex(2 * len(t.ids))
	} else {
		t.index[at.pos] = at.hash | uint64(row+1)
	}
	return row
}

// ref is Slot.Ref without copying the slot.
func (s *Slot) ref() string {
	if s.ID != "" {
		return s.ID
	}
	return s.Placeholder
}

// addMatches is addMatch for a whole stage. Finished two-player matches whose
// players sit where the guesses say, the bulk of any stage that is advanced
// match by match, are recorded inline.
func (t *table) addMatches(ms []Match, finishedOnly bool) {
	if !t.indexed {
		t.buildIndex(len(t.ids))
	}
	for i := range ms {
		m := &ms[i]
		if m.Status != Finished {
			if !finishedOnly {
				t.addMatch(m)
			}
			continue
		}
		if len(m.Slots) != 2 || !t.distinct || t.refs+2 > len(t.guesses) {
			t.addMatch(m)
			continue
		}
		a, b := &m.Slots[0], &m.Slots[1]
		g := t.guesses[t.refs : t.refs+2]
		ra, rb := g[0], g[1]
		if uint(ra) >= uint(len(t.ids)) || uint(rb) >= uint(len(t.ids)) ||
			a.ID == "" || b.ID == "" || t.ids[ra] != a.ID || t.ids[rb] != b.ID {
			t.addMatch(m)
			continue
		}
		t.refs += 2
		draw := m.Winner == ""
		wonA := !draw && a.ID == m.Winner
		wonB := !draw && (ra == rb || !wonA) && b.ID == m.Winner
		t.recs[ra].headToHead(a.Score, b.Score, draw, wonA)
		t.recs[rb].headToHead(b.Score, a.Score, draw, wonB)
		if !finishedOnly {
			t.met = append(t.met, ra, rb)
		}
	}
}

// addMatch records a match: the pair that met, whatever the match status,
// and the result if it is finished.
func (t *table) addMatch(m *Match) {
	occupied := 0
	var first, second *Slot
	for si := range m.Slots {
		s := &m.Slots[si]
		if s.ref() == "" {
			continue
		}
		switch occupied {
		case 0:
			first = s
		case 1:
			second = s
		}
		occupied++
	}
	switch {
	case occupied == 2:
		t.addPair(m, first, second)
	case m.Status == Finished:
		t.addLobby(m)
	}
}

func (t *table) addPair(m *Match, a, b *Slot) {
	refA, refB := a.ref(), b.ref()
	var ra, rb int32
	if m.Status == Finished {
		// Both rows must exist before taking pointers into recs.
		ra, rb = t.resolve(refA, true), t.resolve(refB, true)
		if ra >= 0 {
			t.recs[ra].headToHead(a.Score, b.Score, m.Winner == "", refA == m.Winner)
		}
		if rb >= 0 {
			t.recs[rb].headToHead(b.Score, a.Score, m.Winner == "", refB == m.Winner)
		}
	} else {
		ra, rb = t.resolve(refA, false), t.resolve(refB, false)
	}
	if ra >= 0 && rb >= 0 {
		t.met = append(t.met, ra, rb)
	} else {
		t.metRefs = append(t.metRefs, refA, refB)
	}
}

func (r *record) headToHead(own, opp int, draw, won bool) {
	r.played++
	r.pointsFor += own
	r.pointsAgainst += opp
	switch {
	case draw:
		r.draws++
	case won:
		r.wins++
	default:
		r.losses++
	}
}

func (t *table) addLobby(m *Match) {
	for si := range m.Slots {
		s := &m.Slots[si]
		ref := s.ref()
		if ref == "" {
			continue
		}
		row := t.resolve(ref, true)
		if row < 0 {
			continue
		}
		r := &t.recs[row]
		r.played++
		if s.HasPoints {
			r.pointsFor += s.Points
		} else {
			r.pointsFor += s.Score
		}
		switch {
		case s.Placement == 1:
			r.wins++
		case s.Placement > 1:
			r.losses++
		case m.Winner != "" && ref == m.Winner:
			r.wins++
		case m.Winner != "":
			r.losses++
		}
	}
}

func (t *table) compare(a, b int32) int {
	x, y := &t.recs[a], &t.recs[b]
	if x.wins != y.wins {
		return y.wins - x.wins
	}
	if x.losses != y.losses {
		return x.losses - y.losses
	}
	if dx, dy := x.diff(), y.diff(); dx != dy {
		return dy - dx
	}
	if x.pointsFor != y.pointsFor {
		return y.pointsFor - x.pointsFor
	}
	return int(a - b)
}

// rank leaves the rows in ranking order in t.perm. The row index breaks the
// last tie, so the order is total and does not depend on where the sort
// starts. That makes hint safe: earlier standings of the same stage are
// close to the result and sort in about linear time, and a stale or
// unrelated hint costs time, never correctness.
func (t *table) rank(hint []Standing) {
	n := len(t.recs)
	t.perm = resize(t.perm, n)
	if len(hint) == n && t.permFrom(hint) && t.sortPerm() {
		return
	}
	for i := range t.perm {
		t.perm[i] = int32(i)
	}
	t.sortPerm()
}

func (t *table) permFrom(hint []Standing) bool {
	for i := range hint {
		o := hint[i].Order
		if o < 0 || o >= len(t.perm) {
			return false
		}
		t.perm[i] = int32(o)
	}
	return true
}

// sortPerm sorts t.perm. It reports whether its rows were all distinct,
// that is, whether it was a permutation to begin with.
func (t *table) sortPerm() bool {
	if len(t.perm) < 2 {
		return true
	}
	if !t.packKeys() {
		slices.SortFunc(t.perm, t.compare)
		for i := 1; i < len(t.perm); i++ {
			if t.perm[i] == t.perm[i-1] {
				return false
			}
		}
		return true
	}
	sortKeys(t.keys)
	mask := uint64(1)<<bits.Len(uint(len(t.recs)-1)) - 1
	distinct := true
	for i, k := range t.keys {
		if i > 0 && k == t.keys[i-1] {
			distinct = false
		}
		t.perm[i] = int32(k & mask)
	}
	return distinct
}

// span is the range of one tie-breaker over all rows.
type span struct{ lo, hi int }

func (s *span) add(v int)  { s.lo, s.hi = min(s.lo, v), max(s.hi, v) }
func (s *span) width() int { return bits.Len64(uint64(s.hi) - uint64(s.lo)) }

// packKeys encodes the tie-breakers and the row of every entry of t.perm in
// one uint64 whose ascending order is the ranking. It reports false when
// the values are too spread out to fit in 64 bits.
func (t *table) packKeys() bool {
	r := &t.recs[0]
	wins, losses := span{r.wins, r.wins}, span{r.losses, r.losses}
	diff, points := span{r.diff(), r.diff()}, span{r.pointsFor, r.pointsFor}
	for i := range t.recs {
		r := &t.recs[i]
		wins.add(r.wins)
		losses.add(r.losses)
		diff.add(r.diff())
		points.add(r.pointsFor)
	}
	lossBits, diffBits, pointBits := losses.width(), diff.width(), points.width()
	rowBits := bits.Len(uint(len(t.recs) - 1))
	if wins.width()+lossBits+diffBits+pointBits+rowBits > 64 {
		return false
	}
	t.keys = resize(t.keys, len(t.perm))
	for i, row := range t.perm {
		r := &t.recs[row]
		k := uint64(wins.hi - r.wins)
		k = k<<lossBits | uint64(r.losses-losses.lo)
		k = k<<diffBits | uint64(diff.hi-r.diff())
		k = k<<pointBits | uint64(points.hi-r.pointsFor)
		t.keys[i] = k<<rowBits | uint64(row)
	}
	return true
}

// sortKeys is an insertion sort that gives up on inputs that are not nearly
// sorted: after one report only the two players involved move.
func sortKeys(keys []uint64) {
	budget := 4 * len(keys)
	for i := 1; i < len(keys); i++ {
		k := keys[i]
		j := i
		for ; j > 0 && keys[j-1] > k; j-- {
			keys[j] = keys[j-1]
		}
		keys[j] = k
		if budget -= i - j; budget < 0 {
			slices.Sort(keys)
			return
		}
	}
}

// standings returns the table in the order left by rank.
func (t *table) standings() []Standing {
	out := make([]Standing, len(t.perm))
	for i, row := range t.perm {
		r := &t.recs[row]
		s := &out[i]
		s.Rank = i + 1
		s.ID = t.ids[row]
		s.Played = r.played
		s.Wins = r.wins
		s.Losses = r.losses
		s.Draws = r.draws
		s.Byes = r.byes
		s.PointsFor = r.pointsFor
		s.PointsAgainst = r.pointsAgainst
		s.Order = int(row)
	}
	return out
}

// history returns the recorded pairs as an adjacency list.
func (t *table) history() *history {
	for i := 0; i+1 < len(t.metRefs); i += 2 {
		// Rows may have been added since the pair was recorded.
		a, b := t.find(t.metRefs[i]), t.find(t.metRefs[i+1])
		if a >= 0 && b >= 0 {
			t.met = append(t.met, a, b)
		}
	}
	clear(t.metRefs)
	t.metRefs = t.metRefs[:0]

	n := len(t.recs)
	h := &t.hist
	h.start = resize(h.start, n+1)
	clear(h.start)
	for _, row := range t.met {
		h.start[row+1]++
	}
	for i := range n {
		h.start[i+1] += h.start[i]
	}
	h.adj = resize(h.adj, len(t.met))
	t.fill = resize(t.fill, n)
	copy(t.fill, h.start)
	for i := 0; i+1 < len(t.met); i += 2 {
		a, b := t.met[i], t.met[i+1]
		h.adj[t.fill[a]] = b
		t.fill[a]++
		h.adj[t.fill[b]] = a
		t.fill[b]++
	}
	return h
}

// seedStandings is the standings table before anything is played.
func seedStandings(ids []string) []Standing {
	out := make([]Standing, len(ids))
	for i, id := range ids {
		out[i] = Standing{Rank: i + 1, ID: id, Order: i}
	}
	return out
}
