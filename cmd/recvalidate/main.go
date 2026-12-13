// recvalidate: cross-channel consistency and corpus integrity checker for .rec
// replays.
//
// Usage:
//
//	recvalidate [-jobs N] [-json] [-strict] <file.rec | dir> ...
//
// Checks container/channel decoding, Timeline kills vs HUD killfeed vs
// PlayerLifeState deaths, WorldChannel phase progression vs HUD clock anchors,
// and ControllerChannel pawns vs EntityChannel spawns vs PlayerSamples.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/SorrowXXX/r6-rec-reverse/format"
	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

type Issue struct {
	Severity string `json:"severity"` // "error" or "warning"
	Check    string `json:"check"`
	Message  string `json:"message"`
}

type FileMetrics struct {
	SizeBytes           int     `json:"size_bytes"`
	FrameCount          int     `json:"frame_count"`
	DurationSeconds     float64 `json:"duration_seconds"`
	HeaderPlayers       int     `json:"header_players"`
	ControllerLayout    string  `json:"controller_layout"`
	ControllerPawns     int     `json:"controller_pawns"`
	EntitySpawns        int     `json:"entity_spawns"`
	PlayerSampleCount   int     `json:"player_samples"`
	TimelineKills       int     `json:"timeline_kills"`
	KillfeedKills       int     `json:"killfeed_kills"`
	LifeDeaths          int     `json:"life_deaths"`
	WorldPhases         int     `json:"world_phases"`
	ClockAnchors        int     `json:"clock_anchors"`
	ChannelDecodeErrors int     `json:"channel_decode_errors"`
}

type FileResult struct {
	Path    string      `json:"path"`
	Season  string      `json:"season,omitempty"`
	Version string      `json:"version,omitempty"`
	Status  string      `json:"status"` // "pass", "warn", "fail"
	Metrics FileMetrics `json:"metrics"`
	Issues  []Issue     `json:"issues"`
}

type ValidationReport struct {
	TotalFiles    int          `json:"total_files"`
	Passed        int          `json:"passed"`
	Warnings      int          `json:"warnings"`
	Failed        int          `json:"failed"`
	TotalErrors   int          `json:"total_errors"`
	TotalWarnings int          `json:"total_warnings"`
	Files         []FileResult `json:"files"`
}

var seasonRe = regexp.MustCompile(`^Y\d{1,2}S\d`)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("recvalidate", flag.ContinueOnError)
	fl.SetOutput(stderr)
	jobs := fl.Int("jobs", runtime.NumCPU(), "parallel worker count")
	jsonOut := fl.Bool("json", false, "output validation report as JSON")
	strict := fl.Bool("strict", false, "treat warnings as failures")
	fl.Usage = func() {
		fmt.Fprintln(stderr, "usage: recvalidate [-jobs N] [-json] [-strict] <file.rec|dir> ...")
		fl.PrintDefaults()
	}

	var inputs []string
	for {
		if err := fl.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if fl.NArg() == 0 {
			break
		}
		inputs = append(inputs, fl.Arg(0))
		args = fl.Args()[1:]
	}
	if len(inputs) == 0 || *jobs < 1 {
		fl.Usage()
		return 2
	}

	files := collectFiles(inputs, stderr)
	if len(files) == 0 {
		fmt.Fprintln(stderr, "recvalidate: no .rec files found")
		return 1
	}

	results := validateAll(files, *jobs)
	rep := ValidationReport{
		TotalFiles: len(results),
		Files:      results,
	}
	for _, fr := range results {
		switch fr.Status {
		case "pass":
			rep.Passed++
		case "warn":
			rep.Warnings++
		case "fail":
			rep.Failed++
		}
		for _, is := range fr.Issues {
			if is.Severity == "error" {
				rep.TotalErrors++
			} else {
				rep.TotalWarnings++
			}
		}
	}

	if *jsonOut {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "recvalidate: marshal json: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(b))
	} else {
		printTextReport(stdout, rep)
	}

	if rep.Failed > 0 || (*strict && rep.Warnings > 0) {
		return 1
	}
	return 0
}

func collectFiles(args []string, stderr io.Writer) []string {
	var out []string
	for _, a := range args {
		st, err := os.Stat(a)
		if err != nil {
			fmt.Fprintln(stderr, "recvalidate:", err)
			continue
		}
		if !st.IsDir() {
			out = append(out, a)
			continue
		}
		_ = filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".rec") {
				out = append(out, p)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func validateAll(files []string, jobs int) []FileResult {
	results := make([]FileResult, len(files))
	if jobs <= 1 || len(files) <= 1 {
		for i, p := range files {
			results[i] = validateFile(p)
		}
		return results
	}
	workers := jobs
	if workers > len(files) {
		workers = len(files)
	}
	ch := make(chan int, len(files))
	for i := range files {
		ch <- i
	}
	close(ch)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range ch {
				results[idx] = validateFile(files[idx])
			}
		}()
	}
	wg.Wait()
	return results
}

func validateFile(path string) (res FileResult) {
	res = FileResult{Path: path, Issues: []Issue{}}
	addErr := func(check, msg string, a ...any) {
		res.Issues = append(res.Issues, Issue{Severity: "error", Check: check, Message: fmt.Sprintf(msg, a...)})
	}
	addWarn := func(check, msg string, a ...any) {
		res.Issues = append(res.Issues, Issue{Severity: "warning", Check: check, Message: fmt.Sprintf(msg, a...)})
	}
	defer func() {
		if p := recover(); p != nil {
			addErr("panic", "parser panic: %v", p)
		}
		res.Status = "pass"
		for _, is := range res.Issues {
			if is.Severity == "error" {
				res.Status = "fail"
				break
			}
			if is.Severity == "warning" {
				res.Status = "warn"
			}
		}
	}()

	r, err := rec.Open(path)
	if err != nil {
		addErr("container_open", "open failed: %v", err)
		return res
	}
	res.Version = r.Header.GameVersion()
	res.Season = seasonRe.FindString(res.Version)
	res.Metrics.SizeBytes = len(r.Data)

	// 1. Container & Frame Time Table checks.
	if r.Container == nil {
		addWarn("container_meta", "legacy fallback container without Frame Time Table")
	} else {
		fts := r.Container.FrameTimes
		res.Metrics.FrameCount = len(fts)
		res.Metrics.DurationSeconds = math.Round(r.Container.DurationSeconds()*1000) / 1000
		if len(fts) == 0 {
			addErr("frame_times", "container has empty Frame Time Table")
		}
		for i := 1; i < len(fts); i++ {
			if fts[i].Frame <= fts[i-1].Frame {
				addErr("frame_times", "non-monotonic frame index at entry %d (%d <= %d)", i, fts[i].Frame, fts[i-1].Frame)
				break
			}
			if fts[i].Seconds < fts[i-1].Seconds {
				addErr("frame_times", "non-monotonic timestamp at entry %d (%.6f < %.6f)", i, fts[i].Seconds, fts[i-1].Seconds)
				break
			}
		}
	}

	f, ok := format.Frame(r.Data)
	if !ok {
		addErr("stream_frame", "decompressed stream does not match prelude + sections model")
		return res
	}

	// Helper: seconds between ticks when FrameTimes exists.
	tickDelay := func(from, to int) (float64, bool) {
		if r.Container == nil || from < 0 || to < 0 {
			return 0, false
		}
		s1, ok1 := r.Container.FrameSeconds(uint32(from))
		s2, ok2 := r.Container.FrameSeconds(uint32(to))
		if !ok1 || !ok2 {
			return 0, false
		}
		return s2 - s1, true
	}

	// 2. Per-channel exact decode checks.
	codeVer, _ := strconv.Atoi(r.Header.Get("code"))
	checkChannelDecodes(r, f, res.Season, codeVer, &res.Metrics, addErr)

	// Collect HUD operations and controller layout.
	ops := format.HUDOps(r.Data, f)
	if sc := f.Section(format.HUDChannel); sc != nil {
		nonEmpty := 0
		for _, en := range sc.Entries {
			if en.Len > 0 {
				nonEmpty++
			}
		}
		if nonEmpty > 0 && len(ops) == 0 {
			res.Metrics.ChannelDecodeErrors++
			addErr("channel_decode", "HUDChannel has %d non-empty entries but 0 decoded ops", nonEmpty)
		}
	}

	ctrlLayout := format.DetectControllerLayout(r.Data, f)
	res.Metrics.ControllerLayout = ctrlLayout.String()
	if sc := f.Section(format.ControllerChannel); sc != nil {
		nonEmpty := 0
		for _, en := range sc.Entries {
			if en.Len > 0 {
				nonEmpty++
			}
		}
		if nonEmpty > 0 && ctrlLayout == format.ControllerLayoutUnknown {
			res.Metrics.ChannelDecodeErrors++
			addErr("channel_decode", "ControllerChannel has %d non-empty entries but seasonal layout could not be detected", nonEmpty)
		}
	}
	ctrl := format.ControllerElems(r.Data, f)

	// 3. World phase progression vs HUD clock anchors.
	checkWorldAndClock(r, f, ops, tickDelay, &res.Metrics, addErr, addWarn)

	// 4. Controller pawns vs Entity spawns vs PlayerSamples.
	headerAccts, namesByAcct := collectHeaderPlayers(r.Header)
	res.Metrics.HeaderPlayers = len(headerAccts)
	checkPawnsSpawnsAndSamples(r.Data, f, ctrl, headerAccts, &res.Metrics, addErr, addWarn)

	// 5. Timeline kills vs HUD killfeed vs PlayerLifeState deaths.
	checkCombatConsistency(r.Data, f, ops, res.Season, namesByAcct, tickDelay, &res.Metrics, addErr, addWarn)

	return res
}

func checkChannelDecodes(r *rec.Replay, f *format.File, season string, codeVer int, m *FileMetrics, addErr func(string, string, ...any)) {
	if sc := f.Section(format.WorldChannel); sc != nil {
		bad := 0
		for _, en := range sc.Entries {
			if en.Len == 0 {
				continue
			}
			if _, err := format.DecodeWorldChannel(r.Data[en.Off : en.Off+en.Len]); err != nil {
				bad++
			}
		}
		if bad > 0 {
			m.ChannelDecodeErrors += bad
			addErr("channel_decode", "WorldChannel: %d unreadable entries", bad)
		}
	}
	if sc := f.Section(format.SoundChannel); sc != nil {
		bad := 0
		for _, en := range sc.Entries {
			if en.Len == 0 {
				continue
			}
			if _, err := format.DecodeSoundChannelVersioned(r.Data[en.Off:en.Off+en.Len], codeVer); err != nil {
				bad++
			}
		}
		if bad > 0 {
			m.ChannelDecodeErrors += bad
			addErr("channel_decode", "SoundChannel: %d unreadable entries", bad)
		}
	}
	if sc := f.Section(format.FXChannel); sc != nil {
		if _, bad := format.Effects(r.Data, f); bad > 0 {
			m.ChannelDecodeErrors += bad
			addErr("channel_decode", "FXChannel: %d unreadable entries", bad)
		}
	}
	if sc := f.Section(format.MarkerChannel); sc != nil {
		bad := 0
		for _, en := range sc.Entries {
			if en.Len == 0 {
				continue
			}
			if _, err := format.DecodeMarkerChannel(r.Data[en.Off : en.Off+en.Len]); err != nil {
				bad++
			}
		}
		if bad > 0 {
			m.ChannelDecodeErrors += bad
			addErr("channel_decode", "MarkerChannel: %d unreadable entries", bad)
		}
	}
	if sc := f.Section(format.DecalChannel); sc != nil {
		bad := 0
		for _, en := range sc.Entries {
			if en.Len == 0 {
				continue
			}
			if _, err := format.DecodeDecalChannel(r.Data[en.Off : en.Off+en.Len]); err != nil {
				bad++
			}
		}
		if bad > 0 {
			m.ChannelDecodeErrors += bad
			addErr("channel_decode", "DecalChannel: %d unreadable entries", bad)
		}
	}
	if sc := f.Section(format.TimelineChannel); sc != nil {
		bad := 0
		for _, en := range sc.Entries {
			if en.Len == 0 {
				continue
			}
			if _, err := decodeTimelineAuto(r.Data[en.Off:en.Off+en.Len], season); err != nil {
				bad++
			}
		}
		if bad > 0 {
			m.ChannelDecodeErrors += bad
			addErr("channel_decode", "TimelineChannel: %d unreadable entries", bad)
		}
	}
}

type tlKill struct {
	tick     int
	killer   uint64
	victim   uint64
	headshot bool
}

func laterSeason(a, b string) bool {
	num := func(s string) int {
		y, q, _ := strings.Cut(strings.TrimPrefix(s, "Y"), "S")
		yi, _ := strconv.Atoi(y)
		qi, _ := strconv.Atoi(q)
		return yi*10 + qi
	}
	return num(a) > num(b)
}

func decodeTimelineAuto(p []byte, season string) ([]tlKill, error) {
	switch {
	case season != "" && !laterSeason(season, "Y11S1"):
		ks, err := format.DecodeTimelineY11S1(p)
		if err != nil {
			return nil, err
		}
		out := make([]tlKill, 0, len(ks))
		for _, k := range ks {
			out = append(out, tlKill{tick: int(k.Tick), killer: k.KillerID, victim: k.VictimID, headshot: k.Headshot})
		}
		return out, nil
	case season == "Y11S2":
		fr, err := format.DecodeTimelineY11S2(p)
		if err != nil {
			return nil, err
		}
		out := make([]tlKill, 0, len(fr.Kills))
		for _, e := range fr.Kills {
			out = append(out, tlKill{tick: int(e.Tick), killer: e.Actor.PlayerID, victim: e.Target.PlayerID, headshot: e.Headshot})
		}
		return out, nil
	case season != "":
		evs, err := format.DecodeTimelineY11S3(p)
		if err != nil {
			return nil, err
		}
		return extractY11S3Kills(evs), nil
	default:
		if evs, err := format.DecodeTimelineY11S3(p); err == nil {
			return extractY11S3Kills(evs), nil
		}
		if fr, err := format.DecodeTimelineY11S2(p); err == nil {
			out := make([]tlKill, 0, len(fr.Kills))
			for _, e := range fr.Kills {
				out = append(out, tlKill{tick: int(e.Tick), killer: e.Actor.PlayerID, victim: e.Target.PlayerID, headshot: e.Headshot})
			}
			return out, nil
		}
		ks, err := format.DecodeTimelineY11S1(p)
		if err != nil {
			return nil, err
		}
		out := make([]tlKill, 0, len(ks))
		for _, k := range ks {
			out = append(out, tlKill{tick: int(k.Tick), killer: k.KillerID, victim: k.VictimID, headshot: k.Headshot})
		}
		return out, nil
	}
}

func extractY11S3Kills(evs []format.TimelineEventY11S3) []tlKill {
	var out []tlKill
	for _, e := range evs {
		switch e.Kind {
		case 1, 2:
			out = append(out, tlKill{tick: int(e.Tick), killer: e.Actor.PlayerID, victim: e.Target.PlayerID, headshot: e.Headshot})
		case 3:
			killer := e.Actor.PlayerID
			if killer == 0 {
				killer = e.Target.PlayerID
			}
			out = append(out, tlKill{tick: int(e.Tick), killer: killer, victim: e.Target.PlayerID, headshot: false})
		}
	}
	return out
}

func checkWorldAndClock(r *rec.Replay, f *format.File, ops []format.Op, tickDelay func(int, int) (float64, bool), m *FileMetrics, addErr, addWarn func(string, string, ...any)) {
	wevs := format.WorldEvents(r.Data, f)
	clk := format.NewClock(ops)
	m.ClockAnchors = len(clk.Anchors)

	phaseOrder := map[uint16]int{
		format.PhasePrep:   1,
		format.PhaseAction: 2,
		format.PhaseEnd:    3,
	}
	lastOrder := 0
	actionTick := -1
	hdrRound, hasHdrRound := -1, false
	if v, err := strconv.Atoi(r.Header.Get("roundnumber")); err == nil && v >= 0 {
		hdrRound, hasHdrRound = v, true
	}

	for _, w := range wevs {
		if w.HasRoundIndex && hasHdrRound && int(w.RoundIndex) != hdrRound {
			addErr("world_phase", "WorldChannel round_index=%d disagrees with header roundnumber=%d at tick %d", w.RoundIndex, hdrRound, w.Tick)
		}
		if !w.HasPhase {
			continue
		}
		ord := phaseOrder[w.Phase]
		if ord == 0 {
			continue
		}
		m.WorldPhases++
		if ord < lastOrder {
			addErr("world_phase", "phase regressed backwards at tick %d (0x%04X after order %d)", w.Tick, w.Phase, lastOrder)
		}
		lastOrder = ord
		if w.Phase == format.PhaseAction && actionTick < 0 {
			actionTick = w.Tick
		}
	}

	if actionTick >= 0 && clk.ActionStart >= 0 {
		if dt, ok := tickDelay(actionTick, clk.ActionStart); ok {
			if math.Abs(dt) > 2.0 {
				addErr("clock_sync", "WorldChannel PhaseAction (tick %d) and HUD Clock.ActionStart (tick %d) diverge by %.3fs", actionTick, clk.ActionStart, dt)
			}
		}
	} else if actionTick >= 0 && len(clk.Anchors) == 0 && f.Section(format.HUDChannel) != nil {
		addWarn("clock_sync", "WorldChannel has PhaseAction (tick %d) but HUD has no TimerInSeconds anchors", actionTick)
	}
}

func collectHeaderPlayers(h rec.Header) (map[uint64]bool, map[uint64]map[string]bool) {
	accts := map[uint64]bool{}
	names := map[uint64]map[string]bool{}
	var cur uint64
	for _, p := range h.Pairs {
		switch p.Key {
		case "playerid":
			v, _ := strconv.ParseUint(p.Value, 10, 64)
			cur = v
			if v != 0 {
				accts[v] = true
			}
		case "playername":
			if cur != 0 && p.Value != "" {
				if names[cur] == nil {
					names[cur] = map[string]bool{}
				}
				names[cur][p.Value] = true
			}
		}
	}
	return accts, names
}

func checkPawnsSpawnsAndSamples(data []byte, f *format.File, ctrl []format.ControllerElem, headerAccts map[uint64]bool, m *FileMetrics, addErr, addWarn func(string, string, ...any)) {
	pawns := format.PawnsByAccount(ctrl)
	m.ControllerPawns = len(pawns)

	spawns := format.EntitySpawns(data, f)
	m.EntitySpawns = len(spawns)
	spawnedRefs := make(map[uint64]bool, len(spawns))
	for _, s := range spawns {
		spawnedRefs[s.Ref] = true
	}

	pawnOwners := map[uint64][]uint64{}
	pawnSet := make(map[uint64]bool, len(pawns))
	for acct, pv := range pawns {
		if pv.Pawn == 0 {
			continue
		}
		pawnSet[pv.Pawn] = true
		pawnOwners[pv.Pawn] = append(pawnOwners[pv.Pawn], acct)
		if len(spawns) > 0 && !spawnedRefs[pv.Pawn] {
			addErr("pawn_spawn", "ControllerChannel pawn 0x%X (account %d) has no EntityChannel SPAWN", pv.Pawn, acct)
		}
	}
	for pawn, owners := range pawnOwners {
		if len(owners) > 1 {
			addErr("pawn_shared", "pawn 0x%X is assigned to %d distinct accounts", pawn, len(owners))
		}
	}

	if len(headerAccts) > 0 && len(pawns) > 0 {
		missing := 0
		for acct := range headerAccts {
			if _, ok := pawns[acct]; !ok {
				missing++
			}
		}
		if missing > 0 {
			addWarn("pawn_coverage", "%d of %d header players have no ControllerChannel pawn", missing, len(headerAccts))
		}
	}

	samples := format.PlayerSamples(data, f, pawnSet)
	m.PlayerSampleCount = len(samples)
	sampledPawns := map[uint64]bool{}
	badPos := 0
	for _, s := range samples {
		if s.HasPos {
			sampledPawns[s.Pawn] = true
			for _, v := range s.Pos {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || math.Abs(float64(v)) > 10000 {
					badPos++
					break
				}
			}
		}
	}
	if badPos > 0 {
		addErr("player_samples", "%d player position samples have invalid/out-of-bounds coordinates", badPos)
	}
	if len(samples) > 0 {
		noSamples := 0
		for pawn := range pawnSet {
			if spawnedRefs[pawn] && !sampledPawns[pawn] {
				noSamples++
			}
		}
		if noSamples > 0 {
			addWarn("player_samples", "%d spawned player pawns have zero position samples", noSamples)
		}
	}
}

func checkCombatConsistency(data []byte, f *format.File, ops []format.Op, season string, namesByAcct map[uint64]map[string]bool, tickDelay func(int, int) (float64, bool), m *FileMetrics, addErr, addWarn func(string, string, ...any)) {
	// Collect HUD account <-> name <-> life objects.
	hudAcct := map[uint64]uint64{}
	lifeObjs := map[uint64][]uint64{}
	var vmOrder []uint64
	for i := range ops {
		op := &ops[i]
		switch {
		case op.IsSet() && op.Hash == format.PropAccountID && hudAcct[op.Obj] == 0:
			if v, ok := op.U64(); ok && v != 0 {
				hudAcct[op.Obj] = v
			}
		case op.IsSet() && op.Hash == format.PropReplayUserName && len(op.Val) > 0:
			if a := hudAcct[op.Obj]; a != 0 {
				if namesByAcct[a] == nil {
					namesByAcct[a] = map[string]bool{}
				}
				namesByAcct[a][string(op.Val)] = true
			}
		case op.IsRef() && op.Hash == format.PropPlayerLifeVM && op.Ref2 != 0:
			if lifeObjs[op.Obj] == nil {
				vmOrder = append(vmOrder, op.Obj)
			}
			found := false
			for _, o := range lifeObjs[op.Obj] {
				if o == op.Ref2 {
					found = true
					break
				}
			}
			if !found {
				lifeObjs[op.Obj] = append(lifeObjs[op.Obj], op.Ref2)
			}
		}
	}
	// Second pass for ReplayUserName that arrived before PropAccountID on the same VM.
	for i := range ops {
		op := &ops[i]
		if op.IsSet() && op.Hash == format.PropReplayUserName && len(op.Val) > 0 {
			if a := hudAcct[op.Obj]; a != 0 {
				if namesByAcct[a] == nil {
					namesByAcct[a] = map[string]bool{}
				}
				namesByAcct[a][string(op.Val)] = true
			}
		}
	}

	actionStart := format.NewClock(ops).ActionStart
	hasLifeVM := map[uint64]bool{}
	deathTickByAcct := map[uint64]int{}
	for _, vm := range vmOrder {
		acct := hudAcct[vm]
		if acct == 0 {
			continue
		}
		hasLifeVM[acct] = true
		for _, lo := range lifeObjs[vm] {
			_, evs := format.LifeTimeline(ops, lo, actionStart)
			for _, e := range evs {
				if e.State == format.LifeDead {
					if _, already := deathTickByAcct[acct]; !already {
						deathTickByAcct[acct] = e.Tick
					}
				}
			}
		}
	}
	m.LifeDeaths = len(deathTickByAcct)

	// Deduplicated timeline kills.
	type killKey struct {
		tick           int
		killer, victim uint64
	}
	seenKills := map[killKey]bool{}
	var tlKills []tlKill
	if sc := f.Section(format.TimelineChannel); sc != nil {
		for _, en := range sc.Entries {
			if en.Len == 0 {
				continue
			}
			ks, err := decodeTimelineAuto(data[en.Off:en.Off+en.Len], season)
			if err != nil {
				continue
			}
			for _, k := range ks {
				kk := killKey{k.tick, k.killer, k.victim}
				if !seenKills[kk] {
					seenKills[kk] = true
					tlKills = append(tlKills, k)
				}
			}
		}
	}
	m.TimelineKills = len(tlKills)

	// HUD killfeed kills.
	var kfKills []format.TickerEntry
	for _, t := range format.TickerMessages(ops) {
		if t.LogType == 1 {
			kfKills = append(kfKills, t)
		}
	}
	m.KillfeedKills = len(kfKills)

	// Cross-check 1: Every Timeline kill victim with a linked LifeVM must transition to LifeDead.
	killedVictims := map[uint64]bool{}
	for _, k := range tlKills {
		if k.victim == 0 {
			continue
		}
		killedVictims[k.victim] = true
		if !hasLifeVM[k.victim] {
			continue
		}
		dtick, died := deathTickByAcct[k.victim]
		if !died {
			addErr("kill_vs_life", "Timeline kill at tick %d has no matching PlayerLifeState->dead transition for victim account %d", k.tick, k.victim)
			continue
		}
		if dt, ok := tickDelay(k.tick, dtick); ok && math.Abs(dt) > 2.0 {
			addWarn("kill_vs_life", "Timeline kill (tick %d) and LifeDead (tick %d) for victim %d differ by %.2fs", k.tick, dtick, k.victim, dt)
		}
	}

	// Cross-check 2: PlayerLifeState deaths without a Timeline kill (often disconnect).
	if f.Section(format.TimelineChannel) != nil {
		unexplainedDeaths := 0
		for acct := range deathTickByAcct {
			if !killedVictims[acct] {
				unexplainedDeaths++
			}
		}
		if unexplainedDeaths > 0 {
			addWarn("life_vs_kill", "%d PlayerLifeState deaths have no matching Timeline kill (disconnect?)", unexplainedDeaths)
		}
	}

	// Cross-check 3: HUD killfeed lines vs Timeline kills.
	if len(kfKills) > 0 && f.Section(format.TimelineChannel) != nil {
		if len(tlKills) == 0 {
			addErr("killfeed_vs_timeline", "HUD killfeed has %d kills but TimelineChannel has 0 kills", len(kfKills))
		} else {
			unmatched := 0
			for _, kf := range kfKills {
				matched := false
				for _, tk := range tlKills {
					vMatch := namesByAcct[tk.victim][kf.VictimName] || kf.VictimName == ""
					kMatch := namesByAcct[tk.killer][kf.KillerName] || kf.KillerName == ""
					if !vMatch || !kMatch {
						continue
					}
					if dt, ok := tickDelay(tk.tick, kf.Tick); ok {
						if dt >= -0.5 && dt <= 2.0 {
							matched = true
							break
						}
					} else {
						matched = true
						break
					}
				}
				if !matched {
					unmatched++
				}
			}
			if unmatched > 0 {
				addWarn("killfeed_vs_timeline", "%d of %d HUD killfeed kills did not match a Timeline kill within window", unmatched, len(kfKills))
			}
		}
	}
}

func printTextReport(w io.Writer, rep ValidationReport) {
	for _, fr := range rep.Files {
		tag := strings.ToUpper(fr.Status)
		fmt.Fprintf(w, "[%-4s] %-42s season=%-6s kills=%d/%d/%d phases=%d spawns=%d samples=%d\n",
			tag, filepath.Base(fr.Path), fr.Season,
			fr.Metrics.TimelineKills, fr.Metrics.KillfeedKills, fr.Metrics.LifeDeaths,
			fr.Metrics.WorldPhases, fr.Metrics.EntitySpawns, fr.Metrics.PlayerSampleCount)
		for _, is := range fr.Issues {
			fmt.Fprintf(w, "       %-7s [%s] %s\n", strings.ToUpper(is.Severity), is.Check, is.Message)
		}
	}
	fmt.Fprintf(w, "\nValidated %d file(s): %d pass, %d warn, %d fail (%d errors, %d warnings)\n",
		rep.TotalFiles, rep.Passed, rep.Warnings, rep.Failed, rep.TotalErrors, rep.TotalWarnings)
}
