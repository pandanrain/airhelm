package context

import (
	"context"
	"testing"
	"time"
)

func TestTaskCoordinator_CancelsAndShutdown(t *testing.T) {
	coord := GetCoordinator()

	// 1. 注册取消句柄
	ctx, cancel := context.WithCancel(context.Background())
	unreg := coord.RegisterCancel("TASK-101", cancel)

	// 2. 取消该任务的旁路操作
	coord.CancelTaskOps("TASK-101")
	select {
	case <-ctx.Done():
		// OK
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("CancelTaskOps 未能成功触发 Context 取消")
	}
	unreg()

	// 3. 注册第二个任务并广播取消
	ctx2, cancel2 := context.WithCancel(context.Background())
	_ = coord.RegisterCancel("TASK-102", cancel2)
	coord.CancelAllOps()
	select {
	case <-ctx2.Done():
		// OK
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("CancelAllOps 未能成功触发全局 Context 取消")
	}

	// 4. 关机门禁状态
	if coord.IsShuttingDown() {
		t.Fatalf("关机前 IsShuttingDown 应为 false")
	}
	coord.BeginShutdown()
	if !coord.IsShuttingDown() {
		t.Fatalf("BeginShutdown 后 IsShuttingDown 应为 true")
	}
}
