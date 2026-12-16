package web

import (
	"bytes"
	"encoding/binary"
	"io"
	"log/slog"
)

const (
	telnetIAC  byte = 0xFF
	telnetSE   byte = 0xF0
	telnetSB   byte = 0xFA
	telnetWILL byte = 0xFB
	telnetWONT byte = 0xFC
	telnetDO   byte = 0xFD
	telnetDONT byte = 0xFE

	telnetOptBinary     byte = 0x00
	telnetOptEcho       byte = 0x01
	telnetOptSGA        byte = 0x03
	telnetOptTimingMark byte = 0x06
	telnetOptNAWS       byte = 0x1F

	maxSubnegBytes = 256
	nawsPayloadLen = 4
)

// telnetInitNegotiation is the standard BBS server-initiated Telnet negotiation sequence
// (RFC 854/856/857/858/1073): disable local echo, character-at-a-time SGA, request NAWS,
// and enable bidirectional 8-bit binary transmission.
var telnetInitNegotiation = []byte{
	telnetIAC, telnetWILL, telnetOptEcho,
	telnetIAC, telnetWILL, telnetOptSGA,
	telnetIAC, telnetDO, telnetOptNAWS,
	telnetIAC, telnetWILL, telnetOptBinary,
	telnetIAC, telnetDO, telnetOptBinary,
}

type iacState int

const (
	iacStateUnknown iacState = iota
	iacStateGround
	iacStateIAC
	iacStateNegotiate
	iacStateSB
	iacStateSBData
	iacStateSBIAC
)

type iacFilterOption func(*telnetIACFilter)

func withIACLogger(logger *slog.Logger) iacFilterOption {
	return func(f *telnetIACFilter) {
		if logger != nil {
			f.logger = logger
		}
	}
}

func withIACResize(fn func(rows, cols int) error) iacFilterOption {
	return func(f *telnetIACFilter) {
		f.onResize = fn
	}
}

func withIACReply(fn func([]byte)) iacFilterOption {
	return func(f *telnetIACFilter) {
		f.onReply = fn
	}
}

func withIACNormalizeCRNUL(enabled bool) iacFilterOption {
	return func(f *telnetIACFilter) {
		f.normalizeCRNUL = enabled
	}
}

// telnetIACFilter is a bounded, streaming RFC 854/855/860/1073 IAC parser.
// It is not safe for concurrent use; callers must serialize Process calls.
type telnetIACFilter struct {
	state          iacState
	pendingCmd     byte
	subnegOpt      byte
	subnegBuf      []byte
	normalizeCRNUL bool
	prevCR         bool
	logger         *slog.Logger
	onResize       func(rows, cols int) error
	onReply        func([]byte)
}

func newTelnetIACFilter(opts ...iacFilterOption) *telnetIACFilter {
	f := &telnetIACFilter{
		state:  iacStateGround,
		logger: slog.New(slog.DiscardHandler),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(f)
		}
	}
	return f
}

// Process strips Telnet IAC control sequences from p and returns clean terminal input bytes.
// When in ground state with no IAC byte (and no NUL byte needing CR-NUL normalization), p is
// returned directly without allocation.
func (f *telnetIACFilter) Process(p []byte) []byte {
	if len(p) == 0 {
		return nil
	}
	if f.state == iacStateGround && bytes.IndexByte(p, telnetIAC) == -1 {
		if !f.normalizeCRNUL {
			return p
		}
		if (!f.prevCR || p[0] != 0x00) && bytes.IndexByte(p, 0x00) == -1 {
			f.prevCR = p[len(p)-1] == '\r'
			return p
		}
	}

	out := make([]byte, 0, len(p))
	for _, b := range p {
		out = f.consumeByte(b, out)
	}
	return out
}

func (f *telnetIACFilter) appendDataByte(b byte, out []byte) []byte {
	if f.normalizeCRNUL {
		if f.prevCR && b == 0x00 {
			f.prevCR = false
			return out
		}
		f.prevCR = b == '\r'
	}
	return append(out, b)
}

func (f *telnetIACFilter) consumeByte(b byte, out []byte) []byte {
	switch f.state {
	case iacStateGround:
		if b == telnetIAC {
			f.state = iacStateIAC
			return out
		}
		return f.appendDataByte(b, out)
	case iacStateIAC:
		return f.consumeIAC(b, out)
	case iacStateNegotiate:
		f.consumeNegotiate(b)
	case iacStateSB:
		f.subnegOpt = b
		f.subnegBuf = f.subnegBuf[:0]
		f.state = iacStateSBData
	case iacStateSBData:
		if b == telnetIAC {
			f.state = iacStateSBIAC
			return out
		}
		f.appendSubneg(b)
	case iacStateSBIAC:
		f.consumeSBIAC(b)
	case iacStateUnknown:
		f.state = iacStateGround
		return f.consumeByte(b, out)
	}
	return out
}

func (f *telnetIACFilter) consumeIAC(b byte, out []byte) []byte {
	switch b {
	case telnetIAC:
		f.state = iacStateGround
		return f.appendDataByte(telnetIAC, out)
	case telnetWILL, telnetWONT, telnetDO, telnetDONT:
		f.pendingCmd = b
		f.state = iacStateNegotiate
	case telnetSB:
		f.state = iacStateSB
	default:
		// Two-byte commands (SE, NOP, DM, BRK, IP, AO, AYT, EC, EL, GA, etc.) are consumed.
		f.state = iacStateGround
	}
	return out
}

func (f *telnetIACFilter) consumeNegotiate(opt byte) {
	if f.pendingCmd == telnetDO && opt == telnetOptTimingMark && f.onReply != nil {
		f.onReply([]byte{telnetIAC, telnetWONT, telnetOptTimingMark})
	}
	f.pendingCmd = 0
	f.state = iacStateGround
}

func (f *telnetIACFilter) consumeSBIAC(b byte) {
	switch b {
	case telnetIAC:
		f.state = iacStateSBData
		f.appendSubneg(telnetIAC)
	case telnetSE:
		f.finishSubneg()
		f.resetSubneg()
	default:
		// Malformed subnegotiation; abort cleanly back to ground state.
		f.logger.Debug("dropping malformed telnet subnegotiation", "option", f.subnegOpt, "byte", b)
		f.resetSubneg()
	}
}

func (f *telnetIACFilter) appendSubneg(b byte) {
	if len(f.subnegBuf) >= maxSubnegBytes {
		f.logger.Debug("dropping oversized telnet subnegotiation", "option", f.subnegOpt, "limit", maxSubnegBytes)
		f.resetSubneg()
		return
	}
	f.subnegBuf = append(f.subnegBuf, b)
}

func (f *telnetIACFilter) finishSubneg() {
	if f.subnegOpt != telnetOptNAWS || len(f.subnegBuf) != nawsPayloadLen || f.onResize == nil {
		return
	}
	cols := int(binary.BigEndian.Uint16(f.subnegBuf[0:2]))
	rows := int(binary.BigEndian.Uint16(f.subnegBuf[2:4]))
	if err := f.onResize(rows, cols); err != nil {
		f.logger.Debug("ignoring invalid telnet NAWS resize", "cols", cols, "rows", rows, "err", err)
	}
}

func (f *telnetIACFilter) resetSubneg() {
	f.subnegOpt = 0
	f.subnegBuf = f.subnegBuf[:0]
	f.state = iacStateGround
}

// telnetEscapeWriter escapes literal 0xFF bytes as 0xFF 0xFF per RFC 854 so terminal data
// streams are never misinterpreted as Telnet IAC commands.
type telnetEscapeWriter struct {
	w io.Writer
}

func newTelnetEscapeWriter(w io.Writer) *telnetEscapeWriter {
	return &telnetEscapeWriter{w: w}
}

func (w *telnetEscapeWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if bytes.IndexByte(p, telnetIAC) == -1 {
		return w.w.Write(p)
	}
	buf := make([]byte, 0, len(p)+bytes.Count(p, []byte{telnetIAC}))
	for _, b := range p {
		buf = append(buf, b)
		if b == telnetIAC {
			buf = append(buf, telnetIAC)
		}
	}
	if _, err := w.w.Write(buf); err != nil {
		return 0, err
	}
	return len(p), nil
}
