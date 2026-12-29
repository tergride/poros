package jsonrpc

import (
	"encoding/json"
	"io"
	"log"
	"sync"
	"sync/atomic"
)

// Conn is one peer. Writes are serialized, so handlers and Notify can run at the same time.
type Conn struct {
	rw      io.ReadWriteCloser
	writeMu sync.Mutex
	closed  atomic.Bool
}

func NewConn(rw io.ReadWriteCloser) *Conn {
	return &Conn{rw: rw}
}

func (c *Conn) close() {
	if c.closed.CompareAndSwap(false, true) {
		c.rw.Close()
	}
}

// Notify sends one event on the reply stream.
func (c *Conn) Notify(method string, params any) {
	if err := c.write(notification{JSONRPC: "2.0", Method: method, Params: params}); err != nil {
		log.Printf("jsonrpc: notify %s: %v", method, err)
	}
}

func (c *Conn) write(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed.Load() {
		return io.ErrClosedPipe
	}
	n, err := c.rw.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		// A partial frame cannot be followed by another reply. Unblock the reader as well.
		c.close()
	}
	return err
}

func (c *Conn) reply(id json.RawMessage, result any, rpcErr *Error) error {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	resp := response{JSONRPC: "2.0", ID: id, Error: rpcErr}
	var encodeErr error
	if rpcErr == nil {
		data, err := json.Marshal(result)
		if err != nil {
			encodeErr = err
			resp.Error = &Error{Code: CodeInternal, Message: err.Error()}
		} else {
			resp.Result = data
		}
	}
	if err := c.write(resp); err != nil {
		log.Printf("jsonrpc: reply: %v", err)
		return err
	}
	return encodeErr
}
