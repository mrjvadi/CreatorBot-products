# Selling ads in the promo bot

Owner, 2026-12-27: «ربات تبلیغات میتونه تبلیغات بخرن»: people who open the customer's promo bot can buy an ad in it.
Today the bot answers only its admins. Payments are kit's (`products/kit/SPEC-PAYMENTS.md`, phase P5); this is what is sold.

## The owner sets
- Switch «فروش تبلیغ» (off until turned on). Off = the bot answers as today.
- Ad packages: title, description, price, on/off, order, and one of the two things the bot already does:
  1. join button: shown in the connected bots for N days and/or until N joins;
  2. banner: N posts and/or N days in the owner's channels the package names, in the owner's hours.
- How many bought ads may run at once (the rest wait in a queue, and the buyer is told the expected start).

## The buyer
/start → packages → one package → gives the channel (join button) or the banner (kit's existing banner checks) → summary
with a preview → sent to the owner. «تبلیغ‌های من»: state, report (seen, joined, left, remaining, posts made), pay, cancel.

## Order of steps: approval first, then payment
1. waiting for the owner → approve / refuse with a reason. 2. approved: the buyer pays within 24 h (any method the owner
turned on). 3. paid → an ordinary ad or campaign is made by the existing code, marked with its order, once only.
4. ended → final report to the buyer. Changing the content after approval needs a new approval.
A running bought ad stopped by the owner: the unused share goes to the buyer's wallet in this bot (the panel shows the sum first).
Join button: the buyer never gives an invite link; the owner's paired ممبر must be admin of the channel and makes the link.
Payment is not offered before that is true, and an ad whose channel lost the ممبر pauses, with the time not counted.

## Rules
Reuses banner/ads validation, attribution, reports and forced RLS; int64; expand-only migration. Buyers see only their own
orders; an old button of another's order is refused. Blocking a user, /start and texts/buttons go through kit as in other
bots; every new screen is in the button editor. Admins with the new permission «سفارش‌ها» decide; two admins at once decide once.
Panel: «بسته‌های تبلیغ», «سفارش‌ها» (tabs, preview, approve, refuse, stop with refund), plus kit's payment pages.
