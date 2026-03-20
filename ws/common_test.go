package ws

import "testing"

func TestEnsureEventTypeJSON(t *testing.T) {
	tests := []struct {
		name    string
		msg     []byte
		wantOK  bool
		wantTyp string
	}{
		{"not-json", []byte("PING"), false, ""},
		{"json-no-event_type", []byte(`{"foo":"bar"}`), false, ""},
		{"json-event_type", []byte(`{"event_type":"book","asset_id":"t1"}`), true, "book"},
		{"invalid-json", []byte(`{"event_type":`), false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, ok := ensureEventTypeJSON(tt.msg)
			if ok != tt.wantOK {
				t.Fatalf("ok: got %v want %v", ok, tt.wantOK)
			}
			if tt.wantTyp != "" && gotType != tt.wantTyp {
				t.Fatalf("type: got %q want %q", gotType, tt.wantTyp)
			}
		})
	}
}
