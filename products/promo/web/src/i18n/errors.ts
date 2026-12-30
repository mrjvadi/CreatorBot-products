// Persian for what the server refuses with (see CODES in api.ts).
const dict: Record<string, string> = {
  'Not found': 'پیدا نشد',
  'The value is not valid': 'مقدار درست نیست',
  'This ad was just changed by someone else': 'همین الان کس دیگری این تبلیغ را تغییر داد',
  'This ad has ended and cannot be changed': 'این تبلیغ تمام شده و تغییر نمی‌کند',
  'That change does not apply to this ad’s state': 'این تغییر با وضعیت فعلی تبلیغ جور نیست',
  'The end date has already passed': 'تاریخ پایان گذشته است',
  'This person is already an admin': 'این فرد همین حالا ادمین است',
  'Someone changed this at the same time. Reload and try again.': 'هم‌زمان کسی دیگر این را تغییر داد. صفحه را تازه کنید و دوباره امتحان کنید.',
  'You may only give or take what you hold yourself': 'فقط می‌توانید دسترسی‌ای را بدهید یا بگیرید که خودتان دارید',
  'The owner cannot be changed': 'مالک قابل تغییر نیست',
  'You cannot remove yourself': 'نمی‌توانید خودتان را حذف کنید',
  'You do not have permission for this': 'برای این کار اجازه ندارید',
  'Telegram did not answer. Try again in a moment.': 'تلگرام جواب نداد. کمی بعد دوباره امتحان کنید.',
  'The bot can not post and delete in that channel; pick another one': 'ربات در آن کانال نمی‌تواند پیام بفرستد و پاک کند؛ کانال دیگری را انتخاب کنید',
  'This is not available right now': 'این بخش الان در دسترس نیست',
  'Something went wrong': 'مشکلی پیش آمد',
  'Could not reach the server': 'ارتباط با سرور برقرار نشد',
  'Your login has expired; reload the page to sign in again.': 'اعتبار ورود شما تمام شده؛ صفحه را تازه کنید تا دوباره وارد شوید.',
  'The bot is not reachable': 'به ربات دسترسی نیست',
}
export default dict
