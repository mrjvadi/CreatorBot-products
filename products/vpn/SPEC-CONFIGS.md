# Configs and hosts page (owner's request, 2026-12-22) — for 0.3.0

## What the owner asked
1. The panel form no longer asks for an inbound. A panel is only: name, software, address, credentials, test.
2. One page, «کانفیگ‌ها», lists every inbound of every panel. There the owner puts each one into locations
   and categories, and changes that easily.
3. Under an inbound: **hosts**, made the way PasarGuard makes them. Only that part of PasarGuard is wanted.

## Configs
`configs` (panel, `remote_ref`, title, protocol, network, security, port, enabled, seen_at, missing_since),
`config_locations`, `config_categories` (none = every category). What a config is, per software:
3x-ui inbound id · PasarGuard group id · Marzneshin service id · Marzban protocol/inbound tag ·
Hiddify and manual: one implicit config for the panel.
- Read from the panel after adding it, by «به‌روزرسانی», and with the health check. A new inbound arrives
  switched off for sale. One that vanished is marked, not deleted.
- Sale: product + location → panels that have at least one enabled config in that location and the product's
  category → healthy panel with room, as now → the account joins **all** matching configs of that panel.
  A service stays on one panel. Location/category with no config is not offered, with the reason in the admin.
- 3x-ui: one account in several inbounds. Current versions take `inboundIds`; on older ones one client per
  inbound needs distinct emails, so there only one config per sale is allowed and the page says so.
- A service remembers its configs (`service_configs`). Changing assignments affects new sales; a separate,
  confirmed action may apply it to existing accounts later (not in this step).
- Upgrade: expand-only. Existing `panels.inbounds` + `location_panels` become configs, enabled, in the same
  locations, so nothing changes for a running shop. Bots still on an older version read the old columns
  from the same database: keep them written so both versions sell correctly.

## Hosts
A host makes one more line in the customer's app for an inbound. An empty field keeps the inbound's value.
- Main fields: remark, address (one or more), port, SNI (one or more), host header, path, security
  (as inbound / none / tls / reality), ALPN, fingerprint, allow insecure, use SNI as host, order, on/off,
  account status filter. Several values: one is picked per request. `*` becomes a random label.
- «پیشرفته», folded: the less used fields. No field that a share link cannot carry (mux, fragment, noise).
- Easy first: a name and an address are enough; other fields show the inbound's value as placeholder; a host
  can be copied to other inbounds.
- Variables in remark and address, with buttons and a live preview on a sample account: USERNAME, SERVER_IP,
  SERVER_IPV6, PROTOCOL, TRANSPORT, DATA_USAGE, DATA_LIMIT, DATA_LEFT, DAYS_LEFT, EXPIRE_DATE,
  JALALI_EXPIRE_DATE, TIME_LEFT, STATUS_EMOJI, USAGE_PERCENTAGE. Single pass, allow-list, never re-expanded.
- Add, duplicate, reorder, switch off, delete. Per inbound, with the resulting link shown.

Where they are kept (owner's correction, 2026-12-22): **only in our own panel**, table `config_hosts`, the same
for every panel software. The bot never reads or writes the hosts of PasarGuard or any other panel; from a
panel it only reads inbounds and an account's links.
- Applied when configs or our feed are made: the panel's line of that inbound is the base, one line per enabled
  host. No enabled host = the panel's line as it is. Several panel lines of one inbound give one base, so
  hosts do not multiply; a line that cannot be tied to an inbound stays as it is.
- A panel's own subscription link cannot carry our hosts, so a service with enabled hosts gets our page link
  (own domain) or the configs, not the panel's link.
- «آدرس جایگزین» of a panel stays for lines without a host; a host's address wins.
Safety: addresses and SNI are host names or IPs, ports 1–65535, no control characters, sizes as documented,
link built by a proper encoder. Permission `panels`, audit log, never a credential in a reply.

## Sources (documentation only; PasarGuard's code is AGPL-3.0 and is not copied)
https://docs.pasarguard.org/en/panel/host · https://docs.pasarguard.org/en/panel/groups
