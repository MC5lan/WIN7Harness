//go:build windows

package win32

import "testing"

func TestCurrentSessionID(t *testing.T) {
	sid, ok := CurrentSessionID()
	if !ok {
		t.Fatalf("expected ProcessIdToSessionId to succeed, got ok=false (sid=%d)", sid)
	}
}
