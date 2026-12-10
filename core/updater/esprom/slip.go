package esprom

const (
	slipEnd    = 0xc0
	slipEscape = 0xdb
	maxFrame   = 8 + 65535
)

func EncodeSLIP(payload []byte) []byte {
	frame := make([]byte, 1, len(payload)+2)
	frame[0] = slipEnd
	for _, b := range payload {
		switch b {
		case slipEnd:
			frame = append(frame, slipEscape, 0xdc)
		case slipEscape:
			frame = append(frame, slipEscape, 0xdd)
		default:
			frame = append(frame, b)
		}
	}
	return append(frame, slipEnd)
}

// SLIPDecoder 接收任意分片，并在下一帧边界恢复无效或过长的帧。
type SLIPDecoder struct {
	frame   []byte
	inFrame bool
	escaped bool
}

func (d *SLIPDecoder) Feed(data []byte) [][]byte {
	var frames [][]byte
	for _, b := range data {
		if b == slipEnd {
			if d.inFrame && !d.escaped && len(d.frame) > 0 {
				frames = append(frames, d.frame)
			}
			d.frame, d.inFrame, d.escaped = nil, true, false
			continue
		}
		if !d.inFrame {
			continue
		}
		if d.escaped {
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
		} else if b == slipEscape {
			d.escaped = true
			continue
		}
		if len(d.frame) == maxFrame {
			d.frame, d.inFrame = nil, false
			continue
		}
		d.frame = append(d.frame, b)
	}
	return frames
}
