package llm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"
)

// BenchmarkOPT004StreamParser exercises the hot path without network or
// handler work.  It is deliberately deterministic so before/after runs can
// compare parser allocations on the same host.
func BenchmarkOPT004StreamParser(b *testing.B) {
	var wire bytes.Buffer
	for i := 0; i < 128; i++ {
		fmt.Fprintf(&wire, "data: {\"choices\":[{\"delta\":{\"content\":\"chunk-%03d\"}}]}\n\n", i)
	}
	wire.WriteString("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
	wire.WriteString("data: [DONE]\n\n")
	payload := append([]byte(nil), wire.Bytes()...)
	c := New("http://127.0.0.1", "k", "m", 5*time.Second)
	c.MaxRetries = -1
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp := &http.Response{Body: io.NopCloser(bytes.NewReader(payload)), Header: make(http.Header)}
		resp.Header.Set("Content-Type", "text/event-stream")
		_, _, _, err := c.readSSETraced(context.Background(), nil, resp, Handlers{})
		if err != nil {
			b.Fatal(err)
		}
	}
}
