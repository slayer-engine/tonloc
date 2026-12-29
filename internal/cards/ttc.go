package cards

import (
	"encoding/binary"
	"fmt"
	"io"

	"golang.org/x/image/font/sfnt"
)

// member is one font of a collection, as a font file of its own. The sfnt
// package opens collections only up to a couple of hundred fonts, and
// Iosevka's is larger.
//
// A font in a collection is a directory of tables at an offset, and the
// tables are shared; alone, it is the same directory with the tables
// behind it.
func member(src io.ReaderAt, n int) ([]byte, error) {
	at := make([]byte, 4)
	if _, err := src.ReadAt(at, int64(12+4*n)); err != nil {
		return nil, err
	}
	start := int64(binary.BigEndian.Uint32(at))
	head := make([]byte, 12)
	if _, err := src.ReadAt(head, start); err != nil {
		return nil, err
	}
	count := int(binary.BigEndian.Uint16(head[4:]))
	dir := make([]byte, 16*count)
	if _, err := src.ReadAt(dir, start+12); err != nil {
		return nil, err
	}
	out := append(head, dir...)
	for i := range count {
		entry := out[12+16*i : 12+16*i+16]
		from := int64(binary.BigEndian.Uint32(entry[8:]))
		size := int(binary.BigEndian.Uint32(entry[12:]))
		if size > 64<<20 || len(out) > 128<<20 {
			return nil, fmt.Errorf("font table too large")
		}
		binary.BigEndian.PutUint32(entry[8:], uint32(len(out)))
		table := make([]byte, (size+3)/4*4)
		if _, err := src.ReadAt(table[:size], from); err != nil {
			return nil, err
		}
		out = append(out, table...)
	}
	return out, nil
}

// members is how many fonts a collection has.
func members(src io.ReaderAt) (int, error) {
	head := make([]byte, 12)
	if _, err := src.ReadAt(head, 0); err != nil {
		return 0, err
	}
	if string(head[:4]) != "ttcf" {
		return 0, fmt.Errorf("not a font collection")
	}
	return int(binary.BigEndian.Uint32(head[8:])), nil
}

// fullName is a font's whole name, or nothing when it does not say.
func fullName(f *sfnt.Font) string {
	name, err := f.Name(nil, sfnt.NameIDFull)
	if err != nil {
		return ""
	}
	return name
}
