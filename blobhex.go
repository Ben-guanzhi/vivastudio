package main

// blobhex.go — the BLOB viewer's hex dump. The grid's text form of a BLOB is
// only "<blob N bytes>", so the viewer reads the raw bytes kept alongside
// the result (resultView.Blobs) and renders a classic 16-column dump:
// offset, the hex bytes, and the printable ASCII on the right.

import (
	"fmt"
	"strings"
)

// hexDump renders data as a hex dump: 16 bytes per line, with the offset in
// hex, pairs of hex digits, and an ASCII column where a non-printable byte
// reads as a dot. The trailing newline is omitted.
func hexDump(data []byte) string {
	var b strings.Builder
	const width = 16
	for start := 0; start < len(data); start += width {
		end := start + width
		if end > len(data) {
			end = len(data)
		}
		fmt.Fprintf(&b, "%08x  ", start)
		for i := start; i < start+width; i++ {
			if i < end {
				fmt.Fprintf(&b, "%02x ", data[i])
			} else {
				b.WriteString("   ")
			}
			if i%2 == 1 { // a little extra space between groups of eight
				b.WriteByte(' ')
			}
		}
		b.WriteString(" |")
		for i := start; i < end; i++ {
			c := data[i]
			if c < 0x20 || c > 0x7e {
				c = '.'
			}
			b.WriteByte(c)
		}
		b.WriteString("|")
		if end < len(data) {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// blobAt returns the raw bytes of a BLOB cell, keyed the way viewOf stores
// them. The second result is false when the cell was not a BLOB.
func blobAt(view *resultView, row, column int) ([]byte, bool) {
	if view == nil || view.Blobs == nil || row < 0 || column < 0 {
		return nil, false
	}
	b, ok := view.Blobs[row*1000+column]
	return b, ok
}

// blobHexOrText renders a cell for the viewer: a real hex dump when the raw
// bytes were kept, or an honest note when only the grid's text form exists
// (a result from a streamed path that has no byte buffer, for instance).
func blobHexOrText(view *resultView, row, column int, text string) (string, bool) {
	if b, ok := blobAt(view, row, column); ok {
		header := fmt.Sprintf(tr("%d 字节"), len(b)) + "\n"
		return header + hexDump(b), true
	}
	return text, false
}
