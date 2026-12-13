package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SorrowXXX/r6-rec-reverse/format"
	"github.com/SorrowXXX/r6-rec-reverse/internal/rectest"
	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

func u32b(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
func u64b(v uint64) []byte { return binary.LittleEndian.AppendUint64(nil, v) }

func hudOpSet(obj uint64, hash uint32, val []byte) []byte {
	b := append([]byte{format.OpSetObj}, u64b(obj)...)
	b = append(b, u32b(hash)...)
	b = append(b, byte(len(val)))
	return append(b, val...)
}

func hudOpRef(obj uint64, hash uint32, to uint64, cls uint32) []byte {
	b := append([]byte{format.OpRefObj}, u64b(obj)...)
	b = append(b, u32b(hash)...)
	b = append(b, u64b(to)...)
	return append(b, u32b(cls)...)
}

func hudPayload(ch int, ops ...[]byte) []byte {
	lot := append([]byte{0x18}, u64b(1)...)
	lot = append(lot, u32b(0)...)
	lot = append(lot, u32b(uint32(len(ops)))...)
	for _, o := range ops {
		lot = append(lot, o...)
	}
	out := []byte{byte(ch + 1)}
	for i := 0; i < ch; i++ {
		out = append(out, u32b(0)...)
	}
	out = append(out, u32b(uint32(len(lot)))...)
	return append(out, lot...)
}

func playerSpawnRec(pawn uint64) []byte {
	body := make([]byte, 49)
	body = append(body, u32b(1)...)
	body = append(body, u32b(format.ClassPlayer)...)
	body = append(body, u64b(0x1122334455)...)
	body = append(body, u32b(0)...)
	body = append(body, u32b(12)...) // >= minPlayerSlots
	body = append(body, make([]byte, 12*16+17)...)
	rec := append(u64b(pawn), u32b(uint32(4+len(body)))...)
	rec = append(rec, u32b(0xFE857361)...)
	return append(rec, body...)
}

func playerMoveEntry(pawn uint64, x, y, z float32) []byte {
	b := append([]byte{1, 0}, u64b(pawn)...)
	b = append(b, u32b(4+18)...)
	b = append(b, u32b(0xFE857360)...)
	b = append(b, 0x80, 0x01)
	b = append(b, u32b(math.Float32bits(x))...)
	b = append(b, u32b(math.Float32bits(y))...)
	b = append(b, u32b(math.Float32bits(z))...)
	return append(b, u32b(0)...)
}

type fixtureOpts struct {
	dropLifeDeath   bool
	regressPhase    bool
	clockDrift      bool
	dropBravoSpawn  bool
	corruptWorld    bool
	includeKillfeed bool
}

func buildConsistentReplay(t *testing.T, opts fixtureOpts) []byte {
	t.Helper()
	const (
		accA, pawnA, vmA, lifeA = uint64(1001), uint64(0xF0000101), uint64(0xA1001), uint64(0xB2001)
		accB, pawnB, vmB, lifeB = uint64(1002), uint64(0xF0000102), uint64(0xA1002), uint64(0xB2002)
	)
	c := &rec.Container{
		Version: 8, Label: "UNKNOWN", FirstFrame: 0, LastFrame: 1000,
		Header: rec.Header{Pairs: []rec.Pair{
			{Key: "version", Value: "Y11S4_Alpha05"},
			{Key: "code", Value: "10035000"},
			{Key: "roundnumber", Value: "0"},
			{Key: "playerid", Value: "1001"},
			{Key: "playername", Value: "Alice"},
			{Key: "playerid", Value: "1002"},
			{Key: "playername", Value: "Bob"},
		}},
	}
	for i := uint32(0); i <= 1000; i++ {
		c.FrameTimes = append(c.FrameTimes, rec.FrameTime{Frame: i, Seconds: float64(i) * 0.01}) // 10 ms/frame -> 10s total
	}

	addStream := func(kind uint32, opening []byte, recs ...rec.Record) {
		n := uint32(len(c.RegistryRows) + 1)
		c.RegistryRows = append(c.RegistryRows, rec.RegistryRow{Key: uint64(n), Kind: kind, LastFrame: 1000, BackingID: n, Payload: opening})
		if len(c.Blocks) == 0 {
			c.Blocks = []rec.Block{{LastFrame: 1000}}
		}
		c.Blocks[0].Streams = append(c.Blocks[0].Streams, rec.Stream{Kind: kind, Key: uint64(n), Records: recs})
	}

	// EntityChannel spawns + movement samples.
	spawns := []byte{2, 0}
	if opts.dropBravoSpawn {
		spawns = []byte{1, 0}
	}
	spawns = append(spawns, playerSpawnRec(pawnA)...)
	if !opts.dropBravoSpawn {
		spawns = append(spawns, playerSpawnRec(pawnB)...)
	}
	addStream(format.EntityChannel, spawns,
		rec.Record{Frame: 50, Data: playerMoveEntry(pawnA, 1, 2, 3)},
		rec.Record{Frame: 51, Data: playerMoveEntry(pawnB, 4, 5, 3)},
	)

	// ControllerChannel (Y11S4: g=0x01 pawn).
	var ctrl []byte
	ctrl = append(ctrl, 2)
	ctrl = append(ctrl, u64b(accA)...)
	ctrl = append(ctrl, 0x00, 0x01)
	ctrl = append(ctrl, u64b(pawnA)...)
	ctrl = append(ctrl, u64b(accB)...)
	ctrl = append(ctrl, 0x00, 0x01)
	ctrl = append(ctrl, u64b(pawnB)...)
	addStream(format.ControllerChannel, ctrl, rec.Record{Frame: 10, Data: ctrl})

	// WorldChannel.
	wRecs := []rec.Record{
		{Frame: 0, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasRoundIndex: true, RoundIndex: 0, HasPhaseMask: true, PhaseMask: format.PhasePrep})},
		{Frame: 100, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasDuration: true, DurationMs: 180000, HasPhaseMask: true, PhaseMask: format.PhaseAction})},
		{Frame: 900, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: format.PhaseEnd})},
	}
	if opts.regressPhase {
		wRecs = append(wRecs, rec.Record{Frame: 950, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: format.PhasePrep})})
	}
	if opts.corruptWorld {
		wRecs = append(wRecs, rec.Record{Frame: 960, Data: []byte{0xFF, 0x01}})
	}
	addStream(format.WorldChannel, nil, wRecs...)

	// HUDChannel: players, timer, life death, optional killfeed.
	hudOpen := hudPayload(0,
		hudOpSet(vmA, format.PropReplayUserName, []byte("Alice")),
		hudOpSet(vmA, format.PropAccountID, u64b(accA)),
		hudOpRef(vmA, format.PropPlayerLifeVM, lifeA, 0x3FC6980C),
		hudOpSet(lifeA, format.PropHealth, u32b(100)),
		hudOpSet(lifeA, format.PropPlayerLifeState, u32b(0)),
		hudOpSet(vmB, format.PropReplayUserName, []byte("Bob")),
		hudOpSet(vmB, format.PropAccountID, u64b(accB)),
		hudOpRef(vmB, format.PropPlayerLifeVM, lifeB, 0x3FC6980C),
		hudOpSet(lifeB, format.PropHealth, u32b(100)),
		hudOpSet(lifeB, format.PropPlayerLifeState, u32b(0)),
	)
	actionFrame := uint32(100)
	if opts.clockDrift {
		actionFrame = 500 // 4.0s away from WorldChannel PhaseAction at frame 100
	}
	hudRecs := []rec.Record{
		{Frame: 10, Data: hudPayload(0, hudOpSet(0xE1, format.PropTimerInSeconds, u32b(45)))},
		{Frame: actionFrame, Data: hudPayload(0, hudOpSet(0xE1, format.PropTimerInSeconds, u32b(180)))},
	}
	if !opts.dropLifeDeath {
		hudRecs = append(hudRecs, rec.Record{Frame: 600, Data: hudPayload(0, hudOpSet(lifeB, format.PropPlayerLifeState, u32b(format.LifeDead)))})
	}
	if opts.includeKillfeed {
		hudRecs = append(hudRecs, rec.Record{Frame: 605, Data: hudPayload(1,
			hudOpSet(0xC1, format.PropTickerIndex, u32b(0)),
			hudOpSet(0xC1, format.PropTickerLogType, u32b(1)),
			hudOpSet(0xC1, format.PropKillerName, []byte("Alice")),
			hudOpSet(0xC1, format.PropVictimName, []byte("Bob")),
			hudOpSet(0xC1, format.PropIsHeadshot, []byte{1}),
		)})
	}
	addStream(format.HUDChannel, hudOpen, hudRecs...)

	// TimelineChannel (Y11S4 typed: Alice kills Bob at frame 600).
	tlPay, err := rectest.EncodeTimelineY11S3([]format.TimelineEventY11S3{
		{Kind: 1, Tick: 600, WeaponID: 1366019220, SourceID: pawnA, Actor: format.TimelineSeat{PlayerID: accA}, Target: format.TimelineSeat{PlayerID: accB}, Headshot: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	addStream(format.TimelineChannel, nil, rec.Record{Frame: 600, Data: tlPay})

	raw, err := rectest.EncodeV8(c, false)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRecValidateCleanAndParallelJSON(t *testing.T) {
	dir := t.TempDir()
	raw := buildConsistentReplay(t, fixtureOpts{includeKillfeed: true})
	for i := 0; i < 4; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("clean-%02d.rec", i+1)), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var so1, se1, so4, se4 bytes.Buffer
	if code := run([]string{"-jobs", "1", "-json", dir}, &so1, &se1); code != 0 {
		t.Fatalf("jobs=1 exit=%d stdout=%s stderr=%s", code, so1.String(), se1.String())
	}
	if code := run([]string{"-jobs", "4", "-json", dir}, &so4, &se4); code != 0 {
		t.Fatalf("jobs=4 exit=%d stdout=%s stderr=%s", code, so4.String(), se4.String())
	}
	if so1.String() != so4.String() {
		t.Fatalf("-jobs 1 and -jobs 4 JSON output differed")
	}
	var rep ValidationReport
	if err := json.Unmarshal(so1.Bytes(), &rep); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if rep.TotalFiles != 4 || rep.Passed != 4 || rep.Failed != 0 || rep.TotalErrors != 0 {
		t.Fatalf("unexpected validation report: %+v", rep)
	}
	if rep.Files[0].Metrics.TimelineKills != 1 || rep.Files[0].Metrics.KillfeedKills != 1 || rep.Files[0].Metrics.LifeDeaths != 1 {
		t.Fatalf("unexpected combat metrics: %+v", rep.Files[0].Metrics)
	}
}

func TestRecValidateDetectsCrossChannelViolations(t *testing.T) {
	cases := []struct {
		name      string
		opts      fixtureOpts
		wantCheck string
	}{
		{"missing_life_death", fixtureOpts{dropLifeDeath: true, includeKillfeed: true}, "kill_vs_life"},
		{"phase_regression", fixtureOpts{regressPhase: true, includeKillfeed: true}, "world_phase"},
		{"clock_drift", fixtureOpts{clockDrift: true, includeKillfeed: true}, "clock_sync"},
		{"missing_pawn_spawn", fixtureOpts{dropBravoSpawn: true, includeKillfeed: true}, "pawn_spawn"},
		{"corrupt_world_channel", fixtureOpts{corruptWorld: true, includeKillfeed: true}, "channel_decode"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), tc.name+".rec")
			if err := os.WriteFile(p, buildConsistentReplay(t, tc.opts), 0o644); err != nil {
				t.Fatal(err)
			}
			var so, se bytes.Buffer
			code := run([]string{"-json", p}, &so, &se)
			if code == 0 {
				t.Fatalf("expected non-zero exit for %s, got 0\n%s", tc.name, so.String())
			}
			var rep ValidationReport
			if err := json.Unmarshal(so.Bytes(), &rep); err != nil {
				t.Fatalf("unmarshal json: %v", err)
			}
			found := false
			for _, is := range rep.Files[0].Issues {
				if is.Check == tc.wantCheck && is.Severity == "error" {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected error check %q, got issues: %+v", tc.wantCheck, rep.Files[0].Issues)
			}
		})
	}

	// Damaged file must fail container_open.
	bad := filepath.Join(t.TempDir(), "broken.rec")
	_ = os.WriteFile(bad, []byte("not a rec file"), 0o644)
	var so, se bytes.Buffer
	if code := run([]string{bad}, &so, &se); code == 0 || !strings.Contains(so.String(), "container_open") {
		t.Fatalf("expected container_open failure, code=%d out=%s", code, so.String())
	}
}
