(() => {
'use strict';
const $ = (s, r = document) => r.querySelector(s);
const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const ls = {
  get(k, d) { try { const v = localStorage.getItem(k); return v ? JSON.parse(v) : d; } catch { return d; } },
  set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { } },
};
const DEF = { touchMode: 'direct', natural: true, hideCursor: true, cmdCtrl: true, layout: 'jis', ipadMute: false, vol: 1, sens: 1.8 };
const P = Object.assign({}, DEF, ls.get('ipr.prefs', {}));
const savePrefs = () => ls.set('ipr.prefs', P);
const S = {
  self: ls.get('ipr.self', null), others: ls.get('ipr.others', []),
  hello: null, pc: null, ctrl: null, audio: null, state: null, stats: null, rtt: null,
  zoom: 1, tx: 0, ty: 0, cur: { x: 0.5, y: 0.5 }, wantClose: false, retry: 0, busy: false,
};

/* ================= 共通 ================= */
async function api(path, body) {
  const opt = body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
  const r = await fetch(path, opt);
  let j = {}; try { j = await r.json(); } catch { }
  if (!r.ok) { const e = new Error(j.error || ('HTTP ' + r.status)); e.status = r.status; throw e; }
  return j;
}
function toast(msg, ms = 2600) {
  const t = $('#toast'); t.textContent = msg; t.hidden = false;
  clearTimeout(toast.t); toast.t = setTimeout(() => (t.hidden = true), ms);
}
function setMsg(text, cls) { const m = $('#connMsg'); m.textContent = text || ''; m.className = 'msg' + (cls ? ' ' + cls : ''); }

/* ================= 接続画面 ================= */
let helloTimer = 0;
async function pollHello() {
  try {
    const c = new AbortController(); setTimeout(() => c.abort(), 2500);
    const r = await fetch('/api/hello', { signal: c.signal, cache: 'no-store' });
    S.hello = await r.json();
  } catch { S.hello = null; }
  const others = await Promise.all(S.others.map(async (o) => {
    try {
      const c = new AbortController(); setTimeout(() => c.abort(), 2500);
      const r = await fetch(new URL('api/hello', o.url).href, { signal: c.signal, cache: 'no-store' });
      return await r.json();
    } catch { return null; }
  }));
  S.othersInfo = others;
  renderHosts();
}
function renderHosts() {
  $('#netLabel').textContent = '同じWi-Fi内' + (S.hello && S.hello.version ? ' ・ PCアプリ v' + S.hello.version : '');
  const list = $('#hostList'); list.innerHTML = '';
  const h = S.hello;
  const paired = !!(S.self && S.self.deviceId);
  const name = (h && h.name) || (S.self && S.self.host) || location.hostname;
  const card = document.createElement('button');
  card.className = 'card' + (h ? (h.ready ? '' : ' warn') : ' off');
  let st, ds;
  if (!h) { st = 'オフライン'; ds = paired ? '登録済み・PCが見つかりません' : 'PCが見つかりません'; }
  else if (!h.ready) { st = '準備中: ' + h.status; ds = 'もう少し待ってください'; }
  else { st = 'オンライン'; ds = paired ? 'タップして接続' : 'タップして初回の登録(PIN)'; }
  card.innerHTML = `<div class="r1"><svg class="ic" style="width:30px;height:30px"><use href="#i-laptop"/></svg><div><div class="nm">${esc(name)}</div><div class="ds">${esc(ds)}</div></div></div><div class="st"><i></i>${esc(st)}</div>`;
  card.onclick = () => { if (!h) { setMsg('PCが見つかりません。PCでiPad Remoteが動いているか、同じWi-Fiか確認してください。', 'err'); return; } if (!h.ready) { setMsg('PC側の準備中です: ' + h.status); return; } startConnect(); };
  list.appendChild(card);
  S.others.forEach((o, i) => {
    const info = S.othersInfo && S.othersInfo[i];
    const c = document.createElement('div');
    c.className = 'card' + (info ? '' : ' off'); c.setAttribute('role', 'button'); c.tabIndex = 0;
    c.innerHTML = `<div class="r1"><svg class="ic" style="width:30px;height:30px"><use href="#i-desktop"/></svg><div><div class="nm">${esc(o.name || (info && info.name) || o.url)}</div><div class="ds">${esc(o.url)}</div></div></div><div class="st"><i></i>${info ? 'オンライン' : 'オフライン'}</div><button class="del" aria-label="削除"><svg class="ic" style="width:18px;height:18px"><use href="#i-x"/></svg></button>`;
    c.onclick = (e) => { if (e.target.closest('.del')) { S.others.splice(i, 1); ls.set('ipr.others', S.others); renderHosts(); return; } location.href = o.url; };
    list.appendChild(c);
  });
  const add = document.createElement('button');
  add.className = 'card add'; add.innerHTML = '<svg class="ic"><use href="#i-plus"/></svg>PCを追加';
  add.onclick = () => { $('#addSheet').hidden = false; $('#addUrl').focus(); };
  list.appendChild(add);
}
$('#addCancel').onclick = () => ($('#addSheet').hidden = true);
$('#addOk').onclick = () => {
  let u = $('#addUrl').value.trim(); if (!u) return;
  if (!/^https?:\/\//i.test(u)) u = 'http://' + u;
  if (!/\/$/.test(u)) u += '/';
  try { new URL(u); } catch { toast('アドレスの形が正しくありません'); return; }
  S.others.push({ url: u, name: $('#addName').value.trim() });
  ls.set('ipr.others', S.others);
  $('#addSheet').hidden = true; $('#addUrl').value = ''; $('#addName').value = '';
  pollHello();
};

/* ---- ペアリング(PIN) ---- */
let pin = '';
function buildKeypad() {
  const kp = $('#keypad'); kp.innerHTML = '';
  ['1', '2', '3', '4', '5', '6', '7', '8', '9', 'C', '0', '⌫'].forEach((k) => {
    const b = document.createElement('button'); b.textContent = k;
    b.onclick = () => pinKey(k); kp.appendChild(b);
  });
}
function drawPin() {
  [...$('#pinBoxes').children].forEach((s, i) => { s.textContent = pin[i] ? '●' : ''; s.className = i === pin.length ? 'cur' : ''; });
}
function openPin() { pin = ''; drawPin(); $('#pinMsg').textContent = ''; $('#pinMsg').className = 'msg'; $('#pinSheet').hidden = false; }
$('#pinCancel').onclick = () => { $('#pinSheet').hidden = true; S.busy = false; };
function pinMsg(t, cls) { const m = $('#pinMsg'); m.textContent = t; m.className = 'msg' + (cls ? ' ' + cls : ''); }
function pinKey(k) {
  if (S.busy) return;
  if (k === '⌫') pin = pin.slice(0, -1); else if (k === 'C') pin = ''; else if (pin.length < 4) pin += k;
  drawPin();
  if (pin.length === 4) doPair();
}
async function doPair() {
  S.busy = true;
  try {
    const cn = RC.rand(16);
    const name = (S.self && S.self.devName) || ('iPad-' + RC.rand(2));
    const r1 = await api('/api/pair/start', { name, cn });
    const pk = RC.utf8(pin);
    const proof = RC.hmacHex(pk, 'p' + cn + r1.sn);
    pinMsg('PCの画面に出る「許可しますか？」で「はい」を押してください…');
    const r2 = await api('/api/pair/finish', { id: r1.id, proof });
    const ks = RC.hmacBytes(pk, 'k' + cn + r1.sn);
    const enc = RC.fromHex(r2.enc);
    const sec = new Uint8Array(32); for (let i = 0; i < 32; i++) sec[i] = enc[i] ^ ks[i];
    S.self = { deviceId: r2.deviceId, secret: RC.toHex(sec), devName: name, host: (S.hello && S.hello.name) || location.hostname };
    ls.set('ipr.self', S.self);
    $('#pinSheet').hidden = true; S.busy = false;
    setMsg('登録できました。もう一度タップして接続します', 'ok');
    renderHosts();
    startConnect();
  } catch (e) {
    S.busy = false;
    pinMsg(e.message, 'err');
    const b = $('#pinBoxes'); b.classList.remove('shake'); void b.offsetWidth; b.classList.add('shake');
    pin = ''; drawPin();
  }
}

/* ================= WebRTC 接続 ================= */
const v = $('#v');
function showStage(on) { $('#connect').hidden = on; $('#stage').hidden = !on; if (on) { showBar(); } }
function overlay(msg) { const o = $('#overlay'); if (!msg) { o.hidden = true; return; } $('#ovMsg').textContent = msg; o.hidden = false; }

async function startConnect() {
  if (!(S.self && S.self.deviceId)) { openPin(); return; }
  S.wantClose = false; S.retry = 0;
  ensureAudioCtx();
  showStage(true);
  await connectOnce();
}
function waitIce(pc, ms) {
  return new Promise((res) => {
    if (pc.iceGatheringState === 'complete') return res();
    const t = setTimeout(res, ms);
    pc.addEventListener('icegatheringstatechange', () => { if (pc.iceGatheringState === 'complete') { clearTimeout(t); res(); } });
  });
}
async function connectOnce() {
  teardown(false);
  overlay(S.retry ? '再接続中…' : '接続中…');
  try {
    const { sn } = await api('/api/challenge');
    const cn = RC.rand(16);
    const pc = new RTCPeerConnection({ iceServers: [] });
    S.pc = pc;
    const tr = pc.addTransceiver('video', { direction: 'recvonly' });
    try {
      const caps = RTCRtpReceiver.getCapabilities('video').codecs;
      const h264 = caps.filter((c) => /h264/i.test(c.mimeType));
      if (h264.length && tr.setCodecPreferences) tr.setCodecPreferences(h264.concat(caps.filter((c) => !/h264/i.test(c.mimeType))));
    } catch { }
    const ctrl = pc.createDataChannel('ctrl', { ordered: true });
    const audio = pc.createDataChannel('audio', { ordered: false, maxRetransmits: 0 });
    audio.binaryType = 'arraybuffer';
    S.ctrl = ctrl; S.audio = audio;
    pc.ontrack = (e) => {
      v.srcObject = e.streams[0] || new MediaStream([e.track]);
      try { e.receiver.playoutDelayHint = 0; } catch { }
      try { e.receiver.jitterBufferTarget = 0; } catch { }
      v.play().catch(() => { });
    };
    ctrl.onopen = () => { sendCtrl({ t: 'ping', ts: performance.now() }); };
    ctrl.onmessage = (e) => { try { onCtrl(JSON.parse(e.data)); } catch { } };
    audio.onmessage = (e) => onAudio(e.data);
    pc.onconnectionstatechange = () => {
      const st = pc.connectionState;
      if (st === 'connected') { overlay(''); S.retry = 0; }
      else if (st === 'failed' || st === 'closed') lost();
      else if (st === 'disconnected') setTimeout(() => { if (S.pc === pc && pc.connectionState === 'disconnected') lost(); }, 3000);
    };
    await pc.setLocalDescription(await pc.createOffer());
    await waitIce(pc, 2500);
    const sdp = pc.localDescription.sdp;
    const key = RC.fromHex(S.self.secret);
    const mac = RC.hmacHex(key, 'o' + sn + cn + sdp);
    const ans = await api('/api/offer', { deviceId: S.self.deviceId, cn, sn, sdp, mac });
    if (RC.hmacHex(key, 'a' + sn + cn + ans.sdp) !== ans.mac) throw new Error('PCの確認に失敗しました');
    await pc.setRemoteDescription({ type: 'answer', sdp: ans.sdp });
  } catch (e) {
    if (e.status === 401) {
      S.self = null; ls.set('ipr.self', null); teardown(true); showStage(false);
      setMsg('このiPadの登録が無効になっています。もう一度PINで登録してください。', 'err'); renderHosts(); return;
    }
    if (S.wantClose) return;
    S.retry++;
    if (S.retry > 4) { teardown(true); showStage(false); setMsg('接続できませんでした: ' + e.message, 'err'); return; }
    overlay('接続を待っています… (' + e.message + ')');
    setTimeout(() => { if (!S.wantClose) connectOnce(); }, 1800);
  }
}
function lost() {
  if (S.wantClose) return;
  overlay('接続が切れました。つなぎ直しています…');
  S.retry++;
  if (S.retry > 6) { teardown(true); showStage(false); setMsg('接続が切れました', 'err'); return; }
  setTimeout(() => { if (!S.wantClose) connectOnce(); }, 1500);
}
function teardown(final) {
  if (final) S.wantClose = true;
  try { S.ctrl && (S.ctrl.onmessage = null); } catch { }
  try { S.pc && S.pc.close(); } catch { }
  S.pc = S.ctrl = S.audio = null;
  if (final) { v.srcObject = null; pressed.forEach((c) => { }); pressed.clear(); }
}
function disconnect() {
  teardown(true); overlay(''); closePanels(); showStage(false); setMsg('');
  pollHello();
}
function sendCtrl(o) { const c = S.ctrl; if (c && c.readyState === 'open') c.send(JSON.stringify(o)); }
$('#btnClose').onclick = disconnect;
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible' && !$('#stage').hidden && !S.wantClose) {
    if (!S.pc || ['failed', 'closed', 'disconnected'].includes(S.pc.connectionState)) { S.retry = 0; connectOnce(); }
  }
  if (document.visibilityState === 'hidden') releaseAll();
});

/* ---- ホストからの通知 ---- */
function onCtrl(m) {
  switch (m.t) {
    case 'state': S.state = m; updateSeg(); if (!$('#settings').hidden) renderSettings(true); break;
    case 'stats': S.stats = m; $('#statTxt').textContent = (m.fps != null ? m.fps : '-') + 'fps ' + (m.kbps != null ? (m.kbps / 1000).toFixed(1) : '-') + 'Mbps'; diag(); if (!$('#settings').hidden) updateStats(); break;
    case 'ftok': S.ftok = m.tok; break;
    case 'pong': S.rtt = Math.round(performance.now() - m.ts); break;
    case 'err': toast(m.msg, 4500); break;
    case 'ok': toast(m.msg); break;
  }
}
setInterval(() => { if (S.ctrl && S.ctrl.readyState === 'open') sendCtrl({ t: 'ping', ts: performance.now() }); }, 2000);

/* ---- 映像が出ないときの自己診断 ---- */
let noVid = 0, noData = 0, triedFix = false, stall = 0, lastFrames = -1, lastCut = 0;
function diag() {
  if ($('#stage').hidden) return;
  const k = (S.stats && S.stats.kbps) || 0, ok = v.videoWidth > 0 && !v.paused;
  if (ok) {
    noVid = noData = 0;
    // 映像は出ているのにコマが進まない(回線が追いつかない)ときは、ビットレートを下げる
    let fr = -1; try { fr = v.getVideoPlaybackQuality().totalVideoFrames; } catch { }
    if (fr >= 0 && k >= 5 && fr === lastFrames) stall++; else stall = 0;
    lastFrames = fr;
    if (stall >= 3 && performance.now() - lastCut > 8000) {
      stall = 0; lastCut = performance.now();
      const cur = (S.state && S.state.mbps) || 15, nx = Math.max(3, Math.floor(cur / 2));
      if (nx < cur) { sendCtrl({ t: 'q', mbps: nx }); toast('映像が止まるため、画質を ' + nx + ' Mbps に下げます', 5000); }
    }
    return;
  }
  if (k < 5) noData++; else { noData = 0; noVid++; }
  if (noData === 6) toast('PCから映像が届いていません。PCの管理画面(127.0.0.1:8765/admin)のログを見てください', 8000);
  if (noVid === 5) {
    v.play().catch(() => { });
    if (!triedFix) { triedFix = true; sendCtrl({ t: 'q', baseline: true }); toast('映像を表示できないため、互換モードで試しています', 6000); }
  }
}
v.addEventListener('playing', () => { noVid = noData = 0; });

/* ---- ディスプレイ切替 ---- */
function mainExt() {
  const ds = ((S.state && S.state.displays) || []).filter((d) => d.attached);
  const main = ds.find((d) => d.primary) || ds[0];
  const ext = ds.find((d) => d !== main);
  return { main, ext, ds };
}
function updateSeg() {
  const { main, ext } = mainExt(); const cur = S.state && S.state.cur;
  $('#segMain').classList.toggle('on', !!main && (cur === main.id || !ext || cur !== ext.id));
  $('#segExt').classList.toggle('on', !!ext && cur === ext.id);
  $('#segExt').style.opacity = ext ? 1 : .55;
}
$('#segMain').onclick = () => { const { main } = mainExt(); if (main) sendCtrl({ t: 'sel', id: main.id }); };
$('#segExt').onclick = () => {
  const { ext } = mainExt();
  if (ext) sendCtrl({ t: 'sel', id: ext.id });
  else { toast('拡張ディスプレイがありません。設定の「ディスプレイ」で追加できます'); openSettings(); }
};
function swapDisplay(dir) {
  const { ds } = mainExt(); if (ds.length < 2) return;
  const i = ds.findIndex((d) => d.id === (S.state && S.state.cur));
  const n = ds[(i + (dir > 0 ? 1 : ds.length - 1) + ds.length) % ds.length];
  sendCtrl({ t: 'sel', id: n.id });
}

/* ================= 音声 ================= */
let actx = null, gainNode = null, nextT = 0, lastAudio = 0, level = 0;
function ensureAudioCtx() {
  try {
    if (!actx) { const AC = window.AudioContext || window.webkitAudioContext; actx = new AC({ latencyHint: 'interactive' }); gainNode = actx.createGain(); gainNode.connect(actx.destination); }
    if (actx.state !== 'running') actx.resume();
    gainNode.gain.value = P.ipadMute ? 0 : P.vol;
  } catch { }
}
document.addEventListener('pointerdown', () => { if (actx && actx.state !== 'running') actx.resume(); }, true);
function onAudio(buf) {
  if (!actx || !(buf instanceof ArrayBuffer) || buf.byteLength < 9) return;
  const dv = new DataView(buf);
  const rate = dv.getUint32(0, true), ch = dv.getUint8(4);
  const pcm = new Int16Array(buf.slice(5));
  const frames = Math.floor(pcm.length / ch); if (!frames) return;
  const oc = Math.min(ch, 2);
  const ab = actx.createBuffer(oc, frames, rate);
  let sum = 0;
  for (let c = 0; c < oc; c++) {
    const d = ab.getChannelData(c);
    for (let i = 0; i < frames; i++) { const x = pcm[i * ch + c] / 32768; d[i] = x; sum += x * x; }
  }
  level = Math.min(1, Math.sqrt(sum / (frames * oc)) * 3);
  lastAudio = performance.now();
  const src = actx.createBufferSource(); src.buffer = ab; src.connect(gainNode);
  const now = actx.currentTime;
  if (nextT < now + 0.01 || nextT > now + 0.35) nextT = now + 0.07;
  src.start(nextT); nextT += frames / rate;
}
(function audLoop() {
  const live = performance.now() - lastAudio < 700;
  const chip = $('#chipAudio');
  if (!chip.hidden && !$('#stage').hidden) {
    chip.classList.toggle('live', live && !P.ipadMute);
    let t;
    if (actx && actx.state !== 'running') t = '音声: タップで有効に';
    else if (P.ipadMute) t = '音声: ミュート中';
    else t = live ? 'iPadで再生中' : '音声: 待機中';
    const L = $('#audLabel'); if (L.textContent !== t) L.textContent = t;
    [...$('#audBars').children].forEach((b, i) => { b.style.height = live && !P.ipadMute ? (3 + Math.max(0, level * 13 * (0.6 + 0.4 * Math.sin(performance.now() / 90 + i * 1.7)))) + 'px' : '3px'; });
  }
  requestAnimationFrame(audLoop);
})();
$('#chipAudio').onclick = () => { ensureAudioCtx(); P.ipadMute = !P.ipadMute; savePrefs(); ensureAudioCtx(); toast(P.ipadMute ? 'iPadの音をミュートしました' : 'iPadの音を出します'); };

/* ================= 表示(拡大・移動) ================= */
function layoutRect() {
  const cw = window.innerWidth, ch = window.innerHeight, vw = v.videoWidth || 16, vh = v.videoHeight || 9;
  const s = Math.min(cw / vw, ch / vh), w = vw * s, h = vh * s;
  return { x: (cw - w) / 2, y: (ch - h) / 2, w, h };
}
function clampView() {
  S.zoom = Math.min(8, Math.max(1, S.zoom));
  const cw = window.innerWidth, ch = window.innerHeight;
  S.tx = Math.min(0, Math.max(cw - cw * S.zoom, S.tx));
  S.ty = Math.min(0, Math.max(ch - ch * S.zoom, S.ty));
}
function applyView() { clampView(); $('#view').style.transform = `translate(${S.tx}px,${S.ty}px) scale(${S.zoom})`; }
function toNorm(px, py) {
  const r = layoutRect();
  const x = ((px - S.tx) / S.zoom - r.x) / r.w, y = ((py - S.ty) / S.zoom - r.y) / r.h;
  return { x: Math.min(1, Math.max(0, x)), y: Math.min(1, Math.max(0, y)) };
}
$('#btnFit').onclick = () => { S.zoom = 1; S.tx = S.ty = 0; applyView(); };
window.addEventListener('resize', applyView);

/* ================= 入力: マウス・タッチ ================= */
let pendMove = null;
function queueMove(n) { S.cur = n; if (!pendMove) requestAnimationFrame(() => { if (pendMove) sendCtrl({ t: 'mm', x: pendMove.x, y: pendMove.y }); pendMove = null; }); pendMove = n; }
const bsel = (b) => (b === 2 ? 2 : b === 1 ? 1 : 0);
const touchEl = $('#touch');
const ptrs = new Map();
let g = null, lastTap = { t: 0, x: 0, y: 0 };

function click(n, b = 0) { sendCtrl({ t: 'md', x: n.x, y: n.y, b }); sendCtrl({ t: 'mu', x: n.x, y: n.y, b }); S.cur = n; releaseLatched(); }

touchEl.addEventListener('pointerdown', (e) => {
  try { touchEl.setPointerCapture(e.pointerId); } catch { }
  hideBarSoon();
  if (e.pointerType === 'touch') return tDown(e);
  const n = toNorm(e.clientX, e.clientY);
  sendCtrl({ t: 'md', x: n.x, y: n.y, b: bsel(e.button) }); S.cur = n;
});
touchEl.addEventListener('pointermove', (e) => {
  if (e.pointerType === 'touch') return tMove(e);
  queueMove(toNorm(e.clientX, e.clientY));
});
const up = (e) => {
  if (e.pointerType === 'touch') return tUp(e);
  const n = toNorm(e.clientX, e.clientY);
  sendCtrl({ t: 'mu', x: n.x, y: n.y, b: bsel(e.button) }); releaseLatched();
};
touchEl.addEventListener('pointerup', up);
touchEl.addEventListener('pointercancel', (e) => { if (e.pointerType === 'touch') tUp(e, true); });
touchEl.addEventListener('wheel', (e) => { e.preventDefault(); sendCtrl({ t: 'wh', dx: e.deltaX / 100, dy: e.deltaY / 100 }); }, { passive: false });
touchEl.addEventListener('contextmenu', (e) => e.preventDefault());
['gesturestart', 'gesturechange', 'gestureend'].forEach((n) => document.addEventListener(n, (e) => e.preventDefault()));

function tDown(e) {
  ptrs.set(e.pointerId, { x: e.clientX, y: e.clientY, lx: e.clientX, ly: e.clientY });
  const n = ptrs.size;
  if (n === 1) {
    const now = performance.now();
    g = { kind: 'single', id: e.pointerId, sx: e.clientX, sy: e.clientY, moved: false, fired: false, drag: false, t0: now, padDrag: false };
    g.timer = setTimeout(() => {
      if (!g || g.kind !== 'single' || g.moved) return;
      g.fired = true;
      const nn = P.touchMode === 'pad' ? S.cur : toNorm(g.sx, g.sy);
      click(nn, 2);
    }, 480);
    if (P.touchMode === 'pad' && now - lastTap.t < 450 && Math.hypot(e.clientX - lastTap.x, e.clientY - lastTap.y) < 40) {
      g.padCand = true; // 動かしたらドラッグ、動かさず離したらダブルクリック
    }
  } else if (n === 2) {
    if (g && g.kind === 'single') { clearTimeout(g.timer); if (g.drag || g.padDrag) sendCtrl({ t: 'mu', x: S.cur.x, y: S.cur.y, b: 0 }); }
    const [a, b] = [...ptrs.values()];
    g = { kind: 'two', d0: Math.hypot(a.x - b.x, a.y - b.y) || 1, ld: Math.hypot(a.x - b.x, a.y - b.y) || 1, lcx: (a.x + b.x) / 2, lcy: (a.y + b.y) / 2, mode: null, accx: 0, accy: 0, scx: (a.x + b.x) / 2, scy: (a.y + b.y) / 2 };
  } else if (n === 3) {
    if (g && g.kind === 'two') { /* そのまま3本指へ */ }
    const pts = [...ptrs.values()];
    g = { kind: 'three', x0: pts.reduce((s, p) => s + p.x, 0) / 3, done: false };
  }
}
function tMove(e) {
  const p = ptrs.get(e.pointerId); if (!p || !g) return;
  const dx = e.clientX - p.lx, dy = e.clientY - p.ly;
  p.lx = p.x = e.clientX; p.ly = p.y = e.clientY;
  if (g.kind === 'single' && e.pointerId === g.id) {
    if (!g.moved && Math.hypot(e.clientX - g.sx, e.clientY - g.sy) > 8) { g.moved = true; clearTimeout(g.timer); if (g.padCand) { g.padDrag = true; sendCtrl({ t: 'md', x: S.cur.x, y: S.cur.y, b: 0 }); } if (P.touchMode !== 'pad' && !g.fired) { const n0 = toNorm(g.sx, g.sy); sendCtrl({ t: 'md', x: n0.x, y: n0.y, b: 0 }); g.drag = true; S.cur = n0; } }
    if (!g.moved) return;
    if (P.touchMode === 'pad') {
      const r = layoutRect(), k = P.sens;
      const n = { x: Math.min(1, Math.max(0, S.cur.x + dx * k / (r.w * S.zoom))), y: Math.min(1, Math.max(0, S.cur.y + dy * k / (r.h * S.zoom))) };
      queueMove(n);
    } else if (g.drag) queueMove(toNorm(e.clientX, e.clientY));
  } else if (g.kind === 'two' && ptrs.size >= 2) {
    const [a, b] = [...ptrs.values()];
    const d = Math.hypot(a.x - b.x, a.y - b.y) || 1, cx = (a.x + b.x) / 2, cy = (a.y + b.y) / 2;
    if (!g.mode) {
      if (Math.abs(d / g.d0 - 1) > 0.15) g.mode = 'pinch';
      else if (Math.hypot(cx - g.scx, cy - g.scy) > 8) g.mode = 'scroll';
    }
    if (g.mode === 'pinch') {
      const f = d / g.ld, z0 = S.zoom; S.zoom = Math.min(8, Math.max(1, S.zoom * f));
      const real = S.zoom / z0;
      S.tx = cx - (cx - S.tx) * real + (cx - g.lcx); S.ty = cy - (cy - S.ty) * real + (cy - g.lcy);
      applyView();
    } else if (g.mode === 'scroll') {
      const sgn = P.natural ? -1 : 1;
      g.accx += (cx - g.lcx) * sgn; g.accy += (cy - g.lcy) * sgn;
      const stepN = 34, nx = g.accx / stepN, ny = g.accy / stepN;
      if (Math.abs(nx) >= 0.2 || Math.abs(ny) >= 0.2) { sendCtrl({ t: 'wh', dx: nx, dy: ny }); g.accx = g.accy = 0; }
    }
    g.ld = d; g.lcx = cx; g.lcy = cy;
  } else if (g.kind === 'three' && !g.done) {
    const pts = [...ptrs.values()], mx = pts.reduce((s, q) => s + q.x, 0) / pts.length;
    if (Math.abs(mx - g.x0) > 90) { g.done = true; swapDisplay(mx > g.x0 ? -1 : 1); }
  }
}
function tUp(e, cancel) {
  const p = ptrs.get(e.pointerId);
  if (g && g.kind === 'single' && e.pointerId === g.id && p) {
    clearTimeout(g.timer);
    const nn = P.touchMode === 'pad' ? S.cur : toNorm(e.clientX, e.clientY);
    if (g.padDrag) { sendCtrl({ t: 'mu', x: S.cur.x, y: S.cur.y, b: 0 }); lastTap.t = 0; releaseLatched(); }
    else if (g.drag) { sendCtrl({ t: 'mu', x: nn.x, y: nn.y, b: 0 }); releaseLatched(); }
    else if (!g.moved && !g.fired && !cancel) {
      click(nn, 0);
      lastTap = { t: performance.now(), x: e.clientX, y: e.clientY };
    }
  }
  ptrs.delete(e.pointerId);
  if (ptrs.size === 0) g = null; else if (g && g.kind !== 'single' && ptrs.size < (g.kind === 'two' ? 2 : 3)) g = { kind: 'idle' };
}

/* ================= 入力: キーボード ================= */
const pressed = new Set();
const latched = new Set();
const MODS = ['ControlLeft', 'ControlRight', 'ShiftLeft', 'ShiftRight', 'AltLeft', 'AltRight', 'MetaLeft', 'MetaRight'];
function kd(c) { pressed.add(c); sendCtrl({ t: 'kd', code: c }); }
function ku(c) { pressed.delete(c); sendCtrl({ t: 'ku', code: c }); }
function releaseAll() { [...pressed].forEach(ku); latched.clear(); document.querySelectorAll('.kbtn.latched').forEach((b) => b.classList.remove('latched')); }
function releaseLatched() { if (!latched.size) return; [...latched].forEach((c) => ku(c)); latched.clear(); document.querySelectorAll('.kbtn.latched').forEach((b) => b.classList.remove('latched')); }
const isText = (t) => t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable);
window.addEventListener('keydown', (e) => {
  if ($('#stage').hidden || isText(e.target) || !e.code) return;
  e.preventDefault();
  let c = e.code;
  if (P.cmdCtrl && (c === 'MetaLeft' || c === 'MetaRight')) c = 'ControlLeft';
  if (e.metaKey && !MODS.includes(c) && c !== 'ControlLeft') { // Cmd+キーはkeyupが届かないことがあるので一瞬で離す
    if (!pressed.has('ControlLeft')) sendCtrl({ t: 'kd', code: 'ControlLeft' });
    sendCtrl({ t: 'kd', code: c }); sendCtrl({ t: 'ku', code: c });
    return;
  }
  kd(c);
}, true);
window.addEventListener('keyup', (e) => {
  if ($('#stage').hidden || isText(e.target) || !e.code) return;
  e.preventDefault();
  let c = e.code;
  if (P.cmdCtrl && (c === 'MetaLeft' || c === 'MetaRight')) c = 'ControlLeft';
  ku(c);
}, true);
window.addEventListener('blur', releaseAll);

/* ---- 画面上のキーボード ---- */
const L = {
  jis: { Backquote: '半/全', Equal: '^', IntlYen: '¥', BracketLeft: '@', BracketRight: '[', Semicolon: ';', Quote: ':', Backslash: ']', IntlRo: '＼', Minus: '-' },
  us: { Backquote: '`', Equal: '=', IntlYen: '\\', BracketLeft: '[', BracketRight: ']', Semicolon: ';', Quote: "'", Backslash: '\\', IntlRo: '', Minus: '-' },
};
function kdef(c, l, cls = '') { return { c, l, cls }; }
function buildKeys() {
  const lay = L[P.layout] || L.jis, keys = $('#keys'); keys.innerHTML = '';
  const lab = (c, d) => lay[c] !== undefined ? lay[c] : d;
  const rows = [];
  rows.push([kdef('Escape', 'Esc', 'fn'), ...Array.from({ length: 12 }, (_, i) => kdef('F' + (i + 1), 'F' + (i + 1), 'fn')), kdef('Delete', 'Del', 'fn w15'), kdef('Home', 'Home', 'fn'), kdef('End', 'End', 'fn')]);
  rows.push([kdef('Backquote', lab('Backquote', '`')), ...'1234567890'.split('').map((d) => kdef('Digit' + d, d)), kdef('Minus', lab('Minus', '-')), kdef('Equal', lab('Equal', '=')), kdef('IntlYen', lab('IntlYen', '¥')), kdef('Backspace', '⌫', 'w15')]);
  rows.push([kdef('Tab', 'Tab', 'w15'), ...'QWERTYUIOP'.split('').map((d) => kdef('Key' + d, d)), kdef('BracketLeft', lab('BracketLeft', '[')), kdef('BracketRight', lab('BracketRight', ']')), kdef('Enter', 'Enter', 'w15')]);
  rows.push([kdef('CapsLock', 'Caps', 'w15'), ...'ASDFGHJKL'.split('').map((d) => kdef('Key' + d, d)), kdef('Semicolon', lab('Semicolon', ';')), kdef('Quote', lab('Quote', "'")), kdef('Backslash', lab('Backslash', '\\')), kdef('PageUp', 'PgUp', 'fn')]);
  rows.push([kdef('ShiftLeft', 'Shift', 'mod w2'), ...'ZXCVBNM'.split('').map((d) => kdef('Key' + d, d)), kdef('Comma', ','), kdef('Period', '.'), kdef('Slash', '/'), ...(P.layout === 'jis' ? [kdef('IntlRo', lab('IntlRo', '_'))] : []), kdef('ArrowUp', '↑'), kdef('PageDown', 'PgDn', 'fn')]);
  rows.push([kdef('ControlLeft', 'Ctrl', 'mod w15'), kdef('MetaLeft', 'Win', 'mod w15'), kdef('AltLeft', 'Alt', 'mod w15'), kdef('NonConvert', '無変換', 'fn'), kdef('Space', 'Space', 'w6'), kdef('Convert', '変換', 'fn'), kdef('KanaMode', 'かな', 'fn'), kdef('ArrowLeft', '←'), kdef('ArrowDown', '↓'), kdef('ArrowRight', '→')]);
  rows.forEach((r) => {
    const rd = document.createElement('div'); rd.className = 'krow';
    r.forEach((k) => {
      const b = document.createElement('button'); b.className = 'kbtn ' + k.cls; b.textContent = k.l; b.dataset.c = k.c;
      if (k.cls.includes('mod')) b.onclick = () => toggleMod(k.c, b);
      else bindKey(b, k.c);
      rd.appendChild(b);
    });
    keys.appendChild(rd);
  });
}
function toggleMod(c, b) {
  if (latched.has(c)) { latched.delete(c); ku(c); b.classList.remove('latched'); }
  else { latched.add(c); kd(c); b.classList.add('latched'); }
}
function bindKey(b, c) {
  let rep = 0, to = 0;
  const stop = () => { clearTimeout(to); clearInterval(rep); b.classList.remove('down'); };
  b.addEventListener('pointerdown', (e) => {
    e.preventDefault(); b.classList.add('down');
    sendCtrl({ t: 'kd', code: c });
    if (['Backspace', 'Delete', 'ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Space', 'PageUp', 'PageDown'].includes(c)) {
      to = setTimeout(() => { rep = setInterval(() => sendCtrl({ t: 'kd', code: c }), 45); }, 380);
    }
    b.setPointerCapture(e.pointerId);
  });
  const end = () => { stop(); sendCtrl({ t: 'ku', code: c }); releaseLatched(); };
  b.addEventListener('pointerup', end);
  b.addEventListener('pointercancel', end);
}
const SC = [
  ['コピー', ['ControlLeft', 'KeyC']], ['貼り付け', ['ControlLeft', 'KeyV']], ['切り取り', ['ControlLeft', 'KeyX']],
  ['元に戻す', ['ControlLeft', 'KeyZ']], ['やり直し', ['ControlLeft', 'KeyY']], ['全選択', ['ControlLeft', 'KeyA']],
  ['保存', ['ControlLeft', 'KeyS']], ['検索', ['ControlLeft', 'KeyF']], ['Alt+Tab', ['AltLeft', 'Tab'], 700],
  ['タスク管理', ['ControlLeft', 'ShiftLeft', 'Escape']], ['デスクトップ', ['MetaLeft', 'KeyD']], ['画面を切り取り', ['MetaLeft', 'ShiftLeft', 'KeyS']],
  ['Win+Tab', ['MetaLeft', 'Tab'], 500], ['閉じる', ['AltLeft', 'F4']], ['文字種', ['Backquote']],
];
function buildShortcuts() {
  const box = $('#scuts'); box.innerHTML = '';
  SC.forEach(([label, keys, hold]) => {
    const b = document.createElement('button'); b.textContent = label;
    b.onclick = () => {
      keys.forEach((c) => sendCtrl({ t: 'kd', code: c }));
      if (hold) { const last = keys[keys.length - 1]; sendCtrl({ t: 'ku', code: last }); setTimeout(() => keys.slice(0, -1).reverse().forEach((c) => sendCtrl({ t: 'ku', code: c })), hold); }
      else keys.slice().reverse().forEach((c) => sendCtrl({ t: 'ku', code: c }));
      releaseLatched();
    };
    box.appendChild(b);
  });
}
function openKbd(on) {
  const k = $('#kbd'); const show = on === undefined ? k.hidden : on;
  k.hidden = !show; $('#btnKbd').classList.toggle('on', show);
  if (show) { closeSettings(); closeFiles(); buildKeys(); buildShortcuts(); }
}
$('#btnKbd').onclick = () => openKbd();
$('#kbdHide').onclick = () => openKbd(false);
$('#kbdText').onclick = () => { const t = $('#textBar'); t.hidden = !t.hidden; if (!t.hidden) $('#textIn').focus(); };
function sendText() { const i = $('#textIn'); if (!i.value) return; sendCtrl({ t: 'txt', text: i.value }); i.value = ''; releaseLatched(); }
$('#textSend').onclick = sendText;
// iPadのクリップボードをPCに入れて貼り付ける(Ctrl+V)。入力欄に文字があればそれを、なければiPadのクリップボードを使う
$('#clipSend').onclick = async () => {
  const i = $('#textIn'); let t = i.value;
  if (!t && navigator.clipboard && navigator.clipboard.readText) { try { t = await navigator.clipboard.readText(); } catch { } }
  if (!t) { toast('入力欄を長押しして「ペースト」してから、もう一度押してください', 5000); i.focus(); return; }
  sendCtrl({ t: 'clip', text: t, paste: true }); i.value = ''; releaseLatched();
};
$('#textIn').addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); sendText(); } });

/* ================= バー・パネル ================= */
let barTimer = 0;
function showBar() { $('#topbar').classList.remove('hide'); clearTimeout(barTimer); barTimer = setTimeout(hideBarSoon, 4500); }
function hideBarSoon() { if (!$('#settings').hidden) return; $('#topbar').classList.add('hide'); }
$('#tabShow').onclick = showBar;
$('#tabShow').addEventListener('pointerdown', (e) => { e.stopPropagation(); showBar(); });
$('#topbar').addEventListener('pointerdown', () => { clearTimeout(barTimer); barTimer = setTimeout(hideBarSoon, 6000); });
function closeSettings() { $('#settings').hidden = true; $('#btnSet').classList.remove('on'); }
function closePanels() { closeSettings(); openKbd(false); closeFiles(); }
function openSettings() { const s = $('#settings'); if (!s.hidden) { closeSettings(); return; } openKbd(false); closeFiles(); s.hidden = false; $('#btnSet').classList.add('on'); renderSettings(); }
$('#btnSet').onclick = openSettings;
$('#setClose').onclick = closeSettings;
$('#stage').classList.toggle('hidecursor', P.hideCursor);

/* ================= 設定 ================= */
const RES = ['1280x720', '1600x900', '1920x1080', '2560x1440', '3840x2160'];
function ipadRes() { const d = window.devicePixelRatio || 2; return Math.round(Math.max(screen.width, screen.height) * d) + 'x' + Math.round(Math.min(screen.width, screen.height) * d); }
function opts(list, cur) { return list.map(([v, l]) => `<option value="${esc(v)}"${String(v) === String(cur) ? ' selected' : ''}>${esc(l)}</option>`).join(''); }
const tog = (id, on) => `<button class="tog${on ? ' on' : ''}" data-tog="${id}" role="switch" aria-checked="${on}"></button>`;
function renderSettings(keepScroll) {
  const body = $('#setBody'); const st = S.state || { displays: [] }; const top = body.scrollTop;
  if (keepScroll && body.contains(document.activeElement) && /^(INPUT|SELECT)$/.test(document.activeElement.tagName)) return;
  const ipad = ipadRes();
  let html = '';
  html += `<div class="sec">つながっているPC</div>
  <div class="line"><div>${esc(st.host || '-')}${S.hello && S.hello.version ? ' (v' + esc(S.hello.version) + ')' : ''}<small id="statLine"></small></div><button class="mini d" data-act="disc">切断</button></div>`;
  html += `<div class="sec">画質</div>
  <div class="line"><span>フレームレート</span><select data-q="fps">${opts([[30, '30 fps'], [60, '60 fps (おすすめ)'], [90, '90 fps'], [120, '120 fps (実験的)']], st.fps || 60)}</select></div>
  <div class="line"><span>ビットレート<small>大きいほどきれい。Wi-Fiが遅いと乱れます</small></span><select data-q="mbps">${opts([...new Set([3, 5, 8, 10, 15, 20, 30, 40, 80, 120, st.mbps || 15])].sort((x, y) => x - y).map((n) => [n, n + ' Mbps' + (n === 15 ? ' (おすすめ)' : n === 40 ? ' (回線が速いとき)' : '')]), st.mbps || 15)}</select></div>
  <div class="line"><span>最大の解像度<small>下げると軽くなります</small></span><select data-q="maxh">${opts([[0, '元のまま'], [1440, '1440p'], [1080, '1080p'], [720, '720p']], st.maxh || 0)}</select></div>
  <div class="line"><span>互換モード<small>映像が出ないときだけオン</small></span>${tog('baseline', st.baseline)}</div>`;
  html += `<div class="sec">操作</div>
  <div class="line"><span>タッチの操作<small>直接=指を置いた所を操作 / トラックパッド=指で動かす</small></span><select data-p="touchMode">${opts([['direct', '直接'], ['pad', 'トラックパッド']], P.touchMode)}</select></div>
  <div class="line"><span>スクロールの向き</span><select data-p="natural">${opts([['1', '指と同じ向き'], ['0', '逆向き']], P.natural ? '1' : '0')}</select></div>
  <div class="line"><span>カーソルの速さ<small>トラックパッドのとき</small></span><select data-p="sens">${opts([[1, 'ゆっくり'], [1.8, 'ふつう'], [3, '速い'], [5, 'とても速い']], P.sens)}</select></div>
  <div class="line"><span>iPad側のカーソルを隠す<small>マウス使用時</small></span>${tog('hideCursor', P.hideCursor)}</div>
  <div class="line"><span>Cmdキーを Ctrl にする</span>${tog('cmdCtrl', P.cmdCtrl)}</div>
  <div class="line"><span>キーボードの表示</span><select data-p="layout">${opts([['jis', '日本語(JIS)'], ['us', '英語(US)']], P.layout)}</select></div>`;
  html += `<div class="sec">音声</div>
  <div class="line"><span>PCのスピーカーを鳴らさない<small>仮想オーディオデバイス(VB-CABLE)が必要。つないでいる間だけ切り替え、切断で元に戻ります</small></span>${tog('muteHost', st.muteHost)}</div>
  <div class="line"><span>iPadの音量</span><input type="range" min="0" max="1" step="0.05" value="${P.vol}" data-vol></div>
  <div class="line"><span>iPadで音を出す</span>${tog('ipadSound', !P.ipadMute)}</div>`;
  html += `<div class="sec">ディスプレイ</div>`;
  const ds = st.displays || [];
  const primary = ds.find((d) => d.attached && d.primary) || ds.find((d) => d.attached);
  ds.forEach((d, i) => {
    const sizeNow = d.w + 'x' + d.h;
    const sizes = [...new Set([...(d.attached ? [sizeNow] : []), ipad, ...RES])];
    const resOpts = sizes.map((s) => [s, (s === ipad ? 'iPad画面に合わせる ' : '') + s.replace('x', ' × ')]);
    const isCur = d.id === st.cur;
    const side = !d.primary;
    html += `<div class="dcard${isCur ? ' cur' : ''}" data-d="${i}">
      <div class="dhead"><div><b>${esc(d.primary ? 'メイン' : (d.virtual ? '仮想' : '拡張'))} ${esc(d.id.replace(/^\\\\\.\\/, ''))}</b><span class="dtag">${d.attached ? (d.w + '×' + d.h) : '未接続'}</span>${d.virtual ? '<span class="dtag">仮想</span>' : ''}</div>
      ${d.attached ? `<button class="mini${isCur ? '' : ' p'}" data-act="sel" data-i="${i}">${isCur ? '表示中' : 'これを見る'}</button>` : ''}</div>
      <div class="dgrid">
        <div><label>大きさ</label><select data-dres="${i}">${opts(resOpts, d.attached ? sizeNow : '1920x1080')}</select></div>
        ${side ? `<div><label>位置</label><select data-dpos="${i}">${opts([['right', 'メインの右'], ['left', 'メインの左'], ['above', 'メインの上'], ['below', 'メインの下'], ['custom', '座標で指定']], 'right')}</select></div>
        <div class="cx" hidden><label>X</label><input class="num" type="number" data-dx="${i}" value="${d.x}"></div>
        <div class="cx" hidden><label>Y</label><input class="num" type="number" data-dy="${i}" value="${d.y}"></div>` : ''}
      </div>
      <div class="row" style="margin-top:10px;gap:8px">
        ${d.attached ? `<button class="mini p" data-act="apply" data-i="${i}">変更する</button>` : `<button class="mini p" data-act="add" data-i="${i}">追加して使う</button>`}
        ${d.attached && !d.primary ? `<button class="mini d" data-act="rem" data-i="${i}">外す</button>` : ''}
      </div></div>`;
  });
  if (!ds.length) html += '<div class="stat">ディスプレイの情報を待っています…</div>';
  const anyDetached = ds.some((d) => !d.attached);
  html += `<div class="line"><span>ぜんぶ最初の状態に戻す<small>大きさ・位置・追加したディスプレイ</small></span><button class="mini" data-act="reset">デフォルトに戻す</button></div>`;
  if (!ds.some((d) => d.virtual)) html += `<div class="stat">仮想ディスプレイを使うには、PCに「Virtual Display Driver」などを1回インストールします。(README参照)入れると、ここに「未接続」で出て、追加できます。</div>`;
  html += `<div class="sec">電源 (ノートPC)</div>
  <div class="line"><span>フタを閉じても止めない<small>電源につないでいるとき</small></span><button class="mini p" data-act="clam">設定する</button></div>
  <div class="line"><span>フタを閉じるとスリープに戻す</span><button class="mini" data-act="clamoff">元に戻す</button></div>
  <div class="sec">この端末</div>
  <div class="line"><span>このiPadの登録を消す<small>PCの管理画面からも消せます</small></span><button class="mini d" data-act="forget">登録を消す</button></div>`;
  body.innerHTML = html; body.scrollTop = top; updateStats();
}
function updateStats() {
  const l = $('#statLine'); if (!l) return; const s = S.stats || {};
  l.textContent = `${s.fps != null ? s.fps + ' fps' : '-'}  ${s.kbps != null ? (s.kbps / 1000).toFixed(1) + ' Mbps' : ''}  ${S.rtt != null ? S.rtt + ' ms' : ''}  ${s.enc || ''}`;
}
const setBody = $('#setBody');
setBody.addEventListener('change', (e) => {
  const t = e.target, st = S.state || {};
  if (t.dataset.q) {
    const v = Number(t.value); const o = { t: 'q' };
    o[t.dataset.q] = v; sendCtrl(o); toast('画質を変えています…');
  } else if (t.dataset.p) {
    const k = t.dataset.p; P[k] = k === 'natural' ? t.value === '1' : (k === 'sens' ? Number(t.value) : t.value);
    savePrefs();
    if (k === 'touchMode') syncHold();
    if (k === 'layout' && !$('#kbd').hidden) buildKeys();
  } else if (t.dataset.dpos !== undefined) {
    t.closest('.dgrid').querySelectorAll('.cx').forEach((c) => (c.hidden = t.value !== 'custom'));
  } else if (t.dataset.vol !== undefined) { /* range */ }
});
setBody.addEventListener('input', (e) => {
  if (e.target.dataset.vol !== undefined) { P.vol = Number(e.target.value); savePrefs(); ensureAudioCtx(); }
});
setBody.addEventListener('click', (e) => {
  const tg = e.target.closest('[data-tog]');
  if (tg) {
    const id = tg.dataset.tog, on = !tg.classList.contains('on'); tg.classList.toggle('on', on);
    if (id === 'baseline') sendCtrl({ t: 'q', baseline: on });
    else if (id === 'muteHost') sendCtrl({ t: 'mute', on });
    else if (id === 'hideCursor') { P.hideCursor = on; savePrefs(); $('#stage').classList.toggle('hidecursor', on); }
    else if (id === 'cmdCtrl') { P.cmdCtrl = on; savePrefs(); }
    else if (id === 'ipadSound') { P.ipadMute = !on; savePrefs(); ensureAudioCtx(); }
    return;
  }
  const b = e.target.closest('[data-act]'); if (!b) return;
  const st = S.state || { displays: [] }, i = Number(b.dataset.i), d = (st.displays || [])[i];
  const act = b.dataset.act;
  if (act === 'disc') disconnect();
  else if (act === 'sel' && d) sendCtrl({ t: 'sel', id: d.id });
  else if ((act === 'apply' || act === 'add') && d) {
    const card = b.closest('.dcard');
    const [w, h] = card.querySelector('[data-dres]').value.split('x').map(Number);
    const prim = (st.displays || []).find((x) => x.attached && x.primary) || { x: 0, y: 0, w: 1920, h: 1080 };
    let px = d.x, py = d.y;
    if (!d.primary) {
      const pos = (card.querySelector('[data-dpos]') || {}).value || 'right';
      if (pos === 'right') { px = prim.x + prim.w; py = prim.y; }
      else if (pos === 'left') { px = prim.x - w; py = prim.y; }
      else if (pos === 'above') { px = prim.x; py = prim.y - h; }
      else if (pos === 'below') { px = prim.x; py = prim.y + prim.h; }
      else { px = Number(card.querySelector('[data-dx]').value) || 0; py = Number(card.querySelector('[data-dy]').value) || 0; }
      if (act === 'apply' && (card.querySelector('[data-dpos]') || {}).value === 'right' && d.attached && px === prim.x + prim.w && false) { }
    } else { px = d.x; py = d.y; }
    sendCtrl({ t: act === 'add' ? 'dadd' : 'disp', id: d.id, w, h, px, py });
    toast(act === 'add' ? '追加しています…' : '変更しています…');
  }
  else if (act === 'rem' && d) { sendCtrl({ t: 'drem', id: d.id }); toast('外しています…'); }
  else if (act === 'reset') { sendCtrl({ t: 'dreset' }); toast('元に戻しています…'); }
  else if (act === 'clam') sendCtrl({ t: 'power', mode: 'clamshell' });
  else if (act === 'clamoff') sendCtrl({ t: 'power', mode: 'restore' });
  else if (act === 'forget') {
    S.self = null; ls.set('ipr.self', null); disconnect(); renderHosts(); setMsg('登録を消しました。PCの管理画面でも削除できます。');
  }
});

/* ================= ドラッグ固定(トラックパッド用) ================= */
let holding = false;
function setHold(on) {
  if (on === holding) return; holding = on;
  sendCtrl({ t: on ? 'md' : 'mu', x: S.cur.x, y: S.cur.y, b: 0 });
  $('#btnHold').classList.toggle('on', on);
  toast(on ? 'ドラッグ中: 指を動かして、もう一度ボタンで離す' : 'ドラッグを離しました');
}
$('#btnHold').onclick = () => setHold(!holding);
function syncHold() { $('#btnHold').hidden = P.touchMode !== 'pad'; if (P.touchMode !== 'pad') setHold(false); }
syncHold();

/* ================= 全画面 ================= */
const fsEl = () => document.fullscreenElement || document.webkitFullscreenElement;
$('#btnFull').onclick = async () => {
  const el = document.documentElement;
  try {
    if (fsEl()) { (document.exitFullscreen || document.webkitExitFullscreen).call(document); return; }
    const req = el.requestFullscreen || el.webkitRequestFullscreen;
    if (!req) throw new Error('unsupported');
    await req.call(el);
  } catch {
    toast('このSafariでは全画面にできません。共有ボタン →「ホーム画面に追加」から開くと、全画面で使えます', 6000);
  }
};
['fullscreenchange', 'webkitfullscreenchange'].forEach((n) => document.addEventListener(n, () => { $('#btnFull').classList.toggle('on', !!fsEl()); applyView(); }));

/* ================= ファイル転送 ================= */
function closeFiles() { $('#files').hidden = true; $('#btnFile').classList.remove('on'); }
$('#fileClose').onclick = closeFiles;
$('#btnFile').onclick = () => {
  const p = $('#files'); if (!p.hidden) { closeFiles(); return; }
  closeSettings(); openKbd(false); p.hidden = false; $('#btnFile').classList.add('on');
  if (!$('#fList').children.length) fileList('');
};
const fmtSize = (n) => n < 1024 ? n + ' B' : n < 1048576 ? (n / 1024).toFixed(1) + ' KB' : n < 1073741824 ? (n / 1048576).toFixed(1) + ' MB' : (n / 1073741824).toFixed(2) + ' GB';
async function fileList(path) {
  if (!S.ftok) { $('#fPath').textContent = '接続を待っています…'; return; }
  try {
    const r = await api('/api/file/list?t=' + S.ftok + '&path=' + encodeURIComponent(path));
    $('#fPath').textContent = r.path ? r.path : 'PCの主なフォルダ';
    S.fcur = r.path; $('#upDir').textContent = r.up; $('#upSet').hidden = !r.path || r.path === r.up;
    const box = $('#fList'); box.innerHTML = '';
    if (r.path) { const b = document.createElement('button'); b.className = 'frow'; b.innerHTML = '<svg class="ic"><use href="#i-folder"/></svg><span class="fn">一つ上へ</span>'; b.onclick = () => fileList(r.parent); box.appendChild(b); }
    if (!r.entries.length) box.insertAdjacentHTML('beforeend', '<div class="stat">空のフォルダです</div>');
    r.entries.forEach((e) => {
      const b = document.createElement('button'); b.className = 'frow';
      b.innerHTML = `<svg class="ic" style="${e.d ? '' : 'color:var(--sub)'}"><use href="#${e.d ? 'i-folder' : 'i-fit'}"/></svg><span class="fn">${esc(e.n)}${e.d ? '' : '<small>' + fmtSize(e.s) + '</small>'}</span>`;
      b.onclick = () => {
        if (e.d) fileList(e.p);
        else { const a = document.createElement('a'); a.href = '/api/file/get?t=' + S.ftok + '&path=' + encodeURIComponent(e.p); a.download = e.n; document.body.appendChild(a); a.click(); a.remove(); toast('ダウンロードを始めます'); }
      };
      box.appendChild(b);
    });
  } catch (e) { $('#fPath').textContent = e.message; }
}
async function setUpDir(p) {
  try { const r = await api('/api/file/setdir?t=' + S.ftok + '&path=' + encodeURIComponent(p), {}); $('#upDir').textContent = r.up; $('#upSet').hidden = !S.fcur || S.fcur === r.up; toast('保存先を変えました'); }
  catch (e) { toast(e.message, 4000); }
}
$('#upSet').onclick = () => setUpDir(S.fcur);
$('#upReset').onclick = () => setUpDir('');
$('#fileUp').onchange = (ev) => {
  const files = [...ev.target.files]; ev.target.value = '';
  files.forEach((f) => {
    const row = document.createElement('div'); row.className = 'upi'; row.innerHTML = `<span>${esc(f.name)}</span><span>0%</span>`;
    $('#upList').prepend(row);
    if (!S.ftok) { row.className = 'upi err'; row.lastChild.textContent = '未接続'; return; }
    const x = new XMLHttpRequest();
    x.open('POST', '/api/file/up?t=' + S.ftok + '&name=' + encodeURIComponent(f.name));
    x.upload.onprogress = (e) => { if (e.lengthComputable) row.lastChild.textContent = Math.round(e.loaded / e.total * 100) + '%'; };
    x.onload = () => { if (x.status === 200) { row.className = 'upi ok'; row.lastChild.textContent = '送信しました'; toast('PCの「ダウンロード/iPadRemote」に保存しました'); } else { row.className = 'upi err'; row.lastChild.textContent = '失敗'; } };
    x.onerror = () => { row.className = 'upi err'; row.lastChild.textContent = '失敗'; };
    x.send(f);
  });
};

/* ================= 起動 ================= */
buildKeypad();
renderHosts();
pollHello();
helloTimer = setInterval(() => { if (!$('#connect').hidden && $('#pinSheet').hidden) pollHello(); }, 4000);
if ('serviceWorker' in navigator) { /* http では使えないため登録しない */ }
})();
