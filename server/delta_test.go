package server

import (
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func TestBuildTaskDelta_StreamingAppendAndOmitUnchangedDiff(t *testing.T) {
	prev := &proto.Task{
		ID:          "t-1",
		Status:      "RUNNING",
		DiffSummary: "diff --git a/a.go b/a.go\n+hello\n",
		ChatHistory: []proto.ChatMessage{
			{Role: "user", Content: "fix bug"},
			{
				Role:    "assistant",
				Content: "working",
				Parts: []proto.ChatPart{
					{ID: "p1", Kind: "text", Text: "step 1"},
				},
			},
		},
	}
	next := &proto.Task{
		ID:          "t-1",
		Status:      "RUNNING",
		DiffSummary: "diff --git a/a.go b/a.go\n+hello\n",
		ChatHistory: []proto.ChatMessage{
			{Role: "user", Content: "fix bug"},
			{
				Role:    "assistant",
				Content: "working harder",
				Parts: []proto.ChatPart{
					{ID: "p1", Kind: "text", Text: "step 1 + more"},
				},
			},
		},
	}

	delta, ok := buildTaskDelta(prev, next)
	if !ok {
		t.Fatalf("expected delta frame for in-place tail update, got fallback")
	}
	if delta.BaseHistoryCount != 2 || delta.ReplaceFrom != 1 {
		t.Fatalf("unexpected history bounds: base=%d replaceFrom=%d", delta.BaseHistoryCount, delta.ReplaceFrom)
	}
	if len(delta.TailMessages) != 1 || delta.TailMessages[0].Content != "working harder" {
		t.Fatalf("unexpected tail messages: %+v", delta.TailMessages)
	}
	if delta.DiffChanged || delta.DiffSummary != "" {
		t.Fatalf("expected unchanged DiffSummary to be omitted, got changed=%v diff=%q", delta.DiffChanged, delta.DiffSummary)
	}
}

func TestBuildTaskDelta_IncludesDiffWhenChanged(t *testing.T) {
	prev := &proto.Task{
		ID:          "t-2",
		Status:      "RUNNING",
		DiffSummary: "old diff",
		ChatHistory: []proto.ChatMessage{
			{Role: "user", Content: "hi"},
			{Role: "assistant", Content: "a"},
		},
	}
	next := &proto.Task{
		ID:          "t-2",
		Status:      "RUNNING",
		DiffSummary: "new diff",
		ChatHistory: []proto.ChatMessage{
			{Role: "user", Content: "hi"},
			{Role: "assistant", Content: "ab"},
		},
	}

	delta, ok := buildTaskDelta(prev, next)
	if !ok {
		t.Fatalf("expected delta frame when diff changes")
	}
	if !delta.DiffChanged || delta.DiffSummary != "new diff" {
		t.Fatalf("expected DiffChanged=true and DiffSummary='new diff', got changed=%v diff=%q", delta.DiffChanged, delta.DiffSummary)
	}
}

func TestBuildTaskDelta_FallbacksOnEdgeCases(t *testing.T) {
	base := &proto.Task{
		ID: "t-edge",
		ChatHistory: []proto.ChatMessage{
			{Role: "user", Content: "u1", Parts: []proto.ChatPart{{ID: "p1", Status: "completed", Text: "abc"}}},
			{Role: "assistant", Content: "a1"},
		},
	}

	// 1. Nil prev or empty history -> fallback
	if _, ok := buildTaskDelta(nil, base); ok {
		t.Fatalf("expected fallback when prev is nil")
	}
	if _, ok := buildTaskDelta(&proto.Task{ID: "t-edge"}, base); ok {
		t.Fatalf("expected fallback when prev has empty ChatHistory")
	}

	// 2. History shrink -> fallback
	shrunk := &proto.Task{ID: "t-edge", ChatHistory: base.ChatHistory[:1]}
	if _, ok := buildTaskDelta(base, shrunk); ok {
		t.Fatalf("expected fallback when history shrinks")
	}

	// 3. Large growth (> 2 messages) -> fallback
	grown := &proto.Task{
		ID: "t-edge",
		ChatHistory: append(append([]proto.ChatMessage{}, base.ChatHistory...),
			proto.ChatMessage{Role: "user", Content: "u2"},
			proto.ChatMessage{Role: "assistant", Content: "a2"},
			proto.ChatMessage{Role: "user", Content: "u3"},
		),
	}
	if _, ok := buildTaskDelta(base, grown); ok {
		t.Fatalf("expected fallback when history grows by >2 messages")
	}

	// 4. Prefix part status mutation -> fallback
	prefixMutated := &proto.Task{
		ID: "t-edge",
		ChatHistory: []proto.ChatMessage{
			{Role: "user", Content: "u1", Parts: []proto.ChatPart{{ID: "p1", Status: "failed", Text: "abc"}}},
			{Role: "assistant", Content: "a1 updated"},
		},
	}
	if _, ok := buildTaskDelta(base, prefixMutated); ok {
		t.Fatalf("expected fallback when prefix message part status mutates")
	}

	// 5. LogSummary length change -> fallback
	logChanged := &proto.Task{
		ID:          "t-edge",
		LogSummary:  []string{"new log"},
		ChatHistory: base.ChatHistory,
	}
	if _, ok := buildTaskDelta(base, logChanged); ok {
		t.Fatalf("expected fallback when LogSummary length changes")
	}
}
