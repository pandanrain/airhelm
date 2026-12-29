package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pandanrain/airhelm/local/config"
)

const (
	EventCompleted       = "completed"
	EventFailed          = "failed"
	EventWaitingApproval = "waiting_approval"

	feishuMaxSummaryRunes     = 6000
	feishuMaxContentJSONBytes = 24000 // keeps full Feishu interactive card safely below 30KB limit
	slackMaxSectionRunes      = 2900  // Slack Block Kit section.text hard limit is 3000 chars
	discordMaxTitleRunes      = 250   // Discord embed.title hard limit is 256 chars
	discordMaxDescRunes       = 4000  // Discord embed.description hard limit is 4096 chars
	webhookMaxSummaryRunes    = 16000
)

type Event struct {
	Type      string    `json:"type"`
	TaskID    string    `json:"taskId"`
	Title     string    `json:"title"`
	Repo      string    `json:"repo,omitempty"`
	Engine    string    `json:"engine,omitempty"`
	Status    string    `json:"status"`
	Summary   string    `json:"summary,omitempty"`
	TaskURL   string    `json:"taskUrl,omitempty"`
	Hostname  string    `json:"hostname,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

var defaultClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func hostMatchesDomain(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func DetectType(rawURL, explicit string) string {
	t := strings.ToLower(strings.TrimSpace(explicit))
	switch t {
	case "feishu", "lark":
		return "feishu"
	case "slack":
		return "slack"
	case "discord":
		return "discord"
	case "webhook", "json":
		return "webhook"
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "webhook"
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case hostMatchesDomain(host, "feishu.cn") || hostMatchesDomain(host, "larksuite.com"):
		return "feishu"
	case hostMatchesDomain(host, "hooks.slack.com"):
		return "slack"
	case hostMatchesDomain(host, "discord.com") || hostMatchesDomain(host, "discordapp.com"):
		return "discord"
	default:
		return "webhook"
	}
}

func EventAllowed(wh config.WebhookConfig, eventType string) bool {
	if wh.Enabled != nil && !*wh.Enabled {
		return false
	}
	if strings.TrimSpace(wh.URL) == "" {
		return false
	}
	if len(wh.Events) == 0 {
		return true
	}
	target := strings.ToLower(strings.TrimSpace(eventType))
	for _, ev := range wh.Events {
		n := strings.ToLower(strings.TrimSpace(ev))
		if n == "*" || n == "all" || n == target {
			return true
		}
	}
	return false
}

func eventHeader(ev Event) (emoji, label, feishuTemplate string, discordColor int) {
	switch ev.Type {
	case EventWaitingApproval:
		return "🛡️", "Approval Required", "orange", 0xf59e0b
	case EventFailed:
		return "❌", "Task Failed", "red", 0xef4444
	default:
		return "✅", "Task Completed", "green", 0x10b981
	}
}

func normalizeSingleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 3 {
		return string(r[:maxRunes])
	}
	return strings.TrimSpace(string(r[:maxRunes-3])) + "..."
}

func parseCodeFence(line string) (char byte, length int, hasInfo bool, ok bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, false, false
	}
	ch := line[i]
	start := i
	for i < len(line) && line[i] == ch {
		i++
	}
	n := i - start
	if n < 3 {
		return 0, 0, false, false
	}
	rest := strings.TrimSpace(line[i:])
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, false, false
	}
	return ch, n, rest != "", true
}

func advanceFenceState(line string, inFence bool, fenceChar byte, fenceLen int) (bool, byte, int, bool) {
	ch, n, hasInfo, ok := parseCodeFence(line)
	if !ok {
		return inFence, fenceChar, fenceLen, false
	}
	if !inFence {
		return true, ch, n, true
	}
	if ch == fenceChar && n >= fenceLen && !hasInfo {
		return false, 0, 0, false
	}
	return inFence, fenceChar, fenceLen, false
}

func shouldWrapCodeSpan(label string) bool {
	if label == "" {
		return false
	}
	for i := 0; i < len(label); i++ {
		b := label[i]
		if b <= 0x20 || b >= 0x7f || b == '`' {
			return false
		}
	}
	return true
}

func extractFileBaseName(rawURL string) string {
	u := rawURL
	if idx := strings.IndexAny(u, "#?"); idx != -1 {
		u = u[:idx]
	}
	if len(u) >= 7 && strings.EqualFold(u[:7], "file://") {
		u = u[7:]
	}
	u = strings.ReplaceAll(u, "\\", "/")
	base := path.Base(strings.TrimRight(u, "/"))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	if unescaped, err := url.PathUnescape(base); err == nil && strings.TrimSpace(unescaped) != "" {
		base = strings.TrimSpace(unescaped)
	}
	return base
}

func formatLocalFileLinkReplacement(rawLabel, rawURL string, isImg bool) string {
	label := strings.TrimSpace(rawLabel)
	if label == "" {
		label = extractFileBaseName(rawURL)
		if label == "" {
			return ""
		}
	}
	if isImg {
		return label
	}
	if strings.HasPrefix(label, "`") && strings.HasSuffix(label, "`") && len(label) >= 2 {
		return label
	}
	if shouldWrapCodeSpan(label) {
		return "`" + label + "`"
	}
	return label
}

// sanitizeLocalFileLinks rewrites Markdown links pointing to local file:// URLs
// (which are unclickable in remote chat clients and inflate character counts) into
// readable inline code or plain labels, while leaving fenced/inline code and web links intact.
func sanitizeLocalFileLinks(text string) string {
	if !strings.Contains(strings.ToLower(text), "file://") {
		return text
	}
	lines := strings.Split(text, "\n")
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for idx, line := range lines {
		nextInFence, nextChar, nextLen, opened := advanceFenceState(line, inFence, fenceChar, fenceLen)
		if !inFence && !opened {
			lines[idx] = sanitizeLineLocalFileLinks(line)
		}
		inFence, fenceChar, fenceLen = nextInFence, nextChar, nextLen
	}
	return strings.Join(lines, "\n")
}

func findClosingBackticks(line string, start, tickLen int) int {
	for i := start; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(line) && line[j] == '`' {
			j++
		}
		if j-i == tickLen {
			return j
		}
		i = j
	}
	return -1
}

func sanitizeLineLocalFileLinks(line string) string {
	if !strings.Contains(strings.ToLower(line), "file://") {
		return line
	}
	var b strings.Builder
	b.Grow(len(line))
	for i := 0; i < len(line); {
		if line[i] == '`' {
			j := i
			for j < len(line) && line[j] == '`' {
				j++
			}
			tickLen := j - i
			if closeEnd := findClosingBackticks(line, j, tickLen); closeEnd != -1 {
				b.WriteString(line[i:closeEnd])
				i = closeEnd
				continue
			}
			b.WriteString(line[i:j])
			i = j
			continue
		}

		isImg := false
		bracketPos := -1
		if line[i] == '[' {
			bracketPos = i
		} else if line[i] == '!' && i+1 < len(line) && line[i+1] == '[' {
			isImg = true
			bracketPos = i + 1
		}

		if bracketPos != -1 {
			labelStart := bracketPos + 1
			labelEnd := -1
			for j := labelStart; j < len(line); j++ {
				if line[j] == '\\' && j+1 < len(line) {
					j++
					continue
				}
				if line[j] == '[' {
					break
				}
				if line[j] == ']' {
					labelEnd = j
					break
				}
			}
			if labelEnd != -1 && labelEnd+1 < len(line) && line[labelEnd+1] == '(' {
				urlStart := labelEnd + 2
				if len(line)-urlStart >= 7 && strings.EqualFold(line[urlStart:urlStart+7], "file://") {
					depth := 1
					k := urlStart
					valid := true
					for k < len(line) && depth > 0 {
						switch line[k] {
						case ' ', '\t', '\r', '\n':
							valid = false
						case '(':
							depth++
						case ')':
							depth--
						}
						if !valid {
							break
						}
						k++
					}
					if valid && depth == 0 {
						b.WriteString(formatLocalFileLinkReplacement(line[labelStart:labelEnd], line[urlStart:k-1], isImg))
						i = k
						continue
					}
				}
			}
		}

		b.WriteByte(line[i])
		i++
	}
	return b.String()
}

func jsonEscapedRuneLen(r rune) int {
	switch r {
	case '"', '\\', '\n', '\r', '\t':
		return 2
	case '<', '>', '&', '\u2028', '\u2029':
		return 6
	}
	if r < 0x20 {
		return 6
	}
	if r == utf8.RuneError {
		return 3
	}
	n := utf8.RuneLen(r)
	if n < 0 {
		return 3
	}
	return n
}

func jsonEscapedLen(s string) int {
	total := 0
	for _, r := range s {
		total += jsonEscapedRuneLen(r)
	}
	return total
}

type textMetrics struct {
	runes     int
	newlines  int
	jsonBytes int
}

type truncateOpts struct {
	maxRunes     int
	maxJSONBytes int
	slackQuoted  bool
}

func measureText(s string) textMetrics {
	var m textMetrics
	for _, r := range s {
		m.runes++
		if r == '\n' {
			m.newlines++
		}
		m.jsonBytes += jsonEscapedRuneLen(r)
	}
	return m
}

func effectiveRunes(m textMetrics, slackQuoted bool) int {
	if slackQuoted && m.runes > 0 {
		return m.runes + 2 + 2*m.newlines
	}
	return m.runes
}

func fitsMetrics(m textMetrics, opts truncateOpts) bool {
	if opts.maxRunes > 0 && effectiveRunes(m, opts.slackQuoted) > opts.maxRunes {
		return false
	}
	if opts.maxJSONBytes > 0 && m.jsonBytes > opts.maxJSONBytes {
		return false
	}
	return true
}

func combineMetrics(a, b textMetrics) textMetrics {
	return textMetrics{
		runes:     a.runes + b.runes,
		newlines:  a.newlines + b.newlines,
		jsonBytes: a.jsonBytes + b.jsonBytes,
	}
}

func addLineMetrics(base textMetrics, line string, hasPrev bool) textMetrics {
	m := measureText(line)
	if hasPrev {
		m.runes++
		m.newlines++
		m.jsonBytes += 2
	}
	return combineMetrics(base, m)
}

func suffixMetrics(inFence bool, fenceLen int) textMetrics {
	if inFence {
		// "\n" + fence + "\n..."
		return textMetrics{
			runes:     fenceLen + 5,
			newlines:  2,
			jsonBytes: fenceLen + 7,
		}
	}
	// "\n..."
	return textMetrics{
		runes:     4,
		newlines:  1,
		jsonBytes: 5,
	}
}

func isASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func findMarkdownLinkSpanAt(line string, cutByte int) (int, bool) {
	for i := 0; i < len(line) && i < cutByte; {
		isImg := false
		bracketPos := -1
		if line[i] == '[' {
			bracketPos = i
		} else if line[i] == '!' && i+1 < len(line) && line[i+1] == '[' {
			isImg = true
			bracketPos = i + 1
		}
		if bracketPos == -1 {
			i++
			continue
		}
		labelEnd := -1
		for j := bracketPos + 1; j < len(line); j++ {
			if line[j] == '\\' && j+1 < len(line) {
				j++
				continue
			}
			if line[j] == '[' {
				break
			}
			if line[j] == ']' {
				labelEnd = j
				break
			}
		}
		if labelEnd != -1 && labelEnd+1 < len(line) && line[labelEnd+1] == '(' {
			depth := 1
			k := labelEnd + 2
			valid := true
			for k < len(line) && depth > 0 {
				switch line[k] {
				case ' ', '\t', '\r', '\n':
					valid = false
				case '(':
					depth++
				case ')':
					depth--
				}
				if !valid {
					break
				}
				k++
			}
			if valid && depth == 0 {
				start := bracketPos
				if isImg {
					start = i
				}
				if start < cutByte && cutByte < k {
					return start, true
				}
				i = k
				continue
			}
		}
		i++
	}
	return 0, false
}

func findInlineCodeSpanAt(line string, cutByte int) (int, bool) {
	for i := 0; i < len(line) && i < cutByte; {
		if line[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(line) && line[j] == '`' {
			j++
		}
		tickLen := j - i
		if closeEnd := findClosingBackticks(line, j, tickLen); closeEnd != -1 {
			if i < cutByte && cutByte < closeEnd {
				return i, true
			}
			i = closeEnd
			continue
		}
		i = j
	}
	return 0, false
}

func truncateLineSafely(line string, maxRunes, maxJSONBytes int, inFence bool) string {
	if maxRunes <= 0 || maxJSONBytes < 0 {
		return ""
	}
	runes := 0
	jsonBytes := 0
	cutByte := 0
	for idx, r := range line {
		rj := jsonEscapedRuneLen(r)
		if runes+1 > maxRunes || (maxJSONBytes > 0 && jsonBytes+rj > maxJSONBytes) {
			break
		}
		runes++
		jsonBytes += rj
		cutByte = idx + utf8.RuneLen(r)
	}
	if cutByte == 0 {
		return ""
	}
	if cutByte >= len(line) {
		return strings.TrimRight(line, " \t")
	}

	if !inFence {
		if linkStart, hit := findMarkdownLinkSpanAt(line, cutByte); hit && linkStart > 0 {
			cutByte = linkStart
		}
		if codeStart, hit := findInlineCodeSpanAt(line, cutByte); hit && codeStart > 0 {
			cutByte = codeStart
		}
		if strings.Count(line[:cutByte], "**")%2 == 1 {
			if lastBold := strings.LastIndex(line[:cutByte], "**"); lastBold > 0 && cutByte-lastBold <= 120 {
				cutByte = lastBold
			}
		}
		if cutByte > 0 && cutByte < len(line) && isASCIIWordByte(line[cutByte-1]) && isASCIIWordByte(line[cutByte]) {
			minPos := cutByte / 2
			if cutByte-32 > minPos {
				minPos = cutByte - 32
			}
			for p := cutByte - 1; p > minPos; p-- {
				if line[p] == ' ' || line[p] == '\t' || line[p] == '/' || line[p] == '-' {
					cutByte = p
					break
				}
			}
		}
	}
	return strings.TrimRight(line[:cutByte], " \t")
}

func hardTruncateToBudget(text string, opts truncateOpts) string {
	const ellipsis = "..."
	if opts.maxRunes > 0 && opts.maxRunes <= 3 {
		r := []rune(text)
		if len(r) > opts.maxRunes {
			return string(r[:opts.maxRunes])
		}
		return text
	}
	clean := normalizeSingleLine(text)
	maxR := opts.maxRunes
	if maxR > 0 {
		if opts.slackQuoted {
			maxR -= 2
		}
		maxR -= 3
	}
	maxJ := opts.maxJSONBytes
	if maxJ > 0 {
		maxJ -= 3
	}
	prefix := truncateLineSafely(clean, maxR, maxJ, true)
	if prefix == "" {
		return ellipsis
	}
	return prefix + ellipsis
}

// truncateMarkdown shortens text cleanly at line/paragraph boundaries, closes any
// open fenced code blocks, and avoids cutting mid-link or mid-code-span.
func truncateMarkdown(text string, opts truncateOpts) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if fitsMetrics(measureText(text), opts) {
		return text
	}

	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	var cur textMetrics
	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceOpenIdx := -1
	stoppedIdx := -1

	for i, line := range lines {
		nextInFence, nextChar, nextLen, opened := advanceFenceState(line, inFence, fenceChar, fenceLen)
		cand := addLineMetrics(cur, line, len(kept) > 0)
		withSuffix := combineMetrics(cand, suffixMetrics(nextInFence, nextLen))
		if fitsMetrics(withSuffix, opts) {
			kept = append(kept, line)
			cur = cand
			if opened {
				fenceOpenIdx = len(kept) - 1
			} else if !nextInFence {
				fenceOpenIdx = -1
			}
			inFence, fenceChar, fenceLen = nextInFence, nextChar, nextLen
			continue
		}
		stoppedIdx = i
		break
	}

	midLine := false
	if stoppedIdx >= 0 {
		underfilled := len(kept) == 0
		if !underfilled && opts.maxRunes > 0 && effectiveRunes(cur, opts.slackQuoted)*10 < opts.maxRunes*6 {
			underfilled = true
		}
		if underfilled && opts.maxJSONBytes > 0 && cur.jsonBytes*10 >= opts.maxJSONBytes*6 {
			underfilled = false
		}
		_, _, _, isFenceOpener := advanceFenceState(lines[stoppedIdx], inFence, fenceChar, fenceLen)
		if underfilled && !isFenceOpener {
			remRunes := 0
			if opts.maxRunes > 0 {
				used := effectiveRunes(cur, opts.slackQuoted)
				sep := 0
				if len(kept) > 0 {
					sep = 1
					if opts.slackQuoted {
						sep += 2
					}
				} else if opts.slackQuoted {
					sep = 2
				}
				suf := 3 // "..."
				if inFence {
					suf = fenceLen + 5
					if opts.slackQuoted {
						suf += 4
					}
				}
				remRunes = opts.maxRunes - used - sep - suf
			}
			remJSON := 0
			if opts.maxJSONBytes > 0 {
				sepJ := 0
				if len(kept) > 0 {
					sepJ = 2
				}
				sufJ := 3
				if inFence {
					sufJ = fenceLen + 7
				}
				remJSON = opts.maxJSONBytes - cur.jsonBytes - sepJ - sufJ
			}
			if (opts.maxRunes == 0 || remRunes > 0) && (opts.maxJSONBytes == 0 || remJSON > 0) {
				maxR := remRunes
				if opts.maxRunes == 0 {
					maxR = utf8.RuneCountInString(lines[stoppedIdx])
				}
				if partial := truncateLineSafely(lines[stoppedIdx], maxR, remJSON, inFence); partial != "" {
					kept = append(kept, partial)
					midLine = true
				}
			}
		}
	}

	for len(kept) > 0 {
		lastIdx := len(kept) - 1
		if inFence && lastIdx == fenceOpenIdx {
			kept = kept[:lastIdx]
			inFence = false
			fenceOpenIdx = -1
			midLine = false
			continue
		}
		if !inFence && strings.TrimSpace(kept[lastIdx]) == "" {
			kept = kept[:lastIdx]
			midLine = false
			continue
		}
		break
	}

	body := strings.Join(kept, "\n")
	var result string
	switch {
	case inFence:
		closing := strings.Repeat(string(fenceChar), fenceLen)
		result = body + "\n" + closing + "\n..."
	case body == "":
		result = "..."
	case midLine:
		result = body + "..."
	default:
		result = body + "\n..."
	}

	if !fitsMetrics(measureText(result), opts) {
		return hardTruncateToBudget(text, opts)
	}
	return result
}

func BuildPayload(kind string, ev Event) ([]byte, error) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	emoji, label, feishuTpl, discordColor := eventHeader(ev)
	title := normalizeSingleLine(ev.Title)
	if title == "" {
		title = normalizeSingleLine(ev.TaskID)
	}

	var metaLines []string
	if ev.Repo != "" {
		metaLines = append(metaLines, fmt.Sprintf("Repo: %s", ev.Repo))
	}
	if ev.Engine != "" {
		metaLines = append(metaLines, fmt.Sprintf("Engine: %s", ev.Engine))
	}
	if ev.Hostname != "" {
		metaLines = append(metaLines, fmt.Sprintf("Host: %s", ev.Hostname))
	}
	metaText := strings.Join(metaLines, " · ")

	rawSummary := strings.TrimSpace(ev.Summary)

	switch kind {
	case "feishu":
		feishuTitle := truncateRunes(title, 200)
		summary := sanitizeLocalFileLinks(rawSummary)
		headerCost := jsonEscapedLen(feishuTitle) + jsonEscapedLen(metaText) + 128
		maxJSON := feishuMaxContentJSONBytes - headerCost
		if maxJSON < 2000 {
			maxJSON = 2000
		}
		summary = truncateMarkdown(summary, truncateOpts{
			maxRunes:     feishuMaxSummaryRunes,
			maxJSONBytes: maxJSON,
		})
		mdParts := []string{fmt.Sprintf("**%s**", feishuTitle)}
		if metaText != "" {
			mdParts = append(mdParts, metaText)
		}
		if summary != "" {
			mdParts = append(mdParts, summary)
		}
		elements := []any{
			map[string]any{"tag": "markdown", "content": strings.Join(mdParts, "\n\n")},
		}
		return json.Marshal(map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"config": map[string]any{
					"wide_screen_mode": true,
				},
				"header": map[string]any{
					"template": feishuTpl,
					"title":    map[string]any{"tag": "plain_text", "content": fmt.Sprintf("%s Airhelm · %s", emoji, label)},
				},
				"elements": elements,
			},
		})

	case "slack":
		slackTitle := truncateRunes(title, 200)
		lines := []string{fmt.Sprintf("*%s Airhelm · %s*", emoji, label), fmt.Sprintf("*%s*", slackTitle)}
		if metaText != "" {
			lines = append(lines, metaText)
		}
		prefixRunes := utf8.RuneCountInString(strings.Join(lines, "\n")) + 1
		remRunes := slackMaxSectionRunes - prefixRunes
		if remRunes < 200 {
			remRunes = 200
		}
		summary := sanitizeLocalFileLinks(rawSummary)
		summary = truncateMarkdown(summary, truncateOpts{
			maxRunes:    remRunes,
			slackQuoted: true,
		})
		if summary != "" {
			lines = append(lines, "> "+strings.ReplaceAll(summary, "\n", "\n> "))
		}
		blocks := []any{
			map[string]any{
				"type": "section",
				"text": map[string]any{"type": "mrkdwn", "text": strings.Join(lines, "\n")},
			},
		}
		return json.Marshal(map[string]any{
			"text":   fmt.Sprintf("%s Airhelm %s: %s", emoji, label, slackTitle),
			"blocks": blocks,
		})

	case "discord":
		embedTitle := truncateRunes(fmt.Sprintf("%s %s · %s", emoji, label, title), discordMaxTitleRunes)
		summary := sanitizeLocalFileLinks(rawSummary)
		metaBudget := 0
		if metaText != "" {
			metaBudget = utf8.RuneCountInString(metaText) + 2
		}
		remRunes := discordMaxDescRunes - metaBudget
		if remRunes < 200 {
			remRunes = 200
		}
		summary = truncateMarkdown(summary, truncateOpts{
			maxRunes: remRunes,
		})
		descParts := []string{}
		if metaText != "" {
			descParts = append(descParts, metaText)
		}
		if summary != "" {
			descParts = append(descParts, summary)
		}
		embed := map[string]any{
			"title":       embedTitle,
			"description": strings.Join(descParts, "\n\n"),
			"color":       discordColor,
			"timestamp":   ev.Timestamp.Format(time.RFC3339),
		}
		if ev.TaskURL != "" {
			embed["url"] = ev.TaskURL
		}
		return json.Marshal(map[string]any{"embeds": []any{embed}})

	default:
		summary := truncateMarkdown(rawSummary, truncateOpts{
			maxRunes: webhookMaxSummaryRunes,
		})
		return json.Marshal(map[string]any{
			"event":     ev.Type,
			"taskId":    ev.TaskID,
			"title":     title,
			"repo":      ev.Repo,
			"engine":    ev.Engine,
			"status":    ev.Status,
			"summary":   summary,
			"taskUrl":   ev.TaskURL,
			"hostname":  ev.Hostname,
			"timestamp": ev.Timestamp.Format(time.RFC3339),
		})
	}
}

func Send(ctx context.Context, wh config.WebhookConfig, ev Event) error {
	rawURL := strings.TrimSpace(wh.URL)
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("invalid webhook URL %q", wh.URL)
	}
	kind := DetectType(rawURL, wh.Type)
	body, err := BuildPayload(kind, ev)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Airhelm-Notifier/1.0")
	req.Header.Set("X-Airhelm-Event", ev.Type)
	if sec := strings.TrimSpace(wh.Secret); sec != "" {
		mac := hmac.New(sha256.New, []byte(sec))
		_, _ = mac.Write(body)
		req.Header.Set("X-Airhelm-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}

	resp, err := defaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook %s returned HTTP %d", parsed.Host, resp.StatusCode)
	}
	return nil
}

func DispatchAll(ctx context.Context, cfg config.NotificationsConfig, ev Event) []error {
	var matching []config.WebhookConfig
	for _, wh := range cfg.Webhooks {
		if EventAllowed(wh, ev.Type) {
			matching = append(matching, wh)
		}
	}
	if len(matching) == 0 {
		return nil
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, wh := range matching {
		wh := wh
		wg.Add(1)
		go func() {
			defer wg.Done()
			reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			if err := Send(reqCtx, wh, ev); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errs
}
