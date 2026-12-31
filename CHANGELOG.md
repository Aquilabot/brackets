# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] - 2026-12-31

### Added

- `Session` (`NewSession`) keeps a stage in memory and reports results
  without recomputing the standings from every match. Playing a 512-player
  Swiss takes about 0.8 ms instead of 61 ms, or 17 ms when the table is read
  after every report. Pairings, standings and winners are the same as with
  `Report`, which does not change.

## [0.1.3] - 2026-12-31

### Fixed

- Swiss `AvoidRematches` no longer produces avoidable rematches in long
  events (seen from about 24 rounds with 32 players). The backtracking
  search could run out of budget and fall back to `Greedy`; those rounds are
  now solved exactly. Rounds the search already solved get the same pairing.

### Changed

- The slowest Swiss rounds to pair take well under a millisecond for 64
  players instead of up to about 20 ms.

## [0.1.2] - 2026-12-31

### Changed

- `Standings` takes about 40% less time than in 0.1.1 and full Swiss runs
  about 30% less, with identical results. Bracket plans are slightly faster.
- The README benchmarks run with a fixed garbage collector pace, which makes
  them repeatable. They are not comparable with the tables of earlier
  versions; measured the same way, a 512-player Swiss takes 63 ms, against
  283 ms in 0.1.0.

## [0.1.1] - 2026-12-31

### Changed

- Faster standings and Swiss rounds, with identical results: `Standings` and
  `Swiss.Advance` take about a third of the time (a fifth for the standings
  of 4096 participants), and a full 512-player Swiss allocates 111 MiB
  instead of 464 MiB. Participants are no longer looked up in a map rebuilt
  on every call, and the previous standings are used as the starting order
  of the sort.
- `Plan` allocates less in every format and is faster in most; the number
  of allocations of `FFALeague` no longer grows with the number of groups.
- `Advance` makes one allocation per report in elimination formats.

## [0.1.0] - 2026-10-20

### Added

- `Format` strategy interface (`Key`, `Validate`, `Plan`, `Advance`) and a
  `Registry` keyed by format name, with `DefaultRegistry` for the built-ins.
- Formats: `single_elimination`, `double_elimination` (upper/lower bracket,
  bottom half of the seeds starting in the lower bracket), `swiss`,
  `round_robin`, `group_stage` (round robin groups or free-for-all lobbies),
  `ffa_league` and `multi_stage` (chained group stages and matchpoint
  finals fed by placeholders).
- Standard bracket seeding (`SeedOrder`), byes for the top seeds, phantom
  match resolution.
- Swiss pairing with `AvoidRematches` (backtracking, rematch only when
  unavoidable) and `Greedy` strategies; optional deterministic shuffling of
  tied records from a persisted seed or an explicit `rand.Source`.
- `Standings` and `GroupStandings` with documented tie-breakers.
- `Report` / `ReportAt` helpers and `Stage.Apply`.
- `Tally` (with `Swiss.AdvanceTally`), `SingleElimination.Parent` and
  `DoubleElimination.Moves` for callers that keep matches in their own
  storage.
- `Qualifiers` and `FillPlaceholders` to chain stages.
- Typed errors (`OptionError`, `CountError`, `ParticipantError`,
  `StageError`, `LinkError`) wrapping sentinel errors.
- Unit tests, fuzz tests for format invariants, benchmarks.
