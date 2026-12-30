// «Use this template» on the templates page opens a new campaign with it
// already applied: the id waits here for the editor to take it. Once only.
const KEY = 'promo.template'

export const setPendingTemplate = (id: number): void => {
  try { sessionStorage.setItem(KEY, String(id)) } catch { /* private mode: the editor's own picker still works */ }
}

export function takePendingTemplate(): number {
  try {
    const id = Number(sessionStorage.getItem(KEY))
    sessionStorage.removeItem(KEY)
    return Number.isInteger(id) && id > 0 ? id : 0
  } catch {
    return 0
  }
}
