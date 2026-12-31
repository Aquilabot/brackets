package brackets

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"testing"
)

// randomResult is valid for any match: a draw only where the stage can go on, and
// placements, points or just a winner in lobbies.
func randomResult(r *rand.Rand, m *Match) Result {
	n := len(m.Slots)
	res := Result{Scores: make([]int, n)}
	for i := range res.Scores {
		res.Scores[i] = r.IntN(4)
	}
	if n == 2 {
		if m.Elimination || m.Bracket != NoBracket || r.IntN(4) > 0 {
			res.Winner = m.Slots[r.IntN(2)].ID
		}
		return res
	}
	switch r.IntN(3) {
	case 0:
		res.Winner = m.Slots[r.IntN(n)].ID
	case 1:
		res.Points = r.Perm(n)
		fallthrough
	default:
		for _, p := range r.Perm(n) {
			res.Placements = append(res.Placements, p+1)
		}
	}
	return res
}

// checkSession plays two copies of a stage with the same random results in
// the same random order, one with ReportAt and one with a session, and
// compares them after every report. With restart set, the session is
// replaced now and then, as after loading a stage in progress.
func checkSession(t *testing.T, f Format, want, got *Stage, r *rand.Rand, restart bool) {
	t.Helper()
	s := NewSession(f, got)
	for {
		var open []int
		for i := range want.Matches {
			m := &want.Matches[i]
			ready := !m.Status.Resolved()
			for j := range m.Slots {
				ready = ready && m.Slots[j].ID != ""
			}
			if ready {
				open = append(open, i)
			}
		}
		if len(open) == 0 {
			break
		}
		i := open[r.IntN(len(open))]
		id, res := want.Matches[i].ID, randomResult(r, &want.Matches[i])
		if r.IntN(8) == 0 {
			got.Matches[i].Status, want.Matches[i].Status = Live, Live
		}
		wantAdv, err := ReportAt(f, want, i, res)
		if err != nil {
			t.Fatal(err)
		}
		gotAdv, err := s.Report(id, res)
		if err != nil {
			t.Fatal(err)
		}
		if gotAdv.Standings == nil {
			c := *wantAdv
			c.Standings = nil
			wantAdv = &c
		}
		if !reflect.DeepEqual(gotAdv, wantAdv) {
			t.Fatalf("%s: advance after %s\n got %+v\nwant %+v", f.Key(), id, gotAdv, wantAdv)
		}
		if r.IntN(3) == 0 || want.Finished {
			if g, w := s.Standings(), Standings(want); !reflect.DeepEqual(g, w) {
				t.Fatalf("%s: standings after %s\n got %+v\nwant %+v", f.Key(), id, g, w)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: stage after %s\n got %+v\nwant %+v", f.Key(), id, got, want)
			}
		}
		if restart && r.IntN(10) == 0 {
			s = NewSession(f, got)
		}
	}
	if !want.Finished {
		t.Fatalf("%s did not finish", f.Key())
	}
}

func TestSessionEqualsReport(t *testing.T) {
	cases := []struct {
		f    Format
		opts func(r *rand.Rand) Options
		pow2 bool
	}{
		{Swiss{}, func(r *rand.Rand) Options {
			return Options{Rounds: r.IntN(9), Pairing: Pairing(r.IntN(2)), Shuffle: r.IntN(2) == 0, Seed: r.Uint64()}
		}, false},
		{RoundRobin{}, func(r *rand.Rand) Options { return Options{Legs: 1 + r.IntN(2)} }, false},
		{GroupStage{}, func(r *rand.Rand) Options { return Options{GroupSize: 3 + r.IntN(4), MatchSize: 2 + r.IntN(3)} }, false},
		{FFALeague{}, func(*rand.Rand) Options { return Options{} }, false},
		{SingleElimination{}, func(*rand.Rand) Options { return Options{} }, false},
		{DoubleElimination{}, func(*rand.Rand) Options { return Options{} }, true},
	}
	for _, c := range cases {
		t.Run(c.f.Key(), func(t *testing.T) {
			for seed := range uint64(60) {
				r := rand.New(rand.NewPCG(seed, 11))
				n := 4 + r.IntN(20)
				if c.pow2 {
					n = 4 << r.IntN(3)
				}
				opts := c.opts(r)
				want, got := planOne(t, c.f, seeded(n), opts), planOne(t, c.f, seeded(n), opts)
				checkSession(t, c.f, want, got, r, seed%2 == 1)
			}
		})
	}
}

func TestSessionMultiStage(t *testing.T) {
	f := MultiStage{}
	r := rand.New(rand.NewPCG(1, 1))
	want, err := f.Plan(seeded(16), majorOptions())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := f.Plan(seeded(16), majorOptions())
	for i := range want {
		if i > 0 {
			q := Qualifiers(&want[i-1], want[i].SourceCount)
			FillPlaceholders(&want[i], want[i].Source, q)
			FillPlaceholders(&got[i], got[i].Source, q)
		}
		checkSession(t, f, &want[i], &got[i], r, false)
	}
}

// Stages whose rows depend on the order of the matches, and formats the
// session does not know, go through Format.Advance.
func TestSessionFallsBack(t *testing.T) {
	type custom struct{ RoundRobin }
	outsider := func(st *Stage) *Stage { st.Participants = st.Participants[:3]; return st }
	repeated := func(st *Stage) *Stage { st.Participants[1] = st.Participants[0]; return st }
	same := func(st *Stage) *Stage { return st }
	for name, c := range map[string]struct {
		f    Format
		edit func(*Stage) *Stage
	}{
		"participant not listed": {RoundRobin{}, outsider},
		"repeated participant":   {RoundRobin{}, repeated},
		"custom format":          {custom{}, same},
	} {
		t.Run(name, func(t *testing.T) {
			want := c.edit(planOne(t, c.f, seeded(6), Options{}))
			got := c.edit(planOne(t, c.f, seeded(6), Options{}))
			if NewSession(c.f, got).tally != nil {
				t.Fatal("should not keep totals")
			}
			checkSession(t, c.f, want, got, rand.New(rand.NewPCG(5, 5)), false)
		})
	}
}

func TestSessionInvalidResultChangesNothing(t *testing.T) {
	st := planOne(t, Swiss{}, seeded(4), Options{})
	s := NewSession(Swiss{}, st)
	if _, err := s.Report("nope", Result{}); !errors.Is(err, ErrMatchNotFound) {
		t.Fatalf("unknown match: %v", err)
	}
	if _, err := s.ReportAt(99, Result{}); !errors.Is(err, ErrMatchNotFound) {
		t.Fatalf("index out of range: %v", err)
	}
	if _, err := s.Report("swiss-r1-m1", Result{Winner: "p1", Scores: []int{2, 0}}); err != nil {
		t.Fatal(err)
	}
	before := s.Standings()
	for _, r := range []Result{{Winner: "p2"}, {Winner: "p9"}} {
		if _, err := s.Report("swiss-r1-m1", r); !errors.Is(err, ErrInvalidResult) {
			t.Fatalf("already finished: %v", err)
		}
		if r.Winner == "p9" {
			if _, err := s.Report("swiss-r1-m2", r); !errors.Is(err, ErrInvalidResult) {
				t.Fatalf("not in the match: %v", err)
			}
		}
	}
	if got := s.Standings(); !reflect.DeepEqual(got, before) || s.Stage().CurrentRound != 1 {
		t.Fatalf("an invalid result changed the stage: %+v", got)
	}
}
