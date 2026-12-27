package healthapi

import (
	"encoding/json"
	"testing"
	"time"
)

// A point without the requested data type's member is dropped instead of
// handed on with a nil member.
func TestDecodePointDropsPointWithoutItsMember(t *testing.T) {
	_, ok, err := decodePoint(json.RawMessage(`{"steps":{"count":"5"}}`), "heart-rate", time.UTC)
	if err != nil || ok {
		t.Errorf("want ok=false without error, got ok=%v err=%v", ok, err)
	}
}
