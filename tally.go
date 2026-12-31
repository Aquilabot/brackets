package brackets

import "slices"

// Tally accumulates a stage's matches one at a time: standings, the pairs
// that already met, and round completion. It lets callers that keep
// matches in their own storage advance a stage without first copying every
// match into Stage.Matches: build the tally, feed each stored match through
// a reused Match value with Add, then read Standings or call
// [Swiss.AdvanceTally].
//
// The result is identical to the stage-based functions over the same
// matches in the same order ([Standings], [Swiss.Advance]).
type Tally struct {
	t            *table // nil once finalized
	participants int
	byes         []Bye
	rounds       []roundCount
	roundsBuf    [16]roundCount
	maxRound     int
	open         bool
}

type roundCount struct{ total, open int }

// NewTally starts a tally over the stage's participants (in seed order)
// and the byes granted so far.
func NewTally(participants []string, byes []Bye) *Tally {
	t := &Tally{participants: len(participants), byes: byes, t: newTable(participants, byes)}
	t.rounds = t.roundsBuf[:0]
	return t
}

// Grow reserves room for n more matches. It is optional and only saves
// reallocations when the number of matches is known up front.
func (t *Tally) Grow(n int) {
	if n > 0 {
		tb := t.table()
		tb.met = slices.Grow(tb.met, 2*n)
	}
}

// Add records one match. The tally keeps no reference to m or its slots,
// so callers can reuse the same Match value for every call.
func (t *Tally) Add(m *Match) {
	t.count(m)
	t.table().addMatch(m)
}

// count updates the round tracking.
func (t *Tally) count(m *Match) {
	resolved := m.Status.Resolved()
	if !resolved {
		t.open = true
	}
	if r := m.Round; r > 0 {
		if r > t.maxRound {
			t.maxRound = r
		}
		for len(t.rounds) < r {
			t.rounds = append(t.rounds, roundCount{})
		}
		t.rounds[r-1].total++
		if !resolved {
			t.rounds[r-1].open++
		}
	}
}

// MaxRound returns the highest round number added (0 if none).
func (t *Tally) MaxRound() int { return t.maxRound }

// RoundResolved reports whether round r has matches and all are resolved.
func (t *Tally) RoundResolved(r int) bool {
	return r >= 1 && r <= len(t.rounds) && t.rounds[r-1].total > 0 && t.rounds[r-1].open == 0
}

// AllResolved reports whether no added match is pending or live.
func (t *Tally) AllResolved() bool { return !t.open }

// Standings returns the ranked standings (see [Standing]). It finalizes
// the tally: do not call Add, Standings or AdvanceTally on it afterwards.
func (t *Tally) Standings() []Standing { return t.standings(nil) }

func (t *Tally) standings(hint []Standing) []Standing {
	tb := t.table()
	tb.rank(hint)
	out := tb.standings()
	t.finalize()
	return out
}

// table returns the tally's table. A finalized tally gave its table back to
// the pool, so misusing one starts from an empty table instead of touching
// memory that now belongs to someone else.
func (t *Tally) table() *table {
	if t.t == nil {
		t.t = newTable(nil, nil)
	}
	return t.t
}

func (t *Tally) finalize() {
	if t.t != nil {
		t.t.release()
		t.t = nil
	}
}
