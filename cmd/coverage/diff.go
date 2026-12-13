package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
)

type levelDelta struct {
	Base       levelCounts `json:"base"`
	Curr       levelCounts `json:"curr"`
	DecodedB   int64       `json:"decodedBytes"`
	ProbableB  int64       `json:"probableBytes"`
	FramedB    int64       `json:"framedBytes"`
	UnknownB   int64       `json:"unknownBytes"`
	TotalB     int64       `json:"totalBytes"`
	DecodedPP  float64     `json:"decodedPP"`
	ProbablePP float64     `json:"probablePP"`
	FramedPP   float64     `json:"framedPP"`
	UnknownPP  float64     `json:"unknownPP"`
}

type regionDelta struct {
	Name   string     `json:"name"`
	Status string     `json:"status"` // "same", "changed", "added", "removed"
	Delta  levelDelta `json:"delta"`
}

type grammarDelta struct {
	Name       string  `json:"name"`
	BaseExactP float64 `json:"baseExactPct"`
	CurrExactP float64 `json:"currExactPct"`
	DeltaPP    float64 `json:"deltaPP"`
	BaseBytes  int64   `json:"baseBytes"`
	CurrBytes  int64   `json:"currBytes"`
}

type reportDiff struct {
	Overall           levelDelta     `json:"overall"`
	Regions           []regionDelta  `json:"regions"`
	Grammars          []grammarDelta `json:"grammars"`
	BaseUnknownHashes int            `json:"baseUnknownHashes"`
	CurrUnknownHashes int            `json:"currUnknownHashes"`
	ResolvedHashes    []string       `json:"resolvedHashes"`
	NewUnknownHashes  []string       `json:"newUnknownHashes"`
	Regressions       []string       `json:"regressions"`
}

func loadReport(path string) (*report, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rep report
	if err := json.Unmarshal(b, &rep); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if rep.ByRegion == nil {
		rep.ByRegion = map[string]levelCounts{}
	}
	if rep.Grammars == nil {
		rep.Grammars = map[string]*grammarStat{}
	}
	return &rep, nil
}

func makeLevelDelta(base, curr levelCounts) levelDelta {
	bt, ct := base.total(), curr.total()
	return levelDelta{
		Base:       base,
		Curr:       curr,
		DecodedB:   curr[3] - base[3],
		ProbableB:  curr[2] - base[2],
		FramedB:    curr[1] - base[1],
		UnknownB:   curr[0] - base[0],
		TotalB:     ct - bt,
		DecodedPP:  safePct(curr[3], ct) - safePct(base[3], bt),
		ProbablePP: safePct(curr[2], ct) - safePct(base[2], bt),
		FramedPP:   safePct(curr[1], ct) - safePct(base[1], bt),
		UnknownPP:  safePct(curr[0], ct) - safePct(base[0], bt),
	}
}

func computeDiff(base, curr *report) reportDiff {
	const eps = 1e-9
	d := reportDiff{
		Overall:           makeLevelDelta(base.Levels, curr.Levels),
		BaseUnknownHashes: len(base.UnknownHashe),
		CurrUnknownHashes: len(curr.UnknownHashe),
	}

	bt, ct := base.Levels.total(), curr.Levels.total()
	if bt > 0 && ct > 0 {
		if d.Overall.DecodedPP < -eps || (bt == ct && d.Overall.DecodedB < 0) {
			d.Regressions = append(d.Regressions, fmt.Sprintf("overall decoded coverage dropped %.3f%% -> %.3f%% (%+.3fpp, %+d B)",
				safePct(base.Levels[3], bt), safePct(curr.Levels[3], ct), d.Overall.DecodedPP, d.Overall.DecodedB))
		}
		if d.Overall.UnknownPP > eps || (bt == ct && d.Overall.UnknownB > 0) {
			d.Regressions = append(d.Regressions, fmt.Sprintf("overall unknown bytes increased %.3f%% -> %.3f%% (%+.3fpp, %+d B)",
				safePct(base.Levels[0], bt), safePct(curr.Levels[0], ct), d.Overall.UnknownPP, d.Overall.UnknownB))
		}
	}

	regSet := map[string]bool{}
	for name := range base.ByRegion {
		regSet[name] = true
	}
	for name := range curr.ByRegion {
		regSet[name] = true
	}
	var regNames []string
	for name := range regSet {
		regNames = append(regNames, name)
	}
	sort.Slice(regNames, func(i, j int) bool {
		if regNames[i] == "prelude" {
			return true
		}
		if regNames[j] == "prelude" {
			return false
		}
		mi := max(base.ByRegion[regNames[i]].total(), curr.ByRegion[regNames[i]].total())
		mj := max(base.ByRegion[regNames[j]].total(), curr.ByRegion[regNames[j]].total())
		if mi != mj {
			return mi > mj
		}
		return regNames[i] < regNames[j]
	})

	for _, name := range regNames {
		bVal, inBase := base.ByRegion[name]
		cVal, inCurr := curr.ByRegion[name]
		ld := makeLevelDelta(bVal, cVal)
		status := "same"
		switch {
		case !inBase:
			status = "added"
		case !inCurr:
			status = "removed"
		case ld.DecodedB != 0 || ld.ProbableB != 0 || ld.FramedB != 0 || ld.UnknownB != 0:
			status = "changed"
		}
		d.Regions = append(d.Regions, regionDelta{Name: name, Status: status, Delta: ld})
		if inBase && inCurr && bVal.total() > 0 && cVal.total() > 0 {
			if ld.DecodedPP < -eps || (bVal.total() == cVal.total() && ld.DecodedB < 0) {
				d.Regressions = append(d.Regressions, fmt.Sprintf("region %s decoded dropped %.3f%% -> %.3f%% (%+.3fpp, %+d B)",
					regionLabel(name), safePct(bVal[3], bVal.total()), safePct(cVal[3], cVal.total()), ld.DecodedPP, ld.DecodedB))
			}
			if ld.UnknownPP > eps || (bVal.total() == cVal.total() && ld.UnknownB > 0) {
				d.Regressions = append(d.Regressions, fmt.Sprintf("region %s unknown increased %.3f%% -> %.3f%% (%+.3fpp, %+d B)",
					regionLabel(name), safePct(bVal[0], bVal.total()), safePct(cVal[0], cVal.total()), ld.UnknownPP, ld.UnknownB))
			}
		}
	}

	gSet := map[string]bool{}
	for name := range base.Grammars {
		gSet[name] = true
	}
	for name := range curr.Grammars {
		gSet[name] = true
	}
	var gNames []string
	for name := range gSet {
		gNames = append(gNames, name)
	}
	sort.Strings(gNames)
	for _, name := range gNames {
		bg := base.Grammars[name]
		cg := curr.Grammars[name]
		var bp, cp float64
		var bb, cb int64
		if bg != nil {
			bb = bg.Bytes
			bp = safePct(bg.BytesOK, bg.Bytes)
		}
		if cg != nil {
			cb = cg.Bytes
			cp = safePct(cg.BytesOK, cg.Bytes)
		}
		dpp := cp - bp
		if bg != nil && cg != nil && bb > 0 && cb > 0 && dpp < -eps {
			d.Regressions = append(d.Regressions, fmt.Sprintf("grammar %s exact rate dropped %.3f%% -> %.3f%% (%+.3fpp)",
				regionLabel(name), bp, cp, dpp))
		}
		if dpp < -eps || dpp > eps || bg == nil || cg == nil {
			d.Grammars = append(d.Grammars, grammarDelta{
				Name: name, BaseExactP: bp, CurrExactP: cp, DeltaPP: dpp, BaseBytes: bb, CurrBytes: cb,
			})
		}
	}

	baseHashes := map[string]bool{}
	for _, h := range base.UnknownHashe {
		baseHashes[h.Hash] = true
	}
	currHashes := map[string]bool{}
	for _, h := range curr.UnknownHashe {
		currHashes[h.Hash] = true
	}
	for h := range baseHashes {
		if !currHashes[h] {
			d.ResolvedHashes = append(d.ResolvedHashes, h)
		}
	}
	for h := range currHashes {
		if !baseHashes[h] {
			d.NewUnknownHashes = append(d.NewUnknownHashes, h)
		}
	}
	sort.Strings(d.ResolvedHashes)
	sort.Strings(d.NewUnknownHashes)
	return d
}

func fmtSignedPP(v float64) string {
	if v > -0.0005 && v < 0.0005 {
		return " +0.00pp"
	}
	return fmt.Sprintf("%+6.2fpp", v)
}

func printDiff(w io.Writer, basePath string, d reportDiff) {
	fmt.Fprintf(w, "\n=== COVERAGE DIFF (vs %s) ===\n", basePath)
	o := d.Overall
	fmt.Fprintf(w, "TOTAL                            decoded %s (%+d B)  probable %s (%+d B)  framed %s (%+d B)  unknown %s (%+d B)\n",
		fmtSignedPP(o.DecodedPP), o.DecodedB,
		fmtSignedPP(o.ProbablePP), o.ProbableB,
		fmtSignedPP(o.FramedPP), o.FramedB,
		fmtSignedPP(o.UnknownPP), o.UnknownB)

	for _, r := range d.Regions {
		tag := ""
		if r.Status == "added" {
			tag = " [NEW]"
		} else if r.Status == "removed" {
			tag = " [REMOVED]"
		}
		rd := r.Delta
		fmt.Fprintf(w, "%-32s decoded %s (%+d B)  probable %s (%+d B)  framed %s (%+d B)  unknown %s (%+d B)%s\n",
			regionLabel(r.Name),
			fmtSignedPP(rd.DecodedPP), rd.DecodedB,
			fmtSignedPP(rd.ProbablePP), rd.ProbableB,
			fmtSignedPP(rd.FramedPP), rd.FramedB,
			fmtSignedPP(rd.UnknownPP), rd.UnknownB,
			tag)
	}

	if len(d.Grammars) > 0 {
		fmt.Fprintf(w, "\n--- Grammar exact-byte deltas ---\n")
		for _, g := range d.Grammars {
			fmt.Fprintf(w, "%-32s %7.3f%% -> %7.3f%% (%+.3fpp)\n", regionLabel(g.Name), g.BaseExactP, g.CurrExactP, g.DeltaPP)
		}
	}

	fmt.Fprintf(w, "\nUnknown hashes: %d -> %d (%+d)", d.BaseUnknownHashes, d.CurrUnknownHashes, d.CurrUnknownHashes-d.BaseUnknownHashes)
	if len(d.ResolvedHashes) > 0 {
		fmt.Fprintf(w, " ; resolved %d", len(d.ResolvedHashes))
	}
	if len(d.NewUnknownHashes) > 0 {
		fmt.Fprintf(w, " ; new %d", len(d.NewUnknownHashes))
	}
	fmt.Fprintln(w)

	if len(d.Regressions) > 0 {
		fmt.Fprintf(w, "\n--- REGRESSIONS (%d) ---\n", len(d.Regressions))
		for _, msg := range d.Regressions {
			fmt.Fprintf(w, "REGRESSION: %s\n", msg)
		}
	} else {
		fmt.Fprintln(w, "No coverage regressions detected.")
	}
}
