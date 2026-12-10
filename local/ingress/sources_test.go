package ingress

import (
	"strings"
	"testing"
)

func TestParseFeishuContent_Text(t *testing.T) {
	raw := `{"text":"96234173 用户充值没有到账 @木鱼"}`
	text, imgKeys, mentions := parseFeishuContent("text", raw)
	if text != "96234173 用户充值没有到账 @木鱼" {
		t.Fatalf("unexpected text: %s", text)
	}
	if len(imgKeys) != 0 {
		t.Fatalf("expected 0 images, got %d", len(imgKeys))
	}
	_ = mentions
}

func TestParseFeishuContent_PostDirect(t *testing.T) {
	raw := `{
		"title": "充值异常反馈",
		"content": [
			[
				{"tag": "img", "image_key": "img_v3_0217i_286423a4", "width": 724, "height": 1610}
			],
			[],
			[
				{"tag": "text", "text": "96234173 用户充值已经扣费 但是金币没有到账 辛苦核实一下", "style": []},
				{"tag": "at", "user_id": "@_user_1", "user_name": "木鱼", "style": []}
			]
		]
	}`

	text, imgKeys, mentions := parseFeishuContent("post", raw)
	t.Logf("parsed text: %s", text)
	t.Logf("parsed imgKeys: %v", imgKeys)
	t.Logf("parsed mentions: %v", mentions)

	if len(imgKeys) != 1 || imgKeys[0] != "img_v3_0217i_286423a4" {
		t.Fatalf("expected imgKeys [img_v3_0217i_286423a4], got %v", imgKeys)
	}
	if len(mentions) != 1 || mentions[0] != "木鱼" {
		t.Fatalf("expected mentions [木鱼], got %v", mentions)
	}
	if !strings.Contains(text, "充值异常反馈") || !strings.Contains(text, "96234173 用户充值已经扣费") || !strings.Contains(text, "@木鱼") {
		t.Fatalf("text missing required components: %s", text)
	}
	if strings.Contains(text, `{"tag":`) || strings.Contains(text, `image_key`) {
		t.Fatalf("text contains raw JSON fragments: %s", text)
	}
}

func TestFeishuUserResolution(t *testing.T) {
	feishuUserCacheMu.Lock()
	feishuUserCache["ou_4f33b66143dd9da3adf58238d9bd1908"] = "用户563887"
	feishuUserCache["ou_3189e55920f16b418cd05f6156998d6c"] = "木鱼"
	feishuUserCacheMu.Unlock()

	feishuUserCacheMu.RLock()
	name1 := feishuUserCache["ou_4f33b66143dd9da3adf58238d9bd1908"]
	name2 := feishuUserCache["ou_3189e55920f16b418cd05f6156998d6c"]
	feishuUserCacheMu.RUnlock()

	if name1 != "用户563887" || name2 != "木鱼" {
		t.Fatalf("feishu user resolution failed: name1=%s, name2=%s", name1, name2)
	}

	content := "辛苦看一下原因@_user_1 @_user_2"
	mentions := []struct {
		Key  string
		Name string
	}{
		{Key: "@_user_1", Name: "草莓熊"},
		{Key: "@_user_2", Name: "木鱼"},
	}
	for _, m := range mentions {
		content = strings.ReplaceAll(content, m.Key, "@"+m.Name+" ")
	}
	if !strings.Contains(content, "@草莓熊") || !strings.Contains(content, "@木鱼") {
		t.Fatalf("mention replacement failed: %s", content)
	}
}

func TestIsUserMentioned(t *testing.T) {
	mentions := []string{"木鱼", "李四"}
	plainText := "96234173 用户充值已扣费 @木鱼 辛苦查看"

	if !isUserMentioned("木鱼", mentions, plainText) {
		t.Fatalf("expected 木鱼 to be mentioned")
	}
	if !isUserMentioned("李四", mentions, plainText) {
		t.Fatalf("expected 李四 to be mentioned")
	}
	if isUserMentioned("张三", mentions, plainText) {
		t.Fatalf("expected 张三 NOT to be mentioned")
	}
}

func TestResolveFeishuDisplayName(t *testing.T) {
	feishuUserCacheMu.Lock()
	feishuUserCache["ou_test1"] = "用户563887"
	feishuUserCache["ou_test2"] = "木鱼"
	feishuUserCacheMu.Unlock()

	// 1. 命中别名字典映射 (脱敏的用户563887 -> 备用客服账号1)
	name1 := resolveFeishuDisplayName("ou_test1", "")
	if name1 != "备用客服账号1" {
		t.Fatalf("expected 备用客服账号1, got %s", name1)
	}

	// 2. 正常群昵称
	name2 := resolveFeishuDisplayName("ou_test2", "")
	if name2 != "木鱼" {
		t.Fatalf("expected 木鱼, got %s", name2)
	}

	// 3. 未知 open_id 截断保护
	name3 := resolveFeishuDisplayName("ou_8c9f1d545xxxxxxxxxxxx", "")
	if name3 != "ou_8c9f1d545" {
		t.Fatalf("expected ou_8c9f1d545, got %s", name3)
	}
}
