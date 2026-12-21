package brokerclient

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/proto"
)

func (c *BrokerClient) recordEphemeralACK(id, action, status, errMsg string, result json.RawMessage) {
	ack := model.ActionACK{
		ID:        id,
		Action:    action,
		Status:    status,
		Error:     errMsg,
		Result:    result,
		Timestamp: time.Now().Unix(),
	}
	c.ackMu.Lock()
	c.ackQueue = append(c.ackQueue, ack)
	c.ackMu.Unlock()

	c.inFlightMu.Lock()
	c.completedACKs[id] = ack
	c.inFlightMu.Unlock()
}

func expandHomePath(raw, home string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || home == "" {
		return trimmed
	}
	if trimmed == "~" {
		return home
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		return filepath.Join(home, trimmed[2:])
	}
	return trimmed
}

func (c *BrokerClient) listLocalDirs(rawPath string, showHidden bool) (*proto.ListDirsResponse, error) {
	home, _ := os.UserHomeDir()
	workspaceRoot := ""
	if c.cfg != nil && strings.TrimSpace(c.cfg.WorkspaceRoot) != "" {
		ws := expandHomePath(c.cfg.WorkspaceRoot, home)
		if absWS, err := filepath.Abs(ws); err == nil {
			if fi, statErr := os.Stat(absWS); statErr == nil && fi.IsDir() {
				workspaceRoot = absWS
			}
		}
	}

	target := expandHomePath(rawPath, home)
	if target == "" {
		if workspaceRoot != "" {
			target = workspaceRoot
		} else if home != "" {
			target = home
		} else {
			target = string(filepath.Separator)
		}
	}

	absPath, err := filepath.Abs(target)
	if err != nil {
		return nil, fmt.Errorf("无法解析目录路径: %w", err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("目录不存在或无法访问: %s", absPath)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("目标路径不是目录: %s", absPath)
	}

	dirEntries, err := os.ReadDir(absPath)
	if err != nil {
		return nil, fmt.Errorf("读取目录失败: %w", err)
	}

	entries := make([]proto.DirEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !showHidden {
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
		}
		isDir := de.IsDir()
		fullPath := filepath.Join(absPath, name)
		if !isDir && de.Type()&os.ModeSymlink != 0 {
			if fi, statErr := os.Stat(fullPath); statErr == nil && fi.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		isGit := false
		if _, gitErr := os.Stat(filepath.Join(fullPath, ".git")); gitErr == nil {
			isGit = true
		}
		entries = append(entries, proto.DirEntry{
			Name:  name,
			Path:  fullPath,
			IsGit: isGit,
		})
	}

	slices.SortFunc(entries, func(a, b proto.DirEntry) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if len(entries) > 300 {
		entries = entries[:300]
	}

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}

	return &proto.ListDirsResponse{
		Path:          absPath,
		Parent:        parent,
		Home:          home,
		WorkspaceRoot: workspaceRoot,
		Entries:       entries,
	}, nil
}
