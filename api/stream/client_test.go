package stream

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestConn returns the server side of a real WebSocket connection so that
// client.Close and client.NotifyClose can run against a live conn.
func newTestConn(t *testing.T) *websocket.Conn {
	t.Helper()
	connCh := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		connCh <- conn
	}))
	t.Cleanup(server.Close)

	dialer := websocket.Dialer{}
	clientConn, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = clientConn.Close() })

	select {
	case conn := <-connCh:
		return conn
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server-side websocket conn")
		return nil
	}
}

func TestClientNotifyCloseInvokesOnCloseOnce(t *testing.T) {
	var onCloseCalls atomic.Int32
	c := newClient(newTestConn(t), 1, "token", func(*client) {
		onCloseCalls.Add(1)
	})

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.NotifyClose()
		}()
	}
	wg.Wait()

	assert.Equal(t, int32(1), onCloseCalls.Load())
	select {
	case <-c.closed:
	default:
		t.Fatal("closed channel should be closed after NotifyClose")
	}
}

// TestClientCloseAndNotifyCloseDoNotDeadlock is a regression test for the
// AB-BA deadlock between the API lock and the client once mutex:
// NotifyDeletedUser holds the API lock while calling client.Close, and
// NotifyClose's onClose (API.remove) needs the API lock. Both must complete.
func TestClientCloseAndNotifyCloseDoNotDeadlock(t *testing.T) {
	for range 20 {
		api := New(time.Hour, time.Hour, nil)
		var onCloseCalls atomic.Int32
		c := newClient(newTestConn(t), 1, "token", func(cl *client) {
			onCloseCalls.Add(1)
			api.remove(cl)
		})
		api.register(c)

		done := make(chan struct{})
		go func() {
			defer close(done)
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				_ = api.NotifyDeletedUser(1)
			}()
			go func() {
				defer wg.Done()
				c.NotifyClose()
			}()
			wg.Wait()
		}()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("deadlock between NotifyDeletedUser and NotifyClose")
		}
		assert.LessOrEqual(t, onCloseCalls.Load(), int32(1))
	}
}
