#!/usr/bin/env node
import { execFileSync } from 'node:child_process'

const action = process.env.AIRHELM_PLUGIN_ACTION || process.argv[2] || 'list'
const query = (process.env.AIRHELM_PLUGIN_QUERY || '').trim()
const limit = Math.min(Math.max(parseInt(process.env.AIRHELM_PLUGIN_LIMIT || '15', 10) || 15, 1), 50)
const itemId = (process.env.AIRHELM_PLUGIN_ITEM_ID || process.argv[3] || '').trim()
const workspaceRoot = process.env.AIRHELM_WORKSPACE_ROOT || process.cwd()

let rawParams = {}
try {
  if (process.env.AIRHELM_PLUGIN_PARAMS) {
    const parsed = JSON.parse(process.env.AIRHELM_PLUGIN_PARAMS)
    if (parsed && typeof parsed === 'object') rawParams = parsed
  }
} catch {}

function runGH(args) {
  const out = execFileSync('gh', args, {
    cwd: workspaceRoot,
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe']
  })
  return JSON.parse(out || 'null')
}

function repoFlags() {
  const repo = typeof rawParams.repo === 'string' && rawParams.repo.trim()
    ? rawParams.repo.trim()
    : query
  return repo ? ['-R', repo] : []
}

function normalizeIssue(issue) {
  const labels = Array.isArray(issue.labels)
    ? issue.labels.map(l => (typeof l === 'string' ? l : l?.name)).filter(Boolean)
    : []
  const body = (issue.body || '').trim()
  return {
    id: String(issue.number),
    title: issue.title || `Issue #${issue.number}`,
    summary: body ? body.slice(0, 240) : '',
    body,
    author: issue.author?.login || '',
    status: issue.state || 'OPEN',
    url: issue.url || '',
    tags: labels,
    updatedAt: issue.updatedAt || issue.createdAt || ''
  }
}

try {
  if (action === 'detail') {
    if (!itemId) throw new Error('missing issue number')
    const issue = runGH([
      'issue', 'view', itemId,
      ...repoFlags(),
      '--json', 'number,title,body,author,state,url,labels,updatedAt,createdAt'
    ])
    process.stdout.write(JSON.stringify(normalizeIssue(issue)))
  } else {
    const state = ['open', 'closed', 'all'].includes(String(rawParams.state || '').toLowerCase())
      ? String(rawParams.state).toLowerCase()
      : 'open'
    const label = typeof rawParams.label === 'string' ? rawParams.label.trim() : ''
    const args = [
      'issue', 'list',
      ...repoFlags(),
      '--state', state,
      '--limit', String(limit),
      '--json', 'number,title,body,author,state,url,labels,updatedAt'
    ]
    if (label) args.push('--label', label)
    const issues = runGH(args)
    const items = Array.isArray(issues) ? issues.map(normalizeIssue) : []
    process.stdout.write(JSON.stringify({
      items,
      repo: (typeof rawParams.repo === 'string' && rawParams.repo.trim()) || query || '',
      state,
      hasMore: items.length >= limit && limit < 50
    }))
  }
} catch (err) {
  const msg = err?.stderr?.toString()?.trim() || err?.message || String(err)
  process.stderr.write(msg + '\n')
  process.exit(1)
}
