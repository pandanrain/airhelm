export interface InstallCommandOptions {
  origin?: string
  enrollToken?: string
  enrollMode?: 'open' | 'invite' | string
  daemon?: boolean
}

function shellQuote(val: string): string {
  if (/^[A-Za-z0-9_./:@=-]+$/.test(val)) return val
  return `'${val.replace(/'/g, `'\\''`)}'`
}

export function resolveCurrentOrigin(explicitOrigin?: string): string {
  const clean = (explicitOrigin || '').trim().replace(/\/+$/, '')
  if (clean) return clean
  if (typeof window !== 'undefined' && window.location?.origin) {
    return window.location.origin.replace(/\/+$/, '')
  }
  return 'http://127.0.0.1:6790'
}

export function buildInstallCommand(opts: InstallCommandOptions = {}): string {
  const origin = resolveCurrentOrigin(opts.origin)
  const token = (opts.enrollToken || '').trim()
  const daemon = opts.daemon !== false
  const flags: string[] = ['--server', shellQuote(origin)]
  if (token) {
    flags.push('--enroll-token', shellQuote(token))
  }
  if (daemon) {
    flags.push('-d')
  }
  return `curl -fsSL ${shellQuote(origin + '/install.sh')} | sh -s -- ${flags.join(' ')}`
}

export function buildBinaryOnlyInstallCommand(explicitOrigin?: string): string {
  const origin = resolveCurrentOrigin(explicitOrigin)
  return `curl -fsSL ${shellQuote(origin + '/install.sh')} | sh`
}

export function buildPairCommand(explicitOrigin?: string, enrollToken?: string): string {
  const origin = resolveCurrentOrigin(explicitOrigin)
  const token = (enrollToken || '').trim()
  const parts = ['airhelm', 'pair', '--server', shellQuote(origin)]
  if (token) {
    parts.push('--enroll-token', shellQuote(token))
  }
  return parts.join(' ')
}
