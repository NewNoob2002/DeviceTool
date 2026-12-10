package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"testing"

	"devicetool/products/extspeaker"
	"devicetool/products/usbhost"
)

func TestCatalogMatchesGolden(t *testing.T) {
	golden, err := os.ReadFile("testdata/catalog.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []map[string]any
	if err := json.Unmarshal(golden, &want); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run([]string{"catalog"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, d := range got {
		if d["id"] == string(extspeaker.ID) && d["post_install_reconnect_delay_ms"] != float64(2500) {
			t.Errorf("ExtSpeaker post-install reconnect delay = %v, want 2500", d["post_install_reconnect_delay_ms"])
		}
		if d["id"] == string(usbhost.ID) {
			if delay := d["app_reconnect_delay_ms"]; delay != float64(1000) {
				t.Errorf("USBHost reconnect delay = %v, want 1000", delay)
			}
			if delay := d["post_install_reconnect_delay_ms"]; delay != float64(8000) {
				t.Errorf("USBHost post-install reconnect delay = %v, want 8000", delay)
			}
			delete(d, "app_reconnect_delay_ms")
			delete(d, "post_install_reconnect_delay_ms")
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog differs from golden:\ngot:\n%s\nwant:\n%s", out.Bytes(), golden)
	}
}
