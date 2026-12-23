// The file windows speak of files by path, also of ones no list shows any more: in SFW mode
// what names an adult one is not shown there either.
import { nameOf } from './files'
import { sfw } from './sfw.svelte'

// shown: words about the file at path (its name unless given). also: other places that say what
// it is, where it came from or a copy of it; one adult place hides it.
export function shown(path: string, words = nameOf(path), ...also: (string | undefined)[]): string {
  // All are asked, not only up to the first hidden one.
  return [path, ...also].map((p) => sfw.name(p, words)).find((w) => w !== words) ?? words
}
