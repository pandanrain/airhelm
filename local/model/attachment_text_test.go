package model

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractAndStripInlinePromptAttachments(t *testing.T) {
	home := t.TempDir()
	wsAssetDir := filepath.Join(home, "www", "workspace", "governance", ".agent_task_assets")
	if err := os.MkdirAll(wsAssetDir, 0755); err != nil {
		t.Fatal(err)
	}
	img1 := filepath.Join(wsAssetDir, "IMG_4317.png")
	img2 := filepath.Join(wsAssetDir, "IMG_4316.jpg")
	if err := os.WriteFile(img1, []byte("pngdata"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img2, []byte("jpgdata"), 0644); err != nil {
		t.Fatal(err)
	}

	raw := "原生app发起的队列内容不会在gov上显示吗？\n\n" +
		"[附件文件: IMG_4317.png, 位于本地工作区: " + img1 + "]\n" +
		"[附件文件: IMG_4316.jpg, 本地路径: " + img2 + "]\n" +
		"[附件文件: remote.webp, 访问地址: /api/agent/assets/view?key=agent_assets%2Ftask1%2Fremote.webp]"

	atts := ExtractPromptAttachments(home, raw)
	if len(atts) != 3 {
		t.Fatalf("expected 3 extracted attachments, got %d: %#v", len(atts), atts)
	}
	if atts[0].Name != "IMG_4317.png" || atts[0].Path != img1 || atts[0].Type != "image/png" {
		t.Fatalf("unexpected first attachment: %#v", atts[0])
	}
	if atts[1].Name != "IMG_4316.jpg" || atts[1].Path != img2 || atts[1].Type != "image/jpeg" {
		t.Fatalf("unexpected second attachment: %#v", atts[1])
	}
	if atts[2].Name != "remote.webp" || atts[2].Key != "agent_assets/task1/remote.webp" || atts[2].Type != "image/webp" {
		t.Fatalf("unexpected third attachment: %#v", atts[2])
	}

	cleaned := StripPromptAttachmentNotes(raw)
	if cleaned != "原生app发起的队列内容不会在gov上显示吗？" {
		t.Fatalf("unexpected cleaned prompt: %q", cleaned)
	}
}
