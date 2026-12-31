package brackets

import "slices"

// Standing is one row of a standings table.
//
// Ranking (tie-breakers in order):
//
//  1. Wins, descending. A bye counts as a win.
//  2. Losses, ascending.
//  3. Score difference (PointsFor - PointsAgainst), descending.
//  4. PointsFor, descending.
//  5. Order, ascending: the participant's position in the stage's seed
//     order (participants first seen in match results come after, in order
//     of appearance). This makes the table total and deterministic.
//
// Only Finished matches count. In head-to-head matches (two slots) a
// finished match with an empty Winner is a draw for both sides, PointsFor
// is the slot's own Score and PointsAgainst the opponent's Score. In lobbies
// (any other slot count) PointsFor adds the slot's Points (or Score when no
// points were reported), Placement 1 is a win and any other reported
// placement a loss; without a placement the match Winner decides.
type Standing struct {
	Rank          int
	ID            string
	Played        int
	Wins          int
	Losses        int
	Draws         int
	Byes          int
	PointsFor     int
	PointsAgainst int
	Order         int
}

// Diff returns PointsFor - PointsAgainst.
func (s *Standing) Diff() int { return s.PointsFor - s.PointsAgainst }

// Standings computes the standings of a stage from its participants, byes
// and finished matches. See [Standing] for the tie-breakers.
func Standings(st *Stage) []Standing {
	t := newTable(st.Participants, st.Byes)
	for i := range st.Matches {
		if m := &st.Matches[i]; m.Status == Finished {
			t.addMatch(m)
		}
	}
	t.rank(st.Standings)
	out := t.standings()
	t.release()
	return out
}

// GroupStandings returns one standings table per group of the stage, in
// group order, ranked within the group.
func GroupStandings(st *Stage) [][]Standing {
	all := Standings(st)
	pos := make(map[string]int, len(all))
	for i := range all {
		pos[all[i].ID] = i
	}
	out := make([][]Standing, len(st.Groups))
	for g, group := range st.Groups {
		idx := make([]int, 0, len(group.Participants))
		for _, id := range group.Participants {
			if i, ok := pos[id]; ok {
				idx = append(idx, i)
			}
		}
		slices.Sort(idx)
		rows := make([]Standing, len(idx))
		for r, i := range idx {
			rows[r] = all[i]
			rows[r].Rank = r + 1
		}
		out[g] = rows
	}
	return out
}
