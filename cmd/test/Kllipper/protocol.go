package klipper

import (
	"fmt"
	"io"
)

const (
	// MsgMin is the minimum valid Klipper frame length (len + seq + crc16 + sync).
	MsgMin = 5
	// MsgMax is the maximum valid Klipper frame length.
	MsgMax = 64
	// MaxPayload is the maximum payload size inside a single Klipper frame.
	MaxPayload = MsgMax - MsgMin // 59 bytes
	// MsgDest is the fixed destination flag in the sequence byte.
	MsgDest byte = 0x10
	// MsgSeqMask masks the 4-bit sequence number in the sequence byte.
	MsgSeqMask byte = 0x0f
	// MsgSync is the trailing frame synchronization delimiter byte.
	MsgSync byte = 0x7e

	// CmdIdentifyID is the fixed protocol command ID for "identify".
	CmdIdentifyID int32 = 1
	// RespIdentifyID is the fixed protocol response ID for "identify_response".
	RespIdentifyID int32 = 0

	// DefaultIdentifyChunkSize is the number of dictionary bytes requested per identify call.
	DefaultIdentifyChunkSize = 40
	// DefaultBaudRate is the standard Klipper serial baud rate.
	DefaultBaudRate = 250000

	maxRxBufferSize = 4096
)

// CRC16 computes the Klipper CRC16-CCITT checksum (polynomial 0x8408, init 0xffff).
func CRC16(data []byte) uint16 {
	crc := uint16(0xffff)
	for _, b := range data {
		b ^= byte(crc)
		b ^= (b & 0x0f) << 4
		crc = (uint16(b)<<8 | crc>>8) ^ uint16(b>>4) ^ uint16(b)<<3
	}
	return crc
}

// AppendVLQ appends a Klipper signed Variable-Length Quantity (VLQ) to dst.
func AppendVLQ(dst []byte, v int64) []byte {
	if v >= 0xc000000 || v < -0x4000000 {
		dst = append(dst, byte((v>>28)&0x7f|0x80))
	}
	if v >= 0x180000 || v < -0x80000 {
		dst = append(dst, byte((v>>21)&0x7f|0x80))
	}
	if v >= 0x3000 || v < -0x1000 {
		dst = append(dst, byte((v>>14)&0x7f|0x80))
	}
	if v >= 0x60 || v < -0x20 {
		dst = append(dst, byte((v>>7)&0x7f|0x80))
	}
	return append(dst, byte(v&0x7f))
}

// EncodeVLQ encodes a signed integer into Klipper VLQ wire format.
func EncodeVLQ(v int64) []byte {
	return AppendVLQ(make([]byte, 0, 5), v)
}

// DecodeVLQ decodes a Klipper VLQ integer from data starting at *pos,
// advancing *pos past the decoded bytes.
func DecodeVLQ(data []byte, pos *int) (int32, error) {
	if *pos >= len(data) {
		return 0, io.ErrUnexpectedEOF
	}
	c := data[*pos]
	*pos++
	v := int32(c & 0x7f)
	if c&0x60 == 0x60 {
		v |= -0x20
	}
	// A 32-bit VLQ is at most 5 bytes total (1 initial + 4 continuation bytes).
	for i := 0; c&0x80 != 0; i++ {
		if i >= 4 {
			return 0, fmt.Errorf("klipper: VLQ exceeds 5 bytes")
		}
		if *pos >= len(data) {
			return 0, io.ErrUnexpectedEOF
		}
		c = data[*pos]
		*pos++
		v = (v << 7) | int32(c&0x7f)
	}
	return v, nil
}

// Frame represents a validated Klipper wire-level frame.
type Frame struct {
	Seq     byte
	Payload []byte
}

// IsAck reports whether this frame is an empty ACK/NAK frame.
func (f Frame) IsAck() bool {
	return len(f.Payload) == 0
}

// EncodeFrame wraps payload and 4-bit sequence number into a complete wire frame
// with length, destination/seq byte, CRC16, and trailing sync byte.
func EncodeFrame(seq byte, payload []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return nil, fmt.Errorf("%w: %d > %d", ErrMessageTooLarge, len(payload), MaxPayload)
	}
	frameLen := len(payload) + MsgMin
	pkt := make([]byte, frameLen)
	pkt[0] = byte(frameLen)
	pkt[1] = MsgDest | (seq & MsgSeqMask)
	copy(pkt[2:], payload)
	crc := CRC16(pkt[:frameLen-3])
	pkt[frameLen-3] = byte(crc >> 8)
	pkt[frameLen-2] = byte(crc)
	pkt[frameLen-1] = MsgSync
	return pkt, nil
}

// FrameDecoder extracts validated Klipper frames from a byte stream,
// automatically recovering from noise, corruption, or partial reads.
type FrameDecoder struct {
	buf []byte
}

// Feed appends incoming bytes to the decoder buffer.
func (d *FrameDecoder) Feed(data []byte) {
	if len(data) == 0 {
		return
	}
	d.buf = append(d.buf, data...)
}

// Reset clears the internal receive buffer.
func (d *FrameDecoder) Reset() {
	d.buf = d.buf[:0]
}

// Next extracts the next valid frame from the buffer.
// Returns (frame, true) if a complete valid frame was extracted, or (Frame{}, false) if more bytes are needed.
func (d *FrameDecoder) Next() (Frame, bool) {
	for len(d.buf) >= MsgMin {
		n := int(d.buf[0])
		if n < MsgMin || n > MsgMax || d.buf[1]&^MsgSeqMask != MsgDest {
			d.buf = d.buf[1:]
			continue
		}
		if len(d.buf) < n {
			// Guard against pathological buffer growth if garbage keeps arriving.
			if len(d.buf) > maxRxBufferSize {
				d.buf = d.buf[len(d.buf)-MsgMax:]
			}
			return Frame{}, false
		}
		if d.buf[n-1] != MsgSync {
			d.buf = d.buf[1:]
			continue
		}
		gotCRC := uint16(d.buf[n-3])<<8 | uint16(d.buf[n-2])
		if gotCRC != CRC16(d.buf[:n-3]) {
			d.buf = d.buf[1:]
			continue
		}

		seq := d.buf[1] & MsgSeqMask
		var payload []byte
		if n > MsgMin {
			payload = make([]byte, n-MsgMin)
			copy(payload, d.buf[2:n-3])
		}
		// Shift remaining bytes to front to avoid unbounded backing-array growth.
		rem := copy(d.buf, d.buf[n:])
		d.buf = d.buf[:rem]
		return Frame{Seq: seq, Payload: payload}, true
	}
	// If we have 2..4 bytes whose header is already invalid, drop the leading invalid byte(s).
	for len(d.buf) > 0 {
		n := int(d.buf[0])
		if n < MsgMin || n > MsgMax {
			d.buf = d.buf[1:]
			continue
		}
		if len(d.buf) >= 2 && d.buf[1]&^MsgSeqMask != MsgDest {
			d.buf = d.buf[1:]
			continue
		}
		break
	}
	return Frame{}, false
}
