package format

import (
	"bytes"
	"encoding/binary"
	"sort"
)

// HUD links and values of the loadout of a player.
const (
	PropPlayerLoadoutVM   uint32 = 0x39E5D1E8 // PlayerViewModel -> loadout
	PropPrimaryWeaponVM   uint32 = 0x2BA12793 // loadout -> weapon
	PropSecondaryWeaponVM uint32 = 0x83409903
	PropWeaponAmmoVM      uint32 = 0xD67FD11E // weapon -> ammo
	PropPrimaryGadgetVM   uint32 = 0xC7A0D64C // loadout -> gadget (ability)
	PropSecondaryGadgetVM uint32 = 0xF7B590D8
	PropAmmoInWeapon      uint32 = 0xDE96CA77
	PropAmmoLeft          uint32 = 0x3E6D5B6D // H-104
	PropMagazineSize      uint32 = 0x0A44F556 // H-104
	PropGadgetAmmo        uint32 = 0x4FBDD114 // H-104
	PropGadgetMaxAmmo     uint32 = 0xDC43B23E // H-104
	PropEquippedSlot      uint32 = 0x2477AC66 // 2 = primary weapon, 3 = secondary weapon
)

// Stock is the number of rounds or gadgets a player has in one slot after a tick.
type Stock struct {
	Tick    int
	Slot    string // primary_weapon, secondary_weapon, primary_gadget, secondary_gadget
	Count   int    // rounds in the weapon, or gadgets left; -1 unknown
	Reserve int    // rounds outside the weapon; -1 unknown or not a weapon
	Max     int    // magazine size or maximum number of gadgets; -1 unknown
}

// Reload is one reload of a weapon.
type Reload struct {
	Slot               string
	StartTick, EndTick int // EndTick is -1 if interrupted (e.g. death or round end)
}

// Equipped is a change of the slot in hand.
type Equipped struct{ Tick, Slot int }

// Inventory is what the HUD says about the loadout of one player.
type Inventory struct {
	Stocks   []Stock
	Reloads  []Reload
	Equipped []Equipped
}

// Inventories returns the inventory of each PlayerViewModel object. The last link
// of the file is used: the earlier ones belong to the previous round.
func Inventories(ops []Op) map[uint64]Inventory {
	type key struct {
		obj  uint64
		hash uint32
	}
	type val struct{ tick, v int }
	refs := map[key]uint64{}
	sets := map[key][]val{}
	var players []uint64
	for i := range ops {
		op := &ops[i]
		k := key{op.Obj, op.Hash}
		if op.IsRef() {
			if op.Ref2 != 0 {
				if op.Hash == PropPlayerLoadoutVM && refs[k] == 0 {
					players = append(players, op.Obj)
				}
				refs[k] = op.Ref2
			}
			continue
		}
		switch op.Hash {
		case PropAmmoInWeapon, PropAmmoLeft, PropMagazineSize, PropGadgetAmmo, PropGadgetMaxAmmo, PropEquippedSlot, PropIsReloading:
		default:
			continue
		}
		if !op.IsSet() || op.Tick < 0 || len(op.Val) == 0 || len(op.Val) > 4 {
			continue
		}
		var v4 [4]byte
		copy(v4[:], op.Val)
		v := int(binary.LittleEndian.Uint32(v4[:]))
		if s := sets[k]; len(s) == 0 || s[len(s)-1].v != v {
			sets[k] = append(s, val{op.Tick, v})
		}
	}
	// merge gives one Stock per tick where the count, the reserve or the maximum changes.
	merge := func(slot string, count, reserve, most []val) (out []Stock) {
		type ev struct{ tick, field, v int }
		var all []ev
		for f, s := range [][]val{count, reserve, most} {
			for _, x := range s {
				all = append(all, ev{x.tick, f, x.v})
			}
		}
		sort.SliceStable(all, func(i, j int) bool { return all[i].tick < all[j].tick })
		cur := Stock{Slot: slot, Count: -1, Reserve: -1, Max: -1}
		for _, e := range all {
			*[]*int{&cur.Count, &cur.Reserve, &cur.Max}[e.field] = e.v
			cur.Tick = e.tick
			if n := len(out); n > 0 && out[n-1].Tick == e.tick {
				out[n-1] = cur
			} else {
				out = append(out, cur)
			}
		}
		return out
	}
	res := map[uint64]Inventory{}
	for _, p := range players {
		lo := refs[key{p, PropPlayerLoadoutVM}]
		var inv Inventory
		for _, s := range sets[key{lo, PropEquippedSlot}] {
			inv.Equipped = append(inv.Equipped, Equipped{s.tick, s.v})
		}
		for _, w := range []struct {
			slot string
			hash uint32
		}{{"primary_weapon", PropPrimaryWeaponVM}, {"secondary_weapon", PropSecondaryWeaponVM}} {
			vm := refs[key{lo, w.hash}]
			am := refs[key{vm, PropWeaponAmmoVM}]
			if vm == 0 || am == 0 {
				continue
			}
			inv.Stocks = append(inv.Stocks, merge(w.slot, sets[key{am, PropAmmoInWeapon}], sets[key{am, PropAmmoLeft}], sets[key{am, PropMagazineSize}])...)
			start := -1
			for _, r := range sets[key{vm, PropIsReloading}] {
				if r.v != 0 {
					if start < 0 {
						start = r.tick
					}
				} else if start >= 0 {
					inv.Reloads = append(inv.Reloads, Reload{w.slot, start, r.tick})
					start = -1
				}
			}
			if start >= 0 {
				inv.Reloads = append(inv.Reloads, Reload{w.slot, start, -1})
			}
		}
		for _, g := range []struct {
			slot string
			hash uint32
		}{{"primary_gadget", PropPrimaryGadgetVM}, {"secondary_gadget", PropSecondaryGadgetVM}} {
			if vm := refs[key{lo, g.hash}]; vm != 0 {
				inv.Stocks = append(inv.Stocks, merge(g.slot, sets[key{vm, PropGadgetAmmo}], nil, sets[key{vm, PropGadgetMaxAmmo}])...)
			}
		}
		res[p] = inv
	}
	return res
}

type animSchemaHeader struct {
	hash   uint32
	len1   int
	header [8]byte
}

var animSchemaHeaders = buildAnimSchemaHeaders()

func buildAnimSchemaHeaders() []animSchemaHeader {
	out := make([]animSchemaHeader, 0, len(AnimSchemas))
	for h, sc := range AnimSchemas {
		var hdr [8]byte
		binary.LittleEndian.PutUint16(hdr[0:2], sc.Len1)
		binary.LittleEndian.PutUint32(hdr[2:6], h)
		binary.LittleEndian.PutUint16(hdr[6:8], sc.Len2)
		out = append(out, animSchemaHeader{hash: h, len1: int(sc.Len1), header: hdr})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].hash < out[j].hash })
	return out
}

// FindActorPosture looks for a player animation blob in an update record:
// [u16 len1][u32 schema hash][u16 len2]. DetectAnimBlob also needs a marker that
// most records do not have.
func FindActorPosture(payload []byte) (ActorPosture, bool) {
	for i := range animSchemaHeaders {
		sc := &animSchemaHeaders[i]
		k := bytes.Index(payload, sc.header[:])
		if k < 0 || k+2+sc.len1 > len(payload) {
			continue
		}
		a, ok := DecodeActorPosture(payload[k+2 : k+2+sc.len1])
		if ok && a.Loco <= 15 && a.Gait <= 7 && a.Stance >= 0 {
			return a, true
		}
	}
	return ActorPosture{}, false
}
