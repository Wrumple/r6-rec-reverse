// recdump: decompress a .rec replay, inspect its layout and channels, and look
// up catalog hashes.
//
// Usage:
//
//	recdump [-o out.bin] [-channel <name|hash>] [-tick <from:to>] [-hash <0xHEX>] [-json] [file.rec]
package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/SorrowXXX/r6-rec-reverse/format"
	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

type tickRange struct {
	set    bool
	hasMin bool
	min    int
	hasMax bool
	max    int
}

func (r tickRange) match(tick int) bool {
	if !r.set {
		return true
	}
	if r.hasMin && tick < r.min {
		return false
	}
	if r.hasMax && tick > r.max {
		return false
	}
	return true
}

func parseTickRange(spec string) (tickRange, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return tickRange{}, nil
	}
	if !strings.Contains(spec, ":") {
		v, err := strconv.Atoi(spec)
		if err != nil {
			return tickRange{}, fmt.Errorf("invalid -tick %q: %w", spec, err)
		}
		return tickRange{set: true, hasMin: true, min: v, hasMax: true, max: v}, nil
	}
	loStr, hiStr, _ := strings.Cut(spec, ":")
	tr := tickRange{set: true}
	if loStr != "" {
		v, err := strconv.Atoi(loStr)
		if err != nil {
			return tickRange{}, fmt.Errorf("invalid -tick lower bound %q: %w", loStr, err)
		}
		tr.hasMin, tr.min = true, v
	}
	if hiStr != "" {
		v, err := strconv.Atoi(hiStr)
		if err != nil {
			return tickRange{}, fmt.Errorf("invalid -tick upper bound %q: %w", hiStr, err)
		}
		tr.hasMax, tr.max = true, v
	}
	if tr.hasMin && tr.hasMax && tr.min > tr.max {
		return tickRange{}, fmt.Errorf("invalid -tick %q: from (%d) > to (%d)", spec, tr.min, tr.max)
	}
	return tr, nil
}

func parseHashQuery(spec string) (uint64, error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return 0, errors.New("empty hash")
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return strconv.ParseUint(s[2:], 16, 64)
	}
	hasHexLetter := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			hasHexLetter = true
			break
		}
	}
	if hasHexLetter {
		return strconv.ParseUint(s, 16, 64)
	}
	return strconv.ParseUint(s, 10, 64)
}

var channelAliases = map[string]uint32{
	"entity":       format.EntityChannel,
	"sound":        format.SoundChannel,
	"hud":          format.HUDChannel,
	"fx":           format.FXChannel,
	"controller":   format.ControllerChannel,
	"decal":        format.DecalChannel,
	"timeline":     format.TimelineChannel,
	"marker":       format.MarkerChannel,
	"world":        format.WorldChannel,
	"deferred":     format.DeferredChannel,
	"cameraeffect": format.CameraEffectChannel,
}

func resolveChannel(spec string) (uint32, error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return 0, nil
	}
	norm := strings.ToLower(strings.TrimSuffix(strings.ToLower(s), "channel"))
	if h, ok := channelAliases[norm]; ok {
		return h, nil
	}
	v, err := parseHashQuery(s)
	if err != nil || v > 0xFFFFFFFF {
		return 0, fmt.Errorf("unknown channel %q (expected channel name or 32-bit hex hash)", spec)
	}
	return uint32(v), nil
}

type catalogMatch struct {
	Catalog string `json:"catalog"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Detail  string `json:"detail,omitempty"`
}

var knownConstants32 = []struct {
	Hash    uint32
	Catalog string
	Name    string
	Detail  string
}{
	{format.ClassPlayer, "EntityComponent", "ClassPlayer", "characters and driven entities"},
	{format.ClassWeapon, "EntityComponent", "ClassWeapon", "weapons in hand"},
	{format.CompDriven, "EntityComponent", "CompDriven", "drones and driven machines"},
	{format.CompObservable, "EntityComponent", "CompObservable", "observable camera"},
	{format.CompThrown, "EntityComponent", "CompThrown", "thrown or launched"},
	{format.CompPlaced, "EntityComponent", "CompPlaced", "placed gadget"},
	{format.CompHeld, "EntityComponent", "CompHeld", "held item"},
	{format.SlotPrimaryWeapon, "LoadoutSlot", "PrimaryWeapon", "CRC-32 literal"},
	{format.SlotSecondaryWeapon, "LoadoutSlot", "SecondaryWeapon", "CRC-32 literal"},
	{format.SlotPrimaryGadget, "LoadoutSlot", "PrimaryGadget", "CRC-32 literal"},
	{format.SlotSecondaryGadget, "LoadoutSlot", "SecondaryGadget", "CRC-32 literal"},
	{format.ClassOperatorBanningVM, "HUDClass", "OperatorBanningViewModel", "CRC-32 literal"},
	{format.ClassBanSlotVM, "HUDClass", "BanSlotViewModel", "ban slot element class"},
	{format.VFXWorldPosHash, "FXParam", "VFXWorldPosHash", "bit-4 world position param"},
	{format.BloodVFXHash, "FXHash", "BloodVFXHash", "blood impact cue"},
}

func lookupHash(val uint64) []catalogMatch {
	var out []catalogMatch
	if val <= 0xFFFFFFFF {
		h32 := uint32(val)
		idHex := fmt.Sprintf("0x%08X", h32)
		if name := format.SectionName(h32); name != "" {
			out = append(out, catalogMatch{Catalog: "Channel", ID: idHex, Name: name})
		}
		for _, e := range format.HUDPropertyCatalog {
			if e.Hash == h32 {
				detail := "behavioral alias"
				if e.LiteralCRC32 {
					detail = "literal IEEE CRC-32"
				}
				out = append(out, catalogMatch{Catalog: "HUDProperty", ID: idHex, Name: e.Name, Detail: detail})
				break
			}
		}
		if sc, ok := format.AnimSchemas[h32]; ok {
			out = append(out, catalogMatch{
				Catalog: "AnimSchema", ID: idHex, Name: sc.Seasons,
				Detail: fmt.Sprintf("len1=%d len2=%d pitch=%d stance=%d loco=%d", sc.Len1, sc.Len2, sc.Pitch, sc.StanceU32, sc.Loco),
			})
		}
		if name, ok := format.HolsterSlotHashes[h32]; ok {
			out = append(out, catalogMatch{Catalog: "HolsterSlot", ID: idHex, Name: name})
		}
		if format.BombVFXHashes[h32] {
			out = append(out, catalogMatch{Catalog: "FXHash", ID: idHex, Name: "BombVFX"})
		}
		if item, ok := format.ItemNames[h32]; ok {
			detail := item.Operator
			if detail == "" {
				detail = "shared"
			}
			out = append(out, catalogMatch{Catalog: "ItemName", ID: strconv.FormatUint(val, 10), Name: item.Name, Detail: detail})
		}
		for _, kc := range knownConstants32 {
			if kc.Hash == h32 {
				out = append(out, catalogMatch{Catalog: kc.Catalog, ID: idHex, Name: kc.Name, Detail: kc.Detail})
			}
		}
	}
	idStr := fmt.Sprintf("0x%X (%d)", val, val)
	if name, ok := format.Operators[val]; ok {
		out = append(out, catalogMatch{Catalog: "Operator", ID: idStr, Name: name})
	}
	if name, ok := format.OperatorPortraits[val]; ok {
		out = append(out, catalogMatch{Catalog: "OperatorPortrait", ID: idStr, Name: name})
	}
	if name, ok := format.OperatorSpawnAssets[val]; ok {
		out = append(out, catalogMatch{Catalog: "OperatorSpawnAsset", ID: idStr, Name: name})
	}
	if w, ok := format.Weapons[val]; ok {
		out = append(out, catalogMatch{Catalog: "Weapon", ID: idStr, Name: w.Name, Detail: w.Category})
	}
	if g, ok := format.GadgetArchetypes[val]; ok {
		out = append(out, catalogMatch{Catalog: "GadgetArchetype", ID: idStr, Name: g.Name, Detail: g.Kind})
	}
	if name, ok := format.Worlds[val]; ok {
		out = append(out, catalogMatch{Catalog: "World", ID: idStr, Name: name})
	}
	if name, ok := format.GameModes[val]; ok {
		out = append(out, catalogMatch{Catalog: "GameMode", ID: idStr, Name: name})
	}
	if w, ok := format.BarricadeArchetypeWidths[val]; ok {
		out = append(out, catalogMatch{Catalog: "BarricadeArchetype", ID: idStr, Name: "Barricade", Detail: fmt.Sprintf("width=%.3fm", w)})
	}
	if format.ReinforcementArchetypes[val] {
		out = append(out, catalogMatch{Catalog: "ReinforcementArchetype", ID: idStr, Name: "Reinforcement"})
	}
	if val == format.DefuserArchetype {
		out = append(out, catalogMatch{Catalog: "Archetype", ID: idStr, Name: "Defuser"})
	}
	if val == format.RappelRopeArchetype {
		out = append(out, catalogMatch{Catalog: "Archetype", ID: idStr, Name: "RappelRope"})
	}
	return out
}

func hudNameMap() map[uint32]string {
	m := make(map[uint32]string, len(format.HUDPropertyCatalog))
	for _, e := range format.HUDPropertyCatalog {
		m[e.Hash] = e.Name
	}
	return m
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("recdump", flag.ContinueOnError)
	fl.SetOutput(stderr)
	outPath := fl.String("o", "", "write the decompressed stream to this file")
	channelFlag := fl.String("channel", "", "inspect a channel by name or hex hash (e.g. hud, timeline, world, 0x832DE4EE)")
	tickFlag := fl.String("tick", "", "filter entries by tick range (from:to, from:, :to, or N; -1 for prelude)")
	hashFlag := fl.String("hash", "", "look up a hex/decimal hash in format catalogs (and in the replay if a file is given)")
	jsonOut := fl.Bool("json", false, "output structured JSON")
	fl.Usage = func() {
		fmt.Fprintln(stderr, "usage: recdump [-o out.bin] [-channel <name|hash>] [-tick <from:to>] [-hash <0xHEX>] [-json] [file.rec]")
		fl.PrintDefaults()
	}

	var pos []string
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
		pos = append(pos, fl.Arg(0))
		args = fl.Args()[1:]
	}

	tr, err := parseTickRange(*tickFlag)
	if err != nil {
		fmt.Fprintln(stderr, "recdump:", err)
		return 2
	}

	var chHash uint32
	if *channelFlag != "" {
		chHash, err = resolveChannel(*channelFlag)
		if err != nil {
			fmt.Fprintln(stderr, "recdump:", err)
			return 2
		}
	}

	var queryHash uint64
	hasQueryHash := false
	if *hashFlag != "" {
		queryHash, err = parseHashQuery(*hashFlag)
		if err != nil {
			fmt.Fprintf(stderr, "recdump: invalid -hash %q: %v\n", *hashFlag, err)
			return 2
		}
		hasQueryHash = true
	}

	// Standalone -hash catalog lookup (no .rec file required).
	if hasQueryHash && len(pos) == 0 && *channelFlag == "" && *outPath == "" {
		return emitHashLookup(stdout, stderr, *hashFlag, queryHash, nil, nil, tr, *jsonOut)
	}

	if len(pos) != 1 {
		fl.Usage()
		return 2
	}

	r, err := rec.Open(pos[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *outPath != "" {
		if err := os.WriteFile(*outPath, r.Data, 0o644); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}

	f, framed := format.Frame(r.Data)

	// -hash with a .rec file (and no -channel): catalog lookup + file occurrences.
	if hasQueryHash && *channelFlag == "" {
		return emitHashLookup(stdout, stderr, *hashFlag, queryHash, r, f, tr, *jsonOut)
	}

	// -channel inspection mode.
	if *channelFlag != "" {
		if !framed {
			fmt.Fprintln(stderr, "recdump: stream does not follow the prelude + channels model")
			return 2
		}
		return inspectChannel(stdout, stderr, r, f, chHash, tr, hasQueryHash, uint32(queryHash), *jsonOut)
	}

	// Default layout summary mode.
	return emitSummary(stdout, stderr, pos[0], r, f, framed, tr, *jsonOut)
}

func emitHashLookup(stdout, stderr io.Writer, rawQuery string, val uint64, r *rec.Replay, f *format.File, tr tickRange, asJSON bool) int {
	matches := lookupHash(val)
	type fileHit struct {
		Source string `json:"source"`
		Tick   int    `json:"tick"`
		Detail string `json:"detail"`
	}
	var hits []fileHit
	if r != nil && f != nil && val <= 0xFFFFFFFF {
		h32 := uint32(val)
		if sc := f.Section(h32); sc != nil {
			hits = append(hits, fileHit{
				Source: "section",
				Tick:   -1,
				Detail: fmt.Sprintf("%s (%d entries, %d bytes)", format.SectionName(h32), len(sc.Entries), sc.End-sc.Off),
			})
		}
		ops := format.HUDOps(r.Data, f)
		for i := range ops {
			op := &ops[i]
			if !tr.match(op.Tick) {
				continue
			}
			if op.Hash == h32 || op.Hash2 == h32 {
				hits = append(hits, fileHit{
					Source: "HUDChannel",
					Tick:   op.Tick,
					Detail: fmt.Sprintf("chan=%d obj=0x%X code=0x%02X hash=0x%08X val=%s", op.Chan, op.Obj, op.Code, op.Hash, formatOpVal(op)),
				})
			}
		}
	}

	if asJSON {
		out := struct {
			Query   string         `json:"query"`
			Value   uint64         `json:"value"`
			Hex     string         `json:"hex"`
			Matches []catalogMatch `json:"matches"`
			Hits    []fileHit      `json:"hits,omitempty"`
		}{
			Query:   rawQuery,
			Value:   val,
			Hex:     fmt.Sprintf("0x%X", val),
			Matches: matches,
			Hits:    hits,
		}
		return writeJSON(stdout, stderr, out)
	}

	fmt.Fprintf(stdout, "hash      0x%X (%d)\n", val, val)
	if len(matches) == 0 {
		fmt.Fprintln(stdout, "catalog   (no match)")
	} else {
		for _, m := range matches {
			if m.Detail != "" {
				fmt.Fprintf(stdout, "catalog   %-20s %s  (%s)\n", m.Catalog, m.Name, m.Detail)
			} else {
				fmt.Fprintf(stdout, "catalog   %-20s %s\n", m.Catalog, m.Name)
			}
		}
	}
	if r != nil {
		fmt.Fprintf(stdout, "hits      %d occurrence(s) in file\n", len(hits))
		for _, h := range hits {
			fmt.Fprintf(stdout, "  tick %-6d %-12s %s\n", h.Tick, h.Source, h.Detail)
		}
	}
	return 0
}

func formatOpVal(op *format.Op) string {
	if op.IsRef() || op.Code == format.OpArrayRef {
		return fmt.Sprintf("ref=0x%X class=0x%08X", op.Ref2, op.Hash2)
	}
	if u, ok := op.U32(); ok {
		return fmt.Sprintf("u32=%d (0x%08X)", u, u)
	}
	if u, ok := op.U64(); ok {
		return fmt.Sprintf("u64=%d (0x%X)", u, u)
	}
	if len(op.Val) == 1 {
		return fmt.Sprintf("u8=%d", op.Val[0])
	}
	printable := len(op.Val) > 0
	for _, c := range op.Val {
		if c < 0x20 || c > 0x7E {
			printable = false
			break
		}
	}
	if printable {
		return fmt.Sprintf("%q", string(op.Val))
	}
	return hex.EncodeToString(op.Val)
}

type summaryContainer struct {
	Version    uint32  `json:"version"`
	FirstFrame uint32  `json:"first_frame"`
	LastFrame  uint32  `json:"last_frame"`
	Ticks      int     `json:"ticks"`
	DurationS  float64 `json:"duration_seconds"`
}

type summarySection struct {
	Hash    string  `json:"hash"`
	Channel string  `json:"channel"`
	Entries int     `json:"entries"`
	Bytes   int     `json:"bytes"`
	Share   float64 `json:"share_pct"`
}

func emitSummary(stdout, stderr io.Writer, path string, r *rec.Replay, f *format.File, framed bool, tr tickRange, asJSON bool) int {
	worldID, _ := strconv.ParseUint(r.Header.Get("worldid"), 10, 64)
	modeID, _ := strconv.ParseUint(r.Header.Get("gamemodeid"), 10, 64)
	var sc *summaryContainer
	if r.Container != nil {
		sc = &summaryContainer{
			Version:    r.Container.Version,
			FirstFrame: r.Container.FirstFrame,
			LastFrame:  r.Container.LastFrame,
			Ticks:      len(r.Container.FrameTimes),
			DurationS:  r.Container.DurationSeconds(),
		}
	}
	var secs []summarySection
	preludeBlocks := 0
	if framed && f != nil {
		preludeBlocks = len(f.Blocks)
		for _, s := range f.Sections {
			name := format.SectionName(s.Hash)
			if name == "" {
				name = "?"
			}
			entCnt := len(s.Entries)
			size := s.End - s.Off
			if tr.set {
				entCnt, size = 0, 0
				for _, en := range s.Entries {
					if tr.match(en.Tick) {
						entCnt++
						size += en.Len
					}
				}
			}
			share := 0.0
			if len(r.Data) > 0 {
				share = 100 * float64(size) / float64(len(r.Data))
			}
			secs = append(secs, summarySection{
				Hash:    fmt.Sprintf("0x%08X", s.Hash),
				Channel: name,
				Entries: entCnt,
				Bytes:   size,
				Share:   share,
			})
		}
	}

	if asJSON {
		out := struct {
			File          string            `json:"file"`
			Version       string            `json:"version"`
			Code          string            `json:"code"`
			WorldID       string            `json:"world_id"`
			Map           string            `json:"map,omitempty"`
			GameModeID    string            `json:"gamemode_id"`
			Mode          string            `json:"mode,omitempty"`
			Round         string            `json:"round"`
			Chunked       bool              `json:"chunked"`
			Bytes         int               `json:"bytes"`
			Framed        bool              `json:"framed"`
			Container     *summaryContainer `json:"container,omitempty"`
			ContainerErr  string            `json:"container_err,omitempty"`
			PreludeBlocks int               `json:"prelude_blocks"`
			Sections      []summarySection  `json:"sections"`
		}{
			File:          path,
			Version:       r.Header.GameVersion(),
			Code:          r.Header.Get("code"),
			WorldID:       r.Header.Get("worldid"),
			Map:           format.Worlds[worldID],
			GameModeID:    r.Header.Get("gamemodeid"),
			Mode:          format.GameModes[modeID],
			Round:         r.Header.Get("roundnumber"),
			Chunked:       r.Chunked,
			Bytes:         len(r.Data),
			Framed:        framed,
			Container:     sc,
			ContainerErr:  errString(r.ContainerErr),
			PreludeBlocks: preludeBlocks,
			Sections:      secs,
		}
		if code := writeJSON(stdout, stderr, out); code != 0 {
			return code
		}
		if !framed {
			return 2
		}
		return 0
	}

	fmt.Fprintf(stdout, "version   %s (code %s)\n", r.Header.GameVersion(), r.Header.Get("code"))
	fmt.Fprintf(stdout, "worldid   %s   gamemodeid %s   round %s\n", r.Header.Get("worldid"), r.Header.Get("gamemodeid"), r.Header.Get("roundnumber"))
	fmt.Fprintf(stdout, "layout    chunked=%v   %d bytes decompressed\n", r.Chunked, len(r.Data))
	if r.Container != nil {
		fmt.Fprintf(stdout, "container Dissect v%d   frames %d..%d (%d ticks, %.3fs)\n",
			r.Container.Version, r.Container.FirstFrame, r.Container.LastFrame,
			len(r.Container.FrameTimes), r.Container.DurationSeconds())
	}
	if r.ContainerErr != nil {
		fmt.Fprintf(stdout, "container did not parse (%v); legacy layout used, no frame time table\n", r.ContainerErr)
	}
	if !framed {
		fmt.Fprintln(stdout, "frame     the prelude + channels model does not read this file exactly")
		return 2
	}
	fmt.Fprintf(stdout, "prelude   %d blocks\n\n", preludeBlocks)
	fmt.Fprintf(stdout, "%-12s %-22s %10s %12s %7s\n", "hash", "channel", "entries", "bytes", "share")
	for _, s := range secs {
		fmt.Fprintf(stdout, "%-12s %-22s %10d %12d %6.1f%%\n", s.Hash, s.Channel, s.Entries, s.Bytes, s.Share)
	}
	return 0
}

type inspectedEntry struct {
	Tick    int      `json:"tick"`
	Seconds *float64 `json:"seconds,omitempty"`
	Len     int      `json:"len"`
	Summary string   `json:"summary,omitempty"`
	Decoded any      `json:"decoded,omitempty"`
	Hex     string   `json:"hex,omitempty"`
}

func inspectChannel(stdout, stderr io.Writer, r *rec.Replay, f *format.File, chHash uint32, tr tickRange, filterHash bool, hash32 uint32, asJSON bool) int {
	sc := f.Section(chHash)
	if sc == nil {
		fmt.Fprintf(stderr, "recdump: channel 0x%08X (%s) not present in file\n", chHash, format.SectionName(chHash))
		return 1
	}
	chName := format.SectionName(chHash)
	if chName == "" {
		chName = fmt.Sprintf("0x%08X", chHash)
	}
	secOf := func(tick int) *float64 {
		if r.Container == nil || tick < 0 {
			return nil
		}
		if s, ok := r.Container.FrameSeconds(uint32(tick)); ok {
			rel := s - r.Container.FrameTimes[0].Seconds
			return &rel
		}
		return nil
	}

	var entries []inspectedEntry
	codeVer, _ := strconv.Atoi(r.Header.Get("code"))
	hudNames := hudNameMap()

	switch chHash {
	case format.HUDChannel:
		ops := format.HUDOps(r.Data, f)
		byTick := map[int][]format.Op{}
		var ticks []int
		for _, op := range ops {
			if !tr.match(op.Tick) {
				continue
			}
			if filterHash && op.Hash != hash32 && op.Hash2 != hash32 {
				continue
			}
			if _, ok := byTick[op.Tick]; !ok {
				ticks = append(ticks, op.Tick)
			}
			byTick[op.Tick] = append(byTick[op.Tick], op)
		}
		sort.Ints(ticks)
		type hudOpOut struct {
			Chan  int    `json:"chan"`
			Obj   string `json:"obj"`
			Code  string `json:"code"`
			Hash  string `json:"hash"`
			Name  string `json:"name,omitempty"`
			Value string `json:"value"`
		}
		for _, tk := range ticks {
			tOps := byTick[tk]
			var dec []hudOpOut
			for i := range tOps {
				op := &tOps[i]
				dec = append(dec, hudOpOut{
					Chan:  op.Chan,
					Obj:   fmt.Sprintf("0x%X", op.Obj),
					Code:  fmt.Sprintf("0x%02X", op.Code),
					Hash:  fmt.Sprintf("0x%08X", op.Hash),
					Name:  hudNames[op.Hash],
					Value: formatOpVal(op),
				})
			}
			entries = append(entries, inspectedEntry{
				Tick:    tk,
				Seconds: secOf(tk),
				Len:     len(tOps),
				Summary: fmt.Sprintf("%d op(s)", len(tOps)),
				Decoded: dec,
			})
		}

	case format.ControllerChannel:
		layout := format.DetectControllerLayout(r.Data, f)
		elems := format.ControllerElems(r.Data, f)
		byTick := map[int][]format.ControllerElem{}
		var ticks []int
		for _, el := range elems {
			if !tr.match(el.Tick) {
				continue
			}
			if _, ok := byTick[el.Tick]; !ok {
				ticks = append(ticks, el.Tick)
			}
			byTick[el.Tick] = append(byTick[el.Tick], el)
		}
		sort.Ints(ticks)
		for _, tk := range ticks {
			els := byTick[tk]
			entries = append(entries, inspectedEntry{
				Tick:    tk,
				Seconds: secOf(tk),
				Len:     len(els),
				Summary: fmt.Sprintf("layout=%s %d elem(s)", layout, len(els)),
				Decoded: els,
			})
		}

	default:
		for _, en := range sc.Entries {
			if !tr.match(en.Tick) || en.Len == 0 {
				continue
			}
			p := r.Data[en.Off : en.Off+en.Len]
			ie := inspectedEntry{Tick: en.Tick, Seconds: secOf(en.Tick), Len: en.Len}
			switch chHash {
			case format.WorldChannel:
				if wf, err := format.DecodeWorldChannel(p); err == nil {
					ie.Decoded = wf
					ie.Summary = fmt.Sprintf("phase=%q mask=0x%04X dur_ms=%d round=%d", wf.PhaseName(), wf.PhaseMask, wf.DurationMs, wf.RoundIndex)
				}
			case format.TimelineChannel:
				if evs, err := format.DecodeTimelineY11S3(p); err == nil {
					ie.Decoded = evs
					ie.Summary = fmt.Sprintf("Y11S3+ %d event(s)", len(evs))
				} else if fr, err := format.DecodeTimelineY11S2(p); err == nil {
					ie.Decoded = fr
					ie.Summary = fmt.Sprintf("Y11S2 kills=%d downs=%d revives=%d phases=%d", len(fr.Kills), len(fr.Downs), len(fr.Revives), len(fr.Phases))
				} else if ks, err := format.DecodeTimelineY11S1(p); err == nil {
					ie.Decoded = ks
					ie.Summary = fmt.Sprintf("Y11S1 %d kill(s)", len(ks))
				}
			case format.SoundChannel:
				if sf, err := format.DecodeSoundChannelVersioned(p, codeVer); err == nil {
					ie.Decoded = sf
					ie.Summary = fmt.Sprintf("events=%d positions=%d stops=%d", len(sf.Events), len(sf.Positions), len(sf.Stops))
				}
			case format.FXChannel:
				if sp, err := format.DecodeFXSpawns(p); err == nil {
					ie.Decoded = sp
					ie.Summary = fmt.Sprintf("%d spawn(s)", len(sp))
				}
			case format.DecalChannel:
				if df, err := format.DecodeDecalChannel(p); err == nil {
					ie.Decoded = df
					ie.Summary = fmt.Sprintf("decals=%d freeze_zones=%d", len(df.Decals), len(df.FreezeZones))
				}
			case format.MarkerChannel:
				if mf, err := format.DecodeMarkerChannel(p); err == nil {
					ie.Decoded = mf
					ie.Summary = fmt.Sprintf("stride=%d pings=%d secondary=%d", mf.Stride, len(mf.Pings), mf.SecondaryCount)
				}
			case format.EntityChannel:
				var recs []struct {
					Ref  string `json:"ref"`
					Kind string `json:"kind"`
					Size int    `json:"size"`
				}
				if len(p) >= 2 {
					cnt := int(p[0]) | int(p[1])<<8
					q := 2
					for i := 0; i < cnt && q+16 <= len(p); i++ {
						ref := uint64(p[q]) | uint64(p[q+1])<<8 | uint64(p[q+2])<<16 | uint64(p[q+3])<<24 |
							uint64(p[q+4])<<32 | uint64(p[q+5])<<40 | uint64(p[q+6])<<48 | uint64(p[q+7])<<56
						sz := int(uint32(p[q+8]) | uint32(p[q+9])<<8 | uint32(p[q+10])<<16 | uint32(p[q+11])<<24)
						if sz < 4 || q+12+sz > len(p) {
							break
						}
						kind := p[q+12]
						recs = append(recs, struct {
							Ref  string `json:"ref"`
							Kind string `json:"kind"`
							Size int    `json:"size"`
						}{Ref: fmt.Sprintf("0x%X", ref), Kind: fmt.Sprintf("0x%02X", kind), Size: sz})
						q += 12 + sz
					}
				}
				ie.Decoded = recs
				ie.Summary = fmt.Sprintf("%d record(s)", len(recs))
			}
			if ie.Decoded == nil {
				preview := p
				if len(preview) > 32 {
					preview = preview[:32]
				}
				ie.Hex = hex.EncodeToString(preview)
				ie.Summary = fmt.Sprintf("raw %d B (%s)", len(p), ie.Hex)
			}
			entries = append(entries, ie)
		}
	}

	if asJSON {
		out := struct {
			Channel string           `json:"channel"`
			Hash    string           `json:"hash"`
			Count   int              `json:"count"`
			Entries []inspectedEntry `json:"entries"`
		}{
			Channel: chName,
			Hash:    fmt.Sprintf("0x%08X", chHash),
			Count:   len(entries),
			Entries: entries,
		}
		return writeJSON(stdout, stderr, out)
	}

	fmt.Fprintf(stdout, "channel   %s (0x%08X)   %d matching entries\n", chName, chHash, len(entries))
	for _, e := range entries {
		tStr := ""
		if e.Seconds != nil {
			tStr = fmt.Sprintf(" (%.3fs)", *e.Seconds)
		}
		fmt.Fprintf(stdout, "  tick %-6d%s  len=%-6d  %s\n", e.Tick, tStr, e.Len, e.Summary)
	}
	return 0
}

func writeJSON(stdout, stderr io.Writer, v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "recdump: marshal json: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(b))
	return 0
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
