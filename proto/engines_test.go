package proto

import (
	"strings"
	"testing"
)

func TestExtractSmartTitleLengthAndTrimming(t *testing.T) {
	// Real-world support message > 45 runes and <= 120 runes should stay intact.
	msg := "[16:44:24] 备用客服账号1 (@木鱼): ID：87510640 平台：趣对聊 拉黑后用户仍然可以给对方送礼，请协助核查服务端是否存在拦截"
	got := ExtractSmartTitle(msg)
	if got != msg {
		t.Fatalf("expected title under %d runes preserved verbatim,\ngot:  %q\nwant: %q", maxSmartTitleRunes, got, msg)
	}

	// Overlong input (> 120 runes) should truncate cleanly without trailing space before "...".
	longMsg := strings.Repeat("问题排查 ", 40)
	gotLong := ExtractSmartTitle(longMsg)
	if !strings.HasSuffix(gotLong, "...") {
		t.Fatalf("expected overlong title truncated with ellipsis, got %q", gotLong)
	}
	if strings.HasSuffix(gotLong, " ...") {
		t.Fatalf("expected no trailing space before ellipsis, got %q", gotLong)
	}
	if len([]rune(gotLong)) > maxSmartTitleRunes+3 {
		t.Fatalf("title rune length %d exceeds max %d+3", len([]rune(gotLong)), maxSmartTitleRunes)
	}
}
