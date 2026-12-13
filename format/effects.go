package format

// Effect is one visual effect instance of FXChannel.
type Effect struct {
	AssetID    uint64
	InstanceID uint32
	Tick       int
	EndTick    int // -1 if the end was never seen
	HasPos     bool
	Pos        [3]float32
	Points     []EffectPoint // cloud (gas, fire, swarm): each point once, with its first tick
}

// EffectPoint is one point of a cloud.
type EffectPoint struct {
	Tick int
	Pos  [3]float32
}

// Effects reads the life of every effect across 1-byte and 2-byte FX masks,
// 36-byte (Y10S4+) and 24-byte (Y8/Y9) bit-0 strides, and all lists 0..7
// (wire order 0, 2, 3, 4, 5, 1, 6, 7). unreadable counts entries that do not
// read exactly to their last byte.
func Effects(b []byte, f *File) (out []*Effect, unreadable int) {
	s := f.Section(FXChannel)
	if s == nil {
		return nil, 0
	}
	live := map[uint32]*Effect{}
	seen := map[*Effect]map[[3]float32]bool{}
	for _, en := range s.Entries {
		if en.Len == 0 {
			continue
		}
		ent, ok := parseFXEntry(b[en.Off : en.Off+en.Len])
		if !ok {
			unreadable++
			continue
		}
		for _, sp := range ent.spawns {
			assetID := uint64(sp.Hash) | uint64(sp.SubHash)<<32
			e := &Effect{AssetID: assetID, InstanceID: sp.InstanceID, Tick: en.Tick, EndTick: -1}
			live[e.InstanceID] = e
			out = append(out, e)
		}
		for _, pu := range ent.posUpdates {
			if e := live[pu.instanceID]; e != nil && !e.HasPos {
				e.Pos, e.HasPos = pu.pos, true
			}
		}
		for _, id := range ent.ends {
			if e := live[id]; e != nil {
				e.EndTick = en.Tick
				delete(live, id)
			}
		}
		for _, cp := range ent.cloudPoints {
			e := live[cp.instanceID]
			if e == nil || seen[e][cp.pos] {
				continue
			}
			if seen[e] == nil {
				seen[e] = map[[3]float32]bool{}
			}
			seen[e][cp.pos] = true
			e.Points = append(e.Points, EffectPoint{Tick: en.Tick, Pos: cp.pos})
		}
	}
	return out, unreadable
}
