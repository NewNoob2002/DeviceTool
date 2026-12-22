package core

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math/rand"
	"os"
	"slices"
	"testing"

	"devicetool/core/baud"
	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/internal/proptest"
)

// 修复 017e296：本次连接的丢包数等于最近基线以来的增量。首个样本、计数回退和设备重启都会重设基线。
// 与 TestPropertyTelemetryDroppedMonotonicity 不同，本测试核对精确值，恒为 0 的实现也会失败。
func TestPropertyDroppedSinceConnectMatchesModel(t *testing.T) {
	proptest.Run(t, 200, func(t *testing.T, rng *rand.Rand) {
		conn := newConnection()
		var uptime, dropped, baseline uint32
		var hasUptime, hasDropped bool
		nextUptime, nextDropped := rng.Uint32()>>1, rng.Uint32()>>1
		for step := range 60 {
			var fields []dbg1.TLV
			sendUptime, sendDropped := rng.Intn(4) != 0, rng.Intn(4) != 0
			nextUptime += uint32(rng.Intn(1000))
			nextDropped += uint32(rng.Intn(50))
			switch rng.Intn(10) {
			case 0: // 设备重启；计数可能已超过重启前的值
				nextUptime, nextDropped = uint32(rng.Intn(100)), proptest.Pick(rng, 0, nextDropped+5)
				sendUptime = true
			case 1: // 仅计数清零
				nextDropped = uint32(rng.Intn(3))
			}
			if sendUptime {
				fields = append(fields, dbg1.TLV{Tag: 0x01, Value: nextUptime})
				if hasUptime && nextUptime < uptime {
					hasDropped = false
				}
				uptime, hasUptime = nextUptime, true
			}
			if sendDropped {
				fields = append(fields, dbg1.TLV{Tag: 0x40, Value: nextDropped})
				if !hasDropped || nextDropped < dropped {
					baseline = nextDropped
				}
				dropped, hasDropped = nextDropped, true
			}
			conn.recordTelemetryFields(fields)
			got := conn.TelemetryState()
			if got.HasDebugEventsDropped != hasDropped ||
				(hasDropped && (got.DebugEventsDropped != dropped || got.DebugEventsDroppedSinceConnect != dropped-baseline)) {
				t.Fatalf("step %d: %+v, want total=%d delta=%d present=%t", step, got, dropped, dropped-baseline, hasDropped)
			}
		}
	})
}

type lastBaud int

func (b lastBaud) Last(baud.Key) (int, error)   { return int(b), nil }
func (b lastBaud) Remember(baud.Key, int) error { return nil }

// 修复 aaf7250：显式波特率优先；auto_baud=false 时固定使用描述符的 boot_baud，不得启动自动匹配。
// 该规则对 FWUP、DBG1 和双协议产品一致。
func TestPropertyConnectHonorsBaudPolicy(t *testing.T) {
	rates := []int{9600, 19200, 38400, 57600, 76800, 115200, 230400}
	proptest.Run(t, 200, func(t *testing.T, rng *rand.Rand) {
		fixture := serialFixture("baud-policy")
		fixture.descriptor.Transport.AutoBaud = rng.Intn(2) == 0
		fixture.descriptor.Transport.BootBaud = proptest.Pick(rng, append([]int{0}, rates...)...)
		protocols := proptest.Pick(rng, []string{"dbg1"}, []string{"fwup"}, []string{"fwup", "dbg1"})
		fixture.descriptor.Transport.Protocols = protocols
		explicit := 0
		if rng.Intn(2) == 0 {
			explicit = proptest.Pick(rng, rates...)
		}
		last := proptest.Pick(rng, append([]int{0}, rates...)...)

		auto := fixture.descriptor.Transport.AutoBaud && explicit == 0
		want := explicit
		switch {
		case auto:
			want = baud.Candidates(last)[0]
		case want == 0 && fixture.descriptor.Transport.BootBaud != 0:
			want = fixture.descriptor.Transport.BootBaud
		case want == 0:
			want = session.BootUARTBaudRate
		}

		reg := product.NewRegistry()
		reg.Register(fixture)
		link := identityLink{productID: "baud-policy"}
		if slices.Contains(protocols, "fwup") {
			link.fwupCaps = serialAppCaps
		}
		var opened []int
		client := NewWithRegistry(testBackend{open: func(_ Candidate, _ framing.Kind, rate int) (transport.Transport, error) {
			opened = append(opened, rate)
			return link.open(t, transport.Info{Kind: transport.KindSerial, BaudRate: rate}), nil
		}}, lastBaud(last), reg)
		conn, err := client.Connect(t.Context(), Candidate{Transport: transport.KindSerial, Port: "port"}, ConnectOptions{BaudRate: explicit})
		if err != nil {
			t.Fatalf("%+v explicit=%d: %v", fixture.descriptor.Transport, explicit, err)
		}
		defer conn.Close()
		d := conn.Device()
		if len(opened) != 1 || opened[0] != want || d.BaudRate != want || (d.BaudEvidence != "") != auto {
			t.Fatalf("%+v explicit=%d last=%d: opened=%v device=%d evidence=%q, want %d",
				fixture.descriptor.Transport, explicit, last, opened, d.BaudRate, d.BaudEvidence, want)
		}
	})
}

// 修复 13a1310：安装返回前，进度回调必须已按顺序同步收到每个阶段和每个数据块，
// 即使事件订阅者没有读取、缓冲已满。
func TestPropertyInstallProgressCompleteBeforeReturn(t *testing.T) {
	encoded, err := os.ReadFile("image/testdata/compatible.hex")
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(string(bytes.TrimSpace(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	proptest.Run(t, 40, func(t *testing.T, rng *rand.Rand) {
		maxPayload := rng.Intn(fwup.MaxPayload-32) + 33
		chunk := maxPayload - 4
		tr := fake.New(transport.Info{BaudRate: 115200})
		var installed []byte
		tr.SetResponder(func(raw []byte) []fake.Step {
			req, err := fwup.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			var body []byte
			switch req.Command {
			case fwup.CmdHello:
				body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: uint16(maxPayload), Capabilities: 0x5f})
			case fwup.CmdProductConfigGet:
				body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{
					Provisioned: true, DeviceSerial: "SERIAL1", HardwareVersion: "1.1", ApplicationPID: 2,
				})
			case fwup.CmdDeviceInfo:
				body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{HardwareID: 0x4600, BoardID: 1, BoardRevision: 2, ImageCapacity: 196608})
			case fwup.CmdData:
				installed = append(installed, req.Payload[4:]...)
				body = binary.LittleEndian.AppendUint32(nil, uint32(len(installed)))
			case fwup.CmdEnd:
				body = binary.LittleEndian.AppendUint32(nil, uint32(len(installed)))
				body = binary.LittleEndian.AppendUint32(body, framing.CRC32(installed))
			}
			return []fake.Step{{Data: fwResponse(t, req, body)}}
		})
		conn, err := New(testBackend{open: func(Candidate, framing.Kind, int) (transport.Transport, error) { return tr, nil }}, nil).
			Connect(t.Context(), Candidate{Product: testSerialProductID, Port: "fake-rec"}, ConnectOptions{BaudRate: 115200})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.Subscribe(t.Context(), rng.Intn(3)+1) // 故意不读取

		type point struct {
			stage session.InstallStage
			sent  int
		}
		want := []point{{session.StageDeviceInfo, 0}, {session.StageErasing, 0}}
		for sent := 0; sent < len(data); {
			sent = min(sent+chunk, len(data))
			want = append(want, point{session.StageTransferring, sent})
		}
		want = append(want, point{session.StageVerifying, len(data)}, point{session.StageCommitting, len(data)})
		var got []point // 不加锁：异步投递会被竞态检测发现
		if _, err := conn.InstallWithProgress(t.Context(), data, func(p session.InstallProgress) {
			got = append(got, point{p.Stage, p.SentBytes})
		}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) || !bytes.Equal(installed, data) {
			t.Fatalf("max payload %d: progress = %v, want %v", maxPayload, got, want)
		}
	})
}
