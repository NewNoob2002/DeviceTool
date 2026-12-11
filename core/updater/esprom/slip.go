package esprom

import "bytes"

const (
	slipEnd    = 0xc0
	slipEscape = 0xdb
	maxFrame   = 8 + 65535
)

func EncodeSLIP(payload []byte) []byte {
	escapes := 0
	for i := 0; i < len(payload); {
		idxEnd := bytes.IndexByte(payload[i:], slipEnd)
		idxEsc := bytes.IndexByte(payload[i:], slipEscape)
		rel := idxEnd
		if idxEsc >= 0 && (rel < 0 || idxEsc < rel) {
			rel = idxEsc
		}
		if rel < 0 {
			break
		}
		escapes++
		i += rel + 1
	}
	frame := make([]byte, len(payload)+escapes+2)
	frame[0] = slipEnd
	dst := 1
	if escapes == 0 {
		dst += copy(frame[dst:], payload)
		frame[dst] = slipEnd
		return frame
	}
	for i := 0; i < len(payload); {
		idxEnd := bytes.IndexByte(payload[i:], slipEnd)
		idxEsc := bytes.IndexByte(payload[i:], slipEscape)
		rel := idxEnd
		if idxEsc >= 0 && (rel < 0 || idxEsc < rel) {
			rel = idxEsc
		}
		if rel < 0 {
			dst += copy(frame[dst:], payload[i:])
			break
		}
		dst += copy(frame[dst:], payload[i:i+rel])
		frame[dst] = slipEscape
		if payload[i+rel] == slipEnd {
			frame[dst+1] = 0xdc
		} else {
			frame[dst+1] = 0xdd
		}
		dst += 2
		i += rel + 1
	}
	frame[dst] = slipEnd
	return frame
}

// SLIPDecoder 接收任意分片，并在下一帧边界恢复无效或过长的帧。
type SLIPDecoder struct {
	frame   []byte
	inFrame bool
	escaped bool
}

func (d *SLIPDecoder) Feed(data []byte) [][]byte {
	var frames [][]byte
	for i := 0; i < len(data); {
		if !d.inFrame {
			rel := bytes.IndexByte(data[i:], slipEnd)
			if rel < 0 {
				return frames
			}
			d.frame, d.inFrame, d.escaped = nil, true, false
			i += rel + 1
			continue
		}
		if d.escaped {
			b := data[i]
			i++
			if b == slipEnd {
				d.frame, d.inFrame, d.escaped = nil, true, false
				continue
			}
			d.escaped = false
			switch b {
			case 0xdc:
				b = slipEnd
			case 0xdd:
				b = slipEscape
			default:
				d.frame, d.inFrame = nil, false
				continue
			}
			if len(d.frame) == maxFrame {
				d.frame, d.inFrame = nil, false
				continue
			}
			d.frame = append(d.frame, b)
			continue
		}
		idxEnd := bytes.IndexByte(data[i:], slipEnd)
		idxEsc := bytes.IndexByte(data[i:], slipEscape)
		rel := idxEnd
		if idxEsc >= 0 && (rel < 0 || idxEsc < rel) {
			rel = idxEsc
		}
		if rel < 0 {
			chunk := data[i:]
			if len(d.frame)+len(chunk) > maxFrame {
				d.frame, d.inFrame = nil, false
				return frames
			}
			if d.frame == nil {
				d.frame = make([]byte, 0, len(chunk))
			}
			d.frame = append(d.frame, chunk...)
			return frames
		}
		if rel > 0 {
			chunk := data[i : i+rel]
			if len(d.frame)+len(chunk) > maxFrame {
				d.frame, d.inFrame = nil, false
				i += rel
				continue
			}
			if d.frame == nil {
				capHint := rel
				if idxEnd > rel {
					capHint = idxEnd
				}
				d.frame = make([]byte, 0, capHint)
			}
			d.frame = append(d.frame, chunk...)
		}
		special := data[i+rel]
		i += rel + 1
		if special == slipEnd {
			if len(d.frame) > 0 {
				frames = append(frames, d.frame)
			}
			d.frame, d.inFrame, d.escaped = nil, true, false
		} else {
			d.escaped = true
		}
	}
	return frames
}
