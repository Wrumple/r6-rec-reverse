package format

import "sort"

// Property hashes of the HUDChannel stream used by the analyzer.
const (
	PropReplayUserName  uint32 = 0xDC9B9407 // PlayerViewModel: player name (string)
	PropAccountID       uint32 = 0xC845D4EE // PlayerViewModel: OnlinePlayerID, account id64 (H-120, H-220)
	PropPlayerLifeVM    uint32 = 0xC4DC5441 // PlayerViewModel -> PlayerLifeViewModel (H-112, H-320)
	PropPlayerStatsVM   uint32 = 0x389B21EB // PlayerViewModel -> PlayerStatsViewModel (H-320)
	PropHealth          uint32 = 0xC9762625 // PlayerLifeViewModel: u32
	PropMaxHealth       uint32 = 0x72A64911 // PlayerLifeViewModel: u32
	PropPlayerLifeState uint32 = 0xA5F688E7 // PlayerLifeViewModel: u32 enum (H-321)
	PropMatchScore      uint32 = 0x804FDAEC // PlayerStatsViewModel: u32
	PropMatchKills      uint32 = 0x9DB1D21C // PlayerStatsViewModel: u32
	PropMatchAssists    uint32 = 0x9E7F734D // PlayerStatsViewModel: u32
	PropMatchDeaths     uint32 = 0x725D9CCD // PlayerStatsViewModel: u32
	PropTimerInSeconds  uint32 = 0xC9EF071F // MatchTimerViewModel: countdown, whole seconds
	PropKillerName      uint32 = 0xBA3C13D9 // HudTickerItemViewModel (killfeed message)
	PropVictimName      uint32 = 0x700F19AC
	PropIsHeadshot      uint32 = 0x4EA45BC3
)

// PlayerLifeState values (H-321, validated on 24 rounds).
const (
	LifeAlive     = 0 // Health >= 27 in practice
	LifeOverheal  = 1 // Health > MaxHealth (Finka, Doc)
	LifeWounded   = 2 // Health <= 20; also transient during reset / finish-off
	LifeDBNO      = 3 // down but not out (crawling)
	LifeDead      = 4
	lifeStateLast = LifeDead
)

// LifeStateName returns the label of a PlayerLifeState value.
func LifeStateName(v int) string {
	switch v {
	case LifeAlive:
		return "alive"
	case LifeOverheal:
		return "overheal"
	case LifeWounded:
		return "wounded"
	case LifeDBNO:
		return "dbno"
	case LifeDead:
		return "dead"
	}
	return "unknown"
}

// HUDPlayer is one player as seen by the HUD stream: a PlayerViewModel object
// with its name, account id64 and linked life / stats objects, and the pawn
// (EntityChannel entity) of that account in ControllerChannel.
type HUDPlayer struct {
	Name      string
	AccountID uint64
	Obj       uint64 // PlayerViewModel object
	LifeObj   uint64 // PlayerLifeViewModel object (0 if not linked)
	StatsObj  uint64 // PlayerStatsViewModel object (0 if not linked)
	Pawn      uint64 // pawn entity ref (0 if not found)
	PawnVotes int    // ControllerChannel elements carrying this pawn for the account
}

// Players applies the H-220 rule (validated 234/234 on 24 rounds): name ->
// account id64 through ReplayUserName and 0xC845D4EE of the same object, then
// id64 -> pawn through the ControllerChannel element with that id and g&0x02.
// The pawn is the most frequent reference for the account. Players are
// returned in order of first appearance of their object.
func Players(ops []Op, ctrl []ControllerElem) []HUDPlayer {
	type acc struct {
		HUDPlayer
		first int
		named bool
	}
	byObj := map[uint64]*acc{}
	get := func(o uint64, i int) *acc {
		a := byObj[o]
		if a == nil {
			a = &acc{first: i}
			a.Obj = o
			byObj[o] = a
		}
		return a
	}
	for i := range ops {
		op := &ops[i]
		switch {
		case op.IsSet() && op.Hash == PropReplayUserName && len(op.Val) > 0:
			a := get(op.Obj, i)
			if !a.named {
				a.Name, a.named = string(op.Val), true
			}
		case op.IsSet() && op.Hash == PropAccountID:
			if v, ok := op.U64(); ok {
				a := get(op.Obj, i)
				if a.AccountID == 0 {
					a.AccountID = v
				}
			}
		case op.IsRef() && op.Hash == PropPlayerLifeVM && op.Ref2 != 0:
			if a := get(op.Obj, i); a.LifeObj == 0 {
				a.LifeObj = op.Ref2
			}
		case op.IsRef() && op.Hash == PropPlayerStatsVM && op.Ref2 != 0:
			if a := get(op.Obj, i); a.StatsObj == 0 {
				a.StatsObj = op.Ref2
			}
		}
	}
	pawns := PawnsByAccount(ctrl)
	var out []acc
	for _, a := range byObj {
		if !a.named {
			continue
		}
		if pv, ok := pawns[a.AccountID]; ok && a.AccountID != 0 {
			a.Pawn, a.PawnVotes = pv.Pawn, pv.Votes
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].first < out[j].first })
	res := make([]HUDPlayer, len(out))
	for i := range out {
		res[i] = out[i].HUDPlayer
	}
	return res
}

// PawnVote is the pawn most often referenced for an account and its count.
type PawnVote struct {
	Pawn  uint64
	Votes int
}

// PawnsByAccount returns, for each account id64, the pawn of its
// ControllerChannel elements with g&0x02 (the most frequent one; ties go to
// the lowest ref).
func PawnsByAccount(ctrl []ControllerElem) map[uint64]PawnVote {
	votes := map[uint64]map[uint64]int{}
	for _, el := range ctrl {
		if !el.HasPawn() || el.Pawn == 0 {
			continue
		}
		m := votes[el.AccountID]
		if m == nil {
			m = map[uint64]int{}
			votes[el.AccountID] = m
		}
		m[el.Pawn]++
	}
	out := make(map[uint64]PawnVote, len(votes))
	for id, m := range votes {
		var best PawnVote
		for pawn, n := range m {
			if n > best.Votes || (n == best.Votes && pawn < best.Pawn) {
				best = PawnVote{pawn, n}
			}
		}
		out[id] = best
	}
	return out
}
