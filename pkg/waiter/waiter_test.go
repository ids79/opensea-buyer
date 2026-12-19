package waiter_test

import (
	"context"
	"fmt"
	"opensea-buyer/pkg/otel"
	"opensea-buyer/pkg/waiter"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func Test_waiters(t *testing.T) {
	otel.SilentModeInit()
	ctx := waiter.Init(context.Background())
	num := 0

	go func() {
		<-time.After(100 * time.Millisecond)
		for {
			waiter.Wait(ctx)
			num = num + 1
			<-time.After(100 * time.Millisecond)
		}
	}()
	time.Sleep(550 * time.Millisecond)
	waiter.Block(ctx)
	time.Sleep(500 * time.Millisecond)
	waiter.Unblock(ctx)
	time.Sleep(500 * time.Millisecond)
	fmt.Println(num)
	require.Equal(t, 10, num)
}

func Test_asinc(t *testing.T) {
	otel.SilentModeInit()
	ctx := waiter.Init(context.Background())
	for range 100 {
		go func() {
			_ = waiter.Block(ctx)
			<-time.After(10 * time.Millisecond)
			waiter.Unblock(ctx)
		}()
	}
	time.Sleep(1500 * time.Millisecond)
}

func Test_asinc2(t *testing.T) {
	otel.SilentModeInit()
	ctx := waiter.Init(context.Background())
	for range 100 {
		go func() {
			ch := waiter.Block(ctx)
			<-time.After(10 * time.Millisecond)
			close(ch)
		}()
	}
	time.Sleep(1500 * time.Millisecond)
}

func Test_time(t *testing.T) {
	otel.SilentModeInit()
	ctx := waiter.Init(context.Background())
	now := time.Now()
	waiter.Wait(ctx)
	require.Less(t, time.Since(now), time.Microsecond)
}
