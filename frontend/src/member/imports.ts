export const clients = [
  { format: 'clash', name: 'Clash Verge Rev', platform: 'Windows · macOS · Linux' },
  { format: 'sing-box', name: 'sing-box', platform: 'Android · iOS · macOS' },
  { format: 'surge', name: 'Surge', platform: 'iOS · macOS' },
  // 通用分享链接订阅（Base64 URI 列表），各客户端的导入 URL Scheme 未经官方文档确认，只复制地址。
  { format: 'links', name: 'v2rayN · Shadowrocket · Hiddify', platform: 'Windows · Android · iOS' },
] as const

export type Format = (typeof clients)[number]['format']

export function importAddress(origin: string, format: Format, token: string) {
  if (!/^[A-Za-z0-9_-]+$/.test(token)) throw new Error('Invalid import token')
  return origin + '/api/v1/subscription/import/' + format + '/' + token
}

// clientScheme 返回客户端导入地址；为空表示该格式只能复制订阅地址手动添加。
export function clientScheme(format: Format, address: string, name: string): string {
  const url = encodeURIComponent(address)
  switch (format) {
    case 'clash':
      return 'clash://install-config?url=' + url
    case 'sing-box':
      return 'sing-box://import-remote-profile?url=' + url + '#' + encodeURIComponent(name)
    case 'surge':
      return 'surge:///install-config?url=' + url
    case 'links':
      return ''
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
