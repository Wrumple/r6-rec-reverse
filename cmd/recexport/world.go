package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/SorrowXXX/r6-rec-reverse/format"
)

// World tables: objects in the world, shots, holes, effects, pings, ammunition,
// posture. All of it is probable in the registry.

type vec [3]float64

func toVec(p [3]float32) vec { return vec{float64(p[0]), float64(p[1]), float64(p[2])} }

func (v vec) cells() []string {
	return []string{num(roundTo(v[0], 100)), num(roundTo(v[1], 100)), num(roundTo(v[2], 100))}
}

// place is the position, empty for the point where unused objects wait.
func (v vec) place() []string {
	if v[2] < reserveZ {
		return []string{"", "", ""}
	}
	return v.cells()
}

func (v vec) dist(w vec) float64 {
	return math.Sqrt((v[0]-w[0])*(v[0]-w[0]) + (v[1]-w[1])*(v[1]-w[1]) + (v[2]-w[2])*(v[2]-w[2]))
}

// rotate applies a quaternion (x, y, z, w).
func rotate(q [4]float32, p [3]float32) vec {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	a, b, c := float64(p[0]), float64(p[1]), float64(p[2])
	tx, ty, tz := 2*(y*c-z*b), 2*(z*a-x*c), 2*(x*b-y*a)
	return vec{a + w*tx + y*tz - z*ty, b + w*ty + z*tx - x*tz, c + w*tz + x*ty - y*tx}
}

// yawX is the direction of the local +X axis (the width of walls and barricades).
func yawX(q [4]float32) float64 {
	v := rotate(q, [3]float32{1, 0, 0})
	return roundTo(math.Atan2(v[1], v[0])*180/math.Pi, 10)
}

const (
	// Objects that are not in play wait at (0, 0, -100) or below. An attached
	// object has a position relative to what carries it, near (0, 0, 0).
	reserveZ = -50
	// Identical trace updates of a weapon can repeat across frames; 40 ms
	// deduplicates repeats while preserving high-RPM fire (up to ~1300 RPM -> 46 ms)
	// and distinct pellets of a shotgun burst within the same packet.
	sameShot = 0.04
	// The origin of a shot is at the eyes: 1.3 m from the player position
	// (median), less than 2.2 m in 99.9 % of 14 088 Y11S3 shots.
	shooterRadius = 2.5
	// The first second carries the original damage of the map.
	originalDamage = 1.0
)

// Object states.
const (
	inReserve = "reserve"
	isHeld    = "attached"
	inWorld   = "world"
	isBroken  = "broken"
)

type rayKey struct {
	origin [3]float32
	dir    [3]float32
	distM  float32
}

// playerLabelLess compares player labels deterministically by numeric player ID
// ("P2" < "P10"), falling back to lexicographical order.
func playerLabelLess(a, b string) bool {
	if strings.HasPrefix(a, "P") && strings.HasPrefix(b, "P") {
		na, errA := strconv.Atoi(a[1:])
		nb, errB := strconv.Atoi(b[1:])
		if errA == nil && errB == nil {
			return na < nb
		}
	}
	return a < b
}

// entity is an entity during the walk.
type entity struct {
	label    string // objects.csv, "" for the entities of the map
	uid      uint64
	class    uint32
	base     format.SpawnHeader
	free     bool // created without a parent: its positions are world positions
	held     bool
	broken   bool
	pos      vec
	hasPos   bool
	quat     [4]float32
	placed   string
	word     int
	lastRays map[rayKey]float64
	row      []string // last state, position included
	key      string   // state and placed of the last row written
	bin      int
	pending  bool
	owner    string
	panel    string  // panels.csv, for the entities of the map
	from     float64 // creation and removal times
	to       float64
}

func (e *entity) state() string {
	switch {
	case e.broken:
		return isBroken
	case e.held:
		return isHeld
	case !e.hasPos || e.pos[2] < reserveZ:
		return inReserve
	}
	return inWorld
}

// isPanelRemoved reports the update that removes a whole barricade: a single 0xFE group.
func isPanelRemoved(p []byte) bool {
	fe := []byte{1, 0, 0, 0, 0xFE}
	if len(p) == 10 && (p[4] == 0x20 || p[4] == 0x40) {
		return bytes.Equal(p[5:], fe)
	}
	return len(p) == 13 && (p[4] == 0xA0 || p[4] == 0xC0) && p[5] == 8 && bytes.Equal(p[8:], fe)
}

func (b *builder) world(hz float64) {
	byPawn := map[uint64]*player{}
	for _, p := range b.players {
		if p.pawn != 0 {
			byPawn[p.pawn] = p
		}
	}
	deadAt := map[string]float64{}
	for _, e := range b.events {
		if e.kind == "death" {
			deadAt[e.player] = e.t
		}
	}
	add := func(name string, row ...string) { b.table(name, row) }
	// The updates of an object hold the account of the player who placed, threw or
	// drives it. Its place depends on the components. Without the defuser, it changed
	// for 7 objects in 126 rounds: 4 drones captured by Mozzie, with a Pest less than
	// 1 m away, and 3 Banshees taken by Brava.
	var firstByte [256]bool
	for _, p := range b.players {
		if p.account != 0 {
			firstByte[byte(p.account)] = true
		}
	}
	findOwner := func(pay []byte) string {
		for k := 5; k+8 <= len(pay); k++ {
			if firstByte[pay[k]] {
				if v := binary.LittleEndian.Uint64(pay[k:]); v != 0 && b.labelOf(v) != "" {
					return b.labelOf(v)
				}
			}
		}
		return ""
	}
	// panelOf labels a fixed part of the map and writes it once.
	panels := 0
	panelOf := func(e *entity) string {
		if e.panel == "" {
			panels++
			// Not "M1": a team can have a name such as M1.
			e.panel = fmt.Sprintf("MAP%d", panels)
			n := rotate(e.base.Quat, [3]float32{0, 1, 0})
			add("panels.csv", append(append([]string{e.panel}, toVec(e.base.Pos).cells()...), num(roundTo(n[0], 1000)), num(roundTo(n[1], 1000)), num(roundTo(n[2], 1000)))...)
		}
		return e.panel
	}
	live := map[uint64]*entity{}
	history := map[uint64][]*entity{} // a reference can be used again
	var all []*entity
	playerPos := map[string]vec{}
	type postureKey struct {
		stance string
		lean   int
		ads    bool
		gait   string
		loco   string
	}
	posture := map[string]postureKey{}
	postureSeen := map[string]bool{}
	actions := map[string][]string{}
	type disableSample struct {
		t      float64
		player string
	}
	var disables []disableSample
	created := 0

	flush := func(e *entity) {
		if e.pending {
			add("object_states.csv", e.row...)
			e.pending = false
		}
	}
	// track writes a row at each change of state, and at most hz rows per second
	// for a move.
	track := func(e *entity, t float64) {
		if e.label == "" || !e.free {
			return
		}
		st := e.state()
		key := st + e.placed
		if e.key == "" && st != inWorld {
			return // never in the world yet
		}
		xyz, yaw := []string{"", "", ""}, ""
		if st == inWorld || st == isBroken && e.hasPos {
			xyz, yaw = e.pos.cells(), num(yawX(e.quat))
		}
		row := append([]string{num(t), e.label, st, e.placed}, append(xyz, yaw)...)
		bin := int(t * hz)
		if e.pending && (key != e.key || hz == 0 || bin != e.bin) {
			flush(e)
		}
		if key != e.key {
			e.key = key
			add("object_states.csv", row...)
			e.row, e.bin = row, bin
			return
		}
		if e.row != nil && slices.Equal(row[2:], e.row[2:]) {
			return
		}
		e.row, e.bin, e.pending = row, bin, true
	}

	format.WalkEntities(b.r.Data, b.f, func(r format.EntityRecord) {
		t, ok := b.seconds(r.Tick)
		if !ok {
			return
		}
		e := live[r.Ref]
		switch r.Kind {
		case 0x61, 0x62:
			h, ok := format.DecodeSpawnHeader(r.Payload, 0)
			if !ok {
				return
			}
			e = &entity{uid: h.ArchetypeUID, base: h, free: r.Payload[44] == 0, word: -1, from: t, to: math.Inf(1)}
			if n := len(h.Components); n > 0 {
				e.class = h.Components[n-1]
			}
			if h.HasQuat {
				e.quat = h.Quat
			}
			e.pos, e.hasPos = toVec(h.Pos), h.HasPos && h.Pos != [3]float32{}
			live[r.Ref] = e
			history[r.Ref] = append(history[r.Ref], e)
			all = append(all, e)
			if p := byPawn[r.Ref]; p != nil {
				playerPos[p.label] = e.pos
				return
			}
			if contentID(e.uid) != "" {
				// Same order as objects().
				created++
				e.label = fmt.Sprintf("O%d", created)
			}
			track(e, t)
			return
		case 0x63:
			if e != nil {
				flush(e)
				e.to = t
				delete(live, r.Ref)
			}
			return
		}
		if r.Kind != 0x60 || len(r.Payload) < 6 || e == nil {
			return
		}
		x, okX := format.DecodeEntityTransform(r.Payload)
		if p := byPawn[r.Ref]; p != nil {
			if okX && x.HasPos {
				playerPos[p.label] = toVec(x.Pos)
			}
			if a, ok := format.FindActorPosture(r.Payload); ok {
				pk := postureKey{stanceName(a.Stance), a.Lean, a.ADSBlend > 0.5, a.GaitName(), a.LocoName()}
				if !postureSeen[p.label] || posture[p.label] != pk {
					postureSeen[p.label] = true
					posture[p.label] = pk
					add("posture.csv", num(t), p.label, pk.stance, strconv.Itoa(pk.lean), strconv.FormatBool(pk.ads), pk.gait, pk.loco)
				}
			}
			if blob, _, ok := format.DetectAnimBlob(r.Payload); ok {
				if a, ok := format.DecodePlayerActions(blob); ok {
					if a.Disabling() {
						disables = append(disables, disableSample{t: t, player: p.label})
					}
					row := actionRow(p.label, a)
					if prev, seen := actions[p.label]; !seen || !slices.Equal(prev, row) {
						actions[p.label] = row
						add("actions.csv", append([]string{num(t)}, row...)...)
					}
				}
			}
			return
		}
		if okX {
			if x.Attach {
				e.held = true
			} else if x.Detach {
				e.held = false
			}
			if x.HasQuat {
				e.quat = x.Quat
			}
			if x.HasPos && !e.held && x.Pos != [3]float32{} {
				e.pos, e.hasPos = toVec(x.Pos), true
			}
			if x.HasFlag {
				e.placed = strconv.FormatBool(x.Flag == 1)
			}
			if e.uid == 0 && x.HasWord && int(x.Word) != e.word {
				e.word = int(x.Word)
				add("map_states.csv", append(append([]string{num(t)}, toVec(e.base.Pos).cells()...), num(yawX(e.base.Quat)), strconv.Itoa(e.word), panelOf(e))...)
			}
		}
		_, barricade := format.BarricadeArchetypeWidths[e.uid]
		if barricade && t > originalDamage && isPanelRemoved(r.Payload) {
			e.broken = true
		}
		if e.label != "" && e.uid != format.DefuserArchetype {
			if l := findOwner(r.Payload); l != "" && l != e.owner {
				e.owner = l
				add("owners.csv", num(t), e.label, l)
			}
		}
		if e.class == format.ClassWeapon {
			for _, ray := range format.DecodeBulletRays(r.Payload) {
				o := toVec(ray.Origin)
				if o[2] < reserveZ {
					continue // a weapon that is not in play
				}
				rk := rayKey{origin: ray.Origin, dir: ray.Dir, distM: ray.DistM}
				if e.lastRays != nil {
					if prevT, seen := e.lastRays[rk]; seen && t-prevT < sameShot {
						continue
					}
					if len(e.lastRays) > 32 {
						for k, pt := range e.lastRays {
							if t-pt >= sameShot {
								delete(e.lastRays, k)
							}
						}
					}
				} else {
					e.lastRays = map[rayKey]float64{}
				}
				e.lastRays[rk] = t
				end := o
				for i := range end {
					end[i] += float64(ray.DistM) * float64(ray.Dir[i])
				}
				who, best := "", shooterRadius
				for _, pl := range b.players {
					p, okPos := playerPos[pl.label]
					if !okPos {
						continue
					}
					if d, dead := deadAt[pl.label]; dead && t > d+0.3 {
						continue
					}
					d := o.dist(p)
					if d < best || (d == best && d < shooterRadius && (who == "" || playerLabelLess(pl.label, who))) {
						who, best = pl.label, d
					}
				}
				add("shots.csv", append(append([]string{num(t), who, e.label}, o.cells()...), end.cells()...)...)
			}
		}
		if t > originalDamage {
			on := ""
			switch {
			case e.uid == 0:
				on = "map"
			case barricade:
				on = "barricade"
			case format.ReinforcementArchetypes[e.uid]:
				on = "reinforcement"
			}
			if on != "" {
				// The positions are local to the entity (H-402).
				q, at := e.quat, e.pos
				if e.uid == 0 {
					q, at = e.base.Quat, toVec(e.base.Pos)
				}
				hs, _ := format.DecodeRealBlastHoles(r.Payload)
				panel := ""
				if e.uid == 0 && len(hs) > 0 {
					panel = panelOf(e)
				}
				for _, h := range hs {
					p, d := rotate(q, h.Pos), rotate(q, h.Dir)
					for i := range p {
						p[i] += at[i]
					}
					add("holes.csv", append(append(append([]string{num(t)}, p.cells()...), d.cells()...), on, e.label, contentID(h.SrcUID), panel)...)
				}
			}
		}
		track(e, t)
	})
	for _, e := range all {
		flush(e)
		if e.owner != "" {
			i, _ := strconv.Atoi(e.label[1:])
			b.objectRows[i-1].owner = e.owner
		}
	}
	if len(disables) > 0 {
		for i := range b.events {
			ev := &b.events[i]
			if ev.kind == "defuser" && ev.target == "disabled" && ev.player == "" {
				bestD := sameEvent + 1.0
				bestP := ""
				for _, ds := range disables {
					if d := math.Abs(ds.t - ev.t); d <= sameEvent && d < bestD {
						bestD, bestP = d, ds.player
					}
				}
				if bestP != "" {
					ev.player = bestP
				}
			}
		}
	}
	b.watching(history, byPawn, deadAt)
}

func stanceName(s int) string {
	names := []string{"standing", "crouching", "prone", "rappel", "dbno"}
	if s < 0 || s >= len(names) {
		return ""
	}
	return names[s]
}

// watching adds the camera or drone a living player looks at (H-326).
func (b *builder) watching(history map[uint64][]*entity, byPawn map[uint64]*player, deadAt map[string]float64) {
	last := map[string][4]string{}
	seen := map[string]bool{}
	for _, c := range b.ctrl {
		l := b.labelOf(c.AccountID)
		if !c.HasObserved() || c.Tick < 0 || l == "" {
			continue
		}
		t, ok := b.seconds(c.Tick)
		if !ok {
			continue
		}
		var row [4]string
		if d, dead := deadAt[l]; byPawn[c.Observed] == nil && !(dead && t > d) {
			for _, e := range history[c.Observed] {
				if t < e.from-0.5 || t > e.to+0.5 {
					continue
				}
				row = [4]string{e.label, "", "", ""}
				if e.label == "" {
					copy(row[1:], toVec(e.base.Pos).cells())
				}
			}
		}
		if (!seen[l] && (row[0] != "" || row[1] != "")) || (seen[l] && row != last[l]) {
			seen[l] = true
			last[l] = row
			b.table("watching.csv", []string{num(t), l, row[0], row[1], row[2], row[3]})
		}
	}
}

// effectKinds names the effects whose asset matches a known event on Y11S1
// rounds. It is a deduction, not a name read in the file.
var effectKinds = map[uint64]string{
	0x2D0283DA:   "frag",
	0x9163F39F:   "stun",
	0x94C0C2C86:  "impact",
	0x64A0CF417:  "smoke",
	0x3409CC27C9: "fire",
	0x453DE44DE3: "gas",
	0x585C924FEE: "swarm",
	0x4449DADF5D: "laser",
}

func (b *builder) effects() {
	fx, unreadable := format.Effects(b.r.Data, b.f)
	if unreadable > 0 {
		b.warn("%d parts of the effect list are not readable: effects can be missing", unreadable)
	}
	for i, e := range fx {
		t, ok := b.seconds(e.Tick)
		if !ok {
			continue
		}
		end, xyz := "", []string{"", "", ""}
		if e.EndTick >= 0 {
			if s, ok := b.seconds(e.EndTick); ok {
				end = num(s)
			}
		}
		if e.HasPos {
			xyz = toVec(e.Pos).place()
		}
		label := fmt.Sprintf("E%d", i+1)
		b.table("effects.csv", append([]string{num(t), end, label, contentID(e.AssetID), effectKinds[e.AssetID]}, xyz...))
		for _, p := range e.Points {
			if t, ok := b.seconds(p.Tick); ok {
				b.table("effect_points.csv", append([]string{num(t), label}, toVec(p.Pos).cells()...))
			}
		}
	}
}

func (b *builder) pingsAndImpacts() {
	byPawn := map[uint64]string{}
	for _, p := range b.players {
		if p.pawn != 0 {
			byPawn[p.pawn] = p.label
		}
	}
	bad := 0
	if s := b.f.Section(format.MarkerChannel); s != nil {
		type key struct {
			owner uint64
			pos   [3]float32
		}
		seen := map[key]bool{}
		for _, en := range s.Entries {
			if en.Len == 0 {
				continue
			}
			m, err := format.DecodeMarkerChannel(b.r.Data[en.Off : en.Off+en.Len])
			t, ok := b.seconds(en.Tick)
			if err != nil || !ok {
				bad++
				continue
			}
			for _, p := range m.Pings { // the list is sent again at each change
				if k := (key{p.OwnerID, p.Pos}); !p.Cleared && !seen[k] {
					seen[k] = true
					b.table("pings.csv", append([]string{num(t), b.labelOf(p.OwnerID), p.KindName()}, toVec(p.Pos).cells()...))
				}
			}
		}
	}
	if s := b.f.Section(format.DecalChannel); s != nil {
		for _, en := range s.Entries {
			if en.Len == 0 {
				continue
			}
			d, err := format.DecodeDecalChannel(b.r.Data[en.Off : en.Off+en.Len])
			t, ok := b.seconds(en.Tick)
			if err != nil || !ok {
				bad++
				continue
			}
			if t <= originalDamage {
				continue
			}
			for _, x := range d.Decals {
				b.table("impacts.csv", append(append([]string{num(t)}, toVec(x.Pos).cells()...), byPawn[x.SurfaceUID]))
			}
		}
	}
	if bad > 0 {
		b.warn("%d parts of the ping and impact lists are not readable", bad)
	}
}

func (b *builder) inventory() {
	account := map[uint64]uint64{}
	var order []uint64
	for i := range b.ops {
		if op := &b.ops[i]; op.IsSet() && op.Hash == format.PropAccountID && account[op.Obj] == 0 {
			account[op.Obj], _ = op.U64()
			order = append(order, op.Obj)
		}
	}
	count := func(v int) string {
		if v < 0 {
			return ""
		}
		return strconv.Itoa(v)
	}
	inv := format.Inventories(b.ops)
	slots := map[int]string{2: "primary_weapon", 3: "secondary_weapon", 4: "gadget_launcher"}
	found := 0
	for _, vm := range order {
		l := b.labelOf(account[vm])
		v, ok := inv[vm]
		if !ok || l == "" {
			continue
		}
		found++
		for _, s := range v.Stocks {
			if t, ok := b.seconds(s.Tick); ok {
				b.table("inventory.csv", []string{num(t), l, s.Slot, count(s.Count), count(s.Reserve), count(s.Max)})
			}
		}
		for _, r := range v.Reloads {
			t0, ok0 := b.seconds(r.StartTick)
			if !ok0 {
				continue
			}
			end := ""
			if r.EndTick >= 0 {
				t1, ok1 := b.seconds(r.EndTick)
				if !ok1 {
					continue
				}
				end = num(t1)
			}
			b.table("reloads.csv", []string{num(t0), end, l, r.Slot})
		}
		for _, e := range v.Equipped {
			if t, ok := b.seconds(e.Tick); ok {
				b.table("equipped.csv", []string{num(t), l, slots[e.Slot], strconv.Itoa(e.Slot)})
			}
		}
	}
	if found == 0 {
		b.warn("no ammunition found")
	}
}

// worldHeaders lists the tables of this file. Each one is written even if empty.
var worldHeaders = map[string][]string{
	"object_states.csv": {"t", "object", "state", "placed", "x", "y", "z", "yaw"},
	"shots.csv":         {"t", "player", "weapon_object", "x", "y", "z", "end_x", "end_y", "end_z"},
	"holes.csv":         {"t", "x", "y", "z", "dir_x", "dir_y", "dir_z", "on", "object", "source_id", "panel"},
	"owners.csv":        {"t", "object", "player"},
	"panels.csv":        {"panel", "x", "y", "z", "normal_x", "normal_y", "normal_z"},
	"map_states.csv":    {"t", "x", "y", "z", "yaw", "state", "panel"},
	"posture.csv":       {"t", "player", "stance", "lean", "ads", "gait", "movement"},
	"actions.csv":       {"t", "player", "action", "phase", "item_id", "item", "reload_phase", "swap_phase", "rappel_phase", "observation_phase", "pickup_id", "pickup"},
	"watching.csv":      {"t", "player", "object", "x", "y", "z"},
	"effects.csv":       {"t", "t_end", "effect", "effect_id", "kind", "x", "y", "z"},
	"effect_points.csv": {"t", "effect", "x", "y", "z"},
	"pings.csv":         {"t", "player", "kind", "x", "y", "z"},
	"impacts.csv":       {"t", "x", "y", "z", "player_hit"},
	"inventory.csv":     {"t", "player", "slot", "count", "reserve", "max"},
	"reloads.csv":       {"t", "t_end", "player", "slot"},
	"equipped.csv":      {"t", "player", "slot", "slot_code"},
}

// table adds a row to a table of worldHeaders.
func (b *builder) table(name string, row []string) {
	if b.worldRows == nil {
		b.worldRows = map[string][][]string{}
	}
	b.worldRows[name] = append(b.worldRows[name], row)
}

func (b *builder) worldConfidence() {
	type timedRow struct {
		t   float64
		row []string
	}
	for name := range worldHeaders {
		rows := b.worldRows[name]
		if worldHeaders[name][0] == "t" && len(rows) > 1 {
			buf := make([]timedRow, len(rows))
			for i, r := range rows {
				t, _ := strconv.ParseFloat(r[0], 64)
				buf[i] = timedRow{t: t, row: r}
			}
			sort.SliceStable(buf, func(i, j int) bool { return buf[i].t < buf[j].t })
			for i := range buf {
				rows[i] = buf[i].row
			}
		}
		if len(rows) > 0 {
			b.info.Confidence[name[:len(name)-len(".csv")]] = probable
		}
	}
}

// actionRow is one actions.csv row without the time: what the player is doing
// with an item (H-420, H-422, H-447), named through format.ItemNames (H-448),
// plus enriched reload, weapon swap, rappel, observation, and pickup columns
// appended after the original 6 columns for backward compatibility.
func actionRow(player string, a format.PlayerActions) []string {
	action := map[uint32]string{0: "none", 1: "throw", 7: "drone", 8: "deploy", 11: "ability"}[a.ItemCategory]
	if action == "" {
		action = strconv.Itoa(int(a.ItemCategory))
	}
	phase := map[uint32]string{0: "", 1: "take_out", 2: "hold", 3: "release", 12: "placing", 13: "put_away"}[a.ItemPhase]
	if phase == "" && a.ItemPhase != 0 {
		phase = strconv.Itoa(int(a.ItemPhase))
	}
	id := ""
	if a.ItemID != 0 {
		id = strconv.Itoa(int(a.ItemID))
	}
	reload := map[uint32]string{0: "", 1: "empty", 2: "partial", 3: "shell", 5: "shell_end"}[a.ReloadPhase]
	if reload == "" && a.ReloadPhase != 0 {
		reload = strconv.Itoa(int(a.ReloadPhase))
	}
	swap := map[uint32]string{0: "", 1: "put_away", 2: "draw"}[a.SwapPhase]
	if swap == "" && a.SwapPhase != 0 {
		swap = strconv.Itoa(int(a.SwapPhase))
	}
	rappel := ""
	switch a.RappelPhase {
	case 0, 9:
	case 1:
		rappel = "still"
	case 3:
		rappel = "moving"
	default:
		rappel = strconv.Itoa(int(a.RappelPhase))
	}
	obs := map[uint32]string{0: "", 1: "raising", 2: "active", 3: "lowering"}[a.ObservationPhase]
	if obs == "" && a.ObservationPhase != 0 {
		obs = strconv.Itoa(int(a.ObservationPhase))
	}
	pickupID := ""
	if a.PickupID != 0 {
		pickupID = strconv.Itoa(int(a.PickupID))
	}
	return []string{player, action, phase, id, format.ItemNames[a.ItemID].Name, reload, swap, rappel, obs, pickupID, format.ItemNames[a.PickupID].Name}
}
