// coverage: measure how much of a decompressed .rec replay is understood.
//
// Every byte gets a level: unknown < framed (structure known) < probable
// (meaning guessed) < decoded (meaning confirmed). The file is read with the
// pass-1 model: a prelude (one block per section) followed by sections
// [hash][a][b][u8 0][cnt][u32 0] + entries [tick][len][0][payload]; each
// section payload is read by its grammar (see grammar_*.go). The report gives
// the levels per region (prelude + one region per section hash), the record
// types, the property hashes still unnamed, the exact-parse rate of each
// grammar and the largest not-understood runs — the work queue for reverse
// engineering.
//
// Usage:
//
//	coverage [-jobs N] [-json out.json] [-diff base.json [-fail-on-regress]] [-top 20] [-dump out.bin] [-shuffle] <file.rec | dir | report.json> ...
//
// -shuffle is a control: it shuffles every entry payload (keeping the frame)
// before reading; the grammars should then accept almost nothing.
//
// Directories are walked recursively for *.rec files; results are aggregated.
// -dump writes the decompressed binary of the first file (for xxd / scripts).
// The knowledge base lives in rules.go — update it whenever a field is decoded.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

type levelCounts [4]int64

func (c levelCounts) total() int64 { return c[0] + c[1] + c[2] + c[3] }

func (c levelCounts) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]int64{
		"unknown": c[0], "framed": c[1], "probable": c[2], "decoded": c[3], "total": c.total(),
	})
}

func (c *levelCounts) UnmarshalJSON(b []byte) error {
	var m struct {
		Unknown  int64 `json:"unknown"`
		Framed   int64 `json:"framed"`
		Probable int64 `json:"probable"`
		Decoded  int64 `json:"decoded"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	c[0], c[1], c[2], c[3] = m.Unknown, m.Framed, m.Probable, m.Decoded
	return nil
}

type recordStat struct {
	Key    string      `json:"key"` // e.g. "update M=0xB8", "spawn size 494"
	Count  int         `json:"count"`
	Parsed int         `json:"parsed"` // bodies read to the last byte
	Levels levelCounts `json:"levels"`
}

type hashStat struct {
	Hash    string   `json:"hash"`
	Length  int      `json:"length"`
	Count   int      `json:"count"`
	Files   int      `json:"files"`
	Regions []string `json:"regions"`
	Samples []string `json:"samples"`
}

type gap struct {
	File    string `json:"file"`
	Offset  int    `json:"offset"`
	Length  int    `json:"length"`
	Region  string `json:"region"`
	Preview string `json:"preview"`
}

type fileReport struct {
	Path    string                 `json:"path"`
	Version string                 `json:"version"`
	Size    int                    `json:"size"`
	Framed  bool                   `json:"framed"` // file model (prelude + sections) applies
	Regions []Region               `json:"regions"`
	Levels  levelCounts            `json:"levels"`
	ByRegn  map[string]levelCounts `json:"byRegion"`
	// Bytes of section entries / prelude blocks not read exactly by their grammar.
	Unparsed int `json:"unparsedBytes"`
}

type report struct {
	Files        []fileReport            `json:"files"`
	Levels       levelCounts             `json:"levels"`
	ByRegion     map[string]levelCounts  `json:"byRegion"`
	Grammars     map[string]*grammarStat `json:"grammars"`
	RecordTypes  []recordStat            `json:"recordTypes"`
	UnknownHashe []hashStat              `json:"unknownHashes"`
	LargestGaps  []gap                   `json:"largestGaps"`
	FramedRuns   []gap                   `json:"largestFramedRuns"` // structure known, meaning not
}

type fileOutcome struct {
	path      string
	err       error
	fr        fileReport
	stats     map[string]*grammarStat
	recStats  map[string]*recordStat
	hashStats map[string]*hashStat
	gaps      []gap
	runs      []gap
	raw       []byte // populated only for fi == 0 when -dump is set
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("coverage", flag.ContinueOnError)
	fl.SetOutput(stderr)
	jsonOut := fl.String("json", "", "write the full report as JSON to this file")
	top := fl.Int("top", 20, "rows per ranking")
	dump := fl.String("dump", "", "write the decompressed binary of the first file here")
	minGap := fl.Int("mingap", 64, "minimum unknown run length reported as a gap")
	shuffle := fl.Bool("shuffle", false, "control: shuffle entry payloads before reading them")
	jobs := fl.Int("jobs", runtime.NumCPU(), "parallel worker count")
	diffBase := fl.String("diff", "", "compare current run (or a JSON report) against this baseline JSON report")
	failOnRegress := fl.Bool("fail-on-regress", false, "exit non-zero when -diff detects decoded coverage drop or unknown bytes increase")
	fl.Usage = func() {
		fmt.Fprintln(stderr, "usage: coverage [-jobs N] [-json out.json] [-diff base.json [-fail-on-regress]] [-top N] [-dump out.bin] [-shuffle] <file.rec|dir|report.json> ...")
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

	var rep *report
	jsonInputMode := false
	if *diffBase != "" && len(inputs) == 1 && strings.EqualFold(filepath.Ext(inputs[0]), ".json") {
		if st, err := os.Stat(inputs[0]); err == nil && !st.IsDir() {
			loaded, err := loadReport(inputs[0])
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			rep = loaded
			jsonInputMode = true
		}
	}

	if rep == nil {
		files := collect(inputs, stderr)
		if len(files) == 0 {
			fmt.Fprintln(stderr, "no .rec files found")
			return 1
		}
		rep = scanFiles(files, *jobs, *minGap, *shuffle, *dump, stderr)
		printReport(stdout, rep, *top)
	}

	if *jsonOut != "" {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "marshal json report: %v\n", err)
			return 1
		}
		if err := os.WriteFile(*jsonOut, b, 0o644); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stderr, "JSON report written to %s\n", *jsonOut)
	}

	if *diffBase != "" {
		base, err := loadReport(*diffBase)
		if err != nil {
			fmt.Fprintf(stderr, "coverage -diff: %v\n", err)
			return 1
		}
		diff := computeDiff(base, rep)
		printDiff(stdout, *diffBase, diff)
		if *failOnRegress && len(diff.Regressions) > 0 {
			return 1
		}
	} else if jsonInputMode {
		return 0
	}
	return 0
}

func scanOneFile(path string, minGap int, shuffle, keepRaw bool) fileOutcome {
	res := fileOutcome{path: path}
	repFile, err := rec.Open(path)
	if err != nil {
		res.err = err
		return res
	}
	raw, version := repFile.Data, repFile.Header.GameVersion()
	if keepRaw {
		res.raw = append([]byte(nil), raw...)
	}
	s := newScanner(raw)
	if repFile.Container != nil {
		s.preludeKinds = repFile.Container.PreludeKinds
		s.hasTimeTable = len(repFile.Container.FrameTimes) > 0
	}
	s.shuffle = shuffle
	s.run()

	fr := fileReport{Path: path, Version: version, Size: len(raw), Framed: s.framed, Regions: s.regions, ByRegn: map[string]levelCounts{}}
	for _, rg := range s.regions {
		var c levelCounts
		for i := rg.Start; i < rg.End; i++ {
			c[s.lv[i]]++
		}
		agg0 := fr.ByRegn[rg.Name]
		for l := range c {
			agg0[l] += c[l]
			fr.Levels[l] += c[l]
		}
		fr.ByRegn[rg.Name] = agg0
	}
	for _, st := range s.stats {
		fr.Unparsed += int(st.Bytes - st.BytesOK)
	}
	res.fr = fr
	res.stats = s.stats

	res.recStats = map[string]*recordStat{}
	for _, r := range s.records {
		st := res.recStats[r.key]
		if st == nil {
			st = &recordStat{Key: r.key}
			res.recStats[r.key] = st
		}
		st.Count++
		if r.parsed {
			st.Parsed++
		}
		for i := r.off; i < r.end; i++ {
			st.Levels[s.lv[i]]++
		}
	}

	res.hashStats = map[string]*hashStat{}
	for _, t := range s.tlvs {
		key := fmt.Sprintf("0x%08X/%d", t.hash, t.length)
		st := res.hashStats[key]
		if st == nil {
			st = &hashStat{Hash: fmt.Sprintf("0x%08X", t.hash), Length: t.length}
			res.hashStats[key] = st
		}
		st.Count++
		if !contains(st.Regions, t.region) {
			st.Regions = append(st.Regions, t.region)
		}
		v := fmt.Sprintf("% x", t.value)
		if len(st.Samples) < 5 && !contains(st.Samples, v) {
			st.Samples = append(st.Samples, v)
		}
	}

	res.gaps = collectRuns(s, path, levelUnknown, minGap)
	res.runs = collectRuns(s, path, levelFramed, minGap)
	return res
}

func scanFiles(files []string, jobs, minGap int, shuffle bool, dump string, stderr io.Writer) *report {
	outcomes := make([]fileOutcome, len(files))
	if jobs <= 1 || len(files) <= 1 {
		for fi, path := range files {
			outcomes[fi] = scanOneFile(path, minGap, shuffle, fi == 0 && dump != "")
		}
	} else {
		workers := jobs
		if workers > len(files) {
			workers = len(files)
		}
		idxCh := make(chan int, len(files))
		for fi := range files {
			idxCh <- fi
		}
		close(idxCh)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for fi := range idxCh {
					outcomes[fi] = scanOneFile(files[fi], minGap, shuffle, fi == 0 && dump != "")
				}
			}()
		}
		wg.Wait()
	}

	rep := &report{ByRegion: map[string]levelCounts{}, Grammars: map[string]*grammarStat{}}
	recStats := map[string]*recordStat{}
	hashStats := map[string]*hashStat{}
	hashFiles := map[string]map[string]bool{}
	var gaps, runs []gap

	for fi, out := range outcomes {
		if out.err != nil {
			fmt.Fprintf(stderr, "skip %s: %v\n", out.path, out.err)
			continue
		}
		if fi == 0 && dump != "" && len(out.raw) > 0 {
			if err := os.WriteFile(dump, out.raw, 0o644); err != nil {
				fmt.Fprintln(stderr, err)
			}
		}
		if !out.fr.Framed {
			fmt.Fprintf(stderr, "warning: %s does not follow the prelude + sections model\n", filepath.Base(out.path))
		}
		for name, c := range out.fr.ByRegn {
			agg := rep.ByRegion[name]
			for l := range c {
				agg[l] += c[l]
			}
			rep.ByRegion[name] = agg
		}
		for l := range out.fr.Levels {
			rep.Levels[l] += out.fr.Levels[l]
		}
		for name, st := range out.stats {
			agg := rep.Grammars[name]
			if agg == nil {
				agg = &grammarStat{}
				rep.Grammars[name] = agg
			}
			agg.Entries += st.Entries
			agg.EntriesOK += st.EntriesOK
			agg.Bytes += st.Bytes
			agg.BytesOK += st.BytesOK
		}
		rep.Files = append(rep.Files, out.fr)

		for k, st := range out.recStats {
			agg := recStats[k]
			if agg == nil {
				agg = &recordStat{Key: st.Key}
				recStats[k] = agg
			}
			agg.Count += st.Count
			agg.Parsed += st.Parsed
			for l := range st.Levels {
				agg.Levels[l] += st.Levels[l]
			}
		}

		for k, st := range out.hashStats {
			agg := hashStats[k]
			if agg == nil {
				agg = &hashStat{Hash: st.Hash, Length: st.Length}
				hashStats[k] = agg
				hashFiles[k] = map[string]bool{}
			}
			agg.Count += st.Count
			hashFiles[k][out.path] = true
			for _, rg := range st.Regions {
				if !contains(agg.Regions, rg) {
					agg.Regions = append(agg.Regions, rg)
				}
			}
			for _, smp := range st.Samples {
				if len(agg.Samples) < 5 && !contains(agg.Samples, smp) {
					agg.Samples = append(agg.Samples, smp)
				}
			}
		}

		gaps = append(gaps, out.gaps...)
		runs = append(runs, out.runs...)
		gaps, runs = trimGaps(gaps), trimGaps(runs)
		fmt.Fprintf(stderr, "[%d/%d] %s  %s\n", fi+1, len(files), filepath.Base(out.path), pct(out.fr.Levels))
	}

	for _, st := range recStats {
		rep.RecordTypes = append(rep.RecordTypes, *st)
	}
	sort.Slice(rep.RecordTypes, func(i, j int) bool {
		ui := rep.RecordTypes[i].Levels[0] + rep.RecordTypes[i].Levels[1]
		uj := rep.RecordTypes[j].Levels[0] + rep.RecordTypes[j].Levels[1]
		if ui != uj {
			return ui > uj
		}
		return rep.RecordTypes[i].Key < rep.RecordTypes[j].Key
	})
	for k, st := range hashStats {
		st.Files = len(hashFiles[k])
		rep.UnknownHashe = append(rep.UnknownHashe, *st)
	}
	sort.Slice(rep.UnknownHashe, func(i, j int) bool {
		if rep.UnknownHashe[i].Count != rep.UnknownHashe[j].Count {
			return rep.UnknownHashe[i].Count > rep.UnknownHashe[j].Count
		}
		if rep.UnknownHashe[i].Hash != rep.UnknownHashe[j].Hash {
			return rep.UnknownHashe[i].Hash < rep.UnknownHashe[j].Hash
		}
		return rep.UnknownHashe[i].Length < rep.UnknownHashe[j].Length
	})
	rep.LargestGaps, rep.FramedRuns = trimGaps(gaps), trimGaps(runs)
	return rep
}

// collectRuns returns the runs of bytes at exactly level l, of at least min bytes.
func collectRuns(s *scanner, path string, l level, min int) []gap {
	var out []gap
	for i := 0; i < len(s.lv); {
		if s.lv[i] != l {
			i++
			continue
		}
		j := i
		for j < len(s.lv) && s.lv[j] == l {
			j++
		}
		if j-i >= min {
			out = append(out, gap{File: filepath.Base(path), Offset: i, Length: j - i, Region: regionLabel(s.regionAt(i)), Preview: hexPreview(s.b[i:], 32)})
		}
		i = j
	}
	return out
}

func trimGaps(g []gap) []gap {
	sort.Slice(g, func(i, j int) bool {
		if g[i].Length != g[j].Length {
			return g[i].Length > g[j].Length
		}
		if g[i].File != g[j].File {
			return g[i].File < g[j].File
		}
		return g[i].Offset < g[j].Offset
	})
	if len(g) > 200 {
		g = g[:200]
	}
	return g
}

// regionLabel adds the section alias to a region name ("0xE3C4A520 entity records").
func regionLabel(name string) string {
	var h uint32
	if _, err := fmt.Sscanf(name, "0x%08X", &h); err == nil {
		if a, ok := sectionAlias[h]; ok {
			return name + " " + a
		}
	}
	return name
}

func collect(args []string, stderr io.Writer) []string {
	var out []string
	for _, a := range args {
		st, err := os.Stat(a)
		if err != nil {
			fmt.Fprintln(stderr, err)
			continue
		}
		if !st.IsDir() {
			out = append(out, a)
			continue
		}
		filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".rec") {
				out = append(out, p)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func safePct(num, den int64) float64 {
	if den <= 0 {
		return 0
	}
	return 100 * float64(num) / float64(den)
}

func pct(c levelCounts) string {
	t := c.total()
	if t == 0 {
		return "empty"
	}
	return fmt.Sprintf("decoded %5.1f%%  probable %5.1f%%  framed %5.1f%%  unknown %5.1f%%",
		safePct(c[3], t), safePct(c[2], t), safePct(c[1], t), safePct(c[0], t))
}

func mb(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }

func printReport(w io.Writer, rep *report, top int) {
	total := rep.Levels.total()
	fmt.Fprintf(w, "\n=== COVERAGE — %d file(s), %s decompressed ===\n", len(rep.Files), mb(total))
	fmt.Fprintf(w, "TOTAL                            %s\n", pct(rep.Levels))
	var names []string
	for name := range rep.ByRegion {
		if name != "prelude" {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		ti, tj := rep.ByRegion[names[i]].total(), rep.ByRegion[names[j]].total()
		if ti != tj {
			return ti > tj
		}
		return names[i] < names[j]
	})
	if _, ok := rep.ByRegion["prelude"]; ok {
		names = append([]string{"prelude"}, names...)
	}
	for _, name := range names {
		c := rep.ByRegion[name]
		fmt.Fprintf(w, "%-32s %s  (%s, %.1f%% of file)\n", regionLabel(name), pct(c), mb(c.total()), safePct(c.total(), total))
	}
	framed, unparsed := 0, 0
	for _, f := range rep.Files {
		if f.Framed {
			framed++
		}
		unparsed += f.Unparsed
	}
	fmt.Fprintf(w, "files following the prelude + sections model: %d/%d ; bytes not read exactly by a grammar: %s\n", framed, len(rep.Files), mb(int64(unparsed)))

	fmt.Fprintf(w, "\n--- Grammars: entries read exactly to the last byte ---\n")
	fmt.Fprintf(w, "%-32s %10s %10s %12s %8s\n", "section", "entries", "exact", "bytes", "exact")
	var gn []string
	for name := range rep.Grammars {
		gn = append(gn, name)
	}
	sort.Slice(gn, func(i, j int) bool {
		if rep.Grammars[gn[i]].Bytes != rep.Grammars[gn[j]].Bytes {
			return rep.Grammars[gn[i]].Bytes > rep.Grammars[gn[j]].Bytes
		}
		return gn[i] < gn[j]
	})
	for _, name := range gn {
		g := rep.Grammars[name]
		fmt.Fprintf(w, "%-32s %10d %9.3f%% %12s %7.3f%%\n", regionLabel(name), g.Entries, safePct(int64(g.EntriesOK), int64(g.Entries)),
			mb(g.Bytes), safePct(g.BytesOK, g.Bytes))
	}

	fmt.Fprintf(w, "\n--- Record types by not-understood bytes (top %d) ---\n", top)
	fmt.Fprintf(w, "%-24s %8s %8s %10s %9s %9s %8s\n", "record", "count", "parsed", "bytes", "decoded", "probable", "framed")
	for i, r := range rep.RecordTypes {
		if i >= top {
			break
		}
		rt := r.Levels.total()
		fmt.Fprintf(w, "%-24s %8d %7.1f%% %10s %8.1f%% %8.1f%% %7.1f%%\n", r.Key, r.Count, safePct(int64(r.Parsed), int64(r.Count)), mb(rt),
			safePct(r.Levels[3], rt), safePct(r.Levels[2], rt), safePct(r.Levels[0]+r.Levels[1], rt))
	}

	fmt.Fprintf(w, "\n--- Unknown property hashes (top %d) ---\n", top)
	fmt.Fprintf(w, "%-12s %4s %8s %6s  %-22s %s\n", "hash", "len", "count", "files", "regions", "sample values")
	for i, h := range rep.UnknownHashe {
		if i >= top {
			break
		}
		l := fmt.Sprint(h.Length)
		if h.Length < 0 {
			l = "ref"
		}
		fmt.Fprintf(w, "%-12s %4s %8d %6d  %-22s %s\n", h.Hash, l, h.Count, h.Files, strings.Join(h.Regions, ","), strings.Join(h.Samples, " | "))
	}

	printRuns := func(title string, g []gap) {
		fmt.Fprintf(w, "\n--- %s (top %d) ---\n", title, top)
		if len(g) == 0 {
			fmt.Fprintln(w, "(none)")
		}
		for i, x := range g {
			if i >= top {
				break
			}
			fmt.Fprintf(w, "%-44s off %10d len %9d  %-30s %s\n", x.File, x.Offset, x.Length, x.Region, x.Preview)
		}
	}
	printRuns("Largest unknown gaps", rep.LargestGaps)
	printRuns("Largest framed-only runs (structure known, meaning not)", rep.FramedRuns)
}
