// Downloads a file the server only gives to signed-in users (e.g. /api/ui-usage.jsonl): fetches
// it with the session token and saves it under the name the server suggests.
import { currentSessionToken } from '../stores/api'

export async function downloadAuthenticated(path: string, fallbackName: string): Promise<void> {
  const token = currentSessionToken()
  const res = await fetch(path, {
    headers: token ? { 'Session-Token': token } : {},
    credentials: 'include',
  })
  if (!res.ok) throw new Error(`Download failed (${res.status})`)
  const url = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = filenameFromDisposition(res.headers.get('Content-Disposition')) || fallbackName
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function filenameFromDisposition(disposition: string | null): string {
  return /filename="([^"]+)"/.exec(disposition ?? '')?.[1] ?? ''
}
