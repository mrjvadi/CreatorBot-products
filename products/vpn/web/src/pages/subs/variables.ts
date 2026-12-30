// What a display line can say (hostline.InfoVariables), each by its meaning,
// and ready texts. The texts are keys of the dictionary.
export const VARIABLES: [string, string][] = [
  ['USERNAME', 'Customer name'],
  ['DATA_USAGE', 'Used'],
  ['DATA_LIMIT', 'Total volume'],
  ['DAYS_LEFT', 'Days left'],
  ['JALALI_EXPIRE_DATE', 'End date (Jalali)'],
  ['DATA_LEFT', 'Volume left'],
  ['USAGE_PERCENTAGE', 'Percent used'],
  ['TIME_LEFT', 'Time left'],
  ['EXPIRE_DATE', 'End date (Gregorian)'],
  ['STATUS_EMOJI', 'State sign'],
]
// how many are offered before "more"
export const FIRST_VARIABLES = 5

export const TEMPLATES = [
  '👤 {USERNAME}',
  '📊 Used: {DATA_USAGE} of {DATA_LIMIT}',
  '⏳ Left: {DAYS_LEFT} days',
  '📅 Ends: {JALALI_EXPIRE_DATE}',
]

// A text with each value named by its meaning, for while the sample is not
// drawn: codes are shown in the text field only.
export const byMeaning = (text: string, t: (key: string) => string) =>
  text.replace(/\{(\w+)\}/g, (all, name) => {
    const found = VARIABLES.find(([v]) => v === name)
    return found ? `«${t(found[1])}»` : all
  })
