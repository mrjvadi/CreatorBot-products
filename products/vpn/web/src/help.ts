// Every help text, once: the help page lists and searches them, and the «?»
// next to a field shows one. Keys are dictionary keys (Persian in i18n/ops.ts).
export const HELP = {
  panelAddress: { title: 'Panel address', text: 'The address you open the panel with, starting with http:// or https://. For 3x-ui put the secret path in «Web base path», not here.' },
  configs: { title: 'Configs and hosts', text: 'Every inbound, group or service of your panels is listed on the Configs page. Put each one in locations and categories and turn it on. A host adds your own address to the line customers get; it is kept here and the panel is not changed.' },
  linkHost: { title: 'Replacement address', text: 'A CDN or clean domain customers see instead of the panel address, in the bot, the web and the subscription link. Only addresses equal to the panel address (or to the one you name) are changed; the TLS name stays the same. The new domain must already reach the server.' },
  shareLimit: { title: 'Link sharing alert', text: 'You get a message when one service is seen from more addresses than this, at most once a day for each service. Only 3x-ui panels report addresses, and the panel keeps them until cleared. Nothing is switched off.' },
  usernamePattern: { title: 'Username pattern', text: 'How accounts are named on the panel. {rand} is required; {tg} is the Telegram number of the customer.' },
  passphrase: { title: 'Backup passphrase', text: 'The backup file is encrypted with it and cannot be opened without it. We cannot recover it. Open a file with the free age tool: age -d -o backup.json.gz backup.json.gz.age' },
  tokenScope: { title: 'Token access', text: 'A token does only what you tick here, and never more than the person who made it. If that person loses access, the token does too.' },
  readOnly: { title: 'View only', text: 'This person sees the pages they have access to but cannot change anything, including receipts in the bot.' },
  restore: { title: 'Restoring a backup', text: 'There is no automatic restore. The file is for your records and for support.' },
  customers: { title: 'Customers and services', text: 'Open a customer to see their wallet and services; open a service to add volume or days, switch it off or make a new link.' },
  payments: { title: 'Receipts', text: 'A card-to-card receipt waits in Payments until an admin with payment access approves it, in the bot or here.' },
} as const
export type HelpId = keyof typeof HELP
