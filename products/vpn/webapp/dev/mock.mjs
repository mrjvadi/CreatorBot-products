// A dev server for looking at the app: the built bundle under /app/ and a
// pretend API with Persian data. The scenario is the `scn` field of the launch
// data. Not part of the bundle; nothing here is checked like the real server.
import { createServer } from 'node:http'
import { readFile } from 'node:fs/promises'
import { extname, join, normalize } from 'node:path'
import { fileURLToPath } from 'node:url'
import { data } from './data.mjs'

const dist = process.env.DIST ?? fileURLToPath(new URL('../../internal/webapp/dist', import.meta.url))
const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.woff2': 'font/woff2' }
const CSP = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'"

export function mock(port) {
  const server = createServer(async (req, res) => {
    const url = new URL(req.url, 'http://x')
    if (url.pathname.startsWith('/app/api/')) return api(req, res, url)
    const rel = normalize(url.pathname.replace(/^\/app\/?/, '') || 'index.html')
    try {
      let body = await readFile(join(dist, rel))
      if (rel === 'index.html') body = String(body).replace('name="bot-username" content=""', 'name="bot-username" content="nil_vpn_bot"')
      res.writeHead(200, { 'Content-Type': TYPES[extname(rel)] ?? 'application/octet-stream', 'Content-Security-Policy': CSP }).end(body)
    } catch {
      res.writeHead(404).end()
    }
  })
  return new Promise((ok) => server.listen(port, '127.0.0.1', () => ok(server)))
}

const chunks = async (req) => {
  const all = []
  for await (const c of req) all.push(c)
  return Buffer.concat(all)
}

async function api(req, res, url) {
  const path = url.pathname.slice('/app/api'.length)
  const body = await chunks(req)
  const send = (status, value) => res.writeHead(status, { 'Content-Type': 'application/json' }).end(JSON.stringify(value))
  let scn = (req.headers.authorization ?? '').replace('Bearer t-', '')
  if (path === '/session') scn = new URLSearchParams(JSON.parse(body).init_data).get('scn') ?? 'main'
  const [status, value] = data(scn, req.method, path, body.length && path !== '/session' && !path.includes('receipt') ? JSON.parse(body) : {})
  if (scn === 'slow' && path !== '/session') return
  send(status, value)
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  await mock(Number(process.env.PORT ?? 8092))
  console.log('mock on http://127.0.0.1:' + (process.env.PORT ?? 8092) + '/app/')
}
