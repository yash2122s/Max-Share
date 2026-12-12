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
let recvActive = false;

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
  if (!$('sendStep1').hidden) renderSendStep1();
  if (!$('recvStep1').hidden) renderRecvStep1();
};

function hideAllViews() {
  ['home', 'sendFlow', 'receiveFlow', 'transfers', 'devices', 'settings'].forEach(id => {
    $(id).hidden = true;
  });
}

function tab(t) {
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
function startSendFlow() {
  hideAllViews();
  $('sendFlow').hidden = false;
  sendPeer = null;
  pickSelected.clear();
  renderSendStep1();
}

$('sendBack').onclick = () => {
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

let directPeersCache = [];
window.onDirectPeers = arr => {
  directPeersCache = Array.isArray(arr) ? arr : [];
  if (!$('sendStep2').hidden) renderReceiverList();
};

function showSendStep2() {
  showSendStep(2);
  $('sendStepTitle').textContent = 'Send · Choose receiver';
  renderReceiverList();
  if (native) native.action('scan-direct');
}

$('sendRescan').onclick = run(async () => {
  await refresh();
  if (native) native.action('scan-direct');
  renderReceiverList();
});
$('sendScanQR').onclick = () => {
  if (native) native.action('scan');
  else tab('devices');
};
$('sendConnectTab').onclick = () => tab('devices');

function renderReceiverList() {
  const host = $('sendReceivers');
  host.replaceChildren();
  const peers = state ? Object.values(state.peers || {}) : [];
  const seen = state ? Object.values(state.seen || {}) : [];

  if (!peers.length && !seen.length && !directPeersCache.length) {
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

  for (const d of directPeersCache) {
    const r = document.createElement('div');
    r.className = 'row';
    const meta = document.createElement('div');
    meta.className = 'meta';
    meta.innerHTML = `<strong>${esc(d.name || 'Wi-Fi Direct device')}</strong><small>Wi-Fi Direct peer</small>`;
    r.append(meta, btn('Connect', () => {
      if (native) native.action('join-direct:' + d.mac);
      toast('Connecting via Wi-Fi Direct…');
    }));
    host.append(r);
  }
}

async function connectToReceiver(p) {
  if (native) native.action('stop-scan');
  sendPeer = p;
  showSendStep(3);
  $('sendStepTitle').textContent = 'Send · Connecting';
  $('sendConnectingTitle').textContent = `Connecting to ${p.Name}…`;
  $('sendConnectingSub').textContent = 'Verifying receiver reachability and secure identity.';
  $('sendSpinner').hidden = false;
  $('sendConnActions').hidden = true;

  try {
    const info = await api('verify', { Peer: p.ID });
    const route = $('sendRoute');
    // Standalone receivers already own a group. Never start a second one.
    const auto = (info.mode || 'LAN') === 'LAN' &&
      ((state.platform === 'android' && ['windows', 'android'].includes(info.platform)) ||
       (state.platform === 'windows' && info.platform === 'android'));
    route.value = auto ? 'hotspot' : 'lan';
    route.options[0].disabled = !auto;
    sendPeer = { ...p, Mode: info.mode || 'LAN', Name: info.name || p.Name };
    openPicker();
  } catch (e) {
    $('sendSpinner').hidden = true;
    $('sendConnectingTitle').textContent = `Could not reach ${p.Name}`;
    $('sendConnectingSub').textContent = e.message + ' — Make sure MAX Share is open in Receive mode on the other device.';
    $('sendConnActions').hidden = false;
  }
}

$('sendRetryConn').onclick = () => sendPeer && connectToReceiver(sendPeer);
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
  const items = Array.from(pickSelected.values());
  if (!items.length) throw Error('Select at least one file or folder');
  let totalBytes = 0;
  for (const it of items) totalBytes += it.size || 0;

  $('sendWaitingAccept').hidden = false;
  $('pickSelectedBar').hidden = true;

  const action = $('sendRoute').value;
  const controller = new AbortController();
  const cancel = () => controller.abort();
  const timeout = setTimeout(cancel, 125000);
  $('sendCancelWait').addEventListener('click', cancel);
  $('sendBack').addEventListener('click', cancel);
  $('sendWaitTitle').textContent = action === 'hotspot' ? 'Connecting to hotspot…' : 'Contacting receiver…';
  $('sendWaitSub').textContent = action === 'hotspot' ? 'Approve the Wi-Fi prompt on your phone.' : '';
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
    throw Error(e.message + (action === 'hotspot' ? ' Retry or choose Current network.' : ''));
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
function startReceiveFlow() {
  hideAllViews();
  $('receiveFlow').hidden = false;
  $('recvStep1').hidden = false;
  $('recvWaiting').hidden = true;
  renderRecvStep1();
}

function renderRecvStep1() {
  const ns = getNativeStatus();
  const list = $('recvPermList');
  list.replaceChildren();
  if (!native) {
    $('recvStep1').hidden = true;
    enterRecvWaiting({ mode: 'LAN', band: 'Existing Wi-Fi / Ethernet', ssid: '', pass: '' });
    return;
  }
  const notifyOk = ns ? ns.notificationsGranted : true;
  const nearbyOk = ns ? ns.nearbyGranted : true;
  const addRow = (lbl, ok, act) => {
    const d = document.createElement('div');
    d.className = 'check-item';
    const s = document.createElement('span');
    s.textContent = lbl;
    d.append(s);
    if (ok) {
      const st = document.createElement('strong');
      st.textContent = '✓ Ready';
      d.append(st);
    } else {
      d.append(btn('Allow', () => native.action(act), 'primary'));
    }
    list.append(d);
  };
  addRow('Notifications (background transfer)', notifyOk, 'perm-notify');
  addRow('Nearby Wi-Fi devices', nearbyOk, 'perm-nearby');
}

$('recvAuto').onclick = () => {
  enterRecvWaiting({ mode: 'LAN', auto: true });
};

$('recvStartBtn').onclick = () => {
  $('recvStep1').hidden = true;
  $('recvWaiting').hidden = false;
  $('recvModeBadge').textContent = 'Starting receiver connection…';
  if (native) {
    native.action('receive-start');
  } else {
    enterRecvWaiting({ mode: 'LAN', band: 'Wi-Fi / Ethernet', ssid: '', pass: '' });
  }
};

window.onReceiveReady = info => {
  enterRecvWaiting(info);
};

async function enterRecvWaiting(info) {
  recvActive = true;
  $('recvStep1').hidden = true;
  $('recvWaiting').hidden = false;
  const modeLabel = info.mode || 'LAN';
  $('recvModeBadge').textContent = info.auto ? 'Waiting for automatic hotspot setup' : modeLabel;
  $('recvDeviceLabel').textContent = state ? state.name : 'MAX Share';
  $('recvInstructions').textContent = info.error
    ? `Using existing Wi-Fi (${info.error}). Scan QR from the sender device.`
    : 'Ask the sender to select this device or scan the QR code below.';

  api('netmode', { Mode: modeLabel }).catch(() => {});

  const ns = getNativeStatus();
  if (ns && ns.roots && ns.roots.length) {
    $('recvFreeSpace').textContent = `Available space: ${fmtSize(ns.roots[0].freeBytes)}`;
  } else {
    $('recvFreeSpace').textContent = '';
  }

  try {
    const inv = await api('invite', { Value: '' });
    const img = new Image();
    img.src = inv.image;
    img.alt = 'Receiver QR code';
    $('recvQR').replaceChildren(img);
  } catch (e) {
    $('recvQR').textContent = e.message;
  }
}

function stopReceive() {
  recvActive = false;
  if (native) native.action('receive-stop');
  api('netmode', { Mode: 'LAN' }).catch(() => {});
  tab('home');
}

$('recvBack').onclick = stopReceive;
$('recvStopBtn').onclick = stopReceive;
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
  $('homeDeviceName').textContent = state.name || 'MAX Share';
  const netReady = state.ips && state.ips.length > 0;
  $('homeNetStatus').textContent = netReady ? 'Wi-Fi / Network Ready' : 'Waiting for Wi-Fi connection';
  $('hdrStatus').textContent = netReady ? 'Connected' : 'Offline';
  $('advIps').textContent = (state.ips || []).join(' · ') || 'None';

  const peers = Object.values(state.peers || {});
  options($('benchPeer'), peers.length ? peers.map(p => [p.ID, p.Name]) : [['', 'No paired devices']]);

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

window.scanned = text => {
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

async function poll() {
  try { await refresh(); } catch (e) { toast(e.message); }
  setTimeout(poll, 1500);
}
poll();
