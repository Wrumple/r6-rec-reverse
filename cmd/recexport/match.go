package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type openingKill struct {
	T        float64 `json:"t"`
	Player   string  `json:"player"`
	Target   string  `json:"target"`
	Weapon   string  `json:"weapon,omitempty"`
	Headshot bool    `json:"headshot"`
}

type roundSummary struct {
	Kills           int          `json:"kills"`
	Headshots       int          `json:"headshots"`
	Suicides        int          `json:"suicides"`
	TeamKills       int          `json:"teamkills"`
	Downs           int          `json:"downs"`
	Revives         int          `json:"revives"`
	DefuserPlanted  bool         `json:"defuser_planted"`
	DefuserDisabled bool         `json:"defuser_disabled"`
	OpeningKill     *openingKill `json:"opening_kill,omitempty"`
}

type matchScorePoint struct {
	Round       int    `json:"round"`
	ScoreBefore *score `json:"score_before"`
	ScoreAfter  *score `json:"score_after"`
	WinnerTeam  *int   `json:"winner_team"`
}

type matchRoundSummary struct {
	Round           int          `json:"round"`
	Dir             string       `json:"dir"`
	DurationSeconds float64      `json:"duration_seconds"`
	ScoreBefore     *score       `json:"score_before"`
	ScoreAfter      *score       `json:"score_after"`
	WinnerTeam      *int         `json:"winner_team"`
	Kills           int          `json:"kills"`
	Headshots       int          `json:"headshots"`
	Suicides        int          `json:"suicides"`
	TeamKills       int          `json:"teamkills"`
	Downs           int          `json:"downs"`
	Revives         int          `json:"revives"`
	DefuserPlanted  bool         `json:"defuser_planted"`
	DefuserDisabled bool         `json:"defuser_disabled"`
	OpeningKill     *openingKill `json:"opening_kill,omitempty"`
}

type matchPlayerStats struct {
	Player        string   `json:"player"`
	Team          string   `json:"team,omitempty"`
	RoundsPlayed  int      `json:"rounds_played"`
	Operators     []string `json:"operators"`
	Kills         int      `json:"kills"`
	Deaths        int      `json:"deaths"`
	Assists       int      `json:"assists"`
	Headshots     int      `json:"headshots"`
	HeadshotPct   float64  `json:"headshot_pct"`
	KD            float64  `json:"kd"`
	Suicides      int      `json:"suicides"`
	TeamKills     int      `json:"teamkills"`
	Downs         int      `json:"downs"`
	Revives       int      `json:"revives"`
	OpeningKills  int      `json:"opening_kills"`
	OpeningDeaths int      `json:"opening_deaths"`
	Plants        int      `json:"plants"`
	Defuses       int      `json:"defuses"`
}

type matchSummary struct {
	Season           string              `json:"season"`
	GameVersion      string              `json:"game_version"`
	Map              string              `json:"map"`
	Mode             string              `json:"mode"`
	MatchType        string              `json:"match_type"`
	RoundsExported   int                 `json:"rounds_exported"`
	FinalScore       *score              `json:"final_score"`
	ScoreProgression []matchScorePoint   `json:"score_progression"`
	Rounds           []matchRoundSummary `json:"rounds"`
	Bans             []ban               `json:"bans"`
	Players          []matchPlayerStats  `json:"players"`
}

// roundDigest holds the lightweight privacy-safe summary retained per exported
// round after its large CSV buffers have been written and discarded.
type roundDigest struct {
	roundNum      int
	dirName       string
	info          roundInfo
	players       []playerRow
	events        []event
	hudAssists    map[string]int
	hasHUDAssists bool
}

func summarizeRound(r *round) *roundSummary {
	teamOf := make(map[string]string, len(r.players))
	for _, p := range r.players {
		teamOf[p.label] = p.team
	}
	s := &roundSummary{}
	for _, e := range r.events {
		switch e.kind {
		case "kill":
			if e.player != "" && e.player == e.target {
				s.Suicides++
				continue
			}
			if e.player != "" && e.target != "" && teamOf[e.player] != "" && teamOf[e.player] == teamOf[e.target] {
				s.TeamKills++
				continue
			}
			s.Kills++
			hs := e.headshot == "true"
			if hs {
				s.Headshots++
			}
			if s.OpeningKill == nil {
				s.OpeningKill = &openingKill{
					T:        e.t,
					Player:   e.player,
					Target:   e.target,
					Weapon:   e.weapon,
					Headshot: hs,
				}
			}
		case "dbno":
			s.Downs++
		case "revive":
			s.Revives++
		case "defuser":
			switch e.target {
			case "planted":
				s.DefuserPlanted = true
			case "disabled":
				s.DefuserDisabled = true
			}
		}
	}
	return s
}

func buildMatchSummary(digests []roundDigest) matchSummary {
	ms := matchSummary{
		RoundsExported:   len(digests),
		ScoreProgression: []matchScorePoint{},
		Rounds:           []matchRoundSummary{},
		Bans:             []ban{},
		Players:          []matchPlayerStats{},
	}
	seenBan := map[ban]bool{}
	players := map[string]*matchPlayerStats{}
	seenOps := map[string]map[string]bool{}
	getPlayer := func(label string) *matchPlayerStats {
		if label == "" {
			return nil
		}
		ps := players[label]
		if ps == nil {
			ps = &matchPlayerStats{Player: label, Operators: []string{}}
			players[label] = ps
			seenOps[label] = map[string]bool{}
		}
		return ps
	}

	for _, d := range digests {
		if ms.Season == "" {
			ms.Season = d.info.Season
		}
		if ms.GameVersion == "" {
			ms.GameVersion = d.info.GameVersion
		}
		if ms.Map == "" {
			ms.Map = d.info.Map
		}
		if ms.Mode == "" {
			ms.Mode = d.info.Mode
		}
		if ms.MatchType == "" {
			ms.MatchType = d.info.MatchType
		}
		if d.info.ScoreAfter != nil {
			sc := *d.info.ScoreAfter
			ms.FinalScore = &sc
		} else if ms.FinalScore == nil && d.info.ScoreBefore != nil {
			sc := *d.info.ScoreBefore
			ms.FinalScore = &sc
		}
		ms.ScoreProgression = append(ms.ScoreProgression, matchScorePoint{
			Round:       d.roundNum,
			ScoreBefore: d.info.ScoreBefore,
			ScoreAfter:  d.info.ScoreAfter,
			WinnerTeam:  d.info.WinnerTeam,
		})
		for _, bn := range d.info.Bans {
			if !seenBan[bn] {
				seenBan[bn] = true
				ms.Bans = append(ms.Bans, bn)
			}
		}

		teamOf := make(map[string]string, len(d.players))
		for _, p := range d.players {
			teamOf[p.label] = p.team
			ps := getPlayer(p.label)
			ps.RoundsPlayed++
			if ps.Team == "" && p.team != "" {
				ps.Team = p.team
			}
			if p.operator != "" && !seenOps[p.label][p.operator] {
				seenOps[p.label][p.operator] = true
				ps.Operators = append(ps.Operators, p.operator)
			}
		}

		rs := d.info.Summary
		if rs == nil {
			rs = &roundSummary{}
		}
		ms.Rounds = append(ms.Rounds, matchRoundSummary{
			Round:           d.roundNum,
			Dir:             d.dirName,
			DurationSeconds: d.info.DurationSeconds,
			ScoreBefore:     d.info.ScoreBefore,
			ScoreAfter:      d.info.ScoreAfter,
			WinnerTeam:      d.info.WinnerTeam,
			Kills:           rs.Kills,
			Headshots:       rs.Headshots,
			Suicides:        rs.Suicides,
			TeamKills:       rs.TeamKills,
			Downs:           rs.Downs,
			Revives:         rs.Revives,
			DefuserPlanted:  rs.DefuserPlanted,
			DefuserDisabled: rs.DefuserDisabled,
			OpeningKill:     rs.OpeningKill,
		})

		if rs.OpeningKill != nil {
			if ps := getPlayer(rs.OpeningKill.Player); ps != nil {
				ps.OpeningKills++
			}
			if ps := getPlayer(rs.OpeningKill.Target); ps != nil {
				ps.OpeningDeaths++
			}
		}

		// Track last downer per victim for derived assists when HUD MatchAssists is absent.
		lastDowner := map[string]string{}
		diedEvent := map[string]bool{}
		for _, e := range d.events {
			switch e.kind {
			case "dbno":
				if e.player != "" {
					if ps := getPlayer(e.player); ps != nil {
						ps.Downs++
					}
					if e.target != "" {
						lastDowner[e.target] = e.player
					}
				}
			case "revive":
				if ps := getPlayer(e.player); ps != nil {
					ps.Revives++
				}
				if e.target != "" {
					delete(lastDowner, e.target)
				}
			case "death":
				if ps := getPlayer(e.player); ps != nil {
					ps.Deaths++
					diedEvent[e.player] = true
				}
			case "kill":
				if e.player != "" && e.player == e.target {
					if ps := getPlayer(e.player); ps != nil {
						ps.Suicides++
					}
					continue
				}
				if e.player != "" && e.target != "" && teamOf[e.player] != "" && teamOf[e.player] == teamOf[e.target] {
					if ps := getPlayer(e.player); ps != nil {
						ps.TeamKills++
					}
					continue
				}
				if ps := getPlayer(e.player); ps != nil {
					ps.Kills++
					if e.headshot == "true" {
						ps.Headshots++
					}
				}
				if !d.hasHUDAssists && e.target != "" {
					if dn := lastDowner[e.target]; dn != "" && dn != e.player && dn != e.target {
						if ps := getPlayer(dn); ps != nil {
							ps.Assists++
						}
					}
				}
			case "defuser":
				switch e.target {
				case "planted":
					if ps := getPlayer(e.player); ps != nil {
						ps.Plants++
					}
				case "disabled":
					if ps := getPlayer(e.player); ps != nil {
						ps.Defuses++
					}
				}
			}
		}
		// Fallback deaths if a round had kill events without PlayerLifeState death events.
		for _, e := range d.events {
			if e.kind == "kill" && e.target != "" && !diedEvent[e.target] {
				if ps := getPlayer(e.target); ps != nil {
					ps.Deaths++
					diedEvent[e.target] = true
				}
			}
		}
		if d.hasHUDAssists {
			for label, delta := range d.hudAssists {
				if delta > 0 {
					if ps := getPlayer(label); ps != nil {
						ps.Assists += delta
					}
				}
			}
		}
	}

	labels := make([]string, 0, len(players))
	for l := range players {
		labels = append(labels, l)
	}
	sort.Slice(labels, func(i, j int) bool { return playerLabelLess(labels[i], labels[j]) })
	for _, l := range labels {
		ps := players[l]
		if ps.Kills > 0 {
			ps.HeadshotPct = math.Round(1000*float64(ps.Headshots)/float64(ps.Kills)) / 10
		}
		if ps.Deaths > 0 {
			ps.KD = math.Round(100*float64(ps.Kills)/float64(ps.Deaths)) / 100
		} else {
			ps.KD = float64(ps.Kills)
		}
		ms.Players = append(ms.Players, *ps)
	}
	return ms
}

func writeMatchSummary(dir string, ms matchSummary) error {
	var js strings.Builder
	enc := json.NewEncoder(&js)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(ms); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "match.json"), []byte(js.String()), 0o644)
}
