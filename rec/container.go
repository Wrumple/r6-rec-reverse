package rec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/klauspost/compress/zstd"
)

// Dissect V4 / V7 / V8 container constants and safety limits.
const (
	MaxFileBytes    = 256 << 20 // 256 MiB
	MaxDecodedBytes = 512 << 20 // 512 MiB
	MaxChunkBytes   = 16 << 20  // 16 MiB per 200VRPMC chunk
	MaxStringBytes  = 1 << 20   // 1 MiB per Str64
	MaxMetadataRows = 4096
	MaxRows         = 1 << 20
	MaxFrames       = 4 << 20
	MaxRecords      = 4 << 20
)

var (
	v8Magic      = []byte("dissect\x00")
	cmprV002     = []byte("200VRPMC") // LE "CMPRV002"
	v7TrailerMag = []byte{0x6D, 0x88, 0x5F, 0xE5, 0xB7, 0x9C, 0xA3, 0x21}
	v4TrailerMag = []byte{0x49, 0xCC, 0xD5, 0x76, 0xF4, 0x05, 0x5A, 0x22}

	// ErrNotContainer indicates the input does not match the strict Dissect V4/V7/V8 container grammar.
	ErrNotContainer = errors.New("rec: not a Dissect V4/V7/V8 container")
)

// FrameTime maps a recording frame index to its exact wall-clock seconds offset.
type FrameTime struct {
	Frame   uint32
	Seconds float64
}

// AuxRow is one 20-byte entry in the V7/V8 auxiliary table.
type AuxRow struct {
	F0 uint32
	F1 uint64
	F2 uint64
}

// HistoryRow is one 24-byte entry in the V7/V8 untimed history metadata table.
type HistoryRow struct {
	Key        uint64
	Kind       uint32
	FirstFrame uint32
	LastFrame  uint32
	BackingID  uint32
	Payload    []byte
}

// RegistryRow is one 25-byte entry in the V7/V8 channel registry table.
// Each row links a channel stream (Kind, Key) to its untimed baseline snapshot (Payload).
type RegistryRow struct {
	Key        uint64
	Kind       uint32
	FirstFrame uint32
	LastFrame  uint32
	Flag       byte
	BackingID  uint32
	Payload    []byte // unwrapped BasePayload body (without the leading u64 length)
}

// Record is one timed channel payload inside a stream block.
type Record struct {
	Frame uint32
	Data  []byte
}

// Stream is one channel stream inside a timed block.
type Stream struct {
	Kind    uint32 // IEEE CRC-32 of "<Name>Channel"
	Key     uint64 // matches RegistryRow.Key
	Flag    byte
	Records []Record
}

// Block is one stream-major timed block backing.
type Block struct {
	BlockKey   uint32
	BackingID  uint32
	FirstFrame uint32
	LastFrame  uint32
	Streams    []Stream
}

// DirEntry is one 36-byte V8 backing directory entry.
type DirEntry struct {
	ID       uint32
	Offset   uint64
	Size     uint64
	FieldQ10 uint64
	FieldI18 uint32
	FieldI1C uint32
}

// Container is the fully parsed Dissect V4, V7 or V8 container.
type Container struct {
	Version           uint32 // 4, 7 or 8
	Label             string
	FirstFrame        uint32
	LastFrame         uint32
	Header            Header
	OpaqueHeaderValue uint64
	FrameTimes        []FrameTime
	AuxRows           []AuxRow
	HistoryRows       []HistoryRow
	RegistryRows      []RegistryRow
	Blocks            []Block

	// PreludeKinds holds the exact channel hash of each prelude block in Replay.Data order.
	PreludeKinds []uint32

	frameIdx map[uint32]int
}

// FrameSeconds returns the exact recorded timestamp in seconds for frame, if present.
func (c *Container) FrameSeconds(frame uint32) (float64, bool) {
	if c == nil || len(c.FrameTimes) == 0 {
		return 0, false
	}
	if frame >= c.FirstFrame {
		idx := int(frame - c.FirstFrame)
		if idx >= 0 && idx < len(c.FrameTimes) && c.FrameTimes[idx].Frame == frame {
			return c.FrameTimes[idx].Seconds, true
		}
	}
	if c.frameIdx != nil {
		if idx, ok := c.frameIdx[frame]; ok {
			return c.FrameTimes[idx].Seconds, true
		}
	}
	return 0, false
}

// DurationSeconds returns the exact recorded span (last - first) from the Frame Time Table.
func (c *Container) DurationSeconds() float64 {
	if c == nil || len(c.FrameTimes) < 2 {
		return 0
	}
	return c.FrameTimes[len(c.FrameTimes)-1].Seconds - c.FrameTimes[0].Seconds
}

// Opening returns the untimed baseline payload for channel hash kind (if present).
func (c *Container) Opening(kind uint32) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	for i := range c.RegistryRows {
		if c.RegistryRows[i].Kind == kind {
			return c.RegistryRows[i].Payload, true
		}
	}
	return nil, false
}

// DecodeContainer parses a raw Dissect V4, V7 or V8 .rec buffer into a structured Container
// plus the concatenated decompressed stream (prelude BasePayloads + BlockPayloads) used by
// format.Frame and cmd/coverage.
func DecodeContainer(raw []byte) (*Container, []byte, error) {
	if len(raw) > MaxFileBytes {
		return nil, nil, fmt.Errorf("rec: file exceeds %d-byte safety limit", MaxFileBytes)
	}
	if len(raw) >= 8 && bytes.Equal(raw[:8], v8Magic) {
		return parseV8Container(raw)
	}
	if len(raw) >= 20 && bytes.Equal(raw[:4], zstdMagic) && bytes.Equal(raw[len(raw)-8:], v7TrailerMag) {
		return parseV7Container(raw)
	}
	if len(raw) >= 20 && bytes.Equal(raw[:4], zstdMagic) && bytes.Equal(raw[len(raw)-8:], v4TrailerMag) {
		return parseV4Container(raw)
	}
	return nil, nil, ErrNotContainer
}

type binReader struct {
	b   []byte
	off int
}

func (r *binReader) rem() int { return len(r.b) - r.off }

func (r *binReader) u8() (byte, error) {
	if r.off+1 > len(r.b) {
		return 0, ErrHeader
	}
	v := r.b[r.off]
	r.off++
	return v, nil
}

func (r *binReader) u32() (uint32, error) {
	if r.off+4 > len(r.b) {
		return 0, ErrHeader
	}
	v := binary.LittleEndian.Uint32(r.b[r.off:])
	r.off += 4
	return v, nil
}

func (r *binReader) u64() (uint64, error) {
	if r.off+8 > len(r.b) {
		return 0, ErrHeader
	}
	v := binary.LittleEndian.Uint64(r.b[r.off:])
	r.off += 8
	return v, nil
}

func (r *binReader) f64() (float64, error) {
	bits, err := r.u64()
	if err != nil {
		return 0, err
	}
	return math.Float64frombits(bits), nil
}

func (r *binReader) bytes(n int) ([]byte, error) {
	if n < 0 || r.off+n > len(r.b) {
		return nil, ErrHeader
	}
	out := r.b[r.off : r.off+n]
	r.off += n
	return out, nil
}

func (r *binReader) str64() (string, error) {
	n, err := r.u64()
	if err != nil {
		return "", err
	}
	if n > MaxStringBytes || int(n) > r.rem() {
		return "", ErrHeader
	}
	b, err := r.bytes(int(n))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// readHeaderPrefix parses the container prefix shared by all versions:
// magic, version, label, frame range and the metadata pairs. The frame
// time and auxiliary tables differ per version and are read by the
// per-version parsers that follow.
func readHeaderPrefix(r *binReader) (*Container, error) {
	mag, err := r.bytes(8)
	if err != nil || !bytes.Equal(mag, v8Magic) {
		return nil, ErrNotContainer
	}
	ver, err := r.u32()
	if err != nil || (ver != 4 && ver != 7 && ver != 8) {
		return nil, ErrNotContainer
	}
	label, err := r.str64()
	if err != nil {
		return nil, err
	}
	firstFrame, err := r.u32()
	if err != nil {
		return nil, err
	}
	lastFrame, err := r.u32()
	if err != nil || firstFrame > lastFrame {
		return nil, ErrHeader
	}
	metaCount, err := r.u64()
	if err != nil || metaCount > MaxMetadataRows {
		return nil, ErrHeader
	}
	pairs := make([]Pair, 0, metaCount)
	for i := uint64(0); i < metaCount; i++ {
		k, err := r.str64()
		if err != nil {
			return nil, err
		}
		v, err := r.str64()
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, Pair{Key: k, Value: v})
	}
	return &Container{
		Version:    ver,
		Label:      label,
		FirstFrame: firstFrame,
		LastFrame:  lastFrame,
		Header:     Header{Pairs: pairs},
	}, nil
}

// readAuxTable parses the 20-byte-row auxiliary table shared by all versions.
func readAuxTable(r *binReader) ([]AuxRow, error) {
	auxCount, err := r.u32()
	if err != nil || auxCount > MaxRows || r.rem() < int(auxCount)*20 {
		return nil, ErrHeader
	}
	var aux []AuxRow
	if auxCount > 0 {
		aux = make([]AuxRow, auxCount)
		for i := uint32(0); i < auxCount; i++ {
			f0, err := r.u32()
			if err != nil {
				return nil, err
			}
			f1, err := r.u64()
			if err != nil {
				return nil, err
			}
			f2, err := r.u64()
			if err != nil {
				return nil, err
			}
			aux[i] = AuxRow{F0: f0, F1: f1, F2: f2}
		}
	}
	return aux, nil
}

// readHeaderAndMeta parses the V7/V8 prefix up to the start of the history table.
func readHeaderAndMeta(r *binReader) (*Container, error) {
	c, err := readHeaderPrefix(r)
	if err != nil {
		return nil, err
	}
	if c.Version != 7 && c.Version != 8 {
		return nil, ErrNotContainer
	}
	opaque, err := r.u64()
	if err != nil {
		return nil, err
	}
	timeCount, err := r.u32()
	if err != nil || timeCount == 0 || timeCount > MaxFrames || r.rem() < int(timeCount)*12 {
		return nil, ErrHeader
	}
	times := make([]FrameTime, timeCount)
	frameIdx := make(map[uint32]int, timeCount)
	for i := uint32(0); i < timeCount; i++ {
		fr, err := r.u32()
		if err != nil {
			return nil, err
		}
		sec, err := r.f64()
		if err != nil || math.IsNaN(sec) || math.IsInf(sec, 0) {
			return nil, ErrHeader
		}
		times[i] = FrameTime{Frame: fr, Seconds: sec}
		frameIdx[fr] = int(i)
	}
	aux, err := readAuxTable(r)
	if err != nil {
		return nil, err
	}
	c.OpaqueHeaderValue = opaque
	c.FrameTimes = times
	c.AuxRows = aux
	c.frameIdx = frameIdx
	return c, nil
}

// readV4HeaderAndMeta parses the V4 prefix up to the start of the channel
// registry. Where V7/V8 store an opaque u64 and a u32 time count followed
// by (frame, seconds) entries, V4 stores the time count as a u64 directly
// after the metadata pairs, followed by (seconds, frame) entries.
func readV4HeaderAndMeta(r *binReader) (*Container, error) {
	c, err := readHeaderPrefix(r)
	if err != nil {
		return nil, err
	}
	if c.Version != 4 {
		return nil, ErrNotContainer
	}
	timeCount, err := r.u64()
	if err != nil || timeCount == 0 || timeCount > MaxFrames || uint64(r.rem()) < timeCount*12 {
		return nil, ErrHeader
	}
	times := make([]FrameTime, timeCount)
	frameIdx := make(map[uint32]int, timeCount)
	for i := uint64(0); i < timeCount; i++ {
		sec, err := r.f64()
		if err != nil || math.IsNaN(sec) || math.IsInf(sec, 0) {
			return nil, ErrHeader
		}
		fr, err := r.u32()
		if err != nil {
			return nil, err
		}
		times[i] = FrameTime{Frame: fr, Seconds: sec}
		frameIdx[fr] = int(i)
	}
	aux, err := readAuxTable(r)
	if err != nil {
		return nil, err
	}
	c.FrameTimes = times
	c.AuxRows = aux
	c.frameIdx = frameIdx
	return c, nil
}

func readV8Directory(data []byte, r *binReader, dec *zstd.Decoder, decodedBudget *int) ([]DirEntry, map[uint32][]byte, error) {
	cnt, err := r.u32()
	if err != nil || cnt > MaxRows {
		return nil, nil, ErrHeader
	}
	if r.rem() < int(cnt)*36 {
		return nil, nil, ErrHeader
	}
	entries := make([]DirEntry, cnt)
	maxEnd := uint64(r.off) + uint64(cnt)*36
	for i := uint32(0); i < cnt; i++ {
		id, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		off, err := r.u64()
		if err != nil {
			return nil, nil, err
		}
		sz, err := r.u64()
		if err != nil {
			return nil, nil, err
		}
		q10, err := r.u64()
		if err != nil {
			return nil, nil, err
		}
		i18, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		i1c, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		if sz < 4 || off > uint64(len(data)) || sz > uint64(len(data))-off {
			return nil, nil, fmt.Errorf("rec: V8 backing %d extent out of bounds", id)
		}
		entries[i] = DirEntry{ID: id, Offset: off, Size: sz, FieldQ10: q10, FieldI18: i18, FieldI1C: i1c}
		if off+sz > maxEnd {
			maxEnd = off + sz
		}
	}
	if maxEnd > uint64(len(data)) {
		return nil, nil, ErrHeader
	}
	backings := make(map[uint32][]byte, cnt)
	for _, e := range entries {
		rawBacking := data[e.Offset : e.Offset+e.Size]
		payload, err := decodeV8Backing(rawBacking, dec, decodedBudget)
		if err != nil {
			return nil, nil, fmt.Errorf("rec: V8 backing %d: %w", e.ID, err)
		}
		backings[e.ID] = payload
	}
	r.off = int(maxEnd)
	return entries, backings, nil
}

func decodeV8Backing(b []byte, dec *zstd.Decoder, decodedBudget *int) ([]byte, error) {
	if len(b) < 4 {
		return nil, ErrHeader
	}
	mode := binary.LittleEndian.Uint32(b[:4])
	switch mode {
	case 0:
		// Direct uncompressed backing.
		rawLen := len(b) - 4
		if *decodedBudget+rawLen > MaxDecodedBytes {
			return nil, errors.New("decoded payload budget exceeded")
		}
		*decodedBudget += rawLen
		out := make([]byte, rawLen)
		copy(out, b[4:])
		return out, nil
	case 1:
		// Chunked 200VRPMC ZSTD backing.
		cur := 4
		var out []byte
		for cur < len(b) {
			if cur+16 > len(b) || !bytes.Equal(b[cur:cur+8], cmprV002) {
				return nil, fmt.Errorf("invalid 200VRPMC envelope at offset %d", cur)
			}
			rawSz := binary.LittleEndian.Uint32(b[cur+8:])
			packedSz := binary.LittleEndian.Uint32(b[cur+12:])
			cur += 16
			if rawSz == 0 || rawSz > MaxChunkBytes || packedSz == 0 || packedSz > MaxChunkBytes {
				return nil, fmt.Errorf("invalid 200VRPMC chunk sizes raw=%d packed=%d", rawSz, packedSz)
			}
			if cur+int(packedSz) > len(b) {
				return nil, errors.New("truncated 200VRPMC chunk")
			}
			if *decodedBudget+int(rawSz) > MaxDecodedBytes {
				return nil, errors.New("decoded payload budget exceeded")
			}
			frame := b[cur : cur+int(packedSz)]
			part, err := dec.DecodeAll(frame, make([]byte, 0, rawSz))
			if err != nil {
				return nil, err
			}
			if uint32(len(part)) != rawSz {
				return nil, fmt.Errorf("200VRPMC decoded size %d != header %d", len(part), rawSz)
			}
			*decodedBudget += int(rawSz)
			out = append(out, part...)
			cur += int(packedSz)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported V8 backing codec mode %d", mode)
	}
}

func unwrapBasePayload(raw []byte) ([]byte, error) {
	if len(raw) < 8 {
		return nil, ErrHeader
	}
	n := binary.LittleEndian.Uint64(raw[:8])
	if n != uint64(len(raw)-8) {
		return nil, fmt.Errorf("rec: BasePayload length %d != backing %d", n, len(raw)-8)
	}
	return raw[8:], nil
}

func parseBlockPayload(raw []byte, idPrefix int, totalRecords *int) (firstFrame, lastFrame uint32, streams []Stream, err error) {
	r := &binReader{b: raw}
	firstFrame, err = r.u32()
	if err != nil {
		return 0, 0, nil, err
	}
	lastFrame, err = r.u32()
	if err != nil || firstFrame > lastFrame {
		return 0, 0, nil, ErrHeader
	}
	streamCnt, err := r.u64()
	if err != nil || streamCnt > MaxRows || streamCnt > uint64(r.rem()/(21+idPrefix)) {
		return 0, 0, nil, ErrHeader
	}
	streams = make([]Stream, 0, streamCnt)
	for i := uint64(0); i < streamCnt; i++ {
		if idPrefix > 0 {
			if _, err := r.bytes(idPrefix); err != nil {
				return 0, 0, nil, err
			}
		}
		kind, err := r.u32()
		if err != nil {
			return 0, 0, nil, err
		}
		key, err := r.u64()
		if err != nil {
			return 0, 0, nil, err
		}
		flag, err := r.u8()
		if err != nil {
			return 0, 0, nil, err
		}
		recCnt, err := r.u64()
		if err != nil || recCnt > MaxRecords || recCnt > uint64(r.rem()/12) {
			return 0, 0, nil, ErrHeader
		}
		if *totalRecords+int(recCnt) > MaxRecords {
			return 0, 0, nil, errors.New("rec: total record budget exceeded")
		}
		*totalRecords += int(recCnt)
		recs := make([]Record, recCnt)
		for j := uint64(0); j < recCnt; j++ {
			fr, err := r.u32()
			if err != nil {
				return 0, 0, nil, err
			}
			sz, err := r.u64()
			if err != nil || sz > uint64(r.rem()) {
				return 0, 0, nil, ErrHeader
			}
			pay, err := r.bytes(int(sz))
			if err != nil {
				return 0, 0, nil, err
			}
			recs[j] = Record{Frame: fr, Data: pay}
		}
		streams = append(streams, Stream{Kind: kind, Key: key, Flag: flag, Records: recs})
	}
	if r.rem() != 0 {
		return 0, 0, nil, fmt.Errorf("rec: %d trailing bytes in BlockPayload", r.rem())
	}
	return firstFrame, lastFrame, streams, nil
}

func parseV8Container(data []byte) (*Container, []byte, error) {
	r := &binReader{b: data}
	c, err := readHeaderAndMeta(r)
	if err != nil {
		return nil, nil, err
	}
	if c.Version != 8 {
		return nil, nil, ErrNotContainer
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecodeAllCapLimit(true))
	if err != nil {
		return nil, nil, err
	}
	defer dec.Close()
	decodedBudget := 0

	// Section 4: History section.
	histCnt, err := r.u32()
	if err != nil || histCnt > MaxRows || r.rem() < int(histCnt)*24 {
		return nil, nil, ErrHeader
	}
	if histCnt > 0 {
		c.HistoryRows = make([]HistoryRow, histCnt)
		for i := uint32(0); i < histCnt; i++ {
			key, err := r.u64()
			if err != nil {
				return nil, nil, err
			}
			kind, err := r.u32()
			if err != nil {
				return nil, nil, err
			}
			first, err := r.u32()
			if err != nil {
				return nil, nil, err
			}
			last, err := r.u32()
			if err != nil {
				return nil, nil, err
			}
			id, err := r.u32()
			if err != nil {
				return nil, nil, err
			}
			c.HistoryRows[i] = HistoryRow{Key: key, Kind: kind, FirstFrame: first, LastFrame: last, BackingID: id}
		}
	}
	_, histBackings, err := readV8Directory(data, r, dec, &decodedBudget)
	if err != nil {
		return nil, nil, err
	}
	for i := range c.HistoryRows {
		if raw, ok := histBackings[c.HistoryRows[i].BackingID]; ok {
			pay, err := unwrapBasePayload(raw)
			if err != nil {
				return nil, nil, err
			}
			c.HistoryRows[i].Payload = pay
		}
	}

	// Section 5: Registry baseline section.
	regCnt, err := r.u32()
	if err != nil || regCnt > MaxRows || r.rem() < int(regCnt)*25 {
		return nil, nil, ErrHeader
	}
	regByID := make(map[uint32]uint32, regCnt)
	c.RegistryRows = make([]RegistryRow, regCnt)
	for i := uint32(0); i < regCnt; i++ {
		key, err := r.u64()
		if err != nil {
			return nil, nil, err
		}
		kind, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		first, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		last, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		flag, err := r.u8()
		if err != nil {
			return nil, nil, err
		}
		id, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		c.RegistryRows[i] = RegistryRow{Key: key, Kind: kind, FirstFrame: first, LastFrame: last, Flag: flag, BackingID: id}
		regByID[id] = kind
	}
	regEntries, regBackings, err := readV8Directory(data, r, dec, &decodedBudget)
	if err != nil {
		return nil, nil, err
	}
	for i := range c.RegistryRows {
		raw, ok := regBackings[c.RegistryRows[i].BackingID]
		if !ok {
			return nil, nil, fmt.Errorf("rec: missing registry backing %d", c.RegistryRows[i].BackingID)
		}
		pay, err := unwrapBasePayload(raw)
		if err != nil {
			return nil, nil, err
		}
		c.RegistryRows[i].Payload = pay
	}

	// Section 6: Timed blocks section.
	blockCnt, err := r.u64()
	if err != nil || blockCnt > MaxRows || r.rem() < int(blockCnt)*8 {
		return nil, nil, ErrHeader
	}
	c.Blocks = make([]Block, blockCnt)
	for i := uint64(0); i < blockCnt; i++ {
		bk, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		id, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		c.Blocks[i] = Block{BlockKey: bk, BackingID: id}
	}
	blkEntries, blkBackings, err := readV8Directory(data, r, dec, &decodedBudget)
	if err != nil {
		return nil, nil, err
	}
	totalRecords := 0
	for i := range c.Blocks {
		raw, ok := blkBackings[c.Blocks[i].BackingID]
		if !ok {
			return nil, nil, fmt.Errorf("rec: missing block backing %d", c.Blocks[i].BackingID)
		}
		first, last, streams, err := parseBlockPayload(raw, 0, &totalRecords)
		if err != nil {
			return nil, nil, err
		}
		c.Blocks[i].FirstFrame = first
		c.Blocks[i].LastFrame = last
		c.Blocks[i].Streams = streams
	}

	// Reconstruct the flat decompressed stream (registry BasePayloads in physical file order,
	// followed by BlockPayloads in physical file order) so format.Frame and cmd/coverage work
	// identically on both compressed (mode 1) and direct uncompressed (mode 0) V8 files.
	sort.Slice(regEntries, func(i, j int) bool { return regEntries[i].Offset < regEntries[j].Offset })
	sort.Slice(blkEntries, func(i, j int) bool { return blkEntries[i].Offset < blkEntries[j].Offset })

	var streamBuf []byte
	c.PreludeKinds = make([]uint32, 0, len(regEntries))
	for _, e := range regEntries {
		streamBuf = append(streamBuf, regBackings[e.ID]...)
		c.PreludeKinds = append(c.PreludeKinds, regByID[e.ID])
	}
	for _, e := range blkEntries {
		streamBuf = append(streamBuf, blkBackings[e.ID]...)
	}
	return c, streamBuf, nil
}

// decompressTrailerFrames inflates the zstd frames of a trailer-table
// container (V4/V7): the last 16 bytes hold the offset of a frame table
// (count, then compressed/uncompressed size pairs) followed by the
// version's trailer magic, which the caller has already matched.
func decompressTrailerFrames(raw []byte) ([]byte, error) {
	if len(raw) < 20 {
		return nil, ErrNotContainer
	}
	tableOff := binary.LittleEndian.Uint64(raw[len(raw)-16:])
	if tableOff > uint64(len(raw)-20) {
		return nil, ErrNotContainer
	}
	nFrames := binary.LittleEndian.Uint32(raw[tableOff:])
	if nFrames == 0 || nFrames > MaxRows || uint64(nFrames)*8 > uint64(len(raw)-16)-tableOff-4 {
		return nil, ErrNotContainer
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecodeAllCapLimit(true))
	if err != nil {
		return nil, err
	}
	defer dec.Close()

	var blob []byte
	p := int(tableOff) + 4
	fpos := 0
	for i := uint32(0); i < nFrames; i++ {
		csz := int(binary.LittleEndian.Uint32(raw[p:]))
		usz := int(binary.LittleEndian.Uint32(raw[p+4:]))
		p += 8
		if csz <= 0 || usz < 0 || usz > MaxDecodedBytes || fpos+csz > int(tableOff) || len(blob)+usz > MaxDecodedBytes {
			return nil, ErrHeader
		}
		part, err := dec.DecodeAll(raw[fpos:fpos+csz], make([]byte, 0, usz))
		if err != nil {
			return nil, err
		}
		blob = append(blob, part...)
		fpos += csz
	}
	return blob, nil
}

// readStreamTables parses the channel registry, the opening (baseline)
// payloads and the timed block payloads of a V4 or V7 container, and
// rebuilds the flat decompressed stream (registry BasePayloads in
// physical file order, followed by BlockPayloads in physical file order).
func readStreamTables(r *binReader, c *Container) ([]byte, error) {
	regCnt, err := r.u32()
	if err != nil || regCnt > MaxRows || r.rem() < int(regCnt)*29 {
		return nil, ErrHeader
	}
	c.RegistryRows = make([]RegistryRow, regCnt)
	regIdxByID := make(map[uint32]int, regCnt)
	for i := uint32(0); i < regCnt; i++ {
		key, err := r.u64()
		if err != nil {
			return nil, err
		}
		if _, err := r.u32(); err != nil { // 4-byte prefix
			return nil, err
		}
		kind, err := r.u32()
		if err != nil {
			return nil, err
		}
		first, err := r.u32()
		if err != nil {
			return nil, err
		}
		last, err := r.u32()
		if err != nil {
			return nil, err
		}
		flag, err := r.u8()
		if err != nil {
			return nil, err
		}
		id, err := r.u32()
		if err != nil {
			return nil, err
		}
		c.RegistryRows[i] = RegistryRow{Key: key, Kind: kind, FirstFrame: first, LastFrame: last, Flag: flag, BackingID: id}
		regIdxByID[id] = int(i)
	}
	nOpen, err := r.u32()
	if err != nil || nOpen > MaxRows {
		return nil, ErrHeader
	}
	var streamBuf []byte
	c.PreludeKinds = make([]uint32, 0, nOpen)
	for i := uint32(0); i < nOpen; i++ {
		sz, err := r.u32()
		if err != nil {
			return nil, err
		}
		st, err := r.u32()
		if err != nil {
			return nil, err
		}
		blk, err := r.bytes(int(sz))
		if err != nil {
			return nil, err
		}
		streamBuf = append(streamBuf, blk...)
		if idx, ok := regIdxByID[st]; ok {
			if pay, err := unwrapBasePayload(blk); err == nil {
				c.RegistryRows[idx].Payload = pay
			}
			c.PreludeKinds = append(c.PreludeKinds, c.RegistryRows[idx].Kind)
		} else {
			c.PreludeKinds = append(c.PreludeKinds, 0)
		}
	}
	nSegs, err := r.u64()
	if err != nil || nSegs > MaxRows {
		return nil, ErrHeader
	}
	c.Blocks = make([]Block, nSegs)
	blkIdxByID := make(map[uint32]int, nSegs)
	for i := uint64(0); i < nSegs; i++ {
		bk, err := r.u32()
		if err != nil {
			return nil, err
		}
		st, err := r.u32()
		if err != nil {
			return nil, err
		}
		c.Blocks[i] = Block{BlockKey: bk, BackingID: st}
		blkIdxByID[st] = int(i)
	}
	nSegBlobs, err := r.u32()
	if err != nil || nSegBlobs > MaxRows {
		return nil, ErrHeader
	}
	totalRecords := 0
	for i := uint32(0); i < nSegBlobs; i++ {
		sz, err := r.u32()
		if err != nil {
			return nil, err
		}
		blockID, err := r.u32()
		if err != nil {
			return nil, err
		}
		sblob, err := r.bytes(int(sz))
		if err != nil {
			return nil, err
		}
		streamBuf = append(streamBuf, sblob...)
		idx, ok := blkIdxByID[blockID]
		if !ok && int(i) < len(c.Blocks) && len(c.Blocks[i].Streams) == 0 {
			idx, ok = int(i), true
		}
		if ok {
			first, last, streams, err := parseBlockPayload(sblob, 4, &totalRecords)
			if err != nil {
				return nil, err
			}
			c.Blocks[idx].FirstFrame = first
			c.Blocks[idx].LastFrame = last
			c.Blocks[idx].Streams = streams
		}
	}
	return streamBuf, nil
}

func parseV7Container(raw []byte) (*Container, []byte, error) {
	blob, err := decompressTrailerFrames(raw)
	if err != nil {
		return nil, nil, err
	}
	r := &binReader{b: blob}
	c, err := readHeaderAndMeta(r)
	if err != nil {
		return nil, nil, err
	}
	if c.Version != 7 {
		return nil, nil, ErrNotContainer
	}
	histCnt, err := r.u32()
	if err != nil || histCnt > MaxRows || r.rem() < int(histCnt)*24 {
		return nil, nil, ErrHeader
	}
	if _, err := r.bytes(int(histCnt) * 24); err != nil {
		return nil, nil, err
	}
	histBlobCnt, err := r.u32()
	if err != nil || histBlobCnt > MaxRows {
		return nil, nil, ErrHeader
	}
	for i := uint32(0); i < histBlobCnt; i++ {
		hsz, err := r.u32()
		if err != nil {
			return nil, nil, err
		}
		if _, err := r.u32(); err != nil {
			return nil, nil, err
		}
		if _, err := r.bytes(int(hsz)); err != nil {
			return nil, nil, err
		}
	}
	streamBuf, err := readStreamTables(r, c)
	if err != nil {
		return nil, nil, err
	}
	return c, streamBuf, nil
}

// parseV4Container parses the Y6-era container: the trailer-table zstd
// framing and the stream tables match V7, but the header carries the
// (seconds, frame) time table described in readV4HeaderAndMeta and there
// is no history section — the channel registry follows the auxiliary
// table directly. The entity stream kind is 0x97324344, not the later
// EntityChannel hash; its name is not yet known.
func parseV4Container(raw []byte) (*Container, []byte, error) {
	blob, err := decompressTrailerFrames(raw)
	if err != nil {
		return nil, nil, err
	}
	r := &binReader{b: blob}
	c, err := readV4HeaderAndMeta(r)
	if err != nil {
		return nil, nil, err
	}
	streamBuf, err := readStreamTables(r, c)
	if err != nil {
		return nil, nil, err
	}
	return c, streamBuf, nil
}

// MergeStreams combines timed records across all blocks per channel Kind,
// stripping verified segment-boundary placeholders (empty records, segment-0
// exact opening duplicates, and prior-segment last-entry repeats keyed by full
// 13-byte stream identity) and sorting by Frame when a channel spans multiple
// stream keys.
func (c *Container) MergeStreams() map[uint32][]Record {
	if c == nil {
		return nil
	}
	type streamID struct {
		kind uint32
		key  uint64
		flag byte
	}
	openings := make(map[streamID][]byte, len(c.RegistryRows))
	for _, rr := range c.RegistryRows {
		openings[streamID{kind: rr.Kind, key: rr.Key, flag: rr.Flag}] = rr.Payload
	}
	merged := make(map[uint32][]Record)
	lastByID := make(map[streamID]Record)
	keysByKind := make(map[uint32]map[streamID]bool)

	for bIdx, bl := range c.Blocks {
		for _, st := range bl.Streams {
			sid := streamID{kind: st.Kind, key: st.Key, flag: st.Flag}
			recs := st.Records
			if len(recs) > 0 {
				rawLast := recs[len(recs)-1]
				first := recs[0]
				prev, hasPrev := lastByID[sid]
				isPlaceholder := len(first.Data) == 0 ||
					(bIdx == 0 && first.Frame == c.FirstFrame && bytes.Equal(openings[sid], first.Data)) ||
					(bIdx > 0 && hasPrev && prev.Frame == first.Frame && bytes.Equal(prev.Data, first.Data))
				if isPlaceholder {
					recs = recs[1:]
				}
				lastByID[sid] = rawLast
			}
			if bIdx == len(c.Blocks)-1 && len(recs) > 0 && len(recs[len(recs)-1].Data) == 0 {
				recs = recs[:len(recs)-1]
			}
			if keysByKind[st.Kind] == nil {
				keysByKind[st.Kind] = map[streamID]bool{}
			}
			keysByKind[st.Kind][sid] = true
			merged[st.Kind] = append(merged[st.Kind], recs...)
		}
	}
	for kind, sids := range keysByKind {
		if len(sids) > 1 {
			sort.SliceStable(merged[kind], func(i, j int) bool {
				return merged[kind][i].Frame < merged[kind][j].Frame
			})
		}
	}
	return merged
}
