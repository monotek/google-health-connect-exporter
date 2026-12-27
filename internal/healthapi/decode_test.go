package healthapi

import (
	"encoding/json"
	"testing"
	"time"
)

// Every data type's JSON key, derived from its ID, matches a DataPoint field,
// so its points decode and get a time.
func TestEveryDataTypeDecodesIntoItsMember(t *testing.T) {
	for dt := range specs {
		raw := json.RawMessage(`{"` + dt.unionField() + `":{"sampleTime":{"physicalTime":"2026-12-26T08:00:00Z"}}}`)
		p, ok, err := decodePoint(raw, dt, time.UTC)
		if err != nil || !ok {
			t.Errorf("%s: ok=%v err=%v: no DataPoint field for JSON key %q", dt, ok, err, dt.unionField())
			continue
		}
		if p.Time.IsZero() {
			t.Errorf("%s: no time", dt)
		}
	}
}

// A point without the requested data type's member is dropped instead of
// handed on with a nil member.
func TestDecodePointDropsPointWithoutItsMember(t *testing.T) {
	_, ok, err := decodePoint(json.RawMessage(`{"steps":{"count":"5"}}`), "heart-rate", time.UTC)
	if err != nil || ok {
		t.Errorf("want ok=false without error, got ok=%v err=%v", ok, err)
	}
}
