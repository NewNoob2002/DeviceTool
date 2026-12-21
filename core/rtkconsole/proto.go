package rtkconsole

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	FrameAuth        byte = 'A'
	FrameOffline     byte = 'R'
	FrameCommand     byte = 'C'
	FrameStream      byte = 'S'
	FrameHeartbeat   byte = 'H'
	FrameNonce       byte = 'N'
	FrameAuthResult  byte = 'K'
	FrameOutput      byte = 'O'
	FrameLog         byte = 'L'
	FrameCommandEnd  byte = 'E'
	FrameDropped     byte = 'D'
	FrameBusy        byte = 'B'
	ProtocolVersion       = 1
	SignatureSize         = 64
	ChallengeSize         = 32
	MaxSerialSize         = 255
	MaxCommandSize        = 255
	MaxStreamPayload      = 1023
)

const (
	AuthModeOnline  byte = 0
	AuthModeOffline byte = 1
)

const (
	AuthOK        byte = 0
	AuthBadSig    byte = 1
	AuthExpired   byte = 2
	AuthThrottled byte = 3
	AuthDisabled  byte = 4
)

const (
	BusySession   byte = 1
	BusyInflight  byte = 2
	BusyBadFrame  byte = 3
	BusyUnauth    byte = 4
	BusyOTAPaused byte = 5
)

var (
	ErrInvalidFrame = errors.New("invalid WebSocket console frame")
	ErrFrameType    = errors.New("unexpected WebSocket console frame type")
)

type AuthFrame struct {
	Mode      byte
	Signature [SignatureSize]byte
}

type CommandFrame struct {
	Sequence uint16
	Command  string
}

type StreamFrame struct {
	Flags byte
}

type NonceFrame struct {
	ProtocolVersion byte
	Flags           byte
	TTLSeconds      uint16
	Serial          string
	Challenge       [ChallengeSize]byte
}

func (n NonceFrame) Offline() bool     { return n.Flags&2 != 0 }
func (n NonceFrame) PubKeyReady() bool { return n.Flags&1 != 0 }

type AuthResultFrame struct {
	Status            byte
	RetryAfterSeconds uint16
	Profile           byte
	Fingerprint       [8]byte
}

type CommandEndFrame struct {
	Sequence   uint16
	ReturnCode int32
	Flags      byte
}

func (e CommandEndFrame) Truncated() bool { return e.Flags&1 != 0 }

type DroppedFrame struct {
	OutputDropped uint32
	LogDropped    uint32
}

type BusyFrame struct {
	Reason   byte
	Sequence uint16
}

func EncodeAuth(mode byte, signature [SignatureSize]byte) ([]byte, error) {
	if mode > AuthModeOffline {
		return nil, fmt.Errorf("%w: auth mode %d", ErrInvalidFrame, mode)
	}
	out := make([]byte, 2+SignatureSize)
	out[0], out[1] = FrameAuth, mode
	copy(out[2:], signature[:])
	return out, nil
}

func DecodeAuth(frame []byte) (AuthFrame, error) {
	if len(frame) != 2+SignatureSize || frame[0] != FrameAuth || frame[1] > AuthModeOffline {
		return AuthFrame{}, fmt.Errorf("%w: auth", ErrInvalidFrame)
	}
	var out AuthFrame
	out.Mode = frame[1]
	copy(out.Signature[:], frame[2:])
	return out, nil
}

func EncodeOfflineRequest() []byte { return []byte{FrameOffline} }

func DecodeOfflineRequest(frame []byte) error {
	if len(frame) != 1 || frame[0] != FrameOffline {
		return fmt.Errorf("%w: offline request", ErrInvalidFrame)
	}
	return nil
}

func EncodeCommand(sequence uint16, command string) ([]byte, error) {
	if len(command) < 1 || len(command) > MaxCommandSize {
		return nil, fmt.Errorf("%w: command length %d", ErrInvalidFrame, len(command))
	}
	for i := 0; i < len(command); i++ {
		if command[i] == 0 || command[i] == '\r' || command[i] == '\n' {
			return nil, fmt.Errorf("%w: command contains forbidden byte", ErrInvalidFrame)
		}
	}
	out := make([]byte, 3+len(command))
	out[0] = FrameCommand
	binary.LittleEndian.PutUint16(out[1:3], sequence)
	copy(out[3:], command)
	return out, nil
}

func DecodeCommand(frame []byte) (CommandFrame, error) {
	if len(frame) < 4 || len(frame) > 3+MaxCommandSize || frame[0] != FrameCommand {
		return CommandFrame{}, fmt.Errorf("%w: command length", ErrInvalidFrame)
	}
	command := frame[3:]
	for i := range command {
		if command[i] == 0 || command[i] == '\r' || command[i] == '\n' {
			return CommandFrame{}, fmt.Errorf("%w: command contains forbidden byte", ErrInvalidFrame)
		}
	}
	return CommandFrame{Sequence: binary.LittleEndian.Uint16(frame[1:3]), Command: string(command)}, nil
}

func EncodeStream(flags byte) ([]byte, error) {
	if flags&^byte(1) != 0 {
		return nil, fmt.Errorf("%w: stream flags 0x%02x", ErrInvalidFrame, flags)
	}
	return []byte{FrameStream, flags}, nil
}

func DecodeStream(frame []byte) (StreamFrame, error) {
	if len(frame) != 2 || frame[0] != FrameStream || frame[1]&^byte(1) != 0 {
		return StreamFrame{}, fmt.Errorf("%w: stream", ErrInvalidFrame)
	}
	return StreamFrame{Flags: frame[1]}, nil
}

func EncodeHeartbeat() []byte { return []byte{FrameHeartbeat} }

func DecodeHeartbeat(frame []byte) error {
	if len(frame) != 1 || frame[0] != FrameHeartbeat {
		return fmt.Errorf("%w: heartbeat", ErrInvalidFrame)
	}
	return nil
}

func EncodeNonce(frame NonceFrame) ([]byte, error) {
	if frame.ProtocolVersion != ProtocolVersion || frame.Flags&^byte(3) != 0 || len(frame.Serial) > MaxSerialSize {
		return nil, fmt.Errorf("%w: nonce fields", ErrInvalidFrame)
	}
	out := make([]byte, 6+len(frame.Serial)+ChallengeSize)
	out[0], out[1], out[2] = FrameNonce, frame.ProtocolVersion, frame.Flags
	binary.LittleEndian.PutUint16(out[3:5], frame.TTLSeconds)
	out[5] = byte(len(frame.Serial))
	copy(out[6:], frame.Serial)
	copy(out[6+len(frame.Serial):], frame.Challenge[:])
	return out, nil
}

func DecodeNonce(frame []byte) (NonceFrame, error) {
	if len(frame) < 6+ChallengeSize || frame[0] != FrameNonce || frame[1] != ProtocolVersion || frame[2]&^byte(3) != 0 {
		return NonceFrame{}, fmt.Errorf("%w: nonce header", ErrInvalidFrame)
	}
	serialLen := int(frame[5])
	if len(frame) != 6+serialLen+ChallengeSize {
		return NonceFrame{}, fmt.Errorf("%w: nonce length", ErrInvalidFrame)
	}
	out := NonceFrame{
		ProtocolVersion: frame[1],
		Flags:           frame[2],
		TTLSeconds:      binary.LittleEndian.Uint16(frame[3:5]),
		Serial:          string(frame[6 : 6+serialLen]),
	}
	copy(out.Challenge[:], frame[6+serialLen:])
	return out, nil
}

func EncodeAuthResult(frame AuthResultFrame) ([]byte, error) {
	if frame.Status > AuthDisabled || (frame.Status == AuthOK && frame.Profile > 1) {
		return nil, fmt.Errorf("%w: auth result fields", ErrInvalidFrame)
	}
	size := 4
	if frame.Status == AuthOK {
		size = 13
	}
	out := make([]byte, size)
	out[0], out[1] = FrameAuthResult, frame.Status
	binary.LittleEndian.PutUint16(out[2:4], frame.RetryAfterSeconds)
	if frame.Status == AuthOK {
		out[4] = frame.Profile
		copy(out[5:], frame.Fingerprint[:])
	}
	return out, nil
}

func DecodeAuthResult(frame []byte) (AuthResultFrame, error) {
	if len(frame) != 4 && len(frame) != 13 || frame[0] != FrameAuthResult {
		return AuthResultFrame{}, fmt.Errorf("%w: auth result length", ErrInvalidFrame)
	}
	if frame[1] == AuthOK {
		if len(frame) != 13 || frame[4] > 1 {
			return AuthResultFrame{}, fmt.Errorf("%w: auth result success", ErrInvalidFrame)
		}
	} else if frame[1] > AuthDisabled || len(frame) != 4 {
		return AuthResultFrame{}, fmt.Errorf("%w: auth result status", ErrInvalidFrame)
	}
	out := AuthResultFrame{Status: frame[1], RetryAfterSeconds: binary.LittleEndian.Uint16(frame[2:4])}
	if len(frame) == 13 {
		out.Profile = frame[4]
		copy(out.Fingerprint[:], frame[5:])
	}
	return out, nil
}

func EncodeStreamData(frameType byte, payload []byte) ([]byte, error) {
	if (frameType != FrameOutput && frameType != FrameLog) || len(payload) < 1 || len(payload) > MaxStreamPayload {
		return nil, fmt.Errorf("%w: stream data", ErrInvalidFrame)
	}
	out := make([]byte, 1+len(payload))
	out[0] = frameType
	copy(out[1:], payload)
	return out, nil
}

func DecodeStreamData(frame []byte, frameType byte) ([]byte, error) {
	if len(frame) < 2 || len(frame) > 1+MaxStreamPayload || frame[0] != frameType ||
		(frameType != FrameOutput && frameType != FrameLog) {
		return nil, fmt.Errorf("%w: stream data", ErrInvalidFrame)
	}
	return frame[1:], nil
}

func EncodeCommandEnd(frame CommandEndFrame) ([]byte, error) {
	if frame.Flags&^byte(1) != 0 {
		return nil, fmt.Errorf("%w: command end flags", ErrInvalidFrame)
	}
	out := make([]byte, 8)
	out[0] = FrameCommandEnd
	binary.LittleEndian.PutUint16(out[1:3], frame.Sequence)
	binary.LittleEndian.PutUint32(out[3:7], uint32(frame.ReturnCode))
	out[7] = frame.Flags
	return out, nil
}

func DecodeCommandEnd(frame []byte) (CommandEndFrame, error) {
	if len(frame) != 8 || frame[0] != FrameCommandEnd || frame[7]&^byte(1) != 0 {
		return CommandEndFrame{}, fmt.Errorf("%w: command end", ErrInvalidFrame)
	}
	return CommandEndFrame{
		Sequence:   binary.LittleEndian.Uint16(frame[1:3]),
		ReturnCode: int32(binary.LittleEndian.Uint32(frame[3:7])),
		Flags:      frame[7],
	}, nil
}

func EncodeDropped(frame DroppedFrame) []byte {
	out := make([]byte, 9)
	out[0] = FrameDropped
	binary.LittleEndian.PutUint32(out[1:5], frame.OutputDropped)
	binary.LittleEndian.PutUint32(out[5:9], frame.LogDropped)
	return out
}

func DecodeDropped(frame []byte) (DroppedFrame, error) {
	if len(frame) != 9 || frame[0] != FrameDropped {
		return DroppedFrame{}, fmt.Errorf("%w: dropped", ErrInvalidFrame)
	}
	return DroppedFrame{
		OutputDropped: binary.LittleEndian.Uint32(frame[1:5]),
		LogDropped:    binary.LittleEndian.Uint32(frame[5:9]),
	}, nil
}

func EncodeBusy(frame BusyFrame) []byte {
	out := make([]byte, 4)
	out[0], out[1] = FrameBusy, frame.Reason
	binary.LittleEndian.PutUint16(out[2:4], frame.Sequence)
	return out
}

func DecodeBusy(frame []byte) (BusyFrame, error) {
	if len(frame) != 4 || frame[0] != FrameBusy {
		return BusyFrame{}, fmt.Errorf("%w: busy", ErrInvalidFrame)
	}
	return BusyFrame{Reason: frame[1], Sequence: binary.LittleEndian.Uint16(frame[2:4])}, nil
}

func ParseFrame(frame []byte) (any, error) {
	if len(frame) == 0 {
		return nil, ErrInvalidFrame
	}
	switch frame[0] {
	case FrameNonce:
		return DecodeNonce(frame)
	case FrameAuthResult:
		return DecodeAuthResult(frame)
	case FrameOutput:
		return DecodeStreamData(frame, FrameOutput)
	case FrameLog:
		return DecodeStreamData(frame, FrameLog)
	case FrameCommandEnd:
		return DecodeCommandEnd(frame)
	case FrameDropped:
		return DecodeDropped(frame)
	case FrameBusy:
		return DecodeBusy(frame)
	default:
		return nil, fmt.Errorf("%w: 0x%02x", ErrFrameType, frame[0])
	}
}
