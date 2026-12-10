// Relative API helper — works transparently both at "/" and at any safe entrance "/_yp_xxxx/".

export function apiUrl(path: string): string {
  const clean = path.startsWith('/') ? path.slice(1) : path
  return `./${clean}`
}

export async function apiFetch<T = any>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers || {})
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const resp = await fetch(apiUrl(path), {
    credentials: 'same-origin',
    ...init,
    headers,
  })
  const text = await resp.text()
  let data: any = {}
  try {
    data = text ? JSON.parse(text) : {}
  } catch {
    data = { error: text || `HTTP ${resp.status}` }
  }
  if (!resp.ok) {
    throw new Error(data.error || `请求失败 (HTTP ${resp.status})`)
  }
  return data as T
}

export interface StackBindTarget {
  stack_name: string
  site_type: 'php' | 'proxy'
  runtime: 'php' | 'nodejs' | 'python' | 'custom'
  label: string
  container: string
  upstream: string
  php_version?: string
  default_root?: string
  running: boolean
}

export interface SiteConfig {
  stack_name?: string
  php_upstream?: string
  upstreams?: string[]
  proxy_routes?: { path: string; upstream: string }[]
  preserve_host?: boolean
  websocket?: boolean
  insecure_upstream?: boolean
  custom_headers?: Record<string, string>
  root_dir?: string
  public_subdir?: string
  spa_mode?: boolean
  browse?: boolean
  cache_max_age?: string
  php_version?: string
  rewrite_preset?: string
  custom_rewrite?: string
  block_sensitive?: boolean
  compression?: boolean
  access_log?: boolean
  basic_auth?: { username: string; password_hash: string }[]
  dns_provider?: string
  custom_cert_name?: string
}

export interface CertInfo {
  name?: string
  domain: string
  sans: string[]
  issuer: string
  not_before: number
  not_after: number
  days_left: number
  status: 'valid' | 'expiring' | 'expired'
  source: 'auto' | 'custom'
  path: string
}

export interface Site {
  id: number
  name: string
  domains: string[]
  type: 'proxy' | 'static' | 'php'
  enabled: boolean
  tls_mode: 'auto' | 'dns' | 'custom' | 'off'
  config: SiteConfig
  extra_caddyfile: string
  remark: string
  created_at: number
  updated_at: number
  cert?: CertInfo
}

export interface ContainerSummary {
  id: string
  name: string
  image: string
  state: string
  status: string
  ports: string[]
  networks: string[]
}

export interface RuntimeStatus {
  name: string
  container: string
  image: string
  version: string
  running: boolean
  exists: boolean
  status: string
  mem_limit_mb: number
  max_children?: number
}

export interface AuditLog {
  id: number
  action: string
  target: string
  status: string
  detail: string
  ip: string
  created_at: number
}

export interface EnvVar {
  key: string
  value: string
}

export interface Deployment {
  id: number
  project_id: number
  status: 'queued' | 'building' | 'ready' | 'failed'
  trigger: 'manual' | 'webhook' | 'rollback'
  commit_sha: string
  commit_msg: string
  branch: string
  detected_type: string
  release_path: string
  duration_ms: number
  error_msg: string
  created_at: number
  finished_at: number
}

export interface GitProject {
  id: number
  name: string
  repo_url: string
  branch: string
  root_dir: string
  framework: 'auto' | 'static' | 'node_static' | 'node_server' | 'php' | 'docker'
  install_cmd: string
  build_cmd: string
  start_cmd: string
  output_dir: string
  container_port: number
  php_version: string
  rewrite_preset: string
  env_vars: EnvVar[]
  has_git_token: boolean
  webhook_secret: string
  auto_deploy: boolean
  site_id: number
  active_deploy_id: number
  active_container: string
  created_at: number
  updated_at: number
  site?: Site
  latest_deploy?: Deployment
}

export interface GitHubUser {
  login: string
  name: string
  avatar_url: string
  html_url: string
}

export interface GitHubRepo {
  id: number
  name: string
  full_name: string
  private: boolean
  clone_url: string
  html_url: string
  default_branch: string
  description: string
  language: string
  updated_at: string
}
