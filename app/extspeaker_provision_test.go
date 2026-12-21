package app

import (
	"strings"
	"testing"

	"devicetool/core"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/products/extspeaker"
)

func TestExtSpeakerProvisionIdentityFlow(t *testing.T) {
	cfg := extspeaker.ProductConfig{Unavailable: true}
	setCalls := 0
	candidate := core.Candidate{Product: extspeaker.ID, Port: "COM9", SerialNumber: "SPKUSB1"}
	tr := fake.New(transport.Info{Kind: transport.KindSerial, SerialNumber: "SPKUSB1", BaudRate: 115200})
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			return nil
		}
		switch req.Command {
		case dbg1.CmdHello:
			body, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{
				Major: 1, Minor: 0, MaxPayload: dbg1.MaxPayload,
				Capabilities: dbg1.CapTelemetry | dbg1.CapConfig | extspeaker.CapProductConfig,
				ProductID:    "extspeaker",
			})
			if err != nil {
				t.Fatal(err)
			}
			return makeDBG1Reply(t, req, dbg1.StatusOK, body)
		case extspeaker.CmdProductConfigGet:
			return makeDBG1Reply(t, req, dbg1.StatusOK, extspeaker.EncodeProductConfigResponse(cfg))
		case extspeaker.CmdProductConfigSet:
			setCalls++
			decoded, err := extspeaker.DecodeProductConfig(req.Payload)
			if err != nil {
				return makeDBG1Reply(t, req, dbg1.StatusBadFrame, nil)
			}
			decoded.Provisioned = true
			cfg = decoded
			return makeDBG1Reply(t, req, dbg1.StatusOK, extspeaker.EncodeProductConfigResponse(cfg))
		default:
			return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
		}
	})
	backend := upgradeBackend{candidate: candidate, debug: tr}

	s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
	t.Cleanup(func() { _ = s.detach() })

	res := s.Scan()
	if len(res.Devices) != 1 {
		t.Fatalf("Scan = %+v", res)
	}
	if err := s.Connect(res.Devices[0].Key, 115200, false); err != nil {
		t.Fatalf("Connect = %v", err)
	}
	// 无 fctry 分区：快照标记 Unavailable，拒绝写入。
	if got := s.Snapshot(); got.ProductIdentity == nil || !got.ProductIdentity.Unavailable {
		t.Fatalf("expected unavailable identity, got %+v", got.ProductIdentity)
	}
	if _, err := s.ProvisionIdentity("SPK202601", "V1.0", "P2-BUZ-1"); err == nil || !strings.Contains(err.Error(), "fctryUnavailable") || setCalls != 0 {
		t.Fatalf("unavailable write err=%v setCalls=%d", err, setCalls)
	}

	// 切换为未配置但可用：校验非法输入、首次写入、幂等、冲突拦截。
	cfg = extspeaker.ProductConfig{}
	if _, err := s.ProvisionIdentity("BAD-SN", "V1.0", "P2-BUZ-1"); err == nil || setCalls != 0 {
		t.Fatalf("invalid SN err=%v setCalls=%d", err, setCalls)
	}
	wr, err := s.ProvisionIdentity("SPK202601", "V1.0", "P2-BUZ-1")
	if err != nil || wr.Status != "written" || setCalls != 1 {
		t.Fatalf("ProvisionIdentity = %+v, err=%v, setCalls=%d", wr, err, setCalls)
	}
	wr2, err := s.ProvisionIdentity("SPK202601", "V1.0", "P2-BUZ-1")
	if err != nil || wr2.Status != "already_provisioned_match" || setCalls != 1 {
		t.Fatalf("idempotent = %+v, err=%v, setCalls=%d", wr2, err, setCalls)
	}
	if _, err := s.ProvisionIdentity("SPK202601", "V1.0", "P2-BUZ-2"); err == nil || !strings.Contains(err.Error(), "identityConflict") || setCalls != 1 {
		t.Fatalf("conflict err=%v setCalls=%d", err, setCalls)
	}
	if got := s.Snapshot(); got.ProductIdentity == nil || got.ProductIdentity.PartNumber != "P2-BUZ-1" {
		t.Fatalf("snapshot = %+v", got.ProductIdentity)
	}
}
