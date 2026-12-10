// Fixture generator: exports sample drawings with the same library versions
// and export options as the editor islands, so the backend SVG sanitizer can
// be tested against real output. Run with `npm run svg-fixtures`.
import { createRoot } from 'react-dom/client'
import { convertToExcalidrawElements, exportToSvg } from '@excalidraw/excalidraw'
import { Tldraw, AssetRecordType, createShapeId, toRichText, type Editor } from 'tldraw'
import 'tldraw/tldraw.css'

// 1x1 PNG and a tiny SVG used as embedded images.
const PNG = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=='
const SVG = 'data:image/svg+xml;base64,' + btoa('<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="red"/></svg>')

async function excalidraw(): Promise<Record<string, string>> {
  const out: Record<string, string> = {}
  const exp = async (name: string, skeleton: any[], files: any = {}) => {
    const elements = convertToExcalidrawElements(skeleton as any)
    const svg = await exportToSvg({
      elements,
      appState: { exportBackground: true, viewBackgroundColor: '#fefefe' } as any,
      files,
      exportPadding: 16,
      skipInliningFonts: true,
    })
    out['excalidraw-' + name] = svg.outerHTML
  }
  await exp('shapes-text', [
    { type: 'rectangle', x: 0, y: 0, width: 200, height: 80, label: { text: 'Phase one & <done>' } },
    { type: 'ellipse', x: 260, y: 0, width: 120, height: 80, backgroundColor: '#a5d8ff', fillStyle: 'hachure' },
    { type: 'text', x: 0, y: 120, text: 'Free text\nsecond line' },
    { type: 'arrow', x: 200, y: 40, width: 60, height: 0, label: { text: 'next' } },
    { type: 'line', x: 0, y: 200, width: 100, height: 20 },
  ])
  await exp('links', [
    { type: 'rectangle', x: 0, y: 0, width: 120, height: 60, link: 'https://example.com/docs?a=1&b=2' },
    { type: 'text', x: 0, y: 100, text: 'mail me', link: 'mailto:someone@example.com' },
    { type: 'embeddable', x: 200, y: 0, width: 320, height: 180, link: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ' },
  ])
  await exp('frame', [
    { type: 'rectangle', id: 'r1', x: 20, y: 20, width: 100, height: 60 },
    { type: 'frame', children: ['r1'], name: 'My frame' },
  ])
  await exp('images', [
    { type: 'image', x: 0, y: 0, width: 50, height: 50, fileId: 'png1' },
    { type: 'image', x: 80, y: 0, width: 50, height: 50, fileId: 'svg1' },
  ], {
    png1: { id: 'png1', mimeType: 'image/png', dataURL: PNG, created: 1 },
    svg1: { id: 'svg1', mimeType: 'image/svg+xml', dataURL: SVG, created: 1 },
  })
  return out
}

function link(text: string, href: string) {
  return {
    type: 'doc',
    content: [{ type: 'paragraph', content: [
      { type: 'text', text: 'See ' },
      { type: 'text', text, marks: [{ type: 'link', attrs: { href, target: '_blank', rel: 'noopener noreferrer nofollow' } }] },
      { type: 'text', text: ' and ' },
      { type: 'text', text: 'bold', marks: [{ type: 'bold' }] },
      { type: 'text', text: ' / ' },
      { type: 'text', text: 'code', marks: [{ type: 'code' }] },
    ] }, { type: 'bulletList', content: [{ type: 'listItem', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'item <one>' }] }] }] }],
  } as any
}

async function tldraw(editor: Editor): Promise<Record<string, string>> {
  const out: Record<string, string> = {}
  const exp = async (name: string, create: () => void) => {
    editor.selectAll().deleteShapes(editor.getSelectedShapeIds())
    create()
    const ids = [...editor.getCurrentPageShapeIds()]
    const res = await editor.getSvgString(ids, { background: true, padding: 16 })
    out['tldraw-' + name] = res ? res.svg : 'EXPORT FAILED'
  }
  await exp('shapes-text', () => {
    editor.createShapes([
      { id: createShapeId('g'), type: 'geo', x: 0, y: 0, props: { w: 200, h: 100, richText: toRichText('Hello & <world>') } },
      { id: createShapeId('t'), type: 'text', x: 0, y: 150, props: { richText: toRichText('plain text') } },
      { id: createShapeId('n'), type: 'note', x: 300, y: 0, props: { richText: toRichText('a sticky note') } },
      { id: createShapeId('a'), type: 'arrow', x: 200, y: 50, props: { start: { x: 0, y: 0 }, end: { x: 100, y: 0 }, richText: toRichText('label') } },
      { id: createShapeId('d'), type: 'line', x: 0, y: 250 },
    ] as any)
  })
  await exp('rich-links', () => {
    editor.createShapes([
      { id: createShapeId('t2'), type: 'text', x: 0, y: 0, props: { richText: link('the docs', 'https://example.com/docs?a=1&b=2'), autoSize: true } },
      { id: createShapeId('g2'), type: 'geo', x: 0, y: 120, props: { w: 240, h: 120, richText: link('mail', 'mailto:someone@example.com'), url: 'https://example.com/shape' } },
    ] as any)
  })
  await exp('frame-image', () => {
    const assetId = AssetRecordType.createId('png')
    editor.createAssets([{ id: assetId, typeName: 'asset', type: 'image', props: { name: 'p.png', src: PNG, w: 1, h: 1, mimeType: 'image/png', isAnimated: false }, meta: {} } as any])
    editor.createShapes([
      { id: createShapeId('f'), type: 'frame', x: 0, y: 0, props: { w: 300, h: 200, name: 'Frame & co' } },
      { id: createShapeId('i'), type: 'image', x: 20, y: 20, props: { w: 50, h: 50, assetId } },
    ] as any)
  })
  return out
}

async function run(editor: Editor) {
  let body: string
  try {
    body = JSON.stringify({ ...(await excalidraw()), ...(await tldraw(editor)) })
  } catch (e: any) {
    body = JSON.stringify({ error: String(e?.stack || e) })
  }
  await fetch('/results', { method: 'POST', body })
  document.title = 'done'
}

createRoot(document.getElementById('root')!).render(
  <div style={{ position: 'fixed', inset: 0 }}>
    <Tldraw onMount={(editor) => { run(editor) }} />
  </div>
)
