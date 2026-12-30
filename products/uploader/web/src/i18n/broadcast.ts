// Broadcast v2 (Lane E). The key is the English sentence; keys that exist in
// fa.ts (Text, Queued, Sending, Done, Stopped, Stop, Send, ...) are not repeated.

const fa: Record<string, string> = {
  // composer
  'Options': 'گزینه‌ها',
  'Start': 'شروع',
  // code picker
  'Search a code by name or title': 'جست‌وجوی کد با نام یا عنوان',
  'Pick a code': 'یک کد انتخاب کنید',
  'No code matches': 'کدی پیدا نشد',
  'Codes with a password, join lock or subscription cannot be broadcast: that would hand their files to people who did not pass the gate.': 'کدهای دارای رمز، قفل عضویت یا اشتراک را نمی‌شود همگانی فرستاد؛ چون فایل‌هایشان به کسانی می‌رسد که از قفل رد نشده‌اند.',
  'has a password': 'رمز دارد',
  'has join locks': 'قفل عضویت دارد',
  'needs a subscription': 'اشتراک می‌خواهد',
  disabled: 'غیرفعال است',
  expired: 'منقضی شده',
  'has no files': 'فایلی ندارد',
  'uploaded under another bot token': 'با توکن دیگری آپلود شده',
  // draft (send-the-message-to-the-bot flow)
  'This message is not ready to send': 'این پیام آماده ارسال نیست',
  // list
  'this Telegram client cannot copy or forward messages': 'این اتصال تلگرام کپی/فوروارد را پشتیبانی نمی‌کند',
  // delete
  // server messages
  'this code is disabled': 'این کد غیرفعال است',
  'this code has expired': 'این کد منقضی شده است',
  'this code has no files yet': 'این کد هنوز فایلی ندارد',
  'this code has a password; broadcasting it would bypass the password': 'این کد رمز دارد؛ پخش همگانی آن رمز را دور می‌زند',
  'this code has join locks; broadcasting it would bypass them': 'این کد قفل عضویت دارد؛ پخش همگانی آن قفل را دور می‌زند',
  'this code needs a subscription; broadcasting it would bypass that': 'این کد اشتراکی است؛ پخش همگانی آن مجاز نیست',
  "this code's files were uploaded under another bot token and cannot be sent": 'فایل‌های این کد با توکن دیگری آپلود شده‌اند و ارسال نمی‌شوند',
  'pick a code to broadcast': 'یک کد انتخاب کنید',
  'no such code': 'چنین کدی نیست',
}

export default fa
