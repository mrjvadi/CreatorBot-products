// open.js opens only the import schemes the app offers, never anything else.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'

const source = readFileSync(new URL('../public/open.js', import.meta.url), 'utf8')

function visit(to) {
  const els = {}
  const document = { documentElement: {}, getElementById: (id) => (els[id] ??= { hidden: true, textContent: '', href: '' }) }
  const location = { hash: '#' + new URLSearchParams({ to, name: 'App' }) }
  vm.runInNewContext(source, { document, location, URL, URLSearchParams, atob, decodeURIComponent })
  return els
}

const link = 'https://sub.example.com/s/abc'

test('the links the server makes are offered', () => {
  for (const to of [
    'v2rayng://install-sub/?url=' + encodeURIComponent(link) + '#x',
    'hiddify://import/' + link + '#x',
    'happ://add/' + link,
    'streisand://import/' + link + '#x',
    'clash://install-config?url=' + encodeURIComponent(link) + '&name=x',
    'sub://' + Buffer.from(link).toString('base64') + '#x',
  ]) {
    const els = visit(to)
    assert.equal(els.open.href, to, to)
    assert.equal(els.host.textContent, 'sub.example.com', to)
  }
})

test('everything else is refused', () => {
  for (const to of [
    'javascript:alert(1)//' + link,
    'data:text/html,' + link,
    'intent://add/' + link,
    'https://evil.example.com/',
    'vless://uuid@host:443',
    'happ://add/notaurl',
    'happ://add/https://user:pw@evil.example.com/',
    'happ://add/' + link + ' x',
    '',
  ]) {
    assert.equal(visit(to).open?.href ?? '', '', to)
  }
})
