// A QR code drawn here, on a white tile so it scans in the dark theme too.

import { useMemo } from 'react'
import qrcode from 'qrcode-generator'

function path(text: string): { d: string; size: number } | null {
  try {
    const qr = qrcode(0, 'M')
    qr.addData(text, 'Byte')
    qr.make()
    const size = qr.getModuleCount()
    let d = ''
    for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) if (qr.isDark(y, x)) d += `M${x} ${y}h1v1h-1z`
    return { d, size }
  } catch {
    return null /* longer than a QR code holds */
  }
}

export function QR({ text, label, tooLong }: { text: string; label: string; tooLong: string }) {
  const code = useMemo(() => path(text), [text])
  if (!code) return <p className="m-hint qr-none">{tooLong}</p>
  return (
    <div className="qr">
      <svg viewBox={`-2 -2 ${code.size + 4} ${code.size + 4}`} role="img" aria-label={label} shapeRendering="crispEdges">
        <rect x="-2" y="-2" width={code.size + 4} height={code.size + 4} fill="white" />
        <path d={code.d} fill="black" />
      </svg>
    </div>
  )
}
