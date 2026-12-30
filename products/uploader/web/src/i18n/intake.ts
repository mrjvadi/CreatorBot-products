// Persian for the "Bring in files" page. Bot-side texts are in internal/bot.

const fa: Record<string, string> = {
  'Bring in files': 'ورود فایل',
  'Import from a channel, group arriving files': 'وارد کردن از کانال و گروه‌بندی فایل‌ها',
  'Turn channel posts into codes, and group files that arrive together.': 'پست‌های کانال را به کد تبدیل کنید و فایل‌هایی را که با هم می‌رسند گروه‌بندی کنید.',

  'Import from a channel': 'وارد کردن از کانال',
  'Paste the links of the first and the last post. The bot and you must both be admins of that channel. At most 200 messages at a time.':
    'پیوند اولین و آخرین پست را بگذارید. ربات و شما هر دو باید ادمین آن کانال باشید. هر بار حداکثر ۲۰۰ پیام.',
  'First post link': 'پیوند اولین پست',
  'Last post link': 'پیوند آخرین پست',
  'How to make the codes': 'کدها چطور ساخته شوند',
  'One code per post': 'هر پست یک کد',
  'All in one code': 'همه در یک کد',
  'An album is one post and stays together.': 'آلبوم یک پست حساب می‌شود و از هم جدا نمی‌شود.',
  'Start import': 'شروع وارد کردن',
  'Starting…': 'در حال شروع…',

  'Current import': 'وارد کردنِ در حال انجام',
  'Last import': 'آخرین وارد کردن',
  'posts {a} to {b}': 'پست {a} تا {b}',
  Importing: 'در حال انجام',
  Finished: 'تمام شد',
  Cancelled: 'لغو شد',
  'Messages read': 'پیام‌های خوانده‌شده',
  '{a} of {b} messages read': '{a} از {b} پیام خوانده شد',
  'Imported posts': 'پست‌های واردشده',
  'Files found': 'فایل پیدا شده',
  'Skipped posts': 'رد شده',
  'Not read': 'خوانده نشد',
  'Codes made': 'کد ساخته‌شده',
  'No code was made from a cancelled import.': 'از وارد کردنِ لغوشده کدی ساخته نشد.',
  'Cancel import': 'لغو وارد کردن',
  'Cancel this import?': 'این وارد کردن لغو شود؟',
  'No code is made from the posts read so far.': 'از پست‌هایی که تا اینجا خوانده شده کدی ساخته نمی‌شود.',
  'See the codes': 'دیدن کدها',

  'This chat is not a channel; only channels can be imported.': 'این چت کانال نیست؛ فقط از کانال می‌شود وارد کرد.',
  'The bot is not an admin of this channel.': 'ربات ادمین این کانال نیست.',
  'You are not an admin of this channel. Only its own admins can import its files.': 'شما ادمین این کانال نیستید؛ فقط ادمین خود کانال می‌تواند فایل‌هایش را وارد کند.',
  'This channel protects its content, so posts cannot be forwarded.': 'محتوای این کانال محافظت‌شده است و پست‌ها فوروارد نمی‌شوند.',
  'The bot lost access while importing. Check that it is still an admin of the channel and the storage channel.':
    'وسط کار دسترسی ربات قطع شد. ادمین بودن ربات در کانال و کانال ذخیره را بررسی کنید.',
  'Telegram did not answer. Try again in a little while.': 'تلگرام جواب نداد. کمی بعد دوباره امتحان کنید.',
  'Your permission to manage codes was removed.': 'دسترسی شما برای مدیریت کدها برداشته شده است.',

  'Group files that arrive together': 'گروه‌بندی فایل‌هایی که با هم می‌رسند',
  'When you send several files to the bot, it waits for the last one and proposes codes by title, episode and quality. Nothing is made until you tap a choice.':
    'وقتی چند فایل برای ربات می‌فرستید، تا رسیدن آخرین فایل صبر می‌کند و بر اساس عنوان، قسمت و کیفیت پیشنهاد کد می‌دهد. تا گزینه‌ای را نزنید چیزی ساخته نمی‌شود.',
  'Group arriving files': 'گروه‌بندی روشن باشد',
  'Wait after the last file (seconds)': 'انتظار بعد از آخرین فایل (ثانیه)',
  '{a} to {b} seconds': '{a} تا {b} ثانیه',

  // server messages (the API answers in English)
  'a post link looks like https://t.me/channel/12': 'پیوند پست این شکلی است: https://t.me/channel/12',
  'both links must be of the same channel': 'هر دو پیوند باید از یک کانال باشند',
  'the first post comes before the last, at most 200 messages': 'پست اول باید قبل از آخری باشد و فاصله حداکثر ۲۰۰ پیام',
  'choose how to make the codes': 'نحوهٔ ساخت کدها را انتخاب کنید',
  'an import is already running': 'یک وارد کردن در حال انجام است',
  'this import has already ended': 'این وارد کردن قبلاً تمام شده است',
  'the wait is 5 to 60 seconds': 'انتظار باید بین ۵ تا ۶۰ ثانیه باشد',
  'could not load': 'بارگیری نشد',
  'could not save': 'ذخیره نشد',
}

export default fa
