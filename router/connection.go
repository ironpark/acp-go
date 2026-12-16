package router

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"sync"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp1"
	"github.com/ironpark/acp-go/acp2"
	"github.com/ironpark/acp-go/internal/jsonrpc"
)

// connection routes the messages of one client connection.
//
// Messages go to the active route. While a repeated initialize for the other
// version is pending, they go to the candidate route handling it, and the
// active route stays open in case the candidate fails.
type connection struct {
	router *ProtocolRouter
	client acp.Transport

	// ctx runs the routes; stopRead ends the read loop once the route in use
	// stops by itself.
	ctx      context.Context
	stopRead context.CancelFunc
	routes   sync.WaitGroup

	// writeMu keeps the routes' output and the router's own error responses
	// in order on the client transport.
	writeMu sync.Mutex

	mu        sync.Mutex
	active    *route
	candidate *route
	// pending is the forwarded initialize whose response the client waits for.
	pending *pendingInitialize
	// initialized reports whether an initialize has succeeded.
	initialized bool
	// stopped is the route in use that stopped by itself, ending the
	// connection.
	stopped *route

	// otherRequestSeen reports whether the client sent a request other than
	// initialize after one succeeded, which ends repeats. Only the read loop
	// touches it.
	otherRequestSeen bool
}

type pendingInitialize struct {
	route *route
	id    string // canonical id key
}

// route is a connection the router opened to one implementation. It is the
// transport that implementation's façade connection runs on.
type route struct {
	conn    *connection
	version int

	in        chan jsontext.Value // client messages, unbuffered
	inputDone chan struct{}       // closed when the input ends
	inputErr  error               // why, or nil for EOF
	endInput  sync.Once
	done      chan struct{} // closed when the façade connection stops
	err       error         // what its Start returned

	// retired reports whether the router stopped using this route: its input
	// is closed and its output dropped. Guarded by conn.mu.
	retired bool
}

func (r *ProtocolRouter) serve(ctx context.Context, client acp.Transport) error {
	ctx, cancel := context.WithCancel(ctx)
	readCtx, stopRead := context.WithCancel(ctx)
	c := &connection{router: r, client: client, ctx: ctx, stopRead: stopRead}
	defer func() {
		cancel()
		c.routes.Wait()
	}()

	err := c.read(readCtx)
	if readCtx.Err() != nil && ctx.Err() == nil {
		err = nil // a route stopped by itself
	}
	c.mu.Lock()
	stopped := c.stopped
	inUse := []*route{c.active, c.candidate}
	c.mu.Unlock()
	if stopped != nil {
		return stopped.err
	}

	// The client hung up, its transport failed or ctx ended: end the input of
	// the routes in use and let them flush their output.
	if errors.Is(err, io.EOF) {
		err = nil
	}
	for _, rt := range inUse {
		if rt != nil {
			rt.closeInput(err)
		}
	}
	for _, rt := range inUse {
		if rt != nil {
			<-rt.done
		}
	}
	c.mu.Lock()
	active := c.active
	c.mu.Unlock()
	if active != nil {
		return active.err
	}
	return err
}

// read forwards client messages until the client hangs up or a route in use
// stops.
func (c *connection) read(ctx context.Context) error {
	for {
		data, err := c.client.ReadMessage(ctx)
		if err != nil {
			return err
		}
		if len(data) == 0 {
			continue
		}
		if err := c.receive(ctx, data); err != nil {
			return err
		}
	}
}

// receive routes one client message.
func (c *connection) receive(ctx context.Context, data jsontext.Value) error {
	// Messages are inspected only while an initialize may still be
	// negotiated; after that they pass through undecoded.
	var msg wireMessage
	decoded := false
	if !c.otherRequestSeen {
		decoded = data.Kind() == '{' && json.Unmarshal(data, &msg) == nil
	}

	c.mu.Lock()
	rt := c.candidate
	if rt == nil {
		rt = c.active
	}
	negotiate := rt == nil || (decoded && c.shouldNegotiate(&msg))
	c.mu.Unlock()

	if negotiate {
		decision := c.router.routeInitialize(data)
		if decision.reject != nil {
			// A message that does not initialize the connection leaves it as
			// it was: the client may send initialize again.
			return c.writeError(ctx, decision.reject.id, decision.reject.err)
		}
		if decision.message == nil {
			return nil // ignored
		}
		c.mu.Lock()
		if c.active != nil && c.active.version == decision.version {
			rt = c.active
		} else {
			rt = c.openRoute(decision.version)
			if c.active != nil {
				c.candidate = rt
			} else {
				c.active = rt
			}
		}
		c.pending = &pendingInitialize{route: rt, id: jsonrpc.IDKey(decision.id)}
		c.mu.Unlock()
		data = decision.message
	}

	// The send completes once the implementation reads the message, so the
	// router never reads the client faster than the implementation does.
	select {
	case rt.in <- data:
	case <-rt.done: // a retired route; a route in use ends the read loop
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

// shouldNegotiate reports whether msg is a repeated initialize to negotiate
// instead of forward, and records a request that ends repeats. c.mu is held.
func (c *connection) shouldNegotiate(msg *wireMessage) bool {
	if c.otherRequestSeen || msg.Method == "" || len(msg.ID) == 0 {
		return false
	}
	if msg.Method != initializeMethod {
		// Requests sent before an initialize succeeded do not count.
		c.otherRequestSeen = c.initialized
		return false
	}
	// A repeat sent before the previous response goes to the implementation
	// handling the previous initialize.
	return c.pending == nil
}

// openRoute connects the implementation for version. c.mu is held.
func (c *connection) openRoute(version int) *route {
	rt := &route{
		conn:      c,
		version:   version,
		in:        make(chan jsontext.Value),
		inputDone: make(chan struct{}),
		done:      make(chan struct{}),
	}
	r := c.router
	c.routes.Go(func() {
		if version == 2 {
			rt.err = acp2.NewAgentSideConnection(r.v2, rt, r.opts...).Start(c.ctx)
		} else {
			rt.err = acp1.NewAgentSideConnection(r.v1, rt, r.opts...).Start(c.ctx)
		}
		close(rt.done)

		c.mu.Lock()
		inUse := !rt.retired && c.stopped == nil
		if inUse {
			c.stopped = rt
		}
		c.mu.Unlock()
		if inUse {
			c.stopRead()
		}
	})
	return rt
}

// trackInitializeResponse applies the result of the pending initialize when
// rt answers it. It runs before the client receives the response, so the
// client's next message is routed with the result in effect. c.mu is held.
func (c *connection) trackInitializeResponse(rt *route, data jsontext.Value) {
	p := c.pending
	if p == nil || p.route != rt {
		return
	}
	var msg wireMessage
	if json.Unmarshal(data, &msg) != nil || msg.Method != "" || len(msg.ID) == 0 || jsonrpc.IDKey(msg.ID) != p.id {
		return
	}
	c.pending = nil
	succeeded := len(msg.Result) > 0
	c.initialized = c.initialized || succeeded
	if rt != c.candidate {
		return
	}
	c.candidate = nil
	if succeeded {
		c.retire(c.active)
		c.active = rt
	} else {
		c.retire(rt)
	}
}

// retire stops using rt and closes its input. c.mu is held.
func (c *connection) retire(rt *route) {
	rt.retired = true
	rt.closeInput(nil)
}

// writeError answers a client request the router rejects itself.
func (c *connection) writeError(ctx context.Context, id jsontext.Value, reqErr *acp.RequestError) error {
	data, err := encodeError(id, reqErr)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.client.WriteMessage(ctx, data)
}

func (rt *route) closeInput(err error) {
	rt.endInput.Do(func() {
		rt.inputErr = err
		close(rt.inputDone)
	})
}

// ReadMessage hands the implementation the next client message.
func (rt *route) ReadMessage(ctx context.Context) (jsontext.Value, error) {
	select {
	case data := <-rt.in:
		return data, nil
	case <-rt.inputDone:
		if rt.inputErr != nil {
			return nil, rt.inputErr
		}
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// WriteMessage forwards the implementation's output to the client, or drops
// it once the route is retired.
func (rt *route) WriteMessage(ctx context.Context, data jsontext.Value) error {
	c := rt.conn
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	if rt.retired {
		c.mu.Unlock()
		return nil
	}
	c.trackInitializeResponse(rt, data)
	c.mu.Unlock()
	return c.client.WriteMessage(ctx, data)
}

// Close is a no-op: the router owns the client transport.
func (rt *route) Close() error { return nil }
