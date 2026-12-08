/* ==============================================================================
   MAXNET PORT 5000 STANDALONE FILE EXPLORER
   ============================================================================== */

var DATA;
const PARAMS = Object.fromEntries(new URLSearchParams(window.location.search).entries());
const MAX_UPLOAD_CONCURRENCY = 1;
const selectedItems = new Set();

const ICONS = {
  folder: '<svg viewBox="0 0 24 24"><path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/></svg>',
  video: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="3"/><polygon points="10 8 16 12 10 16 10 8"/></svg>',
  audio: '<svg viewBox="0 0 24 24"><path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/></svg>',
  image: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/></svg>',
  apk: '<svg viewBox="0 0 24 24"><rect x="5" y="2" width="14" height="20" rx="3"/><path d="M12 18h.01"/><path d="M9 9h6"/><path d="M12 6v6"/></svg>',
  arc: '<svg viewBox="0 0 24 24"><path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/></svg>',
  disk: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="3"/></svg>',
  pdf: '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><path d="M8 13h8"/><path d="M8 17h5"/></svg>',
  sheet: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="2"/><line x1="3" y1="9" x2="21" y2="9"/><line x1="3" y1="15" x2="21" y2="15"/><line x1="9" y1="3" x2="9" y2="21"/></svg>',
  doc: '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="8" y1="13" x2="16" y2="13"/><line x1="8" y1="17" x2="13" y2="17"/></svg>',
  code: '<svg viewBox="0 0 24 24"><polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/></svg>',
  file: '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>',
  back: '<svg viewBox="0 0 24 24"><polyline points="15 18 9 12 15 6"/></svg>',
  download: '<svg viewBox="0 0 24 24"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>',
  hash: '<svg viewBox="0 0 24 24"><line x1="4" y1="9" x2="20" y2="9"/><line x1="4" y1="15" x2="20" y2="15"/><line x1="10" y1="3" x2="8" y2="21"/><line x1="16" y1="3" x2="14" y2="21"/></svg>',
  edit: '<svg viewBox="0 0 24 24"><path d="M12 20h9"/><path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"/></svg>',
  tag: '<svg viewBox="0 0 24 24"><path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/><path d="m15 5 4 4"/></svg>',
  extLink: '<svg viewBox="0 0 24 24"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" y1="14" x2="21" y2="3"/></svg>',
  share: '<svg viewBox="0 0 24 24"><circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><line x1="8.59" y1="13.51" x2="15.42" y2="17.49"/><line x1="15.41" y1="6.51" x2="8.59" y2="10.49"/></svg>',
  restore: '<svg viewBox="0 0 24 24"><polyline points="1 4 1 10 7 10"/><path d="M3.51 15a9 9 0 1 0 2.13-9.36L1 10"/></svg>',
  trash: '<svg viewBox="0 0 24 24"><polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>',
  grid: '<svg viewBox="0 0 24 24"><rect width="7" height="7" x="3" y="3" rx="1.5"/><rect width="7" height="7" x="14" y="3" rx="1.5"/><rect width="7" height="7" x="14" y="14" rx="1.5"/><rect width="7" height="7" x="3" y="14" rx="1.5"/></svg>',
  list: '<svg viewBox="0 0 24 24"><line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><line x1="3" y1="6" x2="3.01" y2="6"/><line x1="3" y1="12" x2="3.01" y2="12"/><line x1="3" y1="18" x2="3.01" y2="18"/></svg>'
};

const EXT_CATEGORY_MAP = {
  video: new Set(['mp4', 'mkv', 'webm', 'mov', 'avi', 'm4v', 'ts', '3gp', 'flv']),
  audio: new Set(['mp3', 'wav', 'ogg', 'm4a', 'flac', 'aac', 'opus', 'wma']),
  image: new Set(['png', 'jpg', 'jpeg', 'webp', 'gif', 'svg', 'bmp', 'avif', 'ico', 'heic']),
  apk: new Set(['apk', 'xapk', 'apks', 'aab', 'exe', 'msi', 'deb', 'ipk']),
  arc: new Set(['zip', 'tar', 'gz', 'tgz', 'xz', 'bz2', '7z', 'rar', 'zst']),
  disk: new Set(['iso', 'img', 'bin', 'rom', 'dmg']),
  pdf: new Set(['pdf']),
  sheet: new Set(['csv', 'xls', 'xlsx', 'ods', 'tsv']),
  doc: new Set(['doc', 'docx', 'odt', 'rtf', 'txt', 'md', 'log']),
  code: new Set(['html', 'htm', 'css', 'js', 'mjs', 'ts', 'jsx', 'tsx', 'json', 'xml', 'yaml', 'yml', 'sh', 'bash', 'py', 'go', 'c', 'h', 'cpp', 'rs', 'conf', 'ini', 'env', 'sql', 'toml', 'cfg'])
};

let catFilter = 'all';
let viewMode = (function () {
  try { return localStorage.getItem('dufs_view_mode') || 'list'; } catch (e) { return 'list'; }
})();

let uploadQueue = [];
let uploadSessionItems = [];
let uploadItemSeq = 0;
let uploadEmaBps = 0;
let uploadBatchStartMs = 0;
let uploadActive = false;
let uploadCancelled = false;
let activeUploadXhr = null;
const createdDirsCache = new Set();
let modalConfirmCb = null;
let modalCancelCb = null;
let pickerState = { mode: 'copy', items: [], path: '' };
let cachedInfo = null;
let lastClickedIdx = -1;
let visibleOrderedRels = [];
let imagePreviewState = { list: [], index: -1 };

let filesSessionToken = (function () {
  try { return sessionStorage.getItem('maxnet_files_token') || ''; } catch (e) { return ''; }
})();
let sortKey = (function () {
  try { return localStorage.getItem('dufs_sort_key') || 'name'; } catch (e) { return 'name'; }
})();
let sortDir = (function () {
  try { return localStorage.getItem('dufs_sort_dir') || 'asc'; } catch (e) { return 'asc'; }
})();

function setFilesSessionToken(tok) {
  filesSessionToken = String(tok || '').trim();
  try {
    if (filesSessionToken) sessionStorage.setItem('maxnet_files_token', filesSessionToken);
    else sessionStorage.removeItem('maxnet_files_token');
  } catch (e) {}
}

function wsdHeaders(extra) {
  const hdrs = Object.assign({}, extra || {});
  if (filesSessionToken) hdrs['X-Files-Token'] = filesSessionToken;
  return hdrs;
}

function escapeHtml(s) {
  return String(s == null ? '' : s)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function decodeBase64(b64) {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return new TextDecoder().decode(bytes);
}

function baseUrl() {
  return window.location.href.split(/[?#]/)[0];
}

function wsdBaseUrl() {
  return window.location.protocol + '//' + window.location.hostname + ':7682';
}

function getRelDir() {
  if (!DATA) return '';
  const prefix = String(DATA.uri_prefix || '/');
  const href = String(DATA.href || '/');
  let sub = href.startsWith(prefix) ? href.slice(prefix.length) : href;
  try { sub = decodeURIComponent(sub); } catch (e) {}
  return sub.replace(/^\/+|\/+$/g, '');
}

function joinRel(base, name) {
  const b = String(base || '').replace(/^\/+|\/+$/g, '');
  const n = String(name || '').replace(/^\/+|\/+$/g, '');
  if (!b) return n;
  if (!n) return b;
  return b + '/' + n;
}

function itemUrlForRel(relPath, isDir) {
  const prefix = String(DATA?.uri_prefix || '/').replace(/\/+$/, '');
  const enc = String(relPath || '').split('/').filter(Boolean).map(encodeURIComponent).join('/');
  return window.location.origin + prefix + '/' + enc + (isDir && enc ? '/' : '');
}

function itemUrlInCurrent(name, isDir) {
  return itemUrlForRel(joinRel(getRelDir(), name), isDir);
}

function getDownloadUrl(relPath) {
  if (filesSessionToken || (cachedInfo && cachedInfo.has_auth === false)) {
    const ftParam = filesSessionToken ? ('&ft=' + encodeURIComponent(filesSessionToken)) : '';
    return wsdBaseUrl() + '/files/stream?path=' + encodeURIComponent(relPath) + '&dl=1' + ftParam;
  }
  return itemUrlForRel(relPath, false);
}

function triggerFastDownload(relPath) {
  const url = getDownloadUrl(relPath);
  const a = document.createElement('a');
  a.href = url;
  a.download = String(relPath || '').split('/').pop() || 'download';
  a.rel = 'noopener noreferrer';
  document.body.appendChild(a);
  a.click();
  setTimeout(() => a.remove(), 250);
}

function fmtSpeed(bps) {
  const v = Number(bps) || 0;
  if (v <= 0) return 'Starting...';
  if (v < 1024 * 1024) return (v / 1024).toFixed(0) + ' KB/s';
  return (v / (1024 * 1024)).toFixed(1) + ' MB/s';
}

function fmtEta(sec) {
  const s = Math.max(0, Math.round(Number(sec) || 0));
  if (s <= 0) return '';
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60);
  const remS = s % 60;
  if (m < 60) return m + 'm ' + (remS > 0 ? (remS + 's') : '');
  const h = Math.floor(m / 60);
  return h + 'h ' + (m % 60) + 'm';
}

function fmtBytes(bytes) {
  const n = Number(bytes) || 0;
  if (n < 1024) return n + ' B';
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
  if (n < 1024 * 1024 * 1024) return (n / (1024 * 1024)).toFixed(2) + ' MB';
  return (n / (1024 * 1024 * 1024)).toFixed(2) + ' GB';
}

function fmtDate(ms) {
  if (!ms) return '';
  try {
    const d = new Date(Number(ms));
    if (isNaN(d.getTime())) return '';
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) + ' ' +
      d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
  } catch (e) {
    return '';
  }
}

function getExtName(name) {
  const s = String(name || '');
  const idx = s.lastIndexOf('.');
  return (idx > 0 && idx < s.length - 1) ? s.slice(idx + 1).toLowerCase() : '';
}

function getFileCategory(name, isDir) {
  if (isDir) return 'dir';
  const ext = getExtName(name);
  for (const [cat, set] of Object.entries(EXT_CATEGORY_MAP)) {
    if (set.has(ext)) return cat;
  }
  return 'file';
}

function matchesCategoryFilter(item) {
  if (catFilter === 'all') return true;
  const isDir = String(item.path_type || '').toLowerCase().includes('dir');
  const cat = getFileCategory(item.name, isDir);
  if (catFilter === 'arc') return cat === 'arc' || cat === 'disk';
  if (catFilter === 'doc') return cat === 'doc' || cat === 'pdf' || cat === 'sheet' || cat === 'code';
  return cat === catFilter;
}

function copyTextSafe(text, okMsg) {
  const s = String(text || '');
  if (!s) return;
  if (navigator.clipboard && window.isSecureContext) {
    navigator.clipboard.writeText(s).then(() => showToast(okMsg || 'Copied')).catch(() => fallbackCopyStr(s, okMsg));
    return;
  }
  fallbackCopyStr(s, okMsg);
}

function fallbackCopyStr(s, okMsg) {
  try {
    const ta = document.createElement('textarea');
    ta.value = s;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    document.execCommand('copy');
    ta.remove();
    showToast(okMsg || 'Copied');
  } catch (e) {
    showToast('Copy failed', 'error');
  }
}

function isTextExt(name) {
  return /\.(txt|log|conf|sh|md|csv|ini|ya?ml|json|js|ts|css|html?|xml)$/i.test(String(name || ''));
}

function isNewTabDocExt(name) {
  return /\.(txt|log|conf|sh|md|csv|ini|ya?ml|json|js|ts|css|html?|xml|pdf|svg)$/i.test(String(name || ''));
}

function isImageExt(name) {
  return /\.(png|jpe?g|gif|webp|svg|bmp)$/i.test(String(name || ''));
}

function isMediaExt(name) {
  return /\.(mp4|m4v|mkv|webm|mov|3gp|mp3|wav|ogg|m4a|aac|flac)$/i.test(String(name || ''));
}

function isVideoExt(name) {
  return /\.(mp4|m4v|mkv|webm|mov|3gp)$/i.test(String(name || ''));
}

let toastTimer = null;
let modalSeq = 0;
function showToast(msg, type) {
  const el = document.getElementById('dufsToast');
  if (!el) return;
  el.textContent = msg;
  el.classList.remove('hidden', 'is-error');
  if (type === 'error') el.classList.add('is-error');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.add('hidden'), 3200);
}

function openModal(opts) {
  const overlay = document.getElementById('dufsModalOverlay');
  const titleEl = document.getElementById('dufsModalTitle');
  const descEl = document.getElementById('dufsModalDesc');
  const bodyEl = document.getElementById('dufsModalBody');
  const cancelBtn = document.getElementById('dufsModalCancelBtn');
  const saveBtn = document.getElementById('dufsModalSaveBtn');
  if (!overlay) return;

  imagePreviewState = { list: [], index: -1 };
  overlay.dataset.seq = String(++modalSeq);
  titleEl.textContent = opts.title || 'MAXNET';
  descEl.textContent = opts.desc || '';
  bodyEl.innerHTML = opts.html || '';

  cancelBtn.classList.toggle('hidden', !!opts.hideCancel);
  cancelBtn.textContent = opts.cancelLabel || 'Cancel';
  saveBtn.textContent = opts.saveLabel || 'Confirm';
  saveBtn.className = 'dufs-btn ' + (opts.danger ? 'dufs-btn-danger' : 'dufs-btn-primary') + (opts.hideSave ? ' hidden' : '');
  modalConfirmCb = typeof opts.onSave === 'function' ? opts.onSave : null;
  modalCancelCb = typeof opts.onCancel === 'function' ? opts.onCancel : null;

  overlay.classList.remove('hidden');
  bodyEl.querySelectorAll('input').forEach(inp => {
    inp.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        saveBtn?.click();
      }
    });
  });
  const firstInp = bodyEl.querySelector('input, textarea');
  if (firstInp) {
    setTimeout(() => {
      firstInp.focus();
      if (firstInp.select && firstInp.tagName === 'INPUT') firstInp.select();
    }, 30);
  }
}

function closeModal(fromSave) {
  const media = document.getElementById('dufsModalMediaPlayer');
  if (media) {
    try { media.pause(); } catch (e) {}
    try { media.removeAttribute('src'); media.load(); } catch (e) {}
  }
  const cbCancel = modalCancelCb;
  modalConfirmCb = null;
  modalCancelCb = null;
  imagePreviewState = { list: [], index: -1 };
  const overlay = document.getElementById('dufsModalOverlay');
  if (overlay) overlay.classList.add('hidden');
  if (!fromSave && cbCancel) {
    try { cbCancel(); } catch (e) {}
  }
}

function promptFilesUnlockModal() {
  return new Promise((resolve) => {
    let settled = false;
    const settle = (ok) => {
      if (settled) return;
      settled = true;
      resolve(!!ok);
    };
    const defaultUser = (DATA && DATA.user) ? String(DATA.user) : 'maxnet';
    openModal({
      title: 'Unlock Storage Tools',
      desc: 'Confirm storage credentials for Storage Info, ZIP archives, and folder Copy.',
      saveLabel: 'Unlock',
      cancelLabel: 'Cancel',
      html: `
        <div style="display:flex;flex-direction:column;gap:10px;">
          <div>
            <label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:5px;">Username</label>
            <input id="dufsUnlockUser" class="dufs-input" value="${escapeHtml(defaultUser)}" autocomplete="username" style="font-family:var(--font-mono);">
          </div>
          <div>
            <label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:5px;">Password</label>
            <input id="dufsUnlockPass" type="password" class="dufs-input" placeholder="Enter storage password" autocomplete="current-password" style="font-family:var(--font-mono);">
          </div>
          <div id="dufsUnlockErr" style="font-size:11.5px;color:#ef4444;min-height:16px;"></div>
        </div>
      `,
      onCancel: () => settle(false),
      onSave: async () => {
        const u = (document.getElementById('dufsUnlockUser')?.value || '').trim();
        const p = document.getElementById('dufsUnlockPass')?.value || '';
        const errEl = document.getElementById('dufsUnlockErr');
        if (!u || !p) {
          if (errEl) errEl.textContent = 'Username and password are required';
          return false;
        }
        try {
          const res = await fetch(wsdBaseUrl() + '/files/session', {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username: u, password: p })
          });
          const d = await res.json().catch(() => ({}));
          if (!res.ok || d.status !== 'ok') {
            if (errEl) errEl.textContent = d.message || ('Unlock failed (' + res.status + ')');
            return false;
          }
          if (d.token) setFilesSessionToken(d.token);
          showToast('Storage tools unlocked');
          fetchStorageInfoQuiet();
          settle(true);
          return true;
        } catch (e) {
          if (errEl) errEl.textContent = e.message || 'Connection error';
          return false;
        }
      }
    });
  });
}

async function wsdFetch(endpoint, opts) {
  const o = Object.assign({}, opts || {});
  const silent = !!o.silent;
  delete o.silent;
  const run = () => fetch(wsdBaseUrl() + endpoint, Object.assign({}, o, {
    credentials: 'include',
    headers: wsdHeaders(o.headers)
  }));
  let res = await run();
  if (res.status === 401 && !silent) {
    const unlocked = await promptFilesUnlockModal();
    if (unlocked) res = await run();
  }
  return res;
}

document.addEventListener('DOMContentLoaded', async () => {
  const dataEl = document.getElementById('index-data');
  if (!dataEl) return;
  try {
    DATA = JSON.parse(decodeBase64(dataEl.innerHTML.trim()));
  } catch (e) {
    showToast('Unable to parse storage index data', 'error');
    return;
  }

  document.getElementById('dufsModalCloseBtn')?.addEventListener('click', () => closeModal(false));
  document.getElementById('dufsModalCancelBtn')?.addEventListener('click', () => closeModal(false));
  document.getElementById('dufsModalOverlay')?.addEventListener('click', (e) => {
    if (e.target && e.target.id === 'dufsModalOverlay') closeModal(false);
  });
  document.getElementById('dufsModalSaveBtn')?.addEventListener('click', async () => {
    const ov = document.getElementById('dufsModalOverlay');
    const seqBefore = ov ? (ov.dataset.seq || '') : '';
    if (modalConfirmCb) {
      const keep = await modalConfirmCb();
      if (keep === false) return;
    }
    if (!ov || ov.dataset.seq === seqBefore) {
      closeModal(true);
    }
  });

  document.addEventListener('keydown', (e) => {
    const overlay = document.getElementById('dufsModalOverlay');
    const modalOpen = overlay && !overlay.classList.contains('hidden');
    if (e.key === 'Escape') {
      if (modalOpen) {
        closeModal(false);
      } else if (selectedItems.size > 0) {
        clearSelection();
      }
      return;
    }
    if (modalOpen && imagePreviewState.list.length > 1) {
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        stepImagePreview(-1);
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        stepImagePreview(1);
      }
    }
  });

  setupAuthUi();

  if (DATA.kind === 'Index') {
    document.title = 'MAXNET | File Manager';
    document.getElementById('dufsIndexPage')?.classList.remove('hidden');
    setupIndexUi();
  } else {
    document.title = 'MAXNET | ' + (decodeURIComponent(DATA.href || '').split('/').filter(Boolean).pop() || 'File');
    document.getElementById('dufsEditorPage')?.classList.remove('hidden');
    await setupStandaloneEditorUi();
  }
});

function setupAuthUi() {
  const $login = document.querySelector('.login-btn');
  const $logout = document.querySelector('.logout-btn');
  const $uname = document.querySelector('.user-name');
  if (!DATA.auth) return;
  if (DATA.user) {
    $logout?.classList.remove('hidden');
    if ($uname) $uname.textContent = DATA.user;
    $logout?.addEventListener('click', () => {
      try {
        fetch(wsdBaseUrl() + '/files/session', {
          method: 'DELETE',
          credentials: 'include',
          headers: wsdHeaders()
        }).catch(() => {});
      } catch (e) {}
      setFilesSessionToken('');
      const xhr = new XMLHttpRequest();
      xhr.open('LOGOUT', baseUrl(), true, DATA.user);
      xhr.onload = () => { window.location.href = baseUrl(); };
      xhr.send();
    });
  } else {
    $login?.classList.remove('hidden');
    $login?.addEventListener('click', async () => {
      try {
        await fetch(baseUrl() + '?login', { method: 'CHECKAUTH' });
      } catch (e) {}
      window.location.reload();
    });
  }
}

function setupIndexUi() {
  const relDir = getRelDir();
  const folderName = relDir ? relDir.split('/').pop() : 'File Manager';
  const titleEl = document.getElementById('dufsFolderTitle');
  if (titleEl) titleEl.textContent = PARAMS.q ? ('Search: ' + PARAMS.q) : (relDir ? folderName : 'File Manager');

  const hdrBack = document.getElementById('dufsHeaderBackBtn');
  if (hdrBack && (relDir || PARAMS.q)) {
    hdrBack.classList.remove('hidden');
    hdrBack.onclick = () => {
      if (PARAMS.q) {
        window.location.href = baseUrl();
      } else {
        const upRel = relDir.split('/').slice(0, -1).join('/');
        window.location.href = upRel ? itemUrlForRel(upRel, true) : (DATA.uri_prefix || '/');
      }
    };
  }

  const canUp = !!DATA.allow_upload;
  const canDel = !!DATA.allow_delete;
  document.getElementById('dufsBtnUpload')?.classList.toggle('hidden', !canUp);
  document.getElementById('dufsBtnUploadFolder')?.classList.toggle('hidden', !canUp);
  document.getElementById('dufsBtnNewFolder')?.classList.toggle('hidden', !canUp);
  document.getElementById('dufsBtnNewFile')?.classList.toggle('hidden', !canUp);

  document.getElementById('dufsBtnUpload')?.addEventListener('click', () => {
    document.getElementById('dufsUploadInput')?.click();
  });
  document.getElementById('dufsBtnUploadFolder')?.addEventListener('click', () => {
    document.getElementById('dufsUploadFolderInput')?.click();
  });
  document.getElementById('dufsUploadInput')?.addEventListener('change', (e) => {
    const files = e.target?.files;
    if (files && files.length > 0) queueUploads(Array.from(files));
    e.target.value = '';
  });
  document.getElementById('dufsUploadFolderInput')?.addEventListener('change', (e) => {
    const files = e.target?.files;
    if (files && files.length > 0) queueUploads(Array.from(files));
    e.target.value = '';
  });
  document.getElementById('dufsUploadCancelBtn')?.addEventListener('click', cancelUploads);

  document.querySelectorAll('#dufsSortBar .dufs-sort-pill').forEach(btn => {
    btn.addEventListener('click', () => {
      const nextKey = btn.getAttribute('data-sort') || 'name';
      if (sortKey === nextKey) {
        sortDir = sortDir === 'asc' ? 'desc' : 'asc';
      } else {
        sortKey = nextKey;
        sortDir = nextKey === 'name' ? 'asc' : 'desc';
      }
      try {
        localStorage.setItem('dufs_sort_key', sortKey);
        localStorage.setItem('dufs_sort_dir', sortDir);
      } catch (e) {}
      renderSortBarUi();
      renderFileList();
      updateSelectionBar();
    });
  });
  renderSortBarUi();

  const viewToggleBtn = document.getElementById('dufsViewToggle');
  const syncViewToggleBtn = () => {
    if (!viewToggleBtn) return;
    viewToggleBtn.innerHTML = viewMode === 'grid' ? ICONS.list : ICONS.grid;
    viewToggleBtn.title = viewMode === 'grid' ? 'Switch to List View' : 'Switch to Grid View';
  };
  syncViewToggleBtn();
  viewToggleBtn?.addEventListener('click', () => {
    viewMode = viewMode === 'grid' ? 'list' : 'grid';
    try { localStorage.setItem('dufs_view_mode', viewMode); } catch (e) {}
    syncViewToggleBtn();
    renderFileList();
  });

  document.querySelectorAll('#dufsCatBar .dufs-cat-chip').forEach(btn => {
    btn.addEventListener('click', () => {
      catFilter = btn.getAttribute('data-cat') || 'all';
      document.querySelectorAll('#dufsCatBar .dufs-cat-chip').forEach(b => {
        b.classList.toggle('is-active', b === btn);
      });
      renderFileList();
      updateSelectionBar();
    });
  });

  if (canUp) bindDropZone();

  document.getElementById('dufsBtnNewFolder')?.addEventListener('click', promptNewFolder);
  document.getElementById('dufsBtnNewFile')?.addEventListener('click', promptNewFile);
  document.getElementById('dufsBtnSelectAll')?.addEventListener('click', toggleSelectAll);
  document.getElementById('dufsBtnRefresh')?.addEventListener('click', reloadCurrentListing);
  document.getElementById('dufsBtnInfo')?.addEventListener('click', openStorageInfoModal);
  document.getElementById('dufsTopUnlockBtn')?.addEventListener('click', () => { promptFilesUnlockModal(); });
  document.getElementById('dufsBtnShares')?.addEventListener('click', openSharesManagerModal);
  document.getElementById('dufsBtnTrash')?.addEventListener('click', openTrashBinModal);

  document.getElementById('dufsSelClearBtn')?.addEventListener('click', clearSelection);
  document.getElementById('dufsSelZipBtn')?.addEventListener('click', downloadSelectedZip);
  document.getElementById('dufsSelCopyBtn')?.addEventListener('click', () => promptBulkTransfer('copy'));
  document.getElementById('dufsSelMoveBtn')?.addEventListener('click', () => promptBulkTransfer('move'));
  document.getElementById('dufsSelDeleteBtn')?.addEventListener('click', promptDeleteSelected);

  if (DATA.allow_search) {
    const form = document.getElementById('dufsSearchForm');
    const inp = document.getElementById('search');
    const clr = document.getElementById('dufsClearSearchBtn');
    form?.classList.remove('hidden');
    if (PARAMS.q && inp) {
      inp.value = PARAMS.q;
      clr?.classList.remove('hidden');
    }
    form?.addEventListener('submit', (e) => {
      e.preventDefault();
      const qVal = (inp?.value || '').trim();
      window.location.href = qVal ? (baseUrl() + '?q=' + encodeURIComponent(qVal)) : baseUrl();
    });
    clr?.addEventListener('click', () => {
      if (inp) inp.value = '';
      window.location.href = baseUrl();
    });
  }

  window.dufsRefreshList = reloadCurrentListing;
  renderBreadcrumbs();
  renderFileList();
  updateSelectionBar();
  fetchStorageInfoQuiet();
}

async function fetchStorageInfoQuiet() {
  try {
    const res = await wsdFetch('/files/info', { silent: true });
    const capStrip = document.getElementById('dufsTopStorageBanner');
    const capDev = document.getElementById('dufsTopCapDev');
    const capSummary = document.getElementById('dufsTopCapSummary');
    const capPctEl = document.getElementById('dufsTopCapPct');
    const capUnlockBtn = document.getElementById('dufsTopUnlockBtn');
    const capTrack = document.getElementById('dufsTopCapTrack');
    const capFill = document.getElementById('dufsTopCapFill');

    if (res.status === 401) {
      if (capStrip) {
        capStrip.classList.remove('hidden');
        if (capDev) {
          capDev.textContent = 'STORAGE TOOLS';
          capDev.classList.remove('is-sys');
        }
        if (capSummary) capSummary.textContent = 'Unlock to view live disk usage bar, Recycle Bin & public sharing';
        if (capPctEl) capPctEl.classList.add('hidden');
        if (capTrack) capTrack.classList.add('hidden');
        if (capUnlockBtn) capUnlockBtn.classList.remove('hidden');
      }
      return;
    }
    if (!res.ok) return;
    const d = await res.json();
    if (d && d.status === 'ok') {
      cachedInfo = d;
      const badge = document.getElementById('dufsStorageStatusBadge');
      const sub = document.getElementById('dufsHeaderSubtitle');
      if (badge) badge.textContent = d.total_space && d.total_space !== '--' ? (d.total_space + ' • ' + (d.free_space || '--') + ' FREE') : 'ONLINE';
      if (sub && d.mount_path) sub.textContent = (d.fs_type ? d.fs_type + ' • ' : '') + d.mount_path;
      const rootCrumb = document.getElementById('dufsRootCrumb');
      if (rootCrumb && d.mount_path) {
        rootCrumb.textContent = d.mount_path === '/' ? 'root (/)' : (d.mount_path.split('/').filter(Boolean).pop() || 'storage');
      }

      if (capStrip && capFill) {
        capStrip.classList.remove('hidden');
        if (capPctEl) capPctEl.classList.remove('hidden');
        if (capTrack) capTrack.classList.remove('hidden');
        if (capUnlockBtn) capUnlockBtn.classList.add('hidden');
        const usedStr = d.used_space && d.used_space !== '--' ? d.used_space : fmtBytes(d.used_bytes || 0);
        const freeStr = d.free_space && d.free_space !== '--' ? d.free_space : fmtBytes(d.avail_bytes || 0);
        const totalStr = d.total_space && d.total_space !== '--' ? d.total_space : fmtBytes(d.total_bytes || 0);
        const pct = Math.max(0, Math.min(100, Number(d.used_pct_num) || parseInt(d.used_pct, 10) || 0));
        if (capDev) {
          capDev.textContent = d.is_root_path ? 'ROUTER ROOT (/)' : (d.is_system_path ? 'SYSTEM FOLDER' : (d.fs_type ? d.fs_type + ' DRIVE' : 'USB STORAGE'));
          capDev.classList.toggle('is-sys', !!d.is_system_path);
        }
        if (capSummary) capSummary.textContent = usedStr + ' used • ' + freeStr + ' free of ' + totalStr;
        if (capPctEl) capPctEl.textContent = pct + '%';
        capFill.classList.toggle('is-warn', pct >= 75 && pct < 90);
        capFill.classList.toggle('is-crit', pct >= 90);
        requestAnimationFrame(() => { capFill.style.width = pct + '%'; });
      }

      const warnBanner = document.getElementById('dufsSysWarnBanner');
      const warnText = document.getElementById('dufsSysWarnText');
      if (warnBanner) {
        warnBanner.classList.toggle('hidden', !d.is_system_path);
        if (d.is_system_path && warnText) {
          warnText.textContent = d.is_root_path
            ? 'Warning: Router Root (/) is shared. Editing or deleting system files can break your router — Read-Only mode is strongly recommended.'
            : ('Viewing router folder (' + (d.mount_path || '/tmp') + '). Modifying active router files may affect stability — Read-Only mode is recommended.');
        }
      }

      const trashBadge = document.getElementById('dufsTrashBadge');
      const trashCnt = Number(d.trash_count) || 0;
      if (trashBadge) {
        trashBadge.textContent = trashCnt > 99 ? '99+' : String(trashCnt);
        trashBadge.classList.toggle('hidden', trashCnt <= 0);
      }
    }
  } catch (e) {}
}

async function openStorageInfoModal() {
  if (!cachedInfo) {
    try {
      const res = await wsdFetch('/files/info');
      if (res.ok) {
        const d = await res.json();
        if (d && d.status === 'ok') cachedInfo = d;
      } else if (res.status === 401) {
        return;
      }
    } catch (e) {}
  }
  const info = cachedInfo || {};
  const modeTxt = DATA.allow_upload && DATA.allow_delete
    ? 'Read & Write (Upload + Delete)'
    : (DATA.allow_upload ? 'Upload Only (No Delete)' : 'Read-Only');
  const capTxt = info.total_space && info.total_space !== '--'
    ? (info.total_space + ' total • ' + (info.free_space || '--') + ' free' + (info.used_pct && info.used_pct !== '--' ? ' (' + info.used_pct + ' used)' : ''))
    : 'Mounted';
  const davUrl = window.location.origin + (DATA.uri_prefix || '/');

  openModal({
    title: 'Storage Info',
    desc: info.mounted ? 'Connected USB disk details and WebDAV status.' : 'Router storage volume details.',
    hideCancel: true,
    saveLabel: 'Close',
    html: `
      <div style="display:flex; flex-direction:column; gap:10px;">
        <div style="padding:12px 14px; border-radius:12px; background:var(--card-inner); border:1px solid var(--border-main); display:flex; justify-content:space-between; align-items:center; gap:10px;">
          <div>
            <div style="font-weight:700; font-size:13px;">${info.mounted ? 'Connected USB Storage' : 'Router Storage'}</div>
            <div style="font-size:11.5px; color:var(--text-dim); font-family:var(--font-mono); margin-top:2px;">${escapeHtml(info.mount_path || '/mnt/pendrive')}</div>
          </div>
          <span class="dufs-status-badge">ONLINE</span>
        </div>
        <div style="padding:11px 14px; border-radius:12px; background:var(--card-inner); border:1px solid var(--border-main); display:flex; flex-direction:column; gap:7px; font-size:12px;">
          <div style="display:flex; justify-content:space-between; gap:8px;"><span style="color:var(--text-dim);">Capacity</span><span style="font-family:var(--font-mono); font-weight:700;">${escapeHtml(capTxt)}</span></div>
          <div style="display:flex; justify-content:space-between; gap:8px;"><span style="color:var(--text-dim);">Filesystem</span><span style="font-family:var(--font-mono); font-weight:600;">${escapeHtml(info.fs_type || 'USB')}</span></div>
          <div style="display:flex; justify-content:space-between; gap:8px;"><span style="color:var(--text-dim);">Access Mode</span><span style="font-weight:600;">${escapeHtml(modeTxt)}</span></div>
          <div style="display:flex; justify-content:space-between; gap:8px;"><span style="color:var(--text-dim);">WebDAV URL</span><span style="font-family:var(--font-mono); font-weight:600; color:var(--mn-accent); word-break:break-all;">${escapeHtml(davUrl)}</span></div>
        </div>
      </div>
    `
  });
}

async function reloadCurrentListing() {
  try {
    const qUrl = baseUrl() + (PARAMS.q ? ('?q=' + encodeURIComponent(PARAMS.q) + '&json') : '?json');
    const res = await fetch(qUrl);
    if (!res.ok) throw new Error('Reload failed');
    const fresh = await res.json();
    DATA = Object.assign({}, DATA, fresh);
    const curRel = getRelDir();
    const visibleSet = new Set((DATA.paths || []).map(p => joinRel(curRel, p.name)));
    selectedItems.forEach(p => { if (!visibleSet.has(p)) selectedItems.delete(p); });
    renderBreadcrumbs();
    renderFileList();
    updateSelectionBar();
  } catch (e) {
    window.location.reload();
  }
}

function renderBreadcrumbs() {
  const bc = document.getElementById('dufsBreadcrumbs');
  if (!bc) return;
  const relDir = getRelDir();
  const parts = relDir ? relDir.split('/').filter(Boolean) : [];
  const rootUrl = DATA.uri_prefix || '/';
  const rootLabel = (cachedInfo?.mount_path || '').split('/').filter(Boolean).pop() || 'pendrive';
  let html = '<a id="dufsRootCrumb" class="dufs-fm-crumb' + (parts.length === 0 ? ' is-current' : '') + '" href="' + escapeHtml(rootUrl) + '">' + escapeHtml(rootLabel) + '</a>';
  let acc = '';
  parts.forEach((p, idx) => {
    acc = joinRel(acc, p);
    const isLast = idx === parts.length - 1;
    html += '<span class="dufs-fm-crumb-sep">/</span>';
    if (isLast) {
      html += '<span class="dufs-fm-crumb is-current">' + escapeHtml(p) + '</span>';
    } else {
      html += '<a class="dufs-fm-crumb" href="' + escapeHtml(itemUrlForRel(acc, true)) + '">' + escapeHtml(p) + '</a>';
    }
  });
  if (PARAMS.q) {
    html += '<span class="dufs-fm-crumb-sep">&bull;</span><span style="color:var(--mn-accent);font-weight:700;">Search: ' + escapeHtml(PARAMS.q) + '</span>';
  }
  bc.innerHTML = html;
}

function renderSortBarUi() {
  document.querySelectorAll('#dufsSortBar .dufs-sort-pill').forEach(btn => {
    const key = btn.getAttribute('data-sort') || '';
    const active = key === sortKey;
    btn.classList.toggle('is-active', active);
    const arrow = btn.querySelector('.dufs-sort-arrow');
    if (arrow) {
      arrow.innerHTML = active ? (sortDir === 'asc' ? '&#9650;' : '&#9660;') : '';
    }
  });
}

function getSortedPaths() {
  const paths = (Array.isArray(DATA?.paths) ? DATA.paths : [])
    .filter(p => String(p?.name || '') !== '.maxnet_trash');
  const dirMul = sortDir === 'desc' ? -1 : 1;
  paths.sort((a, b) => {
    const ad = String(a.path_type || '').toLowerCase().includes('dir') ? 0 : 1;
    const bd = String(b.path_type || '').toLowerCase().includes('dir') ? 0 : 1;
    if (ad !== bd) return ad - bd;
    if (sortKey === 'size') {
      const sa = Number(a.size) || 0;
      const sb = Number(b.size) || 0;
      if (sa !== sb) return (sa - sb) * dirMul;
    } else if (sortKey === 'mtime') {
      const ma = Number(a.mtime) || 0;
      const mb = Number(b.mtime) || 0;
      if (ma !== mb) return (ma - mb) * dirMul;
    }
    return String(a.name || '').localeCompare(String(b.name || ''), undefined, { numeric: true, sensitivity: 'base' }) * dirMul;
  });
  return paths;
}

function buildItemActionButtonsHtml(relPath, name, isDir, dlHref) {
  const encRel = escapeHtml(relPath);
  const canOpenTab = !isDir && (isNewTabDocExt(name) || isImageExt(name));
  const canEdit = !isDir && !!DATA.allow_upload && isTextExt(name);
  return (
    (canOpenTab ? '<a class="dufs-fm-mini-btn" title="Open in New Tab" href="' + escapeHtml(dlHref) + '" target="_blank" rel="noopener noreferrer">' + ICONS.extLink + '</a>' : '') +
    (canEdit ? '<button type="button" class="dufs-fm-mini-btn" title="Edit File" data-act="edit" data-rel="' + encRel + '">' + ICONS.edit + '</button>' : '') +
    (!isDir ? '<button type="button" class="dufs-fm-mini-btn" title="Share Public Link" data-act="share" data-rel="' + encRel + '">' + ICONS.share + '</button>' : '') +
    (!isDir ? '<button type="button" class="dufs-fm-mini-btn" title="Check File Hash (SHA-256 / MD5)" data-act="hash" data-rel="' + encRel + '">' + ICONS.hash + '</button>' : '') +
    (!isDir ? '<button type="button" class="dufs-fm-mini-btn" title="Download" data-act="dl" data-rel="' + encRel + '">' + ICONS.download + '</button>' : '') +
    ((DATA.allow_upload && DATA.allow_delete) ? '<button type="button" class="dufs-fm-mini-btn" title="Rename" data-act="rename" data-rel="' + encRel + '">' + ICONS.tag + '</button>' : '') +
    (DATA.allow_delete ? '<button type="button" class="dufs-fm-mini-btn is-danger" title="Delete" data-act="delete" data-rel="' + encRel + '">' + ICONS.trash + '</button>' : '')
  );
}

function renderFileList() {
  const listEl = document.getElementById('dufsListContainer');
  const selAllBtn = document.getElementById('dufsBtnSelectAll');
  const statsEl = document.getElementById('dufsFolderStats');
  if (!listEl) return;

  const allSorted = getSortedPaths();
  const paths = allSorted.filter(matchesCategoryFilter);
  if (selAllBtn) selAllBtn.classList.toggle('hidden', paths.length === 0);

  let folderCount = 0;
  let fileCount = 0;
  let totalBytes = 0;
  paths.forEach(p => {
    const isDir = String(p.path_type || '').toLowerCase().includes('dir');
    if (isDir) folderCount++;
    else {
      fileCount++;
      totalBytes += Number(p.size) || 0;
    }
  });
  if (statsEl) {
    if (allSorted.length === 0) {
      statsEl.textContent = PARAMS.q ? '0 search results' : 'Empty folder';
    } else if (paths.length === 0) {
      statsEl.textContent = '0 matching items in filter';
    } else {
      const parts = [];
      if (folderCount > 0) parts.push(folderCount + ' folder' + (folderCount === 1 ? '' : 's'));
      if (fileCount > 0) parts.push(fileCount + ' file' + (fileCount === 1 ? '' : 's'));
      if (totalBytes > 0) parts.push(fmtBytes(totalBytes));
      statsEl.textContent = parts.join(' • ');
    }
  }

  const relDir = getRelDir();
  visibleOrderedRels = paths.map(p => joinRel(relDir, p.name));
  listEl.classList.toggle('dufs-grid-mode', viewMode === 'grid');
  let html = '';

  if (relDir && !PARAMS.q && viewMode !== 'grid') {
    const upRel = relDir.split('/').slice(0, -1).join('/');
    const upHref = upRel ? itemUrlForRel(upRel, true) : (DATA.uri_prefix || '/');
    html += `
      <div class="setting-row-item setting-clickable-row" data-up-href="${escapeHtml(upHref)}">
        <div style="display:flex; align-items:center; gap:10px; min-width:0; flex:1;">
          <div class="dufs-fm-row-icon cat-dir">${ICONS.back}</div>
          <div class="setting-label-col">
            <span class="setting-label-bold">.. (Parent Folder)</span>
            <span class="setting-label-sub">Back up one level</span>
          </div>
        </div>
      </div>
    `;
  }

  if (paths.length === 0) {
    html += '<div class="mn-empty-state" style="grid-column:1/-1;">' + (PARAMS.q ? 'No matching files or folders found.' : (allSorted.length > 0 ? 'No items in this category.' : 'This folder is empty. Drag files here or click Upload Files.')) + '</div>';
    listEl.innerHTML = html;
    bindListRowEvents();
    return;
  }

  if (viewMode === 'grid') {
    html += paths.map((item, idx) => {
      const isDir = String(item.path_type || '').toLowerCase().includes('dir');
      const name = String(item.name || '');
      const relPath = joinRel(relDir, name);
      const isSel = selectedItems.has(relPath);
      const cat = getFileCategory(name, isDir);
      const ext = !isDir ? getExtName(name) : '';
      const iconSvg = ICONS[cat] || ICONS.file;
      const extPill = ext ? `<span class="dufs-ext-badge cat-${cat}">${escapeHtml(ext)}</span>` : '';
      const sizeText = isDir ? 'Folder' : fmtBytes(item.size);
      const dlHref = itemUrlForRel(relPath, false);

      return `
        <div class="dufs-grid-card${isSel ? ' is-fm-selected' : ''}" data-idx="${idx}" data-rel="${escapeHtml(relPath)}" data-dir="${isDir ? '1' : '0'}">
          <div class="dufs-grid-top">
            <div class="dufs-fm-row-icon cat-${cat}">${iconSvg}</div>
            <label class="dufs-fm-check" data-stop="1" title="Select item">
              <input type="checkbox" ${isSel ? 'checked' : ''} data-sel-rel="${escapeHtml(relPath)}" data-idx="${idx}">
              <span></span>
            </label>
          </div>
          <div>
            <div class="dufs-grid-name" title="${escapeHtml(name)}">${escapeHtml(name)}</div>
            <div class="dufs-grid-meta" style="margin-top:4px;">${extPill}<span>${escapeHtml(sizeText)}</span></div>
          </div>
          <div class="dufs-grid-actions" data-stop="1">
            ${buildItemActionButtonsHtml(relPath, name, isDir, dlHref)}
          </div>
        </div>
      `;
    }).join('');
  } else {
    html += paths.map((item, idx) => {
      const isDir = String(item.path_type || '').toLowerCase().includes('dir');
      const name = String(item.name || '');
      const relPath = joinRel(relDir, name);
      const isSel = selectedItems.has(relPath);
      const cat = getFileCategory(name, isDir);
      const ext = !isDir ? getExtName(name) : '';
      const iconSvg = ICONS[cat] || ICONS.file;
      const extPill = ext ? `<span class="dufs-ext-badge cat-${cat}">${escapeHtml(ext)}</span>` : '';
      const sizeText = isDir ? 'Folder' : fmtBytes(item.size);
      const timeText = fmtDate(item.mtime);
      const meta = [sizeText, timeText].filter(Boolean).join(' • ');
      const dlHref = itemUrlForRel(relPath, false);

      return `
        <div class="setting-row-item setting-clickable-row${isSel ? ' is-fm-selected' : ''}" data-idx="${idx}" data-rel="${escapeHtml(relPath)}" data-dir="${isDir ? '1' : '0'}">
          <div style="display:flex; align-items:center; gap:10px; min-width:0; flex:1;">
            <label class="dufs-fm-check" data-stop="1" title="Select item (Shift+Click range)">
              <input type="checkbox" ${isSel ? 'checked' : ''} data-sel-rel="${escapeHtml(relPath)}" data-idx="${idx}">
              <span></span>
            </label>
            <div class="dufs-fm-row-icon cat-${cat}">${iconSvg}</div>
            <div class="setting-label-col">
              <span class="setting-label-bold">${escapeHtml(name)}</span>
              <span class="setting-label-sub">${extPill}${escapeHtml(meta)}</span>
            </div>
          </div>
          <div class="dufs-fm-item-actions" data-stop="1">
            ${buildItemActionButtonsHtml(relPath, name, isDir, dlHref)}
          </div>
        </div>
      `;
    }).join('');
  }

  listEl.innerHTML = html;
  bindListRowEvents();
}

function bindListRowEvents() {
  const listEl = document.getElementById('dufsListContainer');
  if (!listEl) return;

  listEl.querySelectorAll('[data-up-href]').forEach(el => {
    el.addEventListener('click', () => {
      window.location.href = el.getAttribute('data-up-href') || '/';
    });
  });

  listEl.querySelectorAll('[data-stop="1"]').forEach(el => {
    el.addEventListener('click', (e) => e.stopPropagation());
  });

  listEl.querySelectorAll('input[data-sel-rel]').forEach(chk => {
    chk.addEventListener('click', (e) => {
      const rel = chk.getAttribute('data-sel-rel') || '';
      const idx = parseInt(chk.getAttribute('data-idx') || '-1', 10);
      if (!rel) return;
      const checked = !!e.target.checked;
      if (e.shiftKey && lastClickedIdx >= 0 && idx >= 0 && visibleOrderedRels.length > 0) {
        const start = Math.min(lastClickedIdx, idx);
        const end = Math.max(lastClickedIdx, idx);
        for (let i = start; i <= end; i++) {
          const itemRel = visibleOrderedRels[i];
          if (!itemRel) continue;
          if (checked) selectedItems.add(itemRel);
          else selectedItems.delete(itemRel);
          const rowChk = listEl.querySelector('input[data-idx="' + i + '"]');
          const rowBox = rowChk.closest('.setting-row-item, .dufs-grid-card');
          if (rowChk) {
            rowChk.checked = checked;
            rowBox?.classList.toggle('is-fm-selected', checked);
          }
        }
      } else {
        if (checked) selectedItems.add(rel);
        else selectedItems.delete(rel);
        chk.closest('.setting-row-item, .dufs-grid-card')?.classList.toggle('is-fm-selected', checked);
      }
      if (idx >= 0) lastClickedIdx = idx;
      updateSelectionBar();
    });
  });

  listEl.querySelectorAll('button[data-act="edit"]').forEach(btn => {
    btn.addEventListener('click', () => openTextEditorModal(btn.getAttribute('data-rel') || ''));
  });
  listEl.querySelectorAll('button[data-act="share"]').forEach(btn => {
    btn.addEventListener('click', () => openPublicShareModal(btn.getAttribute('data-rel') || ''));
  });
  listEl.querySelectorAll('button[data-act="dl"]').forEach(btn => {
    btn.addEventListener('click', () => triggerFastDownload(btn.getAttribute('data-rel') || ''));
  });
  listEl.querySelectorAll('button[data-act="hash"]').forEach(btn => {
    btn.addEventListener('click', () => openFileHashModal(btn.getAttribute('data-rel') || ''));
  });
  listEl.querySelectorAll('button[data-act="rename"]').forEach(btn => {
    btn.addEventListener('click', () => promptRename(btn.getAttribute('data-rel') || ''));
  });
  listEl.querySelectorAll('button[data-act="delete"]').forEach(btn => {
    btn.addEventListener('click', () => promptDeleteSingle(btn.getAttribute('data-rel') || ''));
  });

  listEl.querySelectorAll('[data-rel]').forEach(row => {
    if (!row.classList.contains('setting-row-item') && !row.classList.contains('dufs-grid-card')) return;
    row.addEventListener('click', () => {
      const rel = row.getAttribute('data-rel') || '';
      const isDir = row.getAttribute('data-dir') === '1';
      openItem(rel, isDir);
    });
  });
}

function updateSelectionBar() {
  const bar = document.getElementById('dufsSelectionBar');
  const cnt = document.getElementById('dufsSelCount');
  const selAllBtn = document.getElementById('dufsBtnSelectAll');
  const copyBtn = document.getElementById('dufsSelCopyBtn');
  const moveBtn = document.getElementById('dufsSelMoveBtn');
  const delBtn = document.getElementById('dufsSelDeleteBtn');

  const visible = (Array.isArray(DATA?.paths) ? DATA.paths : []).filter(p => String(p?.name || '') !== '.maxnet_trash');
  const n = selectedItems.size;
  const total = visible.length;
  if (bar) bar.classList.toggle('hidden', n === 0);
  if (cnt) cnt.textContent = n + ' selected';
  if (copyBtn) copyBtn.classList.toggle('hidden', !DATA?.allow_upload);
  if (moveBtn) moveBtn.classList.toggle('hidden', !(DATA?.allow_upload && DATA?.allow_delete));
  if (delBtn) delBtn.classList.toggle('hidden', !DATA?.allow_delete);

  if (selAllBtn) {
    const allSel = total > 0 && n === total;
    selAllBtn.classList.toggle('is-primary', allSel);
    const sp = selAllBtn.querySelector('span');
    if (sp) sp.textContent = allSel ? 'Deselect All' : 'Select All';
  }
}

function toggleSelectAll() {
  const relDir = getRelDir();
  const paths = (Array.isArray(DATA?.paths) ? DATA.paths : []).filter(p => String(p?.name || '') !== '.maxnet_trash');
  if (paths.length === 0) return;
  if (selectedItems.size === paths.length) {
    selectedItems.clear();
  } else {
    paths.forEach(p => selectedItems.add(joinRel(relDir, p.name)));
  }
  renderFileList();
  updateSelectionBar();
}

function clearSelection() {
  selectedItems.clear();
  lastClickedIdx = -1;
  renderFileList();
  updateSelectionBar();
}

function updateImagePreviewModalContent() {
  const list = imagePreviewState.list;
  const idx = imagePreviewState.index;
  if (!list.length || idx < 0 || idx >= list.length) return;
  const rel = list[idx];
  const fname = rel.split('/').pop() || 'Image';
  const directUrl = itemUrlForRel(rel, false);
  const titleEl = document.getElementById('dufsModalTitle');
  const imgEl = document.getElementById('dufsPreviewImg');
  const cntEl = document.getElementById('dufsPreviewCounter');
  const prevBtn = document.getElementById('dufsPreviewPrevBtn');
  const nextBtn = document.getElementById('dufsPreviewNextBtn');
  const dlEl = document.getElementById('dufsPreviewDlLink');

  if (titleEl) titleEl.textContent = fname;
  if (imgEl) {
    imgEl.src = directUrl;
    imgEl.alt = fname;
  }
  if (cntEl) cntEl.textContent = (idx + 1) + ' / ' + list.length;
  if (prevBtn) prevBtn.disabled = idx <= 0;
  if (nextBtn) nextBtn.disabled = idx >= list.length - 1;
  if (dlEl) {
    dlEl.href = directUrl;
    dlEl.setAttribute('download', fname);
  }
}

function stepImagePreview(delta) {
  const next = imagePreviewState.index + delta;
  if (next < 0 || next >= imagePreviewState.list.length) return;
  imagePreviewState.index = next;
  updateImagePreviewModalContent();
}

async function openTextEditorModal(relPath) {
  const fname = relPath.split('/').pop() || '';
  const directUrl = itemUrlForRel(relPath, false);
  try {
    const res = await fetch(directUrl);
    if (!res.ok) throw new Error('Unable to read file');
    const txt = await res.text();
    const canSave = !!DATA.allow_upload;
    openModal({
      title: 'Edit: ' + fname,
      desc: canSave ? 'Edit text and save directly back to storage.' : 'Read-only view.',
      saveLabel: canSave ? 'Save Changes' : 'Close',
      hideCancel: !canSave,
      html: '<textarea id="dufsModalTextArea" class="dufs-input" rows="14" ' + (canSave ? '' : 'readonly') + ' style="font-family:var(--font-mono);font-size:12px;line-height:1.45;">' + escapeHtml(txt) + '</textarea>',
      onSave: canSave ? async () => {
        const val = document.getElementById('dufsModalTextArea')?.value ?? '';
        const putRes = await fetch(directUrl, { method: 'PUT', body: val });
        if (!putRes.ok) {
          showToast('Failed to save file', 'error');
          return false;
        }
        showToast('Saved ' + fname);
        await reloadCurrentListing();
      } : null
    });
  } catch (e) {
    showToast(e.message || 'Unable to open file', 'error');
  }
}

async function openItem(relPath, isDir) {
  if (isDir) {
    window.location.href = itemUrlForRel(relPath, true);
    return;
  }
  const fname = relPath.split('/').pop() || '';
  const directUrl = itemUrlForRel(relPath, false);
  const fastDlUrl = getDownloadUrl(relPath);

  if (isImageExt(fname) || isMediaExt(fname)) {
    const ftParam = filesSessionToken ? ('&ft=' + encodeURIComponent(filesSessionToken)) : '';
    const streamUrl = wsdBaseUrl() + '/files/stream?path=' + encodeURIComponent(relPath) + ftParam;

    if (isImageExt(fname)) {
      const relDir = getRelDir();
      const imgs = getSortedPaths()
        .filter(p => !String(p.path_type || '').toLowerCase().includes('dir') && isImageExt(p.name))
        .map(p => joinRel(relDir, p.name));
      const idx = Math.max(0, imgs.indexOf(relPath));
      if (!imgs.includes(relPath)) imgs.unshift(relPath);
      openModal({
        title: fname,
        desc: 'Image Preview' + (imgs.length > 1 ? ' • Use Prev / Next or Arrow keys' : ''),
        hideCancel: true,
        saveLabel: 'Close',
        html: `
          <div style="padding:8px;border-radius:12px;background:var(--card-inner);border:1px solid var(--border-main);">
            <img id="dufsPreviewImg" src="${escapeHtml(directUrl)}" alt="${escapeHtml(fname)}" style="max-width:100%;max-height:58vh;border-radius:10px;display:block;margin:0 auto;object-fit:contain;">
            <div class="dufs-img-nav-row">
              <div style="display:flex;align-items:center;gap:6px;">
                <button type="button" id="dufsPreviewPrevBtn" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 10px;font-size:11px;">&larr; Prev</button>
                <span id="dufsPreviewCounter" class="dufs-img-counter">${idx + 1} / ${imgs.length}</span>
                <button type="button" id="dufsPreviewNextBtn" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 10px;font-size:11px;">Next &rarr;</button>
              </div>
              <a id="dufsPreviewDlLink" href="${escapeHtml(fastDlUrl)}" download="${escapeHtml(fname)}" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 12px;font-size:11px;">Download</a>
            </div>
          </div>
        `
      });
      imagePreviewState = { list: imgs, index: idx };
      document.getElementById('dufsPreviewPrevBtn')?.addEventListener('click', () => stepImagePreview(-1));
      document.getElementById('dufsPreviewNextBtn')?.addEventListener('click', () => stepImagePreview(1));
      updateImagePreviewModalContent();
      return;
    }

    const itemObj = (DATA?.paths || []).find(p => p.name === fname);
    const sizeLbl = (itemObj && itemObj.size) ? (fmtBytes(itemObj.size) + ' • ') : '';
    let bodyHtml = '';
    if (isVideoExt(fname)) {
      bodyHtml = `
        <video id="dufsModalMediaPlayer" src="${escapeHtml(streamUrl)}" controls autoplay playsinline preload="metadata" onerror="if(!this.dataset.fb){this.dataset.fb='1';this.src='${escapeHtml(directUrl)}';}" style="width:100%;max-height:60vh;border-radius:10px;background:#000;display:block;"></video>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;margin-top:10px;flex-wrap:wrap;">
          <div id="dufsSpeedBar" style="display:flex;align-items:center;gap:4px;flex-wrap:wrap;">
            ${['0.75', '1', '1.25', '1.5', '2'].map(r => `<button type="button" class="dufs-speed-pill${r === '1' ? ' is-active' : ''}" data-rate="${r}">${r}x</button>`).join('')}
          </div>
          <a href="${escapeHtml(fastDlUrl)}" download="${escapeHtml(fname)}" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 12px;font-size:11px;">Download</a>
        </div>
      `;
    } else {
      bodyHtml = `
        <audio id="dufsModalMediaPlayer" src="${escapeHtml(streamUrl)}" controls autoplay preload="metadata" onerror="if(!this.dataset.fb){this.dataset.fb='1';this.src='${escapeHtml(directUrl)}';}" style="width:100%;"></audio>
        <div style="display:flex;justify-content:flex-end;margin-top:10px;">
          <a href="${escapeHtml(fastDlUrl)}" download="${escapeHtml(fname)}" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 12px;font-size:11px;">Download</a>
        </div>
      `;
    }
    openModal({
      title: fname,
      desc: isVideoExt(fname) ? `${sizeLbl}Video Player` : `${sizeLbl}Audio Player`,
      hideCancel: true,
      saveLabel: 'Close',
      html: '<div style="padding:8px;border-radius:12px;background:var(--card-inner);border:1px solid var(--border-main);">' + bodyHtml + '</div>'
    });
    document.querySelectorAll('#dufsSpeedBar .dufs-speed-pill').forEach(btn => {
      btn.addEventListener('click', () => {
        const rate = parseFloat(btn.getAttribute('data-rate') || '1') || 1;
        const vid = document.getElementById('dufsModalMediaPlayer');
        if (vid) vid.playbackRate = rate;
        document.querySelectorAll('#dufsSpeedBar .dufs-speed-pill').forEach(b => b.classList.toggle('is-active', b === btn));
      });
    });
    return;
  }

  if (isNewTabDocExt(fname)) {
    const win = window.open(directUrl, '_blank', 'noopener,noreferrer');
    if (!win) {
      const a = document.createElement('a');
      a.href = directUrl;
      a.target = '_blank';
      a.rel = 'noopener noreferrer';
      document.body.appendChild(a);
      a.click();
      a.remove();
    }
    return;
  }

  triggerFastDownload(relPath);
}

async function openFileHashModal(relPath) {
  const fname = String(relPath || '').split('/').pop() || 'File';
  openModal({
    title: 'File Hash',
    desc: fname,
    hideCancel: true,
    saveLabel: 'Close',
    html: '<div id="dufsHashModalBody" style="padding:18px;text-align:center;color:var(--text-dim);font-family:var(--font-mono);font-size:12px;">Calculating SHA-256, MD5 &amp; SHA-1...</div>'
  });
  try {
    const res = await wsdFetch('/files/hash?path=' + encodeURIComponent(relPath));
    const d = await res.json().catch(() => null);
    if (res.status === 401) return;
    if (!res.ok || !d || d.status !== 'ok') {
      openModal({
        title: 'File Hash',
        desc: fname,
        hideCancel: true,
        saveLabel: 'Close',
        html: '<div style="color:#ef4444;font-size:12px;padding:8px 0;">' + escapeHtml(d?.message || 'Unable to read file hash') + '</div>'
      });
      return;
    }
    const algs = [
      { key: 'SHA-256', val: d.sha256 || '' },
      { key: 'MD5', val: d.md5 || '' },
      { key: 'SHA-1', val: d.sha1 || '' }
    ];
    openModal({
      title: 'File Hash',
      desc: fname,
      hideCancel: true,
      saveLabel: 'Close',
      html: `
        <div id="dufsHashModalBody" style="display:flex;flex-direction:column;gap:8px;text-align:left;">
          <div style="font-size:11.5px;color:var(--text-dim);font-family:var(--font-mono);">Size: ${escapeHtml(fmtBytes(d.size || 0))}</div>
          ${algs.map(a => `
            <div class="dufs-hash-row">
              <div class="dufs-hash-head">
                <span class="dufs-hash-alg">${a.key}</span>
                <button type="button" class="dufs-speed-pill" data-copy-hash="${escapeHtml(a.val)}" data-alg="${a.key}">Copy</button>
              </div>
              <div class="dufs-hash-val">${escapeHtml(a.val)}</div>
            </div>
          `).join('')}
          <div style="margin-top:4px;">
            <label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:5px;">Check / Compare Hash</label>
            <input id="dufsHashVerifyInput" class="dufs-input" placeholder="Paste SHA-256, MD5, or SHA-1 to verify..." style="font-family:var(--font-mono);font-size:12px;">
            <div id="dufsHashVerifyResult" style="font-size:11.5px;font-weight:700;margin-top:5px;"></div>
          </div>
        </div>
      `
    });
    const box = document.getElementById('dufsHashModalBody');
    box?.querySelectorAll('[data-copy-hash]').forEach(btn => {
      btn.addEventListener('click', () => {
        copyTextSafe(btn.getAttribute('data-copy-hash'), btn.getAttribute('data-alg') + ' copied');
      });
    });
    const verifyInp = document.getElementById('dufsHashVerifyInput');
    const verifyRes = document.getElementById('dufsHashVerifyResult');
    verifyInp?.addEventListener('input', () => {
      const target = verifyInp.value.trim().toLowerCase();
      if (!verifyRes) return;
      if (!target) { verifyRes.textContent = ''; return; }
      const hit = algs.find(a => a.val.toLowerCase() === target);
      if (hit) {
        verifyRes.style.color = '#10b981';
        verifyRes.textContent = 'Matches ' + hit.key;
      } else {
        verifyRes.style.color = '#ef4444';
        verifyRes.textContent = 'Does not match any hash above';
      }
    });
  } catch (e) {
    openModal({
      title: 'File Hash',
      desc: fname,
      hideCancel: true,
      saveLabel: 'Close',
      html: '<div style="color:#ef4444;font-size:12px;padding:8px 0;">Error reading hash: ' + escapeHtml(e.message) + '</div>'
    });
  }
}

function promptNewFolder() {
  openModal({
    title: 'New Folder',
    desc: 'Create a directory inside the current folder.',
    saveLabel: 'Create',
    html: '<label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:6px;">Folder Name</label><input id="dufsNewFolderInp" class="dufs-input" placeholder="e.g. Backups">',
    onSave: async () => {
      const name = (document.getElementById('dufsNewFolderInp')?.value || '').trim().replace(/[\\/]/g, '');
      if (!name) {
        showToast('Folder name required', 'error');
        return false;
      }
      const res = await fetch(itemUrlInCurrent(name, true), { method: 'MKCOL' });
      if (!res.ok) {
        showToast('Failed to create folder (' + res.status + ')', 'error');
        return false;
      }
      showToast('Created folder: ' + name);
      await reloadCurrentListing();
    }
  });
}

function promptNewFile() {
  openModal({
    title: 'New File',
    desc: 'Create an empty or text file inside the current folder.',
    saveLabel: 'Create',
    html: `
      <div style="display:flex;flex-direction:column;gap:10px;">
        <div>
          <label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:5px;">File Name</label>
          <input id="dufsNewFileInp" class="dufs-input" placeholder="e.g. notes.txt" style="font-family:var(--font-mono);">
        </div>
        <div>
          <label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:5px;">Initial Content (Optional)</label>
          <textarea id="dufsNewFileBody" class="dufs-input" rows="4" style="font-family:var(--font-mono);font-size:12px;"></textarea>
        </div>
      </div>
    `,
    onSave: async () => {
      const name = (document.getElementById('dufsNewFileInp')?.value || '').trim().replace(/[\\/]/g, '');
      const content = document.getElementById('dufsNewFileBody')?.value || '';
      if (!name) {
        showToast('File name required', 'error');
        return false;
      }
      const res = await fetch(itemUrlInCurrent(name, false), { method: 'PUT', body: content });
      if (!res.ok) {
        showToast('Failed to create file (' + res.status + ')', 'error');
        return false;
      }
      showToast('Created file: ' + name);
      await reloadCurrentListing();
    }
  });
}

function promptRename(relPath) {
  const curName = relPath.split('/').pop() || '';
  const dir = relPath.split('/').slice(0, -1).join('/');
  openModal({
    title: 'Rename Item',
    desc: 'Enter the new name for this file or folder.',
    saveLabel: 'Rename',
    html: '<label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:6px;">New Name</label><input id="dufsRenameInp" class="dufs-input" value="' + escapeHtml(curName) + '">',
    onSave: async () => {
      const newName = (document.getElementById('dufsRenameInp')?.value || '').trim().replace(/[\\/]/g, '');
      if (!newName || newName === curName) return;
      const srcUrl = itemUrlForRel(relPath, false);
      const dstUrl = itemUrlForRel(joinRel(dir, newName), false);
      const res = await fetch(srcUrl, { method: 'MOVE', headers: { Destination: dstUrl } });
      if (!res.ok) {
        showToast('Rename failed (' + res.status + ')', 'error');
        return false;
      }
      showToast('Renamed to ' + newName);
      await reloadCurrentListing();
    }
  });
}

function promptDeleteSingle(relPath) {
  promptDeleteItems([relPath]);
}

function promptDeleteSelected() {
  const items = Array.from(selectedItems);
  if (items.length === 0) return;
  promptDeleteItems(items);
}

function promptDeleteItems(items) {
  if (!Array.isArray(items) || items.length === 0) return;
  const singleName = items.length === 1 ? (items[0].split('/').pop() || items[0]) : '';
  const canTrash = !(cachedInfo && cachedInfo.is_root_path);
  const targetLabel = items.length === 1
    ? '<strong>' + escapeHtml(singleName) + '</strong>'
    : ('<strong>' + items.length + '</strong> selected items');

  openModal({
    title: items.length === 1 ? 'Delete Item' : 'Delete Selected Items',
    desc: canTrash
      ? 'Move to Recycle Bin to restore later, or delete permanently.'
      : 'Router root (/) selected — Recycle Bin is disabled for flash safety.',
    hideSave: true,
    cancelLabel: 'Cancel',
    html: `
      <div style="font-size:13px; margin-bottom:12px;">Choose what to do with ${targetLabel}:</div>
      <div class="dufs-choice-stack">
        ${canTrash ? `
          <button type="button" id="dufsDelMoveTrashBtn" class="dufs-btn dufs-btn-primary" style="width:100%; height:40px; display:flex; align-items:center; justify-content:center; gap:8px;">
            Move to Recycle Bin (Recommended)
          </button>
          <div style="font-size:11px; color:var(--text-dim); text-align:center; margin-bottom:4px;">Moves safely into hidden bin so you can recover it anytime.</div>
        ` : ''}
        <button type="button" id="dufsDelPermBtn" class="dufs-btn dufs-btn-danger" style="width:100%; height:38px; display:flex; align-items:center; justify-content:center; gap:8px;">
          Delete Permanently
        </button>
        <div style="font-size:11px; color:var(--text-dim); text-align:center;">Immediately erases from disk — cannot be undone.</div>
      </div>
    `
  });

  document.getElementById('dufsDelMoveTrashBtn')?.addEventListener('click', async () => {
    closeModal(false);
    try {
      const res = await wsdFetch('/files/trash/move', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ items: items })
      });
      if (!res.ok) {
        const errD = await res.json().catch(() => ({}));
        showToast(errD.error || 'Failed to move to Recycle Bin', 'error');
        return;
      }
      const d = await res.json();
      items.forEach(rel => selectedItems.delete(rel));
      showToast(d.message || 'Moved to Recycle Bin');
      await reloadCurrentListing();
      fetchStorageInfoQuiet();
    } catch (e) {
      showToast('Failed to move to Recycle Bin', 'error');
    }
  });

  document.getElementById('dufsDelPermBtn')?.addEventListener('click', async () => {
    closeModal(false);
    let okCnt = 0;
    for (const rel of items) {
      try {
        const res = await fetch(itemUrlForRel(rel, false), { method: 'DELETE' });
        if (res.ok) {
          okCnt++;
          selectedItems.delete(rel);
        }
      } catch (e) {}
    }
    if (okCnt > 0) {
      showToast('Permanently deleted ' + okCnt + ' item' + (okCnt === 1 ? '' : 's'));
      await reloadCurrentListing();
      fetchStorageInfoQuiet();
    } else {
      showToast('Permanent delete failed', 'error');
    }
  });
}

async function openTrashBinModal() {
  try {
    const res = await wsdFetch('/files/trash/list');
    if (!res.ok) return;
    const data = await res.json();
    if (!data.supported) {
      openModal({
        title: 'Recycle Bin',
        desc: 'Unavailable on router root (/)',
        hideCancel: true,
        saveLabel: 'Close',
        html: '<div class="mn-empty-state">Recycle Bin is disabled when router root (/) is shared. Switch Storage Path to your USB drive or /tmp to enable Recycle Bin recovery.</div>'
      });
      return;
    }

    const renderTrashModalHtml = (d) => {
      const items = Array.isArray(d.items) ? d.items : [];
      const headerRow = `
        <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;margin-bottom:10px;flex-wrap:wrap;">
          <div style="font-size:12px;color:var(--text-muted);font-family:var(--font-mono);">
            ${items.length} item${items.length === 1 ? '' : 's'} • ${escapeHtml(d.total_space || '0 B')}
          </div>
          ${items.length > 0 ? '<button type="button" id="dufsTrashEmptyAllBtn" class="dufs-btn dufs-btn-danger" style="height:30px;padding:0 12px;font-size:11px;">Empty Bin</button>' : ''}
        </div>
      `;
      if (items.length === 0) {
        return headerRow + '<div class="mn-empty-state">Recycle Bin is empty. Deleted files will appear here for safe recovery.</div>';
      }
      const rows = items.map(it => {
        const metaParts = [it.is_dir ? 'Folder' : fmtBytes(it.size), fmtDate(it.deleted_at)].filter(Boolean).join(' • ');
        return `
          <div class="dufs-trash-item">
            <div class="dufs-trash-item-info">
              <div class="dufs-trash-item-name" title="${escapeHtml(it.orig_rel)}">${escapeHtml(it.name)}</div>
              <div class="dufs-trash-item-meta">${escapeHtml(it.orig_rel)} • ${escapeHtml(metaParts)}</div>
            </div>
            <div class="dufs-trash-item-actions">
              <button type="button" class="dufs-btn dufs-btn-secondary" data-trash-restore="${escapeHtml(it.id)}" style="height:28px;padding:0 11px;font-size:11px;">Restore</button>
              <button type="button" class="dufs-btn dufs-btn-danger" data-trash-purge="${escapeHtml(it.id)}" style="height:28px;padding:0 11px;font-size:11px;">Delete</button>
            </div>
          </div>
        `;
      }).join('');
      return headerRow + '<div class="dufs-share-list">' + rows + '</div>';
    };

    const bindTrashHandlers = () => {
      const bodyEl = document.getElementById('dufsModalBody');
      if (!bodyEl) return;
      const refreshTrashView = async () => {
        const r2 = await wsdFetch('/files/trash/list', { silent: true });
        if (r2.ok) {
          const d2 = await r2.json();
          bodyEl.innerHTML = renderTrashModalHtml(d2);
          bindTrashHandlers();
        }
        await reloadCurrentListing();
        fetchStorageInfoQuiet();
      };

      document.getElementById('dufsTrashEmptyAllBtn')?.addEventListener('click', async () => {
        const pr = await wsdFetch('/files/trash/purge', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ all: true })
        });
        if (pr.ok) {
          showToast('Recycle Bin emptied');
          await refreshTrashView();
        } else {
          showToast('Failed to empty Recycle Bin', 'error');
        }
      });

      bodyEl.querySelectorAll('[data-trash-restore]').forEach(btn => {
        btn.addEventListener('click', async () => {
          const id = btn.getAttribute('data-trash-restore') || '';
          const rr = await wsdFetch('/files/trash/restore', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ ids: [id] })
          });
          if (rr.ok) {
            showToast('Restored file');
            await refreshTrashView();
          } else {
            const ed = await rr.json().catch(() => ({}));
            showToast(ed.error || 'Restore failed', 'error');
          }
        });
      });

      bodyEl.querySelectorAll('[data-trash-purge]').forEach(btn => {
        btn.addEventListener('click', async () => {
          const id = btn.getAttribute('data-trash-purge') || '';
          const pr = await wsdFetch('/files/trash/purge', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ ids: [id] })
          });
          if (pr.ok) {
            showToast('Permanently deleted item');
            await refreshTrashView();
          } else {
            showToast('Delete failed', 'error');
          }
        });
      });
    };

    openModal({
      title: 'Recycle Bin',
      desc: 'Restore accidentally deleted files or permanently free space.',
      hideCancel: true,
      saveLabel: 'Close',
      html: renderTrashModalHtml(data)
    });
    bindTrashHandlers();
  } catch (e) {
    showToast('Unable to open Recycle Bin', 'error');
  }
}

function buildPublicShareDisplayUrl(shareObj) {
  if (!shareObj) return '';
  if (window.location.protocol === 'https:' && shareObj.https_url) return shareObj.https_url;
  return shareObj.http_url || shareObj.https_url || '';
}

async function openPublicShareModal(relPath) {
  const fname = relPath.split('/').pop() || 'File';
  let activeToken = '';
  let activeExpiryHours = 0;

  const createShare = async (expiryHours, oldToken) => {
    if (oldToken) {
      try {
        await wsdFetch('/files/share?token=' + encodeURIComponent(oldToken), { method: 'DELETE', silent: true });
      } catch (e) {}
    }
    const res = await wsdFetch('/files/share', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path: relPath, expiry_hours: expiryHours })
    });
    if (!res.ok) {
      const errD = await res.json().catch(() => ({}));
      showToast(errD.error || 'Failed to create share link', 'error');
      return null;
    }
    return await res.json();
  };

  try {
    const first = await createShare(0, '');
    if (!first || !first.share) return;
    activeToken = first.share.token || '';

    const renderBody = (resObj, chosenHours) => {
      const shareUrl = buildPublicShareDisplayUrl(resObj);
      const qrHtml = (typeof window.generateQrSvg === 'function')
        ? window.generateQrSvg(shareUrl, 168)
        : '<div style="font-size:11px;color:var(--text-dim);">QR helper unavailable</div>';
      const expPresets = [
        { hours: 0, label: 'Never Expires' },
        { hours: 1, label: '1 Hour' },
        { hours: 24, label: '24 Hours' },
        { hours: 168, label: '7 Days' }
      ];
      return `
        <div class="dufs-share-card">
          <div style="font-size:12px; color:var(--text-muted); text-align:center;">
            Anyone on your network with this link or QR code can view or download <strong>${escapeHtml(fname)}</strong> without a username or password.
          </div>
          <div class="dufs-share-qr-wrap">${qrHtml}</div>
          <div class="dufs-share-url-row">
            <input type="text" id="dufsShareUrlInp" class="dufs-share-url-input" readonly value="${escapeHtml(shareUrl)}">
            <button type="button" id="dufsShareCopyBtn" class="dufs-btn dufs-btn-primary" style="height:36px;padding:0 14px;">Copy</button>
          </div>
          <div style="width:100%; display:flex; align-items:center; justify-content:space-between; gap:6px; flex-wrap:wrap;">
            <div style="display:flex; align-items:center; gap:5px; flex-wrap:wrap;">
              ${expPresets.map(p => `<button type="button" class="dufs-speed-pill${p.hours === chosenHours ? ' is-active' : ''}" data-share-exp="${p.hours}">${p.label}</button>`).join('')}
            </div>
            <div style="display:flex; align-items:center; gap:6px;">
              <a href="${escapeHtml(shareUrl)}" target="_blank" rel="noopener noreferrer" class="dufs-btn dufs-btn-secondary" style="height:30px;padding:0 12px;font-size:11px;display:inline-flex;align-items:center;text-decoration:none;">Open</a>
              <button type="button" id="dufsShareRevokeBtn" class="dufs-btn dufs-btn-danger" style="height:30px;padding:0 12px;font-size:11px;">Revoke</button>
            </div>
          </div>
        </div>
      `;
    };

    const bindShareHandlers = () => {
      const bodyEl = document.getElementById('dufsModalBody');
      if (!bodyEl) return;
      document.getElementById('dufsShareCopyBtn')?.addEventListener('click', () => {
        const val = document.getElementById('dufsShareUrlInp')?.value || '';
        if (val) copyTextSafe(val, 'Public link copied!');
      });
      document.getElementById('dufsShareRevokeBtn')?.addEventListener('click', async () => {
        if (!activeToken) return;
        const dr = await wsdFetch('/files/share?token=' + encodeURIComponent(activeToken), { method: 'DELETE' });
        if (dr.ok) {
          showToast('Public link revoked');
          closeModal(false);
        }
      });
      bodyEl.querySelectorAll('[data-share-exp]').forEach(btn => {
        btn.addEventListener('click', async () => {
          const hrs = parseInt(btn.getAttribute('data-share-exp') || '0', 10) || 0;
          if (hrs === activeExpiryHours) return;
          const next = await createShare(hrs, activeToken);
          if (next && next.share) {
            activeToken = next.share.token || '';
            activeExpiryHours = hrs;
            bodyEl.innerHTML = renderBody(next, hrs);
            bindShareHandlers();
            showToast('Updated link expiry');
          }
        });
      });
    };

    openModal({
      title: 'Public Share Link',
      desc: fname + ' • No Password Required',
      hideCancel: true,
      saveLabel: 'Done',
      html: renderBody(first, 0)
    });
    bindShareHandlers();
  } catch (e) {
    showToast('Failed to open public share', 'error');
  }
}

async function openSharesManagerModal() {
  try {
    const res = await wsdFetch('/files/share');
    if (!res.ok) return;
    const data = await res.json();

    const renderList = (shares) => {
      if (!Array.isArray(shares) || shares.length === 0) {
        return '<div class="mn-empty-state">No active public links. Click the Share icon on any file to create a no-password link and QR code.</div>';
      }
      return '<div class="dufs-share-list">' + shares.map(s => {
        const shareUrl = buildPublicShareDisplayUrl(s);
        const expText = s.expires_at > 0 ? ('Expires ' + fmtDate(s.expires_at)) : 'Never expires';
        const dlText = (s.downloads || 0) + ' download' + (s.downloads === 1 ? '' : 's');
        return `
          <div class="dufs-share-item">
            <div class="dufs-share-item-info">
              <div class="dufs-share-item-name">${escapeHtml(s.name)}${s.missing ? ' <span style="color:var(--danger);font-size:10px;">(Missing)</span>' : ''}</div>
              <div class="dufs-share-item-meta">${escapeHtml(s.rel_path)} • ${escapeHtml(expText)} • ${escapeHtml(dlText)}</div>
            </div>
            <div class="dufs-share-item-actions">
              <button type="button" class="dufs-btn dufs-btn-secondary" data-sh-copy="${escapeHtml(shareUrl)}" style="height:28px;padding:0 10px;font-size:11px;">Copy</button>
              <a href="${escapeHtml(shareUrl)}" target="_blank" rel="noopener noreferrer" class="dufs-btn dufs-btn-secondary" style="height:28px;padding:0 10px;font-size:11px;display:inline-flex;align-items:center;text-decoration:none;">Open</a>
              <button type="button" class="dufs-btn dufs-btn-danger" data-sh-revoke="${escapeHtml(s.token)}" style="height:28px;padding:0 10px;font-size:11px;">Revoke</button>
            </div>
          </div>
        `;
      }).join('') + '</div>';
    };

    const bindHandlers = () => {
      const bodyEl = document.getElementById('dufsModalBody');
      if (!bodyEl) return;
      bodyEl.querySelectorAll('[data-sh-copy]').forEach(btn => {
        btn.addEventListener('click', () => copyTextSafe(btn.getAttribute('data-sh-copy') || '', 'Link copied!'));
      });
      bodyEl.querySelectorAll('[data-sh-revoke]').forEach(btn => {
        btn.addEventListener('click', async () => {
          const tok = btn.getAttribute('data-sh-revoke') || '';
          const dr = await wsdFetch('/files/share?token=' + encodeURIComponent(tok), { method: 'DELETE' });
          if (dr.ok) {
            showToast('Share link revoked');
            const r2 = await wsdFetch('/files/share', { silent: true });
            if (r2.ok) {
              const d2 = await r2.json();
              bodyEl.innerHTML = renderList(d2.shares || []);
              bindHandlers();
            }
          }
        });
      });
    };

    openModal({
      title: 'Public Share Links',
      desc: 'Active no-password share URLs on your network.',
      hideCancel: true,
      saveLabel: 'Close',
      html: renderList(data.shares || [])
    });
    bindHandlers();
  } catch (e) {
    showToast('Unable to load shared links', 'error');
  }
}

async function downloadSelectedZip() {
  const items = Array.from(selectedItems);
  if (items.length === 0) {
    showToast('Select files or folders first to download ZIP', 'error');
    return;
  }
  const archiveName = items.length === 1
    ? (items[0].split('/').pop() || 'archive') + '.zip'
    : 'maxnet_selected_' + items.length + '.zip';
  try {
    showToast('Preparing ZIP for ' + items.length + ' selected item(s)...');
    const checkRes = await wsdFetch('/files/zip?check=1', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ items, name: archiveName })
    });
    const d = await checkRes.json().catch(() => ({}));
    if (!checkRes.ok || d.status !== 'ok' || !d.ticket) {
      if (checkRes.status === 401) return;
      throw new Error(d.message || ('ZIP check failed (' + checkRes.status + ')'));
    }
    const form = document.createElement('form');
    form.method = 'POST';
    const ftSuffix = filesSessionToken ? ('?ft=' + encodeURIComponent(filesSessionToken)) : '';
    form.action = wsdBaseUrl() + '/files/zip' + ftSuffix;
    form.style.display = 'none';
    const inp = document.createElement('input');
    inp.type = 'hidden';
    inp.name = 'ticket';
    inp.value = d.ticket;
    form.appendChild(inp);
    document.body.appendChild(form);
    form.submit();
    form.remove();
    clearSelection();
  } catch (e) {
    showToast(e.message || 'Unable to create ZIP archive', 'error');
  }
}

function promptBulkTransfer(mode) {
  const items = Array.from(selectedItems);
  if (items.length === 0) return;
  pickerState = {
    mode: mode === 'move' ? 'move' : 'copy',
    items,
    path: getRelDir()
  };

  openModal({
    title: (pickerState.mode === 'move' ? 'Move ' : 'Copy ') + items.length + ' Item' + (items.length === 1 ? '' : 's'),
    desc: 'Select destination folder on USB storage.',
    saveLabel: pickerState.mode === 'move' ? 'Move Here' : 'Copy Here',
    html: `
      <div style="display:flex;flex-direction:column;gap:10px;">
        <div style="padding:8px 11px;border-radius:10px;background:var(--card-inner);border:1px solid var(--border-main);display:flex;justify-content:space-between;align-items:center;gap:8px;font-size:12px;">
          <span style="color:var(--text-dim);">Destination</span>
          <span id="dufsPickerPathLabel" style="font-family:var(--font-mono);font-weight:700;color:var(--mn-accent);">/</span>
        </div>
        <div style="display:flex;gap:6px;">
          <input type="text" id="dufsPickerNewFolderInp" class="dufs-input" placeholder="New folder name in destination..." style="padding:7px 10px;font-size:12px;">
          <button type="button" id="dufsPickerMkdirBtn" class="dufs-btn dufs-btn-ghost" style="height:34px;flex-shrink:0;">+ Folder</button>
        </div>
        <div id="dufsPickerList" class="dufs-fm-picker-list"><div class="mn-empty-state">Loading folders...</div></div>
      </div>
    `,
    onSave: executeBulkTransfer
  });

  document.getElementById('dufsPickerMkdirBtn')?.addEventListener('click', createPickerFolder);
  loadPickerDir(pickerState.path);
}

async function loadPickerDir(relDir) {
  const clean = String(relDir || '').replace(/^\/+|\/+$/g, '');
  pickerState.path = clean;
  const lbl = document.getElementById('dufsPickerPathLabel');
  const listEl = document.getElementById('dufsPickerList');
  if (lbl) lbl.textContent = clean ? '/' + clean : '/';
  if (!listEl) return;

  listEl.innerHTML = '<div class="mn-empty-state">Loading folders...</div>';
  try {
    const dirUrl = (clean ? itemUrlForRel(clean, true) : (window.location.origin + (DATA.uri_prefix || '/'))) + '?json';
    const res = await fetch(dirUrl);
    if (!res.ok) throw new Error('Unable to list folders');
    const json = await res.json();
    const dirs = (Array.isArray(json.paths) ? json.paths : [])
      .filter(p => String(p.path_type || '').toLowerCase().includes('dir') && String(p?.name || '') !== '.maxnet_trash');
    let html = '';
    if (clean) {
      const parent = clean.split('/').slice(0, -1).join('/');
      html += '<div class="dufs-fm-picker-row" data-pick-dir="' + escapeHtml(parent) + '">' + ICONS.back + '<span>.. (Parent Folder)</span></div>';
    }
    dirs.forEach(d => {
      const next = joinRel(clean, d.name);
      const blocked = pickerState.items.some(src => next === src || next.startsWith(src + '/'));
      html += '<div class="dufs-fm-picker-row" style="' + (blocked ? 'opacity:0.45;pointer-events:none;' : '') + '" data-pick-dir="' + escapeHtml(next) + '">' + ICONS.folder + '<span>' + escapeHtml(d.name) + '</span></div>';
    });
    if (!html) {
      html = '<div class="mn-empty-state">No subfolders here. Transferring directly into this folder.</div>';
    }
    listEl.innerHTML = html;
    listEl.querySelectorAll('[data-pick-dir]').forEach(el => {
      el.addEventListener('click', () => loadPickerDir(el.getAttribute('data-pick-dir') || ''));
    });
  } catch (e) {
    listEl.innerHTML = '<div class="mn-empty-state" style="color:#ef4444;">' + escapeHtml(e.message) + '</div>';
  }
}

async function createPickerFolder() {
  const inp = document.getElementById('dufsPickerNewFolderInp');
  const name = (inp?.value || '').trim().replace(/[\\/]/g, '');
  if (!name) return;
  const target = joinRel(pickerState.path, name);
  const res = await fetch(itemUrlForRel(target, true), { method: 'MKCOL' });
  if (!res.ok) {
    showToast('Unable to create folder (' + res.status + ')', 'error');
    return;
  }
  if (inp) inp.value = '';
  await loadPickerDir(target);
}

async function executeBulkTransfer() {
  const pairs = pickerState.items.map(src => ({
    src,
    dst: joinRel(pickerState.path, src.split('/').pop() || '')
  }));
  const res = await wsdFetch('/files/transfer', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode: pickerState.mode, items: pairs })
  });
  const d = await res.json().catch(() => ({}));
  if (!res.ok || d.status !== 'ok') {
    if (res.status === 401) return false;
    showToast(d.message || 'Transfer failed', 'error');
    return false;
  }
  showToast(d.message || 'Transfer complete');
  clearSelection();
  await reloadCurrentListing();
}

function readDroppedEntries(dataTransferItems) {
  const entries = [];
  for (let i = 0; i < dataTransferItems.length; i++) {
    const it = dataTransferItems[i];
    if (it && typeof it.webkitGetAsEntry === 'function') {
      const ent = it.webkitGetAsEntry();
      if (ent) entries.push(ent);
    }
  }
  if (entries.length === 0) return Promise.resolve(null);

  const collect = [];
  const walk = (entry, prefix) => new Promise((resolve) => {
    if (entry.isFile) {
      entry.file((file) => {
        collect.push({ file, relSubPath: joinRel(prefix, file.name) });
        resolve();
      }, () => resolve());
    } else if (entry.isDirectory) {
      const dirReader = entry.createReader();
      const nextPrefix = joinRel(prefix, entry.name);
      const readBatch = () => {
        dirReader.readEntries(async (children) => {
          if (!children || children.length === 0) {
            resolve();
            return;
          }
          for (const ch of children) {
            await walk(ch, nextPrefix);
          }
          readBatch();
        }, () => resolve());
      };
      readBatch();
    } else {
      resolve();
    }
  });

  return Promise.all(entries.map(e => walk(e, ''))).then(() => collect);
}

function bindDropZone() {
  const dz = document.getElementById('dufsDropZone');
  const overlay = document.getElementById('dufsDropOverlay');
  const hint = document.getElementById('dufsDropTargetHint');
  let dragDepth = 0;

  const updateDropHint = () => {
    const rel = getRelDir();
    if (hint) hint.textContent = 'Saving into: /' + (rel || ' (Root Folder)');
  };

  window.addEventListener('dragenter', (e) => {
    if (!e.dataTransfer || !Array.from(e.dataTransfer.types || []).includes('Files')) return;
    e.preventDefault();
    dragDepth++;
    updateDropHint();
    dz?.classList.add('dufs-fm-drop-active');
    overlay?.classList.remove('hidden');
  });

  window.addEventListener('dragover', (e) => {
    if (!e.dataTransfer || !Array.from(e.dataTransfer.types || []).includes('Files')) return;
    e.preventDefault();
  });

  window.addEventListener('dragleave', (e) => {
    if (dragDepth <= 0) return;
    dragDepth--;
    if (dragDepth <= 0) {
      dragDepth = 0;
      dz?.classList.remove('dufs-fm-drop-active');
      overlay?.classList.add('hidden');
    }
  });

  window.addEventListener('drop', async (e) => {
    e.preventDefault();
    dragDepth = 0;
    dz?.classList.remove('dufs-fm-drop-active');
    overlay?.classList.add('hidden');
    if (e.dataTransfer && e.dataTransfer.items && e.dataTransfer.items.length > 0) {
      const nested = await readDroppedEntries(e.dataTransfer.items);
      if (nested && nested.length > 0) {
        queueUploads(nested);
        return;
      }
    }
    if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length > 0) {
      queueUploads(Array.from(e.dataTransfer.files));
    }
  });
}

let lastQueueUiDomTs = 0;

function renderUploadQueueUi(forceList) {
  const bar = document.getElementById('dufsUploadBar');
  const lbl = document.getElementById('dufsUploadLabel');
  const statsEl = document.getElementById('dufsUploadStats');
  const pctEl = document.getElementById('dufsUploadPct');
  const fillEl = document.getElementById('dufsUploadFill');
  const listEl = document.getElementById('dufsUploadQueueList');
  if (!bar) return;

  if (uploadSessionItems.length === 0) {
    bar.classList.add('hidden');
    return;
  }
  bar.classList.remove('hidden');

  let totalBytes = 0;
  let loadedBytes = 0;
  let doneCount = 0;
  let pendingCount = 0;
  let activeItem = null;

  for (const it of uploadSessionItems) {
    if (it.status === 'error') continue;
    totalBytes += it.size;
    if (it.status === 'done') {
      loadedBytes += it.size;
      doneCount++;
    } else if (it.status === 'uploading') {
      loadedBytes += Math.min(it.size, it.loaded);
      activeItem = it;
    } else {
      pendingCount++;
    }
  }

  const totalCount = uploadSessionItems.length;
  const pct = totalBytes > 0 ? Math.min(100, Math.round((loadedBytes * 100) / totalBytes)) : 0;
  const remBytes = Math.max(0, totalBytes - loadedBytes);
  const etaSec = (uploadEmaBps > 2048 && remBytes > 0) ? Math.ceil(remBytes / uploadEmaBps) : 0;

  if (lbl) {
    if (activeItem) {
      lbl.textContent = 'Uploading (' + (doneCount + 1) + '/' + totalCount + '): ' + activeItem.name + (pendingCount > 0 ? ' • ' + pendingCount + ' queued' : '');
    } else {
      lbl.textContent = 'Queued ' + totalCount + ' file' + (totalCount === 1 ? '' : 's') + '...';
    }
  }
  if (statsEl) {
    const parts = [fmtSpeed(uploadEmaBps)];
    if (etaSec > 0) parts.push('~' + fmtEta(etaSec) + ' left');
    parts.push(fmtBytes(loadedBytes) + ' / ' + fmtBytes(totalBytes));
    statsEl.textContent = parts.join(' • ');
  }
  if (pctEl) pctEl.textContent = pct + '%';
  if (fillEl) fillEl.style.width = pct + '%';

  const now = Date.now();
  if (listEl && (forceList || now - lastQueueUiDomTs >= 180)) {
    lastQueueUiDomTs = now;
    listEl.classList.remove('hidden');
    const visibleItems = uploadSessionItems.slice(-40);
    listEl.innerHTML = visibleItems.map(it => {
      let badgeCls = 'is-pending';
      let badgeTxt = 'Queued';
      if (it.status === 'uploading') {
        badgeCls = 'is-active';
        const fp = it.size > 0 ? Math.round((it.loaded * 100) / it.size) : 0;
        badgeTxt = fp + '%';
      } else if (it.status === 'done') {
        badgeCls = 'is-done';
        badgeTxt = 'Done';
      } else if (it.status === 'error') {
        badgeCls = 'is-error';
        badgeTxt = 'Error';
      }
      return `
        <div class="dufs-uq-row">
          <span class="dufs-uq-name" title="${escapeHtml(it.relPath)}">${escapeHtml(it.name)}</span>
          <span class="dufs-uq-meta">
            <span>${escapeHtml(fmtBytes(it.size))}</span>
            <span class="dufs-uq-badge ${badgeCls}">${badgeTxt}</span>
          </span>
        </div>
      `;
    }).join('');
  }
}

function queueUploads(items) {
  const baseDir = getRelDir();
  if (!uploadActive) {
    uploadSessionItems = [];
    uploadQueue = [];
    uploadEmaBps = 0;
    uploadCancelled = false;
    uploadBatchStartMs = performance.now();
    createdDirsCache.clear();
  }

  let added = 0;
  items.forEach(entry => {
    let f = null;
    let relPath = '';
    if (entry && entry.file && entry.relSubPath) {
      f = entry.file;
      relPath = joinRel(baseDir, entry.relSubPath);
    } else if (entry instanceof File) {
      f = entry;
      const sub = (entry.webkitRelativePath || entry.name).replace(/^\/+/, '');
      relPath = joinRel(baseDir, sub);
    }
    if (!f) return;
    const rec = {
      id: ++uploadItemSeq,
      file: f,
      relPath: relPath,
      name: f.name || relPath.split('/').pop() || 'file',
      size: Number(f.size) || 0,
      loaded: 0,
      status: 'pending',
      error: ''
    };
    uploadQueue.push(rec);
    uploadSessionItems.push(rec);
    added++;
  });

  if (added === 0) return;
  if (uploadActive) {
    showToast('Added ' + added + ' file' + (added === 1 ? '' : 's') + ' to upload queue');
  }
  renderUploadQueueUi(true);

  if (!uploadActive && uploadQueue.length > 0) {
    processUploadQueue();
  }
}

function cancelUploads() {
  uploadCancelled = true;
  uploadQueue = [];
  uploadSessionItems = [];
  if (activeUploadXhr) {
    try { activeUploadXhr.abort(); } catch (e) {}
    activeUploadXhr = null;
  }
  const bar = document.getElementById('dufsUploadBar');
  if (bar) bar.classList.add('hidden');
  showToast('Upload cancelled');
}

async function ensureDirTree(relParent) {
  const clean = String(relParent || '').replace(/^\/+|\/+$/g, '');
  if (!clean) return;
  const parts = clean.split('/').filter(Boolean);
  let acc = '';
  for (const part of parts) {
    acc = joinRel(acc, part);
    if (createdDirsCache.has(acc)) continue;
    const res = await fetch(itemUrlForRel(acc, true), { method: 'MKCOL' });
    if (res.ok || res.status === 405 || res.status === 301) {
      createdDirsCache.add(acc);
    } else {
      throw new Error('Failed to create folder ' + acc + ' (' + res.status + ')');
    }
  }
}

async function processUploadQueue() {
  uploadActive = true;
  renderUploadQueueUi(true);

  let uploaded = 0;
  let failed = 0;
  try {
    while (uploadQueue.length > 0 && !uploadCancelled) {
      const rec = uploadQueue.shift();
      if (!rec) continue;
      rec.status = 'uploading';
      rec.loaded = 0;
      renderUploadQueueUi(true);

      try {
        const parentRel = rec.relPath.split('/').slice(0, -1).join('/');
        if (parentRel) await ensureDirTree(parentRel);
        if (uploadCancelled) break;

        const targetUrl = itemUrlForRel(rec.relPath, false);
        await new Promise((resolve, reject) => {
          const xhr = new XMLHttpRequest();
          activeUploadXhr = xhr;
          let lastLoaded = 0;
          let lastTs = performance.now();

          xhr.open('PUT', targetUrl, true);
          xhr.upload.onprogress = (ev) => {
            if (!ev.lengthComputable) return;
            rec.loaded = Math.min(rec.size || ev.total, ev.loaded);
            const now = performance.now();
            const dt = (now - lastTs) / 1000;
            const dBytes = ev.loaded - lastLoaded;
            if (dt >= 0.2 && dBytes >= 0) {
              const instBps = dBytes / dt;
              uploadEmaBps = uploadEmaBps > 0 ? (0.3 * instBps + 0.7 * uploadEmaBps) : instBps;
              lastLoaded = ev.loaded;
              lastTs = now;
            } else if (uploadEmaBps <= 0 && now > uploadBatchStartMs + 250) {
              uploadEmaBps = ev.loaded / ((now - uploadBatchStartMs) / 1000);
            }
            renderUploadQueueUi(false);
          };
          xhr.onload = () => {
            activeUploadXhr = null;
            if (xhr.status >= 200 && xhr.status < 300) resolve();
            else reject(new Error('HTTP ' + xhr.status));
          };
          xhr.onabort = () => {
            activeUploadXhr = null;
            resolve();
          };
          xhr.onerror = () => {
            activeUploadXhr = null;
            reject(new Error('Network error'));
          };
          xhr.send(rec.file);
        });

        if (!uploadCancelled) {
          rec.status = 'done';
          rec.loaded = rec.size;
          uploaded++;
        }
      } catch (err) {
        rec.status = 'error';
        rec.error = err.message || 'Failed';
        failed++;
      }
      renderUploadQueueUi(true);
    }

    if (!uploadCancelled) {
      if (failed > 0 && uploaded > 0) {
        showToast('Uploaded ' + uploaded + ' file(s), ' + failed + ' failed', 'error');
      } else if (failed > 0) {
        showToast('Upload failed (' + failed + ' file(s))', 'error');
      } else if (uploaded > 0) {
        showToast('Uploaded ' + uploaded + ' file' + (uploaded === 1 ? '' : 's'));
      }
    }
  } finally {
    activeUploadXhr = null;
    uploadActive = false;
    uploadCancelled = false;
    uploadQueue = [];
    uploadSessionItems = [];
    const bar = document.getElementById('dufsUploadBar');
    if (bar) bar.classList.add('hidden');
    await reloadCurrentListing();
    fetchStorageInfoQuiet();
  }
}

async function setupStandaloneEditorUi() {
  const url = baseUrl();
  const titleEl = document.getElementById('dufsEditorTitle');
  const dlBtn = document.getElementById('dufsEditorDownload');
  const saveBtn = document.getElementById('dufsEditorSave');
  const backBtn = document.getElementById('dufsEditorBackBtn');
  const editorEl = document.getElementById('editor');
  const notEdEl = document.getElementById('dufsNotEditable');

  const name = decodeURIComponent(url.split('/').filter(Boolean).pop() || 'File');
  if (titleEl) titleEl.textContent = name;
  if (dlBtn) dlBtn.href = url;
  if (backBtn) backBtn.href = url.split('/').slice(0, -1).join('/') + '/';

  if (!DATA.editable) {
    if (notEdEl) {
      notEdEl.classList.remove('hidden');
      notEdEl.textContent = 'Binary or large file cannot be edited directly here. Use Download instead.';
    }
    return;
  }

  editorEl?.classList.remove('hidden');
  if (DATA.kind === 'Edit' && DATA.allow_upload) {
    saveBtn?.classList.remove('hidden');
    saveBtn?.addEventListener('click', async () => {
      const res = await fetch(url, { method: 'PUT', body: editorEl?.value || '' });
      if (res.ok) showToast('Saved ' + name);
      else showToast('Failed to save file', 'error');
    });
  } else if (editorEl) {
    editorEl.readOnly = true;
  }

  try {
    const res = await fetch(url);
    if (res.ok && editorEl) editorEl.value = await res.text();
  } catch (e) {
    showToast('Failed to load file', 'error');
  }
}
