export const clients = [
  { format: 'clash', name: 'Clash Verge Rev', platform: 'Windows · macOS · Linux' },
  { format: 'sing-box', name: 'sing-box', platform: 'Android · iOS · macOS' },
  { format: 'surge', name: 'Surge', platform: 'iOS · macOS' },
] as const

export type Format = (typeof clients)[number]['format']

export function importAddress(origin: string, format: Format, token: string) {
  if (!/^[A-Za-z0-9_-]+$/.test(token)) throw new Error('Invalid import token')
  return origin + '/api/v1/subscription/import/' + format + '/' + token
}

export function clientScheme(format: Format, address: string, name: string) {
  const url = encodeURIComponent(address)
  switch (format) {
    case 'clash':
      return 'clash://install-config?url=' + url
    case 'sing-box':
      return 'sing-box://import-remote-profile?url=' + url + '#' + encodeURIComponent(name)
    case 'surge':
      return 'surge:///install-config?url=' + url
  }
}

// 同一浏览器多次刷新复用设备标识，不存储可用于下载订阅的地址或令牌。
export function deviceID(storage: Pick<Storage, 'getItem' | 'setItem'>, subscriptionID: string) {
  const key = 'dtros-device-' + subscriptionID
  const existing = storage.getItem(key)
  if (existing && /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i.test(existing)) return existing
  const id = crypto.randomUUID()
  storage.setItem(key, id)
  return id
}
