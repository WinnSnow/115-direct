export class ApiError extends Error {
  status: number
  code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

type ClientHooks = {
  getCSRF: () => string
  onUnauthorized: () => void
  onMigrationReadOnly: () => void
}

let hooks: ClientHooks = {
  getCSRF: () => '',
  onUnauthorized: () => {},
  onMigrationReadOnly: () => {},
}

export function configureApiClient(next: ClientHooks) {
  hooks = next
}

export async function apiRequest<T>(path: string, options: RequestInit = {}): Promise<T> {
  const headers = new Headers(options.headers)
  const method = (options.method || 'GET').toUpperCase()
  if (options.body && !(options.body instanceof Blob) && !(options.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const csrf = hooks.getCSRF()
  if (csrf && method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS') {
    headers.set('X-CSRF-Token', csrf)
  }
  const response = await fetch(path, { ...options, method, headers, credentials: 'same-origin' })
  const text = await response.text()
  let parsed: Record<string, unknown> = {}
  if (text) {
    try {
      parsed = JSON.parse(text) as Record<string, unknown>
    } catch {
      parsed = {}
    }
  }
  if (response.status === 401) {
    hooks.onUnauthorized()
    const errObj = parsed.error as { code?: string; message?: string } | undefined
    throw new ApiError(401, errObj?.code || 'unauthorized', errObj?.message || '登录已失效，请重新登录')
  }
  if (!response.ok) {
    const errObj = parsed.error as { code?: string; message?: string } | undefined
    const code = errObj?.code || `http_${response.status}`
    if (response.status === 409 && code === 'migration_read_only') {
      hooks.onMigrationReadOnly()
    }
    throw new ApiError(response.status, code, errObj?.message || `请求失败（HTTP ${response.status}）`)
  }
  return parsed as T
}

export async function rawFetch(path: string, options: RequestInit = {}): Promise<Response> {
  const headers = new Headers(options.headers)
  const method = (options.method || 'GET').toUpperCase()
  const csrf = hooks.getCSRF()
  if (csrf && method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS') {
    headers.set('X-CSRF-Token', csrf)
  }
  const response = await fetch(path, { ...options, method, headers, credentials: 'same-origin' })
  if (response.status === 401) {
    hooks.onUnauthorized()
    throw new ApiError(401, 'unauthorized', '登录已失效，请重新登录')
  }
  if (!response.ok) {
    const body = await response.json().catch(() => ({})) as { error?: { code?: string; message?: string } }
    throw new ApiError(response.status, body.error?.code || `http_${response.status}`, body.error?.message || `HTTP ${response.status}`)
  }
  return response
}
