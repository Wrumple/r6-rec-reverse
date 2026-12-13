package main

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/SorrowXXX/r6-rec-reverse/format"
	"github.com/SorrowXXX/r6-rec-reverse/internal/rectest"
	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

func TestClassNamesCRC32(t *testing.T) {
	for h, name := range classNames {
		if got := crc32.ChecksumIEEE([]byte(name)); got != h {
			t.Fatalf("classNames CRC-32 mismatch for %q: got 0x%08X, want 0x%08X", name, got, h)
		}
	}
}

func TestHUDHashesAlignedWithFormatCatalog(t *testing.T) {
	for _, entry := range format.HUDPropertyCatalog {
		kh, ok := knownHashes[entry.Hash]
		if !ok {
			t.Errorf("format.HUDPropertyCatalog hash 0x%08X (%q) missing from cmd/coverage knownHashes", entry.Hash, entry.Name)
			continue
		}
		base, _, _ := strings.Cut(kh.Name, " (")
		if base != entry.Name {
			t.Errorf("HUD hash 0x%08X name conflict: format=%q vs coverage=%q (full %q)", entry.Hash, entry.Name, base, kh.Name)
		}
	}
	// Also verify every literal CRC-32 name in knownHashes appears in format.HUDPropertyCatalog with the same name.
	catByHash := make(map[uint32]format.HUDPropertyEntry, len(format.HUDPropertyCatalog))
	for _, e := range format.HUDPropertyCatalog {
		catByHash[e.Hash] = e
	}
	for h, kh := range knownHashes {
		base, _, _ := strings.Cut(kh.Name, " (")
		if crc32.ChecksumIEEE([]byte(base)) == h {
			e, ok := catByHash[h]
			if !ok {
				t.Errorf("literal CRC-32 hash 0x%08X (%q) in knownHashes missing from format.HUDPropertyCatalog", h, base)
			} else if !e.LiteralCRC32 || e.Name != base {
				t.Errorf("hash 0x%08X conflict: coverage literal %q vs format %+v", h, base, e)
			}
		}
	}
}

func TestTimelineSuicide41BAndY11S2Grammars(t *testing.T) {
	// 1. Round-trip Y11S3/Y11S4 TimelineSuicide (0x03, 41 bytes) through rectest + format + coverage.
	seat := format.TimelineSeat{PlayerID: 901, ImageID: 801, Side: 3}
	suicideEvs := []format.TimelineEventY11S3{
		{Kind: 3, Tick: 420, WeaponID: 133651070436, SourceID: 0xF0000011, Target: seat},
	}
	tlSuicide, err := rectest.EncodeTimelineY11S3(suicideEvs)
	if err != nil {
		t.Fatalf("EncodeTimelineY11S3: %v", err)
	}
	if len(tlSuicide) != 4+41 {
		t.Fatalf("encoded suicide payload len = %d, want 45", len(tlSuicide))
	}
	dec, err := format.DecodeTimelineY11S3(tlSuicide)
	if err != nil || len(dec) != 1 || dec[0].Kind != 3 || dec[0].Target != seat {
		t.Fatalf("DecodeTimelineY11S3 = (%+v, %v)", dec, err)
	}
	c := &cur{b: tlSuicide, p: 0, e: len(tlSuicide), o: &out{}}
	newScanner(tlSuicide).gSmall(sec832D, c)
	if c.bad || c.p != c.e {
		t.Fatalf("coverage sec832D failed on 41-byte TimelineSuicide: bad=%v p=%d e=%d", c.bad, c.p, c.e)
	}

	// 2. Round-trip Y11S2 5-list TimelineChannel payload through format + coverage.
	var y2 bytes.Buffer
	var tmp [8]byte
	wU32 := func(v uint32) { binary.LittleEndian.PutUint32(tmp[:4], v); y2.Write(tmp[:4]) }
	wU64 := func(v uint64) { binary.LittleEndian.PutUint64(tmp[:8], v); y2.Write(tmp[:8]) }
	wSeat := func(pid uint64) { wU64(pid); wU64(0); wU32(3) }
	wU32(1) // 1 kill
	wU32(500)
	wU32(1)
	wSeat(101)
	wSeat(202)
	wU64(1366019316)
	wU64(1)
	y2.WriteByte(1)
	wU32(1) // 1 down
	wU32(450)
	wSeat(101)
	wSeat(202)
	wU64(1)
	wU32(1) // 1 revive
	wU32(470)
	wSeat(203)
	wSeat(202)
	wU64(2)
	wU32(1) // 1 phase
	wU32(100)
	wU32(3)
	wU32(0) // 0 defusers (5th subtable, H-414)

	if _, err := format.DecodeTimelineY11S2(y2.Bytes()); err != nil {
		t.Fatalf("DecodeTimelineY11S2: %v", err)
	}
	c2 := &cur{b: y2.Bytes(), p: 0, e: y2.Len(), o: &out{}}
	newScanner(y2.Bytes()).gSmall(sec832D, c2)
	if c2.bad || c2.p != c2.e {
		t.Fatalf("coverage sec832D failed on Y11S2 timeline: bad=%v p=%d e=%d", c2.bad, c2.p, c2.e)
	}
}

func TestPlayerBlockY11S4AllH447OffsetsCovered(t *testing.T) {
	// Build a P-packet (S=0x04) carrying a 726-byte Y11S4 player block (0x1DA01F18).
	var pkt bytes.Buffer
	var tmp [4]byte
	pkt.WriteByte(0x04) // S&4
	binary.LittleEndian.PutUint16(tmp[:2], 726)
	pkt.Write(tmp[:2])
	binary.LittleEndian.PutUint32(tmp[:4], playerBlockHashY11S4)
	pkt.Write(tmp[:4])
	bodyStart := pkt.Len()
	blk := make([]byte, 722)
	binary.LittleEndian.PutUint32(blk[0:], 698)
	binary.LittleEndian.PutUint32(blk[4+698:], 16)
	pkt.Write(blk)

	o := &out{}
	c := &cur{b: pkt.Bytes(), p: 0, e: pkt.Len(), o: o}
	gPacket(c)
	if c.bad || c.p != c.e {
		t.Fatalf("gPacket failed on Y11S4 block: bad=%v p=%d e=%d", c.bad, c.p, c.e)
	}
	lv := make([]level, pkt.Len())
	for _, sp := range o.spans {
		for i := sp.a; i < sp.z; i++ {
			if lv[i] < sp.l {
				lv[i] = sp.l
			}
		}
	}
	// All 16 offsets decoded in format/player_actions_y11s4.go (H-447) + ADSBlend (0x1D0).
	checks := []struct {
		off int
		sz  int
	}{
		{36, 4},  // RappelState
		{52, 4},  // MoveDir
		{64, 4},  // PickupID
		{68, 4},  // ItemID
		{72, 4},  // ItemCategory
		{84, 4},  // ItemPhase
		{96, 4},  // Locomotion
		{100, 4}, // ObservationPhase
		{112, 4}, // Hands
		{140, 4}, // SwapPhase
		{176, 4}, // RappelPhase
		{428, 4}, // WeaponClass
		{464, 4}, // ADSBlend (0x1D0)
		{564, 1}, // HasRappelled (low byte)
		{608, 4}, // ShotPhase
		{612, 4}, // FireMode
		{652, 4}, // ReloadPhase
	}
	for _, ch := range checks {
		for k := 0; k < ch.sz; k++ {
			if lv[bodyStart+ch.off+k] < levelProbable {
				t.Errorf("Y11S4 offset +%d (0x%03X)+%d not marked probable (got %v)", ch.off, ch.off, k, lv[bodyStart+ch.off+k])
			}
		}
	}
}

func TestSyntheticV8CoverageAndShuffleControl(t *testing.T) {
	worldPay := rectest.EncodeWorldChannel(format.WorldFrame{
		HasDuration: true, DurationMs: 180000, HasRoundIndex: true, RoundIndex: 1, HasPhaseMask: true, PhaseMask: 0x0008,
	})
	decalPay := rectest.EncodeDecalChannel(format.DecalFrame{
		Decals:      []format.DecalRecord{{SurfaceUID: 0x123456789ABC, DecalType: 4, Pos: [3]float32{1, 2, 3}}},
		FreezeZones: [][3]float32{{5, 6, 1.5}},
	})
	markerPay := rectest.EncodeMarkerChannel([]format.MarkerPing{
		{Pos: [3]float32{10, 20, 3}, OwnerID: 0xF0000010, Channel: 3, KindCode: 6},
		{Pos: [3]float32{4, 5, 1}, OwnerID: 12345, Channel: 4, KindCode: 1},
	})
	fxPay := rectest.EncodeFXSpawns([]format.FXSpawn{{
		Hash: format.BloodVFXHash, SubHash: 1, EntityA: 0xF0000010, InstanceID: 7, EntityB: 0xF0000020,
		HasPos: true, Pos: [3]float32{12, -4, 3},
	}})
	soundPay := rectest.EncodeSoundChannel(format.SoundFrame{
		Events: []format.SoundEvent{{
			SoundObj: 0xF0000099, SoundUID: 0xAABBCCDDEEFF, PosXY: [2]float32{4, 5},
			KeyA: 1, Seq: 2, CarrierRef: 0xF0000010, Category: 4,
			WwiseEvent3P: 0x11223344, MaxDistance: 20,
		}},
		Positions: []format.SoundPosition{{SoundObj: 0xF0000099, Pos: [3]float32{4, 5, 1.5}}},
	})
	tlPay, err := rectest.EncodeTimelineY11S3([]format.TimelineEventY11S3{
		{Kind: 9, Tick: 1, PhaseRaw: 3},
	})
	if err != nil {
		t.Fatalf("EncodeTimelineY11S3: %v", err)
	}

	// Build a ControllerChannel Y11S1 payload with g&0x02 (pawn) and g&0x10 (N=2 -> 22 B list).
	var ctrlBuf bytes.Buffer
	var tmp [8]byte
	ctrlBuf.WriteByte(1)
	binary.LittleEndian.PutUint64(tmp[:8], 777)
	ctrlBuf.Write(tmp[:8])
	ctrlBuf.Write([]byte{0x20, 0x12}) // f=0x20, g=0x02|0x10
	ctrlBuf.WriteByte(0xFF)
	binary.LittleEndian.PutUint64(tmp[:8], 0xF0001234)
	ctrlBuf.Write(tmp[:8]) // g&0x02 pawn
	binary.LittleEndian.PutUint32(tmp[:4], 2)
	ctrlBuf.Write(tmp[:4]) // g&0x10 count=2
	for i := 0; i < 2; i++ {
		binary.LittleEndian.PutUint64(tmp[:8], uint64(100+i))
		ctrlBuf.Write(tmp[:8])
		ctrlBuf.WriteByte(byte(i))
	}

	// Build an EntityChannel record containing a RealBlast hole update.
	var entPay bytes.Buffer
	binary.LittleEndian.PutUint16(tmp[:2], 1) // 1 record
	entPay.Write(tmp[:2])
	var rbBody bytes.Buffer
	binary.LittleEndian.PutUint32(tmp[:4], 0xFE857360)
	rbBody.Write(tmp[:4])
	rbBody.WriteByte(0)
	binary.LittleEndian.PutUint32(tmp[:4], 1)
	rbBody.Write(tmp[:4])
	var grp [101]byte
	grp[0] = 1
	binary.LittleEndian.PutUint64(grp[49:57], 0x001234567890)
	for i, v := range [9]float32{1, 0, 0, 0, 1, 0, 0, 0, 1} {
		binary.LittleEndian.PutUint32(grp[65+i*4:], math.Float32bits(v))
	}
	rbBody.Write(grp[:])
	rbBody.Write(make([]byte, 4))
	binary.LittleEndian.PutUint32(tmp[:4], 1)
	rbBody.Write(tmp[:4])
	var hole [40]byte
	binary.LittleEndian.PutUint32(hole[0:4], math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(hole[4:8], math.Float32bits(2.0))
	binary.LittleEndian.PutUint32(hole[8:12], math.Float32bits(1.0))
	binary.LittleEndian.PutUint32(hole[12:16], math.Float32bits(1.0))
	binary.LittleEndian.PutUint32(hole[16:20], math.Float32bits(1.0))
	binary.LittleEndian.PutUint32(hole[36:40], math.Float32bits(0.5))
	rbBody.Write(hole[:])
	binary.LittleEndian.PutUint64(tmp[:8], 0x12345678) // static entity ref
	entPay.Write(tmp[:8])
	binary.LittleEndian.PutUint32(tmp[:4], uint32(rbBody.Len()))
	entPay.Write(tmp[:4])
	entPay.Write(rbBody.Bytes())

	c := &rec.Container{
		Version:    8,
		Label:      "UNKNOWN",
		FirstFrame: 0,
		LastFrame:  2,
		Header:     rec.Header{Pairs: []rec.Pair{{Key: "version", Value: "Y11S1_Alpha03"}}},
		FrameTimes: []rec.FrameTime{{Frame: 0, Seconds: 0}, {Frame: 1, Seconds: 0.016}, {Frame: 2, Seconds: 0.033}},
		RegistryRows: []rec.RegistryRow{
			{Key: 1, Kind: secRecords, FirstFrame: 0, LastFrame: 2, BackingID: 1, Payload: nil},
			{Key: 2, Kind: secD354, FirstFrame: 0, LastFrame: 2, BackingID: 2, Payload: nil},
			{Key: 3, Kind: sec3D6A, FirstFrame: 0, LastFrame: 2, BackingID: 3, Payload: nil},
			{Key: 4, Kind: sec35C4, FirstFrame: 0, LastFrame: 2, BackingID: 4, Payload: nil},
			{Key: 5, Kind: sec6F97, FirstFrame: 0, LastFrame: 2, BackingID: 5, Payload: nil},
			{Key: 6, Kind: secC1C2, FirstFrame: 0, LastFrame: 2, BackingID: 6, Payload: nil},
			{Key: 7, Kind: sec832D, FirstFrame: 0, LastFrame: 2, BackingID: 7, Payload: nil},
			{Key: 8, Kind: sec1C78, FirstFrame: 0, LastFrame: 2, BackingID: 8, Payload: worldPay},
		},
		Blocks: []rec.Block{{
			BlockKey: 0, BackingID: 0, FirstFrame: 0, LastFrame: 2,
			Streams: []rec.Stream{
				{Kind: secRecords, Key: 1, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: entPay.Bytes()}, {Frame: 2}}},
				{Kind: secD354, Key: 2, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: soundPay}, {Frame: 2}}},
				{Kind: sec3D6A, Key: 3, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: fxPay}, {Frame: 2}}},
				{Kind: sec35C4, Key: 4, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: ctrlBuf.Bytes()}, {Frame: 2}}},
				{Kind: sec6F97, Key: 5, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: decalPay}, {Frame: 2}}},
				{Kind: secC1C2, Key: 6, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: markerPay}, {Frame: 2}}},
				{Kind: sec832D, Key: 7, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: tlPay}, {Frame: 2}}},
				{Kind: sec1C78, Key: 8, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: worldPay}, {Frame: 2}}},
			},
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

	s := newScanner(rep.Data)
	s.preludeKinds = rep.Container.PreludeKinds
	s.hasTimeTable = len(rep.Container.FrameTimes) > 0
	s.run()
	if !s.framed {
		t.Fatalf("scanner failed to frame reconstructed V8 stream")
	}
	for name, st := range s.stats {
		if st.EntriesOK != st.Entries || st.BytesOK != st.Bytes {
			t.Fatalf("grammar %s did not read 100%%: entries %d/%d bytes %d/%d", name, st.EntriesOK, st.Entries, st.BytesOK, st.Bytes)
		}
	}
	if len(s.records) != 1 || !s.records[0].parsed || s.records[0].key != "update (RealBlast)" {
		t.Fatalf("expected RealBlast record parsed, got %+v", s.records)
	}

	// Anti-chance shuffle control: shuffled payloads must not be accepted by the grammars.
	shuf := newScanner(append([]byte(nil), rep.Data...))
	shuf.preludeKinds = rep.Container.PreludeKinds
	shuf.hasTimeTable = true
	shuf.shuffle = true
	shuf.run()
	var shufOK, shufTotal int64
	for _, st := range shuf.stats {
		shufOK += st.BytesOK
		shufTotal += st.Bytes
	}
	if shufTotal > 0 && shufOK*10 > shufTotal {
		t.Fatalf("shuffle control accepted too many bytes: %d/%d", shufOK, shufTotal)
	}
}

func TestBoneAndP2HashesCRC32(t *testing.T) {
	for h, name := range boneHashes {
		if got := crc32.ChecksumIEEE([]byte(name)); got != h {
			t.Fatalf("boneHashes CRC-32 mismatch for %q: got 0x%08X, want 0x%08X", name, got, h)
		}
	}
	for h, name := range p2CategoryHashes {
		if got := crc32.ChecksumIEEE([]byte(name)); got != h {
			t.Fatalf("p2CategoryHashes CRC-32 mismatch for %q: got 0x%08X, want 0x%08X", name, got, h)
		}
	}
	for h, name := range p2ValueHashes {
		if got := crc32.ChecksumIEEE([]byte(name)); got != h {
			t.Fatalf("p2ValueHashes CRC-32 mismatch for %q: got 0x%08X, want 0x%08X", name, got, h)
		}
	}
}

func TestPass5PaddingGuardrails(t *testing.T) {
	// 1. FXChannel List 7 kind 3: +9 is u8 in {0..3}; +10..+24 is 15 B uninit padding
	//    which MUST remain strictly levelFramed (never probable/decoded).
	var fx bytes.Buffer
	fx.WriteByte(0x80) // bit 7 only
	var tmp [4]byte
	binary.LittleEndian.PutUint32(tmp[:], 1)
	fx.Write(tmp[:])
	rec := make([]byte, 41)
	rec[0] = 3
	binary.LittleEndian.PutUint32(rec[1:], 99)         // instance id
	binary.LittleEndian.PutUint32(rec[5:], 0x66B0F313) // FX_TEAMCOLOR
	rec[9] = 2                                         // u8 type == 2
	// Put nonzero junk in +10..+24 (uninit padding that old code misread as u32+h13+target)
	for i := 10; i < 25; i++ {
		rec[i] = 0xAA
	}
	fx.Write(rec)

	s := newScanner(fx.Bytes())
	c := &cur{b: fx.Bytes(), e: fx.Len(), o: &out{}}
	s.g3D6A(c, "test")
	if c.bad || c.p != c.e {
		t.Fatalf("g3D6A failed on valid kind-3 with nonzero padding: bad=%v p=%d e=%d", c.bad, c.p, c.e)
	}
	// Verify every byte in [5+10 : 5+25] is strictly levelFramed.
	lv := make([]level, fx.Len())
	for _, sp := range c.o.spans {
		for p := sp.a; p < sp.z; p++ {
			if sp.l > lv[p] {
				lv[p] = sp.l
			}
		}
	}
	if lv[5+9] != levelDecoded {
		t.Fatalf("FX L7k3 +9 u8 type should be levelDecoded, got %v", lv[5+9])
	}
	for off := 10; off < 25; off++ {
		if lv[5+off] > levelFramed {
			t.Fatalf("FX L7k3 +%d uninit padding leaked level %v (want <= levelFramed)", off, lv[5+off])
		}
	}

	// 2. SoundChannel List 0 +28..+35 (H-309 falsified) MUST remain strictly <= levelFramed.
	var snd bytes.Buffer
	snd.Write([]byte{0x01, 0x00, 0x01, 0x00}) // mask=1, n=1
	hdr := make([]byte, 56)
	hdr[28] = 0x00
	for i := 29; i < 36; i++ {
		hdr[i] = 0xEE
	}
	snd.Write(hdr)
	snd.Write([]byte{0, 0}) // kn=0, kn=0
	cs := &cur{b: snd.Bytes(), e: snd.Len(), o: &out{}}
	s.gD354(cs, "test")
	if cs.bad || cs.p != cs.e {
		t.Fatalf("gD354 failed on valid List 0 record")
	}
	slv := make([]level, snd.Len())
	for _, sp := range cs.o.spans {
		for p := sp.a; p < sp.z; p++ {
			if sp.l > slv[p] {
				slv[p] = sp.l
			}
		}
	}
	for off := 28; off < 36; off++ {
		if slv[4+off] > levelFramed {
			t.Fatalf("Sound L0 +%d padding leaked level %v (want <= levelFramed)", off, slv[4+off])
		}
	}

	// 3. Transform S&0x10 kind=0 a==1 carries 64 B SE(3) rigid matrix (Discrepancy #1).
	var tr bytes.Buffer
	tr.Write([]byte{0x10, 0x01}) // S=0x10, cnt=1
	var k0 [38]byte              // kind(4) + parent(8) + child(8) + 4*u32(16) + a(1) + b(1)
	k0[36] = 1                   // a == 1
	k0[37] = 1                   // b == 1
	tr.Write(k0[:])
	tr.Write(make([]byte, 64)) // 4x4 SE(3) matrix
	ct := &cur{b: tr.Bytes(), e: tr.Len(), o: &out{}}
	gTransform(ct, false)
	if ct.bad || ct.p != ct.e {
		t.Fatalf("gTransform failed on kind=0 a==1 64 B SE(3): bad=%v p=%d e=%d", ct.bad, ct.p, ct.e)
	}

	// 4. Y11S4 Player P-block (0x1DA01F18, 722 B): stained 1-byte lanes and [0x2C2, 0x2D2) tail
	//    must stay <= levelFramed, and malformed inner n1/n2 splits must not mark fields.
	buildPkt := func(n1, n2 uint32) []byte {
		var p bytes.Buffer
		p.WriteByte(0x04) // S = 0x04 (block only)
		var t4 [4]byte
		binary.LittleEndian.PutUint16(t4[:2], 4+722)
		p.Write(t4[:2])
		binary.LittleEndian.PutUint32(t4[:], playerBlockHashY11S4)
		p.Write(t4[:])
		blk := make([]byte, 722)
		binary.LittleEndian.PutUint32(blk[0x000:], n1)
		// Put nonzero junk in stained lanes (+0x018, +0x058, +0x059, +0x29C..+0x29F) and tail.
		blk[0x018], blk[0x058], blk[0x059] = 0xCC, 0xDD, 0xEE
		for off := 0x29C; off < 0x2A0; off++ {
			blk[off] = 0xAA
		}
		if 4+int(n1)+4 <= len(blk) {
			binary.LittleEndian.PutUint32(blk[4+int(n1):], n2)
		}
		p.Write(blk)
		return p.Bytes()
	}
	goodPkt := buildPkt(698, 16)
	cp := &cur{b: goodPkt, e: len(goodPkt), o: &out{}}
	gPacket(cp)
	if cp.bad || cp.p != cp.e {
		t.Fatalf("gPacket failed on valid Y11S4 player P-block: bad=%v p=%d e=%d", cp.bad, cp.p, cp.e)
	}
	plv := make([]level, len(goodPkt))
	for _, sp := range cp.o.spans {
		for idx := sp.a; idx < sp.z; idx++ {
			if sp.l > plv[idx] {
				plv[idx] = sp.l
			}
		}
	}
	const blkBase = 7 // S(1) + len(2) + hash(4)
	for _, off := range []int{0x018, 0x058, 0x059, 0x29C, 0x29D, 0x29E, 0x29F} {
		if plv[blkBase+off] > levelFramed {
			t.Fatalf("player P-block stained lane +0x%03X leaked level %v", off, plv[blkBase+off])
		}
	}
	for off := 0x2C2; off < 0x2D2; off++ {
		if plv[blkBase+off] > levelFramed {
			t.Fatalf("player P-block tail +0x%03X leaked level %v", off, plv[blkBase+off])
		}
	}
	// Malformed inner split n1=706, n2=8 (same total 722 B, shifts n2 header into tail).
	badPkt := buildPkt(706, 8)
	cpBad := &cur{b: badPkt, e: len(badPkt), o: &out{}}
	gPacket(cpBad)
	for _, sp := range cpBad.o.spans {
		if sp.a >= blkBase && sp.l > levelFramed {
			t.Fatalf("malformed player P-block (n1=706,n2=8) marked level %v at [%d,%d)", sp.l, sp.a, sp.z)
		}
	}

	// 5. Y11S1 41-byte compact kill at tick 515 (low byte 0x03 == TimelineSuicide)
	//    must be rejected by gTimelineTyped and accepted by gTimelineY11S1.
	var tl bytes.Buffer
	var t8 [8]byte
	binary.LittleEndian.PutUint32(tmp[:], 1)
	tl.Write(tmp[:])
	binary.LittleEndian.PutUint32(tmp[:], 515)
	tl.Write(tmp[:])
	binary.LittleEndian.PutUint32(tmp[:], 1)
	tl.Write(tmp[:])
	binary.LittleEndian.PutUint64(t8[:], 0xF0001001)
	tl.Write(t8[:])
	binary.LittleEndian.PutUint64(t8[:], 101)
	tl.Write(t8[:])
	binary.LittleEndian.PutUint64(t8[:], 202)
	tl.Write(t8[:])
	binary.LittleEndian.PutUint64(t8[:], 77)
	tl.Write(t8[:])
	tl.WriteByte(1)
	ctTyped := &cur{b: tl.Bytes(), e: tl.Len(), o: &out{}}
	gTimelineTyped(ctTyped)
	if !ctTyped.bad {
		t.Fatalf("gTimelineTyped accepted Y11S1 41-byte kill at tick 515")
	}
	ctY1 := &cur{b: tl.Bytes(), e: tl.Len(), o: &out{}}
	gTimelineY11S1(ctY1)
	if ctY1.bad || ctY1.p != ctY1.e {
		t.Fatalf("gTimelineY11S1 rejected valid 41-byte kill: bad=%v p=%d e=%d", ctY1.bad, ctY1.p, ctY1.e)
	}
}

func TestRulesMatchesHashesCSV(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "data", "hashes.csv"))
	if err != nil {
		t.Fatalf("read hashes.csv: %v", err)
	}
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("parse hashes.csv: %v", err)
	}
	csvStatus := make(map[uint32]string, len(rows))
	for _, r := range rows[1:] {
		if r[4] == "wrong" {
			continue
		}
		h64, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(r[0], "0x"), "0X"), 16, 32)
		if err != nil {
			t.Fatalf("invalid hash %q: %v", r[0], err)
		}
		csvStatus[uint32(h64)] = r[4]
	}
	wantStr := func(lv level) string {
		if lv == levelDecoded {
			return "decoded"
		}
		return "probable"
	}
	checkMap := func(label string, m map[uint32]level) {
		for h, lv := range m {
			st, ok := csvStatus[h]
			if !ok {
				continue // behavioral / uncracked hashes not in hashes.csv
			}
			if want := wantStr(lv); st != want {
				t.Errorf("%s 0x%08X: rules.go=%s vs hashes.csv=%s", label, h, want, st)
			}
		}
	}
	checkMap("soundSwitchGroups", soundSwitchGroups)
	checkMap("soundSwitchEnums", soundSwitchEnums)
	checkMap("soundRTPCs", soundRTPCs)
	checkMap("fxParamHashes", fxParamHashes)

	for h := range p2CategoryHashes {
		st, ok := csvStatus[h]
		if !ok {
			t.Errorf("p2CategoryHashes 0x%08X missing from hashes.csv", h)
			continue
		}
		// Launcher (0x82EA5743) is >=20r/3m as a WeaponType value even though <20r as a category.
		if p2CategoryConfirmed[h] && st != "decoded" {
			t.Errorf("p2CategoryConfirmed 0x%08X: hashes.csv=%s, want decoded", h, st)
		}
		if !p2CategoryConfirmed[h] && !p2ValueConfirmed[h] && st == "decoded" {
			t.Errorf("p2CategoryHashes 0x%08X unconfirmed in rules.go but decoded in hashes.csv", h)
		}
	}
	for h := range p2ValueHashes {
		st, ok := csvStatus[h]
		if !ok {
			t.Errorf("p2ValueHashes 0x%08X missing from hashes.csv", h)
			continue
		}
		want := "probable"
		if p2ValueConfirmed[h] {
			want = "decoded"
		}
		if st != want {
			t.Errorf("p2ValueHashes 0x%08X: rules.go=%s vs hashes.csv=%s", h, want, st)
		}
	}
	for h := range classConfirmed {
		if st := csvStatus[h]; st != "decoded" {
			t.Errorf("classConfirmed 0x%08X: hashes.csv=%s, want decoded", h, st)
		}
	}
	// Every Pass 4 (H-406, 47 hashes) and Pass 5 (H-506, 20 hashes) HUD property
	// in knownHashes must agree with data/hashes.csv.
	for _, h := range []uint32{
		// H-406 (47 properties: 35 decoded >=20r/3m + 12 probable <20r)
		0xD13DA88D, 0x3187B853, 0x0B64ADA5, 0x2219EC10, 0xD961FC99,
		0x0535B693, 0x05371E09, 0x05E69846, 0x096A58DF, 0x0E056DCB,
		0x10C1AD60, 0x13287B8A, 0x193B18AB, 0x1D8F92B4, 0x1FDC0F3F,
		0x20434024, 0x20A415CB, 0x289F2C57, 0x335EB177, 0x3A4DD1BE,
		0x44D559DE, 0x47500ADE, 0x4766DA41, 0x488A15F4, 0x4A279BFD,
		0x59C8B1A6, 0x69CD7FA0, 0x69E42CFB, 0x832569B0, 0x86F3F519,
		0x8A11F241, 0x94C60334, 0x95431EE0, 0xA1C06B06, 0xB16A3FC4,
		0xB7A950DC, 0xBDB9B0EE, 0xBFF50FF5, 0xC9D2E2A6, 0xD0E17A07,
		0xDCFF86B1, 0xE2063A29, 0xEA971FBE, 0xEF400254, 0xF436CA5F,
		0xF799693C, 0xFE3CED6F,
		// H-506 (20 net-new properties: 13 decoded >=20r/3m + 7 probable <20r)
		0x10145FEA, 0x27B31851, 0x595E515D, 0x80AE7750, 0x462DCD4A, 0x744ABA96,
		0xBF36DF7F, 0xBEF4B548, 0xBF29B310, 0x82499AA0, 0xA0ADB131, 0x61236EF1,
		0xD4396D75, 0x443FC874, 0x95082C6E, 0x857FB6C0, 0xA849510B, 0x03C74BCE,
		0x84ECB690, 0x14C6C425,
	} {
		kh, ok := knownHashes[h]
		if !ok {
			t.Errorf("HUD hash 0x%08X missing from knownHashes", h)
			continue
		}
		if st := csvStatus[h]; st != wantStr(kh.Confidence) {
			t.Errorf("knownHashes 0x%08X (%s): rules.go=%s vs hashes.csv=%s", h, kh.Name, wantStr(kh.Confidence), st)
		}
	}
}

func makeMinimalRecBytes(t *testing.T, phase uint16, extraDuration uint32) []byte {
	t.Helper()
	worldPay := rectest.EncodeWorldChannel(format.WorldFrame{
		HasDuration: true, DurationMs: extraDuration, HasRoundIndex: true, RoundIndex: 0, HasPhaseMask: true, PhaseMask: phase,
	})
	c := &rec.Container{
		Version:    8,
		Label:      "UNKNOWN",
		FirstFrame: 0,
		LastFrame:  2,
		Header:     rec.Header{Pairs: []rec.Pair{{Key: "version", Value: "Y11S1_Alpha03"}}},
		FrameTimes: []rec.FrameTime{{Frame: 0, Seconds: 0}, {Frame: 1, Seconds: 0.016}, {Frame: 2, Seconds: 0.033}},
		RegistryRows: []rec.RegistryRow{
			{Key: 1, Kind: sec1C78, FirstFrame: 0, LastFrame: 2, BackingID: 1, Payload: worldPay},
		},
		Blocks: []rec.Block{{
			BlockKey: 0, BackingID: 0, FirstFrame: 0, LastFrame: 2,
			Streams: []rec.Stream{
				{Kind: sec1C78, Key: 1, Records: []rec.Record{{Frame: 0}, {Frame: 1, Data: worldPay}, {Frame: 2}}},
			},
		}},
	}
	raw, err := rectest.EncodeV8(c, false)
	if err != nil {
		t.Fatalf("EncodeV8: %v", err)
	}
	return raw
}

func TestCoverageParallelDeterminismAndDiffEngine(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 6; i++ {
		raw := makeMinimalRecBytes(t, format.PhaseAction, uint32(180000+i*1000))
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("round-%02d.rec", i+1)), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	json1 := filepath.Join(t.TempDir(), "rep1.json")
	json4 := filepath.Join(t.TempDir(), "rep4.json")
	var so1, se1, so4, se4 bytes.Buffer
	if code := run([]string{"-jobs", "1", "-json", json1, dir}, &so1, &se1); code != 0 {
		t.Fatalf("jobs=1 exit=%d stderr=%s", code, se1.String())
	}
	if code := run([]string{"-jobs", "4", "-json", json4, dir}, &so4, &se4); code != 0 {
		t.Fatalf("jobs=4 exit=%d stderr=%s", code, se4.String())
	}
	b1, err := os.ReadFile(json1)
	if err != nil {
		t.Fatal(err)
	}
	b4, err := os.ReadFile(json4)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b4) {
		t.Fatalf("-jobs 1 and -jobs 4 JSON reports differ")
	}
	if so1.String() != so4.String() {
		t.Fatalf("-jobs 1 and -jobs 4 stdout reports differ")
	}

	// Diff against self with -fail-on-regress must succeed (exit 0) both in live dir mode and JSON-vs-JSON mode.
	var sd, sde bytes.Buffer
	if code := run([]string{"-diff", json1, "-fail-on-regress", dir}, &sd, &sde); code != 0 {
		t.Fatalf("self diff failed: exit=%d stdout=%s stderr=%s", code, sd.String(), sde.String())
	}
	if !strings.Contains(sd.String(), "No coverage regressions detected") {
		t.Fatalf("expected no regressions message, got:\n%s", sd.String())
	}

	// Create a regressed JSON report (decoded dropped, unknown increased) and verify -fail-on-regress exits non-zero.
	repReg, err := loadReport(json1)
	if err != nil {
		t.Fatal(err)
	}
	repReg.Levels[3] -= 10
	repReg.Levels[0] += 10
	regPath := filepath.Join(t.TempDir(), "regressed.json")
	rb, err := json.MarshalIndent(repReg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(regPath, rb, 0o644); err != nil {
		t.Fatal(err)
	}
	sd.Reset()
	sde.Reset()
	if code := run([]string{"-diff", json1, "-fail-on-regress", regPath}, &sd, &sde); code == 0 {
		t.Fatalf("expected non-zero exit on regression, got 0\nstdout:\n%s", sd.String())
	}
	if !strings.Contains(sd.String(), "REGRESSION:") {
		t.Fatalf("expected REGRESSION marker in diff output:\n%s", sd.String())
	}

	// Verify improvement passes -fail-on-regress with exit 0.
	repImp, err := loadReport(json1)
	if err != nil {
		t.Fatal(err)
	}
	repImp.Levels[3] += 10
	repImp.Levels[1] -= 10
	impPath := filepath.Join(t.TempDir(), "improved.json")
	ib, _ := json.MarshalIndent(repImp, "", "  ")
	if err := os.WriteFile(impPath, ib, 0o644); err != nil {
		t.Fatal(err)
	}
	sd.Reset()
	sde.Reset()
	if code := run([]string{"-diff", json1, "-fail-on-regress", impPath}, &sd, &sde); code != 0 {
		t.Fatalf("expected exit 0 on improvement, got %d\n%s", code, sd.String())
	}

	// Verify printReport handles empty/zero totals with zero NaN%.
	var emptyOut bytes.Buffer
	printReport(&emptyOut, &report{
		ByRegion:    map[string]levelCounts{"empty": {}},
		Grammars:    map[string]*grammarStat{"empty": {}},
		RecordTypes: []recordStat{{Key: "zero", Count: 0}},
	}, 10)
	if strings.Contains(emptyOut.String(), "NaN") {
		t.Fatalf("printReport emitted NaN on empty report:\n%s", emptyOut.String())
	}
}
