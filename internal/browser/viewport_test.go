package browser

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
)

type viewportTransport struct {
	reads  chan []byte
	closed chan struct{}
	once   sync.Once
	method chan string
}

func newViewportTransport() *viewportTransport {
	return &viewportTransport{reads: make(chan []byte, 1), closed: make(chan struct{}), method: make(chan string, 1)}
}

func (t *viewportTransport) read() ([]byte, error) {
	select {
	case raw := <-t.reads:
		return raw, nil
	case <-t.closed:
		return nil, io.EOF
	}
}

func (t *viewportTransport) write(raw []byte) error {
	var call struct {
		ID     int64  `json:"id"`
		Method string `json:"method"`
	}
	if err := json.Unmarshal(raw, &call); err != nil {
		return err
	}
	t.method <- call.Method
	reply, _ := json.Marshal(wireMessage{ID: call.ID, Result: json.RawMessage(`{}`)})
	t.reads <- reply
	return nil
}

func (t *viewportTransport) close() error {
	t.once.Do(func() { close(t.closed) })
	return nil
}

func TestResetViewportClearsDeviceMetricsOverride(t *testing.T) {
	transport := newViewportTransport()
	connection := newConn(transport)
	t.Cleanup(func() { _ = transport.close() })
	tab := &tab{eng: &engine{conn: connection}, sessionID: "page", shotScale: 2, pointer: pointerState{visible: true}}

	note, err := tab.resetViewport(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if method := <-transport.method; method != "Emulation.clearDeviceMetricsOverride" {
		t.Fatalf("method = %q", method)
	}
	if note != "reset viewport to the browser window size" {
		t.Fatalf("note = %q", note)
	}
	if tab.shotScale != 0 || tab.pointer.visible {
		t.Fatalf("capture state was not reset: scale=%v pointer=%+v", tab.shotScale, tab.pointer)
	}
}
