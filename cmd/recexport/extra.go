package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"

	"github.com/SorrowXXX/r6-rec-reverse/format"
)

// Only identifiers of the game content are written (weapon, gadget, sound, map…).
// An entity reference or an account never is.

type healthRow struct {
	t           float64
	label       string
	health, max int
	state       string
}

type timerRow struct {
	t       float64
	seconds int
}

type spectateRow struct {
	t              float64
	player, target string
}

type objectRow struct {
	t          float64
	end        string // "" = still there at the end of the recording
	label      string
	typeID     uint64
	kind, name string
	owner      string // last owner read in the file, see owners.csv
	width      float64
}

type soundRow struct {
	t        float64
	end      string // "" = no end in the file
	id       string // "" = not a content id
	category uint32
	player   string
	xyz      []string // "" if the game gave no position
}

// maxContentID: the ids of the game content seen in 126 rounds are below 2^41.
// Some sound fields hold larger values, whose meaning is unknown.
const maxContentID = 1 << 41

// contentID writes an id of the game content. The references of the entities
// created during the game are 0xF0xxxxxx: they are never written.
func contentID(v uint64) string {
	if v == 0 || v >= maxContentID || v>>24 == 0xF0 {
		return ""
	}
	return strconv.FormatUint(v, 10)
}

var versionRe = regexp.MustCompile(`^Y\d{1,2}S\d_[A-Za-z]+\d*$`)

// settings adds the match fields of the header that identify nobody.
func (b *builder) settings() {
	in, c, h := &b.info, b.info.Confidence, b.r.Header
	if v := h.GameVersion(); versionRe.MatchString(v) {
		in.GameVersion = v
		c["game_version"] = probable
	}
	num := func(key, name string) *uint64 {
		v, err := strconv.ParseUint(h.Get(key), 10, 64)
		if err != nil || v >= maxContentID {
			return nil
		}
		c[name] = probable
		return &v
	}
	in.GameBuild = num("code", "game_build")
	in.MapID = num("worldid", "map_id")
	in.ModeID = num("gamemodeid", "mode_id")
	in.PlaylistCategory = num("playlistcategory", "playlist_category")
	in.RoundsPerMatch = num("roundspermatch", "rounds_per_match")
	in.OvertimeRounds = num("roundspermatchovertime", "rounds_per_match_overtime")
	in.OvertimeRound = num("overtimeroundnumber", "overtime_round")
	in.MatchResult = num("matchresult", "match_result")
	for _, p := range h.Pairs {
		if p.Key != "gmsetting" {
			continue
		}
		if v, err := strconv.ParseUint(p.Value, 10, 64); err == nil && v < maxContentID {
			in.Settings = append(in.Settings, v)
			c["settings"] = probable
		}
	}
	a0, ok0 := b.headerInt("teamscore0")
	a1, ok1 := b.headerInt("teamscore1")
	if !ok0 || !ok1 {
		b.warn("score after the round not found")
		return
	}
	in.ScoreAfter = &score{a0, a1}
	c["score_after"] = probable
	// Exactly one team gains one point (126 of 126 rounds).
	if s := in.ScoreBefore; s != nil {
		w := -1
		switch [2]int{a0 - s.Team0, a1 - s.Team1} {
		case [2]int{1, 0}:
			w = 0
		case [2]int{0, 1}:
			w = 1
		}
		if w < 0 {
			b.warn("the scores do not say who won the round")
			return
		}
		in.WinnerTeam = &w
		c["winner_team"] = probable
	}
}

// phaseDuration returns the duration of a phase in seconds. The duration can be
// in another message, less than 0.5 s away; nil if there is none.
func (b *builder) phaseDuration(w format.WorldEvent, all []format.WorldEvent) *float64 {
	ms := w.DurationMs
	if !w.HasDuration {
		best := sameEvent
		for _, x := range all {
			if d := math.Abs(b.delay(w.Tick, x.Tick)); x.HasDuration && !x.HasPhase && d <= best {
				best, ms = d, x.DurationMs
			}
		}
	}
	if ms == 0 {
		return nil
	}
	s := float64(ms) / 1000
	return &s
}

func (b *builder) timer() {
	for _, a := range format.NewClock(b.ops).Anchors {
		if t, ok := b.seconds(a.Tick); ok {
			b.timers = append(b.timers, timerRow{t, a.Seconds})
		}
	}
	if len(b.timers) == 0 {
		b.warn("no displayed timer found")
		return
	}
	b.info.Confidence["timer.seconds"] = probable // H-113
}

// health adds the health series of one life object.
func (b *builder) health(p *player, samples []format.LifeSample) {
	for _, s := range samples {
		if t, ok := b.seconds(s.Tick); ok {
			b.healths = append(b.healths, healthRow{t, p.label, s.Health, s.MaxHealth, format.LifeStateName(s.State)})
		}
	}
	if len(samples) > 0 {
		b.info.Confidence["health.health"] = probable    // H-102
		b.info.Confidence["health.state"] = b.conf(true) // H-321
	}
}

// spectating adds who a dead player watches (H-333).
func (b *builder) spectating() {
	last := map[uint64]string{}
	for _, e := range b.ctrl {
		label := b.labelOf(e.AccountID)
		if !e.HasSpectated() || e.Tick < 0 || label == "" {
			continue
		}
		target := b.labelOf(e.SpectatedAccount)
		if target == last[e.AccountID] {
			continue
		}
		last[e.AccountID] = target
		if t, ok := b.seconds(e.Tick); ok {
			b.spectates = append(b.spectates, spectateRow{t, label, target})
		}
	}
	if len(b.spectates) > 0 {
		b.info.Confidence["spectating"] = b.conf(true)
	}
}

// objects reads the entities: loadout of the players, then one row per object.
// The entities of the map have no archetype and are left out.
func (b *builder) objects() {
	byPawn := map[uint64]*player{}
	for _, p := range b.players {
		if p.pawn != 0 {
			byPawn[p.pawn] = p
		}
	}
	b.refs = map[uint64]bool{}
	spawns := format.EntitySpawns(b.r.Data, b.f)
	// A weapon on the ground has the same type as the weapon in hand.
	weapons := map[uint64]bool{}
	for _, s := range spawns {
		if s.Attached && s.Class == format.ClassWeapon {
			weapons[s.ArchetypeUID] = true
		}
	}
	for _, s := range spawns {
		b.refs[s.Ref] = true
		if p := byPawn[s.Ref]; p != nil {
			if s.Slots != nil {
				p.loadout = [4]string{
					contentID(s.Slots[format.SlotPrimaryWeapon]), contentID(s.Slots[format.SlotSecondaryWeapon]),
					contentID(s.Slots[format.SlotPrimaryGadget]), contentID(s.Slots[format.SlotSecondaryGadget]),
				}
				b.info.Confidence["players.loadout"] = probable // slot names H-101
			}
			continue
		}
		if contentID(s.ArchetypeUID) == "" {
			continue
		}
		t, ok := b.seconds(s.Tick)
		if !ok {
			continue
		}
		o := objectRow{t: t, label: fmt.Sprintf("O%d", len(b.objectRows)+1), typeID: s.ArchetypeUID}
		o.kind, o.name = objectKind(s, weapons)
		o.width = format.BarricadeArchetypeWidths[s.ArchetypeUID]
		if s.Removed {
			if e, ok := b.seconds(s.EndTick); ok {
				o.end = num(e)
			}
		}
		b.objectRows = append(b.objectRows, o)
	}
	if len(b.objectRows) == 0 {
		b.warn("no object found")
		return
	}
	b.info.Confidence["objects.type_id"] = b.conf(true) // H-210
	b.info.Confidence["objects.kind"] = probable
	b.info.Confidence["objects.name"] = probable // contributed tables
	noLoadout := 0
	for _, p := range b.players {
		if p.pawn != 0 && p.loadout == [4]string{} {
			noLoadout++
		}
	}
	if noLoadout > 0 {
		b.warn("%d players have no readable loadout", noLoadout)
	}
}

// gadgetKills names the weapon ids of kills made by a gadget. The ids come from
// the kills, and the names were confirmed by a player who knows the game: one
// operator each, or two for the canister (the player who shoots it gets the kill).
var gadgetKills = map[uint64]string{
	201523838452: "Volcan Canister",
	133651069300: "Entry Denial Device",
	133651069360: "Remote Gas Grenade",
	371820933471: "Razorbloom Shell",
	133651069408: "KS79 LIFELINE",
}

// userKinds gives a kind to types confirmed by a player who knows the game.
// loot: 209 of 210 appear within 1 s of a death, only with Solid Snake.
// phone: 120 in 33 rounds, nearest player always a defender, only with Dokkaebi.
var userKinds = map[uint64]string{
	435324831830: "loot",
	319577383929: "phone",
}

// objectKind names the family of an object. The catalogs of types come first, then
// the components: a drone also has the component of the thrown objects.
func objectKind(s format.EntitySpawn, weapons map[uint64]bool) (kind, name string) {
	uid := s.ArchetypeUID
	if uid == format.DefuserArchetype {
		return "defuser", ""
	}
	if format.ReinforcementArchetypes[uid] {
		return "reinforcement", ""
	}
	if _, ok := format.BarricadeArchetypeWidths[uid]; ok {
		return "barricade", ""
	}
	name = format.GadgetArchetypes[uid].Name
	if k := userKinds[uid]; k != "" && !s.Attached {
		return k, name
	}
	has := func(c uint32) bool { return slices.Contains(s.Components, c) }
	switch {
	case has(format.CompDriven):
		kind = "drone"
	case has(format.ClassPlayer):
		kind = "character"
	case has(format.CompObservable):
		kind = "camera"
	case has(format.CompThrown):
		kind = "thrown"
	case has(format.CompPlaced):
		kind = "gadget"
	case !s.Attached && weapons[uid]:
		kind = "dropped_weapon"
	case s.Class == format.ClassWeapon:
		kind = "weapon"
	case has(format.CompHeld):
		kind = "held_item"
	case name != "":
		kind = "gadget"
	}
	return kind, name
}

// sounds adds the start and the end of each sound (H-331, H-330).
func (b *builder) sounds() {
	sc := b.f.Section(format.SoundChannel)
	if sc == nil {
		b.warn("no sound list in this file")
		return
	}
	byPawn := map[uint64]string{}
	for _, p := range b.players {
		if p.pawn != 0 {
			byPawn[p.pawn] = p.label
		}
	}
	type key struct {
		obj    uint64
		a, seq uint16
	}
	open := map[key]int{}
	// The position comes from list 1 (H-336). The X/Y of list 0 are not usable:
	// in Y11S3 these bytes hold leftover memory of the recording computer.
	where := map[uint64][]string{}
	codeVer, _ := strconv.Atoi(b.r.Header.Get("code"))
	unreadable := 0
	for _, en := range sc.Entries {
		if en.Len == 0 {
			continue
		}
		fr, err := format.DecodeSoundChannelVersioned(b.r.Data[en.Off:en.Off+en.Len], codeVer)
		if err != nil {
			unreadable++
			continue
		}
		t, ok := b.seconds(en.Tick)
		if !ok {
			continue
		}
		for _, p := range fr.Positions {
			where[p.SoundObj] = toVec(p.Pos).place()
		}
		for _, e := range fr.Events {
			who := byPawn[e.SoundObj]
			if who == "" {
				who = byPawn[e.CarrierRef]
			}
			open[key{e.SoundObj, e.KeyA, e.Seq}] = len(b.soundRows)
			row := soundRow{t: t, category: e.Category, player: who, xyz: where[e.SoundObj]}
			if row.xyz == nil {
				row.xyz = []string{"", "", ""}
			}
			if !b.refs[e.SoundUID] {
				row.id = contentID(e.SoundUID)
			}
			b.soundRows = append(b.soundRows, row)
		}
		for _, s := range fr.Stops {
			k := key{s.SoundObj, s.KeyA, s.Seq}
			if i, ok := open[k]; ok {
				b.soundRows[i].end = num(t)
				delete(open, k)
			}
		}
	}
	if unreadable > 0 {
		b.warn("%d parts of the sound list are not readable: sounds can be missing", unreadable)
	}
	if len(b.soundRows) > 0 {
		b.info.Confidence["sounds.t_end"] = b.conf(true) // H-330
		b.info.Confidence["sounds.sound_id"] = probable  // H-331
		b.info.Confidence["sounds.category"] = probable
		b.info.Confidence["sounds.player"] = probable
		b.info.Confidence["sounds.xyz"] = probable // H-336
	}
}

// extraTables returns the CSV files written next to players, positions and events.
func (r *round) extraTables() map[string][][]string {
	health := [][]string{{"t", "player", "health", "max_health", "state"}}
	positive := func(v int) string {
		if v < 0 {
			return ""
		}
		return strconv.Itoa(v)
	}
	for _, h := range r.healths {
		health = append(health, []string{num(h.t), h.label, positive(h.health), positive(h.max), h.state})
	}
	timer := [][]string{{"t", "seconds"}}
	for _, x := range r.timers {
		timer = append(timer, []string{num(x.t), strconv.Itoa(x.seconds)})
	}
	spect := [][]string{{"t", "player", "target"}}
	for _, s := range r.spectates {
		spect = append(spect, []string{num(s.t), s.player, s.target})
	}
	objs := [][]string{{"t", "t_end", "object", "type_id", "kind", "name", "owner", "width"}}
	for _, o := range r.objectRows {
		width := ""
		if o.width > 0 {
			width = num(o.width)
		}
		objs = append(objs, []string{num(o.t), o.end, o.label, strconv.FormatUint(o.typeID, 10), o.kind, o.name, o.owner, width})
	}
	snd := [][]string{{"t", "t_end", "sound_id", "category", "player", "x", "y", "z"}}
	for _, s := range r.soundRows {
		snd = append(snd, append([]string{num(s.t), s.end, s.id, strconv.FormatUint(uint64(s.category), 10), s.player}, s.xyz...))
	}
	out := map[string][][]string{"health.csv": health, "timer.csv": timer, "spectating.csv": spect, "objects.csv": objs, "sounds.csv": snd}
	for name, h := range worldHeaders {
		out[name] = append([][]string{h}, r.worldRows[name]...)
	}
	return out
}
