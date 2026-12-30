// The only import schemes an app button may use; open.js holds the same list.

const SCHEMES = /^(v2rayng|happ|hiddify|streisand|clash|sub):\/\//

/** The bridge page's address for an app's import link, '' when the link is not one we open. */
export function openPage(origin: string, link: string, name: string, lang: string): string {
  if (!SCHEMES.test(link)) return ''
  return `${origin}/app/open.html#${new URLSearchParams({ to: link, name, lang })}`
}
