// recexport: turn a folder of .rec replays into readable files (JSON and CSV),
// without any player name, account id or date, unless -with-identity is given.
//
// Usage:
//
//	recexport [-jobs N] [-hz 10] [-with-identity] -o <output folder> <replay folder or .rec file>…
//
// Output: <output folder>/match-01/round-01/{round.json,players.csv,positions.csv,events.csv}
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/SorrowXXX/r6-rec-reverse/rec"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("recexport", flag.ContinueOnError)
	fl.SetOutput(stderr)
	out := fl.String("o", "", "output folder (must be empty or not exist yet)")
	hz := fl.Float64("hz", 10, "maximum position rows per second and per player (0 = keep every update)")
	jobs := fl.Int("jobs", runtime.NumCPU(), "parallel worker count")
	withIdentity := fl.Bool("with-identity", false, "also write "+identityFile+": names, account ids, team names, date, match id (personal data, do not share)")
	fl.Usage = func() {
		fmt.Fprintln(stderr, "usage: recexport [-jobs N] [-hz 10] [-with-identity] -o <output folder> <replay folder or .rec file>…")
		fl.PrintDefaults()
	}
	// The flag package stops at the first path; go on so that options can also
	// come after the paths.
	var in []string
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
		in = append(in, fl.Arg(0))
		args = fl.Args()[1:]
	}
	if len(in) == 0 || *out == "" || !(*hz >= 0 && *hz <= 1e6) || *jobs < 1 {
		fl.Usage()
		return 2
	}

	matches, err := findMatches(in)
	if err != nil {
		fmt.Fprintln(stderr, "recexport:", err)
		return 1
	}
	if len(matches) == 0 {
		fmt.Fprintln(stderr, "recexport: no .rec file found")
		return 1
	}
	if err := prepareOutput(*out); err != nil {
		fmt.Fprintln(stderr, "recexport:", err)
		return 1
	}

	var tot totals
	skipped := 0
	waveLimit := *jobs * 2
	if waveLimit < 4 {
		waveLimit = 4
	}

	type workItem struct {
		matchIdx int
		roundIdx int
		rf       roundFile
		opened   *openedRound
		openErr  error
		labels   *labeler
		roundNum int
		outDir   string
		skipDup  bool
		built    *round
		buildErr error
		writeErr error
	}

	runParallel := func(n int, fn func(idx int)) {
		if *jobs <= 1 || n <= 1 {
			for i := 0; i < n; i++ {
				fn(i)
			}
			return
		}
		workers := *jobs
		if workers > n {
			workers = n
		}
		ch := make(chan int, n)
		for i := 0; i < n; i++ {
			ch <- i
		}
		close(ch)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for idx := range ch {
					fn(idx)
				}
			}()
		}
		wg.Wait()
	}

	// Process matches in bounded waves so peak memory stays proportional to jobs
	// while parallelizing both multi-round matches and many single-round matches.
	for mStart := 0; mStart < len(matches); {
		var items []*workItem
		mEnd := mStart
		for mEnd < len(matches) {
			if mEnd > mStart && len(items)+len(matches[mEnd]) > waveLimit {
				break
			}
			for ri, rf := range matches[mEnd] {
				items = append(items, &workItem{matchIdx: mEnd, roundIdx: ri, rf: rf})
			}
			mEnd++
		}

		// Stage 1: open and frame every replay in the wave concurrently.
		runParallel(len(items), func(idx int) {
			it := items[idx]
			it.opened, it.openErr = openRound(it.rf.path)
		})

		// Stage 2: assign deterministic per-match labels and target directories
		// sequentially in exact match and round order.
		var toExport []*workItem
		curMatch := -1
		var lb *labeler
		var usedRounds map[int]bool
		var matchDir string
		for _, it := range items {
			if it.matchIdx != curMatch {
				curMatch = it.matchIdx
				lb = newLabeler() // labels start again at P1 in every match
				usedRounds = map[int]bool{}
				matchDir = filepath.Join(*out, fmt.Sprintf("match-%02d", it.matchIdx+1))
			}
			if it.openErr != nil {
				continue
			}
			it.labels = lb.snapshot(it.opened.keys)
			n := it.rf.round
			if it.opened.roundNum > 0 {
				n = it.opened.roundNum
			}
			it.roundNum = n
			if usedRounds[n] {
				it.skipDup = true
				continue
			}
			usedRounds[n] = true
			it.outDir = filepath.Join(matchDir, fmt.Sprintf("round-%02d", n))
			toExport = append(toExport, it)
		}

		// Ensure parent match directories exist once before concurrent round writes.
		seenDir := map[string]bool{}
		for _, it := range toExport {
			parent := filepath.Dir(it.outDir)
			if !seenDir[parent] {
				seenDir[parent] = true
				if err := os.MkdirAll(parent, 0o755); err != nil {
					fmt.Fprintf(stderr, "recexport: cannot create %s: %v\n", parent, err)
					return 1
				}
			}
		}

		// Stage 3: build and write rounds in parallel.
		runParallel(len(toExport), func(idx int) {
			it := toExport[idx]
			it.built, it.buildErr = buildOpenedRound(it.opened, it.labels, *hz, *withIdentity)
			it.opened = nil // release raw decompressed buffer promptly
			if it.buildErr != nil {
				return
			}
			it.writeErr = writeRound(it.outDir, it.built)
		})

		// Stage 4: report skips, warnings, totals and write match.json in exact deterministic order.
		digestsByMatch := map[int][]roundDigest{}
		for _, it := range items {
			name := filepath.Base(it.rf.path)
			if it.openErr != nil {
				skipped++
				fmt.Fprintf(stderr, "SKIPPED %s: %v\n", name, it.openErr)
				continue
			}
			if it.skipDup {
				skipped++
				fmt.Fprintf(stderr, "SKIPPED %s: %v\n", name, errRoundExists)
				continue
			}
			if it.buildErr != nil {
				skipped++
				fmt.Fprintf(stderr, "SKIPPED %s: %v\n", name, it.buildErr)
				continue
			}
			if errors.Is(it.writeErr, errRoundExists) {
				skipped++
				fmt.Fprintf(stderr, "SKIPPED %s: %v\n", name, it.writeErr)
				continue
			}
			if it.writeErr != nil {
				fmt.Fprintf(stderr, "recexport: cannot write the result of %s: %v\n", name, it.writeErr)
				return 1
			}
			for _, w := range it.built.info.Warnings {
				fmt.Fprintf(stderr, "warning %s: %s\n", name, w)
			}
			tot.add(it.built)
			digestsByMatch[it.matchIdx] = append(digestsByMatch[it.matchIdx], roundDigest{
				roundNum:      it.roundNum,
				dirName:       filepath.Base(it.outDir),
				info:          it.built.info,
				players:       it.built.players,
				events:        it.built.events,
				hudAssists:    it.built.hudAssists,
				hasHUDAssists: it.built.hasHUDAssists,
			})
			it.built = nil
		}
		for mi := mStart; mi < mEnd; mi++ {
			digests := digestsByMatch[mi]
			if len(digests) == 0 {
				continue
			}
			dir := filepath.Join(*out, fmt.Sprintf("match-%02d", mi+1))
			if err := writeMatchSummary(dir, buildMatchSummary(digests)); err != nil {
				fmt.Fprintf(stderr, "recexport: cannot write match.json in %s: %v\n", dir, err)
				return 1
			}
		}

		mStart = mEnd
	}

	fmt.Fprintf(stdout, "%d matches, %d rounds exported, %d files skipped\n", len(matches), tot.rounds, skipped)
	fmt.Fprintf(stdout, "%d positions read, %d position rows written\n", tot.positions, tot.rows)
	var types []string
	for t := range tot.events {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		fmt.Fprintf(stdout, "%-8s %d (%d confirmed)\n", t, tot.events[t], tot.confirmed[t])
	}
	if *withIdentity && tot.rounds > 0 {
		fmt.Fprintf(stderr, "WARNING: each round folder has a file %s with personal data. Delete these files before you share the result.\n", identityFile)
	}
	if tot.rounds == 0 {
		return 1
	}
	return 0
}

type totals struct {
	rounds, positions, rows int
	events, confirmed       map[string]int
}

func (t *totals) add(r *round) {
	if t.events == nil {
		t.events, t.confirmed = map[string]int{}, map[string]int{}
	}
	t.rounds++
	t.positions += r.rawPositions
	t.rows += len(r.positions)
	for _, e := range r.events {
		t.events[e.kind]++
		if e.confidence == confirmed {
			t.confirmed[e.kind]++
		}
	}
}

type roundFile struct {
	path  string
	round int
}

var (
	roundName = regexp.MustCompile(`(?i)^(Match-.+)-R(\d{1,3})\.rec$`)
	// Some sites rename the files to "<match uuid>-<round, from 0>.rec".
	uuidName = regexp.MustCompile(`(?i)^([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})-(\d{1,3})\.rec$`)
)

// findMatches lists the .rec files under the given paths, grouped by match: the
// same parent folder and the same "Match-…" name before "-Rnn" (or the same
// match uuid). A file with another name is grouped with the match id and the
// round number of its header; without them it is a match of its own.
func findMatches(in []string) ([][]roundFile, error) {
	groups := map[string][]roundFile{}
	seen := map[string]bool{}
	for _, root := range in {
		root, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		if root, err = filepath.Abs(root); err != nil {
			return nil, err
		}
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".rec") || seen[p] {
				return nil
			}
			seen[p] = true
			key, n := p, 1
			if m := roundName.FindStringSubmatch(filepath.Base(p)); m != nil {
				key = filepath.Join(filepath.Dir(p), strings.ToLower(m[1]))
				n, _ = strconv.Atoi(m[2])
			} else if m := uuidName.FindStringSubmatch(filepath.Base(p)); m != nil {
				key = filepath.Join(filepath.Dir(p), strings.ToLower(m[1]))
				n, _ = strconv.Atoi(m[2])
				n++
			} else if id, r := headerMatch(p); id != "" {
				key = filepath.Join(filepath.Dir(p), "id "+id)
				n = r
			}
			groups[key] = append(groups[key], roundFile{p, n})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][]roundFile, 0, len(keys))
	for _, k := range keys {
		g := groups[k]
		sort.Slice(g, func(i, j int) bool {
			if g[i].round != g[j].round {
				return g[i].round < g[j].round
			}
			return g[i].path < g[j].path
		})
		out = append(out, g)
	}
	return out, nil
}

// headerMatch returns the match id and the round (from 1) of the file header, ""
// if the file does not have them. The id is only used to group files: it is
// never written.
func headerMatch(path string) (id string, round int) {
	defer func() {
		if recover() != nil {
			id, round = "", 0 // readRound reports the damaged file
		}
	}()
	r, err := rec.Open(path)
	if err != nil {
		return "", 0
	}
	n, err := strconv.Atoi(r.Header.Get("roundnumber"))
	if err != nil || n < 0 {
		return "", 0
	}
	return r.Header.Get("id"), n + 1
}

// prepareOutput creates the output folder and refuses one that has any content.
func prepareOutput(dir string) error {
	ents, err := os.ReadDir(dir)
	if err == nil && len(ents) > 0 {
		return errors.New("the output folder is not empty, choose another one")
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}
