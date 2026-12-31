# CreatorBot Products

Source for the product bots and supporting services of [CreatorBot](https://github.com/mrjvadi/CreatorBot).

| Service | Source |
|---|---|
| Uploader | [products/uploader](products/uploader) |
| VPN | [products/vpn](products/vpn) |
| Guardian | [products/guardian](products/guardian) |
| Member | [products/member](products/member) |
| Promo | [products/promo](products/promo) |
| Media archive | [mediaarchive](mediaarchive) |
| Platform bots | [platformbots](platformbots) |
| Membership checker | [memberbot](memberbot) |
| Channel post | [products/channel-post](products/channel-post) |
| Paid subscription | [products/paid-subscription](products/paid-subscription) |
| Giveaway | [products/giveaway](products/giveaway) |
| Shop support | [products/shop-support](products/shop-support) |
| Anonymous inbox (module only, never sold standalone) | [products/anonymous-chat](products/anonymous-chat) |
| AI credit | [products/ai-credit](products/ai-credit) |
| Digital shop | [products/digital-shop](products/digital-shop) |
| Downloader | [products/downloader](products/downloader) |
| Music bot | [products/music-bot](products/music-bot) |
| PVME | [products/pvme](products/pvme) |
| Shared wiring for the bots above | [products/platformwiring](products/platformwiring) |

The 10 bots above are not sellable yet (Sellable=false, PriceSet=false) until their P0s close and the owner sets prices. Their fake-data demos exist only behind the `demo` build tag with an explicit demo env/flag on loopback.

Shared dependencies live in [platform-contracts](platform-contracts), [platform-sdk-go](platform-sdk-go), [products/kit](products/kit) and [products/webkit](products/webkit). Keep this layout for local Go module replacements and frontend imports.

## Build from source

Use the Go version specified in each module and Node.js 22 for the web projects. In each service with a web directory run `npm ci` and `npm run build` inside that directory before compiling Go. Repeat for `products/vpn/webapp`. Generated assets are embedded at compile time. Run `go build ./cmd/...` from the service directory. For Docker builds use the repository root as the build context.

See each service README for runtime configuration. Supply credentials at deployment time. No production configuration or database snapshots are included.
