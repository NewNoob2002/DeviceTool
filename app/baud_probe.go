package app

import (
	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/baud"
	"github.com/hc32-proj/devicetool/core/session"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const baudProbeEvent = "serial:baud_probe"

func init() { application.RegisterEvent[SerialBaudProbeEvent](baudProbeEvent) }

// SerialBaudCandidate 描述 RS232 自动波特率匹配中单个候选波特率胶囊的状态。
type SerialBaudCandidate struct {
	Baud     int                  `json:"baud"`
	Status   baud.CandidateStatus `json:"status"`
	Evidence baud.Evidence        `json:"evidence,omitempty"`
	Reason   string               `json:"reason,omitempty"` // 原因键或原始错误信息。
}

// SerialBaudProbeEvent 是 app 层推送给前端的 RS232 波特率自动匹配实时事件。
type SerialBaudProbeEvent struct {
	Key         string                `json:"key"`
	Port        string                `json:"port"`
	Phase       string                `json:"phase"`
	CurrentBaud int                   `json:"currentBaud"`
	Candidates  []SerialBaudCandidate `json:"candidates"`
	Evidence    baud.Evidence         `json:"evidence,omitempty"`
	Error       string                `json:"error,omitempty"`
	Done        bool                  `json:"done"`
}

type baudProbeTracker struct {
	key        string
	port       string
	phase      string
	candidates []SerialBaudCandidate
	emit       func(SerialBaudProbeEvent)
}

func (s *Service) newBaudProbeTracker(candidateKey, port string) *baudProbeTracker {
	return &baudProbeTracker{
		key:  candidateKey,
		port: port,
		emit: s.emitSerialBaudProbe,
	}
}

func (t *baudProbeTracker) onProbe(ev baud.ProbeEvent) {
	phase := string(ev.Phase)
	if len(t.candidates) == 0 || t.phase != phase {
		t.phase = phase
		t.candidates = make([]SerialBaudCandidate, len(ev.Candidates))
		for i, rate := range ev.Candidates {
			t.candidates[i] = SerialBaudCandidate{
				Baud:   rate,
				Status: baud.CandidatePending,
			}
		}
	}
	for i := range t.candidates {
		if t.candidates[i].Baud == ev.CurrentBaud {
			t.candidates[i].Status = ev.Status
			t.candidates[i].Evidence = ev.Evidence
			t.candidates[i].Reason = ev.Reason
			break
		}
	}
	t.emit(SerialBaudProbeEvent{
		Key:         t.key,
		Port:        t.port,
		Phase:       phase,
		CurrentBaud: ev.CurrentBaud,
		Candidates:  cloneBaudCandidates(t.candidates),
		Evidence:    ev.Evidence,
		Done:        false,
	})
}

func (t *baudProbeTracker) startBootWindow() {
	t.phase = "boot_window"
	t.candidates = []SerialBaudCandidate{
		{Baud: session.BootUARTBaudRate, Status: baud.CandidateProbing},
	}
	t.emit(SerialBaudProbeEvent{
		Key:         t.key,
		Port:        t.port,
		Phase:       t.phase,
		CurrentBaud: session.BootUARTBaudRate,
		Candidates:  cloneBaudCandidates(t.candidates),
		Done:        false,
	})
}

func (t *baudProbeTracker) finish(conn *core.Connection, err error) {
	if err != nil {
		for i := range t.candidates {
			if t.candidates[i].Status == baud.CandidateProbing {
				t.candidates[i].Status = baud.CandidateFailed
				t.candidates[i].Reason = err.Error()
			}
		}
		t.emit(SerialBaudProbeEvent{
			Key:        t.key,
			Port:       t.port,
			Phase:      "failed",
			Candidates: cloneBaudCandidates(t.candidates),
			Error:      err.Error(),
			Done:       true,
		})
		return
	}
	rate := 0
	var evidence baud.Evidence
	if conn != nil {
		d := conn.Device()
		rate = d.BaudRate
		evidence = d.BaudEvidence
	}
	for i := range t.candidates {
		if t.candidates[i].Baud == rate {
			t.candidates[i].Status = baud.CandidateMatched
			t.candidates[i].Evidence = evidence
		}
	}
	t.emit(SerialBaudProbeEvent{
		Key:         t.key,
		Port:        t.port,
		Phase:       "locked",
		CurrentBaud: rate,
		Candidates:  cloneBaudCandidates(t.candidates),
		Evidence:    evidence,
		Done:        true,
	})
}

func cloneBaudCandidates(src []SerialBaudCandidate) []SerialBaudCandidate {
	if len(src) == 0 {
		return nil
	}
	cp := make([]SerialBaudCandidate, len(src))
	copy(cp, src)
	return cp
}

func (s *Service) emitSerialBaudProbe(ev SerialBaudProbeEvent) {
	s.mu.Lock()
	hook := s.onBaudProbe
	s.mu.Unlock()
	if hook != nil {
		hook(ev)
	}
	if desktop := application.Get(); desktop != nil {
		desktop.Event.Emit(baudProbeEvent, ev)
	}
}
