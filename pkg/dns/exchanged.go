package dns

import (
	"context"
	"net"
	"os"
	"time"
)

type exchanged struct {
	ctx      context.Context
	resolver Resolver
	answer   []byte
	deadline time.Time
}

var _ net.PacketConn = (*exchanged)(nil)

func (e *exchanged) Write(query []byte) (int, error) {
	ctx := e.ctx
	if !e.deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, e.deadline)
		defer cancel()
	}
	_, answer, err := e.resolver.exchange(ctx, query)
	if err != nil {
		return 0, err
	}
	e.answer = answer
	return len(query), nil
}

func (e *exchanged) Read(buf []byte) (int, error) {
	if e.answer == nil {
		return 0, os.ErrDeadlineExceeded
	}
	n := copy(buf, e.answer)
	e.answer = nil
	return n, nil
}

func (e *exchanged) ReadFrom(buf []byte) (int, net.Addr, error) {
	n, err := e.Read(buf)
	return n, e.RemoteAddr(), err
}

func (e *exchanged) WriteTo(query []byte, _ net.Addr) (int, error) { return e.Write(query) }

func (e *exchanged) Close() error { return nil }

func (e *exchanged) LocalAddr() net.Addr { return &net.UDPAddr{} }

func (e *exchanged) RemoteAddr() net.Addr { return &net.UDPAddr{} }

func (e *exchanged) SetDeadline(t time.Time) error {
	e.deadline = t
	return nil
}

func (e *exchanged) SetReadDeadline(time.Time) error { return nil }

func (e *exchanged) SetWriteDeadline(t time.Time) error { return e.SetDeadline(t) }
