export function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

export function span(cls: string, text: string): string {
  return `<span class="${cls}">${escapeHtml(text)}</span>`
}

function skipHorizontalSpace(source: string, index: number): number {
  let i = index
  while (i < source.length && (source[i] === ' ' || source[i] === '\t')) {
    i++
  }
  return i
}

function scanBasicStringEnd(source: string, start: number): number {
  let i = start + 1
  while (i < source.length && source[i] !== '\n') {
    if (source[i] === '\\' && i + 1 < source.length && source[i + 1] !== '\n') {
      i += 2
      continue
    }
    if (source[i] === '"') {
      return i + 1
    }
    i++
  }
  return i
}

function scanLiteralStringEnd(source: string, start: number): number {
  let i = start + 1
  while (i < source.length && source[i] !== '\n') {
    if (source[i] === "'") {
      return i + 1
    }
    i++
  }
  return i
}

function scanMultilineBasicEnd(source: string, start: number): number {
  let i = start + 3
  while (i < source.length) {
    if (source[i] === '\\' && i + 1 < source.length) {
      i += 2
      continue
    }
    if (source.startsWith('"""', i)) {
      i += 3
      while (i < source.length && source[i] === '"' && i - start < 5) {
        i++
      }
      return i
    }
    i++
  }
  return source.length
}

function scanMultilineLiteralEnd(source: string, start: number): number {
  let i = start + 3
  while (i < source.length) {
    if (source.startsWith("'''", i)) {
      i += 3
      while (i < source.length && source[i] === "'" && i - start < 5) {
        i++
      }
      return i
    }
    i++
  }
  return source.length
}

function scanTableHeaderEnd(source: string, start: number): number {
  let depth = 0
  let i = start
  while (i < source.length && source[i] !== '\n') {
    const ch = source[i]
    if (ch === '"') {
      i = scanBasicStringEnd(source, i)
      continue
    }
    if (ch === "'") {
      i = scanLiteralStringEnd(source, i)
      continue
    }
    if (ch === '[') {
      depth++
    } else if (ch === ']') {
      depth--
      if (depth === 0) {
        return i + 1
      }
    }
    i++
  }
  return start
}

function hasFollowingEquals(source: string, index: number): boolean {
  const next = skipHorizontalSpace(source, index)
  return source[next] === '='
}

export function highlightToml(source: string): string {
  let out = ''
  let i = 0
  let lineStart = true
  let expectKey = true

  while (i < source.length) {
    const ch = source[i]

    if (ch === '\n' || ch === '\r') {
      out += ch
      i++
      if (ch === '\r' && source[i] === '\n') {
        out += '\n'
        i++
      }
      lineStart = true
      expectKey = true
      continue
    }

    if (ch === ' ' || ch === '\t') {
      const end = skipHorizontalSpace(source, i)
      out += source.slice(i, end)
      i = end
      continue
    }

    if (ch === '#') {
      let end = i + 1
      while (
        end < source.length &&
        source[end] !== '\n' &&
        source[end] !== '\r'
      ) {
        end++
      }
      out += span('tok-comment', source.slice(i, end))
      i = end
      lineStart = false
      continue
    }

    if (lineStart && ch === '[') {
      const headerEnd = scanTableHeaderEnd(source, i)
      if (headerEnd > i) {
        out += span('tok-table', source.slice(i, headerEnd))
        i = headerEnd
        lineStart = false
        expectKey = false
        continue
      }
    }

    lineStart = false

    if (source.startsWith('"""', i)) {
      const end = scanMultilineBasicEnd(source, i)
      out += span('tok-string', source.slice(i, end))
      i = end
      expectKey = false
      continue
    }

    if (source.startsWith("'''", i)) {
      const end = scanMultilineLiteralEnd(source, i)
      out += span('tok-string', source.slice(i, end))
      i = end
      expectKey = false
      continue
    }

    if (ch === '"' || ch === "'") {
      const end =
        ch === '"'
          ? scanBasicStringEnd(source, i)
          : scanLiteralStringEnd(source, i)
      const isKey = expectKey && hasFollowingEquals(source, end)
      out += span(isKey ? 'tok-key' : 'tok-string', source.slice(i, end))
      i = end
      expectKey = false
      continue
    }

    if (
      ch === '=' ||
      ch === '{' ||
      ch === '}' ||
      ch === '[' ||
      ch === ']' ||
      ch === ','
    ) {
      out += span('tok-punct', ch)
      i++
      expectKey = ch === '{' || ch === ','
      continue
    }

    if (expectKey) {
      const keyMatch = /^[A-Za-z0-9_.-]+/.exec(source.slice(i))
      if (keyMatch && hasFollowingEquals(source, i + keyMatch[0].length)) {
        const token = keyMatch[0]
        out += span('tok-key', token)
        i += token.length
        expectKey = false
        continue
      }
    }

    const numMatch =
      /^(?:true|false|0x[0-9A-Fa-f_]+|0o[0-7_]+|0b[01_]+|[+-]?\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d[\d_]*)?)\b/.exec(
        source.slice(i),
      )
    if (numMatch) {
      out += span('tok-number', numMatch[0])
      i += numMatch[0].length
      expectKey = false
      continue
    }

    out += escapeHtml(ch)
    i++
    expectKey = false
  }

  if (source.endsWith('\n')) {
    out += ' '
  }
  return out
}
