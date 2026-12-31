package brackets

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// randomHistory returns a history over n rows in which each pair already met
// with probability p.
func randomHistory(r *rand.Rand, n int, p float64) *history {
	opponents := make([][]int32, n)
	for a := range n {
		for b := range a {
			if r.Float64() < p {
				opponents[a] = append(opponents[a], int32(b))
				opponents[b] = append(opponents[b], int32(a))
			}
		}
	}
	h := &history{start: make([]int32, n+1)}
	for i, o := range opponents {
		h.adj = append(h.adj, o...)
		h.start[i+1] = int32(len(h.adj))
	}
	return h
}

// The matcher must return exactly what the backtracking search returns when
// nothing bounds it, including that there is no pairing.
func TestMatcherEqualsUnboundedSearch(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var m matcher // reused, like the pooled one
	solved, unsolvable := 0, 0
	for range 30000 {
		rows := 2 + r.IntN(14)
		h := randomHistory(r, rows, r.Float64())
		// An odd field leaves the participant with the bye out of order.
		order := make([]int32, 0, rows)
		for _, i := range r.Perm(rows)[:rows-rows%2] {
			order = append(order, int32(i))
		}
		var p pairer
		p.reset(order, h)
		p.budget = math.MaxInt
		want, wantOK := p.search()
		m.reset(order, h)
		got, ok := m.pair(nil)
		if ok != wantOK || ok && !slices.Equal(got, want) {
			t.Fatalf("order %v history %v: got %v %v, want %v %v", order, h, got, ok, want, wantOK)
		}
		if ok {
			solved++
		} else {
			unsolvable++
		}
	}
	if solved < 1000 || unsolvable < 1000 {
		t.Fatalf("weak sample: %d solved, %d unsolvable", solved, unsolvable)
	}
}

// Up to round n/2 everyone still has at least half of the field left to
// meet, so a rematch-free pairing always exists (Dirac's theorem) and
// AvoidRematches must find it.
func TestSwissNoRematchInFirstHalf(t *testing.T) {
	for _, n := range []int{31, 32, 33, 64} {
		for seed := range uint64(6) {
			r := rand.New(rand.NewPCG(seed, 3))
			st := planOne(t, Swiss{}, seeded(n), Options{Rounds: n / 2})
			playAll(t, Swiss{}, st, func(m *Match) Result {
				return Result{Winner: m.Slots[r.IntN(2)].ID, Scores: []int{r.IntN(3), r.IntN(3)}}
			})
			if !st.Finished || maxRound(st.Matches) != n/2 {
				t.Fatalf("n=%d seed=%d: did not play %d rounds", n, seed, n/2)
			}
			met := map[[2]string]int{}
			for i := range st.Matches {
				m := &st.Matches[i]
				k := [2]string{min(m.Home(), m.Away()), max(m.Home(), m.Away())}
				if first, ok := met[k]; ok {
					t.Fatalf("n=%d seed=%d: %v met in rounds %d and %d", n, seed, k, first, m.Round)
				}
				met[k] = m.Round
			}
		}
	}
}
