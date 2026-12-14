package browser

import "context"

// TextWebSocket exposes the small text-frame surface needed by the browser-level
// CDP transport while keeping the underlying wsConn implementation private.
type TextWebSocket struct{ conn *wsConn }

func (w *TextWebSocket) ReadMessage() ([]byte, error) { return w.conn.ReadMessage() }
func (w *TextWebSocket) WriteText(data []byte) error  { return w.conn.WriteText(data) }
func (w *TextWebSocket) Close() error                 { return w.conn.Close() }

// DialTextWebSocket connects using the existing standard-library WebSocket
// implementation. It is intended for sibling browser transport packages.
func DialTextWebSocket(ctx context.Context, rawURL string) (*TextWebSocket, error) {
	conn, err := dialWS(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	return &TextWebSocket{conn: conn}, nil
}
