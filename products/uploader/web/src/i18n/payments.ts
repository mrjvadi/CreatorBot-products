// Persian for payments and subscriptions (Lane P): the page, its dialogs, the
// paywall card on a code, and the sentences the API answers with.
const fa: Record<string, string> = {
  // navigation and page
  Payments: 'پرداخت‌ها',
  'Plans, payments and subscribers': 'پلن‌ها، پرداخت‌ها و مشترک‌ها',
  'Sell paid access to your own users with your own gateways. The money goes to you; the platform never touches it.':
    'با درگاه‌های خودتان به کاربرانتان دسترسی پولی بفروشید. پول مستقیم به شما می‌رسد و پلتفرم به آن دست نمی‌زند.',
  Plans: 'پلن‌ها',
  Subscribers: 'مشترک‌ها',
  Plan: 'پلن',
  'Switch on': 'روشن کردن',
  'Switch off': 'خاموش کردن',

  // plans
  'What your users can buy. One currency per plan.': 'چیزهایی که کاربرانتان می‌توانند بخرند. هر پلن یک واحد پول دارد.',
  'New plan': 'پلن جدید',
  'Edit plan': 'ویرایش پلن',
  'No plans yet': 'هنوز پلنی نیست',
  'Create a plan, then switch on a payment method in Settings.': 'یک پلن بسازید، بعد در تنظیمات یک روش پرداخت را روشن کنید.',
  'On sale': 'در حال فروش',
  Price: 'قیمت',
  'Decimals allowed': 'اعشار مجاز است',
  'Whole number': 'عدد صحیح',
  'Duration in days': 'مدت (روز)',
  'Delete this plan?': 'این پلن حذف شود؟',
  'A plan with payments, subscribers or a code that needs it cannot be deleted; switch it off instead.':
    'پلنی که پرداخت، مشترک یا کدِ وابسته دارد حذف نمی‌شود؛ به‌جایش خاموشش کنید.',
  Stars: 'ستاره',

  'Paid access for all codes': 'دسترسی پولی برای همه‌ی کدها',
  'Set who can open every code at once. You can still change a single code on its own page. Codes you create later stay free.':
    'یک‌جا مشخص کنید چه کسی می‌تواند همه‌ی کدها را باز کند. هر کد را جداگانه هم می‌توانید در صفحه‌ی خودش عوض کنید. کدهای بعدی رایگان می‌مانند.',
  'Apply to all codes': 'اعمال روی همه‌ی کدها',
  'Apply to all codes?': 'روی همه‌ی کدها اعمال شود؟',
  'This replaces the access setting of every code.': 'تنظیم دسترسی همه‌ی کدها جایگزین می‌شود.',
  'Applied to {n} codes': 'روی {n} کد اعمال شد',

  // the two ways of giving money back, on an opened payment
  'Given by hand': 'تخصیص دستی',
  'Refund stars': 'بازگرداندن ستاره‌ها',
  'Refund this payment?': 'این پرداخت بازگردانده شود؟',
  'The stars go back to the user and their access ends.': 'ستاره‌ها به کاربر برمی‌گردد و دسترسی او تمام می‌شود.',
  'Already decided': 'قبلاً تعیین تکلیف شده بود',
  Lifetime: 'نامحدود / همیشگی',
  'Never expires; the buyer keeps it and only pays once.': 'تمام نمی‌شود؛ خریدار یک بار پرداخت می‌کند.',

  // subscribers
  'Only active': 'فقط فعال‌ها',
  'Give a plan': 'دادن پلن',
  Give: 'بدهید',
  'Plan given': 'پلن داده شد',
  'Telegram user id': 'آیدی عددی کاربر',
  'No subscribers yet': 'هنوز مشترکی نیست',
  'People appear here after a confirmed payment or when you give them a plan.': 'بعد از پرداخت تأییدشده یا وقتی پلنی به کسی بدهید، او اینجا دیده می‌شود.',
  Until: 'تا',
  'End subscription': 'پایان اشتراک',
  'End this subscription?': 'این اشتراک پایان یابد؟',
  'The user loses access to paid codes right away.': 'کاربر همان لحظه به کدهای پولی دسترسی ندارد.',
  'Subscription ended': 'اشتراک پایان یافت',

  // settings
  'Cards, gateways and the other ways your users pay are set up on their own page.': 'کارت، درگاه و روش‌های دیگر پرداخت کاربران در صفحهٔ خودشان تنظیم می‌شود.',
  'Free deliveries before the paywall': 'دریافت رایگان قبل از پرداخت',
  '0 means none. Counts every file a user received.': '۰ یعنی هیچ. همه‌ی فایل‌هایی که کاربر گرفته شمرده می‌شود.',
  'What customers can pay with': 'آنچه مشتری می‌تواند با آن بپردازد',
  'Deposits your phone reported': 'واریزهایی که گوشی شما خبر داده',

  // paywall card on a code
  'Paid access': 'دسترسی پولی',
  'Who can open this code.': 'چه کسی می‌تواند این کد را باز کند.',
  Access: 'دسترسی',
  'Free for everyone': 'رایگان برای همه',
  'Any active subscription': 'هر اشتراک فعال',
  'Only plan': 'فقط پلن',
  'No plan is on sale, so nobody can buy access.': 'هیچ پلنی در حال فروش نیست، پس کسی نمی‌تواند دسترسی بخرد.',
  'Open payments': 'باز کردن پرداخت‌ها',
  'Create plans and switch on a payment method first.': 'اول پلن بسازید و یک روش پرداخت را روشن کنید.',

  // API answers
  'The plan is in use; switch it off instead': 'این پلن استفاده شده؛ به‌جای حذف خاموشش کنید',
  'The payment was already decided': 'این پرداخت قبلاً تعیین تکلیف شده',
  'Something went wrong': 'مشکلی پیش آمد',
  'not found': 'پیدا نشد',
}

export default fa
