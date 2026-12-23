// Lists texts a user would see that are not wrapped in t()/say()/msg() (src/lib/i18n.svelte.ts).
// node scripts/untranslated.mjs                 counts per file
// node scripts/untranslated.mjs --list <file>   the literals of one file
import { readFileSync, readdirSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parse } from 'svelte/compiler'

const WEB = join(dirname(fileURLToPath(import.meta.url)), '..')

// Words that stay as they are in Chinese: codes, units, names of products, keys of the keyboard.
const ALLOWED = new Set(('RJ PV SFW ZIP PDF TXT CSV dB Hz kHz ms s h m px x KB MB GB TB LUFS EQ HDR FPS fps kbps Mbps K p EN MX Player Pro ' +
  'DLsite NVIDIA Gemini Google Cloud Vision Media Explorer media-explorer Android VAAPI ASMR JAV URL API http https socks ME_TRANSCODE_LIMIT dev r ' +
  'Escape Enter ArrowUp ArrowDown ArrowLeft ArrowRight PageUp PageDown Backspace Shift Control Ctrl Meta Alt Tab F2 F11 Space ' +
  'P N M F Esc ' +
  'AbortError NotAllowedError NotSupportedError QuotaExceededError Range Content-Type').split(' '))
// Whole texts that are not for people, or name a language in that language.
const ALLOWED_TEXT = new Set(['Show the site in English', 'English', 'Inter UI', 'Kana'])
// Files with no texts of their own, or that are the texts.
const SKIP = new Set(['src/lib/zh-hant.ts', 'src/lib/i18n.svelte.ts'])

const TEXT_ATTRS = new Set(['aria-label', 'aria-valuetext', 'aria-description', 'title', 'placeholder', 'alt', 'label', 'hint', 'text', 'start', 'end', 'empty', 'heading', 'action', 'confirm', 'note'])
const CODE_ATTRS = new Set(['style:transform', 'transform', 'class', 'style', 'd', 'viewBox', 'href', 'src', 'id', 'type', 'role', 'name', 'for', 'accept', 'inputmode', 'autocomplete', 'transform', 'points', 'fill', 'key', 'rel', 'target'])
const CODE_CALLS = new Set(['Set', 'querySelector', 'querySelectorAll', 'closest', 'matches', 'matchMedia', 'addEventListener', 'removeEventListener', 'getItem', 'setItem', 'removeItem',
  'getAttribute', 'setAttribute', 'removeAttribute', 'createElement', 'createElementNS', 'getContext', 'startsWith', 'endsWith', 'includes', 'indexOf', 'split', 'localeCompare', 'join',
  'add', 'remove', 'contains', 'has', 'get', 'set', 'delete', 'append', 'RegExp', 'postMessage', 'getElementById', 'DOMException', 'skipText', 'log', 'warn', 'debug', 'call', 'setProperty', 'toggle', 'dispatchEvent'])
const GLOBAL_CALLS = new Set(['Set', 'matchMedia', 'RegExp', 'DOMException', 'skipText', 'addEventListener', 'removeEventListener'])
const WRAPPERS = new Set(['t', 'tx', 'say', 'msg'])

const bare = (s) => (s.match(/[A-Za-z][A-Za-z0-9_-]*/g) ?? []).every((w) => ALLOWED.has(w))
const visible = (s) => /[A-Za-z]/.test(s) && !ALLOWED_TEXT.has(s.trim()) && !bare(s)
const codeish = (s) => /^\s*[./#[(<&?]|^me[.:]|var\(|calc\(|url\(|\d(px|%|deg)|translate[XY3]?\(|inset\(|scale\(|rotate\(|[={};]|:\S|^[a-z-]+\/[a-z0-9.+*-]+|\bsolid\b|cubic-bezier/.test(s)
// In a script only what reads like a phrase counts: a capital first letter, or words with spaces.
const prose = (s) => !codeish(s) && visible(s) && (/^[^A-Za-z]*[A-Z][a-z’'\u2019]+([ .,:!?…]|$)/.test(s) || /[a-z’]{2,}[,:]? [a-z]{2,}/i.test(s) || /^ [a-z]{3,}/.test(s) || /^\d.* (to|or|h|min)\b/.test(s))

function calleeName(n) {
  const c = n.callee
  return c.type === 'Identifier' ? c.name : c.type === 'MemberExpression' ? c.property.name ?? '' : ''
}
// literals of a key argument: 'a', or n === 1 ? 'a' : 'b'.
function keyArgs(n, out) {
  if (!n) return
  if (n.type === 'Literal' && typeof n.value === 'string') { if (n.value) out.push(n.value) }
  else if (n.type === 'ConditionalExpression') { keyArgs(n.consequent, out); keyArgs(n.alternate, out) }
  else if (n.type === 'LogicalExpression') { keyArgs(n.left, out); keyArgs(n.right, out) }
}

// scanSource returns the unwrapped literals and the keys used, of one component or script.
export function scanSource(source, file) {
  const svelte = file.endsWith('.svelte')
  const src = svelte ? source : `<script lang="ts">${source}\n</script>`
  const ast = parse(src, { modern: true })
  const found = [], keys = []
  const line = (pos) => src.slice(0, pos).split('\n').length
  const add = (node, text, kind, up) => found.push({ line: line(node.start), start: node.start, end: node.end, text, kind, node, up })

  function walk(n, up, shown) {
    if (Array.isArray(n)) { for (const c of n) walk(c, up, shown); return }
    if (!n || typeof n.type !== 'string') return
    const parent = up[up.length - 1]
    const chain = [...up, n]
    switch (n.type) {
      case 'ImportDeclaration': case 'ExportAllDeclaration': case 'StyleSheet': case 'StyleDirective': case 'Comment': return
      case 'Text':
        if (parent?.type !== 'Attribute' && visible(n.data)) add(n, n.data, 'text', up)
        return
      case 'Attribute': {
        if (n.value === true) return
        const vals = Array.isArray(n.value) ? n.value : [n.value]
        const text = TEXT_ATTRS.has(n.name)
        for (const v of vals) {
          if (v.type === 'Text') { if (text && visible(v.data)) add(v, v.data, 'attr', chain) }
          else if (!CODE_ATTRS.has(n.name) && !n.name.startsWith('data-')) walk(v.expression, [...chain, v], text)
        }
        return
      }
      case 'ExpressionTag': walk(n.expression, chain, parent?.type !== 'Attribute'); return
      case 'CallExpression': case 'NewExpression': {
        const name = calleeName(n)
        if (WRAPPERS.has(name) && n.callee.type === 'Identifier') {
          keyArgs(n.arguments[0], keys)
          walk(n.callee, chain, false)
          // What the key argument compares against is not shown; the other arguments are.
          const key = n.arguments[0]
          if (key?.type === 'ConditionalExpression') walk(key.test, chain, false)
          walk(n.arguments.slice(1), chain, false)
          return
        }
        walk(n.callee, chain, shown)
        walk(n.arguments, chain, CODE_CALLS.has(name) && (n.callee.type === 'MemberExpression' || GLOBAL_CALLS.has(name)) ? null : false)
        return
      }
      case 'BinaryExpression':
        if (/^([=!]==?|in|instanceof)$/.test(n.operator)) { walk(n.left, chain, null); walk(n.right, chain, null); return }
        break
      case 'ConditionalExpression': walk(n.test, chain, false); walk(n.consequent, chain, shown); walk(n.alternate, chain, shown); return
      case 'Property': if (n.computed) walk(n.key, chain, null); walk(n.value, chain, shown === true ? false : shown); return
      case 'MemberExpression': walk(n.object, chain, false); if (n.computed) walk(n.property, chain, null); return
      case 'SwitchCase': walk(n.test, chain, null); walk(n.consequent, chain, shown); return
      case 'Literal':
        if (typeof n.value === 'string' && shown !== null && (shown ? visible(n.value) && !codeish(n.value) : prose(n.value))) add(n, n.value, 'str', up)
        return
      case 'TemplateLiteral': {
        if (shown !== null) {
          const q = n.quasis.map((x) => x.value.cooked ?? x.value.raw)
          const whole = q.join(' 0 ')
          if (!codeish(whole) && q.some((s) => (shown ? visible(s) : prose(s) || /(^|\s)[a-z]{3,}(\s|$|[.,…])/i.test(s) && /\s/.test(whole) && visible(s)))) add(n, whole, 'tpl', up)
        }
        walk(n.expressions, chain, shown)
        return
      }
    }
    if (n.type.startsWith('TS') && !/Expression$/.test(n.type) && n.type !== 'TSEnumDeclaration') return
    for (const [k, v] of Object.entries(n)) {
      if (k === 'parent' || k === 'metadata' || !v || typeof v !== 'object') continue
      walk(v, chain, shown === null ? null : n.type === 'LogicalExpression' || n.type === 'ArrayExpression' ? shown : false)
    }
  }
  walk(ast.module?.content, [], false)
  walk(ast.instance?.content, [], false)
  if (svelte) walk(ast.fragment, [], false)
  return { found, keys, src }
}

export function files() {
  const list = (dir, re) => readdirSync(join(WEB, dir)).filter((f) => re.test(f) && !/\.test\.ts$|\.d\.ts$/.test(f)).map((f) => `${dir}/${f}`)
  return ['src/App.svelte', ...list('src/components', /\.svelte$/), ...list('src/lib', /\.ts$/)].filter((f) => !SKIP.has(f))
}
export const scan = (file) => scanSource(readFileSync(join(WEB, file), 'utf8'), file)

if (process.argv[1] && relative(process.argv[1], fileURLToPath(import.meta.url)) === '') {
  const i = process.argv.indexOf('--list')
  let total = 0
  if (i > 0) {
    for (const f of process.argv.slice(i + 1)) {
      console.log(`== ${f}`)
      for (const x of scan(f).found) console.log(`${x.line} ${x.kind}: ${x.text.replace(/\s+/g, ' ').trim()}`)
    }
  } else {
    for (const f of files()) { const n = scan(f).found.length; if (n) console.log(`${n}\t${f}`); total += n }
    console.log(`${total}\ttotal`)
  }
}
