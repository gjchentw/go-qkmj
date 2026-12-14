package web

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"
)

type resizeCall struct {
	rows int
	cols int
}

func TestTelnetIACFilter_Process(t *testing.T) {
	t.Parallel()

	errBadSize := errors.New("size out of range")

	tests := []struct {
		name        string
		chunks      [][]byte
		resizeErr   error
		wantOut     []byte
		wantResizes []resizeCall
		wantReplies [][]byte
	}{
		{
			name:    "plain ASCII and UTF-8 pass through unchanged",
			chunks:  [][]byte{[]byte("hello 一萬紅中")},
			wantOut: []byte("hello 一萬紅中"),
		},
		{
			name: "waterball init NAWS and TTYPE filtered with resize",
			chunks: [][]byte{
				{
					0xFF, 0xFB, 0x1F, // IAC WILL NAWS
					0xFF, 0xFA, 0x1F, 0x00, 0x50, 0x00, 0x18, 0xFF, 0xF0, // IAC SB NAWS 80x24 IAC SE
					0xFF, 0xFB, 0x18, // IAC WILL TTYPE
					'a', 'b', 'c',
				},
			},
			wantOut:     []byte("abc"),
			wantResizes: []resizeCall{{rows: 24, cols: 80}},
		},
		{
			name: "IAC sequences split across frames",
			chunks: [][]byte{
				{0xFF, 0xFA, 0x1F, 0x00, 0x50},
				{0x00, 0x18, 0xFF, 0xF0},
				{0xFF, 0xFD},
				{0x06, 'x'},
			},
			wantOut:     []byte("x"),
			wantResizes: []resizeCall{{rows: 24, cols: 80}},
			wantReplies: [][]byte{{0xFF, 0xFC, 0x06}},
		},
		{
			name: "escaped IAC IAC in normal stream",
			chunks: [][]byte{
				{'a', 0xFF, 0xFF, 'b'},
			},
			wantOut: []byte{'a', 0xFF, 'b'},
		},
		{
			name: "escaped IAC IAC inside NAWS subnegotiation",
			chunks: [][]byte{
				{0xFF, 0xFA, 0x1F, 0x00, 0xFF, 0xFF, 0x00, 0x18, 0xFF, 0xF0},
			},
			wantResizes: []resizeCall{{rows: 24, cols: 255}},
		},
		{
			name: "WILL WONT DO DONT and two-byte commands stripped",
			chunks: [][]byte{
				{
					0xFF, 0xF1, // IAC NOP
					0xFF, 0xF6, // IAC AYT
					0xFF, 0xFC, 0x01, // IAC WONT ECHO
					0xFF, 0xFE, 0x03, // IAC DONT SGA
					0xFF, 0xFB, 0x01, // IAC WILL ECHO
					0xFF, 0xFD, 0x1F, // IAC DO NAWS
					'z',
				},
			},
			wantOut: []byte("z"),
		},
		{
			name: "timing mark DO triggers WONT reply",
			chunks: [][]byte{
				{0xFF, 0xFD, 0x06},
			},
			wantReplies: [][]byte{{0xFF, 0xFC, 0x06}},
		},
		{
			name: "invalid NAWS dimensions do not break stream",
			chunks: [][]byte{
				{0xFF, 0xFA, 0x1F, 0x00, 0x00, 0x00, 0x00, 0xFF, 0xF0, 'o', 'k'},
			},
			resizeErr:   errBadSize,
			wantOut:     []byte("ok"),
			wantResizes: []resizeCall{{rows: 0, cols: 0}},
		},
		{
			name: "oversized unterminated subnegotiation dropped and reset",
			chunks: func() [][]byte {
				buf := make([]byte, 0, maxSubnegBytes+20)
				buf = append(buf, 0xFF, 0xFA, 0x18) // IAC SB TTYPE
				buf = append(buf, bytes.Repeat([]byte{'A'}, maxSubnegBytes+1)...)
				buf = append(buf, 'o', 'k')
				return [][]byte{buf}
			}(),
			wantOut: []byte("ok"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var (
				gotOut     []byte
				gotResizes []resizeCall
				gotReplies [][]byte
			)
			f := newTelnetIACFilter(
				withIACLogger(slog.New(slog.DiscardHandler)),
				withIACResize(func(rows, cols int) error {
					gotResizes = append(gotResizes, resizeCall{rows: rows, cols: cols})
					return tc.resizeErr
				}),
				withIACReply(func(b []byte) {
					gotReplies = append(gotReplies, bytes.Clone(b))
				}),
			)

			for _, chunk := range tc.chunks {
				gotOut = append(gotOut, f.Process(chunk)...)
			}

			if !bytes.Equal(gotOut, tc.wantOut) {
				t.Fatalf("output = %x (%q), want %x (%q)", gotOut, gotOut, tc.wantOut, tc.wantOut)
			}
			if len(gotResizes) != len(tc.wantResizes) {
				t.Fatalf("resizes = %v, want %v", gotResizes, tc.wantResizes)
			}
			for i := range tc.wantResizes {
				if gotResizes[i] != tc.wantResizes[i] {
					t.Fatalf("resize[%d] = %v, want %v", i, gotResizes[i], tc.wantResizes[i])
				}
			}
			if len(gotReplies) != len(tc.wantReplies) {
				t.Fatalf("replies = %x, want %x", gotReplies, tc.wantReplies)
			}
			for i := range tc.wantReplies {
				if !bytes.Equal(gotReplies[i], tc.wantReplies[i]) {
					t.Fatalf("reply[%d] = %x, want %x", i, gotReplies[i], tc.wantReplies[i])
				}
			}
		})
	}
}
