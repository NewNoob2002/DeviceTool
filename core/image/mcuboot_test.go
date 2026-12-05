package image

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"testing"

	"github.com/hc32-proj/devicetool/core/protocol/fwup"
)

func TestParseMCUbootImage(t *testing.T) {
	fixture, err := os.ReadFile("testdata/compatible.hex")
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(string(bytes.TrimSpace(fixture)))
	if err != nil {
		t.Fatal(err)
	}
	img, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(img.Bytes, data) || img.Meta.HardwareID != 0x4600 || img.Meta.BoardID != 1 || img.Meta.BoardRevision != 2 ||
		img.Meta.Version != (fwup.Version{Major: 2, Minor: 3, Revision: 4, Build: 5}) {
		t.Fatalf("image metadata = %+v", img.Meta)
	}

	for _, tt := range []struct {
		name string
		edit func([]byte) []byte
	}{
		{"short header", func(b []byte) []byte { return b[:31] }},
		{"bad magic", func(b []byte) []byte { b[0] = 0; return b }},
		{"oversize body", func(b []byte) []byte { binary.LittleEndian.PutUint32(b[12:16], 0xffffffff); return b }},
		{"short protected header", func(b []byte) []byte { return b[:42] }},
		{"truncated TLV", func(b []byte) []byte { b[51] = 0xff; return b }},
		{"wrong format", func(b []byte) []byte { b[53] = 2; return b }},
		{"missing compatibility", func(b []byte) []byte { b[49] = 0x99; return b }},
		{"duplicate compatibility", func(b []byte) []byte {
			b = append(b[:65], b[49:65]...)
			binary.LittleEndian.PutUint16(b[10:12], 42)
			binary.LittleEndian.PutUint16(b[41:43], 42)
			return b
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(tt.edit(bytes.Clone(data))); err == nil {
				t.Fatal("malformed image accepted")
			}
		})
	}
}
