// Run by `npm run build`. Every language must have the same keys and the same
// {placeholders}, every key must be used, and open.js's two tables must agree.
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join } from 'node:path'

const root = fileURLToPath(new URL('.', import.meta.url))
const dir = join(root, 'src/i18n')
const dicts = Object.fromEntries(readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => [f, JSON.parse(readFileSync(join(dir, f), 'utf8'))]))
const problems = []
const holes = (s) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join()
const base = dicts['fa.json']

for (const [file, dict] of Object.entries(dicts)) {
  for (const key of Object.keys(base)) {
    if (!(key in dict)) problems.push(`${file}: missing "${key}"`)
    else if (holes(dict[key]) !== holes(base[key])) problems.push(`${file}: "${key}" has other placeholders than fa.json`)
  }
  for (const key of Object.keys(dict)) if (!(key in base)) problems.push(`${file}: "${key}" is not in fa.json`)
}

const sources = []
const walk = (d) => readdirSync(d).forEach((n) => {
  const p = join(d, n)
  if (statSync(p).isDirectory()) walk(p)
  else if (/\.tsx?$/.test(n)) sources.push(readFileSync(p, 'utf8'))
})
walk(join(root, 'src'))
const code = sources.join('\n')
// A key is used literally, or through a template such as `status.${s}`.
const prefixes = [...code.matchAll(/`([a-z_]+\.)\$\{/g)].map((m) => m[1])
for (const key of Object.keys(base)) {
  if (!code.includes(`'${key}'`) && !prefixes.some((p) => key.startsWith(p))) problems.push(`"${key}" is never used`)
}

const open = readFileSync(join(root, 'public/open.js'), 'utf8')
const tables = [...open.matchAll(/^ {4}(fa|en): \{([\s\S]*?)^ {4}\}/gm)].map((m) => [...m[2].matchAll(/^ {6}(\w+):/gm)].map((k) => k[1]).join())
if (tables.length !== 2 || tables[0] !== tables[1]) problems.push('public/open.js: fa and en tables differ')

if (problems.length) {
  console.error('i18n:\n' + problems.join('\n'))
  process.exit(1)
}
console.log(`i18n: ${Object.keys(base).length} keys in ${Object.keys(dicts).length} languages, all used`)
