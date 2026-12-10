// Regenerates the backend SVG sanitizer fixtures from real editor exports:
//   npm run svg-fixtures
// Builds svg-fixtures/gen.tsx, serves it on 127.0.0.1, opens it in headless
// Chrome (CHROME env var, or google-chrome/chromium on PATH; otherwise open
// the printed URL in any browser), and writes each export to
// backend/internal/svgsafe/testdata/<name>.svg. Embedded font data is
// shortened to keep the fixtures small; its structure is what matters.
import http from 'node:http'
import fs from 'node:fs'
import path from 'node:path'
import { spawn } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const dist = path.join(here, 'dist')
const outDir = path.resolve(here, '../../backend/internal/svgsafe/testdata')
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css' }

let chrome
const server = http.createServer((req, res) => {
  if (req.method === 'POST' && req.url === '/results') {
    let body = ''
    req.on('data', (c) => (body += c))
    req.on('end', () => {
      res.end('ok')
      const results = JSON.parse(body)
      if (results.error) {
        console.error('export failed:', results.error)
        process.exitCode = 1
      } else {
        fs.mkdirSync(outDir, { recursive: true })
        for (const [name, svg] of Object.entries(results)) {
          if (!/^[a-z0-9-]+$/.test(name) || typeof svg !== 'string') {
            console.error(`  skipping unexpected result ${JSON.stringify(name)}`)
            process.exitCode = 1
            continue
          }
          const small = svg.replace(/(data:(?:font|application)\/[a-z0-9.+-]+;base64,)[A-Za-z0-9+/=]{64,}/g, '$1d09GMgABAAAAAA==')
          fs.writeFileSync(path.join(outDir, name + '.svg'), small)
          console.log(`  ${name}.svg (${small.length} bytes)`)
        }
      }
      chrome?.kill()
      server.close()
    })
    return
  }
  const file = req.url === '/' ? 'index.html' : path.basename(req.url.split('?')[0])
  const src = file === 'index.html' ? path.join(here, file) : path.join(dist, file)
  fs.readFile(src, (err, data) => {
    if (err) return res.writeHead(404).end()
    res.writeHead(200, { 'Content-Type': types[path.extname(src)] || 'application/octet-stream' }).end(data)
  })
})

server.listen(0, '127.0.0.1', () => {
  const url = `http://127.0.0.1:${server.address().port}/`
  const bin = process.env.CHROME || ['google-chrome', 'chromium', 'chromium-browser'].find((b) =>
    (process.env.PATH || '').split(path.delimiter).some((d) => fs.existsSync(path.join(d, b))))
  const manual = () => console.log(`Open ${url} in a browser to export the fixtures.`)
  if (!bin) return manual()
  console.log(`Exporting with headless ${bin} (or open ${url} in a browser)…`)
  chrome = spawn(bin, ['--headless=new', '--disable-gpu', `--user-data-dir=${path.join(dist, 'chrome-profile')}`, url], { stdio: 'ignore' })
  chrome.on('error', manual)
  chrome.on('exit', (code) => { if (code && server.listening) manual() })
})
