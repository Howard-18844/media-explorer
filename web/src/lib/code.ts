// splitCode takes a work's code off the front of its name, so the title can lead and the code stay quiet.
export function splitCode(name: string): { code: string; title: string } {
  const m = /^\[?((?:RJ|VJ|BJ)\d{5,8})\]?[\s_-]+(.+)$/i.exec(name)
  return m ? { code: m[1], title: m[2] } : { code: '', title: name }
}
