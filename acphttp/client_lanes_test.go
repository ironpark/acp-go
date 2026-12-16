package acphttp

import (
	"encoding/json/jsontext"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// laneServer is a Streamable HTTP endpoint that answers initialize, keeps the
// connection stream open, and hands each later POST to post.
type laneServer struct {
	url  string
	post func(w http.ResponseWriter, body string)

	mu     sync.Mutex
	posted []string
}

func newLaneServer(t *testing.T, post func(w http.ResponseWriter, body string)) *laneServer {
	s := &laneServer{post: post}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.Header.Get(ConnectionIDHeader) == "":
			w.Header().Set(ConnectionIDHeader, "c1")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1}}`)
		case r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "text/event-stream")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case r.Method == http.MethodPost:
			data, _ := io.ReadAll(r.Body)
			body := string(data)
			s.mu.Lock()
			s.posted = append(s.posted, body)
			s.mu.Unlock()
			if s.post != nil {
				s.post(w, body)
				return
			}
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	t.Cleanup(ts.Close)
	s.url = ts.URL
	return s
}

func (s *laneServer) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.posted...)
}

// waitSeen waits until a POST containing text has arrived.
func (s *laneServer) waitSeen(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, body := range s.seen() {
			if strings.Contains(body, text) {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no POST with %s; saw %q", text, s.seen())
}

func initialized(t *testing.T, url string) *ClientTransport {
	t.Helper()
	client := NewClientTransport(url)
	t.Cleanup(func() { client.Close() })
	if err := client.WriteMessage(t.Context(), jsontext.Value(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := readWithin(t, client); err != nil {
		t.Fatal(err)
	}
	return client
}

func write(t *testing.T, client *ClientTransport, msg string) {
	t.Helper()
	if err := client.WriteMessage(t.Context(), jsontext.Value(msg)); err != nil {
		t.Fatalf("WriteMessage(%s): %v", msg, err)
	}
}

// TestClientOrdersPostsPerSession: a POST that hangs holds back its own
// session only, and the messages of a session keep their order.
func TestClientOrdersPostsPerSession(t *testing.T) {
	release := make(chan struct{})
	server := newLaneServer(t, func(w http.ResponseWriter, body string) {
		if strings.Contains(body, `"slow-1"`) {
			<-release
		}
		w.WriteHeader(http.StatusAccepted)
	})
	defer close(release)
	client := initialized(t, server.url)

	write(t, client, `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"slow","n":"slow-1"}}`)
	server.waitSeen(t, "slow-1")
	write(t, client, `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"slow","n":"slow-2"}}`)
	write(t, client, `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"fast","n":"fast-1"}}`)
	write(t, client, `{"jsonrpc":"2.0","method":"x","params":{"n":"none-1"}}`)
	server.waitSeen(t, "fast-1")
	server.waitSeen(t, "none-1")
	for _, body := range server.seen() {
		if strings.Contains(body, "slow-2") {
			t.Fatal("slow-2 was POSTed while slow-1 was in flight")
		}
	}
	release <- struct{}{}
	server.waitSeen(t, "slow-2")
}

// TestClientCancellationFollowsItsRequest: a $/cancel_request waits behind
// the request it cancels.
func TestClientCancellationFollowsItsRequest(t *testing.T) {
	release := make(chan struct{})
	held := make(chan struct{}, 1)
	server := newLaneServer(t, func(w http.ResponseWriter, body string) {
		if strings.Contains(body, `"hold"`) {
			held <- struct{}{}
			<-release
		}
		w.WriteHeader(http.StatusAccepted)
	})
	client := initialized(t, server.url)

	// The session's lane is busy, so the request waits in it.
	write(t, client, `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"s","n":"hold"}}`)
	<-held
	write(t, client, `{"jsonrpc":"2.0","id":7,"method":"session/prompt","params":{"sessionId":"s","prompt":[]}}`)
	write(t, client, `{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId":7}}`)
	time.Sleep(50 * time.Millisecond)
	for _, body := range server.seen() {
		if strings.Contains(body, "cancel_request") {
			t.Fatal("the cancellation was POSTed ahead of its request")
		}
	}
	close(release)
	server.waitSeen(t, "cancel_request")
	seen := server.seen()
	prompt, cancel := -1, -1
	for i, body := range seen {
		switch {
		case strings.Contains(body, "session/prompt"):
			prompt = i
		case strings.Contains(body, "cancel_request"):
			cancel = i
		}
	}
	if prompt < 0 || cancel < prompt {
		t.Fatalf("POST order %q, want the prompt before its cancellation", seen)
	}
}

// TestClientRefusedRequestGetsAnErrorReply: an HTTP error that leaves the
// connection usable fails the request alone.
func TestClientRefusedRequestGetsAnErrorReply(t *testing.T) {
	server := newLaneServer(t, func(w http.ResponseWriter, body string) {
		if strings.Contains(body, `"refuse"`) {
			http.Error(w, `{"why":"busy"}`, http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	client := initialized(t, server.url)

	write(t, client, `{"jsonrpc":"2.0","id":3,"method":"refuse","params":{}}`)
	msg, err := readWithin(t, client)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"id":3`, `"code":-32603`, `"status":429`, `"why":"busy"`} {
		if !strings.Contains(string(msg), want) {
			t.Errorf("reply %s lacks %s", msg, want)
		}
	}
	write(t, client, `{"jsonrpc":"2.0","method":"x","params":{"n":"after"}}`)
	server.waitSeen(t, "after")
}

// TestClientConnectionFailureEndsTheTransport: a 401 ends the transport,
// for reading and for writing.
func TestClientConnectionFailureEndsTheTransport(t *testing.T) {
	server := newLaneServer(t, func(w http.ResponseWriter, body string) {
		http.Error(w, "no", http.StatusUnauthorized)
	})
	client := initialized(t, server.url)

	write(t, client, `{"jsonrpc":"2.0","id":3,"method":"x","params":{}}`)
	_, err := readWithin(t, client)
	if status, ok := errors.AsType[*StatusError](err); !ok || status.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ReadMessage = %v, want the 401", err)
	}
	if err := client.WriteMessage(t.Context(), jsontext.Value(`{"jsonrpc":"2.0","method":"x"}`)); err == nil {
		t.Fatal("WriteMessage succeeded after the transport failed")
	}
}

// TestClientCloseDropsRequests: Close aborts a request's POST, whose reply
// could no longer arrive, and refuses new requests.
func TestClientCloseDropsRequests(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	server := newLaneServer(t, func(w http.ResponseWriter, body string) {
		<-release // a server that never answers
	})
	client := initialized(t, server.url)

	write(t, client, `{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`)
	server.waitSeen(t, `"id":1`)
	closed := make(chan error, 1)
	go func() { closed <- client.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Errorf("Close = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close waited for a request's POST")
	}
}

// TestClientCloseSendsQueuedNotifications: Close waits for notifications,
// and gives up on them after closeDrainTimeout with an error.
func TestClientCloseSendsQueuedNotifications(t *testing.T) {
	t.Run("sent", func(t *testing.T) {
		server := newLaneServer(t, func(w http.ResponseWriter, body string) {
			time.Sleep(100 * time.Millisecond)
			w.WriteHeader(http.StatusAccepted)
		})
		client := initialized(t, server.url)
		write(t, client, `{"jsonrpc":"2.0","method":"x","params":{"n":"one"}}`)
		write(t, client, `{"jsonrpc":"2.0","method":"x","params":{"n":"two"}}`)
		if err := client.Close(); err != nil {
			t.Fatalf("Close = %v", err)
		}
		if got := len(server.seen()); got != 2 {
			t.Fatalf("%d notifications POSTed before Close returned, want 2", got)
		}
	})
	t.Run("timed out", func(t *testing.T) {
		defer func(d time.Duration) { closeDrainTimeout = d }(closeDrainTimeout)
		closeDrainTimeout = 100 * time.Millisecond
		release := make(chan struct{})
		defer close(release)
		server := newLaneServer(t, func(w http.ResponseWriter, body string) { <-release })
		client := initialized(t, server.url)
		write(t, client, `{"jsonrpc":"2.0","method":"x","params":{}}`)
		closed := make(chan error, 1)
		go func() { closed <- client.Close() }()
		select {
		case err := <-closed:
			if err == nil {
				t.Error("Close = nil although a notification was never sent")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Close did not give up on the notification")
		}
	})
}
