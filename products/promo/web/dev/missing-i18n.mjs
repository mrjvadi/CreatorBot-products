// Lists the English sentences in src/ that no Persian dictionary (kit or app) has yet.
//   node dev/missing-i18n.mjs
// A "sentence" is a string literal that starts with a capital letter or "{" and is not an import path.
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { createRequire } from 'node:module'
import path from 'node:path'

const here = path.resolve(import.meta.dirname, '..')
const require = createRequire(here + '/')
const ts = require('typescript')

const dict = new Set()
for (const dir of [path.resolve(here, '../../webkit/src/i18n'), path.join(here, 'src/i18n')]) {
  for (const f of readdirSync(dir).filter((n) => n.endsWith('.ts'))) {
    const js = ts.transpileModule(readFileSync(path.join(dir, f), 'utf8'), { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText
    const m = { exports: {} }
    new Function('module', 'exports', 'require', js)(m, m.exports, require)
    for (const k of Object.keys(m.exports.default)) dict.add(k)
  }
}

const found = new Map()
const walk = (d) => {
  for (const e of readdirSync(d)) {
    const p = path.join(d, e)
    if (statSync(p).isDirectory()) { if (e !== 'i18n') walk(p); continue }
    if (!/\.tsx?$/.test(e)) continue
    const sf = ts.createSourceFile(p, readFileSync(p, 'utf8'), ts.ScriptTarget.Latest, true)
    const visit = (n) => {
      if (ts.isStringLiteralLike(n) && !ts.isImportDeclaration(n.parent) && !ts.isExportDeclaration(n.parent)) {
        const s = n.text
        if (/^[A-Z{]/.test(s) && !/^[A-Z_]+$/.test(s) && !dict.has(s) && !/\.(ts|tsx|css)$/.test(s)) found.set(s, path.relative(here, p))
      }
      ts.forEachChild(n, visit)
    }
    visit(sf)
  }
}
walk(path.join(here, 'src'))
for (const [s, f] of found) console.log(`${f}\t${s}`)
console.log(`\n${found.size} missing`)
