package format

import "sort"

// HUDChannel hashes for OperatorBanningViewModel (H-342, validated across 9
// Y11S4 Ranked/Unranked rounds with progressive bans and side swaps).
const (
	PropOperatorBanningVM  uint32 = 0xD1D14B6E // MatchViewModel -> OperatorBanningViewModel
	ClassOperatorBanningVM uint32 = 0x6BE4022B // OperatorBanningViewModel
	PropTeam0Bans          uint32 = 0x234C1E56 // OperatorBanningViewModel: Team0Bans array
	PropTeam1Bans          uint32 = 0x1E2C37E6 // OperatorBanningViewModel: Team1Bans array
	ClassBanSlotVM         uint32 = 0x04B2B2C7 // ban slot element class
	PropBanOperator        uint32 = 0x2ED0C5D7 // slot -> OperatorDetailViewModel (0x22778671)
	PropBanHeroTeam        uint32 = 0x5ECAFF18 // slot: u32 HeroTeam {1, 2}
	PropBanTeamColor       uint32 = 0xA9A2612E // slot: u32 TeamColor {1, 2}
	PropBanState           uint32 = 0xB5D53960 // slot: u32 BanState (0 empty, 3 banned)
	PropBanResultType      uint32 = 0xAADC3D32 // slot: u32 ResultType (0 none, 1 banned)
	PropIsAttacker         uint32 = 0x4A6A6FB3 // OperatorDetailViewModel: u8 bool (1=ATK, 0=DEF)
	PropOperatorPortraitSm uint32 = 0x79A41321 // OperatorDetailViewModel: u64 OperatorPortraitSmall asset id
	PropOperatorInfo       uint32 = 0x1AB28332 // OperatorDetailViewModel -> OperatorInfoViewModel
	PropBadgeIcon          uint32 = 0xD51469DA // OperatorInfoViewModel: u64 BadgeIcon asset id
)

// OperatorBan is one active operator ban entry decoded from HUDChannel's
// OperatorBanningViewModel (Team0Bans / Team1Bans).
type OperatorBan struct {
	Tick        int    // -1 for prelude; >= 0 for in-round update (e.g. post side-swap)
	TeamSlot    int    // 0 for Team0Bans, 1 for Team1Bans
	Index       uint32 // array index within Team0Bans / Team1Bans (0..2)
	HeroTeam    uint32 // HeroTeam {1, 2}
	TeamColor   uint32 // TeamColor {1, 2}
	BanState    uint32 // BanState (3 = banned)
	ResultType  uint32 // ResultType (1 = banned)
	IsAttacker  bool   // true = attacker ban, false = defender ban
	PortraitID  uint64 // OperatorPortraitSmall asset id (unique per operator)
	BadgeIconID uint64 // OperatorInfoViewModel.BadgeIcon asset id (unique per operator)
}

// OperatorBans extracts the active operator bans from HUDChannel operations.
// Slots are deduplicated per (teamSlot, idx), keeping each slot's latest tick
// so progressive / multi-tick bans are preserved while superseded slots (e.g.
// after a side swap) are replaced.
func OperatorBans(ops []Op) []OperatorBan {
	type slotKey struct {
		teamSlot int
		idx      uint32
	}
	type slotMeta struct {
		obj      uint64
		tick     int
		teamSlot int
		idx      uint32
	}
	latest := map[slotKey]slotMeta{}

	slotOp := map[uint64]uint64{}
	slotHeroTeam := map[uint64]uint32{}
	slotTeamColor := map[uint64]uint32{}
	slotState := map[uint64]uint32{}
	slotResult := map[uint64]uint32{}
	isAtk := map[uint64]bool{}
	portrait := map[uint64]uint64{}
	opInfo := map[uint64]uint64{}
	badge := map[uint64]uint64{}

	for i := range ops {
		op := &ops[i]
		switch op.Hash {
		case PropTeam0Bans, PropTeam1Bans:
			if (op.Code == OpArrayRef || op.IsRef()) && op.Ref2 != 0 && op.Hash2 == ClassBanSlotVM {
				ts := 0
				if op.Hash == PropTeam1Bans {
					ts = 1
				}
				k := slotKey{teamSlot: ts, idx: op.Idx}
				if prev, ok := latest[k]; !ok || op.Tick >= prev.tick {
					latest[k] = slotMeta{obj: op.Ref2, tick: op.Tick, teamSlot: ts, idx: op.Idx}
				}
			}
		case PropBanOperator:
			if op.IsRef() {
				slotOp[op.Obj] = op.Ref2
			}
		case PropBanHeroTeam:
			if u, ok := op.U32(); ok {
				slotHeroTeam[op.Obj] = u
			}
		case PropBanTeamColor:
			if u, ok := op.U32(); ok {
				slotTeamColor[op.Obj] = u
			}
		case PropBanState:
			if u, ok := op.U32(); ok {
				slotState[op.Obj] = u
			}
		case PropBanResultType:
			if u, ok := op.U32(); ok {
				slotResult[op.Obj] = u
			}
		case PropIsAttacker:
			if op.IsSet() && len(op.Val) == 1 {
				isAtk[op.Obj] = op.Val[0] != 0
			}
		case PropOperatorPortraitSm:
			if u, ok := op.U64(); ok {
				portrait[op.Obj] = u
			}
		case PropOperatorInfo:
			if op.IsRef() && op.Ref2 != 0 {
				opInfo[op.Obj] = op.Ref2
			}
		case PropBadgeIcon:
			if u, ok := op.U64(); ok {
				badge[op.Obj] = u
			}
		}
	}

	keys := make([]slotKey, 0, len(latest))
	for k := range latest {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].teamSlot != keys[j].teamSlot {
			return keys[i].teamSlot < keys[j].teamSlot
		}
		return keys[i].idx < keys[j].idx
	})

	var out []OperatorBan
	for _, k := range keys {
		s := latest[k]
		st := slotState[s.obj]
		od := slotOp[s.obj]
		if st == 0 || od == 0 {
			continue
		}
		out = append(out, OperatorBan{
			Tick:        s.tick,
			TeamSlot:    s.teamSlot,
			Index:       s.idx,
			HeroTeam:    slotHeroTeam[s.obj],
			TeamColor:   slotTeamColor[s.obj],
			BanState:    st,
			ResultType:  slotResult[s.obj],
			IsAttacker:  isAtk[od],
			PortraitID:  portrait[od],
			BadgeIconID: badge[opInfo[od]],
		})
	}
	return out
}
