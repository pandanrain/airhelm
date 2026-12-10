package safego

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestGo_RecoversPanic(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)

	// Go should safely catch this panic and not terminate the process
	Go(func() {
		defer wg.Done()
		panic("simulated fatal background crash")
	})

	wg.Wait()
}

func TestGoWithHandler_CallsHandlerOnPanic(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)

	var caught atomic.Bool
	GoWithHandler(func() {
		panic("boom")
	}, func(r any) {
		defer wg.Done()
		if r == "boom" {
			caught.Store(true)
		}
	})

	wg.Wait()
	if !caught.Load() {
		t.Fatalf("expected onPanic callback to catch panic")
	}
}

func TestGo_RunsNormally(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)

	var executed atomic.Bool
	Go(func() {
		defer wg.Done()
		executed.Store(true)
	})

	wg.Wait()
	if !executed.Load() {
		t.Fatalf("expected normal execution")
	}
}
