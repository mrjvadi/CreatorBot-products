// Telegram's webview opens web addresses only, so the mini app hands an app's
// import link (in the #fragment, which never reaches a server) to this page in
// the phone's browser. Anyone can link here: only the import schemes below are
// opened, only for an http(s) subscription address, only after a tap, and the
// address's host is shown first. The approach follows the bridge page of
// amo-bot (MIT, see NOTICE.md in the source); the code is our own.
;(function () {
  var SCHEMES = ['v2rayng', 'happ', 'hiddify', 'streisand', 'clash', 'sub']
  var TEXTS = {
    fa: {
      title: 'افزودن به {name}',
      from: 'لینک اشتراک از این آدرس است:',
      warn: 'اگر این لینک را خودتان از ربات نگرفته‌اید، دکمه را نزنید.',
      open: 'باز کردن {name}',
      note: 'اگر برنامه باز نشد، آن را نصب کنید و دوباره دکمه را بزنید.',
      refuse: 'این لینک باز نمی‌شود.',
    },
    en: {
      title: 'Add to {name}',
      from: 'The subscription link is from:',
      warn: 'If you did not get this link from the bot yourself, do not tap.',
      open: 'Open {name}',
      note: 'If the app does not open, install it and tap again.',
      refuse: 'This link will not be opened.',
    },
  }

  function webHost(text) {
    var found = /https?:\/\/[^\s#]+/i.exec(text)
    if (!found) return ''
    try {
      var u = new URL(found[0])
      return u.username || u.password ? '' : u.host
    } catch (e) {
      return ''
    }
  }

  // The host of the subscription address inside an import link, '' when none.
  function hostOf(to) {
    try {
      var sub = /^sub:\/\/([A-Za-z0-9+/=]+)/.exec(to)
      return webHost(sub ? atob(sub[1]) : decodeURIComponent(to))
    } catch (e) {
      return ''
    }
  }

  function allowed(to) {
    var scheme = /^([a-z0-9]+):\/\//.exec(to)
    return to.length <= 4096 && !/[\s\u0000-\u001f]/.test(to) && !!scheme && SCHEMES.indexOf(scheme[1]) >= 0 && hostOf(to) !== ''
  }

  var params = new URLSearchParams(location.hash.slice(1))
  var to = params.get('to') || ''
  var name = (params.get('name') || '').slice(0, 40)
  var lang = params.get('lang') === 'en' ? 'en' : 'fa'
  var t = TEXTS[lang]
  var $ = function (id) {
    return document.getElementById(id)
  }
  document.documentElement.lang = lang
  document.documentElement.dir = lang === 'en' ? 'ltr' : 'rtl'
  if (!allowed(to)) {
    $('title').textContent = t.refuse
    return
  }
  $('title').textContent = t.title.replace('{name}', name)
  $('fromText').textContent = t.from
  $('host').textContent = hostOf(to)
  $('warn').textContent = t.warn
  $('from').hidden = false
  $('open').textContent = t.open.replace('{name}', name)
  $('open').href = to
  $('open').hidden = false
  $('note').textContent = t.note
})()
