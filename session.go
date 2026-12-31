package brackets

// Session reports the results of one stage kept in memory. It leaves the
// stage as [Report] would, but it remembers the running totals instead of
// recomputing them from every match, so a report takes about the same time
// however many matches were played. Use it for simulations and for services
// that keep a tournament loaded; to handle a single result of a stored
// stage, use [Report] or a [Tally].
//
// Two things differ from [Report]:
//
//   - Standings are computed when they are needed: by [Session.Standings],
//     when a Swiss round closes and when the stage finishes. For the other
//     reports Advance.Standings is nil and Stage.Standings is out of date.
//   - The session relies on being the only one that records results. After
//     changing the stage in any other way, for example to correct a result
//     or fill placeholders, start a new session. Marking matches as [Live]
//     is fine.
//
// Every format works. Eliminations, matchpoint stages and custom formats
// already advance from the finished match, or only they know how to, so for
// them a session calls Format.Advance.
//
// A Session is not safe for concurrent use.
type Session struct {
	f  Format
	st *Stage

	// tally holds the totals of the stage, or is nil when every report goes
	// through f.Advance.
	tally  *Tally
	open   int  // matches pending or live
	ranked bool // the tally's ranking is up to date

	byID    map[string]int // index of the first match with each ID
	indexed int            // matches already in byID
}

// NewSession starts a session over a stage planned by f, in any state of
// progress. The session modifies st, which must not be nil.
func NewSession(f Format, st *Stage) *Session {
	s := &Session{f: f, st: st}
	if !keepsStandings(f, st) {
		return s
	}
	t := NewTally(st.Participants, st.Byes)
	if !t.t.covers(st.Matches) {
		t.finalize()
		return s
	}
	for i := range st.Matches {
		s.track(t, &st.Matches[i])
	}
	t.t.addMatches(st.Matches, false)
	t.t.rank(st.Standings)
	s.tally, s.ranked = t, true
	return s
}

// keepsStandings reports whether f is a built-in format that advances st by
// its standings, which a session knows how to keep.
func keepsStandings(f Format, st *Stage) bool {
	switch f.(type) {
	case Swiss, RoundRobin, GroupStage, FFALeague:
		return true
	case MultiStage:
		return st.Type != "matchpoint"
	}
	return false
}

// covers reports whether every slot refers to a row of t and no ID is
// repeated. Otherwise rows depend on the order of the matches, which running
// totals do not keep.
func (t *table) covers(ms []Match) bool {
	t.buildIndex(len(t.ids))
	if !t.distinct {
		return false
	}
	for i := range ms {
		for j := range ms[i].Slots {
			if ref := ms[i].Slots[j].ref(); ref != "" && t.find(ref) < 0 {
				return false
			}
		}
	}
	return true
}

// track counts a match of the stage that was not counted yet.
func (s *Session) track(t *Tally, m *Match) {
	t.count(m)
	if !m.Status.Resolved() {
		s.open++
	}
}

// Stage returns the stage of the session.
func (s *Session) Stage() *Stage { return s.st }

// Standings returns the current standings, the same as the function
// [Standings], and stores them in the stage if its format keeps them.
func (s *Session) Standings() []Standing {
	if s.tally == nil {
		return Standings(s.st)
	}
	s.rank()
	s.st.Standings = s.tally.t.standings()
	return s.st.Standings
}

func (s *Session) rank() {
	if !s.ranked {
		s.tally.t.sortPerm() // from the previous ranking
		s.ranked = true
	}
}

// Report records r on the match with the given ID and applies the outcome to
// the stage. It validates the result like the function [Report].
func (s *Session) Report(matchID string, r Result) (*Advance, error) {
	if s.byID == nil {
		s.byID = make(map[string]int, len(s.st.Matches))
	}
	for ; s.indexed < len(s.st.Matches); s.indexed++ {
		id := s.st.Matches[s.indexed].ID
		if _, ok := s.byID[id]; !ok {
			s.byID[id] = s.indexed
		}
	}
	i, ok := s.byID[matchID]
	if !ok {
		return nil, &LinkError{From: matchID, Target: matchID}
	}
	return s.ReportAt(i, r)
}

// ReportAt is [Session.Report] for the match at index i of the stage's
// matches.
func (s *Session) ReportAt(i int, r Result) (*Advance, error) {
	if s.tally == nil {
		return ReportAt(s.f, s.st, i, r)
	}
	m, err := setResult(s.st, i, r)
	if err != nil {
		return nil, err
	}
	s.tally.finish(m)
	s.open--
	s.ranked = false

	out := &Advance{}
	if _, swiss := s.f.(Swiss); swiss {
		if cur := s.tally.currentRound(s.st); s.tally.RoundResolved(cur) {
			s.rank()
			s.tally.byes = s.st.Byes
			out = s.tally.nextRound(s.st, cur)
		}
	} else if s.open == 0 {
		out.Finished = true
		out.Standings = s.Standings()
		switch s.f.(type) {
		case RoundRobin, FFALeague:
			out.Winner = top(out.Standings)
		}
	}

	played := len(s.st.Matches)
	s.st.Apply(out)
	for i := played; i < len(s.st.Matches); i++ {
		m := &s.st.Matches[i]
		s.track(s.tally, m)
		s.tally.t.addMatch(m) // the pair has met from now on
	}
	return out, nil
}

// finish records the result of a match that was added while it was open.
func (t *Tally) finish(m *Match) {
	if m.Round > 0 {
		t.rounds[m.Round-1].open--
	}
	tb := t.t
	if len(m.Slots) != 2 {
		tb.refs = 0 // start over with the guesses, or they grow forever
		tb.addLobby(m)
		return
	}
	a, b := &m.Slots[0], &m.Slots[1]
	draw := m.Winner == ""
	tb.recs[tb.find(a.ID)].headToHead(a.Score, b.Score, draw, a.ID == m.Winner)
	tb.recs[tb.find(b.ID)].headToHead(b.Score, a.Score, draw, b.ID == m.Winner)
}
