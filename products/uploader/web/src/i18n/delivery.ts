// Persian for the delivery card (codes page) and the Delivery settings page.
// Lane B. Bot-side texts are in internal/bot; these are the panel's.

const fa: Record<string, string> = {
  // nav and shared
  Delivery: 'ارسال فایل',
  'Signature, defaults, notices, previews': 'امضا، پیش‌فرض‌ها، هشدار، پیش‌نمایش',
  'Delivery settings': 'تنظیمات ارسال فایل',
  'Open page': 'باز کن',
  'Finish adding': 'تمام شد',
  sticker: 'استیکر',
  video_note: 'ویدیو نوت',

  // code card
  'How the files reach the user: albums, forward lock, a cap on total deliveries, cover and caption position.':
    'فایل‌ها چطور به دست کاربر می‌رسند: آلبوم، قفل فوروارد، سقف کل دریافت‌ها، کاور و جای کپشن.',
  'How it will be sent': 'نحوهٔ ارسال',
  'Album of {n}': 'آلبوم {n} تایی',
  'Forward lock': 'قفل فوروارد',
  'Users cannot forward or save the files (Telegram protect_content).': 'کاربر نمی‌تواند فایل‌ها را فوروارد یا ذخیره کند.',
  'Total delivery cap': 'سقف کل دریافت',
  '0 means no cap. After this many deliveries in total the code stops, for everyone.': '۰ یعنی بدون سقف. بعد از این تعداد دریافتِ کل، کد برای همه بسته می‌شود.',
  '{a} of {b} delivered': '{a} از {b} دریافت شده',
  '{n} delivered so far': '{n} دریافت تا امروز',
  Full: 'پر شد',
  'Per file': 'تنظیم هر فایل',
  'formatted caption': 'کپشن قالب‌بندی‌شده',
  'Caption above the media': 'کپشن بالای رسانه',
  'Cover set': 'کاور دارد',
  'No cover': 'بدون کاور',
  'Set cover': 'تنظیم کاور',
  'Change cover': 'تغییر کاور',
  'Remove cover': 'حذف کاور',
  'Cover removed': 'کاور حذف شد',
  'One cover for every video': 'یک کاور برای همهٔ ویدیوها',
  'Waiting for the photo in the bot': 'منتظر عکس در ربات',
  'Now send the cover photo to the bot. It is applied when the bot receives it; send {cmd} to cancel.':
    'حالا عکس کاور را برای ربات بفرستید. به‌محض دریافت اعمال می‌شود؛ برای انصراف {cmd} بفرستید.',
  'Save delivery options': 'ذخیرهٔ تنظیمات ارسال',
  'Send a preview': 'ارسال پیش‌نمایش',
  'Send a preview of {slug}': 'ارسال پیش‌نمایش {slug}',
  'The files are sent to {n} preview chat(s) now, without the signature.': 'فایل‌ها همین الان بدون امضا به {n} چت پیش‌نمایش فرستاده می‌شوند.',
  'No preview chat yet. Add one in {link}.': 'هنوز چت پیش‌نمایشی نیست. در {link} اضافه کنید.',
  'This code has no files yet, so there is nothing to deliver.': 'این کد هنوز فایلی ندارد، پس چیزی برای ارسال نیست.',

  // settings page
  'How files look when they reach users, and what new codes start with.': 'فایل‌ها چطور به کاربر می‌رسند و کدهای تازه با چه تنظیماتی شروع می‌شوند.',
  Signature: 'امضا',
  'A line added under the last file of every delivery, such as your channel name.': 'متنی که زیر آخرین فایلِ هر دریافت اضافه می‌شود، مثلاً نام کانال شما.',
  'Add the signature': 'امضا اضافه شود',
  Placeholders: 'جاگذاری‌ها',
  'Signature text': 'متن امضا',
  '{code} is the code, {count} the number of files, {downloads} how many times it was delivered.': '{code} خودِ کد، {count} تعداد فایل‌ها و {downloads} تعداد دفعاتی است که تحویل شده.',
  Example: 'نمونه',
  'Strip links from captions': 'حذف لینک از کپشن',
  'Applies to files uploaded from now on: web addresses, t.me links and @mentions are removed.': 'برای فایل‌هایی که از این به بعد آپلود می‌شوند: آدرس وب، لینک t.me و @نام حذف می‌شود.',
  'New codes start with': 'کدهای تازه با این تنظیمات شروع می‌شوند',
  'Only codes created from now on. Codes that already exist keep their own settings.': 'فقط کدهایی که از این به بعد ساخته می‌شوند. کدهای موجود تنظیمات خودشان را نگه می‌دارند.',
  'Users cannot forward or save the files.': 'کاربر نمی‌تواند فایل‌ها را فوروارد یا ذخیره کند.',
  '0 keeps the files; at most 172800 (48 hours).': '۰ یعنی پاک نشود؛ حداکثر ۱۷۲۸۰۰ (۴۸ ساعت).',
  'Auto-delete notice': 'پیام هشدار حذف خودکار',
  'When a code deletes its files automatically, the bot first tells the user. Choose what it says.': 'وقتی کدی فایل‌ها را خودکار پاک می‌کند، ربات اول به کاربر خبر می‌دهد. متنش را تعیین کنید.',
  'Send the notice': 'پیام هشدار فرستاده شود',
  'Off: files simply disappear with no warning.': 'خاموش: فایل‌ها بی‌خبر پاک می‌شوند.',
  'Keep the notice': 'پیام هشدار پاک نشود',
  'The notice stays in the chat after the files are deleted.': 'بعد از پاک‌شدن فایل‌ها، پیام هشدار در چت می‌ماند.',
  'Notice text': 'متن هشدار',
  'Empty uses the default text. Placeholders: {time}, {sec}, {min}. Sent as plain text.': 'خالی یعنی متن پیش‌فرض. جاگذاری‌ها: {time}، {sec}، {min}. به‌صورت متن ساده فرستاده می‌شود.',
  'Use the default text': 'برگرد به متن پیش‌فرض',
  '30 seconds': '۳۰ ثانیه',

  // preview chats
  'Preview chats': 'چت‌های پیش‌نمایش',
  'Channels where you can show a code before selling it. The bot must be an admin there with permission to post. Send a preview from a code’s page, or with {cmd}.':
    'کانال‌هایی که می‌توانید کد را پیش از فروش در آن‌ها نشان دهید. ربات باید آن‌جا ادمین و دارای اجازهٔ ارسال باشد. پیش‌نمایش را از صفحهٔ کد یا با {cmd} بفرستید.',
  'No preview chat yet.': 'هنوز چت پیش‌نمایشی ثبت نشده.',
  'Chat id': 'شناسهٔ چت',
  'Title (optional)': 'عنوان (اختیاری)',
  'Preview chat added': 'چت پیش‌نمایش اضافه شد',
  'Remove this preview chat?': 'این چت پیش‌نمایش حذف شود؟',

  // server messages (the API answers in English)
  'the cap cannot be negative (0 means no cap)': 'سقف نمی‌تواند منفی باشد (۰ یعنی بدون سقف)',
  'Telegram shows the caption above the media only for photos, videos and animations': 'تلگرام کپشن بالا را فقط برای عکس، ویدیو و گیف می‌پذیرد',
  'that item is not a video': 'این فایل ویدیو نیست',
  'this code has no video': 'این کد ویدیویی ندارد',
  'this code has no files': 'این کد فایلی ندارد',
  'no preview chat is set up': 'چت پیش‌نمایشی ثبت نشده',
  'setting a cover from the panel is not available here': 'تنظیم کاور از پنل در این‌جا فعال نیست',
  'previews are not available here': 'پیش‌نمایش در این‌جا فعال نیست',
  'could not message you in the bot; open the bot and press Start first': 'نتوانستم در ربات به شما پیام بدهم؛ ربات را باز کنید و Start بزنید',
  'no such preview chat': 'چنین چت پیش‌نمایشی نیست',
}

export default fa
