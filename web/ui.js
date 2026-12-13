'use strict';

const $ = id => document.getElementById(id);
const key = location.hash.slice(1) || sessionStorage.getItem('session');
sessionStorage.setItem('session', key);
history.replaceState(null, '', '/');
const native = window.MaxDevice;

let state = null;
let nativeStatus = null;
let currentTab = 'home';
let edited = false;
let toastTimer = null;

// Send flow state
let sendPeer = null; // { ID, Name, Addr, Mode }
let sendWaitTimer = null;
let sendPendingReqId = null;

// Picker state
let pickCurPath = '';
let pickCurCat = 'all';
let pickItems = [];
let pickSelected = new Map(); // path -> { name, path, size, dir }

// Receive flow state
let qrController, qrTimer, qrActive = false, scanForReceive = false;

function toast(msg) {
  $('notice').textContent = msg;
  $('notice').hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => ($('notice').hidden = true), 5000);
}

async function api(cmd, body = {}, signal) {
  const r = await fetch('/api/' + cmd, {
    signal,
    method: 'POST',
    headers: { Authorization: 'Bearer ' + key, 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  });
  if (!r.ok) throw Error((await r.text()) || 'Request failed');
  return r.json();
}

function run(fn) {
  return async () => {
    try { await fn(); } catch (e) { toast(e.message); }
  };
}

function btn(text, fn, cls = '') {
  const b = document.createElement('button');
  b.textContent = text;
  if (cls) b.className = cls;
  b.onclick = run(fn);
  return b;
}

function fmtSize(bytes) {
  if (!bytes || bytes < 0) return '0 MB';
  if (bytes >= 1e9) return (bytes / 1e9).toFixed(2) + ' GB';
  if (bytes >= 1e6) return (bytes / 1e6).toFixed(1) + ' MB';
  if (bytes >= 1e3) return (bytes / 1e3).toFixed(0) + ' KB';
  return bytes + ' B';
}

function fmtTime(s) {
  s = Math.max(0, Math.round(s));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h) return h + 'h ' + String(m).padStart(2, '0') + 'm';
  if (m) return m + 'm ' + String(sec).padStart(2, '0') + 's';
  return sec + 's';
}

function getNativeStatus() {
  if (!native || typeof native.status !== 'function') return null;
  try {
    nativeStatus = JSON.parse(native.status());
    return nativeStatus;
  } catch (e) {
    return null;
  }
}

window.onNativeStatus = () => {
  getNativeStatus();
  if (!$('setupWizard').hidden) renderSetupStep();
  if (!$('sendFlow').hidden && !$('sendStep1').hidden) renderSendStep1();
  if (!$('receiveFlow').hidden && !$('recvStep1').hidden) renderRecvStep1();
};

let afterTip = null;
function checkRadio(next) {
  afterTip = null;
  $('wifiTip').hidden = true;
  if (!getNativeStatus()?.router || qrActive) return next();
  afterTip = next;
  $('wifiTip').hidden = false;
  $('wifiTip').scrollIntoView({block:'start'});
}
$('openNetwork').onclick = () => native.action('wifi-panel');
$('keepNetwork').onclick = () => {
  const next = afterTip;
  afterTip = null;
  $('wifiTip').hidden = true;
  if (next) next();
};
function hideAllViews() {
  afterTip = null;
  $('wifiTip').hidden = true;
  ['home', 'sendFlow', 'receiveFlow', 'transfers', 'devices', 'settings'].forEach(id => {
    $(id).hidden = true;
  });
}

function tab(t) {
  stopNearby();
  currentTab = t;
  hideAllViews();
  if ($(t)) $(t).hidden = false;
  document.querySelectorAll('#mainNav [data-tab]').forEach(b => {
    b.classList.toggle('active', b.dataset.tab === t);
  });
  if (t === 'settings' && !edited && state) {
    $('devname').value = state.name || '';
    $('share').value = state.share || '';
    $('inbox').value = state.inbox || '';
    $('autoAccept').checked = !!state.autoAccept;
  }
}

document.querySelectorAll('#mainNav [data-tab]').forEach(b => {
  b.onclick = () => tab(b.dataset.tab);
});

$('hdrSettings').onclick = () => tab('settings');
$('goHistory').onclick = () => tab('transfers');

// Theme
function theme(dark) {
  document.documentElement.classList.toggle('dark', dark);
}
theme(localStorage.theme ? localStorage.theme === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches);
$('theme').onclick = () => {
  const dark = !document.documentElement.classList.contains('dark');
  theme(dark);
  localStorage.theme = dark ? 'dark' : 'light';
};

// ================= FIRST-RUN SETUP WIZARD =================
let setupStep = 1;
const SETUP_STEPS = 7;

function needsSetup() {
  if (!state) return false;
  const ns = getNativeStatus();
  if (ns) {
    if (!ns.nearbyGranted) return true;
    if (!ns.allFiles && (!ns.roots || !ns.roots.some(r => r.type === 'saf'))) {
      if (!state.setupDone) return true;
    }
  }
  return !state.setupDone;
}

function openSetup(startAt = 1) {
  setupStep = startAt;
  $('setupWizard').hidden = false;
  $('mainNav').hidden = true;
  hideAllViews();
  renderSetupStep();
}

function closeSetup(markDone) {
  $('setupWizard').hidden = true;
  $('mainNav').hidden = false;
  tab('home');
  if (markDone) {
    api('setup', { SetupDone: true }).then(() => refresh()).catch(() => {});
  }
}

function renderSetupStep() {
  const ns = getNativeStatus();
  if (!native && setupStep > 1 && setupStep < 5) setupStep = 5;
  $('setupStepLabel').textContent = `STEP ${setupStep} OF ${SETUP_STEPS}`;
  const body = $('setupBody');
  body.replaceChildren();
  const act = $('setupAction');
  const skip = $('setupSkip');
  skip.hidden = false;

  if (setupStep === 1) {
    $('setupTitle').textContent = 'Welcome to MAX Share';
    $('setupDesc').textContent = 'Fast, encrypted file and folder sharing between your Android devices and Windows PCs.';
    act.textContent = 'Get started';
    skip.textContent = 'Skip setup';
    skip.onclick = () => closeSetup(true);
    act.onclick = () => { setupStep = native ? 2 : 5; renderSetupStep(); };
  } else if (setupStep === 2) {
    $('setupTitle').textContent = 'Background transfers';
    $('setupDesc').textContent = 'Notification permission keeps large transfers alive when you switch apps or lock your screen.';
    const ok = ns ? ns.notificationsGranted : true;
    body.textContent = ok ? '✓ Notification permission granted.' : 'Tap Allow to enable transfer notifications.';
    act.textContent = ok ? 'Continue' : 'Allow notifications';
    skip.onclick = () => { setupStep = 3; renderSetupStep(); };
    act.onclick = () => {
      if (ok) { setupStep = 3; renderSetupStep(); }
      else native.action('perm-notify');
    };
  } else if (setupStep === 3) {
    $('setupTitle').textContent = 'Nearby devices';
    $('setupDesc').textContent = 'Needed to discover nearby MAX Share phones, tablets, and PCs over Wi-Fi Direct or hotspot.';
    const ok = ns ? ns.nearbyGranted : true;
    body.textContent = ok ? '✓ Nearby-device permission granted.' : 'Tap Allow to scan and connect to nearby devices.';
    act.textContent = ok ? 'Continue' : 'Allow nearby devices';
    skip.onclick = () => { setupStep = 4; renderSetupStep(); };
    act.onclick = () => {
      if (ok) { setupStep = 4; renderSetupStep(); }
      else native.action('perm-nearby');
    };
  } else if (setupStep === 4) {
    $('setupTitle').textContent = 'Storage access';
    $('setupDesc').textContent = 'Allow full storage access to send Photos, Videos, APKs, Documents, and folders directly without copying.';
    const ok = ns && ns.allFiles;
    const hasSaf = ns && ns.roots && ns.roots.some(r => r.type === 'saf');
    body.textContent = ok
      ? '✓ Full storage access enabled.'
      : (hasSaf ? '✓ Folder access enabled via system picker.' : 'Choose Allow full storage access (recommended), or pick a specific folder.');
    const safBtn = btn('Use system folder picker (SAF)', () => native.action('saf-tree'), 'ghost');
    if (!ok) body.append(document.createElement('br'), safBtn);
    act.textContent = (ok || hasSaf) ? 'Continue' : 'Allow full storage access';
    skip.onclick = () => { setupStep = 5; renderSetupStep(); };
    act.onclick = () => {
      if (ok || hasSaf) { setupStep = 5; renderSetupStep(); }
      else native.action('access');
    };
  } else if (setupStep === 5) {
    $('setupTitle').textContent = 'Receive folder';
    $('setupDesc').textContent = 'Received files are saved safely in your MAX Share Received folder.';
    const p = document.createElement('p');
    p.className = 'status-pill';
    p.textContent = 'MAX Share/Received';
    body.append(p);
    if (native) {
      body.append(btn('Choose different receive folder', () => native.action('folder-inbox'), 'ghost'));
    }
    act.textContent = 'Continue';
    skip.onclick = () => { setupStep = native ? 6 : 7; renderSetupStep(); };
    act.onclick = () => { setupStep = native ? 6 : 7; renderSetupStep(); };
  } else if (setupStep === 6) {
    $('setupTitle').textContent = 'Battery optimization';
    $('setupDesc').textContent = 'Recommended if you send or receive multi-gigabyte files in the background so Android does not pause the service.';
    const ok = ns && ns.batteryExempt;
    body.textContent = ok ? '✓ Battery optimization disabled for MAX Share.' : 'Optional: allow background execution without battery throttling.';
    act.textContent = ok ? 'Continue' : 'Allow background running';
    skip.textContent = 'Skip';
    skip.onclick = () => { setupStep = 7; renderSetupStep(); };
    act.onclick = () => {
      if (ok) { setupStep = 7; renderSetupStep(); }
      else native.action('perm-battery');
    };
  } else {
    $('setupTitle').textContent = 'Ready to share';
    $('setupDesc').textContent = 'MAX Share is set up. Tap Send or Receive anytime to transfer at maximum Wi-Fi speed.';
    skip.hidden = true;
    act.textContent = 'Finish';
    act.onclick = () => closeSetup(true);
  }
}

$('goSetup').onclick = () => openSetup(1);

// ================= SEND FLOW =================
function activeDevice() {
  return state?.peers?.[state.activePeer];
}
async function sendConnected() {
  const device = activeDevice();
  if (!device) return startSendFlow();
  stopNearby();
  if (!$('sendWaitingAccept').hidden && sendWaitTimer) return toast('Waiting for the current offer');
  hideAllViews();
  $('sendFlow').hidden = false;
  pickSelected.clear();
  await connectToReceiver(device, true);
}
$('sendMore').onclick = $('sendBackFiles').onclick = run(sendConnected);
function startSendFlow() {
  if (activeDevice()) return sendConnected();
  hideAllViews();
  $('sendFlow').hidden = false;
  sendPeer = null;
  pickSelected.clear();
  renderSendStep1();
}

$('sendBack').onclick = () => {
  stopNearby();
  if (qrActive && !activeDevice() && $('sendStep4').hidden) closeQR().catch(e=>toast(e.message));
  clearInterval(sendWaitTimer);
  sendWaitTimer = null;
  tab('home');
};

function showSendStep(n) {
  ['sendStep1', 'sendStep2', 'sendStep3', 'sendStep4'].forEach((id, idx) => {
    $(id).hidden = idx + 1 !== n;
  });
}

function renderSendStep1() {
  showSendStep(1);
  $('sendStepTitle').textContent = 'Send · Check permissions';
  const ns = getNativeStatus();
  const list = $('sendPermList');
  list.replaceChildren();

  if (!native) {
    // Windows: jump straight to receiver discovery
    showSendStep2();
    return;
  }

  const wifiOk = ns ? ns.wifiEnabled : true;
  const nearbyOk = ns ? ns.nearbyGranted : true;

  const addCheck = (label, ok) => {
    const d = document.createElement('div');
    d.className = 'check-item';
    d.innerHTML = `<span>${label}</span><strong>${ok ? '✓ Ready' : 'Required'}</strong>`;
    list.append(d);
  };
  addCheck('Wi-Fi radio', wifiOk);
  addCheck('Nearby devices permission', nearbyOk);

  $('sendOpenWifi').hidden = wifiOk;
  $('sendGrantNearby').hidden = nearbyOk;
  $('sendStep1Next').disabled = !wifiOk || !nearbyOk;

  if (wifiOk && nearbyOk) {
    showSendStep2();
  }
}

$('sendOpenWifi').onclick = () => native && native.action('wifi-panel');
$('sendGrantNearby').onclick = () => native && native.action('perm-nearby');
$('sendStep1Next').onclick = () => showSendStep2();

let nearbyCode = '';
window.btStatus = msg => {
  $($('receiveFlow').hidden ? 'btNote' : 'btHostNote').textContent = msg;
};
window.btFound = (addr,name) => {
  $('btList').append(btn(name,()=> {
    if (confirm('Pair with '+name+' and grant access to your shared folder?')) native.action('bt-connect:'+addr);
  }));
};
$('findNearby').onclick = () => {
  $('btList').replaceChildren();
  native.action('bt-start:');
};
$('btHost').onclick = () => { if(nearbyCode) native.action('bt-start:'+nearbyCode); };
function stopNearby(){
  if(native)native.action('bt-stop');
  nearbyCode='';
  $('btHost').hidden=true;
  $('btList').replaceChildren();
  $('btNote').textContent=$('btHostNote').textContent='';
}
function showSendStep2() {
  $('findNearby').hidden = !native;
  showSendStep(2);
  $('sendStepTitle').textContent = 'Send · Choose receiver';
  renderReceiverList();
  scanForReceive = false;
  $('sendScanQR').hidden = !native;
  $('sendHost').hidden = !native;
  $('joinError').hidden = true;
  if (native) $('sendHint').textContent = 'Scan the other phone’s QR or show yours. Once connected, either phone can send files.';
  if (!native && state.platform === 'windows') {
    $('sendHint').textContent = 'On your phone, tap Receive → Scan PC QR. Allow the Wi-Fi connection.';
    hostQR(true);
  }
}

$('sendRescan').onclick = run(async () => {
  await refresh();

  renderReceiverList();
});
$('sendScanQR').onclick = () => {
  if (native) checkRadio(() => native.action('scan'));
  else tab('devices');
};
$('sendHost').onclick = () => checkRadio(() => {
  $('sendHint').textContent = 'On the other phone choose Send → Scan QR. Either phone can then send.';
  hostQR(true);
});
$('sendConnectTab').onclick = () => tab('devices');

function renderReceiverList() {
  const host = $('sendReceivers');
  host.replaceChildren();
  const peers = state ? Object.values(state.peers || {}) : [];
  const seen = state ? Object.values(state.seen || {}) : [];

  if (!peers.length && !seen.length) {
    const p = document.createElement('p');
    p.className = 'muted';
    p.textContent = 'No receivers found yet. Open Receive on the other device or tap Scan QR.';
    host.append(p);
    return;
  }

  for (const p of peers) {
    const isNear = seen.some(s => s.Name === p.Name || s.Addr === p.Addr);
    const r = document.createElement('div');
    r.className = 'row';
    const meta = document.createElement('div');
    meta.className = 'meta';
    meta.innerHTML = `<strong>${esc(p.Name)}</strong><small>${isNear ? 'Nearby · Ready' : 'Paired device'}</small>`;
    r.append(meta, btn('Select', () => connectToReceiver(p), 'primary'));
    host.append(r);
  }

  for (const s of seen) {
    if (peers.some(p => p.Name === s.Name)) continue;
    const r = document.createElement('div');
    r.className = 'row';
    const meta = document.createElement('div');
    meta.className = 'meta';
    meta.innerHTML = `<strong>${esc(s.Name)}</strong><small>Unpaired nearby device · Pair via QR first</small>`;
    r.append(meta, btn('Pair', () => tab('devices')));
    host.append(r);
  }

}

async function connectToReceiver(p, direct = false) {
  if (p.ID === state?.activePeer) direct = true;
  if (!direct && qrActive) {
    if (activeDevice()) return toast('Disconnect the current hotspot from Transfers before switching devices.');
    await closeQR();
  }
  if (native) native.action('stop-scan');
  sendPeer = {...p, direct};
  showSendStep(3);
  $('sendStepTitle').textContent = 'Send · Connecting';
  $('sendConnectingTitle').textContent = `Connecting to ${p.Name}…`;
  $('sendConnectingSub').textContent = 'Verifying receiver reachability and secure identity.';
  $('sendSpinner').hidden = false;
  $('sendConnActions').hidden = true;

  try {
    const info = await api('verify', { Peer: p.ID });
    sendPeer = { ...p, direct, Mode: info.mode || 'LAN', Name: info.name || p.Name };
    await openPicker();
  } catch (e) {
    $('sendSpinner').hidden = true;
    $('sendConnectingTitle').textContent = `Could not reach ${p.Name}`;
    $('sendConnectingSub').textContent = e.message + ' — Make sure MAX Share is open in Receive mode on the other device.';
    $('sendConnActions').hidden = false;
  }
}

$('sendRetryConn').onclick = () => sendPeer && connectToReceiver(sendPeer, sendPeer.direct);
$('sendChangeDev').onclick = () => showSendStep2();

// ================= MODERN FILE & FOLDER PICKER =================
async function openPicker() {
  showSendStep(4);
  $('sendStepTitle').textContent = `Send to ${sendPeer ? sendPeer.Name : ''}`;
  $('sendWaitingAccept').hidden = true;
  $('pickSafFiles').hidden = !native;
  pickCurPath = '';
  pickCurCat = 'all';
  document.querySelectorAll('#pickCats button').forEach(b => b.classList.toggle('active', b.dataset.cat === 'all'));
  await loadPicker();
}

async function loadPicker() {
  const sort = $('pickSort').value;
  const query = $('pickSearch').value;
  let data;
  if (native && typeof native.browse === 'function') {
    try {
      data = JSON.parse(native.browse(pickCurPath, pickCurCat, query, sort));
    } catch (e) {
      data = { roots: [], items: [], error: e.message };
    }
  } else {
    data = await api('localfs', { Path: pickCurPath, Action: pickCurCat, Value: query, ID: sort });
  }

  // Populate storage selector
  const sel = $('pickStorage');
  const roots = data.roots || [];
  const sig = JSON.stringify(roots.map(r => r.path));
  if (sel.dataset.sig !== sig) {
    sel.replaceChildren();
    for (const r of roots) {
      const free = r.freeBytes ? ` (${fmtSize(r.freeBytes)} free)` : '';
      sel.add(new Option(r.name + free, r.path));
    }
    sel.dataset.sig = sig;
  }
  if (data.path && roots.some(r => r.path === data.path)) sel.value = data.path;
  if (!pickCurPath && data.path) pickCurPath = data.path;

  $('pickPath').textContent = data.path || '';
  pickItems = data.items || [];

  const list = $('pickList');
  list.replaceChildren();
  if (data.error) {
    const p = document.createElement('p');
    p.className = 'muted';
    p.textContent = data.error;
    list.append(p);
    if (native) {
      list.append(btn('Allow full storage access', () => native.action('access'), 'primary'));
      list.append(btn('Pick with system file picker', () => native.action('saf-files'), 'ghost'));
    }
    return;
  }
  if (!pickItems.length) {
    const p = document.createElement('p');
    p.className = 'muted';
    p.textContent = 'No matching files or folders here.';
    list.append(p);
    return;
  }

  for (const item of pickItems) {
    const rowEl = document.createElement('div');
    rowEl.className = 'row';
    const cb = document.createElement('input');
    cb.type = 'checkbox';
    cb.style.width = 'auto';
    cb.checked = pickSelected.has(item.path);
    cb.onchange = () => {
      if (cb.checked) pickSelected.set(item.path, item);
      else pickSelected.delete(item.path);
      renderSelectedBar();
    };

    const meta = document.createElement('div');
    meta.className = 'meta';
    const icon = item.dir ? '📁 ' : '';
    const sub = item.dir ? 'Folder' : fmtSize(item.size);
    meta.innerHTML = `<strong>${icon}${esc(item.name)}</strong><small>${sub}</small>`;
    if (item.dir) {
      meta.style.cursor = 'pointer';
      meta.onclick = () => {
        pickCurPath = item.path;
        pickCurCat = 'all';
        document.querySelectorAll('#pickCats button').forEach(b => b.classList.toggle('active', b.dataset.cat === 'all'));
        loadPicker();
      };
    } else {
      meta.onclick = () => { cb.checked = !cb.checked; cb.onchange(); };
    }
    rowEl.append(cb, meta);
    if (item.dir) {
      rowEl.append(btn('Open', () => {
        pickCurPath = item.path;
        loadPicker();
      }));
    }
    list.append(rowEl);
  }
  renderSelectedBar();
}

function renderSelectedBar() {
  const bar = $('pickSelectedBar');
  const items = Array.from(pickSelected.values());
  bar.hidden = items.length === 0;
  if (!items.length) return;
  let total = 0;
  for (const it of items) total += it.size || 0;
  $('pickSummary').textContent = `${items.length} item${items.length > 1 ? 's' : ''} selected (${fmtSize(total)})`;
  const chips = $('pickChips');
  chips.replaceChildren();
  for (const it of items.slice(0, 8)) {
    const c = document.createElement('span');
    c.className = 'chip';
    c.textContent = it.name;
    const x = document.createElement('button');
    x.textContent = '×';
    x.onclick = () => {
      pickSelected.delete(it.path);
      loadPicker();
    };
    c.append(x);
    chips.append(c);
  }
  if (items.length > 8) {
    const more = document.createElement('span');
    more.className = 'chip';
    more.textContent = `+${items.length - 8} more`;
    chips.append(more);
  }
}

$('pickStorage').onchange = () => {
  pickCurPath = $('pickStorage').value;
  pickCurCat = 'all';
  loadPicker();
};
$('pickSort').onchange = () => loadPicker();
$('pickSearch').oninput = () => loadPicker();
$('pickUp').onclick = () => {
  if (!pickCurPath || pickCurPath.startsWith('content://') || pickCurPath.startsWith('Category:')) {
    pickCurPath = '';
    loadPicker();
    return;
  }
  const sep = pickCurPath.includes('\\') ? '\\' : '/';
  const parts = pickCurPath.split(sep).filter(Boolean);
  if (parts.length > 1) {
    parts.pop();
    pickCurPath = (pickCurPath.startsWith('/') ? '/' : '') + parts.join(sep);
    if (pickCurPath.endsWith(':')) pickCurPath += '\\';
  }
  loadPicker();
};
document.querySelectorAll('#pickCats button').forEach(b => {
  b.onclick = () => {
    pickCurCat = b.dataset.cat;
    if (pickCurCat !== 'all' && native) pickCurPath = '';
    document.querySelectorAll('#pickCats button').forEach(x => x.classList.toggle('active', x === b));
    loadPicker();
  };
});
$('pickSelectAll').onclick = () => {
  const allSelected = pickItems.length > 0 && pickItems.every(it => pickSelected.has(it.path));
  if (allSelected) {
    for (const it of pickItems) pickSelected.delete(it.path);
  } else {
    for (const it of pickItems) pickSelected.set(it.path, it);
  }
  loadPicker();
};
$('pickSafFiles').onclick = () => native && native.action('saf-files');

window.onFilesPicked = uris => {
  if (!Array.isArray(uris)) return;
  for (const u of uris) {
    pickSelected.set(u, { name: 'Selected file', path: u, size: 0, dir: false });
  }
  renderSelectedBar();
};

$('sendConfirmBtn').onclick = run(async () => {
  if (!sendPeer) throw Error('Select a receiver first');
  if (comparing || state.routeStatus && sendPeer.direct) throw Error('Wait for the direct connection or reconnect.');
  const items = Array.from(pickSelected.values());
  if (!items.length) throw Error('Select at least one file or folder');
  let totalBytes = 0;
  for (const it of items) totalBytes += it.size || 0;

  $('sendWaitingAccept').hidden = false;
  $('pickSelectedBar').hidden = true;

  const action = sendPeer.direct ? 'direct' : 'lan';
  const controller = new AbortController();
  const cancel = () => controller.abort();
  const timeout = setTimeout(cancel, 125000);
  $('sendCancelWait').addEventListener('click', cancel);
  $('sendBack').addEventListener('click', cancel);
  $('sendWaitTitle').textContent = 'Contacting receiver…';
  $('sendWaitSub').textContent = '';
  let res;
  try {
    res = await api('sendBatch', {
      Peer: sendPeer.ID,
      Paths: items.map(it => it.path),
      FileCount: items.length,
      TotalBytes: totalBytes,
      Action: action
    }, controller.signal);
  } catch (e) {
    $('sendWaitingAccept').hidden = true;
    $('pickSelectedBar').hidden = false;
    if (controller.signal.aborted) throw Error('Connection cancelled or timed out');
    throw Error(e.message + (action === 'direct' ? ' Reconnect with a fresh QR.' : ''));
  } finally {
    clearTimeout(timeout);
    $('sendCancelWait').removeEventListener('click', cancel);
    $('sendBack').removeEventListener('click', cancel);
  }
  $('sendWaitTitle').textContent = 'Waiting for receiver to accept…';
  $('sendWaitSub').textContent = 'Ask the receiver to tap Accept.';

  if (res.Status === 'accepted') {
    $('sendWaitingAccept').hidden = true;
    tab('transfers');
    return;
  }
  sendPendingReqId = res.ID;
  clearInterval(sendWaitTimer);
  sendWaitTimer = setInterval(async () => {
    try {
      const st = await api('sendStatus', { Peer: sendPeer.ID, ID: sendPendingReqId });
      if (st.Status === 'accepted') {
        clearInterval(sendWaitTimer);
        $('sendWaitingAccept').hidden = true;
        tab('transfers');
      } else if (st.Status === 'rejected') {
        clearInterval(sendWaitTimer);
        $('sendWaitingAccept').hidden = true;
        $('pickSelectedBar').hidden = false;
        toast('Receiver declined the transfer');
      }
    } catch (e) {
      clearInterval(sendWaitTimer);
      $('sendWaitingAccept').hidden = true;
      $('pickSelectedBar').hidden = false;
      toast(e.message);
    }
  }, 1000);
});

$('sendCancelWait').onclick = () => {
  clearInterval(sendWaitTimer);
  $('sendWaitingAccept').hidden = true;
  $('pickSelectedBar').hidden = false;
};

// ================= RECEIVE FLOW =================
async function closeQR() {
  stopNearby();
  clearTimeout(qrTimer);
  qrController?.abort();
  qrController = null;
  if (qrActive) {
    await api('qrStop');
    if (native) native.action('disconnect-qr');
  }
  qrActive = false;
  if (state) state.activePeer = '';
  $('endDirect').hidden = true;
  $('recvQR').replaceChildren();
  $('pcQR').replaceChildren();
  $('sendMore').hidden = $('sendBackFiles').hidden = true;
  $('recvLan').hidden = false;
  $('scanPC').hidden = !native;
}

function startReceiveFlow() {
  if (activeDevice()) {
    hideAllViews();
    $('receiveFlow').hidden = false;
    receiverView('Connected to '+activeDevice().Name, 'Ready to receive or send on this connection.');
    return;
  }
  hideAllViews();
  $('receiveFlow').hidden = false;
  $('scanPC').hidden = !native;
  $('recvStep1').hidden = false;
  $('recvWaiting').hidden = true;
  renderRecvStep1();
}

function renderRecvStep1() {
  if ($('receiveFlow').hidden) return;
  const ns = getNativeStatus();
  if (native && ns && (!ns.wifiEnabled || !ns.nearbyGranted)) {
    const wifi = !ns.wifiEnabled;
    $('recvPermList').replaceChildren(btn(wifi ? 'Turn on Wi-Fi' : 'Allow nearby devices',
      () => native.action(wifi ? 'wifi-panel' : 'perm-nearby'), 'primary'));
    $('recvStartBtn').hidden = false;
    $('recvStartBtn').textContent = 'Check again';
    return;
  }
  $('recvPermList').replaceChildren();
  $('receiveCheck').textContent='Ready to create a 5 GHz hotspot.';
  $('recvStartBtn').hidden=true;
  checkRadio(() => hostQR(false));
}

function receiverView(title, hint) {
  $('recvStep1').hidden = true;
  $('recvWaiting').hidden = false;
  $('recvTitle').textContent = title;
  $('recvInstructions').textContent = hint;
  $('recvModeBadge').textContent = state?.name || 'MAX Share';
  $('recvQR').replaceChildren();
  $('sendBackFiles').hidden = !activeDevice();
  $('restartQR').hidden = true;
}

function showQR(target, image) {
  const img = new Image();
  img.src = image;
  img.alt = 'Private pairing QR';
  $(target).replaceChildren(img);
}

async function hostQR(sending) {
  if (!sending) receiverView('Starting hotspot…', 'Keep MAX Share open.');
  const target = sending ? 'pcQR' : 'recvQR';
  let ctrl;
  try {
    if (qrActive) await closeQR();
    ctrl = qrController = new AbortController();
    qrActive = true;
    $('endDirect').hidden = false;
    $(target).textContent = 'Preparing connection…';
    const v = await api('qrHost', {}, ctrl.signal);
    if (ctrl.signal.aborted) return;
    if (!sending) receiverView('Ready to receive', 'On the sending phone tap Send → Scan receiver QR. Scan only with a device you trust. Expires in 3 minutes.');
    showQR(target, v.image);
    if(native && !sending){
      nearbyCode=v.code;
      $('btHost').hidden=false;
      $('recvInstructions').textContent='Tap Allow nearby pairing, then choose Find nearby phones on the sender. Or scan this private QR within 3 minutes.';
    }
    const check = async () => {
      if (ctrl.signal.aborted) return;
      try {
        const {peer} = await api('qrStatus', {}, ctrl.signal);
        if (!peer) { qrTimer = setTimeout(check, 1000); return; }
        stopNearby();
        $(target).replaceChildren();
        await refresh();
        if (ctrl.signal.aborted) return;
        if (sending) await connectToReceiver(state.peers[peer] || {ID:peer,Name:'phone'}, true);
        else receiverView('Connected to '+(activeDevice()?.Name || 'device'), 'Either device can send files. No second scan needed.');
      } catch(e) { fail(e); }
    };
    qrTimer = setTimeout(check, 1000);
  } catch(e) { fail(e); }
  function fail(e) {
    if (ctrl?.signal.aborted) return;
    stopNearby();
    if (sending) $(target).replaceChildren(e.message,btn('Retry',()=>hostQR(true)));
    else {
      receiverView('Hotspot unavailable', e.message);
      $('restartQR').hidden = false;
    }
  }
}

$('recvStartBtn').onclick = renderRecvStep1;
$('restartQR').onclick = renderRecvStep1;
$('endDirect').onclick = run(closeQR);
$('recvBack').onclick = run(async()=>{if (!activeDevice()) await closeQR();tab('home');});
$('scanPC').onclick = run(async()=>{
  afterTip=null; $('wifiTip').hidden=true;
  await closeQR();
  scanForReceive = true;
  receiverView('Scan QR', 'Open Send on the other device and show its QR.');
  native.action('scan');
});
$('recvLan').onclick = run(async()=>{
  afterTip=null; $('wifiTip').hidden=true;
  await closeQR();
  receiverView('LAN', 'Connect both devices to the same network and scan this QR.');
  showQR('recvQR', (await api('invite')).image);
});
$('goSend').onclick = startSendFlow;
$('goReceive').onclick = startReceiveFlow;

// ================= STATE REFRESH & TRANSFERS =================
function renderIncoming(pending) {
  const banner = $('incomingBanner');
  const list = $('incomingList');
  banner.hidden = !pending || !pending.length;
  if (!pending || !pending.length) return;
  list.replaceChildren();
  for (const pt of pending) {
    const r = document.createElement('div');
    r.className = 'row';
    const meta = document.createElement('div');
    meta.className = 'meta';
    meta.innerHTML = `<strong>${esc(pt.PeerName || 'Trusted device')} wants to send ${pt.FileCount} item(s)</strong><small>Total size: ${fmtSize(pt.TotalBytes)} · Mode: ${esc(pt.Mode || 'LAN')}</small>`;
    const acc = btn('Accept', async () => {
      await api('incoming', { ID: pt.ID, Action: 'accept' });
      await refresh();
      tab('transfers');
    }, 'primary');
    const rej = btn('Reject', async () => {
      await api('incoming', { ID: pt.ID, Action: 'reject' });
      await refresh();
    }, 'danger');
    r.append(meta, acc, rej);
    list.append(r);
  }
}

function renderJobs(jobs) {
  const host = $('jobs');
  host.replaceChildren();
  let activeCount = 0;
  if (!jobs || !jobs.length) {
    host.textContent = 'No transfers yet. Tap Send or Receive from Home.';
    $('activeBadge').hidden = true;
    return;
  }

  for (const j of jobs) {
    if (['Queued', 'Reconnecting', 'Transferring', 'Waiting for receiver'].includes(j.State)) {
      activeCount++;
    }
    const card = document.createElement('div');
    card.className = 'row';

    const pct = j.Total > 0 ? Math.min(100, Math.round((j.Bytes / j.Total) * 100)) : (j.State === 'Complete' ? 100 : 0);
    const speedMB = (j.Speed || 0) / 1e6;
    const speedMbps = speedMB * 8;
    const eta = j.State === 'Transferring' && j.Speed > 0 && j.Total > j.Bytes
      ? ` · ${fmtTime((j.Total - j.Bytes) / j.Speed)} left`
      : '';
    const ver = j.Verified ? ' · ✓ SHA-256 Verified' : '';
    const mode = j.Mode ? ` · ${esc(j.Mode)}` : '';

    const meta = document.createElement('div');
    meta.className = 'meta';
    meta.innerHTML = `<strong>${j.Outgoing ? '↑ ' : '↓ '}${esc(j.Path)} (${pct}%)</strong>`
      + `<small>${esc(j.State)} · ${fmtSize(j.Bytes)} / ${fmtSize(j.Total)} · ${speedMB.toFixed(1)} MB/s (${speedMbps.toFixed(1)} Mbps)${j.State === 'Transferring' ? ' · ~2s avg' : ''}${eta}${mode}${ver}</small>`
      + (j.Detail ? `<small>${esc(j.Detail)}</small>` : '');

    const controls = [];
    if (['Queued', 'Reconnecting', 'Transferring'].includes(j.State)) {
      controls.push(btn('Pause', () => api(j.Outgoing ? 'outControl' : 'control', { ID: j.ID, Action: 'pause' })));
      controls.push(btn('Cancel', () => api(j.Outgoing ? 'outControl' : 'control', { ID: j.ID, Action: 'cancel' }), 'danger'));
    } else if (['Paused', 'Failed'].includes(j.State)) {
      controls.push(btn('Resume', () => api(j.Outgoing ? 'outControl' : 'control', { ID: j.ID, Action: 'resume' }), 'primary'));
      controls.push(btn('Cancel', () => api(j.Outgoing ? 'outControl' : 'control', { ID: j.ID, Action: 'cancel' }), 'danger'));
    }

    const pr = document.createElement('progress');
    pr.max = j.Total || 1;
    pr.value = j.State === 'Complete' ? pr.max : j.Bytes;

    const diag = document.createElement('details');
    diag.style.width = '100%';
    diag.innerHTML = `<summary class="muted" style="font-size:12px;cursor:pointer">Details &amp; Diagnostics</summary><small class="muted">Saved to: ${j.Outgoing ? 'Remote device' : 'MAX Share/Received'} ${j.Dest ? '(' + esc(j.Dest) + ')' : ''}</small>`;

    const stats = j.Turbo;
    if (stats && (stats.Streams || stats.Retries)) {
      const line = document.createElement('small');
      line.textContent = 'Fixed workers · ' + stats.Streams + ' · Retries ' + stats.Retries +
        ' · Slowest 1 MiB read ' + stats.ReadMS + ' ms · Peak write ' + stats.WriteMS + ' ms · ' +
        (stats.BlockedPct == null ? '' : 'Write queue wait ' + stats.BlockedPct + '% of reader time · ') +
        (stats.Hint || 'Sampling…');
      line.style.display = 'block';
      diag.append(line);
      diag.open = j.State === 'Transferring' || j.State === 'Reconnecting';
    }
    if(linkData && j.Peer===linkData.peer && j.State==='Transferring'){
      const timing=document.createElement('small');
      timing.textContent='Sender · '+((j.Outgoing?linkData.local:linkData.remote).Sender || 'sampling');
      timing.style.display='block';
      diag.append(timing);
    }
    card.append(meta, ...controls, pr, diag);
    host.append(card);
  }

  $('activeBadge').textContent = activeCount;
  $('activeBadge').hidden = activeCount === 0;
}

function options(sel, values) {
  const prior = sel.value;
  const sig = JSON.stringify(values);
  if (sel.dataset.sig === sig) return;
  sel.replaceChildren();
  for (const [v, n] of values) sel.add(new Option(n, v));
  if (values.some(([v]) => v === prior)) sel.value = prior;
  sel.dataset.sig = sig;
}

async function refresh() {
  state = await api('state');
  if (native && typeof native.radio === 'function') {
    const info = native.radio();
    for (const id of ['liveRadio','testRadio']) {
      $(id).hidden = false;
      $(id).textContent = info;
    }
  }
  const device = activeDevice();
  $('routeAlert').hidden = !state.routeStatus;
  $('routeAlert').textContent=state.routeStatus||'';
  if(!storageInit){$('smooth').checked=!!state.writeback;$('reserve').checked=!!state.preallocate;storageInit=true;}
  if(device && native?.capabilities) updateLink(device);
  else {linkData=null; $('otherRadio').textContent=state.routeStatus || (device?state.activeRoute:'');if(!device)attempted='';}
  if (device) qrActive = true;
  $('endDirect').hidden = !qrActive;
  $('sendMore').hidden = $('sendBackFiles').hidden = !device;
  $('sendMore').textContent = $('sendBackFiles').textContent = 'Send to '+(device?.Name || 'device');
  $('recvBack').textContent = device ? '← Home' : '← Cancel';
  $('scanPC').hidden = !native || !!device;
  $('recvLan').hidden = !!device;
  $('homeDeviceName').textContent = state.name || 'MAX Share';
  const netReady = state.ips && state.ips.length > 0;
  $('homeNetStatus').textContent = netReady ? 'Wi-Fi / Network Ready' : 'Waiting for Wi-Fi connection';
  if (device) $('homeNetStatus').textContent = device.Name + ' · ' + state.activeRoute;
  $('hdrStatus').textContent = device ? 'Connected' : netReady ? 'Network ready' : 'Offline';
  $('advIps').textContent = (state.ips || []).join(' · ') || 'None';

  const peers = Object.values(state.peers || {});
  options($('benchPeer'), peers.length ? peers.map(p => [p.ID, p.Name]) : [['', 'No paired devices']]);

  if (device && $('benchPeer').dataset.selectedPeer !== device.ID) {
    $('benchPeer').value = device.ID;
    $('benchPeer').dataset.selectedPeer = device.ID;
  }
  if (!device) delete $('benchPeer').dataset.selectedPeer;
  $('seen').replaceChildren();
  const near = Object.values(state.seen || {});
  for (const p of near) {
    const r = document.createElement('div');
    r.className = 'row';
    r.innerHTML = `<div class="meta"><strong>${esc(p.Name)}</strong><small>Nearby on LAN</small></div>`;
    $('seen').append(r);
  }
  if (!near.length) $('seen').textContent = 'Listening for nearby MAX Share devices…';

  $('trusted').replaceChildren();
  for (const p of peers) {
    const r = document.createElement('div');
    r.className = 'row';
    const meta = document.createElement('div');
    meta.className = 'meta';
    meta.innerHTML = `<strong>${esc(p.Name)}</strong><small>Trusted device</small>`;
    r.append(meta, btn('Forget', async () => {
      if (confirm('Remove trust for ' + p.Name + '?')) {
        await api('forget', { Peer: p.ID });
        await refresh();
      }
    }, 'danger'));
    $('trusted').append(r);
  }
  if (!peers.length) $('trusted').textContent = 'No paired devices yet.';

  renderIncoming(state.pending);
  renderJobs(state.jobs);

  if (needsSetup() && $('setupWizard').hidden && currentTab === 'home' && $('sendFlow').hidden && $('receiveFlow').hidden) {
    openSetup(1);
  }
}

// Devices / Pairing
$('invite').onclick = run(async () => {
  const v = await api('invite', { Value: '' });
  const img = new Image();
  img.alt = 'Pairing QR code';
  img.src = v.image;
  const c = document.createElement('input');
  c.readOnly = true;
  c.value = v.code;
  c.onclick = () => c.select();
  $('inv').replaceChildren(img, c, btn('Copy code', async () => {
    await navigator.clipboard.writeText(c.value);
    toast('Pairing code copied');
  }));
});

$('pair').onclick = run(async () => {
  const name = await api('pair', { Value: $('code').value });
  $('code').value = '';
  await refresh();
  toast('Paired with ' + name);
});

window.scanned = async text => {
  if (text.startsWith('maxshare:direct:')) {
    stopNearby();
    if (!native) { toast('Scan the PC QR using your phone.'); return; }
    const receiving = scanForReceive && !$('receiveFlow').hidden;
    try {
      if (qrActive) await closeQR();
      if (receiving) receiverView('Connecting…', 'Approve the Wi-Fi connection.');
      else {
        hideAllViews();
        $('sendFlow').hidden = false;
        showSendStep(3);
        $('sendConnectingTitle').textContent = 'Joining hotspot…';
        $('sendConnectingSub').textContent = 'Approve the Wi-Fi connection.';
        $('sendSpinner').hidden = false;
        $('sendConnActions').hidden = true;
      }
      const ctrl = qrController = new AbortController();
      qrActive = true;
      $('endDirect').hidden = false;
      const p = await api('qrJoin', {Value:text},ctrl.signal);
      if (ctrl.signal.aborted) return;
      await refresh();
      if (ctrl.signal.aborted) return;
      if (receiving) receiverView('Connected to '+p.Name, 'Waiting for files.');
      else await connectToReceiver(p,true);
    } catch(e) {
      if (e.name === 'AbortError') return;
      if (receiving) receiverView('Scan again', e.message);
      else {
        showSendStep2();
        $('joinError').hidden = false;
        $('joinError').textContent = e.message + ' Try Show my QR instead and scan from the other phone.';
      }
      toast(e.message);
    }
    return;
  }
  $('code').value = text;
  tab('devices');
  toast('QR read. Tap Connect to pair.');
};

// Settings
for (const id of ['devname', 'share', 'inbox']) $(id).oninput = () => (edited = true);
$('save').onclick = run(async () => {
  await api('settings', {
    Name: $('devname').value,
    Share: $('share').value,
    Inbox: $('inbox').value,
    AutoAccept: $('autoAccept').checked
  });
  edited = false;
  await refresh();
  toast('Settings saved');
});

for (const id of ['storage', 'network']) {
  $(id).onclick = run(async () => {
    $('bench').textContent = 'Measuring…';
    try {
      const r = await api(id, { Peer: $('benchPeer').value });
      $('bench').textContent = `${id} · ${r.toFixed(2)} MB/s (${(r * 8).toFixed(1)} Mbps)`;
    } catch (e) {
      $('bench').textContent = e.message;
    }
  });
}

if (native) {
  $('android').hidden = false;
  $('latency').checked = !!getNativeStatus()?.latency;
  $('latency').onchange = () => native.action($('latency').checked ? 'latency-on' : 'latency-off');
  $('wifiSettings').onclick = () => native.action('wifi-panel');
  $('scan').hidden = false;
  $('folder-inbox').hidden = false;
  for (const id of ['access', 'boot', 'folder-share', 'folder-inbox', 'scan']) {
    $(id).onclick = () => native.action(id);
  }
  $('safTreeBtn').onclick = () => native.action('saf-tree');
} else {
  $('winFirewallBox').hidden = false;
  $('checkFirewall').onclick = run(async () => {
    const fw = await api('firewall', {});
    $('firewallNote').textContent = fw.note;
  });
}

$('quit').onclick = run(async () => {
  if (!confirm('Stop MAX Share background service?')) return;
  if (native) { native.action('stop'); return; }
  await fetch('/exit', { method: 'POST', headers: { Authorization: 'Bearer ' + key } });
  document.body.textContent = 'MAX Share stopped. You can close this window.';
});

window.folderChosen = (field, path) => {
  $(field).value = path;
  edited = true;
  toast('Tap Save settings to apply this folder');
};

function esc(s) {
  return String(s || '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

let linkData, linkBusy=false, storageInit=false, comparing=false, attempted='';
$('strict').checked=getNativeStatus()?.strict!==false;
$('strict').onchange=()=>native.action($('strict').checked?'strict-on':'strict-off');
$('smooth').onchange=$('reserve').onchange=run(()=>api('storageAB',{Action:$('smooth').checked?'on':'off',Value:$('reserve').checked?'on':'off'}));
$('role').value=localStorage.hostRole||'auto';
$('role').onchange=()=>{localStorage.hostRole=$('role').value;};
const linkRequest=(p,Action='')=>api('link',{Peer:p.ID,Action,Value:JSON.stringify({...JSON.parse(native.capabilities()),Role:$('role').value,Radio:native.radio()})});
function idleLink(){
 return !state.pending?.length&&!state.jobs.some(j=>['Transferring','Queued','Reconnecting','Waiting for receiver'].includes(j.State))&&$('sendWaitingAccept').hidden;
}
async function updateLink(p){
 if(linkBusy||comparing)return;
 linkBusy=true;
 try{
  const d=await linkRequest(p);
  if(state.activePeer!==p.ID)return;
  linkData={...d,peer:p.ID};
  const {local:l,remote:r,scores:c}=d;
  const fmt=n=>n?n.toFixed(2)+' MB/s':'untested';
  const caps=v=>v.Model+' · bands '+(v.Five?'5 GHz ':'')+(v.Six?'6 GHz ':'')+(v.AX?'Wi-Fi 6':'')+' · AP support unavailable (API)';
  $('roleInfo').textContent='Selected host · '+(d.here?'this phone':p.Name)+' · TCP here '+fmt(c.Here)+' / there '+fmt(c.There)+' · '+caps(l)+' / '+caps(r);
  $('otherRadio').textContent=state.activeRoute+' · Peer · '+(r.Radio||'waiting for radio data');
  if(state.initialHost&&r.Model&&attempted!==p.ID&&idleLink()){
   attempted=p.ID;
   if(!d.here)await switchHost(p);
  }
 }catch(e){linkData=null;$('otherRadio').textContent='Peer telemetry unavailable · '+e.message;}
 finally{linkBusy=false;}
}
async function switchHost(p){
 if(!idleLink())throw Error('Finish pending transfers first');
 $('phase').textContent='Switching host…';
 await api('reverse',{Peer:p.ID});
 toast('Changing host. Approve the Wi-Fi connection.');
 $('phase').textContent='Approve Wi-Fi and wait for reconnection.';
}
$('applyRole').onclick=run(async()=>{
 const p=activeDevice();if(!p)throw Error('Pair first');
 const d=await linkRequest(p);
 if(d.here!==d.local.Host)await switchHost(p);else toast('Selected host already active');
});
$('calibrate').onclick=run(async()=>{
 const p=activeDevice();
 if(!p||!linkData?.remote.Model||!idleLink())throw Error('Connect two idle Android phones first');
 comparing=true;
 $('applyRole').disabled=$('calibrate').disabled=true;
 try{
  $('phase').textContent='Testing first host…';
  const a=await linkRequest(p,'calibrate');
  await switchHost(p);
  for(let i=0;i<120;i++){
   await new Promise(resolve=>setTimeout(resolve,1000));
   if(state.activePeer!==p.ID||state.initialHost||state.routeStatus)continue;
   let d;try{d=await linkRequest(p);}catch{continue}
   if(d.local.Host===a.local.Host)continue;
   $('phase').textContent='Testing second host…';
   const b=await linkRequest(p,'calibrate');
   $('phase').textContent='TCP · first '+a.local.Score.toFixed(2)+' / second '+b.local.Score.toFixed(2)+' MB/s. Faster host · '+(b.scores.Here>b.scores.There?'this phone':p.Name)+'. Use Apply host to switch.';
   return;
  }
  throw Error('Host switch timed out. Reconnect and retry.');
 }catch(e){$('phase').textContent=e.message;}
 finally{comparing=false;$('applyRole').disabled=$('calibrate').disabled=false;}
});

async function poll() {
  try { await refresh(); } catch (e) { toast(e.message); }
  setTimeout(poll, 1500);
}
poll();

let layerRun;
$('layers').onclick = run(async () => {
  if (layerRun) return layerRun.abort();
  const Peer = $('benchPeer').value;
  if (!Peer) throw Error('Pair a device first');
  const TotalBytes = Number($('sampleSize').value) * 1048576;
  const output = $('layerResults');
  output.replaceChildren();
  const ctrl = layerRun = new AbortController();
  $('layers').textContent = 'Stop tests';
  const controls = ['sampleSize','benchPeer','storage','network'];
  controls.forEach(id => $(id).disabled = true);
  try {
    for (const [Action,label] of [['raw','TCP memory'],['tls','TLS memory'],['disk','TLS + write + sync'],['hash','TLS + disk + SHA-256 verification']]) {
      const row = document.createElement('p');
      output.append(row);
      const start = Date.now();
      const tick = () => row.textContent = label + ' · ' + Math.floor((Date.now()-start)/1000) + ' s elapsed';
      tick();
      const clock = setInterval(tick,1000);
      try {
        const speed = await api('layer',{Peer,Action,TotalBytes},ctrl.signal);
        row.textContent = label + ' · ' + speed.toFixed(2) + ' MB/s · ' + (speed*8).toFixed(1) + ' Mbps';
      } catch (e) {
        row.textContent = label + ' · ' + (ctrl.signal.aborted ? 'Stopped' : e.message);
        break;
      } finally { clearInterval(clock); }
    }
  } finally {
    controls.forEach(id => $(id).disabled = false);
    $('layers').textContent = 'Run four tests';
    layerRun = null;
  }
});
