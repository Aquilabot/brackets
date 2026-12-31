package brackets

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

// referenceStandings is a direct transcription of the rules documented on
// Standing, without any of the reuse the real implementation does.
func referenceStandings(st *Stage) []Standing {
	rows := []*Standing{}
	byID := map[string]*Standing{}
	add := func(id string) {
		s := &Standing{ID: id, Order: len(rows)}
		rows = append(rows, s)
		if byID[id] == nil {
			byID[id] = s
		}
	}
	for _, id := range st.Participants {
		add(id)
	}
	for _, b := range st.Byes {
		if s := byID[b.Participant]; s != nil {
			s.Wins++
			s.Byes++
		}
	}
	for _, m := range st.Matches {
		if m.Status != Finished {
			continue
		}
		var slots []Slot
		for _, s := range m.Slots {
			if s.Ref() == "" {
				continue
			}
			slots = append(slots, s)
			if byID[s.Ref()] == nil && !IsPlaceholder(s.Ref()) {
				add(s.Ref())
			}
		}
		for i, s := range slots {
			row := byID[s.Ref()]
			if row == nil {
				continue
			}
			row.Played++
			won := m.Winner == s.Ref()
			if len(slots) == 2 {
				row.PointsFor += s.Score
				row.PointsAgainst += slots[1-i].Score
				if m.Winner == "" {
					row.Draws++
					continue
				}
			} else {
				if s.HasPoints {
					row.PointsFor += s.Points
				} else {
					row.PointsFor += s.Score
				}
				if s.Placement > 0 {
					won = s.Placement == 1
				} else if m.Winner == "" {
					continue
				}
			}
			if won {
				row.Wins++
			} else {
				row.Losses++
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b *Standing) int {
		for _, d := range []int{b.Wins - a.Wins, a.Losses - b.Losses, b.Diff() - a.Diff(), b.PointsFor - a.PointsFor} {
			if d != 0 {
				return d
			}
		}
		return a.Order - b.Order
	})
	out := make([]Standing, len(rows))
	for i, s := range rows {
		out[i] = *s
		out[i].Rank = i + 1
	}
	return out
}

// messyStage builds a stage no format would plan: unknown and repeated IDs,
// placeholders, empty slots, any status, huge scores, unrelated standings.
func messyStage(r *rand.Rand) *Stage {
	st := &Stage{}
	ref := func() string {
		if r.IntN(12) == 0 {
			return Placeholder("x", r.IntN(4))
		}
		return "p" + strconv.Itoa(r.IntN(24))
	}
	for i := range r.IntN(20) {
		id := "p" + strconv.Itoa(i)
		if r.IntN(10) == 0 {
			id = ref()
		}
		st.Participants = append(st.Participants, id)
	}
	for range r.IntN(3) {
		st.Byes = append(st.Byes, Bye{Round: 1, Participant: ref()})
	}
	scale := []int{1, 3, 1000, 1 << 55}[r.IntN(4)]
	for i := range r.IntN(30) {
		m := Match{ID: "m" + strconv.Itoa(i), Round: r.IntN(4), Status: Status(r.IntN(4))}
		for range []int{2, 2, 2, r.IntN(6)}[r.IntN(4)] {
			s := Slot{Score: r.IntN(2*scale+1) - scale}
			switch id := ref(); {
			case r.IntN(12) == 0:
			case IsPlaceholder(id):
				s.Placeholder = id
			default:
				s.ID = id
			}
			if r.IntN(3) == 0 {
				s.Points, s.HasPoints = r.IntN(10), true
			}
			s.Placement = max(r.IntN(8)-3, 0)
			m.Slots = append(m.Slots, s)
		}
		if len(m.Slots) > 0 && r.IntN(4) > 0 {
			m.Winner = m.Slots[r.IntN(len(m.Slots))].ID
		}
		st.Matches = append(st.Matches, m)
	}
	for range len(st.Participants) {
		st.Standings = append(st.Standings, Standing{Order: r.IntN(len(st.Participants)+2) - 1})
	}
	return st
}

// Tables are recycled between stages: whatever one computed before must
// never show in the next result.
func TestStandingsMatchReference(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		a, b := messyStage(r), messyStage(r)
		wantA, wantB := referenceStandings(a), referenceStandings(b)
		for range 2 {
			if got := Standings(a); !reflect.DeepEqual(got, wantA) {
				t.Fatalf("standings differ for %+v:\n%+v\n%+v", a, got, wantA)
			}
			if got := Standings(b); !reflect.DeepEqual(got, wantB) {
				t.Fatalf("standings differ for %+v:\n%+v\n%+v", b, got, wantB)
			}
			a.Standings = wantA // from a hostile hint to a perfect one
		}
	}
}

// Results corrected or rolled back between calls show in the next one.
func TestAdvanceSeesCorrections(t *testing.T) {
	f := Swiss{}
	st := planOne(t, f, seeded(16), Options{})
	for i := range 6 {
		if _, err := ReportAt(f, st, i, homeWins(&st.Matches[i])); err != nil {
			t.Fatal(err)
		}
	}
	m := &st.Matches[2]
	m.Winner = m.Slots[1].ID
	st.Matches[4].Status, st.Matches[4].Winner = Pending, ""
	adv, err := f.Advance(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := referenceStandings(st); !reflect.DeepEqual(adv.Standings, want) {
		t.Fatalf("stale standings:\n%+v\n%+v", adv.Standings, want)
	}
}

// A finalized tally must not reach into a table someone else now owns.
func TestFinalizedTallyIsDetached(t *testing.T) {
	st := planOne(t, Swiss{}, seeded(8), Options{})
	old := NewTally(st.Participants, nil)
	old.Standings()
	fresh := NewTally(st.Participants, nil)
	m := st.Matches[0]
	m.Status, m.Winner = Finished, m.Home()
	old.Add(&m)
	for _, s := range fresh.Standings() {
		if s.Played != 0 {
			t.Fatalf("finalized tally wrote into another one: %+v", s)
		}
	}
}
