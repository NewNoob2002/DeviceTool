package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"devicetool/core"
	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/products/usbhost"
)

var diagnosticApp = core.Candidate{
	Product: usbhost.ID, Name: "USBHost adapter", Port: "app", SerialNumber: "ADAPTER01", VID: 0x1a86, PID: 0x55d3,
}

type diagnosticBackend struct {
	candidates []core.Candidate
	open       func(context.Context, core.Candidate) (transport.Transport, error)
}

func (b diagnosticBackend) Discover(context.Context) ([]core.Candidate, error) {
	return b.candidates, nil
}

func (b diagnosticBackend) Open(ctx context.Context, candidate core.Candidate, _ framing.Kind, _ int) (transport.Transport, error) {
	return b.open(ctx, candidate)
}

func diagnosticAppTransport(caps uint32) *fake.Transport {
	tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
	tr.SetResponder(func(raw []byte) []fake.Step {
		if req, err := dbg1.DecodeFrame(raw); err == nil {
			payload := make([]byte, 2)
			switch req.Command {
			case dbg1.CmdHello:
				payload = append(payload, dbg1.VersionMajor, dbg1.VersionMinor)
				payload = binary.LittleEndian.AppendUint16(payload, dbg1.MaxPayload)
				payload = binary.LittleEndian.AppendUint32(payload, caps)
				payload = binary.LittleEndian.AppendUint16(payload, 1)
			case dbg1.CmdTelemetryGet:
				payload = append(payload, 0x01, 4, 210, 4, 0, 0, 0x40, 4, 7, 0, 0, 0,
					0x62, 4, 13, 0, 0, 0, 0x66, 4, 2, 0, 0, 0)
			}
			data, err := (dbg1.Frame{Command: req.Command, Sequence: req.Sequence, Flags: dbg1.FlagResponse, Payload: payload}).Encode()
			return []fake.Step{{Data: data, Err: err}}
		}
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		var body []byte
		status := fwup.StatusOK
		switch req.Command {
		case fwup.CmdHello:
			body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512, Capabilities: fwup.CapProductConfig | fwup.CapReboot})
		case fwup.CmdProductConfigGet:
			body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{Provisioned: true, DeviceSerial: "HOST01", HardwareVersion: "1.1", ApplicationPID: 2})
		case fwup.CmdDeviceInfo:
			body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
				ApplicationVersion: fwup.Version{Major: 1, Revision: 1},
				BootloaderVersion:  fwup.Version{Major: 1, Revision: 2},
			})
		default:
			status = fwup.StatusUnsupportedCommand
		}
		response, err := fwup.NewResponse(req.Command, req.Sequence, status, body)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		data, err := response.Encode()
		return []fake.Step{{Data: data, Err: err}}
	})
	return tr
}

func TestScanPassiveAndPortFilter(t *testing.T) {
	client := core.New(diagnosticBackend{candidates: []core.Candidate{diagnosticApp}}, nil)
	var out bytes.Buffer
	if err := runScan(context.Background(), client, nil, &out, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`port="app"`, "vid=0x1a86 pid=0x55d3", `serial="ADAPTER01"`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("scan output %q missing %q", &out, want)
		}
	}
	out.Reset()
	if err := runScan(context.Background(), client, []string{"--port", "absent", "--probe", "--json"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "[]\n" {
		t.Fatalf("scan filtered output = %q", &out)
	}
}

func TestScanIdentifiesUnlabeledSerialCandidate(t *testing.T) {
	candidate := diagnosticApp
	candidate.Product = ""
	candidate.Transport = transport.KindSerial
	candidate.PossibleProducts = []product.ID{usbhost.ID}
	client := core.New(diagnosticBackend{
		candidates: []core.Candidate{candidate},
		open: func(context.Context, core.Candidate) (transport.Transport, error) {
			return diagnosticAppTransport(dbg1.CapTelemetry), nil
		},
	}, nil)
	var out, stderr bytes.Buffer
	if err := runScan(t.Context(), client, nil, &out, &stderr); err != nil || !strings.Contains(out.String(), "product=unknown") {
		t.Fatalf("passive scan = %q, %v", &out, err)
	}
	for _, probe := range []bool{false, true} {
		out.Reset()
		args := []string{"--json"}
		var want product.ID
		if probe {
			args = append(args, "--probe")
			want = usbhost.ID
		}
		if err := runScan(t.Context(), client, args, &out, &stderr); err != nil {
			t.Fatal(err)
		}
		var got []scanRow
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got) != 1 || got[0].Product != want {
			t.Fatalf("scan JSON = %q, want product %q, err=%v", &out, want, err)
		}
	}
}

func TestScanProbeContinuesAfterTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	tr := diagnosticAppTransport(dbg1.CapTelemetry)
	client := core.New(diagnosticBackend{
		candidates: []core.Candidate{{Product: usbhost.ID, Port: "silent"}, diagnosticApp},
		open: func(ctx context.Context, candidate core.Candidate) (transport.Transport, error) {
			if candidate.Port == "silent" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return tr, nil
		},
	}, nil)
	var out, stderr bytes.Buffer
	if err := runScan(ctx, client, []string{"--probe", "--json", "--timeout", "1"}, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	var rows []scanRow
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Port != "silent" || rows[0].Probe == nil || rows[0].Probe.Error != context.DeadlineExceeded.Error() {
		t.Fatalf("unexpected scan JSON %s", &out)
	}
	got := rows[1]
	want := scanProbe{Mode: "application", ApplicationVersion: "1.0.1", BootloaderVersion: "1.0.2", DeviceSerial: "HOST01"}
	if got.Probe == nil || *got.Probe != want || got.Port != "app" || got.SerialNumber != "ADAPTER01" || got.VID != 0x1a86 || got.PID != 0x55d3 {
		t.Fatalf("unexpected scan JSON %s", &out)
	}
	for _, frame := range tr.Sent() {
		if _, err := dbg1.DecodeFrame(frame); err == nil {
			t.Fatal("scan probe sent a DBG1 request")
		}
	}
}

func TestDBG(t *testing.T) {
	cases := []struct {
		name string
		args []string
		caps uint32
		err  string
	}{
		{name: "text", caps: dbg1.CapTelemetry},
		{name: "json", args: []string{"--json"}, caps: dbg1.CapTelemetry},
		{name: "unsupported", err: "device does not support DBG1 telemetry"},
		{name: "invalid watch", args: []string{"--watch", "0s"}, err: "watch interval must be a positive duration"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := core.New(diagnosticBackend{open: func(context.Context, core.Candidate) (transport.Transport, error) {
				return diagnosticAppTransport(tc.caps), nil
			}}, nil)
			var out, stderr bytes.Buffer
			args := append([]string{"--transport", "serial", "--port", "app", "--timeout", "2"}, tc.args...)
			err := runDBG(context.Background(), client, args, &out, &stderr)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) || out.Len() != 0 {
					t.Fatalf("dbg = %q, %v, want error %q", &out, err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "json" {
				assertDiagnosticSample(t, out.Bytes())
				return
			}
			if got := out.String(); got != "DBG1 uptime_ms=1234 debug_events_dropped=7 rtcm_rx_bytes=13 usb_errors=2\n" {
				t.Fatalf("dbg output = %q", got)
			}
		})
	}
	t.Run("boot", func(t *testing.T) {
		var out, stderr bytes.Buffer
		err := run([]string{"dbg", "--transport", "fake", "--timeout", "2"}, &out, &stderr)
		if err == nil || !strings.Contains(err.Error(), "DBG1 requires App mode (current mode: boot-recovery)") || out.Len() != 0 {
			t.Fatalf("dbg Boot = %q, %v", &out, err)
		}
	})
}

func assertDiagnosticSample(t *testing.T, b []byte) {
	t.Helper()
	var sample map[string]uint32
	if err := json.Unmarshal(b, &sample); err != nil {
		t.Fatal(err)
	}
	if sample["uptime_ms"] != 1234 || sample["debug_events_dropped"] != 7 || sample["rtcm_rx_bytes"] != 13 || sample["usb_errors"] != 2 {
		t.Fatalf("unexpected DBG1 sample %s", b)
	}
}

type watchSamples struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (w *watchSamples) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	if bytes.Count(w.Bytes(), []byte("\n")) == 2 {
		w.cancel()
	}
	return n, err
}

func TestDBGWatch(t *testing.T) {
	deadline, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(deadline)
	defer cancel()
	out := watchSamples{cancel: cancel}
	var stderr bytes.Buffer
	client := core.New(diagnosticBackend{open: func(context.Context, core.Candidate) (transport.Transport, error) {
		return diagnosticAppTransport(dbg1.CapTelemetry), nil
	}}, nil)
	if err := runDBG(ctx, client, []string{"--transport", "serial", "--port", "app", "--json", "--watch", "5ms"}, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(out.Bytes(), []byte("\n")), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("dbg --watch output = %q", out.Bytes())
	}
	for _, line := range lines {
		assertDiagnosticSample(t, line)
	}
}
