package web

import "net/http"

// page serves the panel shell: main sections (dashboard, channels,
// compose, queue, templates, stats, ads, inbox, settings) as one small
// fa/en, RTL/LTR page talking to the JSON API. No internal infrastructure
// details are ever shown to the customer.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(panelHTML))
}

const panelHTML = `<!doctype html>
<html lang="fa" dir="rtl"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>مدیریت کانال</title>
<style>
body{font-family:system-ui,sans-serif;margin:0;background:#0f1420;color:#e8ecf4}
header{padding:16px 20px;display:flex;gap:12px;align-items:center;flex-wrap:wrap}
nav{display:flex;gap:8px;overflow-x:auto;padding:0 20px 12px}
button{background:#1c2740;color:#e8ecf4;border:1px solid #2c3a5c;border-radius:10px;padding:8px 14px;cursor:pointer;white-space:nowrap}
button.on{background:#2f6fed;border-color:#2f6fed}
main{padding:0 20px 32px;max-width:880px;margin:auto}
.card{background:#161e30;border:1px solid #263354;border-radius:14px;padding:16px;margin:12px 0}
textarea,input,select{width:100%;box-sizing:border-box;background:#0f1420;color:#e8ecf4;border:1px solid #2c3a5c;border-radius:10px;padding:10px;margin:6px 0}
label{display:block;margin:8px 0}
.muted{color:#9aa7c2}.row{display:flex;gap:8px;flex-wrap:wrap}
</style></head><body>
<header><h2 style="margin:0">📣 <span data-fa="مدیریت کانال" data-en="Channel manager">مدیریت کانال</span></h2>
<button onclick="setLang('fa')">🇮🇷 فارسی</button><button onclick="setLang('en')">🇬🇧 English</button></header>
<nav id="nav"></nav><main id="main"></main>
<script>
let lang=localStorage.getItem('lang')||'fa', session=localStorage.getItem('session')||'', section='dashboard';
const T={dashboard:['داشبورد','Dashboard'],channels:['کانال‌ها','Channels'],compose:['ساخت پست','Compose'],
queue:['صف ارسال','Queue'],templates:['قالب‌ها','Templates'],stats:['آمار','Stats'],ads:['تبلیغات','Ads'],
inbox:['پیام ناشناس','Anonymous inbox'],settings:['تنظیمات','Settings'],login:['ورود','Login'],
token:['توکن پنل','Panel token'],send:['ارسال فوری','Send now'],text:['متن پست','Post text']};
const t=k=>T[k][lang==='fa'?0:1];
function setLang(l){lang=l;localStorage.setItem('lang',l);document.documentElement.lang=l;
document.documentElement.dir=l==='fa'?'rtl':'ltr';render()}
async function api(path,opt={}){const r=await fetch(path,{...opt,headers:{'Content-Type':'application/json',
Authorization:'Bearer '+session}});if(r.status===401){session='';localStorage.removeItem('session');render();throw 0}
return r.json()}
function nav(){document.getElementById('nav').innerHTML=Object.keys(T).slice(0,9).map(k=>
'<button class="'+(section===k?'on':'')+'" onclick="section=\''+k+'\';render()">'+t(k)+'</button>').join('')}
async function render(){nav();const m=document.getElementById('main');
if(!session){m.innerHTML='<div class="card"><h3>'+t('login')+'</h3><input id="tok" type="password" placeholder="'+t('token')+'">'+
'<button onclick="login()">'+t('login')+'</button></div>';return}
try{
if(section==='dashboard'){const d=await api('/api/dashboard');
m.innerHTML='<div class="card">'+t('dashboard')+'<p class="muted">plan: '+d.plan+' · channels: '+d.channels_ok+'/'+d.channels_total+
' · queued: '+d.queued+' · sent(7d): '+d.stats_7d.Sent+' · clicks: '+d.stats_7d.Clicks+'</p></div>'}
else if(section==='channels'){const c=await api('/api/channels');
m.innerHTML=c.map(x=>'<div class="card"><b>'+x.title+'</b> <span class="muted">'+x.state+'</span></div>').join('')||'<div class="card muted">—</div>'}
else if(section==='compose'){const c=await api('/api/channels');
m.innerHTML='<div class="card"><textarea id="txt" rows="6" placeholder="'+t('text')+'"></textarea>'+
c.map(x=>'<label><input type="checkbox" class="ch" value="'+x.id+'" style="width:auto"> '+x.title+'</label>').join('')+
'<button onclick="sendPost()">'+t('send')+'</button><p id="res" class="muted"></p></div>'}
else if(section==='queue'){const q=await api('/api/queue');
m.innerHTML=q.map(x=>'<div class="card">'+x.id+' <span class="muted">'+(x.scheduled_at||'')+'</span> '+
'<button onclick="cancelPost(\''+x.id+'\')">✖️</button></div>').join('')||'<div class="card muted">—</div>'}
else if(section==='templates'){const q=await api('/api/templates');
m.innerHTML=q.map(x=>'<div class="card"><b>'+x.name+'</b></div>').join('')||'<div class="card muted">—</div>'}
else if(section==='stats'){const d=await api('/api/stats?days=30');
m.innerHTML='<div class="card">sent: '+d.Sent+' · failed: '+d.Failed+' · clicks: '+d.Clicks+'</div>'}
else if(section==='ads'){const d=await api('/api/ads');
m.innerHTML='<div class="card"><p class="muted">plan: '+d.plan+'</p>'+
(d.placements||[]).filter(a=>a.state==='proposed').map(a=>'<p>'+a.button_text+
' <button onclick="decideAd(\''+a.id+'\',true)">✅</button> <button onclick="decideAd(\''+a.id+'\',false)">✖️</button></p>').join('')+'</div>'}
else if(section==='inbox'){const q=await api('/api/inbox');
m.innerHTML=q.map(x=>'<div class="card"><p>'+x.text+'</p><div class="row">'+
'<button onclick="replyInbox(\''+x.id+'\')">↩️</button><button onclick="blockInbox(\''+x.id+'\')">⛔</button></div></div>').join('')||'<div class="card muted">—</div>'}
else if(section==='settings'){const d=await api('/api/settings');
m.innerHTML='<div class="card"><label>lang <select id="sl"><option '+(d.lang==='fa'?'selected':'')+'>fa</option><option '+(d.lang==='en'?'selected':'')+'>en</option></select></label>'+
'<label>inbox <input id="si" type="checkbox" style="width:auto" '+(d.inbox_enabled?'checked':'')+'></label>'+
'<label>timezone <input id="stz" value="'+d.timezone+'"></label><button onclick="saveSettings()">✅</button></div>'}
}catch(e){}}
async function login(){const r=await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},
body:JSON.stringify({token:document.getElementById('tok').value})});const d=await r.json();
if(d.session){session=d.session;localStorage.setItem('session',session);render()}}
async function sendPost(){const ids=[...document.querySelectorAll('.ch:checked')].map(x=>x.value);
const d=await api('/api/posts',{method:'POST',body:JSON.stringify({text:document.getElementById('txt').value,channel_ids:ids})});
document.getElementById('res').textContent=JSON.stringify(d.publication?d.publication.state:d)}
async function cancelPost(id){await api('/api/queue/'+id+'/cancel',{method:'POST'});render()}
async function decideAd(id,ok){await api('/api/ads/'+id+'/decide',{method:'POST',body:JSON.stringify({approve:ok})});render()}
async function replyInbox(id){const text=prompt('↩️');if(text)await api('/api/inbox/'+id+'/reply',{method:'POST',body:JSON.stringify({text})});render()}
async function blockInbox(id){await api('/api/inbox/'+id+'/block',{method:'POST'});render()}
async function saveSettings(){await api('/api/settings',{method:'PUT',body:JSON.stringify({
lang:document.getElementById('sl').value,inbox_enabled:document.getElementById('si').checked,
timezone:document.getElementById('stz').value})});render()}
setLang(lang);
</script></body></html>`
