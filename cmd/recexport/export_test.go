package main

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/SorrowXXX/r6-rec-reverse/format"
	"github.com/SorrowXXX/r6-rec-reverse/internal/rectest"
	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

// Synthetic round. Frames are 4 ms apart.

type testPlayer struct {
	account  uint64
	name     string
	team     string
	alliance string
	role     string
	inHeader bool
}

func (p testPlayer) pawn() uint64 { return 0xF0000000 + p.account%1000 }
func (p testPlayer) vm() uint64   { return 0xA1000000 + p.account%1000 }
func (p testPlayer) life() uint64 { return 0xB2000000 + p.account%1000 }

var (
	alpha   = testPlayer{7711223344556601, "ZzAlphaSecret", "0", "3", "ASH", true}
	bravo   = testPlayer{7711223344556602, "ZzBravoSecret", "1", "4", "MIRA", true}
	noName  = testPlayer{7711223344556603, "", "1", "4", "DOC", true}
	missing = testPlayer{7711223344556604, "ZzMissingSecret", "", "", "", false}
	subst   = testPlayer{7711223344556605, "ZzSubstSecret", "0", "3", "ACE", true}
)

const (
	teamSecret  = "ZzTeamSecret"
	heroSecret  = "ZzHeroSecret"
	dateSecret  = "2031-07-19"
	recSecret   = "7711223344556699"
	matchSecret = "Match-2031-07-19_20-15-33-4242"
	dirSecret   = "ZzFolderSecret"
	ak12        = 1366019220 // a weapon of format.Weapons
)

func u32s(b []byte, v ...uint32) []byte {
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, x)
	}
	return b
}

func u64s(b []byte, v ...uint64) []byte {
	for _, x := range v {
		b = binary.LittleEndian.AppendUint64(b, x)
	}
	return b
}

type hudOp []byte

func set(obj uint64, hash uint32, val []byte) hudOp {
	b := u64s([]byte{format.OpSetObj}, obj)
	b = append(u32s(b, hash), byte(len(val)))
	return append(b, val...)
}

func ref(obj uint64, hash uint32, to uint64, class uint32) hudOp {
	b := u32s(u64s([]byte{format.OpRefObj}, obj), hash)
	return u32s(u64s(b, to), class)
}

// hud encodes ops on one HUD channel (0 = match, 1 = killfeed).
func hud(ch int, ops ...hudOp) []byte {
	lot := u32s(u64s([]byte{0x18}, 1), 0, uint32(len(ops)))
	for _, o := range ops {
		lot = append(lot, o...)
	}
	b := []byte{byte(ch + 1)}
	for i := 0; i < ch; i++ {
		b = u32s(b, 0)
	}
	return append(u32s(b, uint32(len(lot))), lot...)
}

func feed(slot uint64, killer, victim string, hs byte) []byte {
	o := 0xC3000000 + slot
	return hud(1,
		set(o, format.PropTickerIndex, u32s(nil, 0)),
		set(o, format.PropTickerLogType, u32s(nil, 1)),
		set(o, format.PropKillerName, []byte(killer)),
		set(o, format.PropVictimName, []byte(victim)),
		set(o, format.PropIsHeadshot, []byte{hs}))
}

func timelineY11S1(ks ...format.TimelineKillY11S1) []byte {
	b := u32s(nil, uint32(len(ks)))
	for _, k := range ks {
		b = u64s(u32s(b, k.Tick, k.Kind), k.Source, k.KillerID, k.VictimID, 0, 0, k.WeaponID)
		h := byte(0)
		if k.Headshot {
			h = 1
		}
		b = append(b, h)
	}
	return b
}

func move(pawn uint64, x, y, z float32) []byte {
	b := u64s([]byte{1, 0}, pawn)
	b = u32s(b, 4+18, 0xFE857360)
	b = append(b, 0x80, 0x01)
	return u32s(b, math.Float32bits(x), math.Float32bits(y), math.Float32bits(z), 0)
}

// spawn is the record of a player entity: the class hash is the last of the list.
func spawn(pawn uint64) []byte {
	// Component count, class, asset, then the loadout table (H-210).
	body := u32s(make([]byte, 49), 1, 0x8FC28A7A)
	body = u32s(u64s(body, 0x1122334455), 0, 4)
	for i, k := range []uint32{format.SlotPrimaryWeapon, format.SlotSecondaryWeapon, format.SlotPrimaryGadget, format.SlotSecondaryGadget} {
		body = u32s(u64s(body, uint64(5000000001+i)), k, 3)
	}
	body = append(body, make([]byte, 17)...)
	return append(u32s(u64s(nil, pawn), uint32(4+len(body)), 0xFE857361), body...)
}

// testMatchID is the match id of the next replays, none if empty.
var testMatchID string

// object is the record of an entity that is not a player.
func object(ref, uid uint64, components ...uint32) []byte {
	body := u32s(u32s(make([]byte, 49), uint32(len(components))), components...)
	body = append(u32s(u64s(body, uid), 0, 0), make([]byte, 17)...)
	return append(u32s(u64s(nil, ref), uint32(4+len(body)), 0xFE857361), body...)
}

const objRef = 0xE5123456

// update is an EntityChannel entry with one update record.
func update(ref uint64, body ...byte) []byte {
	b := u32s(u64s([]byte{1, 0}, ref), uint32(4+len(body)), 0xFE857360)
	return append(b, body...)
}

func floats(v ...float32) (b []byte) {
	for _, x := range v {
		b = u32s(b, math.Float32bits(x))
	}
	return b
}

// shot is a weapon update with one trace (50 B form).
func shot(o, dir [3]float32, dist float32) []byte {
	b := append([]byte{0x20, 0, 6, 0, 0}, floats(o[0], o[1], o[2], 1, dir[0], dir[1], dir[2], 0, dist, 0)...)
	return append(append(b, make([]byte, 4)...), 3, 0x10, 0)
}

// hole is an update of the map with one hole.
func hole(source uint64, pos, dir [3]float32) []byte {
	b := append([]byte{0x20}, u32s(nil, 1)...)
	b = append(b, make([]byte, 101)...)
	binary.LittleEndian.PutUint64(b[54:], source)
	b = u32s(b, 0, 1)
	return append(b, floats(pos[0], pos[1], pos[2], 0, dir[0], dir[1], dir[2], 0, 0, 1)...)
}

// animation is an update of a player with the Y11S1 posture block.
func animation(stance uint32) []byte {
	sc := format.AnimSchemas[0x42D554AB]
	b := binary.LittleEndian.AppendUint16([]byte{0x20}, sc.Len1)
	blob := make([]byte, sc.Len1)
	binary.LittleEndian.PutUint32(blob, sc.Hash)
	binary.LittleEndian.PutUint16(blob[4:], sc.Len2)
	binary.LittleEndian.PutUint32(blob[sc.StanceU32:], stance)
	return append(b, blob...)
}

func testReplay(t *testing.T, version string, roundIdx int, timeline [][]byte, players ...testPlayer) []byte {
	t.Helper()
	h := []rec.Pair{
		{Key: "version", Value: version},
		{Key: "datetime", Value: dateSecret + "-20-15-33"},
		{Key: "matchtype", Value: "2"},
		{Key: "worldid", Value: "231702797556"},
		{Key: "recordingplayerid", Value: recSecret},
		{Key: "recordingprofileid", Value: "ZzProfileSecret"},
		{Key: "gamemodeid", Value: "327933806"},
		{Key: "roundnumber", Value: strconv.Itoa(roundIdx)},
		{Key: "teamname0", Value: teamSecret + "0"},
		{Key: "teamname1", Value: teamSecret + "1"},
		{Key: "startingteamscore0", Value: strconv.Itoa(roundIdx)},
		{Key: "startingteamscore1", Value: "0"},
		{Key: "teamscore0", Value: strconv.Itoa(roundIdx)},
		{Key: "teamscore1", Value: "1"},
		{Key: "roundspermatch", Value: "12"},
		{Key: "gmsetting", Value: "12345678901"},
		{Key: "gmsetting", Value: "ZzSettingSecret"}, // not a number: not written
	}
	if testMatchID != "" {
		h = append(h, rec.Pair{Key: "id", Value: testMatchID})
	}
	portrait := uint64(0)
	for id, n := range format.OperatorPortraits {
		if n == "FUZE" {
			portrait = id
		}
	}
	// The pawn bit of ControllerChannel moved in Y11S4 (H-333). The layout is
	// detected from the player SPAWN records, so the Y11S4 fixture needs them.
	y11s4 := strings.HasPrefix(version, "Y11S4")
	pawnFlag := byte(0x02)
	if y11s4 {
		pawnFlag = 0x01
	}
	spawns := []byte{byte(len(players) + 4), 0}
	for _, p := range players {
		spawns = append(spawns, spawn(p.pawn())...)
	}
	spawns = append(spawns, object(objRef, format.DefuserArchetype, format.CompPlaced)...)
	spawns = append(spawns, object(objRef+1, 7000000007, format.CompObservable, format.CompDriven, format.ClassPlayer, format.CompThrown)...)
	spawns = append(spawns, object(objRef+2, 7000000009, format.ClassWeapon)...)
	spawns = append(spawns, object(objRef+3, 0, 1)...) // part of the map
	var vmOps []hudOp
	ctrl := []byte{byte(len(players))}
	for _, p := range players {
		if p.inHeader {
			h = append(h,
				rec.Pair{Key: "playerid", Value: strconv.FormatUint(p.account, 10)},
				rec.Pair{Key: "profileid", Value: "ZzProfile-" + p.role},
				rec.Pair{Key: "playername", Value: p.name},
				rec.Pair{Key: "team", Value: p.team},
				rec.Pair{Key: "heroname", Value: heroSecret},
				rec.Pair{Key: "alliance", Value: p.alliance},
				rec.Pair{Key: "rolename", Value: p.role},
				rec.Pair{Key: "roleportrait", Value: "6000000006"})
		}
		vmOps = append(vmOps,
			set(p.vm(), format.PropReplayUserName, []byte(p.name)),
			set(p.vm(), format.PropAccountID, u64s(nil, p.account)),
			ref(p.vm(), format.PropPlayerLifeVM, p.life(), 0x3FC6980C),
			set(p.life(), format.PropHealth, u32s(nil, 100)),
			set(p.life(), format.PropMaxHealth, u32s(nil, 100)),
			set(p.life(), format.PropPlayerLifeState, u32s(nil, 0)))
		ctrl = u64s(ctrl, p.account)
		ctrl = u64s(append(ctrl, 0x01, pawnFlag), p.pawn())
	}
	vmOps = append(vmOps,
		ref(0xD1, format.PropTeam0Bans, 0xD2, format.ClassBanSlotVM),
		set(0xD2, format.PropBanState, u32s(nil, 3)),
		ref(0xD2, format.PropBanOperator, 0xD3, 0),
		set(0xD3, format.PropIsAttacker, []byte{1}),
		set(0xD3, format.PropOperatorPortraitSm, u64s(nil, portrait)))

	// alpha has 30 rounds and 2 gadgets.
	vmOps = append(vmOps,
		ref(alpha.vm(), format.PropPlayerLoadoutVM, 0xC1, 0),
		ref(0xC1, format.PropPrimaryWeaponVM, 0xC2, 0), ref(0xC2, format.PropWeaponAmmoVM, 0xC3, 0),
		ref(0xC1, format.PropSecondaryGadgetVM, 0xC4, 0))

	lifeState := func(p testPlayer, s uint32) []byte {
		return hud(0, set(p.life(), format.PropPlayerLifeState, u32s(nil, s)))
	}
	lifeHealth := func(p testPlayer, s, health uint32) []byte {
		return hud(0, set(p.life(), format.PropHealth, u32s(nil, health)), set(p.life(), format.PropPlayerLifeState, u32s(nil, s)))
	}
	c := &rec.Container{
		Version: 8, Label: "UNKNOWN", FirstFrame: 0, LastFrame: 1000,
		Header: rec.Header{Pairs: h},
	}
	for i := uint32(0); i <= 1000; i++ {
		c.FrameTimes = append(c.FrameTimes, rec.FrameTime{Frame: i, Seconds: 5 + float64(i)*0.004})
	}
	add := func(kind uint32, opening []byte, records ...rec.Record) {
		n := uint32(len(c.RegistryRows) + 1)
		c.RegistryRows = append(c.RegistryRows, rec.RegistryRow{Key: uint64(n), Kind: kind, LastFrame: 1000, BackingID: n, Payload: opening})
		if len(c.Blocks) == 0 {
			c.Blocks = []rec.Block{{LastFrame: 1000}}
		}
		c.Blocks[0].Streams = append(c.Blocks[0].Streams, rec.Stream{Kind: kind, Key: uint64(n), Records: records})
	}
	add(format.HUDChannel, hud(0, vmOps...),
		rec.Record{Frame: 100, Data: hud(0, set(0xE1, format.PropTimerInSeconds, u32s(nil, 180)))},
		rec.Record{Frame: 120, Data: hud(0, set(0xC3, format.PropAmmoInWeapon, u32s(nil, 30)), set(0xC3, format.PropAmmoLeft, u32s(nil, 90)),
			set(0xC3, format.PropMagazineSize, u32s(nil, 30)), set(0xC4, format.PropGadgetAmmo, u32s(nil, 2)), set(0xC1, format.PropEquippedSlot, u32s(nil, 2)))},
		rec.Record{Frame: 130, Data: hud(0, set(0xC2, format.PropIsReloading, []byte{1}))},
		rec.Record{Frame: 140, Data: hud(0, set(0xC2, format.PropIsReloading, []byte{0}))},
		rec.Record{Frame: 200, Data: lifeState(bravo, 3)},
		rec.Record{Frame: 250, Data: hud(0, set(0xE2, format.PropIsDefuserStarted, []byte{1}))},
		rec.Record{Frame: 290, Data: lifeHealth(bravo, 2, 0)}, // finished off, not revived
		rec.Record{Frame: 300, Data: lifeState(bravo, 4)},
		rec.Record{Frame: 305, Data: feed(0, alpha.name, bravo.name, 1)},
		rec.Record{Frame: 306, Data: lifeState(noName, 3)},
		rec.Record{Frame: 308, Data: lifeHealth(noName, 0, 31)}, // dead 2 frames later: not revived
		rec.Record{Frame: 310, Data: lifeState(noName, 4)},
		rec.Record{Frame: 405, Data: feed(1, alpha.name, noName.name, 0)}, // 95 frames late
		rec.Record{Frame: 500, Data: lifeState(missing, 3)},
		rec.Record{Frame: 700, Data: lifeHealth(missing, 2, 20)}) // revived
	// bravo, dead, watches noName and then nobody.
	spectate := func(target uint64) []byte {
		g := byte(0x04)
		if y11s4 {
			g = 0x02
		}
		return u64s(append(u64s([]byte{1}, bravo.account), 0x01, g), target)
	}
	// alpha looks at the drone and then back at the character.
	observe := func(target uint64) []byte {
		f := byte(0x80)
		if y11s4 {
			f = 0x40
		}
		return u64s(append(u64s([]byte{1}, alpha.account), f, 0), target)
	}
	add(format.ControllerChannel, ctrl, rec.Record{Frame: 10, Data: ctrl},
		rec.Record{Frame: 350, Data: spectate(noName.account)},
		rec.Record{Frame: 360, Data: spectate(noName.account)},
		rec.Record{Frame: 400, Data: observe(objRef + 1)},
		rec.Record{Frame: 450, Data: spectate(math.MaxUint64)},
		rec.Record{Frame: 500, Data: observe(alpha.pawn())})
	add(format.SoundChannel, nil,
		rec.Record{Frame: 50, Data: rectest.EncodeSoundChannel(format.SoundFrame{Events: []format.SoundEvent{
			{SoundObj: alpha.pawn(), SoundUID: 8000000008, KeyA: 1, Seq: 2, CarrierRef: alpha.pawn(), Category: 4, PosXY: [2]float32{4321, 4321}}, // not a position in Y11S3
			{SoundObj: objRef, SoundUID: 0x8400000000000001, KeyA: 1, Seq: 2, CarrierRef: objRef, Category: 1},                                    // not a content id
			{SoundObj: objRef, SoundUID: alpha.pawn(), KeyA: 1, Seq: 3, CarrierRef: objRef, Category: 1},                                          // entity reference
			{SoundObj: objRef, SoundUID: 0xF0ABCDEF, KeyA: 1, Seq: 4, CarrierRef: objRef, Category: 1},                                            // reference of an unknown entity
		}, Positions: []format.SoundPosition{{SoundObj: alpha.pawn(), Pos: [3]float32{0.5, 0, 2}}}})},
		rec.Record{Frame: 75, Data: rectest.EncodeSoundChannel(format.SoundFrame{Stops: []format.SoundStop{{SoundObj: alpha.pawn(), KeyA: 1, Seq: 2}}})})
	add(format.WorldChannel, nil,
		rec.Record{Frame: 0, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: format.PhasePrep})},
		rec.Record{Frame: 100, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasDuration: true, DurationMs: 180000, HasPhaseMask: true, PhaseMask: format.PhaseAction})},
		rec.Record{Frame: 900, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: format.PhaseEnd})})
	add(format.MarkerChannel, nil, rec.Record{Frame: 520, Data: rectest.EncodeMarkerChannel([]format.MarkerPing{{Pos: [3]float32{1, 2, 3}, OwnerID: alpha.account, KindCode: 6}})},
		rec.Record{Frame: 521, Data: rectest.EncodeMarkerChannel([]format.MarkerPing{{Pos: [3]float32{1, 2, 3}, OwnerID: alpha.account, KindCode: 6}})})
	add(format.DecalChannel, nil, rec.Record{Frame: 520, Data: rectest.EncodeDecalChannel(format.DecalFrame{Decals: []format.DecalRecord{{SurfaceUID: bravo.pawn(), Pos: [3]float32{4, 5, 6}}}})})
	add(format.FXChannel, nil, rec.Record{Frame: 520, Data: rectest.EncodeFXSpawns([]format.FXSpawn{
		{Hash: 0x2D0283DA, EntityA: alpha.pawn(), EntityB: alpha.pawn(), InstanceID: 77, HasPos: true, Pos: [3]float32{7, 8, 9}}})})
	var tl []rec.Record
	for i, p := range timeline {
		tl = append(tl, rec.Record{Frame: uint32(400 + i), Data: p})
	}
	add(format.TimelineChannel, nil, tl...)
	// alpha walks 1 cm per frame from frame 0 to 99 and then stands still.
	var mv []rec.Record
	for i := 0; i < 100; i++ {
		mv = append(mv, rec.Record{Frame: uint32(i), Data: move(alpha.pawn(), float32(i)/100, 0, 2)})
	}
	mv = append(mv, rec.Record{Frame: 500, Data: move(missing.pawn(), 7, 8, 9)},
		rec.Record{Frame: 505, Data: update(alpha.pawn(), animation(1)...)},
		rec.Record{Frame: 510, Data: update(objRef+2, shot([3]float32{1, 0, 3.5}, [3]float32{0, 1, 0}, 10)...)},
		rec.Record{Frame: 515, Data: update(objRef+2, shot([3]float32{1, 0, 3.5}, [3]float32{0, 1, 0}, 10)...)}, // same shot, 20 ms later
		rec.Record{Frame: 520, Data: update(objRef+1, append([]byte{0x80, 0x05}, append(floats(3, 4, 5, 0), 1)...)...)},
		rec.Record{Frame: 525, Data: update(objRef+1, u64s([]byte{0x30}, alpha.account)...)},
		rec.Record{Frame: 526, Data: update(objRef+1, u64s([]byte{0x30}, bravo.account)...)}, // captured by bravo
		rec.Record{Frame: 527, Data: update(objRef, u64s([]byte{0x40}, alpha.account)...)},   // the defuser changes hands: no owner
		rec.Record{Frame: 530, Data: update(objRef+3, hole(9000000009, [3]float32{1, 2, 3}, [3]float32{0, 0, 1})...)},
		rec.Record{Frame: 531, Data: update(objRef+3, 0x80, 0x08, 0x00, 0x80)},
		rec.Record{Frame: 600, Data: u32s(u64s([]byte{1, 0}, objRef), 4, 0xFE857363)}) // object removed
	add(format.EntityChannel, spawns, mv...)

	raw, err := rectest.EncodeV8(c, false)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func standardTimeline() [][]byte {
	k1 := format.TimelineKillY11S1{Tick: 300, Kind: 1, Source: alpha.pawn(), KillerID: alpha.account, VictimID: bravo.account, WeaponID: ak12, Headshot: true}
	k2 := format.TimelineKillY11S1{Tick: 310, Kind: 1, Source: alpha.pawn(), KillerID: alpha.account, VictimID: noName.account, WeaponID: ak12}
	// No killfeed line, and a weapon field that is an entity reference.
	k3 := format.TimelineKillY11S1{Tick: 600, Kind: 1, KillerID: missing.account, VictimID: alpha.account, WeaponID: missing.pawn()}
	k4 := format.TimelineKillY11S1{Tick: 601, Kind: 1, KillerID: alpha.account, VictimID: 7711223344556677, WeaponID: ak12} // unknown victim
	return [][]byte{timelineY11S1(k1), timelineY11S1(k1, k2), timelineY11S1(k1, k2, k3, k4), {1, 2, 3}, {}}
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func readInfo(t *testing.T, path string) roundInfo {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var in roundInfo
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

// exportFixture writes 3 matches and 1 damaged file, exports them and returns
// the input and output folders and the terminal text.
func exportFixture(t *testing.T) (in, out, stderr string) {
	t.Helper()
	in = filepath.Join(t.TempDir(), dirSecret)
	out = filepath.Join(t.TempDir(), "result")
	m := filepath.Join(in, matchSecret, matchSecret)
	all := []testPlayer{alpha, bravo, noName, missing}
	writeFile(t, m+"-R01.rec", testReplay(t, "Y11S1_Alpha03", 0, standardTimeline(), all...))
	writeFile(t, m+"-R02.rec", []byte("dissect\x00 damaged"))
	writeFile(t, m+"-R03.rec", testReplay(t, "Y11S1_Alpha03", 2, standardTimeline(), subst, bravo, alpha))
	// Same file names in another folder: another match.
	writeFile(t, filepath.Join(in, matchSecret+"x", matchSecret+"-R01.rec"), testReplay(t, "Y11S1_Alpha03", 0, standardTimeline(), bravo, alpha))
	// Another season, with its own kill list layout.
	s3, err := rectest.EncodeTimelineY11S3([]format.TimelineEventY11S3{
		{Kind: 9, Tick: 100, PhaseRaw: 3},
		{Kind: 5, Tick: 198, SourceID: alpha.pawn(), Actor: format.TimelineSeat{PlayerID: alpha.account}, Target: format.TimelineSeat{PlayerID: bravo.account}},
		{Kind: 10, Tick: 150, Actor: format.TimelineSeat{PlayerID: missing.account}, ActionKind: 1},
		{Kind: 10, Tick: 250, Actor: format.TimelineSeat{PlayerID: alpha.account}, ActionKind: 2},
		{Kind: 10, Tick: 260, Actor: format.TimelineSeat{PlayerID: alpha.account}, ActionKind: 9}, // unknown action
		{Kind: 7, Tick: 699, Actor: format.TimelineSeat{PlayerID: alpha.account}, Target: format.TimelineSeat{PlayerID: missing.account}},
		{Kind: 7, Tick: 850, Actor: format.TimelineSeat{PlayerID: alpha.account}, Target: format.TimelineSeat{PlayerID: missing.account}}, // no life state
		{Kind: 1, Tick: 300, WeaponID: ak12, SourceID: alpha.pawn(), Actor: format.TimelineSeat{PlayerID: alpha.account}, Target: format.TimelineSeat{PlayerID: bravo.account}, Headshot: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(in, "other name.rec"), testReplay(t, "Y11S4_Alpha05", 0, [][]byte{s3}, all...))

	var so, se bytes.Buffer
	if code := run([]string{in, "-o", out}, &so, &se); code != 0 { // options after the path
		t.Fatalf("exit code %d\n%s", code, se.String())
	}
	return in, out, se.String()
}

func TestExportContent(t *testing.T) {
	_, out, stderr := exportFixture(t)
	r1 := filepath.Join(out, "match-01", "round-01")

	in := readInfo(t, filepath.Join(r1, "round.json"))
	if in.Season != "Y11S1" || in.Map != "Oregon" || in.Mode != "Bomb" || in.MatchType != "Ranked" || in.Round != 1 ||
		in.ScoreBefore == nil || *in.ScoreBefore != (score{0, 0}) {
		t.Errorf("round.json: %+v", in)
	}
	action := 180.0
	if want := []phase{{"prep", 0, nil}, {"action", 0.4, &action}, {"end", 3.6, nil}}; !reflect.DeepEqual(in.Phases, want) {
		t.Errorf("phases = %v", in.Phases)
	}
	if want := []ban{{"FUZE", "attack"}}; !reflect.DeepEqual(in.Bans, want) {
		t.Errorf("bans = %v", in.Bans)
	}
	for k, want := range map[string]string{"round": confirmed, "phases": confirmed, "positions.xyz": confirmed, "bans.side": confirmed,
		"bans.operator": probable, "t": probable, "events.weapon": probable, "map": probable} {
		if in.Confidence[k] != want {
			t.Errorf("confidence of %s = %q, want %q", k, in.Confidence[k], want)
		}
	}
	if w := strings.Join(in.Warnings, "\n"); !strings.Contains(w, "1 players are in the round but not in the file header") ||
		!strings.Contains(w, "1 parts of the kill list are not readable") || !strings.Contains(w, "the victim is not a known player") ||
		!strings.Contains(w, "1 kills with a weapon that is not in the weapon table") {
		t.Errorf("warnings:\n%s", w)
	}

	if in.GameVersion != "Y11S1_Alpha03" || in.ScoreAfter == nil || *in.ScoreAfter != (score{0, 1}) || in.WinnerTeam == nil || *in.WinnerTeam != 1 ||
		in.RoundsPerMatch == nil || *in.RoundsPerMatch != 12 || !reflect.DeepEqual(in.Settings, []uint64{12345678901}) || in.MatchResult != nil {
		t.Errorf("match fields: %+v", in)
	}

	loadout := []string{"5000000001", "5000000002", "5000000003", "5000000004"}
	wantPlayers := [][]string{{"player", "team", "side", "operator", "portrait_id", "primary_weapon_id", "secondary_weapon_id", "primary_gadget_id", "secondary_gadget_id"},
		append([]string{"P1", "0", "attack", "ASH", "6000000006"}, loadout...), append([]string{"P2", "1", "defense", "MIRA", "6000000006"}, loadout...),
		append([]string{"P3", "1", "defense", "DOC", "6000000006"}, loadout...), append([]string{"P4", "", "", "", ""}, loadout...)}
	if got := readCSV(t, filepath.Join(r1, "players.csv")); !reflect.DeepEqual(got, wantPlayers) {
		t.Errorf("players = %v", got)
	}

	wantEvents := [][]string{{"t", "type", "player", "target", "weapon", "weapon_id", "headshot", "confidence"},
		{"0", "phase", "", "prep", "", "", "", confirmed},
		{"0.4", "phase", "", "action", "", "", "", confirmed},
		{"0.8", "dbno", "", "P2", "", "", "", confirmed}, // Y11S1 does not say who
		{"1", "defuser", "", "planted", "", "", "", probable},
		{"1.2", "death", "P2", "", "", "", "", confirmed},
		{"1.2", "kill", "P1", "P2", "AK-12", "1366019220", "true", confirmed},
		{"1.224", "dbno", "", "P3", "", "", "", confirmed},
		{"1.24", "death", "P3", "", "", "", "", confirmed}, // player without a name
		{"1.24", "kill", "P1", "P3", "AK-12", "1366019220", "false", confirmed},
		{"2", "dbno", "", "P4", "", "", "", confirmed},
		{"2.4", "kill", "P4", "P1", "", "", "false", probable}, // not in the killfeed
		{"2.8", "revive", "", "P4", "", "", "", probable},
		{"3.6", "phase", "", "end", "", "", "", confirmed}}
	if got := readCSV(t, filepath.Join(r1, "events.csv")); !reflect.DeepEqual(got, wantEvents) {
		t.Errorf("events:\n got %v\nwant %v", got, wantEvents)
	}

	for name, want := range map[string][][]string{
		"timer.csv":      {{"t", "seconds"}, {"0.4", "180"}},
		"spectating.csv": {{"t", "player", "target"}, {"1.4", "P2", "P3"}, {"1.8", "P2", ""}},
		"objects.csv": {{"t", "t_end", "object", "type_id", "kind", "name", "owner", "width"},
			{"0", "2.4", "O1", strconv.FormatUint(format.DefuserArchetype, 10), "defuser", "", "", ""}, {"0", "", "O2", "7000000007", "drone", "", "P2", ""}, {"0", "", "O3", "7000000009", "weapon", "", "", ""}},
		"sounds.csv": {{"t", "t_end", "sound_id", "category", "player", "x", "y", "z"}, {"0.2", "0.3", "8000000008", "4", "P1", "0.5", "0", "2"},
			{"0.2", "", "", "1", "", "", "", ""}, {"0.2", "", "", "1", "", "", "", ""}, {"0.2", "", "", "1", "", "", "", ""}},
		"object_states.csv": {worldHeaders["object_states.csv"], {"2.08", "O2", "world", "true", "3", "4", "5", "0"}},
		"shots.csv":         {worldHeaders["shots.csv"], {"2.04", "P1", "O3", "1", "0", "3.5", "1", "10", "3.5"}},
		"holes.csv":         {worldHeaders["holes.csv"], {"2.12", "1", "2", "3", "0", "0", "1", "map", "", "9000000009", "MAP1"}},
		"map_states.csv":    {worldHeaders["map_states.csv"], {"2.124", "0", "0", "0", "0", "32768", "MAP1"}},
		"owners.csv":        {worldHeaders["owners.csv"], {"2.1", "O2", "P1"}, {"2.104", "O2", "P2"}},
		"panels.csv":        {worldHeaders["panels.csv"], {"MAP1", "0", "0", "0", "0", "1", "0"}},
		"posture.csv":       {worldHeaders["posture.csv"], {"2.02", "P1", "crouching", "0", "false", "idle", "ground"}},
		"actions.csv":       {worldHeaders["actions.csv"]}, // the Y11S1 block has no action decoder
		"pings.csv":         {worldHeaders["pings.csv"], {"2.08", "P1", "red", "1", "2", "3"}},
		"impacts.csv":       {worldHeaders["impacts.csv"], {"2.08", "4", "5", "6", "P2"}},
		"effects.csv":       {worldHeaders["effects.csv"], {"2.08", "", "E1", "755139546", "frag", "7", "8", "9"}},
		"effect_points.csv": {worldHeaders["effect_points.csv"]},
		"watching.csv":      {worldHeaders["watching.csv"], {"1.6", "P1", "O2", "", "", ""}, {"2", "P1", "", "", "", ""}},
		"reloads.csv":       {worldHeaders["reloads.csv"], {"0.52", "0.56", "P1", "primary_weapon"}},
		"equipped.csv":      {worldHeaders["equipped.csv"], {"0.48", "P1", "primary_weapon", "2"}},
		"inventory.csv": {worldHeaders["inventory.csv"], {"0.48", "P1", "primary_weapon", "30", "90", "30"},
			{"0.48", "P1", "secondary_gadget", "2", "", ""}},
	} {
		if got := readCSV(t, filepath.Join(r1, name)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", name, got, want)
		}
	}
	var p4 [][]string
	for _, h := range readCSV(t, filepath.Join(r1, "health.csv")) {
		if h[1] == "P4" {
			p4 = append(p4, h)
		}
	}
	if want := [][]string{{"0.4", "P4", "100", "100", "alive"}, {"2", "P4", "100", "100", "dbno"}, {"2.8", "P4", "20", "100", "wounded"}}; !reflect.DeepEqual(p4, want) {
		t.Errorf("health of P4 = %v", p4)
	}

	// 10 Hz on 4 ms frames: the last update of each 0.1 s interval.
	wantPos := [][]string{{"t", "player", "x", "y", "z", "yaw", "pitch"},
		{"0.096", "P1", "0.24", "0", "2", "", ""},
		{"0.196", "P1", "0.49", "0", "2", "", ""},
		{"0.296", "P1", "0.74", "0", "2", "", ""},
		{"0.396", "P1", "0.99", "0", "2", "", ""},
		{"2", "P4", "7", "8", "9", "", ""}}
	if got := readCSV(t, filepath.Join(r1, "positions.csv")); !reflect.DeepEqual(got, wantPos) {
		t.Errorf("positions = %v", got)
	}

	// Labels are stable in a match, a new player gets the next one.
	got := readCSV(t, filepath.Join(out, "match-01", "round-03", "players.csv"))
	if got[1][0] != "P5" || got[2][0] != "P2" || got[3][0] != "P1" {
		t.Errorf("round 3 labels = %v", got)
	}
	// They start again at P1 in the next match.
	if got = readCSV(t, filepath.Join(out, "match-02", "round-01", "players.csv")); got[1][0] != "P1" || got[1][3] != "MIRA" {
		t.Errorf("match 2 labels = %v", got)
	}
	// The damaged file is reported and skipped.
	if !strings.Contains(stderr, "SKIPPED "+matchSecret+"-R02.rec") {
		t.Errorf("no message for the damaged file:\n%s", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "match-01", "round-02")); err == nil {
		t.Error("the damaged file has an output folder")
	}
}

func TestObjectKind(t *testing.T) {
	const gun, other = 7000000011, 7000000012
	weapons := map[uint64]bool{gun: true}
	for _, c := range []struct {
		uid      uint64
		attached bool
		comps    []uint32
		want     string
	}{
		{other, false, []uint32{format.CompObservable, format.CompDriven, format.ClassPlayer, format.CompThrown}, "drone"},
		{other, false, []uint32{format.CompObservable, format.CompDriven, format.ClassPlayer, format.CompThrown, format.ClassWeapon}, "drone"}, // Shock Drone
		{other, false, []uint32{format.CompObservable, format.CompPlaced, format.ClassWeapon}, "camera"},
		{other, false, []uint32{format.CompObservable, format.CompThrown}, "camera"}, // Black Eye
		{other, false, []uint32{format.CompHeld, format.ClassPlayer}, "character"},
		{other, false, []uint32{format.CompThrown}, "thrown"},
		{other, false, []uint32{format.CompPlaced}, "gadget"},
		{gun, true, []uint32{format.CompHeld, format.ClassWeapon}, "weapon"},
		{gun, false, []uint32{0x24A9CE56}, "dropped_weapon"}, // Y11S1
		{gun, false, nil, "dropped_weapon"},                  // Y11S3
		{other, true, []uint32{format.CompHeld}, "held_item"},
		{other, false, nil, ""},
		{435324831830, false, []uint32{format.CompThrown}, "loot"},
		{319577383929, false, nil, "phone"},
		{319577383929, true, []uint32{format.CompHeld}, "held_item"}, // the one Dokkaebi holds
	} {
		s := format.EntitySpawn{ArchetypeUID: c.uid, Attached: c.attached, Components: c.comps}
		if n := len(c.comps); n > 0 {
			s.Class = c.comps[n-1]
		}
		if got, _ := objectKind(s, weapons); got != c.want {
			t.Errorf("%v %08X: kind %q, want %q", c.attached, c.comps, got, c.want)
		}
	}
}

func TestOtherSeasonIsNeverConfirmed(t *testing.T) {
	_, out, _ := exportFixture(t)
	dir := filepath.Join(out, "match-03", "round-01")
	in := readInfo(t, filepath.Join(dir, "round.json"))
	if in.Season != "Y11S4" || len(in.Warnings) == 0 || !strings.Contains(in.Warnings[0], "season Y11S4 is not the measured season") {
		t.Errorf("season %q, warnings %v", in.Season, in.Warnings)
	}
	if w := strings.Join(in.Warnings, "\n"); !strings.Contains(w, "1 defuser actions of an unknown kind") ||
		!strings.Contains(w, "1 revives of the timeline do not match") {
		t.Errorf("warnings:\n%s", w)
	}
	kills := 0
	want := map[string]bool{
		"0.8 dbno P1 P2":               true,
		"2.8 revive P1 P4":             true,
		"0.6 defuser P4 plant_started": true,
		"1 defuser P1 planted":         true,
	}
	for _, e := range readCSV(t, filepath.Join(dir, "events.csv"))[1:] {
		if e[1] == "kill" {
			kills++
		}
		delete(want, strings.Join(e[:4], " "))
		if e[7] != probable {
			t.Errorf("event %v", e)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing events: %v", want)
	}
	if kills != 1 {
		t.Errorf("%d kills, want 1", kills)
	}
	players := map[string]bool{}
	for _, r := range readCSV(t, filepath.Join(dir, "positions.csv"))[1:] {
		players[r[1]] = true
	}
	if !players["P1"] || !players["P4"] {
		t.Errorf("players with positions: %v", players)
	}
	for k, v := range in.Confidence {
		if v != probable {
			t.Errorf("confidence of %s = %s", k, v)
		}
	}
}

func TestExportHasNoIdentity(t *testing.T) {
	in, out, _ := exportFixture(t)
	secrets := []string{"ZzSettingSecret", "ZzProfile-", strconv.Itoa(objRef), fmt.Sprintf("%x", objRef), strconv.FormatUint(0x8400000000000001, 10), teamSecret, heroSecret, dateSecret, "20-15-33", recSecret, "ZzProfileSecret", matchSecret, dirSecret, "Match-20", ".rec", "other name", in}
	for _, p := range []testPlayer{alpha, bravo, noName, missing, subst} {
		if p.name != "" {
			secrets = append(secrets, p.name)
		}
		for _, id := range []uint64{p.account, p.pawn(), p.vm(), p.life()} {
			secrets = append(secrets, strconv.FormatUint(id, 10), fmt.Sprintf("%x", id))
		}
	}
	files := 0
	err := filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(out, path)
		text := rel
		if !d.IsDir() {
			files++
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text += "\n" + string(b)
		}
		for _, s := range secrets {
			if strings.Contains(strings.ToLower(text), strings.ToLower(s)) {
				t.Errorf("%s contains %q", rel, s)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := 4*(9+len(worldHeaders)) + 3; files != want { // +3 match.json rollups
		t.Errorf("%d files written, want %d", files, want)
	}
	// Control: the secrets are in the input, so the search above can find them.
	raw, err := os.ReadFile(filepath.Join(in, matchSecret, matchSecret+"-R01.rec"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{alpha.name, missing.name, teamSecret, heroSecret, dateSecret, recSecret} {
		if !bytes.Contains(raw, []byte(s)) {
			t.Errorf("control: %q is not in the input", s)
		}
	}
}

func TestOutputFolderMustBeEmpty(t *testing.T) {
	in, out, _ := exportFixture(t)
	var so, se bytes.Buffer
	if code := run([]string{"-o", out, in}, &so, &se); code == 0 || !strings.Contains(se.String(), "not empty") {
		t.Errorf("exit code %d, message %q", code, se.String())
	}
}

func TestUUIDFileNames(t *testing.T) {
	const id = "0a1b2c3d-1111-2222-3333-444455556666"
	in, out := t.TempDir(), filepath.Join(t.TempDir(), "result")
	writeFile(t, filepath.Join(in, id+"-0.rec"), testReplay(t, "Y11S1_Alpha03", 0, standardTimeline(), alpha, bravo))
	writeFile(t, filepath.Join(in, id+"-10.rec"), testReplay(t, "Y11S1_Alpha03", 10, standardTimeline(), bravo, alpha))
	var so, se bytes.Buffer
	if code := run([]string{in, "-o", out}, &so, &se); code != 0 {
		t.Fatalf("exit code %d\n%s", code, se.String())
	}
	for round, want := range map[string]string{"round-01": "P1", "round-11": "P2"} {
		dir := filepath.Join(out, "match-01", round)
		if got := readCSV(t, filepath.Join(dir, "players.csv")); got[1][0] != want {
			t.Errorf("%s: first label %s, want %s", round, got[1][0], want)
		}
		b, err := os.ReadFile(filepath.Join(dir, "round.json"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), id[:8]) {
			t.Errorf("%s contains the match uuid", round)
		}
	}
}

// Files with a free name are grouped with the match id of the header.
func TestOtherFileNames(t *testing.T) {
	in, out := t.TempDir(), filepath.Join(t.TempDir(), "result")
	const idA, idB = "0a1b2c3d-1111-2222-3333-44445555666a", "0a1b2c3d-1111-2222-3333-44445555666b"
	withID := func(id string, round int, p ...testPlayer) []byte {
		testMatchID = id
		defer func() { testMatchID = "" }()
		return testReplay(t, "Y11S1_Alpha03", round, standardTimeline(), p...)
	}
	writeFile(t, filepath.Join(in, "R01-32638.rec"), withID(idA, 0, alpha, bravo))
	writeFile(t, filepath.Join(in, "R02-32639.rec"), withID(idA, 1, bravo, alpha))
	writeFile(t, filepath.Join(in, "R03-40000.rec"), withID(idB, 2, bravo, alpha))
	var so, se bytes.Buffer
	if code := run([]string{in, "-o", out}, &so, &se); code != 0 {
		t.Fatalf("exit code %d\n%s", code, se.String())
	}
	for dir, want := range map[string]string{"match-01/round-01": "P1", "match-01/round-02": "P2", "match-02/round-03": "P1"} {
		if got := readCSV(t, filepath.Join(out, dir, "players.csv")); got[1][0] != want {
			t.Errorf("%s: first label %s, want %s", dir, got[1][0], want)
		}
		for _, f := range []string{"round.json", "events.csv", "players.csv", "positions.csv"} {
			b, err := os.ReadFile(filepath.Join(out, dir, f))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), idA[:8]) {
				t.Errorf("%s/%s contains the match id", dir, f)
			}
		}
	}
}

// -with-identity adds one file and changes nothing else.
func TestWithIdentity(t *testing.T) {
	in, plain, _ := exportFixture(t)
	out := filepath.Join(t.TempDir(), "named")
	var so, se bytes.Buffer
	if code := run([]string{"-with-identity", "-o", out, in}, &so, &se); code != 0 {
		t.Fatalf("exit code %d\n%s", code, se.String())
	}
	if !strings.Contains(se.String(), "personal data") {
		t.Error("no warning on the terminal")
	}
	n := 0
	err := filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(out, path)
		if d.Name() == identityFile {
			n++
			if _, err := os.Stat(filepath.Join(plain, rel)); err == nil {
				t.Errorf("%s exists without the option", rel)
			}
			return nil
		}
		a, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(plain, rel))
		if err != nil {
			return err
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s is different with the option", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Errorf("%d identity files, want 4", n)
	}
	raw, err := os.ReadFile(filepath.Join(out, "match-01", "round-01", identityFile))
	if err != nil {
		t.Fatal(err)
	}
	var id identity
	if err := json.Unmarshal(raw, &id); err != nil {
		t.Fatal(err)
	}
	acc := func(p testPlayer) string { return strconv.FormatUint(p.account, 10) }
	want := []identityPlayer{
		{"P1", alpha.name, acc(alpha), "ZzProfile-ASH"}, {"P2", bravo.name, acc(bravo), "ZzProfile-MIRA"},
		{"P3", "", acc(noName), "ZzProfile-DOC"}, {"P4", missing.name, acc(missing), ""}} // P4: name of the HUD
	if !reflect.DeepEqual(id.Players, want) {
		t.Errorf("players = %+v", id.Players)
	}
	if id.DateTime != dateSecret+"-20-15-33" || id.TeamNames != [2]string{teamSecret + "0", teamSecret + "1"} ||
		id.Recorder != (recorder{"", recSecret, "ZzProfileSecret"}) {
		t.Errorf("identity = %+v", id)
	}
}

func TestHzZeroKeepsEveryUpdate(t *testing.T) {
	in, _, _ := exportFixture(t)
	out := filepath.Join(t.TempDir(), "all")
	var so, se bytes.Buffer
	if code := run([]string{"-hz", "0", "-o", out, filepath.Join(in, matchSecret, matchSecret+"-R01.rec")}, &so, &se); code != 0 {
		t.Fatalf("exit code %d\n%s", code, se.String())
	}
	if got := len(readCSV(t, filepath.Join(out, "match-01", "round-01", "positions.csv"))); got != 1+101 {
		t.Errorf("%d lines, want 102", got)
	}
}

func TestBadArguments(t *testing.T) {
	for _, a := range [][]string{{}, {"x"}, {"-o", "y"}, {"-hz", "-1", "-o", "y", "x"}, {"-hz", "NaN", "-o", "y", "x"}} {
		var so, se bytes.Buffer
		if code := run(a, &so, &se); code != 2 {
			t.Errorf("run(%v) = %d, want 2", a, code)
		}
	}
}

func TestDefenseWon(t *testing.T) {
	zero, one := 0, 1
	b := &builder{round: &round{}, players: []*player{{}, {}}}
	b.players[0].team, b.players[0].side = "0", "attack"
	b.players[1].team, b.players[1].side = "1", "defense"
	for _, c := range []struct {
		winner *int
		want   bool
	}{{nil, false}, {&zero, false}, {&one, true}} {
		b.info.WinnerTeam = c.winner
		if got := b.defenseWon(); got != c.want {
			t.Errorf("winner %v: %v, want %v", c.winner, got, c.want)
		}
	}
}

func TestY11S4SuicideAndY11S2DownsRevives(t *testing.T) {
	// 1. Y11S4 TimelineSuicide (kind 3) must emit kill with player == target.
	tlS4, err := rectest.EncodeTimelineY11S3([]format.TimelineEventY11S3{
		{Kind: 3, Tick: 300, WeaponID: 133651070436, SourceID: bravo.pawn(), Target: format.TimelineSeat{PlayerID: bravo.account}},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := t.TempDir()
	out := filepath.Join(t.TempDir(), "res")
	writeFile(t, filepath.Join(in, "Match-s4-R01.rec"), testReplay(t, "Y11S4_Alpha05", 0, [][]byte{tlS4}, alpha, bravo, noName, missing))

	// 2. Y11S2 multi-list timeline must export Kills, Downs AND Revives.
	var y2 bytes.Buffer
	wU32 := func(v uint32) { y2.Write(u32s(nil, v)) }
	wU64 := func(v uint64) { y2.Write(u64s(nil, v)) }
	wSeat := func(pid uint64) { wU64(pid); wU64(0); wU32(3) }
	wU32(1) // 1 kill
	wU32(300)
	wU32(1)
	wSeat(alpha.account)
	wSeat(bravo.account)
	wU64(ak12)
	wU64(alpha.pawn())
	y2.WriteByte(1)
	wU32(1) // 1 down (matches frame 200 bravo dbno)
	wU32(198)
	wSeat(alpha.account)
	wSeat(bravo.account)
	wU64(alpha.pawn())
	wU32(1) // 1 revive (matches frame 700 missing revive)
	wU32(699)
	wSeat(alpha.account)
	wSeat(missing.account)
	wU64(alpha.pawn())
	wU32(0) // 0 phases
	wU32(0) // 0 defusers (5th subtable, H-414)
	writeFile(t, filepath.Join(in, "Match-s2-R01.rec"), testReplay(t, "Y11S2_Alpha01", 0, [][]byte{y2.Bytes()}, alpha, bravo, noName, missing))

	var so, se bytes.Buffer
	if code := run([]string{"-o", out, in}, &so, &se); code != 0 {
		t.Fatalf("exit=%d err=%s", code, se.String())
	}

	// Find which match folder is s2 and which is s4 via round.json season.
	var dirS2, dirS4 string
	for _, m := range []string{"match-01", "match-02"} {
		d := filepath.Join(out, m, "round-01")
		in := readInfo(t, filepath.Join(d, "round.json"))
		if in.Season == "Y11S2" {
			dirS2 = d
		} else if in.Season == "Y11S4" {
			dirS4 = d
		}
	}
	if dirS2 == "" || dirS4 == "" {
		t.Fatalf("missing exported seasons: dirS2=%q dirS4=%q", dirS2, dirS4)
	}

	// Verify Y11S4 suicide exported as kill with player == target == P2.
	foundSuicide := false
	for _, row := range readCSV(t, filepath.Join(dirS4, "events.csv"))[1:] {
		if row[1] == "kill" && row[2] == "P2" && row[3] == "P2" && row[4] == "Frag Grenade" {
			foundSuicide = true
		}
	}
	if !foundSuicide {
		t.Fatalf("Y11S4 suicide not exported in events.csv: %v", readCSV(t, filepath.Join(dirS4, "events.csv")))
	}
	infoS4 := readInfo(t, filepath.Join(dirS4, "round.json"))
	if infoS4.Summary == nil || infoS4.Summary.Suicides != 1 {
		t.Fatalf("Y11S4 round.json summary suicides = %+v", infoS4.Summary)
	}

	// Verify Y11S2 downs and revives attributed to P1.
	wantS2 := map[string]bool{
		"0.8 dbno P1 P2":   true,
		"2.8 revive P1 P4": true,
	}
	for _, row := range readCSV(t, filepath.Join(dirS2, "events.csv"))[1:] {
		delete(wantS2, strings.Join(row[:4], " "))
	}
	if len(wantS2) > 0 {
		t.Fatalf("Y11S2 missing attributed downs/revives: %v\nall=%v", wantS2, readCSV(t, filepath.Join(dirS2, "events.csv")))
	}
}

func TestShotsMultiPelletHighRPMAndDeterministicTieBreak(t *testing.T) {
	// Two players standing at the EXACT same position (1, 0, 2) -> equidistant to shot origin (1, 0, 3.5).
	// P1 (alpha) and P2 (bravo): tie-break must ALWAYS select P1 across repeated runs.
	c := &rec.Container{
		Version: 8, Label: "UNKNOWN", FirstFrame: 0, LastFrame: 200,
		Header: rec.Header{Pairs: []rec.Pair{
			{Key: "version", Value: "Y11S1_Alpha03"},
			{Key: "code", Value: "9838928"},
			{Key: "worldid", Value: "231702797556"},
			{Key: "gamemodeid", Value: "327933806"},
			{Key: "matchtype", Value: "2"},
			{Key: "roundnumber", Value: "0"},
			{Key: "startingteamscore0", Value: "0"},
			{Key: "startingteamscore1", Value: "0"},
			{Key: "teamscore0", Value: "1"},
			{Key: "teamscore1", Value: "0"},
			{Key: "playerid", Value: strconv.FormatUint(alpha.account, 10)},
			{Key: "team", Value: "0"},
			{Key: "alliance", Value: "3"},
			{Key: "rolename", Value: "ASH"},
			{Key: "playerid", Value: strconv.FormatUint(bravo.account, 10)},
			{Key: "team", Value: "1"},
			{Key: "alliance", Value: "4"},
			{Key: "rolename", Value: "MIRA"},
		}},
	}
	for i := uint32(0); i <= 200; i++ {
		c.FrameTimes = append(c.FrameTimes, rec.FrameTime{Frame: i, Seconds: float64(i) * 0.01}) // 10 ms/frame
	}
	// Multi-pellet shotgun packet: 3 distinct rays inside ONE EntityChannel update payload!
	pellet := func(dir [3]float32, dist float32) []byte {
		b := append([]byte{6, 0, 0}, floats(1, 0, 3.5, 1, dir[0], dir[1], dir[2], 0, dist, 0)...)
		return append(append(b, make([]byte, 4)...), 3, 0x10, 0)
	}
	var shotgunBody []byte
	shotgunBody = append(shotgunBody, 0x20, 0)
	shotgunBody = append(shotgunBody, pellet([3]float32{0, 1, 0}, 10)...)
	shotgunBody = append(shotgunBody, pellet([3]float32{1, 0, 0}, 11)...)
	shotgunBody = append(shotgunBody, pellet([3]float32{0, 0, 1}, 12)...)

	spawns := []byte{3, 0}
	spawns = append(spawns, spawn(alpha.pawn())...)
	spawns = append(spawns, spawn(bravo.pawn())...)
	spawns = append(spawns, object(objRef+2, 7000000009, format.ClassWeapon)...)

	ctrl := []byte{2}
	ctrl = u64s(ctrl, alpha.account)
	ctrl = u64s(append(ctrl, 0x01, 0x02), alpha.pawn())
	ctrl = u64s(ctrl, bravo.account)
	ctrl = u64s(append(ctrl, 0x01, 0x02), bravo.pawn())

	// Interrupted reload on alpha (starts at frame 20, never ends) + completed reload on frame 10..15.
	hudOpen := hud(0,
		set(alpha.vm(), format.PropAccountID, u64s(nil, alpha.account)),
		ref(alpha.vm(), format.PropPlayerLoadoutVM, 0xC1, 0),
		ref(0xC1, format.PropPrimaryWeaponVM, 0xC2, 0),
		ref(0xC2, format.PropWeaponAmmoVM, 0xC3, 0),
	)

	add := func(kind uint32, opening []byte, recs ...rec.Record) {
		n := uint32(len(c.RegistryRows) + 1)
		c.RegistryRows = append(c.RegistryRows, rec.RegistryRow{Key: uint64(n), Kind: kind, LastFrame: 200, BackingID: n, Payload: opening})
		if len(c.Blocks) == 0 {
			c.Blocks = []rec.Block{{LastFrame: 200}}
		}
		c.Blocks[0].Streams = append(c.Blocks[0].Streams, rec.Stream{Kind: kind, Key: uint64(n), Records: recs})
	}
	add(format.HUDChannel, hudOpen,
		rec.Record{Frame: 10, Data: hud(0, set(0xC2, format.PropIsReloading, []byte{1}))},
		rec.Record{Frame: 15, Data: hud(0, set(0xC2, format.PropIsReloading, []byte{0}))},
		rec.Record{Frame: 20, Data: hud(0, set(0xC2, format.PropIsReloading, []byte{1}))}, // interrupted reload
	)
	add(format.ControllerChannel, ctrl, rec.Record{Frame: 1, Data: ctrl})
	add(format.EntityChannel, spawns,
		rec.Record{Frame: 5, Data: move(alpha.pawn(), 1, 0, 2)},
		rec.Record{Frame: 5, Data: move(bravo.pawn(), 1, 0, 2)}, // exact distance tie with alpha
		// Frame 10 (0.10s): 3-pellet shotgun burst in a single packet -> all 3 emitted!
		rec.Record{Frame: 10, Data: update(objRef+2, shotgunBody...)},
		// Frame 12 (0.12s, +20ms): identical repeat of pellet 1 -> deduped!
		rec.Record{Frame: 12, Data: update(objRef+2, shot([3]float32{1, 0, 3.5}, [3]float32{0, 1, 0}, 10)...)},
		// Frame 15 (0.15s, +50ms = 1200 RPM): high-RPM shot -> MUST be emitted!
		rec.Record{Frame: 15, Data: update(objRef+2, shot([3]float32{1, 0, 3.5}, [3]float32{0, 1, 0}, 10)...)},
	)

	raw, err := rectest.EncodeV8(c, false)
	if err != nil {
		t.Fatal(err)
	}
	in := t.TempDir()
	out := filepath.Join(t.TempDir(), "res")
	writeFile(t, filepath.Join(in, "Match-shots-R01.rec"), raw)

	var so, se bytes.Buffer
	if code := run([]string{"-o", out, in}, &so, &se); code != 0 {
		t.Fatalf("exit=%d err=%s", code, se.String())
	}
	shots := readCSV(t, filepath.Join(out, "match-01", "round-01", "shots.csv"))[1:]
	if len(shots) != 4 {
		t.Fatalf("got %d shots, want 4 (3 shotgun pellets + 1 high-RPM shot; 20ms repeat deduped): %v", len(shots), shots)
	}
	for i, row := range shots {
		if row[1] != "P1" {
			t.Fatalf("shot[%d] tie-break shooter = %q, want deterministic P1", i, row[1])
		}
	}
	// Verify interrupted reload emitted with empty t_end.
	reloads := readCSV(t, filepath.Join(out, "match-01", "round-01", "reloads.csv"))[1:]
	wantReloads := [][]string{
		{"0.1", "0.15", "P1", "primary_weapon"},
		{"0.2", "", "P1", "primary_weapon"},
	}
	if !reflect.DeepEqual(reloads, wantReloads) {
		t.Fatalf("reloads = %v, want %v", reloads, wantReloads)
	}
}

func TestPreY9S4SoundChannelExport(t *testing.T) {
	// Pre-Y8S2 sound entry (code < CodeY8S2): 37 B prefix, 1 Wwise slot, + bit-7 stop.
	var startPay, stopPay bytes.Buffer
	var tmp [8]byte
	binary.LittleEndian.PutUint16(tmp[:2], 0x0001)
	startPay.Write(tmp[:2])
	binary.LittleEndian.PutUint16(tmp[:2], 1)
	startPay.Write(tmp[:2])
	var pref [37]byte
	binary.LittleEndian.PutUint64(pref[0:8], alpha.pawn())
	binary.LittleEndian.PutUint32(pref[32:36], 4)
	startPay.Write(pref[:])
	startPay.Write([]byte{0}) // 0 extensions in slot 0

	binary.LittleEndian.PutUint16(tmp[:2], 0x0080) // bit 7 stop
	stopPay.Write(tmp[:2])
	binary.LittleEndian.PutUint16(tmp[:2], 1)
	stopPay.Write(tmp[:2])
	binary.LittleEndian.PutUint64(tmp[:8], alpha.pawn())
	stopPay.Write(tmp[:8])
	stopPay.Write([]byte{0, 0, 0, 0})

	c := &rec.Container{
		Version: 8, Label: "UNKNOWN", FirstFrame: 0, LastFrame: 100,
		Header: rec.Header{Pairs: []rec.Pair{
			{Key: "version", Value: "Y8S1_Alpha01"},
			{Key: "code", Value: strconv.Itoa(format.CodeY8S2 - 1)},
			{Key: "roundnumber", Value: "0"},
			{Key: "playerid", Value: strconv.FormatUint(alpha.account, 10)},
		}},
	}
	for i := uint32(0); i <= 100; i++ {
		c.FrameTimes = append(c.FrameTimes, rec.FrameTime{Frame: i, Seconds: float64(i) * 0.01})
	}
	ctrl := u64s(append(u64s([]byte{1}, alpha.account), 0x01, 0x02), alpha.pawn())
	c.RegistryRows = []rec.RegistryRow{
		{Key: 1, Kind: format.ControllerChannel, LastFrame: 100, BackingID: 1, Payload: ctrl},
		{Key: 2, Kind: format.SoundChannel, LastFrame: 100, BackingID: 2},
	}
	c.Blocks = []rec.Block{{
		LastFrame: 100,
		Streams: []rec.Stream{
			{Kind: format.ControllerChannel, Key: 1, Records: []rec.Record{{Frame: 1, Data: ctrl}}},
			{Kind: format.SoundChannel, Key: 2, Records: []rec.Record{
				{Frame: 10, Data: startPay.Bytes()},
				{Frame: 20, Data: stopPay.Bytes()},
			}},
		},
	}}
	raw, err := rectest.EncodeV8(c, false)
	if err != nil {
		t.Fatal(err)
	}
	in := t.TempDir()
	out := filepath.Join(t.TempDir(), "res")
	writeFile(t, filepath.Join(in, "Match-old-R01.rec"), raw)

	var so, se bytes.Buffer
	if code := run([]string{"-o", out, in}, &so, &se); code != 0 {
		t.Fatalf("exit=%d err=%s", code, se.String())
	}
	snd := readCSV(t, filepath.Join(out, "match-01", "round-01", "sounds.csv"))[1:]
	if len(snd) != 1 || snd[0][0] != "0.1" || snd[0][1] != "0.2" || snd[0][3] != "4" || snd[0][4] != "P1" {
		t.Fatalf("pre-Y9S4 sounds.csv = %v", snd)
	}
}

func TestParallelJobsDeterminismAndMatchJSON(t *testing.T) {
	in, out1, _ := exportFixture(t)
	out4 := filepath.Join(t.TempDir(), "parallel")
	var so1, se1, so4, se4 bytes.Buffer
	outSeq := filepath.Join(t.TempDir(), "seq")
	if code := run([]string{"-jobs", "1", "-o", outSeq, in}, &so1, &se1); code != 0 {
		t.Fatalf("jobs=1 exit=%d err=%s", code, se1.String())
	}
	if code := run([]string{"-jobs", "4", "-o", out4, in}, &so4, &se4); code != 0 {
		t.Fatalf("jobs=4 exit=%d err=%s", code, se4.String())
	}
	if so1.String() != so4.String() || se1.String() != se4.String() {
		t.Fatalf("stdout/stderr differed between -jobs 1 and -jobs 4:\nso1=%s\nso4=%s\nse1=%s\nse4=%s", so1.String(), so4.String(), se1.String(), se4.String())
	}
	// Every single file across the entire output tree must match byte-for-byte.
	err := filepath.WalkDir(outSeq, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(outSeq, path)
		a, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(out4, rel))
		if err != nil {
			t.Errorf("missing file in -jobs 4 output: %s", rel)
			return nil
		}
		if !bytes.Equal(a, b) {
			t.Errorf("file %s differs between -jobs 1 and -jobs 4", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify match.json rollup for match-01 (2 exported rounds: round-01 and round-03).
	rawMatch, err := os.ReadFile(filepath.Join(out1, "match-01", "match.json"))
	if err != nil {
		t.Fatalf("read match.json: %v", err)
	}
	var ms matchSummary
	if err := json.Unmarshal(rawMatch, &ms); err != nil {
		t.Fatalf("unmarshal match.json: %v", err)
	}
	if ms.Map != "Oregon" || ms.Mode != "Bomb" || ms.RoundsExported != 2 || len(ms.Rounds) != 2 || len(ms.ScoreProgression) != 2 {
		t.Fatalf("match.json header = %+v", ms)
	}
	if len(ms.Bans) != 1 || ms.Bans[0] != (ban{"FUZE", "attack"}) {
		t.Fatalf("match.json bans = %+v", ms.Bans)
	}
	byP := map[string]matchPlayerStats{}
	for _, ps := range ms.Players {
		byP[ps.Player] = ps
	}
	// P1 (alpha) played both rounds, got opening kill + headshot + 2 kills in round 1 and 1 kill in round 3.
	if byP["P1"].RoundsPlayed != 2 || byP["P1"].Kills < 3 || byP["P1"].Headshots < 2 || byP["P1"].OpeningKills != 2 {
		t.Fatalf("match.json P1 stats = %+v", byP["P1"])
	}
	// Verify match-03 (Y11S4) credits plant to P1 and assists/downs/revives cleanly.
	rawM3, err := os.ReadFile(filepath.Join(out1, "match-03", "match.json"))
	if err != nil {
		t.Fatalf("read match-03/match.json: %v", err)
	}
	var ms3 matchSummary
	if err := json.Unmarshal(rawM3, &ms3); err != nil {
		t.Fatalf("unmarshal match-03/match.json: %v", err)
	}
	m3P1 := matchPlayerStats{}
	for _, ps := range ms3.Players {
		if ps.Player == "P1" {
			m3P1 = ps
		}
	}
	if m3P1.Plants != 1 || m3P1.Downs != 1 || m3P1.Revives != 1 || m3P1.OpeningKills != 1 {
		t.Fatalf("match-03 P1 stats = %+v", m3P1)
	}
}
