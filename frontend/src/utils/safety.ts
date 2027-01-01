const DANGEROUS_EXTENSIONS = new Set([
  'exe', 'msi', 'msp', 'msix', 'appx',
  'bat', 'cmd', 'com', 'scr', 'pif',
  'ps1', 'psm1', 'vbs', 'vbe', 'js',
  'jse', 'wsf', 'wsh', 'hta', 'reg',
  'lnk', 'url', 'apk', 'xapk', 'aab',
  'sh', 'bash', 'command', 'jar', 'dll',
  'sys', 'docm', 'xlsm', 'pptm', 'iso',
])

export function isDangerousFileName(name: string): boolean {
  const base = name.split(/[\\/]/).pop()?.trim().replace(/[. ]+$/, '') ?? ''
  if (!base || base === '.' || base === '..') return false
  const dot = base.lastIndexOf('.')
  if (dot <= 0 || dot === base.length - 1) return false
  return DANGEROUS_EXTENSIONS.has(base.slice(dot + 1).toLowerCase())
}

export function parseManualPeerAddress(raw: string): { host: string; port: number } | undefined {
  const value = raw.trim()
  if (!value || value.length > 255 || /[\x00\r\n]/.test(value)) return undefined
  let host = ''
  let portStr = ''
  if (value.startsWith('[')) {
    const close = value.indexOf(']')
    if (close <= 1 || value[close + 1] !== ':') return undefined
    host = value.slice(1, close)
    portStr = value.slice(close + 2)
  } else {
    const colon = value.lastIndexOf(':')
    if (colon <= 0 || value.indexOf(':') !== colon) return undefined
    host = value.slice(0, colon)
    portStr = value.slice(colon + 1)
  }
  if (!/^\d{1,5}$/.test(portStr)) return undefined
  const port = Number(portStr)
  if (!Number.isInteger(port) || port < 1 || port > 65535) return undefined
  if (!host || host.length > 253 || host === '0.0.0.0' || host === '::') return undefined
  if (!/^[a-zA-Z0-9.:-]+$/.test(host)) return undefined
  return { host, port }
}
