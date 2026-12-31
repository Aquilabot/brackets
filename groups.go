package brackets

// GroupStage splits participants into groups and schedules them.
//
// With MatchSize 2 (default) every group plays a round robin (circle
// method, Legs times, home/away swapped on even legs); match IDs are
// "g<group>-r<round>-m<number>". With MatchSize > 2 every group plays
// LobbyRounds free-for-all lobbies of MatchSize participants, rotating the
// group order by one position each lobby round; match IDs are
// "g<group>-r<round>-lobby<number>". Match numbers count across groups
// within a round.
//
// Groups are filled with Options.Seeding (Snake by default) using
// ceil(n/GroupSize) groups, so the last groups may be smaller. With
// Options.Strict the participant count must be a multiple of GroupSize.
// Lobbies smaller than MatchSize are scheduled (and flagged Partial) unless
// partial lobbies are disabled; lobbies of fewer than 2 are never scheduled.
//
// The stage finishes when every match is resolved. Advance also returns the
// overall standings; use [GroupStandings] for per-group tables.
type GroupStage struct{}

func (GroupStage) Key() string { return KeyGroupStage }

func (GroupStage) Validate(opts Options) error {
	_, err := groupOptions(KeyGroupStage, opts, 2, 1)
	return err
}

func (GroupStage) Plan(participants []Participant, opts Options) ([]Stage, error) {
	ids, err := seededIDs(participants)
	if err != nil {
		return nil, err
	}
	o, err := groupOptions(KeyGroupStage, opts, 2, 1)
	if err != nil {
		return nil, err
	}
	if len(ids) < 2 {
		return nil, &CountError{Format: KeyGroupStage, Rule: AtLeast, Need: 2, Got: len(ids)}
	}
	st, err := planGroups(KeyGroupStage, o, ids, true)
	if err != nil {
		return nil, err
	}
	if st.Name == "" {
		st.Name = "Group Stage"
	}
	return []Stage{st}, nil
}

func (GroupStage) Advance(st *Stage, _ *Match) (*Advance, error) {
	return &Advance{Standings: Standings(st), Finished: allResolved(st.Matches)}, nil
}

// RoundRobin plans a single group in which every participant meets every
// other participant Legs times (home and away swap on even legs). With an
// odd count one participant rests each round. Match IDs are "gA-r<round>-m<n>".
// Standings are kept on the stage; when every match is resolved the stage
// finishes and the top of the standings is the winner.
type RoundRobin struct{}

func (RoundRobin) Key() string { return KeyRoundRobin }

func (RoundRobin) Validate(opts Options) error {
	if opts.Legs < 0 {
		return &OptionError{Format: KeyRoundRobin, Field: "Legs", Reason: "must not be negative"}
	}
	return nil
}

func (f RoundRobin) Plan(participants []Participant, opts Options) ([]Stage, error) {
	ids, err := seededIDs(participants)
	if err != nil {
		return nil, err
	}
	if err := f.Validate(opts); err != nil {
		return nil, err
	}
	if len(ids) < 2 {
		return nil, &CountError{Format: KeyRoundRobin, Rule: AtLeast, Need: 2, Got: len(ids)}
	}
	o := opts
	o.Legs = max(o.Legs, 1)
	o.GroupSize = len(ids)
	o.MatchSize = 2
	o.LobbyRounds = 1
	o.Seeding = Sequential
	o.Strict = false
	o.Partial = PartialAllow
	st, err := planGroups(KeyRoundRobin, o, ids, true)
	if err != nil {
		return nil, err
	}
	st.Type = "round_robin"
	if st.Name == "" {
		st.Name = "Round Robin"
	}
	st.Standings = seedStandings(ids)
	return []Stage{st}, nil
}

func (RoundRobin) Advance(st *Stage, _ *Match) (*Advance, error) {
	out := &Advance{Standings: Standings(st), Finished: allResolved(st.Matches)}
	if out.Finished {
		out.Winner = top(out.Standings)
	}
	return out, nil
}

// FFALeague plans a free-for-all lobby league: participants are split into
// groups (default 4) that play LobbyRounds (default 4) lobbies of MatchSize
// (default 4) participants, as in battle-royale or arena-shooter leagues.
// Results are reported per slot (Placement, Points or Score). The stage
// keeps standings and finishes, with the top of the standings as winner,
// once every lobby is resolved.
type FFALeague struct{}

func (FFALeague) Key() string { return KeyFFALeague }

func (FFALeague) Validate(opts Options) error {
	_, err := groupOptions(KeyFFALeague, ffaDefaults(opts), 4, 4)
	return err
}

func ffaDefaults(o Options) Options {
	if o.GroupSize == 0 {
		o.GroupSize = 4
	}
	if o.MatchSize == 0 {
		o.MatchSize = 4
	}
	if o.LobbyRounds == 0 {
		o.LobbyRounds = 4
	}
	return o
}

func (FFALeague) Plan(participants []Participant, opts Options) ([]Stage, error) {
	ids, err := seededIDs(participants)
	if err != nil {
		return nil, err
	}
	o, err := groupOptions(KeyFFALeague, ffaDefaults(opts), 4, 4)
	if err != nil {
		return nil, err
	}
	if len(ids) < 2 {
		return nil, &CountError{Format: KeyFFALeague, Rule: AtLeast, Need: 2, Got: len(ids)}
	}
	st, err := planGroups(KeyFFALeague, o, ids, true)
	if err != nil {
		return nil, err
	}
	st.Type = "ffa_league"
	if st.Name == "" {
		st.Name = "FFA League"
	}
	st.Standings = seedStandings(ids)
	return []Stage{st}, nil
}

func (FFALeague) Advance(st *Stage, _ *Match) (*Advance, error) {
	out := &Advance{Standings: Standings(st), Finished: allResolved(st.Matches)}
	if out.Finished {
		out.Winner = top(out.Standings)
	}
	return out, nil
}

// groupOptions applies group-stage defaults and validates the result.
func groupOptions(format string, o Options, defMatchSize, defLobbyRounds int) (Options, error) {
	bad := func(field, reason string) (Options, error) {
		return o, &OptionError{Format: format, Field: field, Reason: reason}
	}
	if o.GroupSize == 0 {
		o.GroupSize = 4
	}
	if o.MatchSize == 0 {
		o.MatchSize = defMatchSize
	}
	if o.Legs == 0 {
		o.Legs = 1
	}
	if o.LobbyRounds == 0 {
		o.LobbyRounds = defLobbyRounds
	}
	switch {
	case o.GroupSize < 2:
		return bad("GroupSize", "must be at least 2")
	case o.MatchSize < 2:
		return bad("MatchSize", "must be at least 2")
	case o.Legs < 1:
		return bad("Legs", "must be at least 1")
	case o.LobbyRounds < 1:
		return bad("LobbyRounds", "must be at least 1")
	case o.Advances < 0 || o.AdvancesPerGroup < 0:
		return bad("Advances", "must not be negative")
	case o.Seeding > Sequential:
		return bad("Seeding", "unknown seeding")
	case o.Partial > PartialDeny:
		return bad("Partial", "unknown partial policy")
	}
	return o, nil
}

func allowPartial(o Options) bool {
	switch o.Partial {
	case PartialAllow:
		return true
	case PartialDeny:
		return false
	}
	return !o.Strict
}

// planGroups builds a group stage over refs (participant IDs when real is
// true, placeholders otherwise). Options must be normalized.
func planGroups(format string, o Options, refs []string, real bool) (Stage, error) {
	n := len(refs)
	if n < 2 {
		return Stage{}, &CountError{Format: format, Rule: AtLeast, Need: 2, Got: n}
	}
	if o.Strict && n%o.GroupSize != 0 {
		return Stage{}, &CountError{Format: format, Rule: MultipleOf, Need: o.GroupSize, Got: n}
	}
	groups := assignGroups(refs, o.GroupSize, o.Seeding)
	var matches []Match
	if o.MatchSize == 2 {
		matches = roundRobinMatches(o, groups, real)
	} else {
		matches = lobbyMatches(o, groups, real)
	}
	if len(matches) == 0 {
		return Stage{}, &CountError{Format: format, Rule: NoPlayableMatches, Got: n}
	}
	return Stage{
		Name:         o.Name,
		Format:       format,
		Type:         "group",
		Options:      o,
		Participants: refs,
		Groups:       groups,
		Matches:      matches,
		Rounds:       maxRound(matches),
	}, nil
}

func assignGroups(refs []string, groupSize int, seeding Seeding) []Group {
	count := max((len(refs)+groupSize-1)/groupSize, 1)
	groups := make([]Group, count)
	names := newIDBuilder(max(count-26, 0), len("G")+digits(count))
	for g := range groups {
		if g < 26 {
			groups[g].Name = GroupName(g)
		} else {
			groups[g].Name = names.s("G").n(g + 1).end()
		}
	}
	if seeding == Sequential {
		for g := range groups {
			lo := g * groupSize
			hi := min(lo+groupSize, len(refs))
			if lo < hi {
				groups[g].Participants = refs[lo:hi:hi]
			}
		}
		return groups
	}
	sizes := make([]int, count)
	for i := range refs {
		sizes[snakePos(i, count)]++
	}
	backing := make([]string, len(refs))
	off := 0
	for g := range groups {
		groups[g].Participants = backing[off : off : off+sizes[g]]
		off += sizes[g]
	}
	for i, id := range refs {
		g := snakePos(i, count)
		groups[g].Participants = append(groups[g].Participants, id)
	}
	return groups
}

func snakePos(i, count int) int {
	pos := i % count
	if (i/count)%2 == 1 {
		pos = count - 1 - pos
	}
	return pos
}

func makeSlot(ref string, real bool) Slot {
	if real {
		return Slot{ID: ref}
	}
	return Slot{Placeholder: ref}
}

// roundRobinMatches schedules every group with the circle method: with t
// seats (one of them empty when the group is odd), seat 0 stays put and the
// others move one seat per round, and seat i meets seat t-1-i.
func roundRobinMatches(o Options, groups []Group, real bool) []Match {
	total, rounds, widest, longest := 0, 0, 0, 0
	for g := range groups {
		k := len(groups[g].Participants)
		total += k * (k - 1) / 2 * o.Legs
		rounds = max(rounds, circleRounds(k)*o.Legs)
		widest += k / 2
		longest = max(longest, len(groups[g].Name))
	}
	matches := make([]Match, total)
	slots := make([]Slot, 2*total)
	ib := newIDBuilder(total, len("g-r-m")+longest+digits(rounds)+digits(widest))
	perRound := make([]int, rounds)
	i := 0
	for g := range groups {
		name, members := groups[g].Name, groups[g].Participants
		k := len(members)
		turns := circleRounds(k)
		for leg := range o.Legs {
			for turn := range turns {
				round := leg*turns + turn + 1
				num := perRound[round-1]
				for seat := range (turns + 1) / 2 {
					home, away := circleMember(seat, turn, turns), circleMember(turns-seat, turn, turns)
					if home >= k || away >= k {
						continue // the empty seat: this participant rests
					}
					if leg%2 == 1 {
						home, away = away, home
					}
					num++
					s := slots[2*i : 2*i+2 : 2*i+2]
					setSlot(&s[0], members[home], real)
					setSlot(&s[1], members[away], real)
					m := &matches[i]
					m.ID = ib.s("g").s(name).s("-r").n(round).s("-m").n(num).end()
					m.Round, m.Number, m.Slots, m.Size = round, num, s, 2
					m.Group, m.GroupIndex, m.Leg = name, g, leg+1
					i++
				}
				perRound[round-1] = num
			}
		}
	}
	return matches
}

// circleRounds is the number of rounds k participants need to all meet once.
func circleRounds(k int) int {
	if k < 2 {
		return 0
	}
	return k - 1 + k%2
}

// circleMember returns who sits at seat in the given 0-based turn.
func circleMember(seat, turn, turns int) int {
	if seat == 0 {
		return 0
	}
	if seat -= turn; seat < 1 {
		seat += turns
	}
	return seat
}

func setSlot(s *Slot, ref string, real bool) {
	if real {
		s.ID = ref
	} else {
		s.Placeholder = ref
	}
}

func lobbyMatches(o Options, groups []Group, real bool) []Match {
	partial := allowPartial(o)
	n, widest, perRound, longest := 0, 0, 0, 0
	for g := range groups {
		k := len(groups[g].Participants)
		n += k
		widest = max(widest, k)
		perRound += (k + o.MatchSize - 1) / o.MatchSize
		longest = max(longest, len(groups[g].Name))
	}
	matches := make([]Match, 0, perRound*o.LobbyRounds)
	slots := make([]Slot, 0, n*o.LobbyRounds)
	ib := newIDBuilder(perRound*o.LobbyRounds, len("g-r-lobby")+longest+digits(o.LobbyRounds)+digits(perRound))
	rotated := make([]string, widest)
	for lr := 1; lr <= o.LobbyRounds; lr++ {
		num := 0
		for g, group := range groups {
			k := len(group.Participants)
			if k == 0 {
				continue
			}
			rotated = rotated[:k]
			for i, id := range group.Participants {
				rotated[(i+lr-1)%k] = id
			}
			for c := 0; c < k; c += o.MatchSize {
				end := min(c+o.MatchSize, k)
				size := end - c
				if size < 2 || (size < o.MatchSize && !partial) {
					continue
				}
				num++
				id := ib.s("g").s(group.Name).s("-r").n(lr).s("-lobby").n(num).end()
				start := len(slots)
				for _, ref := range rotated[c:end] {
					slots = append(slots, makeSlot(ref, real))
				}
				matches = append(matches, Match{
					ID: id, Round: lr, Number: num, Size: o.MatchSize,
					Group: group.Name, GroupIndex: g, LobbyRound: lr,
					Partial: size < o.MatchSize,
					Slots:   slots[start:len(slots):len(slots)],
				})
			}
		}
	}
	return matches
}
