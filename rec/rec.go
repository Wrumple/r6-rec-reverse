// Package rec opens a Rainbow Six Siege .rec replay: it reads the plain-text
// "dissect" header and returns the decompressed binary stream.
//
// The decompression and header logic is adapted from r6-dissect by redraskal
// (MIT, see LICENSE-r6-dissect in this directory).
//
// Two layouts exist:
//   - chunked (Y8S4+): the file starts with the "dissect" header in clear,
//     followed by several zstd frames; Data is the concatenation of the frames.
//   - single stream (older): the whole file is one zstd stream whose start is
//     the header; Data is what follows the header.
//
// In both cases Data[0] is the first byte of the prelude described in
// docs/FORMAT.md.
package rec

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
)

var (
	zstdMagic    = []byte{0x28, 0xB5, 0x2F, 0xFD}
	dissectMagic = []byte("diss")
	strSep       = []byte{0, 0, 0, 0, 0, 0, 0}

	// ErrInvalidFile means the input is neither a chunked nor a zstd replay.
	ErrInvalidFile = errors.New("rec: not a .rec replay")
	// ErrHeader means the text header could not be read.
	ErrHeader = errors.New("rec: malformed header")
)

// Pair is one key/value of the text header, in file order.
type Pair struct{ Key, Value string }

// Header is the plain-text header. Keys repeat once per player
// ("playerid", "playername", "team", …), so it is kept as an ordered list.
type Header struct {
	Pairs []Pair
}

// Get returns the first value of key, or "".
func (h Header) Get(key string) string {
	for _, p := range h.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

// GameVersion returns the "version" key (e.g. "Y11S1_Alpha03").
func (h Header) GameVersion() string { return h.Get("version") }

// Replay is a decoded .rec file.
type Replay struct {
	Header    Header
	Data      []byte     // decompressed stream, starting at the prelude
	Chunked   bool       // true for the Y8S4+ chunked layout
	Container *Container // exact V4/V7/V8 container metadata, Frame Time Table and stream tables (nil on legacy fallback)
	// ContainerErr is the error DecodeContainer returned when this file
	// carried a container magic but did not parse as a container, and the
	// legacy path below was used instead. It is nil when the container
	// parsed, and for plain legacy files (ErrNotContainer). A non-nil
	// ContainerErr on a file that should be a V4/V7/V8 container means the
	// container is corrupt or its layout has drifted: the replay still
	// reads, but without the Frame Time Table and stream tables.
	ContainerErr error
}

// Open reads and decodes the .rec file at path.
func Open(path string) (*Replay, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Decode(f)
}

// Decode reads a whole replay from in.
func Decode(in io.Reader) (*Replay, error) {
	br := bufio.NewReader(in)
	magic, err := br.Peek(4)
	if err != nil {
		return nil, err
	}
	var containerErr error
	switch {
	case bytes.Equal(magic, dissectMagic):
		raw, err := io.ReadAll(br)
		if err != nil {
			return nil, err
		}
		if c, data, err := DecodeContainer(raw); err == nil {
			return &Replay{Header: c.Header, Data: data, Chunked: true, Container: c}, nil
		} else if !errors.Is(err, ErrNotContainer) {
			containerErr = err
		}
		h, off, err := readHeader(raw)
		if err != nil {
			return nil, err
		}
		data, err := decompressFrames(raw[off:])
		if err != nil {
			return nil, err
		}
		return &Replay{Header: h, Data: data, Chunked: true, ContainerErr: containerErr}, nil
	case bytes.Equal(magic, zstdMagic):
		raw, err := io.ReadAll(br)
		if err != nil {
			return nil, err
		}
		if c, data, err := DecodeContainer(raw); err == nil {
			return &Replay{Header: c.Header, Data: data, Chunked: false, Container: c}, nil
		} else if !errors.Is(err, ErrNotContainer) {
			containerErr = err
		}
		dec, err := zstd.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		defer dec.Close()
		decompressed, err := io.ReadAll(dec)
		if err != nil && !(len(decompressed) > 0 && errors.Is(err, zstd.ErrMagicMismatch)) {
			return nil, err
		}
		h, off, err := readHeader(decompressed)
		if err != nil {
			return nil, err
		}
		return &Replay{Header: h, Data: decompressed[off:], ContainerErr: containerErr}, nil
	}
	return nil, ErrInvalidFile
}

// readHeader parses the "dissect" header at the start of b and returns it with
// the offset of the first byte after it.
func readHeader(b []byte) (Header, int, error) {
	if len(b) < 7 || string(b[:7]) != "dissect" {
		return Header{}, 0, ErrInvalidFile
	}
	off := 7
	// Skip the versioning area: up to the end of the second run of 7 zero bytes.
	zeros, runs := 0, 0
	for runs != 2 {
		if off >= len(b) {
			return Header{}, 0, ErrHeader
		}
		c := b[off]
		off++
		if c == 0 {
			if zeros != 6 {
				zeros++
			} else {
				zeros = 0
				runs++
			}
		} else if zeros > 0 {
			zeros = 0
		}
	}
	readString := func() (string, bool) {
		if off+8 > len(b) {
			return "", false
		}
		n := int(b[off])
		if !bytes.Equal(b[off+1:off+8], strSep) || off+8+n > len(b) {
			return "", false
		}
		s := string(b[off+8 : off+8+n])
		off += 8 + n
		return s, true
	}
	var h Header
	// The header ends with the "teamscore1" key.
	for {
		k, ok := readString()
		if !ok {
			return h, 0, ErrHeader
		}
		v, ok := readString()
		if !ok {
			return h, 0, ErrHeader
		}
		h.Pairs = append(h.Pairs, Pair{k, v})
		if k == "teamscore1" {
			return h, off, nil
		}
	}
}

// countingReader counts the bytes the zstd decoder pulls from the input.
type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// decompressFrames decodes every zstd frame found in b and concatenates them.
func decompressFrames(b []byte) ([]byte, error) {
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	var out []byte
	off := 0
	for {
		k := bytes.Index(b[off:], zstdMagic)
		if k < 0 {
			return out, nil
		}
		start := off + k
		cr := &countingReader{r: bytes.NewReader(b[start:])}
		if err := dec.Reset(cr); err != nil {
			return nil, err
		}
		part, err := io.ReadAll(dec)
		if err != nil && !(len(part) > 0 && errors.Is(err, zstd.ErrMagicMismatch)) {
			return nil, err
		}
		out = append(out, part...)
		// cr reads from b[start:], so cr.n already includes the 4-byte zstdMagic.
		// When ErrMagicMismatch fires after decoding a frame, the decoder has
		// already read up to 4 trailing bytes checking for a concatenated frame,
		// so back up by len(zstdMagic) to avoid skipping a nearby next frame.
		advance := cr.n
		if errors.Is(err, zstd.ErrMagicMismatch) && advance > len(zstdMagic) {
			advance -= len(zstdMagic)
		}
		if advance < len(zstdMagic) {
			advance = len(zstdMagic)
		}
		off = start + advance
		if off >= len(b) {
			return out, nil
		}
	}
}
