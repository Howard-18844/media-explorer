import qrcode from 'qrcode-generator'

// qrPath draws a text as a QR code: an SVG path of one unit a module, with the white margin of
// 4 that scanners need. Everything is drawn here; the text goes nowhere.
export function qrPath(text: string): { size: number; d: string } {
  const qr = qrcode(0, 'M') // 0: the smallest that holds it
  qr.addData(text)
  qr.make()
  const n = qr.getModuleCount()
  let d = ''
  for (let y = 0; y < n; y++) {
    for (let x = 0; x < n; x++) if (qr.isDark(y, x)) d += `M${x + 4} ${y + 4}h1v1h-1z`
  }
  return { size: n + 8, d }
}
