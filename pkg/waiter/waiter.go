package waiter

import (
	"context"
	"sync/atomic"
)

type waiterCtxKey struct{}

type Waiter struct {
	ch atomic.Value
}

func Init(ctx context.Context) context.Context {
	waiter := Waiter{}
	closedchan := make(chan struct{})
	close(closedchan)
	waiter.ch.Store(closedchan)

	return context.WithValue(ctx, waiterCtxKey{}, &waiter)
}

func Block(ctx context.Context) chan struct{} {
	waiter, ok := ctx.Value(waiterCtxKey{}).(*Waiter)
	if ok {
		for {
			sh_old := waiter.wait()

			ch_new := waiter.block(sh_old)
			if ch_new != nil {
				return ch_new
			}
		}
	}

	return nil
}

func (w *Waiter) block(sh_old chan struct{}) chan struct{} {
	ch_new := make(chan struct{})
	if w.ch.CompareAndSwap(sh_old, ch_new) {
		return ch_new
	}

	return nil
}

func Unblock(ctx context.Context) {
	waiter, ok := ctx.Value(waiterCtxKey{}).(*Waiter)
	if ok {
		waiter.unblock()
	}
}

func (w *Waiter) unblock() {
	ch, ok := w.ch.Load().(chan struct{})
	if ok {
		close(ch)
	}
}

func Wait(ctx context.Context) {
	waiter, ok := ctx.Value(waiterCtxKey{}).(*Waiter)
	if ok {
		waiter.wait()
	}
}

func (w *Waiter) wait() chan struct{} {
	ch, ok := w.ch.Load().(chan struct{})
	if ok {
		<-ch

		return ch
	}

	return nil
}
