import { escapeHtml, span } from './tomlHighlight'

const ATOM = String.raw`"(?:\\.|[^"\\\n])*"|\{[^\s{}]+\}|(?!\/\/|\/\*)[^\s:,(){}"|]`
const KEY = new RegExp(
  String.raw`(?:${ATOM})(?:[ \t]*(?:${ATOM}))*(?=[ \t]*:(?!\\))`,
  'y',
)
const BLOCK = new RegExp(
  String.raw`(?:${ATOM})(?:[ \t]*(?:${ATOM}))*(?=[ \t]*\{(?:\s|\}|$|[^\s{}]+:))`,
  'y',
)
const STRING = /"(?:\\.|[^"\\\n])*"?|\{[^\s{}:]+\}/y
const NUMBER =
  /(?:true|false|\d+(?:\.\d+)?(?:ns|us|µs|ms|s|m|h)?)(?=[\s,(){}|]|$)/y
const WORD = /[^\s,(){}|]+/y

function scanBlockCommentEnd(source: string, start: number): number {
  let depth = 0
  let i = start
  while (i < source.length) {
    if (source.startsWith('/*', i)) {
      depth++
      i += 2
    } else if (source.startsWith('*/', i)) {
      depth--
      i += 2
      if (depth === 0) return i
    } else {
      i++
    }
  }
  return source.length
}

export function highlightDvk(source: string): string {
  let out = ''
  let i = 0
  // Whether a key or block name can start here.
  let entryStart = true

  function match(pattern: RegExp): string {
    pattern.lastIndex = i
    return pattern.exec(source)?.[0] ?? ''
  }

  while (i < source.length) {
    const ch = source[i]
    if (/\s/.test(ch)) {
      out += ch
      if (ch === '\n') entryStart = true
      i++
      continue
    }

    let token = ''
    let cls = ''
    if (source.startsWith('//', i)) {
      const end = source.indexOf('\n', i)
      token = source.slice(i, end < 0 ? source.length : end)
      cls = 'tok-comment'
    } else if (source.startsWith('/*', i)) {
      token = source.slice(i, scanBlockCommentEnd(source, i))
      cls = 'tok-comment'
    } else if (entryStart && (token = match(KEY))) {
      cls = 'tok-key'
    } else if (entryStart && (token = match(BLOCK))) {
      cls = 'tok-table'
    } else if ((token = match(STRING))) {
      cls = 'tok-string'
    } else if (/[,(){}|:]/.test(ch)) {
      token = ch
      cls = 'tok-punct'
    } else if ((token = match(NUMBER))) {
      cls = 'tok-number'
    } else {
      token = match(WORD)
    }

    out += cls ? span(cls, token) : escapeHtml(token)
    i += token.length
    if (cls !== 'tok-comment') {
      entryStart = cls === 'tok-punct' && (token === '{' || token === ',')
    }
  }

  // Keep the last empty line visible.
  return source.endsWith('\n') ? out + ' ' : out
}
