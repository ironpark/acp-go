package acphttp

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ironpark/acp-go/internal/jsonrpc"
)

// closeDrainTimeout is how long Close waits for the queued notifications and
// responses before it gives up on them. A variable so tests can shorten it.
var closeDrainTimeout = 10 * time.Second

// postLane holds the messages of one session, or of no session, that wait
// for their POST. One goroutine POSTs them in order.
type postLane struct {
	queue []queuedPost
}

// queuedPost is a message waiting in a lane.
type queuedPost struct {
	data    jsontext.Value
	request bool
	id      jsontext.Value // a request's id
	key     string         // its canonical key
	session string         // the session header to send, if any
}

// enqueue puts a message in its lane. Messages for one session, and messages
// that belong to no session, are POSTed one at a time in write order;
// different lanes do not wait for each other. A cancellation follows the
// request it cancels while that request is still queued or being POSTed.
func (t *ClientTransport) enqueue(data jsontext.Value, e envelope) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.stopped:
		return ErrTransportClosed
	case t.failure != nil:
		return t.failure
	case t.connectionID == "":
		return fmt.Errorf("acp: %s sent before initialize", e.Method)
	case t.closing && e.isRequest():
		return errors.New("acp: transport is closing")
	}

	p := queuedPost{data: data, request: e.isRequest()}
	session := e.paramsSession()
	lane := session
	switch {
	case e.isResponse():
		key := e.idKey()
		if s, ok := t.responseSessions[key]; ok {
			lane = s
			delete(t.responseSessions, key)
		}
	case e.Method == jsonrpc.CancelRequestMethod && !p.request:
		if l, ok := t.requestLanes[cancelledRequestKey(e.Params)]; ok {
			lane = l
		}
	}
	if sessionScopedMethods[e.Method] && session != "" {
		p.session = session
	}
	if p.request {
		p.id = e.ID.Clone()
		p.key = e.idKey()
		t.requestLanes[p.key] = lane
		if reattachMethods[e.Method] && session != "" {
			t.pendingLoads[p.key] = session
		}
	}

	l := t.lanes[lane]
	if l == nil {
		l = &postLane{}
		t.lanes[lane] = l
		t.posts.Go(func() { t.runLane(lane, l) })
	}
	l.queue = append(l.queue, p)
	return nil
}

// cancelledRequestKey is the key of the request a $/cancel_request names.
func cancelledRequestKey(params jsontext.Value) string {
	var p struct {
		RequestID jsontext.Value `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil || len(p.RequestID) == 0 {
		return ""
	}
	return jsonrpc.IDKey(p.RequestID)
}

// runLane POSTs the messages of lane until it is empty, or the transport
// stops or fails, which discards the rest.
func (t *ClientTransport) runLane(lane string, l *postLane) {
	for {
		t.mu.Lock()
		if len(l.queue) == 0 || t.failure != nil || t.stopped {
			for _, p := range l.queue {
				if p.request {
					delete(t.requestLanes, p.key)
				} else {
					t.discarded = true
				}
			}
			delete(t.lanes, lane)
			if len(t.lanes) == 0 && t.idle != nil {
				close(t.idle)
				t.idle = nil
			}
			t.mu.Unlock()
			return
		}
		p := l.queue[0]
		l.queue = l.queue[1:]
		connectionID := t.connectionID
		// Closing drops requests: nothing would be left to receive replies.
		drop := p.request && t.closing
		t.mu.Unlock()

		if !drop {
			t.deliver(connectionID, p)
		}
		if p.request {
			t.mu.Lock()
			delete(t.requestLanes, p.key)
			t.mu.Unlock()
		}
	}
}

// deliver POSTs one queued message. A request the server refuses with an
// HTTP status that leaves the connection usable gets a JSON-RPC error reply
// of its own; any other failure ends the transport.
func (t *ClientTransport) deliver(connectionID string, p queuedPost) {
	ctx := t.postCtx
	if p.request {
		ctx = t.requestCtx
	}
	header := http.Header{ConnectionIDHeader: {connectionID}}
	if p.session != "" {
		header.Set(SessionIDHeader, p.session)
	}
	resp, err := t.post(ctx, p.data, header)
	if err == nil {
		err = t.accepted(resp)
	}
	if err == nil {
		return
	}
	if ctx.Err() != nil {
		// Closing dropped the request, or stopping cut the message off.
		if !p.request {
			t.mu.Lock()
			t.discarded = true
			t.mu.Unlock()
		}
		return
	}
	if status, ok := errors.AsType[*StatusError](err); ok && p.request && !connectionFailure(status.StatusCode) {
		t.receive(requestError(p.id, status))
		return
	}
	if !p.request {
		t.mu.Lock()
		t.discarded = true
		t.mu.Unlock()
	}
	t.fail(err)
}

// connectionFailure reports a POST status that means the whole connection is
// unusable: the credentials were refused, or the server no longer knows it.
func connectionFailure(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		return true
	}
	return false
}

// requestError is the JSON-RPC error reply to a request whose POST failed,
// carrying the HTTP status and body as data.
func requestError(id jsontext.Value, status *StatusError) jsontext.Value {
	body := jsontext.Value(status.Body)
	if !body.IsValid() || len(body) == 0 {
		quoted, _ := json.Marshal(string(status.Body))
		body = quoted
	}
	data, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    jsonrpc.CodeInternalError,
			"message": status.Error(),
			"data":    map[string]any{"status": status.StatusCode, "body": body},
		},
	})
	return data
}

// fail ends the transport after a delivery failure: ReadMessage reports err
// once the messages already received are read, later writes fail with it,
// and the POSTs still queued or in flight are abandoned.
func (t *ClientTransport) fail(err error) {
	t.mu.Lock()
	first := t.failure == nil && !t.stopped
	if first {
		t.failure = err
		close(t.failed)
	}
	t.mu.Unlock()
	if first {
		t.stopPosts()
	}
}

// drain refuses new requests, drops the queued ones, and waits for the
// queued notifications and responses to be sent.
func (t *ClientTransport) drain() error {
	t.mu.Lock()
	t.closing = true
	t.mu.Unlock()
	t.cancelRequests()

	timer := time.NewTimer(closeDrainTimeout)
	defer timer.Stop()
	for {
		t.mu.Lock()
		if len(t.lanes) == 0 {
			failure, discarded := t.failure, t.discarded
			t.mu.Unlock()
			if discarded {
				return cmp.Or(failure, errors.New("acp: a queued message was not sent"))
			}
			return nil
		}
		if t.idle == nil {
			t.idle = make(chan struct{})
		}
		idle := t.idle
		t.mu.Unlock()

		select {
		case <-idle:
		case <-timer.C:
			err := fmt.Errorf("acp: queued messages were not sent within %s of closing", closeDrainTimeout)
			t.mu.Lock()
			t.discarded = true
			t.mu.Unlock()
			t.fail(err)
			return err
		}
	}
}
