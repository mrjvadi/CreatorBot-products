// A drawn stand-in for a bank receipt: a white slip with grey lines.
import { deflateSync, crc32 } from 'node:zlib'

function chunk(type, data) {
  const body = Buffer.concat([Buffer.from(type), data])
  const out = Buffer.alloc(body.length + 8)
  out.writeUInt32BE(data.length, 0)
  body.copy(out, 4)
  out.writeUInt32BE(crc32(body) >>> 0, body.length + 4)
  return out
}

export function fakeReceipt(w, h) {
  const rows = Buffer.alloc((w * 3 + 1) * h, 0xf4)
  for (let y = 0; y < h; y++) {
    rows[y * (w * 3 + 1)] = 0
    const line = y > 40 && y % 36 < 9
    for (let x = 30; line && x < w - 30 - ((y * 7) % 90); x++) rows.fill(0x9a, y * (w * 3 + 1) + 1 + x * 3, y * (w * 3 + 1) + 4 + x * 3)
  }
  const head = Buffer.alloc(13)
  head.writeUInt32BE(w, 0)
  head.writeUInt32BE(h, 4)
  head.set([8, 2, 0, 0, 0], 8)
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', head), chunk('IDAT', deflateSync(rows)), chunk('IEND', Buffer.alloc(0))])
}
