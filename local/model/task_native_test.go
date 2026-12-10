package model

import "testing"

func TestAllowsNativeActionUsesReportedCapabilities(t *testing.T) {
	task := &Task{
		ID: "codebuddy:fixture", NativeControl: "readonly",
		NativeCapabilities: &NativeCapabilities{Send: true, Queue: true, CancelQueue: true},
	}
	if !task.AllowsNativeAction("prompt") || !task.AllowsNativeAction("cancel_queue") {
		t.Fatal("reported capabilities must allow prompt and queue cancellation")
	}
	if task.AllowsNativeAction("steer") || task.AllowsNativeAction("start_queue") || task.AllowsNativeAction("stop") {
		t.Fatal("actions absent from the capability snapshot must remain blocked")
	}
	if !task.AllowsNativeAction("update_runtime") {
		t.Fatal("runtime selection must remain writable independently of host state")
	}
}
