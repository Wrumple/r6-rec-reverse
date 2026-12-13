package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SorrowXXX/r6-rec-reverse/format"
	"github.com/SorrowXXX/r6-rec-reverse/internal/rectest"
	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

func buildDumpFixture(t *testing.T) string {
	t.Helper()
	// Minimal HUD payload with PropHealth (0xC9762625) = 100.
	u32 := func(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
	u64 := func(v uint64) []byte { return binary.LittleEndian.AppendUint64(nil, v) }
	op := append([]byte{format.OpSetObj}, u64(0xB2001)...)
	op = append(op, u32(format.PropHealth)...)
	op = append(op, 4)
	op = append(op, u32(100)...)
	lot := append([]byte{0x18}, u64(1)...)
	lot = append(lot, u32(0)...)
	lot = append(lot, u32(1)...)
	lot = append(lot, op...)
	hudPay := append([]byte{1}, u32(uint32(len(lot)))...)
	hudPay = append(hudPay, lot...)

	tlPay, err := rectest.EncodeTimelineY11S3([]format.TimelineEventY11S3{
		{Kind: 9, Tick: 100, PhaseRaw: 3},
		{Kind: 3, Tick: 250, WeaponID: 133651070436, SourceID: 0xF0001, Target: format.TimelineSeat{PlayerID: 55}},
	})
	if err != nil {
		t.Fatal(err)
	}

	c := &rec.Container{
		Version: 8, Label: "UNKNOWN", FirstFrame: 0, LastFrame: 300,
		Header: rec.Header{Pairs: []rec.Pair{
			{Key: "version", Value: "Y11S4_Alpha05"},
			{Key: "code", Value: "10035000"},
			{Key: "worldid", Value: "231702797556"},
			{Key: "gamemodeid", Value: "327933806"},
			{Key: "roundnumber", Value: "0"},
		}},
	}
	for i := uint32(0); i <= 300; i++ {
		c.FrameTimes = append(c.FrameTimes, rec.FrameTime{Frame: i, Seconds: float64(i) * 0.01})
	}
	c.RegistryRows = []rec.RegistryRow{
		{Key: 1, Kind: format.WorldChannel, LastFrame: 300, BackingID: 1},
		{Key: 2, Kind: format.HUDChannel, LastFrame: 300, BackingID: 2, Payload: hudPay},
		{Key: 3, Kind: format.TimelineChannel, LastFrame: 300, BackingID: 3},
	}
	c.Blocks = []rec.Block{{
		LastFrame: 300,
		Streams: []rec.Stream{
			{Kind: format.WorldChannel, Key: 1, Records: []rec.Record{
				{Frame: 0, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: format.PhasePrep})},
				{Frame: 100, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasDuration: true, DurationMs: 180000, HasPhaseMask: true, PhaseMask: format.PhaseAction})},
				{Frame: 290, Data: rectest.EncodeWorldChannel(format.WorldFrame{HasPhaseMask: true, PhaseMask: format.PhaseEnd})},
			}},
			{Kind: format.HUDChannel, Key: 2, Records: []rec.Record{
				{Frame: 150, Data: hudPay},
			}},
			{Kind: format.TimelineChannel, Key: 3, Records: []rec.Record{
				{Frame: 250, Data: tlPay},
			}},
		},
	}}

	raw, err := rectest.EncodeV8(c, false)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "sample.rec")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRecDumpHashLookupStandaloneAndInFile(t *testing.T) {
	// Standalone catalog lookup for Health (0xC9762625) in JSON.
	var so, se bytes.Buffer
	if code := run([]string{"-hash", "0xC9762625", "-json"}, &so, &se); code != 0 {
		t.Fatalf("standalone -hash exit=%d err=%s", code, se.String())
	}
	var res struct {
		Matches []catalogMatch `json:"matches"`
	}
	if err := json.Unmarshal(so.Bytes(), &res); err != nil {
		t.Fatalf("json unmarshal: %v", err)
	}
	if len(res.Matches) == 0 || res.Matches[0].Name != "Health" {
		t.Fatalf("expected Health match, got %+v", res.Matches)
	}

	// Standalone lookup for 64-bit weapon ID (AK-12 = 1366019220 = 0x516BCC94) in both hex and decimal.
	for _, q := range []string{"0x516BCC94", "1366019220"} {
		so.Reset()
		se.Reset()
		if code := run([]string{"-hash", q}, &so, &se); code != 0 || !strings.Contains(so.String(), "AK-12") {
			t.Fatalf("weapon lookup %q failed: code=%d out=%s err=%s", q, code, so.String(), se.String())
		}
	}

	// In-file lookup for PropHealth finds both prelude (-1) and tick 150 hits.
	p := buildDumpFixture(t)
	so.Reset()
	se.Reset()
	if code := run([]string{"-hash", "0xC9762625", "-tick", "100:200", "-json", p}, &so, &se); code != 0 {
		t.Fatalf("in-file -hash exit=%d err=%s", code, se.String())
	}
	var fileRes struct {
		Matches []catalogMatch `json:"matches"`
		Hits    []struct {
			Tick int `json:"tick"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(so.Bytes(), &fileRes); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(fileRes.Hits) != 1 || fileRes.Hits[0].Tick != 150 {
		t.Fatalf("expected 1 hit at tick 150 within 100:200, got %+v", fileRes.Hits)
	}
}

func TestRecDumpChannelTickAndJSON(t *testing.T) {
	p := buildDumpFixture(t)

	// 1. Default JSON summary.
	var so, se bytes.Buffer
	if code := run([]string{"-json", p}, &so, &se); code != 0 {
		t.Fatalf("summary -json exit=%d err=%s", code, se.String())
	}
	var sum struct {
		Map      string           `json:"map"`
		Mode     string           `json:"mode"`
		Sections []summarySection `json:"sections"`
	}
	if err := json.Unmarshal(so.Bytes(), &sum); err != nil {
		t.Fatalf("summary json: %v", err)
	}
	if sum.Map != "Oregon" || sum.Mode != "Bomb" || len(sum.Sections) != 3 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// 2. -channel world -tick 50:200 -> only tick 100 (action).
	so.Reset()
	se.Reset()
	if code := run([]string{"-channel", "world", "-tick", "50:200", "-json", p}, &so, &se); code != 0 {
		t.Fatalf("channel world exit=%d err=%s", code, se.String())
	}
	var ch struct {
		Channel string           `json:"channel"`
		Count   int              `json:"count"`
		Entries []inspectedEntry `json:"entries"`
	}
	if err := json.Unmarshal(so.Bytes(), &ch); err != nil {
		t.Fatalf("channel json: %v", err)
	}
	if ch.Channel != "WorldChannel" || ch.Count != 1 || ch.Entries[0].Tick != 100 {
		t.Fatalf("unexpected world channel dump: %+v", ch)
	}

	// 3. -channel 0x832DE4EE (TimelineChannel by hex hash).
	so.Reset()
	se.Reset()
	if code := run([]string{"-channel", "0x832DE4EE", p}, &so, &se); code != 0 {
		t.Fatalf("channel timeline exit=%d err=%s", code, se.String())
	}
	if !strings.Contains(so.String(), "TimelineChannel") || !strings.Contains(so.String(), "2 event(s)") {
		t.Fatalf("unexpected timeline output:\n%s", so.String())
	}

	// 4. -channel hud -tick -1:0 -> prelude only.
	so.Reset()
	se.Reset()
	if code := run([]string{"-channel", "hud", "-tick", "-1:0", "-json", p}, &so, &se); code != 0 {
		t.Fatalf("channel hud exit=%d err=%s", code, se.String())
	}
	var hudCh struct {
		Count   int              `json:"count"`
		Entries []inspectedEntry `json:"entries"`
	}
	if err := json.Unmarshal(so.Bytes(), &hudCh); err != nil {
		t.Fatalf("hud json: %v", err)
	}
	if hudCh.Count != 1 || hudCh.Entries[0].Tick != -1 {
		t.Fatalf("expected 1 prelude HUD entry, got %+v", hudCh)
	}
}
