// The rules money rests on, run against the shared source: one key per attempt
// until the server has judged it, and one new session after a 401.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { build } from 'esbuild'

const source = new URL('../../../webkit/src/miniapp/', import.meta.url)
const load = async (file) => {
  const out = await build({ entryPoints: [new URL(file, source).pathname].map(decodeURIComponent), bundle: true, format: 'esm', write: false })
  return import('data:text/javascript;base64,' + Buffer.from(out.outputFiles[0].text).toString('base64'))
}
globalThis.window = { setTimeout, clearTimeout }
const { createClient } = await load('client.ts')

// One bundle, so a refusal is made with the attempts' own class.
const bundle = await build({ stdin: { contents: "export * from './attempts'\nexport * from './client'", resolveDir: decodeURIComponent(source.pathname), loader: 'ts' }, bundle: true, format: 'esm', write: false })
const both = await import('data:text/javascript;base64,' + Buffer.from(bundle.outputFiles[0].text).toString('base64'))

test('a key stays until the server has judged the attempt', async () => {
  const attempts = both.createAttempts('t', null)
  const keys = []
  const run = (status) => attempts.run('buy', async (key) => {
    keys.push(key)
    if (status !== 200) throw new both.ApiError(status, 'x')
  }).catch(() => undefined)
  for (const status of [0, 500, 429, 401, 422, 200, 200]) await run(status)
  assert.equal(new Set(keys.slice(0, 5)).size, 1, 'no answer, 5xx, 429 and 401 keep the key')
  assert.notEqual(keys[5], keys[4], 'a refusal ends the attempt')
  assert.notEqual(keys[6], keys[5], 'so does success')
})

test('a 401 makes one new session and no more', async () => {
  const calls = []
  let tokens = 0
  globalThis.fetch = async (url, init) => {
    calls.push(url)
    if (url.endsWith('/session')) return new Response(JSON.stringify({ token: 't' + ++tokens }))
    const fresh = init.headers.Authorization === 'Bearer t2'
    return new Response(JSON.stringify(fresh && url.endsWith('/ok') ? { ok: true } : { error: 'unauthorized' }), { status: fresh && url.endsWith('/ok') ? 200 : 401 })
  }
  const client = createClient({ base: '/a', initData: 'x', language: () => 'fa' })
  assert.deepEqual(await client.get('/ok'), { ok: true })
  assert.equal(tokens, 2)
  await assert.rejects(client.get('/no'), { code: 'unauthorized' })
  assert.equal(tokens, 3)
})
