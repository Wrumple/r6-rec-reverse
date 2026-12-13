package format

import (
	"encoding/binary"
	"errors"
	"math"
)

const (
	maxAuxItems     = 4096
	maxWorldCoordM  = 10000.0
	VFXWorldPosHash = uint32(0x31B59556) // FXChannel bit-4 world-position parameter hash
	BloodVFXHash    = uint32(0x58416DD5) // FXChannel blood impact cue hash
)

// BombVFXHashes are FXChannel bit-0 hashes associated with bomb site / defuser cues.
var BombVFXHashes = map[uint32]bool{
	0x4E2F8676: true,
	0x72914AC1: true,
	0xCCB026FB: true,
	0xCCB3AC25: true,
}

func validWorldPos(x, y, z float32) bool {
	return !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0) &&
		!math.IsNaN(float64(y)) && !math.IsInf(float64(y), 0) &&
		!math.IsNaN(float64(z)) && !math.IsInf(float64(z), 0) &&
		math.Abs(float64(x)) <= maxWorldCoordM &&
		math.Abs(float64(y)) <= maxWorldCoordM &&
		math.Abs(float64(z)) <= maxWorldCoordM
}

func f32(b []byte, off int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(b[off:]))
}

// ============================================================================
// WorldChannel (0x1C78F6E3) — Round Phase Mask & Duration Timer
// ============================================================================

// WorldFrame is one decoded WorldChannel payload:
//
//	[u8 flags] (bits 0x07 only)
//	+ [u32 duration_ms]  if flags&0x01
//	+ [u8  round_index]  if flags&0x02 (0-based round index matching header roundnumber)
//	+ [u16 phase_mask]   if flags&0x04
type WorldFrame struct {
	HasDuration   bool
	DurationMs    uint32
	HasRoundIndex bool
	RoundIndex    byte
	HasPhaseMask  bool
	PhaseMask     uint16
}

// PhaseName returns the round phase label for PhaseMask, or "" if absent/unknown.
func (w WorldFrame) PhaseName() string {
	if !w.HasPhaseMask {
		return ""
	}
	switch w.PhaseMask {
	case 0x0001:
		return "pre_prep"
	case 0x0004:
		return "prep"
	case 0x0008:
		return "action"
	case 0x0010:
		return "round_end"
	case 0x0020:
		return "end_cam"
	case 0x0040:
		return "post_round"
	default:
		return ""
	}
}

// DecodeWorldChannel decodes one exact WorldChannel payload.
func DecodeWorldChannel(b []byte) (WorldFrame, error) {
	if len(b) == 0 {
		return WorldFrame{}, errShort
	}
	fl := b[0]
	if fl&^0x07 != 0 {
		return WorldFrame{}, errors.New("world: invalid flags")
	}
	p := 1
	var out WorldFrame
	if fl&0x01 != 0 {
		if p+4 > len(b) {
			return WorldFrame{}, errShort
		}
		out.HasDuration = true
		out.DurationMs = binary.LittleEndian.Uint32(b[p:])
		p += 4
	}
	if fl&0x02 != 0 {
		if p+1 > len(b) {
			return WorldFrame{}, errShort
		}
		out.HasRoundIndex = true
		out.RoundIndex = b[p]
		p++
	}
	if fl&0x04 != 0 {
		if p+2 > len(b) {
			return WorldFrame{}, errShort
		}
		out.HasPhaseMask = true
		out.PhaseMask = binary.LittleEndian.Uint16(b[p:])
		p += 2
	}
	if p != len(b) {
		return WorldFrame{}, errShort
	}
	return out, nil
}

// ============================================================================
// TimelineChannel (0x832DE4EE) — Combat & Objective Timeline (Y11S1 & Y11S3+)
// ============================================================================

// TimelineKillY11S1 is one fixed-width record from Y11S1 (57 B) or compact (41 B)
// TimelineChannel entries: [u32 tick][u32 kind][u64 source][u64 killer][u64 victim]
// (+ 2 x u64 in 57 B form)[u64 weapon][u8 headshot].
type TimelineKillY11S1 struct {
	Tick     uint32
	Kind     uint32
	Source   uint64
	KillerID uint64
	VictimID uint64
	ExtraA   uint64
	ExtraB   uint64
	WeaponID uint64
	Headshot bool
}

// DecodeTimelineY11S1 decodes a Y11S1 (57 B/record) or compact (41 B/record) TimelineChannel payload.
func DecodeTimelineY11S1(b []byte) ([]TimelineKillY11S1, error) {
	if len(b) < 4 {
		return nil, errShort
	}
	n := int(binary.LittleEndian.Uint32(b[:4]))
	if n < 0 || n > maxAuxItems {
		return nil, errShort
	}
	var stride int
	switch {
	case len(b) == 4+57*n:
		stride = 57
	case len(b) == 4+41*n:
		stride = 41
	default:
		return nil, errShort
	}
	out := make([]TimelineKillY11S1, n)
	p := 4
	for i := 0; i < n; i++ {
		rec := TimelineKillY11S1{
			Tick:     binary.LittleEndian.Uint32(b[p:]),
			Kind:     binary.LittleEndian.Uint32(b[p+4:]),
			Source:   binary.LittleEndian.Uint64(b[p+8:]),
			KillerID: binary.LittleEndian.Uint64(b[p+16:]),
			VictimID: binary.LittleEndian.Uint64(b[p+24:]),
		}
		if stride == 57 {
			rec.ExtraA = binary.LittleEndian.Uint64(b[p+32:])
			rec.ExtraB = binary.LittleEndian.Uint64(b[p+40:])
			rec.WeaponID = binary.LittleEndian.Uint64(b[p+48:])
			rec.Headshot = b[p+56] != 0
		} else {
			rec.WeaponID = binary.LittleEndian.Uint64(b[p+32:])
			rec.Headshot = b[p+40] != 0
		}
		out[i] = rec
		p += stride
	}
	return out, nil
}

// TimelineSeat is the 20-byte participant tuple used in Y11S2+/Y11S3+ TimelineChannel events.
type TimelineSeat struct {
	PlayerID uint64
	ImageID  uint64
	Side     uint32
}

// TimelineEventY11S3 is one tagged-union event from Y11S3+ TimelineChannel entries.
// Kind tags: 1=Kill, 2=TeamKill, 3=Suicide, 5=Down, 7=Revive, 9=Phase, 10=Defuser.
type TimelineEventY11S3 struct {
	Kind       byte
	Tick       uint32
	WeaponID   uint64
	SourceID   uint64
	Actor      TimelineSeat
	Target     TimelineSeat
	Headshot   bool
	PhaseRaw   uint32
	ActionKind byte
}

// DecodeTimelineY11S3 decodes a Y11S3+ tagged-union TimelineChannel payload exactly.
func DecodeTimelineY11S3(b []byte) ([]TimelineEventY11S3, error) {
	c := &cursor{b: b, p: 0, e: len(b)}
	n := int(c.u32())
	if c.bad || n < 0 || n > maxAuxItems {
		return nil, errShort
	}
	readSeat := func() TimelineSeat {
		pid := c.u64()
		img := c.u64()
		side := c.u32()
		return TimelineSeat{PlayerID: pid, ImageID: img, Side: side}
	}
	out := make([]TimelineEventY11S3, 0, n)
	for i := 0; i < n && !c.bad; i++ {
		ev := TimelineEventY11S3{
			Kind: byte(c.u8()),
			Tick: c.u32(),
		}
		if ev.Tick > maxTimelineTick {
			c.bad = true
			break
		}
		switch ev.Kind {
		case 1, 2:
			ev.WeaponID = c.u64()
			ev.SourceID = c.u64()
			ev.Actor = readSeat()
			ev.Target = readSeat()
			hs := c.u8()
			if ev.Actor.Side > 16 || ev.Target.Side > 16 || hs > 1 {
				c.bad = true
			}
			ev.Headshot = hs != 0
		case 3:
			ev.WeaponID = c.u64()
			ev.SourceID = c.u64()
			ev.Target = readSeat()
			if ev.Target.Side > 16 {
				c.bad = true
			}
		case 5, 7:
			ev.SourceID = c.u64()
			ev.Actor = readSeat()
			ev.Target = readSeat()
			if ev.Actor.Side > 16 || ev.Target.Side > 16 {
				c.bad = true
			}
		case 9:
			ev.PhaseRaw = c.u32()
			if ev.PhaseRaw > 64 {
				c.bad = true
			}
		case 10:
			ev.Actor = readSeat()
			ev.ActionKind = byte(c.u8())
			if ev.Actor.Side > 16 || ev.ActionKind > 16 {
				c.bad = true
			}
		default:
			c.bad = true
		}
		if !c.bad {
			out = append(out, ev)
		}
	}
	if c.bad || c.p != c.e {
		return nil, errShort
	}
	return out, nil
}

// ============================================================================
// DecalChannel (0x6F97875F) — Impact Decals & Freeze Zones
// ============================================================================

// DecalRecord is one 82-byte impact decal in DecalChannel.
type DecalRecord struct {
	SurfaceUID uint64
	DecalType  uint32
	Pos        [3]float32
	Normal     [3]float32
	Tangent    [3]float32 // nonzero unit grazing tangent (+56..+67) when HasTangent is true
	HasTangent bool
	Scale      [3]float32 // width, height, depth (+68..+79)
	Stretch    float32    // +24 stretch factor when +28 == 0
}

// DecalFrame holds the decals and optional trailing freeze-zone entries.
type DecalFrame struct {
	Decals      []DecalRecord
	FreezeZones [][3]float32
}

// DecodeDecalChannel decodes one exact DecalChannel payload:
//
//	[u32 n][n x 82 B] + optional ([u32 zcnt] + zcnt x (tag 1: 29 B | tag 0: 13 B))
func DecodeDecalChannel(b []byte) (DecalFrame, error) {
	if len(b) < 4 {
		return DecalFrame{}, errShort
	}
	n := int(binary.LittleEndian.Uint32(b[:4]))
	if n < 0 || n > maxAuxItems || 4+n*82 > len(b) {
		return DecalFrame{}, errShort
	}
	var out DecalFrame
	if n > 0 {
		out.Decals = make([]DecalRecord, 0, n)
	}
	for i := 0; i < n; i++ {
		base := 4 + i*82
		x, y, z := f32(b, base+32), f32(b, base+36), f32(b, base+40)
		if validWorldPos(x, y, z) {
			nx, ny, nz := f32(b, base+44), f32(b, base+48), f32(b, base+52)
			tx, ty, tz := f32(b, base+56), f32(b, base+60), f32(b, base+64)
			tNormSq := float64(tx)*float64(tx) + float64(ty)*float64(ty) + float64(tz)*float64(tz)
			hasTan := !math.IsNaN(tNormSq) && !math.IsInf(tNormSq, 0) && math.Abs(tNormSq-1.0) < 0.01
			var stretch float32
			if f32(b, base+28) == 0 {
				stretch = f32(b, base+24)
			}
			rec := DecalRecord{
				SurfaceUID: binary.LittleEndian.Uint64(b[base:]),
				DecalType:  binary.LittleEndian.Uint32(b[base+12:]),
				Pos:        [3]float32{x, y, z},
				Normal:     [3]float32{nx, ny, nz},
				HasTangent: hasTan,
				Scale:      [3]float32{f32(b, base+68), f32(b, base+72), f32(b, base+76)},
				Stretch:    stretch,
			}
			if hasTan {
				rec.Tangent = [3]float32{tx, ty, tz}
			}
			out.Decals = append(out.Decals, rec)
		}
	}
	p := 4 + n*82
	if p < len(b) {
		if p+4 > len(b) {
			return DecalFrame{}, errShort
		}
		zcnt := int(binary.LittleEndian.Uint32(b[p:]))
		p += 4
		if zcnt < 0 || zcnt > 32 {
			return DecalFrame{}, errShort
		}
		for i := 0; i < zcnt; i++ {
			if p >= len(b) {
				return DecalFrame{}, errShort
			}
			switch b[p] {
			case 1:
				if p+29 > len(b) {
					return DecalFrame{}, errShort
				}
				x, y, z := f32(b, p+13), f32(b, p+17), f32(b, p+21)
				if validWorldPos(x, y, z) {
					out.FreezeZones = append(out.FreezeZones, [3]float32{x, y, z})
				}
				p += 29
			case 0:
				if p+13 > len(b) {
					return DecalFrame{}, errShort
				}
				p += 13
			default:
				return DecalFrame{}, errShort
			}
		}
	}
	if p != len(b) {
		return DecalFrame{}, errShort
	}
	return out, nil
}

// ============================================================================
// MarkerChannel (0xC1C2B926) — Tactical Pings (Yellow / Smart / Red)
// ============================================================================

// MarkerPing is one tactical ping from MarkerChannel.
type MarkerPing struct {
	Pos            [3]float32
	OwnerID        uint64 // account of the player who pinged (Header.Player.ID); 0 when Flag != 0
	TargetRef      uint64 // when Flag != 0: marked entity (KindCode 6: an enemy pawn, 837/837 on 47 Y11S3 rounds)
	TargetObjectID uint64 // +24 static gadget / Comms Wheel target ID (see MarkerTargetObjects)
	Flag           uint32 // +32: 0=player, 1=red_scan, 2=live_track
	Channel        uint32 // +36: header alliance (3=Attack, 4=Defense, 5=All, 0=clear)
	SourceTag      uint32 // +40: season-versioned source enum
	PingNumber     uint32 // +44: 1..5 per-player ping number (0 on red scans)
	KindCode       uint32 // +48: 6=red, 1=smart, 2=marker, 3=yellow
	Cleared        bool   // +52: 1 iff Pos == (0,0,0)
}

// KindName returns "red", "smart", or "yellow".
func (m MarkerPing) KindName() string {
	switch m.KindCode {
	case 6:
		return "red"
	case 1:
		return "smart"
	default:
		return "yellow"
	}
}

// MarkerTrackedEntity is one 42-byte secondary keyed lifecycle record in
// MarkerChannel (e.g. Solis SPEC-IO electronic gadget scan markers).
type MarkerTrackedEntity struct {
	Action   uint32     // 1=create, 2=remove, 3=update
	MarkerID uint32     // round-local marker index
	EntityID uint64     // EntityChannel entity ref (0 on remove)
	Updated  bool       // +21: true on action==3 updates
	Pos      [3]float32 // world position (0 on remove)
	Category uint32     // +38 (1)
}

// MarkerFrame is one decoded MarkerChannel payload:
//
//	[u16 cnt1][cnt1 x (55 B | 112 B)][u16 cnt2][cnt2 x 42 B]
type MarkerFrame struct {
	Stride         int // 55 (compact) or 112 (extended)
	Pings          []MarkerPing
	SecondaryCount int
	Secondary      []MarkerTrackedEntity
}

// DecodeMarkerChannel decodes one exact MarkerChannel payload.
func DecodeMarkerChannel(b []byte) (MarkerFrame, error) {
	if len(b) < 4 {
		return MarkerFrame{}, errShort
	}
	cnt1 := int(binary.LittleEndian.Uint16(b[:2]))
	for _, cfg := range [2][2]int{{55, 0}, {112, 48}} {
		sz, poff := cfg[0], cfg[1]
		o2 := 2 + cnt1*sz
		if o2+2 > len(b) {
			continue
		}
		cnt2 := int(binary.LittleEndian.Uint16(b[o2:]))
		if len(b)-(o2+2) != cnt2*42 {
			continue
		}
		pings := make([]MarkerPing, 0, cnt1)
		for k := 0; k < cnt1; k++ {
			it := 2 + k*sz + poff
			x, y, z := f32(b, it), f32(b, it+4), f32(b, it+8)
			if !validWorldPos(x, y, z) {
				continue
			}
			ping := MarkerPing{
				Pos:            [3]float32{x, y, z},
				TargetObjectID: binary.LittleEndian.Uint64(b[it+24:]),
				Flag:           binary.LittleEndian.Uint32(b[it+32:]),
				Channel:        binary.LittleEndian.Uint32(b[it+36:]),
				SourceTag:      binary.LittleEndian.Uint32(b[it+40:]),
				PingNumber:     binary.LittleEndian.Uint32(b[it+44:]),
				KindCode:       binary.LittleEndian.Uint32(b[it+48:]),
				Cleared:        b[it+52] == 1,
			}
			if id := binary.LittleEndian.Uint64(b[it+16:]); ping.Flag == 0 {
				ping.OwnerID = id
			} else {
				ping.TargetRef = id
			}
			pings = append(pings, ping)
		}
		var secondary []MarkerTrackedEntity
		if cnt2 > 0 {
			secondary = make([]MarkerTrackedEntity, 0, cnt2)
			for k := 0; k < cnt2; k++ {
				s := o2 + 2 + k*42
				secondary = append(secondary, MarkerTrackedEntity{
					Action:   binary.LittleEndian.Uint32(b[s:]),
					MarkerID: binary.LittleEndian.Uint32(b[s+4:]),
					EntityID: binary.LittleEndian.Uint64(b[s+12:]),
					Updated:  b[s+21] != 0,
					Pos:      [3]float32{f32(b, s+22), f32(b, s+26), f32(b, s+30)},
					Category: binary.LittleEndian.Uint32(b[s+38:]),
				})
			}
		}
		return MarkerFrame{Stride: sz, Pings: pings, SecondaryCount: cnt2, Secondary: secondary}, nil
	}
	return MarkerFrame{}, errShort
}

// ============================================================================
// FXChannel (0x3D6AEEF5) — Bit-0 VFX Spawns & Bit-4 World Positions
// ============================================================================

// FXSpawn is one decoded bit-0 VFX spawn record, optionally paired with its
// bit-4 world position (parameter 0x31B59556).
type FXSpawn struct {
	Hash       uint32
	SubHash    uint32
	EntityA    uint64
	InstanceID uint32
	EntityB    uint64 // populated in 36-byte stride (Y10S4+)
	HasPos     bool
	Pos        [3]float32
}

// fxEntry is one parsed FXChannel payload shared by DecodeFXSpawns and Effects.
type fxEntry struct {
	spawns      []FXSpawn
	posUpdates  []fxPosUpdate
	ends        []uint32
	cloudPoints []fxCloudPoint
}

type fxPosUpdate struct {
	instanceID uint32
	pos        [3]float32
}

type fxCloudPoint struct {
	instanceID uint32
	pos        [3]float32
}

// DecodeFXSpawns decodes bit-0 VFX spawns and bit-4 0x31B59556 world positions
// from an FXChannel payload across all four seasonal wire eras: 1-byte mask
// (36 B Y11S1+ and 24 B Y9S1-Y10S4), 2-byte mask (24 B Y8S2), and headerless
// 7-list (24 B Y8S1).
func DecodeFXSpawns(b []byte) ([]FXSpawn, error) {
	if len(b) == 0 {
		return nil, nil
	}
	ent, ok := parseFXEntry(b)
	if !ok {
		return nil, errShort
	}
	return ent.spawns, nil
}

func parseFXEntry(b []byte) (fxEntry, bool) {
	if len(b) == 0 {
		return fxEntry{}, true
	}
	for _, twoByte := range []bool{false, true} {
		for _, stride := range []int{36, 24} {
			if res, ok := decodeFXFlagged(b, twoByte, stride); ok {
				return res, true
			}
		}
	}
	if res, ok := decodeFXHeaderless24(b); ok {
		return res, true
	}
	return fxEntry{}, false
}

// decodeFXHeaderless24 decodes the Y8S1 headerless 7-list FXChannel era:
// 7 unconditional u32-counted lists in order: spawns (24 B), ints (12 B),
// floats (12 B), vec4s (24 B), quats (24 B), stops (7 B), cloud lists.
func decodeFXHeaderless24(b []byte) (fxEntry, bool) {
	p := 0
	if p+4 > len(b) {
		return fxEntry{}, false
	}
	cntU := binary.LittleEndian.Uint32(b[p:])
	p += 4
	if cntU > maxAuxItems || int(cntU) > (len(b)-p)/24 {
		return fxEntry{}, false
	}
	cnt := int(cntU)
	var out fxEntry
	out.spawns = make([]FXSpawn, 0, cnt)
	instIdx := make(map[uint32]int, cnt)
	for i := 0; i < cnt; i++ {
		sp := FXSpawn{
			Hash:       binary.LittleEndian.Uint32(b[p:]),
			SubHash:    binary.LittleEndian.Uint32(b[p+4:]),
			EntityA:    binary.LittleEndian.Uint64(b[p+8:]),
			InstanceID: binary.LittleEndian.Uint32(b[p+16:]),
		}
		instIdx[sp.InstanceID] = len(out.spawns)
		out.spawns = append(out.spawns, sp)
		p += 24
	}
	for _, sz := range [2]int{12, 12} {
		if p+4 > len(b) {
			return fxEntry{}, false
		}
		nU := binary.LittleEndian.Uint32(b[p:])
		p += 4
		if nU > uint32((len(b)-p)/sz) {
			return fxEntry{}, false
		}
		p += int(nU) * sz
	}
	if p+4 > len(b) {
		return fxEntry{}, false
	}
	nv4U := binary.LittleEndian.Uint32(b[p:])
	p += 4
	if nv4U > maxAuxItems || int(nv4U) > (len(b)-p)/24 {
		return fxEntry{}, false
	}
	nv4 := int(nv4U)
	for i := 0; i < nv4; i++ {
		inst := binary.LittleEndian.Uint32(b[p:])
		par := binary.LittleEndian.Uint32(b[p+4:])
		x, y, z := f32(b, p+8), f32(b, p+12), f32(b, p+16)
		if par == VFXWorldPosHash && validWorldPos(x, y, z) {
			pos := [3]float32{x, y, z}
			out.posUpdates = append(out.posUpdates, fxPosUpdate{instanceID: inst, pos: pos})
			if idx, ok := instIdx[inst]; ok {
				out.spawns[idx].HasPos = true
				out.spawns[idx].Pos = pos
			}
		}
		p += 24
	}
	if p+4 > len(b) {
		return fxEntry{}, false
	}
	nqU := binary.LittleEndian.Uint32(b[p:])
	p += 4
	if nqU > uint32((len(b)-p)/24) {
		return fxEntry{}, false
	}
	p += int(nqU) * 24
	if p+4 > len(b) {
		return fxEntry{}, false
	}
	neU := binary.LittleEndian.Uint32(b[p:])
	p += 4
	if neU > uint32((len(b)-p)/7) {
		return fxEntry{}, false
	}
	for i := 0; i < int(neU); i++ {
		out.ends = append(out.ends, binary.LittleEndian.Uint32(b[p:]))
		p += 7
	}
	if p+4 > len(b) {
		return fxEntry{}, false
	}
	ncU := binary.LittleEndian.Uint32(b[p:])
	p += 4
	if ncU > maxAuxItems {
		return fxEntry{}, false
	}
	nc := int(ncU)
	for i := 0; i < nc; i++ {
		if p+12 > len(b) {
			return fxEntry{}, false
		}
		inst := binary.LittleEndian.Uint32(b[p:])
		vcU := binary.LittleEndian.Uint32(b[p+8:])
		p += 12
		if vcU > uint32((len(b)-p)/16) {
			return fxEntry{}, false
		}
		for j := 0; j < int(vcU); j++ {
			x, y, z := f32(b, p), f32(b, p+4), f32(b, p+8)
			if validWorldPos(x, y, z) {
				out.cloudPoints = append(out.cloudPoints, fxCloudPoint{instanceID: inst, pos: [3]float32{x, y, z}})
			}
			p += 16
		}
	}
	if p != len(b) {
		return fxEntry{}, false
	}
	return out, true
}

func decodeFXFlagged(b []byte, twoByte bool, stride int) (fxEntry, bool) {
	var fl uint16
	var p int
	if twoByte {
		if len(b) < 2 {
			return fxEntry{}, false
		}
		fl = binary.LittleEndian.Uint16(b[:2])
		p = 2
	} else {
		fl = uint16(b[0])
		p = 1
	}
	var out fxEntry
	instIdx := map[uint32]int{}
	if fl&0x01 != 0 {
		if p+4 > len(b) {
			return fxEntry{}, false
		}
		cntU := binary.LittleEndian.Uint32(b[p:])
		p += 4
		if cntU > maxAuxItems || int(cntU) > (len(b)-p)/stride {
			return fxEntry{}, false
		}
		cnt := int(cntU)
		out.spawns = make([]FXSpawn, 0, cnt)
		for i := 0; i < cnt; i++ {
			sp := FXSpawn{
				Hash:       binary.LittleEndian.Uint32(b[p:]),
				SubHash:    binary.LittleEndian.Uint32(b[p+4:]),
				EntityA:    binary.LittleEndian.Uint64(b[p+8:]),
				InstanceID: binary.LittleEndian.Uint32(b[p+16:]),
			}
			if stride == 36 {
				sp.EntityB = binary.LittleEndian.Uint64(b[p+24:])
			}
			instIdx[sp.InstanceID] = len(out.spawns)
			out.spawns = append(out.spawns, sp)
			p += stride
		}
	}
	for _, bit := range []uint16{0x04, 0x08} {
		if fl&bit != 0 {
			if p+4 > len(b) {
				return fxEntry{}, false
			}
			nU := binary.LittleEndian.Uint32(b[p:])
			p += 4
			if nU > uint32((len(b)-p)/12) {
				return fxEntry{}, false
			}
			p += int(nU) * 12
		}
	}
	if fl&0x10 != 0 {
		if p+4 > len(b) {
			return fxEntry{}, false
		}
		nU := binary.LittleEndian.Uint32(b[p:])
		p += 4
		if nU > maxAuxItems || int(nU) > (len(b)-p)/24 {
			return fxEntry{}, false
		}
		n := int(nU)
		for i := 0; i < n; i++ {
			inst := binary.LittleEndian.Uint32(b[p:])
			par := binary.LittleEndian.Uint32(b[p+4:])
			x, y, z := f32(b, p+8), f32(b, p+12), f32(b, p+16)
			if par == VFXWorldPosHash && validWorldPos(x, y, z) {
				pos := [3]float32{x, y, z}
				out.posUpdates = append(out.posUpdates, fxPosUpdate{instanceID: inst, pos: pos})
				if idx, ok := instIdx[inst]; ok {
					out.spawns[idx].HasPos = true
					out.spawns[idx].Pos = pos
				}
			}
			p += 24
		}
	}
	if fl&0x20 != 0 {
		if p+4 > len(b) {
			return fxEntry{}, false
		}
		nU := binary.LittleEndian.Uint32(b[p:])
		p += 4
		if nU > uint32((len(b)-p)/24) {
			return fxEntry{}, false
		}
		p += int(nU) * 24
	}
	if fl&0x02 != 0 {
		if p+4 > len(b) {
			return fxEntry{}, false
		}
		nU := binary.LittleEndian.Uint32(b[p:])
		p += 4
		if nU > uint32((len(b)-p)/7) {
			return fxEntry{}, false
		}
		for i := 0; i < int(nU); i++ {
			out.ends = append(out.ends, binary.LittleEndian.Uint32(b[p:]))
			p += 7
		}
	}
	if fl&0x40 != 0 {
		if p+4 > len(b) {
			return fxEntry{}, false
		}
		nU := binary.LittleEndian.Uint32(b[p:])
		p += 4
		if nU > maxAuxItems || nU > uint32((len(b)-p)/12) {
			return fxEntry{}, false
		}
		n := int(nU)
		for i := 0; i < n; i++ {
			if p+12 > len(b) {
				return fxEntry{}, false
			}
			inst := binary.LittleEndian.Uint32(b[p:])
			vcU := binary.LittleEndian.Uint32(b[p+8:])
			p += 12
			if vcU > uint32((len(b)-p)/16) {
				return fxEntry{}, false
			}
			for j := 0; j < int(vcU); j++ {
				x, y, z := f32(b, p), f32(b, p+4), f32(b, p+8)
				if validWorldPos(x, y, z) {
					out.cloudPoints = append(out.cloudPoints, fxCloudPoint{instanceID: inst, pos: [3]float32{x, y, z}})
				}
				p += 16
			}
		}
	}
	if fl&0x80 != 0 {
		if p+4 > len(b) {
			return fxEntry{}, false
		}
		nU := binary.LittleEndian.Uint32(b[p:])
		p += 4
		if nU > maxAuxItems || nU > uint32((len(b)-p)/6) {
			return fxEntry{}, false
		}
		n := int(nU)
		for i := 0; i < n; i++ {
			if p >= len(b) {
				return fxEntry{}, false
			}
			var sz int
			switch b[p] {
			case 1:
				sz = 34
			case 2:
				sz = 6
			case 3:
				sz = 41
			default:
				return fxEntry{}, false
			}
			if p+sz > len(b) {
				return fxEntry{}, false
			}
			p += sz
		}
	}
	if p != len(b) {
		return fxEntry{}, false
	}
	return out, true
}

// DecodeFXSpawnsVersioned decodes an FXChannel payload of the given
// code version. Before Y8S2 (measured on Y8S1, codes 7422506 and
// 7441957) it accepts only the headerless 7-list layout
// (decodeFXHeaderless24: no mask byte, lists 0, 2, 3, 4, 5, 1 and 6
// always present in that order, list 0 with the 24 B stride, no
// list 7). From Y8S2 on, and for an unknown version (codeVer == 0),
// it is DecodeFXSpawns, which also recognises the headerless layout
// by its shape.
//
// Two contributors found this layout independently. The second
// measurement, on the public r6-dissect test corpus: 9 747/9 747
// Y8S1 entries and 3/3 prelude blocks read exactly; the list-5
// records are unit quaternions (55 930/55 930) and the list-0 word
// at +16 is the channel-wide event counter, increasing by exactly 1
// per record across the stream (3 783/3 783 steps). List 6's count
// was 0 in every measured Y8S1 payload, so its record shape is not
// verified there.
func DecodeFXSpawnsVersioned(b []byte, codeVer int) ([]FXSpawn, error) {
	if len(b) == 0 {
		return nil, nil
	}
	if codeVer != 0 && codeVer < CodeY8S2 {
		if res, ok := decodeFXHeaderless24(b); ok {
			return res.spawns, nil
		}
		return nil, errShort
	}
	return DecodeFXSpawns(b)
}

// ============================================================================
// SoundChannel (0xD354FE63) — List-0 Wwise Events & List-1 3D Positions
// ============================================================================

// SoundEvent is one decoded SoundChannel list-0 record, including any inline
// 38-byte Wwise extension slots (3P and 1P event IDs, max audible distance,
// and authored duration).
type SoundEvent struct {
	SoundObj uint64 // emitter ref (joined by List 1 positions and List 7 stop events)
	SoundUID uint64 // Forge Sound-Notify / sound asset UID
	// Deprecated: H-309 was falsified across Y9S4-Y11S4 (+28..+35 is u8 0x00 +
	// 7 B uninitialized stack/struct padding). Left zeroed; use SoundFrame.Positions (List 1).
	PosXY        [2]float32
	KeyA         uint16 // low 16 bits of AkPlayingID (+36)
	Seq          uint16 // high 16 bits of AkPlayingID (+38)
	CarrierRef   uint64
	Category     uint32
	WwiseEvent3P uint32  // first 38-byte extension slot +0
	WwiseEvent1P uint32  // second 38-byte extension slot +0
	MaxDistance  float32 // sqrt(max_dist_sq) from extension slot +8 (0 if absent/unlimited)
	DurationSec  float32 // authored duration in seconds from extension slot +16 (0 if absent)
}

// PlayingID returns the 32-bit AkPlayingID handle joined by List 7 StopEvent.
func (e SoundEvent) PlayingID() uint32 {
	return uint32(e.KeyA) | uint32(e.Seq)<<16
}

// SoundPosition is one decoded SoundChannel list-1 3D emitter position.
type SoundPosition struct {
	SoundObj uint64
	Pos      [3]float32
}

// SoundStop is one list-7 record: the end of the list-0 sound with the same
// SoundObj, KeyA and Seq (H-330).
type SoundStop struct {
	SoundObj uint64
	KeyA     uint16
	Seq      uint16
}

// SoundFrame holds list-0 sound start events, list-1 3D sound positions and
// list-7 sound ends.
type SoundFrame struct {
	Events    []SoundEvent
	Positions []SoundPosition
	Stops     []SoundStop
}

// DecodeSoundChannel decodes list-0 sound starts (including 38-byte Wwise
// extension slots) and list-1 3D positions from a Y9S4+/Y11 SoundChannel payload.
func DecodeSoundChannel(b []byte) (SoundFrame, error) {
	if len(b) < 2 {
		return SoundFrame{}, errShort
	}
	fl := binary.LittleEndian.Uint16(b[:2])
	if fl&^0x00FF != 0 {
		return SoundFrame{}, errShort
	}
	cur := 2
	var out SoundFrame
	if fl&0x0001 != 0 {
		if cur+2 > len(b) {
			return SoundFrame{}, errShort
		}
		n := int(binary.LittleEndian.Uint16(b[cur:]))
		cur += 2
		out.Events = make([]SoundEvent, 0, n)
		for i := 0; i < n; i++ {
			if cur+56 > len(b) {
				return SoundFrame{}, errShort
			}
			ev := SoundEvent{
				SoundObj:   binary.LittleEndian.Uint64(b[cur:]),
				SoundUID:   binary.LittleEndian.Uint64(b[cur+12:]),
				KeyA:       binary.LittleEndian.Uint16(b[cur+36:]),
				Seq:        binary.LittleEndian.Uint16(b[cur+38:]),
				CarrierRef: binary.LittleEndian.Uint64(b[cur+40:]),
				Category:   binary.LittleEndian.Uint32(b[cur+48:]),
			}
			cur += 56
			var wwise [2]uint32
			for slot := 0; slot < 2; slot++ {
				if cur >= len(b) {
					return SoundFrame{}, errShort
				}
				kn := int(b[cur])
				if kn > 1 {
					return SoundFrame{}, errShort
				}
				cur++
				if kn == 1 {
					if cur >= len(b) {
						return SoundFrame{}, errShort
					}
					tag := b[cur]
					cur++
					if tag != 0xFF {
						if cur+38 > len(b) {
							return SoundFrame{}, errShort
						}
						wwise[slot] = binary.LittleEndian.Uint32(b[cur:])
						if slot == 0 {
							distSq := f32(b, cur+8)
							if distSq > 0 && distSq < 1e9 {
								ev.MaxDistance = float32(math.Sqrt(float64(distSq)))
							}
							dur := f32(b, cur+16)
							if !math.IsNaN(float64(dur)) && !math.IsInf(float64(dur), 0) && dur > 0 && dur < 1e6 {
								ev.DurationSec = dur
							}
						}
						cur += 38
					}
				}
			}
			ev.WwiseEvent3P, ev.WwiseEvent1P = wwise[0], wwise[1]
			out.Events = append(out.Events, ev)
		}
	}
	if fl&0x0002 != 0 {
		if cur+2 > len(b) {
			return SoundFrame{}, errShort
		}
		n := int(binary.LittleEndian.Uint16(b[cur:]))
		cur += 2
		if cur+n*24 > len(b) {
			return SoundFrame{}, errShort
		}
		out.Positions = make([]SoundPosition, 0, n)
		for i := 0; i < n; i++ {
			sobj := binary.LittleEndian.Uint64(b[cur:])
			x, y, z := f32(b, cur+8), f32(b, cur+12), f32(b, cur+16)
			if validWorldPos(x, y, z) {
				out.Positions = append(out.Positions, SoundPosition{SoundObj: sobj, Pos: [3]float32{x, y, z}})
			}
			cur += 24
		}
	}
	// Validate remaining list lengths so malformed buffers are rejected cleanly.
	remSizes := [6]int{24, 16, 16, 11, 8, 12} // bits 2..7
	for bit := 2; bit < 8; bit++ {
		if fl&(1<<uint(bit)) == 0 {
			continue
		}
		if cur+2 > len(b) {
			return SoundFrame{}, errShort
		}
		n := int(binary.LittleEndian.Uint16(b[cur:]))
		cur += 2
		if cur+n*remSizes[bit-2] > len(b) {
			return SoundFrame{}, errShort
		}
		if bit == 7 {
			for i := 0; i < n; i++ {
				r := b[cur+12*i:]
				out.Stops = append(out.Stops, SoundStop{
					SoundObj: binary.LittleEndian.Uint64(r),
					KeyA:     binary.LittleEndian.Uint16(r[8:]),
					Seq:      binary.LittleEndian.Uint16(r[10:]),
				})
			}
		}
		cur += n * remSizes[bit-2]
	}
	if cur != len(b) {
		return SoundFrame{}, errShort
	}
	return out, nil
}

// ============================================================================
// TimelineChannel (0x832DE4EE) — Y9S2 compact multi-list format
// ============================================================================

// TimelineKillY9S2 is one 21-byte kill record from a Y9S2 TimelineChannel
// payload: [u32 tick][u32 kind][u64 killer ref][u32 side][u8 ordinal].
// Kind is 1 on every record of the measured corpus. KillerRef is a per-round
// pawn/source ref (it changes every round; it is not an account id). Side is
// the team side carried by the record (3 or 4), constant per killer within a
// round; which team's side it is cannot be distinguished on the measured
// corpus (probable: the victim's). Ordinal is the killer's sequential kill
// count within the round, starting at 1.
type TimelineKillY9S2 struct {
	Tick      uint32
	Kind      uint32
	KillerRef uint64
	Side      uint32
	Ordinal   byte
}

// TimelinePhaseY9S2 is one 8-byte flow record from a Y9S2 TimelineChannel
// payload: [u32 tick][u32 code]. Measured anchors (4 rounds): code 1 is
// always the first record (tick 2, round start), code 2 lands within 17
// ticks of the HUD clock's action-phase start, code 3 is always the last
// record (round end). Codes 4 and 5 are unmeasured.
type TimelinePhaseY9S2 struct {
	Tick uint32
	Code uint32
}

// TimelineY9S2Frame holds the two lists of the Y9S2 TimelineChannel format.
type TimelineY9S2Frame struct {
	Kills  []TimelineKillY9S2
	Phases []TimelinePhaseY9S2
}

// DecodeTimelineY9S2 decodes a Y9S2 (measured on Y9S2_Beta01, code 8365666)
// TimelineChannel payload exactly:
//
//	[u32 0][u32 nk][nk x 21 B kills][u32 np][np x 8 B phases]
//
// The channel re-sends the full cumulative lists on each update. The leading
// word is 0 on every measured payload (29/29 across 4 rounds); a non-zero
// value would head a first list whose record size is unmeasured, so it is
// rejected. Kills match the rounds' PlayerLifeState -> 4 (death) transitions
// 25/25, the timeline tick 0..7 ticks before the transition; -> 3 (DBNO)
// transitions have no kill record. The flat 57 B format is measured again at
// Y10S3 (code 9319182), so this compact layout is a Y9S2-era island as far as
// measured.
func DecodeTimelineY9S2(b []byte) (TimelineY9S2Frame, error) {
	c := &cursor{b: b, p: 0, e: len(b)}
	var out TimelineY9S2Frame
	if z := c.u32(); c.bad || z != 0 {
		return TimelineY9S2Frame{}, errShort
	}
	nk := int(c.u32())
	if c.bad || nk < 0 || nk > maxAuxItems {
		return TimelineY9S2Frame{}, errShort
	}
	for i := 0; i < nk && !c.bad; i++ {
		k := TimelineKillY9S2{
			Tick:      c.u32(),
			Kind:      c.u32(),
			KillerRef: c.u64(),
			Side:      c.u32(),
			Ordinal:   byte(c.u8()),
		}
		if !c.bad {
			out.Kills = append(out.Kills, k)
		}
	}
	np := int(c.u32())
	if c.bad || np < 0 || np > maxAuxItems {
		return TimelineY9S2Frame{}, errShort
	}
	for i := 0; i < np && !c.bad; i++ {
		ph := TimelinePhaseY9S2{Tick: c.u32(), Code: c.u32()}
		if !c.bad {
			out.Phases = append(out.Phases, ph)
		}
	}
	if c.bad || c.p != c.e {
		return TimelineY9S2Frame{}, errShort
	}
	return out, nil
}

// TimelineY11S2Frame holds the five sequential lists of the Y11S2 TimelineChannel format.
type TimelineY11S2Frame struct {
	Kills    []TimelineEventY11S3
	Downs    []TimelineEventY11S3
	Revives  []TimelineEventY11S3
	Phases   []TimelineEventY11S3
	Defusers []TimelineEventY11S3
}

// DecodeTimelineY11S2 decodes the Y11S2 5-list TimelineChannel payload:
// kills (65 B each), downs (52 B each), revives (52 B each), phases (8 B each),
// and defusers (36 B each: tick u32, kind u32, source u64, seat 20 B).
// A second, independent measurement on Y11S2_Alpha04 (code 9838928): all 19
// payloads of two public rounds frame exactly with the fifth list, kills match
// the rounds' PlayerLifeState -> 4 transitions 17/17 and downs the -> 3
// transitions 3/3 (timeline tick 0..6 ticks before the transition). The
// defuser list holds exactly one kind 1 and, 841-842 ticks later (~7 s, the
// plant time), one kind 2 by the same actor (probable: plant start, planted).
// The revive list is empty there; its 52 B shape is kept unverified.
func DecodeTimelineY11S2(b []byte) (TimelineY11S2Frame, error) {
	c := &cursor{b: b, p: 0, e: len(b)}
	readSeat := func() TimelineSeat {
		pid := c.u64()
		img := c.u64()
		side := c.u32()
		return TimelineSeat{PlayerID: pid, ImageID: img, Side: side}
	}
	var out TimelineY11S2Frame
	nk := int(c.u32())
	if c.bad || nk < 0 || nk > maxAuxItems {
		return TimelineY11S2Frame{}, errShort
	}
	for i := 0; i < nk && !c.bad; i++ {
		tk := c.u32()
		kind := c.u32()
		actor := readSeat()
		target := readSeat()
		wep := c.u64()
		src := c.u64()
		hs := c.u8() != 0
		kTag := byte(1)
		if kind == 3 {
			kTag = 2 // teamkill
		}
		out.Kills = append(out.Kills, TimelineEventY11S3{
			Kind: kTag, Tick: tk, WeaponID: wep, SourceID: src, Actor: actor, Target: target, Headshot: hs,
		})
	}
	for _, dst := range [2]*[]TimelineEventY11S3{&out.Downs, &out.Revives} {
		n := int(c.u32())
		if c.bad || n < 0 || n > maxAuxItems {
			return TimelineY11S2Frame{}, errShort
		}
		kTag := byte(5)
		if dst == &out.Revives {
			kTag = 7
		}
		for i := 0; i < n && !c.bad; i++ {
			tk := c.u32()
			actor := readSeat()
			target := readSeat()
			src := c.u64()
			*dst = append(*dst, TimelineEventY11S3{Kind: kTag, Tick: tk, SourceID: src, Actor: actor, Target: target})
		}
	}
	np := int(c.u32())
	if c.bad || np < 0 || np > maxAuxItems {
		return TimelineY11S2Frame{}, errShort
	}
	for i := 0; i < np && !c.bad; i++ {
		tk := c.u32()
		ph := c.u32()
		out.Phases = append(out.Phases, TimelineEventY11S3{Kind: 9, Tick: tk, PhaseRaw: ph})
	}
	nd := int(c.u32())
	if c.bad || nd < 0 || nd > maxAuxItems {
		return TimelineY11S2Frame{}, errShort
	}
	for i := 0; i < nd && !c.bad; i++ {
		tk := c.u32()
		kind := c.u32()
		src := c.u64()
		seat := readSeat()
		out.Defusers = append(out.Defusers, TimelineEventY11S3{
			Kind: 10, Tick: tk, SourceID: src, Actor: seat, ActionKind: byte(kind),
		})
	}
	if c.bad || c.p != c.e {
		return TimelineY11S2Frame{}, errShort
	}
	return out, nil
}

// DecodeSoundChannelVersioned decodes list-0 sound starts and list-1 positions
// across pre-Y8S2 (37 B prefix, 1 slot, L5=8/L6=4), Y8S2-Y9S1 (53 B prefix,
// 2 slots, L5=8/L6=4), and Y9S4+/Y11 (56 B prefix, 2 slots, L5=11/L6=8).
func DecodeSoundChannelVersioned(b []byte, codeVer int) (SoundFrame, error) {
	if codeVer == 0 || codeVer >= CodeY9S4 {
		return DecodeSoundChannel(b)
	}
	prefixLen := 53
	nOpts := 2
	catOff := 48
	if codeVer < CodeY8S2 {
		prefixLen = 37
		nOpts = 1
		catOff = 32
	}
	if len(b) < 2 {
		return SoundFrame{}, errShort
	}
	fl := binary.LittleEndian.Uint16(b[:2])
	if fl&^0x00FF != 0 {
		return SoundFrame{}, errShort
	}
	cur := 2
	var out SoundFrame
	if fl&0x0001 != 0 {
		if cur+2 > len(b) {
			return SoundFrame{}, errShort
		}
		n := int(binary.LittleEndian.Uint16(b[cur:]))
		cur += 2
		out.Events = make([]SoundEvent, 0, n)
		for i := 0; i < n; i++ {
			if cur+prefixLen > len(b) {
				return SoundFrame{}, errShort
			}
			ev := SoundEvent{
				SoundObj: binary.LittleEndian.Uint64(b[cur:]),
				Category: binary.LittleEndian.Uint32(b[cur+catOff:]),
			}
			if prefixLen >= 53 {
				ev.SoundUID = binary.LittleEndian.Uint64(b[cur+12:])
				ev.PosXY = [2]float32{f32(b, cur+28), f32(b, cur+32)}
				ev.KeyA = binary.LittleEndian.Uint16(b[cur+36:])
				ev.Seq = binary.LittleEndian.Uint16(b[cur+38:])
				ev.CarrierRef = binary.LittleEndian.Uint64(b[cur+40:])
			}
			cur += prefixLen
			var wwise [2]uint32
			for slot := 0; slot < nOpts; slot++ {
				if cur >= len(b) {
					return SoundFrame{}, errShort
				}
				kn := int(b[cur])
				if kn > 1 {
					return SoundFrame{}, errShort
				}
				cur++
				if kn == 1 {
					if cur >= len(b) {
						return SoundFrame{}, errShort
					}
					tag := b[cur]
					cur++
					if tag != 0xFF {
						if cur+38 > len(b) {
							return SoundFrame{}, errShort
						}
						wwise[slot] = binary.LittleEndian.Uint32(b[cur:])
						if slot == 0 {
							distSq := f32(b, cur+8)
							if distSq > 0 && distSq < 1e9 {
								ev.MaxDistance = float32(math.Sqrt(float64(distSq)))
							}
							dur := f32(b, cur+16)
							if !math.IsNaN(float64(dur)) && !math.IsInf(float64(dur), 0) && dur > 0 && dur < 1e6 {
								ev.DurationSec = dur
							}
						}
						cur += 38
					}
				}
			}
			ev.WwiseEvent3P, ev.WwiseEvent1P = wwise[0], wwise[1]
			out.Events = append(out.Events, ev)
		}
	}
	if fl&0x0002 != 0 {
		if cur+2 > len(b) {
			return SoundFrame{}, errShort
		}
		n := int(binary.LittleEndian.Uint16(b[cur:]))
		cur += 2
		if cur+n*24 > len(b) {
			return SoundFrame{}, errShort
		}
		out.Positions = make([]SoundPosition, 0, n)
		for i := 0; i < n; i++ {
			sobj := binary.LittleEndian.Uint64(b[cur:])
			x, y, z := f32(b, cur+8), f32(b, cur+12), f32(b, cur+16)
			if validWorldPos(x, y, z) {
				out.Positions = append(out.Positions, SoundPosition{SoundObj: sobj, Pos: [3]float32{x, y, z}})
			}
			cur += 24
		}
	}
	// Pre-Y9S4 (V7 Y8S1-Y8S2 and V8 Y9S1) uses L5=8 B and L6=4 B.
	remSizes := [6]int{24, 16, 16, 8, 4, 12} // bits 2..7
	for bit := 2; bit < 8; bit++ {
		if fl&(1<<uint(bit)) == 0 {
			continue
		}
		if cur+2 > len(b) {
			return SoundFrame{}, errShort
		}
		n := int(binary.LittleEndian.Uint16(b[cur:]))
		cur += 2
		if cur+n*remSizes[bit-2] > len(b) {
			return SoundFrame{}, errShort
		}
		if bit == 7 {
			for i := 0; i < n; i++ {
				r := b[cur+12*i:]
				out.Stops = append(out.Stops, SoundStop{
					SoundObj: binary.LittleEndian.Uint64(r),
					KeyA:     binary.LittleEndian.Uint16(r[8:]),
					Seq:      binary.LittleEndian.Uint16(r[10:]),
				})
			}
		}
		cur += n * remSizes[bit-2]
	}
	if cur != len(b) {
		return SoundFrame{}, errShort
	}
	return out, nil
}

// ============================================================================
// CameraEffectChannel (0xF43A4E01) — Dokkaebi Logic Bomb / Jegeo Payload
// ============================================================================

// CameraEffectRecord is one 16-byte record in CameraEffectChannel.
// Kind is 0x00000013163EF7B1 in pre-Y11S2 (Logic Bomb) and 0 in Y11S2+ (Jegeo Payload).
type CameraEffectRecord struct {
	Kind            uint64
	TargetAccountID uint64 // affected defender's Header.Player.ID
}

// CameraEffectFrame holds the ended and started effect lists of one CameraEffectChannel payload.
type CameraEffectFrame struct {
	Ended   []CameraEffectRecord
	Started []CameraEffectRecord
}

// DecodeCameraEffectChannel decodes one exact CameraEffectChannel payload:
//
//	[u32 n_end][n_end x 16 B][u32 n_start][n_start x 16 B]
func DecodeCameraEffectChannel(b []byte) (CameraEffectFrame, error) {
	if len(b) < 8 {
		return CameraEffectFrame{}, errShort
	}
	n1 := int(binary.LittleEndian.Uint32(b[:4]))
	if n1 < 0 || n1 > maxAuxItems || 8+16*n1 > len(b) {
		return CameraEffectFrame{}, errShort
	}
	var out CameraEffectFrame
	if n1 > 0 {
		out.Ended = make([]CameraEffectRecord, n1)
		for i := 0; i < n1; i++ {
			off := 4 + 16*i
			out.Ended[i] = CameraEffectRecord{
				Kind:            binary.LittleEndian.Uint64(b[off:]),
				TargetAccountID: binary.LittleEndian.Uint64(b[off+8:]),
			}
		}
	}
	p := 4 + 16*n1
	n2 := int(binary.LittleEndian.Uint32(b[p:]))
	p += 4
	if n2 < 0 || n2 > maxAuxItems || p+16*n2 != len(b) {
		return CameraEffectFrame{}, errShort
	}
	if n2 > 0 {
		out.Started = make([]CameraEffectRecord, n2)
		for i := 0; i < n2; i++ {
			off := p + 16*i
			out.Started[i] = CameraEffectRecord{
				Kind:            binary.LittleEndian.Uint64(b[off:]),
				TargetAccountID: binary.LittleEndian.Uint64(b[off+8:]),
			}
		}
	}
	return out, nil
}
