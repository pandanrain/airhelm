import { describe, it, expect } from 'vitest'
import { renderMarkdown } from '@agent/utils/agentChat'

describe('renderMarkdown security sanitization', () => {
  it('strips inline style attributes to prevent UI overlay spoofing', () => {
    const html = renderMarkdown('<div style="position:fixed;inset:0;z-index:9999">Fake Approval</div>')
    expect(html).not.toContain('style=')
    expect(html).not.toContain('position:fixed')
  })

  it('blocks data:image/svg+xml and javascript: URIs', () => {
    const html = renderMarkdown(
      '![x](data:image/svg+xml;base64,PHN2ZyBvbmxvYWQ9ImFsZXJ0KDEpIi8+) [click](javascript:alert(1))'
    )
    expect(html).not.toContain('data:image/svg+xml')
    expect(html).not.toContain('javascript:')
  })

  it('strips script tags and inline event handlers', () => {
    const html = renderMarkdown('<img src="https://example.com/a.png" onerror="alert(1)" /><script>alert(2)</script>')
    expect(html).not.toContain('onerror')
    expect(html).not.toContain('<script')
  })
})
