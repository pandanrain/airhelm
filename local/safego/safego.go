package safego

import (
	"log"
	"runtime/debug"
)

// Go runs the given function in a new goroutine wrapped with panic recovery.
// If the goroutine panics, the stack trace and error are safely logged,
// preventing the entire server or daemon process from crashing.
func Go(fn func()) {
	if fn == nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("🚨 [safego] recovered unexpected panic in background goroutine: %v\n%s", r, debug.Stack())
			}
		}()
		fn()
	}()
}

// GoWithHandler runs the given function in a new goroutine with custom panic handling.
func GoWithHandler(fn func(), onPanic func(r any)) {
	if fn == nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("🚨 [safego] recovered unexpected panic in background goroutine: %v\n%s", r, debug.Stack())
				if onPanic != nil {
					onPanic(r)
				}
			}
		}()
		fn()
	}()
}
