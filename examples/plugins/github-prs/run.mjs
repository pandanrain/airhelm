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

function summarizeChecks(rollup) {
  if (!Array.isArray(rollup) || rollup.length === 0) return ''
  let failed = 0
  let pending = 0
  let passed = 0
  for (const c of rollup) {
    const state = String(c?.conclusion || c?.state || c?.status || '').toUpperCase()
    if (['FAILURE', 'ERROR', 'TIMED_OUT', 'CANCELLED', 'ACTION_REQUIRED'].includes(state)) failed++
    else if (['PENDING', 'IN_PROGRESS', 'QUEUED', 'EXPECTED'].includes(state)) pending++
    else if (['SUCCESS', 'NEUTRAL', 'SKIPPED'].includes(state)) passed++
  }
  if (failed > 0) return `CI: ${failed} failed`
  if (pending > 0) return `CI: ${pending} running`
  if (passed > 0) return `CI: ${passed} passed`
  return ''
}

function normalizePR(pr) {
  const labels = Array.isArray(pr.labels)
    ? pr.labels.map(l => (typeof l === 'string' ? l : l?.name)).filter(Boolean)
    : []
  const ci = summarizeChecks(pr.statusCheckRollup)
  const branchInfo = pr.headRefName ? `${pr.headRefName} → ${pr.baseRefName || 'main'}` : ''
  const stats = (typeof pr.additions === 'number' || typeof pr.deletions === 'number')
    ? `+${pr.additions || 0} -${pr.deletions || 0}`
    : ''
  const body = (pr.body || '').trim()
  const status = pr.isDraft ? 'DRAFT' : (pr.state || 'OPEN')
  return {
    id: String(pr.number),
    title: pr.title || `PR #${pr.number}`,
    summary: [branchInfo, stats, ci].filter(Boolean).join(' · ') || body.slice(0, 220),
    body: [branchInfo ? `Branch: ${branchInfo}` : '', stats ? `Diff: ${stats}` : '', ci, body].filter(Boolean).join('\n\n'),
    author: pr.author?.login || '',
    status,
    severity: ci.includes('failed') ? 'CI Failed' : '',
    url: pr.url || '',
    tags: labels,
    meta: {
      branch: pr.headRefName || '',
      base: pr.baseRefName || '',
      stats,
      ci,
      isDraft: Boolean(pr.isDraft)
    },
    updatedAt: pr.updatedAt || pr.createdAt || ''
  }
}

try {
  if (action === 'detail') {
    if (!itemId) throw new Error('missing PR number')
    const pr = runGH([
      'pr', 'view', itemId,
      ...repoFlags(),
      '--json', 'number,title,body,author,state,isDraft,url,labels,headRefName,baseRefName,additions,deletions,statusCheckRollup,updatedAt,createdAt'
    ])
    process.stdout.write(JSON.stringify(normalizePR(pr)))
  } else {
    const state = ['open', 'closed', 'merged', 'all'].includes(String(rawParams.state || '').toLowerCase())
      ? String(rawParams.state).toLowerCase()
      : 'open'
    const prs = runGH([
      'pr', 'list',
      ...repoFlags(),
      '--state', state,
      '--limit', String(limit),
      '--json', 'number,title,body,author,state,isDraft,url,labels,headRefName,baseRefName,additions,deletions,statusCheckRollup,updatedAt'
    ])
    const items = Array.isArray(prs) ? prs.map(normalizePR) : []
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
