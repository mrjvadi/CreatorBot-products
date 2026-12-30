# Third-party notice

The customer web app takes two approaches from **amo-bot** (MIT): the bridge
page that opens a VPN app from Telegram (`public/open.html`, `public/open.js`)
and keeping one idempotency key per payment attempt until the server has
answered (`products/webkit/src/miniapp/attempts.ts`). The code here is written
anew; the licence text is kept with the credit.

`qrcode-generator` (MIT, © Kazuhiko Arase) draws the QR codes; `lucide-react`
(ISC) draws the icons; Vazirmatn is under the SIL Open Font License.

## MIT License (amo-bot)

Copyright (c) 2026 AmoBot contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
