const TYPES = ['image/jpeg', 'image/png', 'image/webp']
const MAX = 5 * 1024 * 1024

/** What is wrong with a picked receipt, as the server would refuse it. */
export function checkReceipt(f: { type: string; size: number }): 'bad_type' | 'too_large' | null {
  if (!TYPES.includes(f.type)) return 'bad_type'
  return f.size > MAX ? 'too_large' : null
}

/** A card number in fours. */
export const groupCard = (n: string): string => n.replace(/\D/g, '').replace(/(.{4})(?=.)/g, '$1 ')
