import type { TokenizerAndRendererExtension } from 'marked'
import { t } from '@agent/i18n'

interface ReviewComment {
  title: string
  body: string
  file: string
  start?: number
  end?: number
  priority?: number
}

const directive = /^ {0,3}::code-comment\{/
const attribute = /\s*([a-z]+)[ \t]*=[ \t]*(?:"((?:\\[\s\S]|[^"\\])*)"|(\d+))/y
const closingLine = /\s*\}[ \t]*(?:\n|$)/y

function parseComment(source: string) {
  const opening = directive.exec(source)
  if (!opening) return

  const strings = new Map<string, string>()
  const numbers = new Map<string, number>()
  let offset = opening[0].length
  while (true) {
    attribute.lastIndex = offset
    const match = attribute.exec(source)
    if (!match) break
    const [, name, quoted, digits] = match
    if (strings.has(name) || numbers.has(name)) return
    if (name === 'title' || name === 'body' || name === 'file') {
      if (quoted === undefined) return
      strings.set(name, quoted.replace(/\\(["\\])/g, '$1').trim())
    } else if (name === 'start' || name === 'end' || name === 'priority') {
      const value = quoted ?? digits
      if (!/^\d+$/.test(value)) return
      const num = Number(value)
      if (!Number.isSafeInteger(num) || (name === 'priority' ? num > 3 : num < 1)) return
      numbers.set(name, num)
    } else {
      return
    }
    offset = attribute.lastIndex
  }

  closingLine.lastIndex = offset
  if (!closingLine.exec(source)) return
  const title = strings.get('title'), body = strings.get('body'), file = strings.get('file')
  const start = numbers.get('start'), end = numbers.get('end'), priority = numbers.get('priority')
  if (!title || !body || !file || /[\r\n]/.test(file) || (end !== undefined && (start === undefined || end < start))) return
  const comment: ReviewComment = { title, body, file, start, end, priority }
  return { comment, length: closingLine.lastIndex }
}

function shortPath(file: string): string {
  const path = file.replace(/\\/g, '/')
  const workspacePath = /(?:^|\/)workspace\/[^/]+\/(.+)$/.exec(path)
  if (workspacePath) return workspacePath[1]
  if (!/^(?:\/|[a-z]:\/)/i.test(path)) return path.replace(/^\.\//, '')
  const segments = path.split('/').filter(Boolean)
  return segments.length > 3 ? `…/${segments.slice(-3).join('/')}` : path
}

export function reviewCommentsExtension(escape: (value: string) => string): TokenizerAndRendererExtension {
  return {
    name: 'agentReviewComments',
    level: 'block',
    start(source) {
      const index = source.search(/\n {0,3}::code-comment\{/)
      return index < 0 ? undefined : index + 1
    },
    tokenizer(source) {
      const first = parseComment(source)
      if (!first) return
      const comments = [first.comment]
      let length = first.length
      while (length < source.length) {
        const gap = /^(?:[ \t]*\n)*/.exec(source.slice(length))![0].length
        const next = parseComment(source.slice(length + gap))
        if (!next) break
        comments.push(next.comment)
        length += gap + next.length
      }
      return { type: 'agentReviewComments', raw: source.slice(0, length), comments }
    },
    renderer(token) {
      const comments = token.comments as ReviewComment[]
      const rows = comments.map(({ title, body, file, start, end, priority }) => {
        const label = priority === undefined ? '' : `P${priority}`
        const heading = label && title.startsWith(`[${label}]`) ? title.slice(label.length + 2).trim() || title : title
        const lines = start === undefined ? '' : `:${start}${end !== undefined && end !== start ? `–${end}` : ''}`
        return `<details class="chat-review-row"><summary class="chat-review-row-summary">
          ${label ? `<span class="chat-review-priority">${label}</span>` : ''}<span class="chat-review-title">${escape(heading)}</span>
          <span class="chat-review-location" title="${escape(file + lines)}">${escape(shortPath(file) + lines)}</span>
          </summary><p class="chat-review-description">${escape(body)}</p></details>`
      }).join('\n')
      return `<details open class="chat-review"><summary class="chat-review-summary">${t('chat.reviewCommentsCount', { count: comments.length })}</summary>${rows}</details>\n`
    },
  }
}
