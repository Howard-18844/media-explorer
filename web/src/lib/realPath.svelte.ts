// Where files really are on the server's disks. Paths in the app start with the name of a root; the
// server tells admins which folder that is.
class RealPath {
  roots = $state.raw<{ name: string; path?: string }[]>([])
  // of: the full path of a file or folder, or the app's own path where the server does not tell.
  of(path: string): string {
    const i = path.indexOf('/')
    const base = this.roots.find((r) => r.name === (i < 0 ? path : path.slice(0, i)))?.path
    if (!base) return path
    const sep = /^[A-Za-z]:|^\\\\/.test(base) ? '\\' : '/'
    const rest = i < 0 ? '' : path.slice(i + 1)
    if (!rest) return base
    return base.replace(/[\\/]+$/, '') + sep + (sep === '/' ? rest : rest.replaceAll('/', sep))
  }
}
export const realPath = new RealPath()
