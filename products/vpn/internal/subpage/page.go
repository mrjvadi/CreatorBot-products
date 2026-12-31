package subpage

// pageHTML is the whole public page: no external file, no framework. The
// only script copies the link and the configs; the app steps are <details>, which need none.
const pageHTML = `<!doctype html>
<html lang="{{.Lang}}" dir="{{.Dir}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<meta name="robots" content="noindex,nofollow,noarchive">
<meta name="referrer" content="no-referrer">
<title>{{.BrandName}}</title>
<style>
*{box-sizing:border-box}
html{-webkit-text-size-adjust:100%}
body{margin:0;min-height:100vh;background:var(--page);color:var(--fg);font:15px/1.6 Vazirmatn,Tahoma,system-ui,-apple-system,"Segoe UI",sans-serif}
.wrap{max-width:480px;margin:0 auto;padding:18px 14px 40px;display:grid;gap:12px}
.top{display:flex;align-items:center;gap:12px;justify-content:space-between}
.brand{display:flex;align-items:center;gap:10px;min-width:0}
.brand img{width:44px;height:44px;border-radius:12px;object-fit:contain;background:var(--card);flex:none}
.brand b{font-size:19px;overflow-wrap:anywhere}
.lang,.prev{font-size:13px;color:var(--muted);text-decoration:none;border:1px solid var(--border);border-radius:99px;padding:3px 12px;background:var(--card)}
.card{background:var(--card);border:1px solid var(--border);border-radius:16px;padding:14px;backdrop-filter:blur(14px);-webkit-backdrop-filter:blur(14px)}
.row{display:flex;align-items:center;justify-content:space-between;gap:10px}
.title{font-weight:700;overflow-wrap:anywhere}
.chip{font-size:12px;border-radius:99px;padding:2px 10px;font-weight:600;color:#fff;background:#15803d;flex:none}
.chip.expired,.chip.limited,.chip.disabled{background:#dc2626}.chip.on_hold{background:#b45309}
.bar{height:10px;border-radius:99px;background:var(--border);overflow:hidden;margin:12px 0 6px}
.bar i{display:block;height:100%;background:var(--accent);border-radius:99px}
.ann{border-inline-start:4px solid var(--accent);white-space:pre-line;overflow-wrap:anywhere}
.muted{color:var(--muted);font-size:13px}
.grid{display:grid;grid-template-columns:1fr 1fr;gap:10px;margin-top:10px}
.grid div{border:1px solid var(--border);border-radius:12px;padding:8px 10px}
.grid strong{display:block}
.qr{display:grid;justify-items:center;gap:10px;text-align:center}
.qr img{width:176px;height:176px;background:#fff;padding:8px;border-radius:12px;image-rendering:pixelated}
.field{width:100%;direction:ltr;text-align:left;font:12px ui-monospace,Menlo,monospace;padding:9px 10px;border-radius:10px;border:1px solid var(--border);background:transparent;color:var(--fg)}
.btn{display:inline-flex;align-items:center;justify-content:center;min-height:44px;padding:0 16px;border-radius:12px;border:0;background:var(--accent);color:var(--on-accent);font:inherit;font-weight:600;text-decoration:none;cursor:pointer}
.btn.block{width:100%}
h2{font-size:16px;margin:4px 2px 0}
.cfgs{display:grid;gap:12px}
.cfg{display:grid;gap:6px;min-width:0}
.cfg+.cfg{border-top:1px solid var(--border);padding-top:12px}
.cfg b{min-width:0;overflow-wrap:anywhere;font-size:14px}
.cfg small{color:var(--muted);flex:none}
.cfg .row{gap:8px}
.cfg .field{min-width:0;flex:1;text-overflow:ellipsis}
.btn.small{flex:none;font-size:13px;padding:0 14px}
.btn.line{background:transparent;color:var(--fg);border:1px solid var(--border)}
details{border:1px solid var(--border);border-radius:12px;padding:0 12px;margin-top:8px}
summary{min-height:44px;display:flex;align-items:center;justify-content:space-between;gap:8px;cursor:pointer;font-weight:600}
summary small{font-weight:400;color:var(--muted)}
ol{margin:0 0 12px;padding-inline-start:20px}
li{margin:4px 0}
.foot{display:flex;justify-content:center;gap:14px;flex-wrap:wrap}
.foot a{color:var(--accent)}
:focus-visible{outline:3px solid var(--accent);outline-offset:2px}
</style>
</head>
<body style="{{.Vars}}">
<main class="wrap">
 <header class="top">
  <div class="brand">{{if .LogoSrc}}<img src="{{.LogoSrc}}" alt="">{{end}}<b>{{.BrandName}}</b></div>
  {{if .Preview}}<span class="prev">{{index .T "preview"}}</span>{{else if .LangSwitch}}<a class="lang" href="{{.LangSwitch}}">{{index .T "other"}}</a>{{end}}
 </header>
 {{if .Banner}}<aside class="card ann" role="note" dir="auto">{{.Banner}}</aside>{{end}}

 <section class="card" aria-label="{{index .T "usagebar"}}">
  <div class="row"><span class="title">{{.Title}}</span><span class="chip {{.StatusKind}}">{{.StatusText}}</span></div>
  <div class="bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="{{.Percent}}"><i style="width:{{.Percent}}%"></i></div>
  <div class="row muted"><span><bdi dir="ltr">{{.UsedText}}</bdi> {{index .T "of"}} <bdi dir="ltr">{{.TotalText}}</bdi></span>{{if .HasVolume}}<span><bdi dir="ltr">{{.LeftText}}</bdi> {{index .T "left"}}</span>{{end}}</div>
  <div class="grid">
   <div><span class="muted">{{index .T "days"}}</span><strong>{{.DaysText}}</strong></div>
   <div><span class="muted">{{index .T "expires"}}</span><strong>{{if .ExpiryText}}{{.ExpiryText}}{{else}}—{{end}}</strong></div>
  </div>
 </section>

 {{if .Link}}
 <section class="card qr">
  <img src="{{.QR}}" alt="QR">
  <span class="muted">{{index .T "scan"}}</span>
  <input class="field" id="lk" readonly value="{{.Link}}" aria-label="{{index .T "link"}}">
  <button class="btn block" type="button" data-copy="lk" data-done="{{index .T "copied"}}">{{index .T "copy"}}</button>
 </section>

 {{if .ShowConfigs}}
 <h2>{{index .T "configs"}}</h2>
 <section class="card cfgs">
  {{range $i, $c := .Configs}}
  <div class="cfg">
   <div class="row"><b dir="auto">{{$c.Name}}</b><small dir="ltr">{{$c.Protocol}}{{if $c.Display}} · {{index $.T "display"}}{{end}}</small></div>
   <div class="row"><input class="field" id="c{{$i}}" readonly value="{{$c.Link}}" aria-label="{{$c.Name}}"><button class="btn small" type="button" data-copy="c{{$i}}" data-done="{{index $.T "copied"}}" aria-label="{{index $.T "copy_one"}} {{$c.Name}}">{{index $.T "copy_one"}}</button></div>
  </div>
  {{else}}<span class="muted">{{index .T "configs_down"}}</span>{{end}}
  {{if gt (len .Configs) 1}}<button class="btn block line" type="button" id="all" data-copy="" data-done="{{index .T "copied"}}">{{index .T "copy_all"}}</button>{{end}}
 </section>
 {{end}}

 <h2>{{index .T "connect"}}</h2>
 <section class="card">
  <span class="muted">{{index .T "pick"}}</span>
  {{range .Apps}}
  <details>
   <summary><span>{{.Name}}</span><small>{{.Platform}}</small></summary>
   <a class="btn block" href="{{.Deep}}">{{index $.T "add"}}</a>
   <ol>{{range .Steps}}<li>{{.}}</li>{{end}}</ol>
  </details>
  {{end}}
  <p class="muted">{{index .T "hint"}}</p>
 </section>
 {{end}}

 <footer class="foot">{{if .SupportURL}}<a href="{{.SupportURL}}" rel="noopener noreferrer nofollow">{{index .T "support"}}</a>{{end}}</footer>
</main>
{{if .Nonce}}<script nonce="{{.Nonce}}">
(function(){
function text(b){if(b.dataset.copy)return document.getElementById(b.dataset.copy).value;
return [].map.call(document.querySelectorAll('.cfg .field'),function(i){return i.value}).join('\n')}
function old(t){var a=document.createElement('textarea'),ok=false;a.value=t;a.style.position='fixed';a.style.opacity='0';
document.body.appendChild(a);a.select();try{ok=document.execCommand('copy')}catch(e){}a.remove();return ok}
[].forEach.call(document.querySelectorAll('[data-copy]'),function(b){var o=b.textContent,k;b.addEventListener('click',function(){var t=text(b),
d=function(){b.textContent=b.dataset.done;clearTimeout(k);k=setTimeout(function(){b.textContent=o},1500)},f=function(){if(old(t))d()};
if(navigator.clipboard&&window.isSecureContext){navigator.clipboard.writeText(t).then(d,f)}else{f()}})})})();
</script>{{end}}
</body>
</html>`
