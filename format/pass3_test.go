package format_test

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"math"
	"testing"

	"github.com/SorrowXXX/r6-rec-reverse/format"
	"github.com/SorrowXXX/r6-rec-reverse/internal/rectest"
	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

func TestHUDPropertyCatalogCRC32AndSorted(t *testing.T) {
	if len(format.HUDPropertyCatalog) < 260 {
		t.Fatalf("unexpected catalog size %d", len(format.HUDPropertyCatalog))
	}
	literal := 0
	alias := 0
	for i, e := range format.HUDPropertyCatalog {
		if i > 0 && format.HUDPropertyCatalog[i-1].Hash >= e.Hash {
			t.Fatalf("catalog not strictly ascending at %d: 0x%08X >= 0x%08X", i, format.HUDPropertyCatalog[i-1].Hash, e.Hash)
		}
		if e.LiteralCRC32 {
			got := crc32.ChecksumIEEE([]byte(e.Name))
			if got != e.Hash {
				t.Fatalf("CRC-32 mismatch for %q: got 0x%08X, want 0x%08X", e.Name, got, e.Hash)
			}
			literal++
		} else {
			if len(e.Name) == 0 || e.Name[0] != '~' {
				t.Fatalf("behavioral alias %q must start with '~'", e.Name)
			}
			alias++
		}
	}
	if literal != 433 || alias != 16 {
		t.Fatalf("got literal=%d alias=%d, want 433/16", literal, alias)
	}
}

func TestWorldChannelRoundTrip(t *testing.T) {
	in := format.WorldFrame{
		HasDuration:   true,
		DurationMs:    180000,
		HasRoundIndex: true,
		RoundIndex:    1,
		HasPhaseMask:  true,
		PhaseMask:     0x0008,
	}
	raw := rectest.EncodeWorldChannel(in)
	got, err := format.DecodeWorldChannel(raw)
	if err != nil {
		t.Fatalf("DecodeWorldChannel: %v", err)
	}
	if got != in || got.PhaseName() != "action" {
		t.Fatalf("got %+v (phase=%q), want %+v", got, got.PhaseName(), in)
	}
}

func TestTimelineY11S1AndY11S3(t *testing.T) {
	// Y11S1 57-byte record.
	var b bytes.Buffer
	var tmp [8]byte
	binary.LittleEndian.PutUint32(tmp[:4], 1)
	b.Write(tmp[:4])
	binary.LittleEndian.PutUint32(tmp[:4], 1234) // tick
	b.Write(tmp[:4])
	binary.LittleEndian.PutUint32(tmp[:4], 1) // kind
	b.Write(tmp[:4])
	binary.LittleEndian.PutUint64(tmp[:8], 0xF0000010) // source
	b.Write(tmp[:8])
	binary.LittleEndian.PutUint64(tmp[:8], 101) // killer
	b.Write(tmp[:8])
	binary.LittleEndian.PutUint64(tmp[:8], 202) // victim
	b.Write(tmp[:8])
	b.Write(make([]byte, 16))                          // extraA, extraB
	binary.LittleEndian.PutUint64(tmp[:8], 1366019316) // R4-C
	b.Write(tmp[:8])
	b.WriteByte(1) // headshot

	k1, err := format.DecodeTimelineY11S1(b.Bytes())
	if err != nil || len(k1) != 1 || k1[0].Tick != 1234 || k1[0].WeaponID != 1366019316 || !k1[0].Headshot {
		t.Fatalf("DecodeTimelineY11S1 = (%+v, %v)", k1, err)
	}

	// Y11S3+ tagged union round-trip (including 41-byte TimelineSuicide kind 3).
	seatA := format.TimelineSeat{PlayerID: 101, ImageID: 201, Side: 3}
	seatB := format.TimelineSeat{PlayerID: 102, ImageID: 202, Side: 4}
	evs := []format.TimelineEventY11S3{
		{Kind: 9, Tick: 600, PhaseRaw: 3},
		{Kind: 1, Tick: 1200, WeaponID: 1366019316, SourceID: 1, Actor: seatA, Target: seatB, Headshot: true},
		{Kind: 3, Tick: 1250, WeaponID: 133651070436, SourceID: 0xF0000010, Target: seatA},
		{Kind: 5, Tick: 1300, SourceID: 2, Actor: seatA, Target: seatB},
		{Kind: 7, Tick: 1400, SourceID: 3, Actor: seatB, Target: seatB},
		{Kind: 10, Tick: 1800, Actor: seatA, ActionKind: 0},
	}
	raw, err := rectest.EncodeTimelineY11S3(evs)
	if err != nil {
		t.Fatalf("EncodeTimelineY11S3: %v", err)
	}
	// Verify exact wire size: 4 + 9 + 62 + 41 + 53 + 53 + 26 = 248 bytes.
	if len(raw) != 4+9+62+41+53+53+26 {
		t.Fatalf("encoded Y11S3 timeline len = %d, want 248", len(raw))
	}
	got, err := format.DecodeTimelineY11S3(raw)
	if err != nil || len(got) != len(evs) || got[1].WeaponID != 1366019316 || !got[1].Headshot ||
		got[2].Kind != 3 || got[2].WeaponID != 133651070436 || got[2].Target != seatA {
		t.Fatalf("DecodeTimelineY11S3 = (%+v, %v)", got, err)
	}
}

func TestDecalMarkerFXSoundChannels(t *testing.T) {
	// DecalChannel with freeze zone.
	df := format.DecalFrame{
		Decals:      []format.DecalRecord{{SurfaceUID: 0x123456789ABC, DecalType: 4, Pos: [3]float32{1, 2, 3}}},
		FreezeZones: [][3]float32{{5, 6, 1.5}},
	}
	dfGot, err := format.DecodeDecalChannel(rectest.EncodeDecalChannel(df))
	if err != nil || len(dfGot.Decals) != 1 || len(dfGot.FreezeZones) != 1 {
		t.Fatalf("DecalChannel = (%+v, %v)", dfGot, err)
	}

	// MarkerChannel with multiple pings.
	pings := []format.MarkerPing{
		{Pos: [3]float32{10, 20, 3}, OwnerID: 0xF0000010, Channel: 3, KindCode: 6},
		{Pos: [3]float32{-4, 8, 1.2}, OwnerID: 123456, Channel: 4, KindCode: 1},
	}
	mf, err := format.DecodeMarkerChannel(rectest.EncodeMarkerChannel(pings))
	if err != nil || len(mf.Pings) != 2 || mf.Pings[0].KindName() != "red" || mf.Pings[1].KindName() != "smart" {
		t.Fatalf("MarkerChannel = (%+v, %v)", mf, err)
	}

	// FXChannel bit-0 + bit-4.
	fxIn := []format.FXSpawn{{
		Hash: format.BloodVFXHash, SubHash: 0x11223344, EntityA: 0xF0000010,
		InstanceID: 42, EntityB: 0xF0000020, HasPos: true, Pos: [3]float32{12.5, -4, 3.25},
	}}
	fxGot, err := format.DecodeFXSpawns(rectest.EncodeFXSpawns(fxIn))
	if err != nil || len(fxGot) != 1 || !fxGot[0].HasPos || fxGot[0].Pos[0] != 12.5 {
		t.Fatalf("FXChannel = (%+v, %v)", fxGot, err)
	}

	// SoundChannel list-0 + 38B Wwise extensions + list-1 positions.
	sfIn := format.SoundFrame{
		Events: []format.SoundEvent{{
			SoundObj: 0xF0000099, SoundUID: 0xAABBCCDDEEFF, PosXY: [2]float32{4, 5},
			KeyA: 7, Seq: 9, CarrierRef: 0xF0000010, Category: 4,
			WwiseEvent3P: 0x11112222, WwiseEvent1P: 0x33334444, MaxDistance: 25.0,
		}},
		Positions: []format.SoundPosition{{SoundObj: 0xF0000099, Pos: [3]float32{4, 5, 1.5}}},
	}
	sfGot, err := format.DecodeSoundChannel(rectest.EncodeSoundChannel(sfIn))
	if err != nil || len(sfGot.Events) != 1 || sfGot.Events[0].WwiseEvent3P != 0x11112222 ||
		math.Abs(float64(sfGot.Events[0].MaxDistance-25.0)) > 1e-3 || len(sfGot.Positions) != 1 {
		t.Fatalf("SoundChannel = (%+v, %v)", sfGot, err)
	}
}

func buildPlayerSpawnPayload(refs []uint64) []byte {
	var b bytes.Buffer
	var tmp [8]byte
	binary.LittleEndian.PutUint16(tmp[:2], uint16(len(refs)))
	b.Write(tmp[:2])
	for _, ref := range refs {
		var body bytes.Buffer
		binary.LittleEndian.PutUint64(tmp[:8], ref)
		body.Write(tmp[:8])          // +0 echo ref
		body.Write(make([]byte, 41)) // +8..+49 zero/pos/quat/flags/parent
		binary.LittleEndian.PutUint32(tmp[:4], 1)
		body.Write(tmp[:4]) // +49 class count = 1
		binary.LittleEndian.PutUint32(tmp[:4], 0x8FC28A7A)
		body.Write(tmp[:4])          // +53 player class hash
		body.Write(make([]byte, 12)) // asset id + 0
		binary.LittleEndian.PutUint32(tmp[:4], 23)
		body.Write(tmp[:4])                // m = 23 loadout slots, as a real player
		body.Write(make([]byte, 23*16+17)) // slots + 17 B tail

		binary.LittleEndian.PutUint64(tmp[:8], ref)
		b.Write(tmp[:8])
		binary.LittleEndian.PutUint32(tmp[:4], uint32(4+body.Len()))
		b.Write(tmp[:4])
		binary.LittleEndian.PutUint32(tmp[:4], 0xFE857361)
		b.Write(tmp[:4])
		b.Write(body.Bytes())
	}
	return b.Bytes()
}

func encodeControllerEntry(layout format.ControllerLayout, accts, pawns, specs []uint64) []byte {
	var b bytes.Buffer
	var tmp [8]byte
	b.WriteByte(byte(len(accts)))
	for i := range accts {
		binary.LittleEndian.PutUint64(tmp[:8], accts[i])
		b.Write(tmp[:8])
		switch layout {
		case format.ControllerLayoutY11S1:
			// f=0xA0 (0x20 1B + 0x80 obs), g=0x1E (0x08 2xf32 + 0x02 pawn + 0x04 spec + 0x10 list)
			b.Write([]byte{0xA0, 0x1E})
			b.WriteByte(1) // f&0x20
			binary.LittleEndian.PutUint64(tmp[:8], 0xF0000100+uint64(i))
			b.Write(tmp[:8]) // f&0x80 observed
			binary.LittleEndian.PutUint64(tmp[:8], 0x3F800000)
			b.Write(tmp[:8]) // g&0x08 2xf32 (before pawn)
			binary.LittleEndian.PutUint64(tmp[:8], pawns[i])
			b.Write(tmp[:8]) // g&0x02 pawn
			binary.LittleEndian.PutUint64(tmp[:8], specs[i])
			b.Write(tmp[:8]) // g&0x04 spectated
			binary.LittleEndian.PutUint32(tmp[:4], 2)
			b.Write(tmp[:4]) // g&0x10 list n=2
			for k := 0; k < 2; k++ {
				binary.LittleEndian.PutUint64(tmp[:8], accts[(i+k)%len(accts)])
				b.Write(tmp[:8])
				b.WriteByte(byte(k))
			}
		case format.ControllerLayoutY11S3:
			// 0x0080 (1B) | 0x0100 (obs) | 0x1000 (2xf32 before pawn) | 0x0400 (pawn) | 0x0800 (spec) | 0x2000 (list)
			flags := uint16(0x0080 | 0x0100 | 0x1000 | 0x0400 | 0x0800 | 0x2000)
			binary.LittleEndian.PutUint16(tmp[:2], flags)
			b.Write(tmp[:2])
			b.WriteByte(7) // 0x0080 1B
			binary.LittleEndian.PutUint64(tmp[:8], 0xF0000100+uint64(i))
			b.Write(tmp[:8]) // 0x0100 observed
			binary.LittleEndian.PutUint64(tmp[:8], 0x3F800000)
			b.Write(tmp[:8]) // 0x1000 2xf32 (before pawn)
			binary.LittleEndian.PutUint64(tmp[:8], pawns[i])
			b.Write(tmp[:8]) // 0x0400 pawn
			binary.LittleEndian.PutUint64(tmp[:8], specs[i])
			b.Write(tmp[:8]) // 0x0800 spectated
			binary.LittleEndian.PutUint32(tmp[:4], 2)
			b.Write(tmp[:4]) // 0x2000 list n=2
			for k := 0; k < 2; k++ {
				binary.LittleEndian.PutUint64(tmp[:8], accts[(i+k)%len(accts)])
				b.Write(tmp[:8])
				b.WriteByte(byte(k))
			}
		case format.ControllerLayoutY11S4:
			// f=0x60 (0x20 1B + 0x40 obs), g=0x0F (0x04 2xf32 + 0x01 pawn + 0x02 spec + 0x08 list)
			b.Write([]byte{0x60, 0x0F})
			b.WriteByte(3) // f&0x20
			binary.LittleEndian.PutUint64(tmp[:8], 0xF0000100+uint64(i))
			b.Write(tmp[:8]) // f&0x40 observed
			binary.LittleEndian.PutUint64(tmp[:8], 0x3F800000)
			b.Write(tmp[:8]) // g&0x04 2xf32 (before pawn)
			binary.LittleEndian.PutUint64(tmp[:8], pawns[i])
			b.Write(tmp[:8]) // g&0x01 pawn
			binary.LittleEndian.PutUint64(tmp[:8], specs[i])
			b.Write(tmp[:8]) // g&0x02 spectated
			binary.LittleEndian.PutUint32(tmp[:4], 2)
			b.Write(tmp[:4]) // g&0x08 list n=2
			for k := 0; k < 2; k++ {
				binary.LittleEndian.PutUint64(tmp[:8], accts[(i+k)%len(accts)])
				b.Write(tmp[:8])
				b.WriteByte(byte(k))
			}
		}
	}
	return b.Bytes()
}

func TestControllerChannelAllThreeSeasonalLayouts(t *testing.T) {
	accts := make([]uint64, 10)
	pawns := make([]uint64, 10)
	specs := make([]uint64, 10)
	for i := 0; i < 10; i++ {
		accts[i] = uint64(1000 + i)
		pawns[i] = uint64(0xF0010000) + uint64(i)
		specs[i] = uint64(1000 + (i+1)%10)
	}
	spawnPay := buildPlayerSpawnPayload(pawns)

	for _, layout := range []format.ControllerLayout{
		format.ControllerLayoutY11S1,
		format.ControllerLayoutY11S3,
		format.ControllerLayoutY11S4,
	} {
		t.Run(layout.String(), func(t *testing.T) {
			ctrlPay := encodeControllerEntry(layout, accts, pawns, specs)
			// Also include a pawn-only entry whose byte length is identical under
			// Y11S4 (g=0x03 -> pawn+spec) and Y11S1/Y11S3 to prove file-wide
			// SPAWN-based detection never drops pawns to a wrong branch.
			var tricky bytes.Buffer
			var tmp [8]byte
			tricky.WriteByte(1)
			binary.LittleEndian.PutUint64(tmp[:8], accts[0])
			tricky.Write(tmp[:8])
			switch layout {
			case format.ControllerLayoutY11S1:
				tricky.Write([]byte{0x00, 0x06}) // g=0x02 pawn | 0x04 spec
			case format.ControllerLayoutY11S3:
				tricky.Write([]byte{0x00, 0x0C}) // 0x0400 pawn | 0x0800 spec
			case format.ControllerLayoutY11S4:
				tricky.Write([]byte{0x00, 0x03}) // g=0x01 pawn | 0x02 spec
			}
			binary.LittleEndian.PutUint64(tmp[:8], pawns[0])
			tricky.Write(tmp[:8])
			binary.LittleEndian.PutUint64(tmp[:8], specs[0])
			tricky.Write(tmp[:8])

			c := &rec.Container{
				Version:    8,
				Label:      "UNKNOWN",
				FirstFrame: 0,
				LastFrame:  2,
				Header:     rec.Header{Pairs: []rec.Pair{{Key: "version", Value: layout.String()}}},
				FrameTimes: []rec.FrameTime{{Frame: 0, Seconds: 0}, {Frame: 1, Seconds: 0.016}, {Frame: 2, Seconds: 0.033}},
				RegistryRows: []rec.RegistryRow{
					{Key: 1, Kind: format.EntityChannel, FirstFrame: 0, LastFrame: 2, BackingID: 1, Payload: spawnPay},
					{Key: 2, Kind: format.ControllerChannel, FirstFrame: 0, LastFrame: 2, BackingID: 2, Payload: ctrlPay},
				},
				Blocks: []rec.Block{{
					BlockKey: 0, BackingID: 0, FirstFrame: 0, LastFrame: 2,
					Streams: []rec.Stream{
						{Kind: format.EntityChannel, Key: 1, Records: []rec.Record{{Frame: 0}, {Frame: 1}, {Frame: 2}}},
						{Kind: format.ControllerChannel, Key: 2, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: tricky.Bytes()}, {Frame: 2}}},
					},
				}},
			}
			raw, err := rectest.EncodeV8(c, false)
			if err != nil {
				t.Fatalf("EncodeV8: %v", err)
			}
			rep, err := rec.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			f, ok := format.Frame(rep.Data)
			if !ok {
				t.Fatalf("format.Frame failed")
			}
			gotLayout := format.DetectControllerLayout(rep.Data, f)
			if gotLayout != layout {
				t.Fatalf("DetectControllerLayout = %v, want %v", gotLayout, layout)
			}
			elems := format.ControllerElems(rep.Data, f)
			if len(elems) != 11 {
				t.Fatalf("len(ControllerElems) = %d, want 11", len(elems))
			}
			matched := map[uint64]uint64{}
			for _, el := range elems {
				if el.Layout != layout {
					t.Fatalf("elem layout = %v, want %v", el.Layout, layout)
				}
				if el.HasPawn() {
					matched[el.AccountID] = el.Pawn
				}
				if el.Tick == -1 && len(el.ListItems) != 2 {
					t.Fatalf("expected 2 list items on prelude elem, got %d", len(el.ListItems))
				}
			}
			for i := 0; i < 10; i++ {
				if matched[accts[i]] != pawns[i] {
					t.Fatalf("account %d pawn = 0x%X, want 0x%X", accts[i], matched[accts[i]], pawns[i])
				}
			}
		})
	}
}

func TestEntityAnimRealBlastBulletRayRope(t *testing.T) {
	// 1. 0x42D554AB player anim blob posture decoding.
	sc := format.AnimSchemas[0x42D554AB]
	blob := make([]byte, sc.Len1)
	binary.LittleEndian.PutUint32(blob[0:4], sc.Hash)
	binary.LittleEndian.PutUint16(blob[4:6], sc.Len2)
	binary.LittleEndian.PutUint32(blob[sc.Loco:], 0)      // ground
	binary.LittleEndian.PutUint32(blob[sc.StanceU32:], 1) // crouch
	binary.LittleEndian.PutUint32(blob[sc.LeanTgt:], math.Float32bits(-90))
	binary.LittleEndian.PutUint32(blob[sc.ADSBlend:], math.Float32bits(0.75))
	binary.LittleEndian.PutUint32(blob[sc.ADSBool:], 1)
	binary.LittleEndian.PutUint32(blob[sc.Gait:], 3) // run
	binary.LittleEndian.PutUint32(blob[sc.Pitch:], math.Float32bits(-12.5))

	pos, ok := format.DecodeActorPosture(blob)
	if !ok || pos.Stance != 1 || pos.Lean != -1 || pos.GaitName() != "run" || !pos.ADSBool || !pos.HasPitch || pos.PitchDeg != -12.5 {
		t.Fatalf("DecodeActorPosture = (%+v, %v)", pos, ok)
	}

	// 2. Multi-group RealBlast hole decoding.
	var rb bytes.Buffer
	var tmp [8]byte
	binary.LittleEndian.PutUint32(tmp[:4], 0xFE857360)
	rb.Write(tmp[:4])
	rb.WriteByte(0)
	binary.LittleEndian.PutUint32(tmp[:4], 1) // 1 group at offset 5
	rb.Write(tmp[:4])
	var grp [101]byte
	grp[0] = 1 // op_code
	binary.LittleEndian.PutUint64(grp[49:57], 0x001234567890)
	ident := [9]float32{1, 0, 0, 0, 1, 0, 0, 0, 1}
	for i, v := range ident {
		binary.LittleEndian.PutUint32(grp[65+i*4:], math.Float32bits(v))
	}
	rb.Write(grp[:])
	binary.LittleEndian.PutUint32(tmp[:4], 0)
	rb.Write(tmp[:4])
	binary.LittleEndian.PutUint32(tmp[:4], 1) // 1 hole
	rb.Write(tmp[:4])
	var hole [40]byte
	binary.LittleEndian.PutUint32(hole[0:4], math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(hole[4:8], math.Float32bits(2.0))
	binary.LittleEndian.PutUint32(hole[8:12], math.Float32bits(1.2))
	binary.LittleEndian.PutUint32(hole[12:16], math.Float32bits(1.0))
	binary.LittleEndian.PutUint32(hole[16:20], math.Float32bits(1.0)) // unit dir X
	binary.LittleEndian.PutUint32(hole[32:36], 2)                     // hole type
	binary.LittleEndian.PutUint32(hole[36:40], math.Float32bits(0.5)) // scale
	rb.Write(hole[:])

	holes, ok := format.DecodeRealBlastHoles(rb.Bytes())
	if !ok || len(holes) != 1 || holes[0].SrcUID != 0x001234567890 || holes[0].Scale != 0.5 {
		t.Fatalf("DecodeRealBlastHoles = (%+v, %v)", holes, ok)
	}

	// 3. BulletRay 66-byte Y11S1+ variant.
	var ray bytes.Buffer
	binary.LittleEndian.PutUint32(tmp[:4], 0xFE857360)
	ray.Write(tmp[:4])
	ray.Write([]byte{0x08, 0x01})
	var blk [66]byte
	copy(blk[0:3], []byte{0x06, 0x00, 0x00})
	binary.LittleEndian.PutUint32(blk[3:7], math.Float32bits(5.0))
	binary.LittleEndian.PutUint32(blk[7:11], math.Float32bits(6.0))
	binary.LittleEndian.PutUint32(blk[11:15], math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(blk[15:19], 0x3F800000)
	binary.LittleEndian.PutUint32(blk[19:23], math.Float32bits(1.0))
	binary.LittleEndian.PutUint32(blk[35:39], math.Float32bits(21.0)) // longer distance, not the impact
	binary.LittleEndian.PutUint32(blk[39:43], math.Float32bits(18.5)) // distance to the impact
	copy(blk[63:66], []byte{0x03, 0x10, 0x00})
	ray.Write(blk[:])
	rays := format.DecodeBulletRays(ray.Bytes())
	if len(rays) != 1 || !rays[0].Wide66 || rays[0].DistM != 18.5 {
		t.Fatalf("DecodeBulletRays = %+v", rays)
	}
	// The same trace at the end of the payload, without the next tag.
	if rays := format.DecodeBulletRays(ray.Bytes()[:6+63]); len(rays) != 1 || rays[0].DistM != 18.5 {
		t.Fatalf("DecodeBulletRays without the next tag = %+v", rays)
	}

	// 4. Rappel rope polyline.
	var rp bytes.Buffer
	binary.LittleEndian.PutUint32(tmp[:4], 0xFE857360)
	rp.Write(tmp[:4])
	rp.WriteByte(0x40)
	binary.LittleEndian.PutUint32(tmp[:4], 2)
	rp.Write(tmp[:4])
	for _, pt := range [2][4]float32{{1, 2, 10, 1}, {1, 2, 4, 3}} {
		for _, v := range pt {
			binary.LittleEndian.PutUint32(tmp[:4], math.Float32bits(v))
			rp.Write(tmp[:4])
		}
	}
	isAnch, _, pts, ok := format.DecodeRopeUpdate(rp.Bytes())
	if !ok || isAnch || len(pts) != 2 || pts[0].RoleName() != "roof_lip" || pts[1].RoleName() != "harness" {
		t.Fatalf("DecodeRopeUpdate = (%v, %+v, %v)", isAnch, pts, ok)
	}
}

func TestV8ContainerFeedsFormatFrame(t *testing.T) {
	c := &rec.Container{
		Version:    8,
		Label:      "UNKNOWN",
		FirstFrame: 0,
		LastFrame:  1,
		Header:     rec.Header{Pairs: []rec.Pair{{Key: "version", Value: "Y11S1_Alpha03"}}},
		FrameTimes: []rec.FrameTime{{Frame: 0, Seconds: 0}, {Frame: 1, Seconds: 0.016}},
		RegistryRows: []rec.RegistryRow{
			{Key: 1, Kind: format.WorldChannel, FirstFrame: 0, LastFrame: 1, BackingID: 1, Payload: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: 0x0004})},
		},
		Blocks: []rec.Block{{
			BlockKey: 0, BackingID: 0, FirstFrame: 0, LastFrame: 1,
			Streams: []rec.Stream{{
				Kind: format.WorldChannel, Key: 1,
				Records: []rec.Record{
					{Frame: 0, Data: nil},
					{Frame: 1, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: 0x0008})},
				},
			}},
		}},
	}
	raw, err := rectest.EncodeV8(c, true)
	if err != nil {
		t.Fatalf("EncodeV8: %v", err)
	}
	rep, err := rec.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	f, ok := format.Frame(rep.Data)
	if !ok || len(f.Blocks) != 1 || f.Section(format.WorldChannel) == nil {
		t.Fatalf("format.Frame failed on V8 reconstructed stream: ok=%v", ok)
	}
}

func TestOperatorsCatalogAndCrossSeasonEntityHelpers(t *testing.T) {
	if len(format.Operators) != 79 {
		t.Fatalf("expected 79 operators, got %d", len(format.Operators))
	}
	if format.Operators[92270642344] != "Sledge" || format.Operators[456757346397] != "Noor" || format.Operators[444310693746] != "Solid Snake" {
		t.Fatalf("unexpected operator catalog entries")
	}

	// Cross-season Y10S4+ SPAWN header + weapon attachments + character cosmetics.
	var sp bytes.Buffer
	var tmp [8]byte
	binary.LittleEndian.PutUint32(tmp[:4], 0xFE857361)
	sp.Write(tmp[:4])          // 0..4
	sp.Write(make([]byte, 12)) // 4..16
	binary.LittleEndian.PutUint32(tmp[:4], math.Float32bits(3.0))
	sp.Write(tmp[:4]) // 16..20 X
	binary.LittleEndian.PutUint32(tmp[:4], math.Float32bits(4.0))
	sp.Write(tmp[:4]) // 20..24 Y
	binary.LittleEndian.PutUint32(tmp[:4], math.Float32bits(1.5))
	sp.Write(tmp[:4]) // 24..28 Z
	// Unit quat (0,0,0,1) at 28..44
	sp.Write(make([]byte, 12))
	binary.LittleEndian.PutUint32(tmp[:4], math.Float32bits(1.0))
	sp.Write(tmp[:4])
	sp.Write(make([]byte, 9)) // 44..53 (flags + parent ref)
	binary.LittleEndian.PutUint32(tmp[:4], 1)
	sp.Write(tmp[:4]) // 53..57 components count = 1
	binary.LittleEndian.PutUint32(tmp[:4], 0xF8017953)
	sp.Write(tmp[:4]) // 57..61 class hash
	binary.LittleEndian.PutUint64(tmp[:8], 0x37802D177E)
	sp.Write(tmp[:8])         // 61..69 archetype UID
	sp.Write(make([]byte, 4)) // 69..73 u32 0
	binary.LittleEndian.PutUint32(tmp[:4], 2)
	sp.Write(tmp[:4]) // 73..77 slot count = 2
	// Slot 1: Sight (0x486B73A0), Slot 2: AttachmentFinish (0x33E7DDEF)
	binary.LittleEndian.PutUint64(tmp[:8], 0x1111)
	sp.Write(tmp[:8])
	binary.LittleEndian.PutUint32(tmp[:4], 0x486B73A0)
	sp.Write(tmp[:4])
	sp.Write(make([]byte, 4))
	binary.LittleEndian.PutUint64(tmp[:8], 0x2222)
	sp.Write(tmp[:8])
	binary.LittleEndian.PutUint32(tmp[:4], 0x33E7DDEF)
	sp.Write(tmp[:4])
	sp.Write(make([]byte, 4))

	hdr, ok := format.DecodeSpawnHeader(sp.Bytes(), format.CodeY10S4)
	if !ok || !hdr.HasPos || !hdr.HasQuat || hdr.ArchetypeUID != 0x37802D177E || len(hdr.Components) != 1 {
		t.Fatalf("DecodeSpawnHeader = (%+v, %v)", hdr, ok)
	}
	att, ok := format.DecodeWeaponAttachments(sp.Bytes())
	if !ok || att.SightUID != 0x1111 || att.AttachmentFinishUID != 0x2222 {
		t.Fatalf("DecodeWeaponAttachments = (%+v, %v)", att, ok)
	}

	// Character cosmetics on same header layout.
	cb := append([]byte(nil), sp.Bytes()[:77]...)
	binary.LittleEndian.PutUint64(tmp[:8], 0xAAAA)
	cb = append(cb, tmp[:8]...)
	binary.LittleEndian.PutUint32(tmp[:4], 0xC3CEE486) // Headgear
	cb = append(cb, tmp[:4]...)
	cb = append(cb, 0, 0, 0, 0)
	binary.LittleEndian.PutUint64(tmp[:8], 0xBBBB)
	cb = append(cb, tmp[:8]...)
	binary.LittleEndian.PutUint32(tmp[:4], 0x3991402B) // Uniform
	cb = append(cb, tmp[:4]...)
	cb = append(cb, 0, 0, 0, 0)
	cos, ok := format.DecodeCharacterCosmetics(cb)
	if !ok || cos.HeadgearUID != 0xAAAA || cos.UniformUID != 0xBBBB {
		t.Fatalf("DecodeCharacterCosmetics = (%+v, %v)", cos, ok)
	}

	// Cross-season AimQuat (Y10S1+ with POST_A5_MARKER).
	var aim bytes.Buffer
	binary.LittleEndian.PutUint32(tmp[:4], 0xFE857360)
	aim.Write(tmp[:4])
	aim.Write([]byte{0x18, 0x00})
	animEnd := aim.Len()
	aim.Write([]byte{0x01, 0xA5, 0xF3, 0xB2, 0xA5, 0x01, 0x00, 0x00, 0x00, 0, 0, 0, 0})
	binary.LittleEndian.PutUint32(tmp[:4], 0x0002)
	aim.Write(tmp[:4])
	aim.Write(make([]byte, 12))
	binary.LittleEndian.PutUint32(tmp[:4], math.Float32bits(1.0))
	aim.Write(tmp[:4])
	ao, ok := format.DecodeAimQuat(aim.Bytes(), format.CodeY10S4, 6, animEnd)
	if !ok || math.Abs(ao.PitchDeg) > 1e-3 {
		t.Fatalf("DecodeAimQuat = (%+v, %v)", ao, ok)
	}
}

func TestTimelineY11S2SoundLegacyAndHUDStateHelpers(t *testing.T) {
	// TimelineY11S2 (1 kill, 0 downs, 0 revives, 1 phase).
	var tb bytes.Buffer
	var tmp [8]byte
	wU32 := func(v uint32) { binary.LittleEndian.PutUint32(tmp[:4], v); tb.Write(tmp[:4]) }
	wU64 := func(v uint64) { binary.LittleEndian.PutUint64(tmp[:8], v); tb.Write(tmp[:8]) }
	wSeat := func(pid uint64) { wU64(pid); wU64(0); wU32(3) }
	wU32(1) // 1 kill
	wU32(500)
	wU32(1)
	wSeat(101)
	wSeat(202)
	wU64(1366019316)
	wU64(1)
	tb.WriteByte(1) // headshot
	wU32(0)         // 0 downs
	wU32(0)         // 0 revives
	wU32(1)         // 1 phase
	wU32(100)
	wU32(3)
	wU32(0) // 0 defusers (5th list in Y11S2)
	tl2, err := format.DecodeTimelineY11S2(tb.Bytes())
	if err != nil || len(tl2.Kills) != 1 || !tl2.Kills[0].Headshot || len(tl2.Phases) != 1 {
		t.Fatalf("DecodeTimelineY11S2 = (%+v, %v)", tl2, err)
	}

	// SoundChannel pre-Y8S2 (37 B prefix, 1 slot) + bit-7 Stop + trailing-byte check.
	var sb bytes.Buffer
	binary.LittleEndian.PutUint16(tmp[:2], 0x0081) // bit 0 (events) | bit 7 (stops)
	sb.Write(tmp[:2])
	binary.LittleEndian.PutUint16(tmp[:2], 1)
	sb.Write(tmp[:2])
	var pref [37]byte
	binary.LittleEndian.PutUint64(pref[0:8], 0xF0001234)
	binary.LittleEndian.PutUint32(pref[32:36], 4)
	sb.Write(pref[:])
	sb.Write([]byte{1, 0})
	var ext [38]byte
	binary.LittleEndian.PutUint32(ext[0:4], 0xAABBCCDD)
	binary.LittleEndian.PutUint32(ext[8:12], math.Float32bits(100.0))
	sb.Write(ext[:])
	// Bit 7 stop record (12 B).
	binary.LittleEndian.PutUint16(tmp[:2], 1)
	sb.Write(tmp[:2])
	binary.LittleEndian.PutUint64(tmp[:8], 0xF0001234)
	sb.Write(tmp[:8])
	binary.LittleEndian.PutUint16(tmp[:2], 7)
	sb.Write(tmp[:2])
	binary.LittleEndian.PutUint16(tmp[:2], 9)
	sb.Write(tmp[:2])

	sf, err := format.DecodeSoundChannelVersioned(sb.Bytes(), format.CodeY8S2-1)
	if err != nil || len(sf.Events) != 1 || sf.Events[0].WwiseEvent3P != 0xAABBCCDD ||
		math.Abs(float64(sf.Events[0].MaxDistance-10.0)) > 1e-3 ||
		len(sf.Stops) != 1 || sf.Stops[0].SoundObj != 0xF0001234 || sf.Stops[0].KeyA != 7 || sf.Stops[0].Seq != 9 {
		t.Fatalf("DecodeSoundChannelVersioned = (%+v, %v)", sf, err)
	}
	// Trailing byte must be rejected.
	if _, err := format.DecodeSoundChannelVersioned(append(sb.Bytes(), 0xFF), format.CodeY8S2-1); err == nil {
		t.Fatalf("DecodeSoundChannelVersioned accepted trailing garbage byte")
	}

	// HUD state-machine helpers: TickerMessages, ReloadEvents, DefuserTimeline.
	u32b := func(v uint32) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }
	f32b := func(v float32) []byte { return u32b(math.Float32bits(v)) }
	ops := []format.Op{
		// Pooled ticker entry emitted at tick 100, re-sent identically at tick 120 (must dedup), faded at 150, re-used at 200.
		{Tick: 100, Chan: 1, Obj: 1, Code: format.OpSetObj, Hash: format.PropTickerIndex, Val: u32b(0)},
		{Tick: 100, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropTickerLogType, Val: u32b(1)},
		{Tick: 100, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropKillerName, Val: []byte("Alice")},
		{Tick: 100, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropVictimName, Val: []byte("Bob")},
		{Tick: 120, Chan: 1, Obj: 1, Code: format.OpSetObj, Hash: format.PropTickerIndex, Val: u32b(0)},
		{Tick: 120, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropTickerLogType, Val: u32b(1)},
		{Tick: 120, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropKillerName, Val: []byte("Alice")},
		{Tick: 120, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropVictimName, Val: []byte("Bob")},
		{Tick: 150, Chan: 1, Obj: 1, Code: format.OpSetObj, Hash: format.PropStartFadeOut, Val: []byte{1}},
		{Tick: 200, Chan: 1, Obj: 1, Code: format.OpSetObj, Hash: format.PropTickerIndex, Val: u32b(0)},
		{Tick: 200, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropTickerLogType, Val: u32b(1)},
		{Tick: 200, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropKillerName, Val: []byte("Alice")},
		{Tick: 200, Chan: 1, Obj: 1, Code: format.OpSet, Hash: format.PropVictimName, Val: []byte("Bob")},
		// Reload interval 300..360.
		{Tick: 300, Chan: 0, Obj: 50, Code: format.OpSetObj, Hash: format.PropIsReloading, Val: []byte{1}},
		{Tick: 360, Chan: 0, Obj: 50, Code: format.OpSetObj, Hash: format.PropIsReloading, Val: []byte{0}},
		// Defuser planted at 400, ratio at 450, cleared at 900.
		{Tick: 400, Chan: 0, Obj: 60, Code: format.OpSetObj, Hash: format.PropIsDefuserStarted, Val: []byte{1}},
		{Tick: 450, Chan: 0, Obj: 61, Code: format.OpSetObj, Hash: format.PropDefuserTimerRat, Val: f32b(0.25)},
		{Tick: 900, Chan: 0, Obj: 60, Code: format.OpSetObj, Hash: format.PropIsDefuserStarted, Val: []byte{0}},
	}
	msgs := format.TickerMessages(ops)
	if len(msgs) != 2 || msgs[0].Tick != 100 || msgs[1].Tick != 200 {
		t.Fatalf("TickerMessages = %+v, want 2 deduplicated messages at 100 and 200", msgs)
	}
	rels := format.ReloadEvents(ops)
	if len(rels) != 1 || rels[0].StartTick != 300 || rels[0].EndTick != 360 {
		t.Fatalf("ReloadEvents = %+v", rels)
	}
	def := format.DefuserTimeline(ops)
	if !def.Planted || def.PlantTick != 400 || def.EndTick != 900 || len(def.RatioSamples) != 1 {
		t.Fatalf("DefuserTimeline = %+v", def)
	}
}
