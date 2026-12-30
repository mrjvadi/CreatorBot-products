# internal/bot/ui — the UI kit (frozen, UX redesign step 0)

Read `docs/bot-ux-spec.md` and `rules/22-bot-ux.md` first. This package builds text and keyboards only; the bot-side
pieces (render, typed input, stale answer) are in package `bot` (`ui_render.go`, `ui_input.go`, `ui_stale.go`).
The three work packages (A shell/settings/admins, B codes/upload/folders/locks, C user side/texts/broadcast/sales) build
on it. **Do not change these signatures**; add a new helper in your own file if you need one.

## Screen

```go
type Btn struct{ Text, Data, URL, Copy, Style string }   // one of Data/URL/Copy
type Screen struct{ Text string; Rows [][]Btn }
(*Screen).Add(row ...Btn) *Screen        // empty rows ignored
(*Screen).AddRows(rows ...[]Btn) *Screen
Screen.Markup() *tg.InlineKeyboardMarkup // via botkit (styles, CopyBtn)
Screen.WithNote(html string) Screen      // «⚠️ …» line under the title (wrong typed input)

Cb(text,data) Primary(..) Success(..) Danger(..) Link(text,url) CopyBtn(text,value)   Btn.Styled(style)
StylePrimary/StyleSuccess/StyleDanger
```

## Text

```go
p := ui.NewPage("🗂", "کدها")          // <b>🗂 کدها</b>
p.Line(html) p.Text(plain) p.Blank() p.Field(label, valueHTML) p.FieldText(label, plain) p.Hint(plain)
p.String()                             // finished HTML; Latin digits -> Persian (except <code>, tags, links, @names)
p.Screen(rows ...[]Btn) Screen
Esc(s) Code(s) Bold(s) Italic(s) Warn(html)    // "⚠️ " + html
```

Titles are `<b>icon title</b>`: put a slug in a `Field("کد", ui.Code(slug))` line, not in the title (Latin outside
`<code>` fails the shape test).

## Format (Persian, via `platform-sdk-go/botkit/fa`)

`FaDigits(s)` `Int(n)` `Money(minor, decimals, asset)` `Jalali(t)` `JalaliTime(t)` `Relative(t, now)`
`Minutes(m)` (0 = «خاموش», 90 = «۹۰ دقیقه», 1440 = «۱ روز») `Hours(h)` (0 = «بدون انقضا») `PageOf(cur,total)`
`Pages(n, perPage)` `Clamp(page,total)` `Status(dot,label)` and `DotActive/DotPending/DotGrace/DotStopped/DotCancelled`.

## Keyboards

```go
Nav(back string) []Btn                  // «↩️ بازگشت» (data=back) + «🏠 منوی اصلی» (a:h); back=="" -> home only
Toggle(icon, label string, on bool, data string) Btn   // «🛡 محافظت: روشن»
Value(icon, label, value, data string) Btn             // «🔢 سقف: ۵۰ دریافت»
Chip(text string, selected bool, data string) Btn      // adds « ✓»; no icon; rows of 3 allowed
ChipRows(perRow int, chips ...Btn) [][]Btn             // perRow clamped to 1..3
NumberChips(n int, data func(i int) string) [][]Btn    // ۱ ۲ ۳ under a numbered list, 3 per row
Pager(cur, total int, prefix string) []Btn             // «◀ قبلی | بعدی ▶», data = prefix+page (0-based); nil if 1 page
Confirm(ConfirmOpts{Icon,Title,BodyHTML,Hint,Yes,NoData}) Screen   // [yes | «انصراف»]
ConfirmDanger(icon,title,bodyHTML,hint,yesText,yesData,noData) Screen
ConfirmSuccess(...same...) Screen
Prompt(title, line, example, cancelData string) Screen        // ✏️ + «مثال: <code>…</code>» + «↩️ لغو»
PromptIcon(icon, title, line, example, cancelData) Screen
const InputCancel = "in:c"; CancelledText; StaleToast; ExpiredText; HomeData = "a:h"; TextBack/TextHome/TextCancel/TextNo
```

## Callback data (64 bytes)

```go
Data(domain, verb string, args ...string) (string, error)   // <domain>:<verb>[:<arg>...]
D(domain, verb string, args ...string) string               // panics on error: a screen bug the harness catches
Parse(data) (Parsed{Domain,Verb,Args}, bool); Parsed.Arg(i)
ValidArg(s) bool; MaxData = 64; MaxArg = 32
```

Arguments are `[A-Za-z0-9_.~-]{1,32}`. **A code is addressed by `code.ID`, never the slug.** `code.ID` is `"c"` + 16 hex
(older rows `"c"` + 17 digits; dev seed `c_dev_NN`), at most 18 characters; the restore path replaces any id from a
backup file that is not 1..32 of `[A-Za-z0-9_-]`. So `c:s:<id>:ad:1440` is about 33 bytes. Use `-` for an empty
middle argument.

## Render, typed input, stale answer (package `bot`)

```go
b.Render(ctx, chat, editMsg int64, s ui.Screen) int64   // edit-then-send; returns the message id now showing s (0 = nothing sent)
b.Reply(ctx, chat, editMsg, text, kb)                   // makes *Bot a ui.Replier; ui.Render(ctx, b, chat, editMsg, s)

var inTitle = bot.RegisterInput("code_title", bot.InputSpec{   // init-time; reuses RegisterPending ("in.<name>")
    Perm:   admin.ManageCodes,                                  // re-checked when the answer arrives
    Prompt: func(data map[string]string) ui.Screen {...},
    Handle: func(ctx, b *Bot, in bot.InputCtx) bot.InputResult {...},
})
b.AskInput(ctx, inTitle, chat, user, editMsg, back /* callback data of the origin screen */, data)
// InputCtx{Msg,Chat,User,Text,Data,MenuMsg,Admin}
// InputResult{Err}        keep waiting: prompt shown again with «⚠️ Err» (HTML)
// InputResult{Done:&s}    clear pending, delete the user's answer, edit the prompt message into s
// InputResult{Handled}    Handle took over (asked the next wizard step); nothing cleared
// InputResult{KeepReply}  do not delete the user's answer
```

`ui.InputCancel` (`in:c`) is a registered callback: it clears the pending input and replays `back` (the origin screen's
callback data), or shows «✅ انصراف داده شد؛ چیزی تغییر نکرد.» with home. `/cancel` clears it too. The user-facing
`pendingState` is untouched: inputs are ordinary registered pending kinds, keys starting with `_` in the data are reserved.

Stale buttons: `b.answerStale(ctx, q)` (alert toast `ui.StaleToast`; an admin also gets a new home message built by the
function package A passes to `bot.RegisterStaleHome`; a user gets a silent answer). Step 0 does **not** call it from
`handleCallback`'s default branch (that changes behaviour); package A wires it.

## Harness (`internal/bot/screens_harness_test.go`, helpers in `ui/uitest`)

Register flows from your own `_test.go`; nobody edits `docs/bot-screens.md` (generated by `TestWriteScreensDoc`).

```go
func init() {
    RegisterFlow(Flow{Section: "B کدها", Name: "صفحهٔ کد", Opts: uitest.Opts{}, Run: func(t *testing.T, h *Harness) {
        h.Say(owner, "/info abc"); h.Press(owner, "c:o:"+id); h.Render(someScreen)
    }})
}
```

Each flow runs on a fresh store; every message it made is then checked by `TestEveryScreenIsValidTelegramHTML`,
`TestScreensFollowTheGuideShape` (icon title; ≤2 buttons per row, 3 only for icon-less chips; ≤1 coloured button; last
row back/home/cancel unless `Opts.NavExempt`; icons only from the table; no Latin word or Latin digit outside
`<code>`/links/@names except `TON`, `json` and `Opts.AllowLatin`; callback data ≤64; copy_text has a matching `<code>`;
≤12 non-empty lines) and written to the doc. `Opts.NoTitle` is for plain result lines.
`TestInventoryCoversEveryCommandAndCallback` parses tables 1.1 and 1.2 of the spec: add a row there when you add a
command, and a prefix to `inventoryNew` only if it is a new domain of spec section 6.
The kit's own flows are in `internal/bot/ui_kit_test.go` (section `kit`) and double as examples.

## SDK

`tg.Client.SetMyCommandsScoped(ctx, scope, cmds)`, `DeleteMyCommandsScoped`, `SetMyCommandsForChat(ctx, chatID, cmds)`,
`DeleteMyCommandsForChat`; `tg.ScopeDefault()`, `tg.ScopeChat(id)`. `botkit.Bot.SetCommandsForChat(ctx, chatID, extra...)`
(start, help, cancel + extra) and `DeleteCommandsForChat`. Admins get their extra list at `/start` and when added;
call `DeleteCommandsForChat` when an admin is removed. Package A owns the call sites.
