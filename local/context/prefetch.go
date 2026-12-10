package context

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// AppendCorrectionToTaskPromptFile 向已有的 .agent_task.md 追加人工纠正指引
func AppendCorrectionToTaskPromptFile(worktreeDir, prompt string, version int) error {
	targetFile := filepath.Join(worktreeDir, ".agent_task.md")
	entry := fmt.Sprintf("\n\n---\n\n### 💡 人工纠正指引 (版本 v%d - %s)\n%s\n", version, time.Now().Format("2006-01-02 15:04:05"), prompt)
	f, err := os.OpenFile(targetFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(entry)
	return err
}
