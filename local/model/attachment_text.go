package model

import (
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	inlineAttachmentNoteRe = regexp.MustCompile(`\[附件文件:\s*([^,\]]+?)\s*,\s*(?:位于本地工作区|本地路径|访问地址)\s*:\s*([^\]]+?)\s*\]`)
	inlineAttachmentLineRe = regexp.MustCompile(`(?m)^[ \t]*\[附件文件:\s*[^,\]]+?\s*,\s*(?:位于本地工作区|本地路径|访问地址)\s*:\s*[^\]]+?\s*\][ \t]*\r?\n?`)
)

// GuessAttachmentMIME returns an appropriate MIME type for common attachment extensions.
func GuessAttachmentMIME(name string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".bmp":
		return "image/bmp"
	case ".pdf":
		return "application/pdf"
	}
	if ext != "" {
		if detected := mime.TypeByExtension(ext); detected != "" {
			return detected
		}
	}
	return "application/octet-stream"
}

// ExtractPromptAttachments extracts attachments injected into user prompts via
// `[附件文件: <name>, 位于本地工作区|本地路径|访问地址: <target>]` or legacy `[附件材料]:`.
func ExtractPromptAttachments(home, rawText string) []TaskAttachment {
	if strings.TrimSpace(rawText) == "" {
		return nil
	}

	var atts []TaskAttachment
	seen := make(map[string]bool)
	addUnique := func(att TaskAttachment) {
		dedupKey := att.Key + "|" + att.Path + "|" + att.URL
		if dedupKey == "||" || seen[dedupKey] {
			return
		}
		seen[dedupKey] = true
		atts = append(atts, att)
	}

	for _, match := range inlineAttachmentNoteRe.FindAllStringSubmatch(rawText, -1) {
		if len(match) < 3 {
			continue
		}
		name := strings.TrimSpace(match[1])
		target := strings.TrimSpace(match[2])
		if target == "" {
			continue
		}
		if name == "" {
			name = filepath.Base(target)
		}
		mimeType := GuessAttachmentMIME(name)

		if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "/api/agent/assets/view") {
			key := ""
			if u, err := url.Parse(target); err == nil {
				key = strings.TrimSpace(u.Query().Get("key"))
			}
			addUnique(TaskAttachment{
				Name:       name,
				Type:       mimeType,
				Key:        key,
				URL:        target,
				PreviewURL: target,
			})
			continue
		}

		cleanPath := strings.TrimPrefix(target, "file://")
		absPath := resolvePromptAssetPath(home, cleanPath)
		if absPath == "" || IsProtectedUserPathForHome(home, absPath) {
			continue
		}
		if fi, err := os.Stat(absPath); err == nil && fi.Mode().IsRegular() {
			addUnique(TaskAttachment{
				Name: name,
				Size: fi.Size(),
				Type: mimeType,
				Path: absPath,
				URL:  absPath,
			})
		}
	}

	if idx := strings.Index(rawText, "[附件材料]:"); idx >= 0 {
		sub := rawText[idx:]
		parts := strings.FieldsFunc(sub, func(r rune) bool {
			return r == ' ' || r == '\t' || r == '\n' || r == ',' || r == '，' || r == '；' || r == ';'
		})
		for _, p := range parts {
			p = strings.Trim(p, "()[]{}<>\"'`")
			if !strings.HasPrefix(p, ".agent_task_assets/") {
				continue
			}
			absPath := resolvePromptAssetPath(home, p)
			if absPath == "" || IsProtectedUserPathForHome(home, absPath) {
				continue
			}
			if fi, err := os.Stat(absPath); err == nil && fi.Mode().IsRegular() {
				name := filepath.Base(absPath)
				addUnique(TaskAttachment{
					Name: name,
					Size: fi.Size(),
					Type: GuessAttachmentMIME(name),
					Path: absPath,
					URL:  absPath,
				})
			}
		}
	}

	return atts
}

func resolvePromptAssetPath(home, candidate string) string {
	clean := filepath.Clean(strings.TrimSpace(candidate))
	if clean == "" || clean == "." {
		return ""
	}
	if filepath.IsAbs(clean) {
		return clean
	}
	if home == "" {
		return ""
	}
	wsDir := filepath.Join(home, "www", "workspace")
	if entries, err := os.ReadDir(wsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				cand := filepath.Join(wsDir, e.Name(), clean)
				if _, err := os.Stat(cand); err == nil {
					return cand
				}
			}
		}
	}
	cand := filepath.Join(home, clean)
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return ""
}

// StripPromptAttachmentNotes removes internal attachment metadata markers injected
// for headless CLI execution before displaying the user prompt in the UI.
func StripPromptAttachmentNotes(text string) string {
	if text == "" {
		return ""
	}
	cleaned := inlineAttachmentLineRe.ReplaceAllString(text, "")
	cleaned = inlineAttachmentNoteRe.ReplaceAllString(cleaned, "")
	if idx := strings.Index(cleaned, "[附件材料]"); idx != -1 {
		cleaned = cleaned[:idx]
	}
	return strings.TrimSpace(cleaned)
}
