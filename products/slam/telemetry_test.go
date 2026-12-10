package slam

import (
	"testing"

	"devicetool/core/protocol/dbg1"
)

func TestTelemetryTags(t *testing.T) {
	raw := []byte{
		TagChargerPG, 1, 1,
		TagBqIdentity, 17, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17,
	}
	tlvs, err := dbg1.DecodeTLVs(raw)
	if err != nil || len(tlvs) != 2 {
		t.Fatalf("DecodeTLVs = %+v, %v", tlvs, err)
	}
	if f := tlvs[0]; f.Name() != "charger_pg" || f.Value != uint8(1) {
		t.Fatalf("charger status bit = %#v", f)
	}
	f := tlvs[1]
	if id, ok := f.Value.(BqIdentity); !ok || id.DeviceType != 0x0201 || id.ChemistryID != 0x1110 || f.Name() != "bq_identity" {
		t.Fatalf("identity = %#v", f)
	}
}
