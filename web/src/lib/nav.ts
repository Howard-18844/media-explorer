// Explorer-style navigation history plus URL-hash encoding.

export function createNav(start: string) {
  let stack: string[] = [start]
  let i = 0
  return {
    get current() {
      return stack[i]
    },
    get canBack() {
      return i > 0
    },
    get canForward() {
      return i < stack.length - 1
    },
    back(): string | null {
      if (i <= 0) return null
      i--
      return stack[i]
    },
    forward(): string | null {
      if (i >= stack.length - 1) return null
      i++
      return stack[i]
    },
    up(): string | null {
      const cur = stack[i]
      const k = cur.lastIndexOf('/')
      if (k < 0) return null
      const parent = cur.slice(0, k)
      stack = stack.slice(0, i + 1)
      stack.push(parent)
      i++
      return parent
    },
    go(path: string) {
      if (path === stack[i]) return
      stack = stack.slice(0, i + 1)
      stack.push(path)
      i++
    },
  }
}

export function parentOf(path: string): string | null {
  const k = path.lastIndexOf('/')
  return k < 0 ? null : path.slice(0, k)
}

export function toHash(path: string): string {
  return '#/b/' + path.split('/').map(encodeURIComponent).join('/')
}

export function fromHash(hash: string): string {
  const pre = '#/b/'
  if (!hash.startsWith(pre)) return ''
  try {
    return hash.slice(pre.length).split('/').map(decodeURIComponent).join('/')
  } catch {
    return ''
  }
}
