/* ==============================================================================
   MAXNET PORT 5000 FILE MANAGER (MATCHES IN-APP #acc-file-manager EXPERIENCE)
   ============================================================================== */

var DATA;
const PARAMS = Object.fromEntries(new URLSearchParams(window.location.search).entries());
const MAX_UPLOAD_CONCURRENCY = 1;
const selectedItems = new Set();

const ICONS = {
  folder: '<svg viewBox="0 0 24 24"><path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/></svg>',
  file: '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>',
  back: '<svg viewBox="0 0 24 24"><polyline points="15 18 9 12 15 6"/></svg>',
  download: '<svg viewBox="0 0 24 24"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>',
  edit: '<svg viewBox="0 0 24 24"><path d="M12 20h9"/><path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"/></svg>',
  trash: '<svg viewBox="0 0 24 24"><polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>'
};

let uploadQueue = [];
let uploadActive = false;
let modalConfirmCb = null;
let pickerState = { mode: 'copy', items: [], path: '' };
let cachedInfo = null;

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

function isTextExt(name) {
  return /\.(txt|log|conf|sh|md|csv|ini|yaml|yml|json|js|ts|css|html|xml)$/i.test(String(name || ''));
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

  titleEl.textContent = opts.title || 'MAXNET';
  descEl.textContent = opts.desc || '';
  bodyEl.innerHTML = opts.html || '';

  cancelBtn.classList.toggle('hidden', !!opts.hideCancel);
  cancelBtn.textContent = opts.cancelLabel || 'Cancel';
  saveBtn.textContent = opts.saveLabel || 'Confirm';
  saveBtn.className = 'dufs-btn ' + (opts.danger ? 'dufs-btn-danger' : 'dufs-btn-primary');
  modalConfirmCb = typeof opts.onSave === 'function' ? opts.onSave : null;

  overlay.classList.remove('hidden');
  const firstInp = bodyEl.querySelector('input, textarea');
  if (firstInp) {
    setTimeout(() => {
      firstInp.focus();
      if (firstInp.select && firstInp.tagName === 'INPUT') firstInp.select();
    }, 30);
  }
}

function closeModal() {
  const media = document.getElementById('dufsModalMediaPlayer');
  if (media) {
    try { media.pause(); } catch (e) {}
    try { media.removeAttribute('src'); media.load(); } catch (e) {}
  }
  modalConfirmCb = null;
  const overlay = document.getElementById('dufsModalOverlay');
  if (overlay) overlay.classList.add('hidden');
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

  document.getElementById('dufsModalCloseBtn')?.addEventListener('click', closeModal);
  document.getElementById('dufsModalCancelBtn')?.addEventListener('click', closeModal);
  document.getElementById('dufsModalOverlay')?.addEventListener('click', (e) => {
    if (e.target && e.target.id === 'dufsModalOverlay') closeModal();
  });
  document.getElementById('dufsModalSaveBtn')?.addEventListener('click', async () => {
    if (modalConfirmCb) {
      const keep = await modalConfirmCb();
      if (keep === false) return;
    }
    closeModal();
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
  document.getElementById('dufsBtnNewFolder')?.classList.toggle('hidden', !canUp);
  document.getElementById('dufsBtnNewFile')?.classList.toggle('hidden', !canUp);

  document.getElementById('dufsBtnUpload')?.addEventListener('click', () => {
    document.getElementById('dufsUploadInput')?.click();
  });
  document.getElementById('dufsUploadInput')?.addEventListener('change', (e) => {
    const files = e.target?.files;
    if (files && files.length > 0) queueUploads(Array.from(files));
    e.target.value = '';
  });

  if (canUp) bindDropZone();

  document.getElementById('dufsBtnNewFolder')?.addEventListener('click', promptNewFolder);
  document.getElementById('dufsBtnNewFile')?.addEventListener('click', promptNewFile);
  document.getElementById('dufsBtnSelectAll')?.addEventListener('click', toggleSelectAll);
  document.getElementById('dufsBtnRefresh')?.addEventListener('click', reloadCurrentListing);
  document.getElementById('dufsBtnInfo')?.addEventListener('click', openStorageInfoModal);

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
    const res = await fetch(wsdBaseUrl() + '/files/info', { credentials: 'include' });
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
        rootCrumb.textContent = d.mount_path.split('/').filter(Boolean).pop() || 'storage';
      }
    }
  } catch (e) {}
}

async function openStorageInfoModal() {
  if (!cachedInfo) await fetchStorageInfoQuiet();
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

function renderFileList() {
  const listEl = document.getElementById('dufsListContainer');
  const selAllBtn = document.getElementById('dufsBtnSelectAll');
  if (!listEl) return;

  const paths = Array.isArray(DATA?.paths) ? [...DATA.paths] : [];
  if (selAllBtn) selAllBtn.classList.toggle('hidden', paths.length === 0);

  paths.sort((a, b) => {
    const ad = String(a.path_type || '').toLowerCase().includes('dir') ? 0 : 1;
    const bd = String(b.path_type || '').toLowerCase().includes('dir') ? 0 : 1;
    if (ad !== bd) return ad - bd;
    return String(a.name || '').localeCompare(String(b.name || ''));
  });

  const relDir = getRelDir();
  let html = '';

  if (relDir && !PARAMS.q) {
    const upRel = relDir.split('/').slice(0, -1).join('/');
    const upHref = upRel ? itemUrlForRel(upRel, true) : (DATA.uri_prefix || '/');
    html += `
      <div class="setting-row-item setting-clickable-row" data-up-href="${escapeHtml(upHref)}">
        <div style="display:flex; align-items:center; gap:10px; min-width:0; flex:1;">
          <div class="dufs-fm-row-icon">${ICONS.back}</div>
          <div class="setting-label-col">
            <span class="setting-label-bold">.. (Parent Folder)</span>
            <span class="setting-label-sub">Back up one level</span>
          </div>
        </div>
      </div>
    `;
  }

  if (paths.length === 0) {
    html += '<div class="mn-empty-state">' + (PARAMS.q ? 'No matching files or folders found.' : 'This folder is empty. Upload files or create a new folder.') + '</div>';
    listEl.innerHTML = html;
    bindListRowEvents();
    return;
  }

  html += paths.map((item, idx) => {
    const isDir = String(item.path_type || '').toLowerCase().includes('dir');
    const name = String(item.name || '');
    const relPath = joinRel(relDir, name);
    const isSel = selectedItems.has(relPath);
    const sizeText = isDir ? 'Folder' : fmtBytes(item.size);
    const timeText = fmtDate(item.mtime);
    const meta = [sizeText, timeText].filter(Boolean).join(' • ');
    const dlHref = itemUrlForRel(relPath, false);

    return `
      <div class="setting-row-item setting-clickable-row${isSel ? ' is-fm-selected' : ''}" data-idx="${idx}" data-rel="${escapeHtml(relPath)}" data-dir="${isDir ? '1' : '0'}">
        <div style="display:flex; align-items:center; gap:10px; min-width:0; flex:1;">
          <label class="dufs-fm-check" data-stop="1" title="Select item">
            <input type="checkbox" ${isSel ? 'checked' : ''} data-sel-rel="${escapeHtml(relPath)}">
            <span></span>
          </label>
          <div class="dufs-fm-row-icon${isDir ? ' is-dir' : ''}">${isDir ? ICONS.folder : ICONS.file}</div>
          <div class="setting-label-col">
            <span class="setting-label-bold">${escapeHtml(name)}</span>
            <span class="setting-label-sub">${escapeHtml(meta)}</span>
          </div>
        </div>
        <div class="dufs-fm-item-actions" data-stop="1">
          ${!isDir ? '<a class="dufs-fm-mini-btn" title="Download" href="' + escapeHtml(dlHref) + '" download>' + ICONS.download + '</a>' : ''}
          ${(DATA.allow_upload && DATA.allow_delete) ? '<button type="button" class="dufs-fm-mini-btn" title="Rename" data-act="rename" data-rel="' + escapeHtml(relPath) + '">' + ICONS.edit + '</button>' : ''}
          ${DATA.allow_delete ? '<button type="button" class="dufs-fm-mini-btn is-danger" title="Delete" data-act="delete" data-rel="' + escapeHtml(relPath) + '">' + ICONS.trash + '</button>' : ''}
        </div>
      </div>
    `;
  }).join('');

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
    chk.addEventListener('change', (e) => {
      const rel = chk.getAttribute('data-sel-rel') || '';
      if (!rel) return;
      if (e.target.checked) selectedItems.add(rel);
      else selectedItems.delete(rel);
      chk.closest('.setting-row-item')?.classList.toggle('is-fm-selected', !!e.target.checked);
      updateSelectionBar();
    });
  });

  listEl.querySelectorAll('button[data-act="rename"]').forEach(btn => {
    btn.addEventListener('click', () => promptRename(btn.getAttribute('data-rel') || ''));
  });
  listEl.querySelectorAll('button[data-act="delete"]').forEach(btn => {
    btn.addEventListener('click', () => promptDeleteSingle(btn.getAttribute('data-rel') || ''));
  });

  listEl.querySelectorAll('.setting-row-item[data-rel]').forEach(row => {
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

  const n = selectedItems.size;
  const total = Array.isArray(DATA?.paths) ? DATA.paths.length : 0;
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
  const paths = Array.isArray(DATA?.paths) ? DATA.paths : [];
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
  renderFileList();
  updateSelectionBar();
}

async function openItem(relPath, isDir) {
  if (isDir) {
    window.location.href = itemUrlForRel(relPath, true);
    return;
  }
  const fname = relPath.split('/').pop() || '';
  const directUrl = itemUrlForRel(relPath, false);

  if (isTextExt(fname)) {
    try {
      const res = await fetch(directUrl);
      if (!res.ok) throw new Error('Unable to read file');
      const txt = await res.text();
      const canSave = !!DATA.allow_upload;
      openModal({
        title: fname,
        desc: canSave ? 'Edit file and save directly back to USB storage.' : 'Read-only preview.',
        saveLabel: canSave ? 'Save' : 'Close',
        hideCancel: !canSave,
        html: '<textarea id="dufsModalTextArea" class="dufs-input" rows="13" ' + (canSave ? '' : 'readonly') + ' style="font-family:var(--font-mono);font-size:12px;">' + escapeHtml(txt) + '</textarea>',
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
    return;
  }

  if (isImageExt(fname) || isMediaExt(fname)) {
    const streamUrl = wsdBaseUrl() + '/files/stream?path=' + encodeURIComponent(relPath);
    let bodyHtml = '';
    if (isImageExt(fname)) {
      bodyHtml = '<img src="' + escapeHtml(directUrl) + '" alt="' + escapeHtml(fname) + '" style="max-width:100%;max-height:62vh;border-radius:10px;display:block;margin:0 auto;object-fit:contain;">';
    } else if (isVideoExt(fname)) {
      bodyHtml = `
        <video id="dufsModalMediaPlayer" src="${escapeHtml(streamUrl)}" controls autoplay playsinline preload="metadata" onerror="if(!this.dataset.fb){this.dataset.fb='1';this.src='${escapeHtml(directUrl)}';}" style="width:100%;max-height:60vh;border-radius:10px;background:#000;display:block;"></video>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;margin-top:10px;flex-wrap:wrap;">
          <span style="font-size:11px;color:var(--text-dim);">HTTP 206 progressive range streaming</span>
          <a href="${escapeHtml(directUrl)}" download="${escapeHtml(fname)}" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 12px;font-size:11px;">Download File</a>
        </div>
      `;
    } else {
      bodyHtml = '<audio id="dufsModalMediaPlayer" src="' + escapeHtml(streamUrl) + '" controls autoplay preload="metadata" onerror="if(!this.dataset.fb){this.dataset.fb=\'1\';this.src=\'' + escapeHtml(directUrl) + '\';}" style="width:100%;"></audio>';
    }
    openModal({
      title: fname,
      desc: isImageExt(fname) ? 'Image Preview' : 'USB Storage Media Stream (Instant Seek Enabled)',
      hideCancel: true,
      saveLabel: 'Close',
      html: '<div style="padding:8px;border-radius:12px;background:var(--card-inner);border:1px solid var(--border-main);">' + bodyHtml + '</div>'
    });
    return;
  }

  const a = document.createElement('a');
  a.href = directUrl;
  a.download = fname;
  document.body.appendChild(a);
  a.click();
  a.remove();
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
  const name = relPath.split('/').pop() || relPath;
  openModal({
    title: 'Delete Item',
    desc: 'This permanently removes the selected item from USB storage.',
    saveLabel: 'Delete',
    danger: true,
    html: '<div style="font-size:13px;">Delete <strong>' + escapeHtml(name) + '</strong>?</div>',
    onSave: async () => {
      const res = await fetch(itemUrlForRel(relPath, false), { method: 'DELETE' });
      if (!res.ok) {
        showToast('Delete failed (' + res.status + ')', 'error');
        return false;
      }
      selectedItems.delete(relPath);
      showToast('Deleted ' + name);
      await reloadCurrentListing();
    }
  });
}

function promptDeleteSelected() {
  const items = Array.from(selectedItems);
  if (items.length === 0) return;
  openModal({
    title: 'Delete Selected Items',
    desc: 'This permanently deletes all chosen files and folders.',
    saveLabel: 'Delete ' + items.length,
    danger: true,
    html: '<div style="font-size:13px;">Delete <strong>' + items.length + '</strong> selected item' + (items.length === 1 ? '' : 's') + ' from USB storage?</div>',
    onSave: async () => {
      let okCnt = 0;
      for (const rel of items) {
        const res = await fetch(itemUrlForRel(rel, false), { method: 'DELETE' });
        if (res.ok) {
          okCnt++;
          selectedItems.delete(rel);
        }
      }
      showToast('Deleted ' + okCnt + ' item(s)');
      await reloadCurrentListing();
    }
  });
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
  const base = wsdBaseUrl();
  try {
    showToast('Preparing ZIP for ' + items.length + ' selected item(s)...');
    const checkRes = await fetch(base + '/files/zip?check=1', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ items, name: archiveName })
    });
    const d = await checkRes.json().catch(() => ({}));
    if (!checkRes.ok || d.status !== 'ok' || !d.ticket) {
      throw new Error(d.message || ('ZIP check failed (' + checkRes.status + ')'));
    }
    const form = document.createElement('form');
    form.method = 'POST';
    form.action = base + '/files/zip';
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
    const dirs = (Array.isArray(json.paths) ? json.paths : []).filter(p => String(p.path_type || '').toLowerCase().includes('dir'));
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
  const res = await fetch(wsdBaseUrl() + '/files/transfer', {
    method: 'POST',
    credentials: 'include',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode: pickerState.mode, items: pairs })
  });
  const d = await res.json().catch(() => ({}));
  if (!res.ok || d.status !== 'ok') {
    showToast(d.message || 'Transfer failed', 'error');
    return false;
  }
  showToast(d.message || 'Transfer complete');
  clearSelection();
  await reloadCurrentListing();
}

function bindDropZone() {
  const dz = document.getElementById('dufsDropZone');
  if (!dz) return;
  ['dragover', 'dragenter'].forEach(ev => {
    dz.addEventListener(ev, (e) => {
      e.preventDefault();
      e.stopPropagation();
      dz.classList.add('dufs-fm-drop-active');
    });
  });
  ['dragleave', 'drop'].forEach(ev => {
    dz.addEventListener(ev, (e) => {
      e.preventDefault();
      e.stopPropagation();
      dz.classList.remove('dufs-fm-drop-active');
    });
  });
  dz.addEventListener('drop', (e) => {
    if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length > 0) {
      queueUploads(Array.from(e.dataTransfer.files));
    }
  });
}

function queueUploads(files) {
  uploadQueue.push(...files);
  if (!uploadActive) processUploadQueue();
}

async function processUploadQueue() {
  uploadActive = true;
  const bar = document.getElementById('dufsUploadBar');
  const lbl = document.getElementById('dufsUploadLabel');
  const pct = document.getElementById('dufsUploadPct');
  const fill = document.getElementById('dufsUploadFill');
  if (bar) bar.classList.remove('hidden');

  let uploaded = 0;
  try {
    while (uploadQueue.length > 0) {
      const file = uploadQueue.shift();
      const targetUrl = itemUrlInCurrent(file.name, false);
      if (lbl) lbl.textContent = 'Uploading ' + file.name + '...';
      if (pct) pct.textContent = '0%';
      if (fill) fill.style.width = '0%';

      await new Promise((resolve, reject) => {
        const xhr = new XMLHttpRequest();
        xhr.open('PUT', targetUrl, true);
        xhr.upload.onprogress = (ev) => {
          if (ev.lengthComputable && ev.total > 0) {
            const p = Math.round((ev.loaded * 100) / ev.total);
            if (pct) pct.textContent = p + '%';
            if (fill) fill.style.width = p + '%';
          }
        };
        xhr.onload = () => {
          if (xhr.status >= 200 && xhr.status < 300) resolve();
          else reject(new Error('Upload failed (' + xhr.status + ')'));
        };
        xhr.onerror = () => reject(new Error('Network upload error'));
        xhr.send(file);
      });
      uploaded++;
    }
    if (uploaded > 0) showToast('Uploaded ' + uploaded + ' file(s)');
  } catch (e) {
    showToast(e.message || 'Upload failed', 'error');
  } finally {
    uploadActive = false;
    if (bar) bar.classList.add('hidden');
    await reloadCurrentListing();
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
