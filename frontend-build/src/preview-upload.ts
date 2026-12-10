// Uploads a drawing's SVG preview. The server sanitizes previews and rejects
// ones it cannot make safe (400 with {"error": "..."}); the returned message
// is shown to the user instead of failing silently. Returns null on success.
export async function uploadPreview(saveUrl: string, svg: string): Promise<string | null> {
  try {
    const res = await fetch(saveUrl + '/svg', {
      method: 'PUT',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'image/svg+xml' },
      body: svg,
    })
    if (res.ok) return null
    let detail = ''
    try {
      detail = (await res.json())?.error || ''
    } catch { /* non-JSON error body */ }
    return 'Drawing saved, but its preview was rejected' + (detail ? ': ' + detail : ` (HTTP ${res.status})`)
  } catch {
    return 'Drawing saved, but its preview could not be uploaded'
  }
}
