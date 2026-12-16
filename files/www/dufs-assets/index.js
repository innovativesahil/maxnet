/* ==============================================================================
   MAXNET PORT 5000 STANDALONE FILE EXPLORER
   ============================================================================== */

var DATA;
let PARAMS = Object.fromEntries(new URLSearchParams(window.location.search).entries());
const MAX_UPLOAD_CONCURRENCY = 2;
const RENDER_CHUNK_SIZE = 120;
const selectedItems = new Set();

function syncParamsFromUrl() {
  PARAMS = Object.fromEntries(new URLSearchParams(window.location.search).entries());
}

const ICONS = {
  folder: '<svg viewBox="0 0 24 24" class="dufs-icon-filled"><path d="M2 6.5A2.5 2.5 0 0 1 4.5 4h4.1c.68 0 1.32.32 1.72.86L11.7 6.5H19.5A2.5 2.5 0 0 1 22 9v8.5A2.5 2.5 0 0 1 19.5 20h-15A2.5 2.5 0 0 1 2 17.5V6.5z" fill="currentColor" opacity="0.34"/><path d="M2 9.2A1.7 1.7 0 0 1 3.7 7.5h16.6A1.7 1.7 0 0 1 22 9.2v8.3A2.5 2.5 0 0 1 19.5 20h-15A2.5 2.5 0 0 1 2 17.5V9.2z" fill="currentColor" opacity="0.95"/></svg>',
  dir: '<svg viewBox="0 0 24 24" class="dufs-icon-filled"><path d="M2 6.5A2.5 2.5 0 0 1 4.5 4h4.1c.68 0 1.32.32 1.72.86L11.7 6.5H19.5A2.5 2.5 0 0 1 22 9v8.5A2.5 2.5 0 0 1 19.5 20h-15A2.5 2.5 0 0 1 2 17.5V6.5z" fill="currentColor" opacity="0.34"/><path d="M2 9.2A1.7 1.7 0 0 1 3.7 7.5h16.6A1.7 1.7 0 0 1 22 9.2v8.3A2.5 2.5 0 0 1 19.5 20h-15A2.5 2.5 0 0 1 2 17.5V9.2z" fill="currentColor" opacity="0.95"/></svg>',
  usb: '<svg viewBox="0 0 24 24"><path d="M8.5 8V3.5A1.5 1.5 0 0 1 10 2h4a1.5 1.5 0 0 1 1.5 1.5V8"/><line x1="10.8" y1="4.8" x2="10.8" y2="6.2"/><line x1="13.2" y1="4.8" x2="13.2" y2="6.2"/><rect x="6" y="8" width="12" height="13.5" rx="3"/><line x1="10" y1="13" x2="14" y2="13"/><line x1="10" y1="16.5" x2="14" y2="16.5"/></svg>',
  video: '<svg viewBox="0 0 24 24"><rect x="2.5" y="4" width="19" height="16" rx="3"/><polygon points="10 8.5 16 12 10 15.5 10 8.5" fill="currentColor"/></svg>',
  audio: '<svg viewBox="0 0 24 24"><path d="M9 18V5l11-2v13"/><circle cx="6" cy="18" r="2.8" fill="currentColor"/><circle cx="17.5" cy="16" r="2.8" fill="currentColor"/></svg>',
  image: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="8.8" cy="8.8" r="1.7" fill="currentColor"/><path d="m21 15-4.5-4.5a2 2 0 0 0-2.83 0L5 19"/></svg>',
  svg: '<svg viewBox="0 0 24 24"><path d="M12 19l7-7 3 3-7 7-3-3z"/><path d="M18 13l-1.5-7.5L2 2l3.5 14.5L13 18l5-5z"/><path d="M2 2l7.6 7.6"/><circle cx="11" cy="11" r="2"/></svg>',
  apk: '<svg viewBox="0 0 24 24"><path d="M6.5 10.5a5.5 5.5 0 0 1 11 0Z" fill="currentColor" opacity="0.24"/><path d="M6.5 10.5a5.5 5.5 0 0 1 11 0"/><line x1="8.5" y1="3.5" x2="9.8" y2="5.6"/><line x1="15.5" y1="3.5" x2="14.2" y2="5.6"/><circle cx="10" cy="8.2" r="0.9" fill="currentColor" stroke="none"/><circle cx="14" cy="8.2" r="0.9" fill="currentColor" stroke="none"/><rect x="6.5" y="10.5" width="11" height="8" rx="2"/><line x1="4" y1="11.5" x2="4" y2="16"/><line x1="20" y1="11.5" x2="20" y2="16"/><line x1="10" y1="18.5" x2="10" y2="21.5"/><line x1="14" y1="18.5" x2="14" y2="21.5"/></svg>',
  pkg: '<svg viewBox="0 0 24 24"><path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/></svg>',
  arc: '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><path d="M10 6h2M12 8.5h-2M10 11h2M12 13.5h-2"/><rect x="9.5" y="15.5" width="3" height="3.5" rx="0.8"/></svg>',
  disk: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9.5"/><circle cx="12" cy="12" r="2.8"/><path d="M12 5.5a6.5 6.5 0 0 1 6.5 6.5"/></svg>',
  pdf: '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><path d="M8 15c1.5-2 3-4.5 3.5-6 .4 2 2 4.5 4.5 5.5-2.5.3-5.5 1-8 .5z"/></svg>',
  sheet: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="2"/><line x1="3" y1="9" x2="21" y2="9"/><line x1="3" y1="15" x2="21" y2="15"/><line x1="9" y1="3" x2="9" y2="21"/><line x1="15" y1="9" x2="15" y2="21"/></svg>',
  ppt: '<svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="13" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/><path d="M8 12l3-3 2.5 2 3-3"/></svg>',
  doc: '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="8" y1="13" x2="16" y2="13"/><line x1="8" y1="17" x2="13" y2="17"/></svg>',
  html: '<svg viewBox="0 0 24 24"><polyline points="8 8 3 12 8 16"/><polyline points="16 8 21 12 16 16"/><line x1="14" y1="5" x2="10" y2="19"/></svg>',
  css: '<svg viewBox="0 0 24 24"><path d="M8 4c-2 0-3 1-3 3v3c0 1.2-1 2-2 2 1 0 2 .8 2 2v3c0 2 1 3 3 3"/><path d="M16 4c2 0 3 1 3 3v3c0 1.2 1 2 2 2-1 0-2 .8-2 2v3c0 2-1 3-3 3"/></svg>',
  js: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="3"/><path d="M10 10v5a2 2 0 0 1-2 2c-1 0-1.6-.4-2-1"/><path d="M17.5 11.2c-.3-.7-1-1.2-2-1.2-1.2 0-2 .8-2 1.8 0 1.1.8 1.5 2.1 1.9 1.2.4 2 .8 2 1.9 0 1.2-1 2-2.3 2-1.1 0-1.9-.5-2.3-1.3"/></svg>',
  ts: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="3"/><line x1="6.5" y1="10" x2="12" y2="10"/><line x1="9.25" y1="10" x2="9.25" y2="17.5"/><path d="M17.5 11.2c-.3-.7-1-1.2-2-1.2-1.2 0-2 .8-2 1.8 0 1.1.8 1.5 2.1 1.9 1.2.4 2 .8 2 1.9 0 1.2-1 2-2.3 2-1.1 0-1.9-.5-2.3-1.3"/></svg>',
  json: '<svg viewBox="0 0 24 24"><path d="M8 4c-1.8 0-2.5 1-2.5 2.8v2.7c0 1.2-.8 2.1-2 2.5 1.2.4 2 1.3 2 2.5v2.7C5.5 19 6.2 20 8 20"/><path d="M16 4c1.8 0 2.5 1 2.5 2.8v2.7c0 1.2.8 2.1 2 2.5-1.2.4-2 1.3-2 2.5v2.7c0 1.8-.7 2.8-2.5 2.8"/><circle cx="12" cy="12" r="1.2" fill="currentColor"/></svg>',
  md: '<svg viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M6.5 15V9l2.5 3 2.5-3v6"/><path d="M16.5 9v6"/><polyline points="14.5 13 16.5 15 18.5 13"/></svg>',
  shell: '<svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="16" rx="3"/><polyline points="7.5 9.5 11 12.5 7.5 15.5"/><line x1="12.5" y1="15.5" x2="16.5" y2="15.5"/></svg>',
  py: '<svg viewBox="0 0 24 24"><path d="M11.8 3H9.5A2.5 2.5 0 0 0 7 5.5V8h5v1H6.5A2.5 2.5 0 0 0 4 11.5v2A2.5 2.5 0 0 0 6.5 16H8v-2.2A2.3 2.3 0 0 1 10.3 11.5h3.4A1.8 1.8 0 0 0 15.5 9.7V5.5A2.5 2.5 0 0 0 13 3Z"/><path d="M12.2 21h2.3A2.5 2.5 0 0 0 17 18.5V16h-5v-1h5.5a2.5 2.5 0 0 0 2.5-2.5v-2A2.5 2.5 0 0 0 17.5 8H16v2.2a2.3 2.3 0 0 1-2.3 2.3h-3.4A1.8 1.8 0 0 0 8.5 14.3v4.2A2.5 2.5 0 0 0 11 21Z"/><circle cx="9.8" cy="5.5" r="0.8" fill="currentColor" stroke="none"/><circle cx="14.2" cy="18.5" r="0.8" fill="currentColor" stroke="none"/></svg>',
  cfg: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>',
  db: '<svg viewBox="0 0 24 24"><ellipse cx="12" cy="5.5" rx="7.5" ry="3"/><path d="M4.5 5.5v13c0 1.66 3.36 3 7.5 3s7.5-1.34 7.5-3v-13"/><path d="M4.5 12c0 1.66 3.36 3 7.5 3s7.5-1.34 7.5-3"/></svg>',
  sec: '<svg viewBox="0 0 24 24"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="M9.5 12l2 2 3.5-3.5"/></svg>',
  font: '<svg viewBox="0 0 24 24"><path d="M4 19L9.5 5h1.5L16.5 19"/><line x1="6" y1="14.5" x2="14.5" y2="14.5"/><path d="M17.5 19v-5.5a2 2 0 0 1 4 0V19"/><line x1="17.5" y1="16.8" x2="21.5" y2="16.8"/></svg>',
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
  list: '<svg viewBox="0 0 24 24"><line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><line x1="3" y1="6" x2="3.01" y2="6"/><line x1="3" y1="12" x2="3.01" y2="12"/><line x1="3" y1="18" x2="3.01" y2="18"/></svg>',
  more: '<svg viewBox="0 0 24 24"><circle cx="12" cy="5" r="1.5" fill="currentColor"/><circle cx="12" cy="12" r="1.5" fill="currentColor"/><circle cx="12" cy="19" r="1.5" fill="currentColor"/></svg>',
  check: '<svg viewBox="0 0 24 24"><polyline points="20 6 9 17 4 12"/></svg>',
  info: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>'
};

const EXT_CATEGORY_MAP = {
  video: new Set(['mp4', 'mkv', 'webm', 'mov', 'avi', 'm4v', 'ts', '3gp', 'flv', 'wmv']),
  audio: new Set(['mp3', 'wav', 'ogg', 'm4a', 'flac', 'aac', 'opus', 'wma', 'mid']),
  svg: new Set(['svg', 'svgz']),
  image: new Set(['png', 'jpg', 'jpeg', 'webp', 'gif', 'bmp', 'avif', 'ico', 'heic', 'tif', 'tiff']),
  apk: new Set(['apk', 'xapk', 'apks', 'aab']),
  pkg: new Set(['ipk', 'deb', 'rpm', 'exe', 'msi', 'appimage', 'dmg']),
  arc: new Set(['zip', 'tar', 'gz', 'tgz', 'xz', 'bz2', '7z', 'rar', 'zst', 'lz4']),
  disk: new Set(['iso', 'img', 'bin', 'rom', 'trx', 'itb', 'vhd', 'vmdk']),
  pdf: new Set(['pdf']),
  sheet: new Set(['csv', 'xls', 'xlsx', 'ods', 'tsv']),
  ppt: new Set(['ppt', 'pptx', 'odp', 'key']),
  doc: new Set(['doc', 'docx', 'odt', 'rtf', 'txt', 'log']),
  html: new Set(['html', 'htm', 'xhtml']),
  css: new Set(['css', 'scss', 'sass', 'less']),
  js: new Set(['js', 'mjs', 'cjs', 'jsx']),
  ts: new Set(['ts', 'tsx']),
  json: new Set(['json', 'jsonc', 'geojson']),
  md: new Set(['md', 'markdown', 'mdx']),
  shell: new Set(['sh', 'bash', 'ash', 'zsh', 'bat', 'ps1']),
  py: new Set(['py', 'pyw', 'ipynb']),
  cfg: new Set(['yaml', 'yml', 'toml', 'ini', 'conf', 'cfg', 'env', 'xml', 'properties', 'uci']),
  db: new Set(['sql', 'db', 'sqlite', 'sqlite3']),
  sec: new Set(['pem', 'crt', 'cer', 'key', 'pub', 'p12', 'pfx', 'asc']),
  font: new Set(['ttf', 'otf', 'woff', 'woff2', 'eot']),
  code: new Set(['go', 'c', 'h', 'cpp', 'hpp', 'rs', 'java', 'kt', 'php', 'rb', 'lua', 'uc', 'swift'])
};

let showSystemFiles = (function () {
  try { return localStorage.getItem('dufs_show_system') === '1'; } catch (e) { return false; }
})();
let viewMode = (function () {
  try { return localStorage.getItem('dufs_view_mode') || 'list'; } catch (e) { return 'list'; }
})();

let uploadQueue = [];
let uploadSessionItems = [];
let uploadItemSeq = 0;
let uploadEmaBps = 0;
let uploadSpeedSamples = [];
let uploadBatchStartMs = 0;
let uploadActive = false;
let uploadCancelled = false;
const activeXhrs = new Map();
const createdDirsCache = new Set();
let modalConfirmCb = null;
let modalCancelCb = null;
let modalBeforeCloseCb = null;
let pickerState = { mode: 'copy', items: [], path: '' };
let cachedInfo = null;
let lastClickedIdx = -1;
let visibleOrderedRels = [];
let imagePreviewState = { list: [], index: -1, zoom: 1 };
let localSearchQuery = '';
let searchRecursive = !!PARAMS.q;
let searchDebounceTimer = null;
let activeThumbObserver = null;
const activeThumbUrls = new Set();
let listRenderSeq = 0;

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
  return window.location.origin;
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
  return /\.(txt|log|conf|sh|bash|md|csv|ini|ya?ml|json|js|mjs|ts|tsx|jsx|css|html?|xml|svg|go|py|rs|c|h|cpp|sql|toml|env|cfg)$/i.test(String(name || ''));
}

function isHtmlDocExt(name) {
  return /\.html?$/i.test(String(name || ''));
}

function isPdfExt(name) {
  return /\.pdf$/i.test(String(name || ''));
}

function isNewTabDocExt(name) {
  return /\.(txt|log|conf|sh|md|csv|ini|ya?ml|json|js|ts|css|html?|xml|pdf|svg)$/i.test(String(name || ''));
}

function formatHttpErr(status, fallbackMsg) {
  const s = Number(status) || 0;
  if (s === 401) {
    setTimeout(() => {
      window.location.href = '/_auth/login?next=' + encodeURIComponent(window.location.pathname + window.location.search);
    }, 350);
    return 'Session expired, redirecting to login...';
  }
  if (s === 403) return 'Permission denied (Read-Only mode active)';
  if (s === 507) return 'Insufficient storage space on USB drive (507)';
  return fallbackMsg || ('Request failed (HTTP ' + s + ')');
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

function isSystemHiddenName(name) {
  const n = String(name || '');
  if (!n) return false;
  if (n === '.maxnet_trash') return true;
  if (n === 'lost+found' || n === '.DS_Store' || n === 'System Volume Information' || n === 'Thumbs.db') return true;
  if (n.startsWith('.Trash') || n.startsWith('._')) return true;
  return false;
}

function isVisiblePathEntry(item) {
  const n = String(item?.name || '');
  if (!n || n === '.maxnet_trash') return false;
  if (!showSystemFiles && isSystemHiddenName(n)) return false;
  return true;
}

function isThumbImageExt(name) {
  return /\.(jpe?g|png|gif|webp)$/i.test(String(name || ''));
}

function formatParentFolderLabel(rel) {
  const s = String(rel || '').replace(/^\/+|\/+$/g, '');
  const idx = s.lastIndexOf('/');
  if (idx <= 0) return 'Root folder';
  return '/' + s.slice(0, idx);
}

let toastTimer = null;
let modalSeq = 0;
function showToast(msg, typeOrOpts) {
  const el = document.getElementById('dufsToast');
  if (!el) return;
  const opts = (typeof typeOrOpts === 'object' && typeOrOpts !== null)
    ? typeOrOpts
    : { type: typeOrOpts };

  el.innerHTML = '';
  const txt = document.createElement('span');
  txt.className = 'dufs-toast-msg';
  txt.textContent = String(msg || '');
  el.appendChild(txt);

  if (opts.actionLabel && typeof opts.onAction === 'function') {
    const actBtn = document.createElement('button');
    actBtn.type = 'button';
    actBtn.className = 'dufs-toast-action';
    actBtn.textContent = opts.actionLabel;
    actBtn.addEventListener('click', () => {
      clearTimeout(toastTimer);
      el.classList.add('hidden');
      opts.onAction();
    });
    el.appendChild(actBtn);
  }

  const closeBtn = document.createElement('button');
  closeBtn.type = 'button';
  closeBtn.className = 'dufs-toast-close';
  closeBtn.setAttribute('aria-label', 'Dismiss');
  closeBtn.innerHTML = '&times;';
  closeBtn.addEventListener('click', () => {
    clearTimeout(toastTimer);
    el.classList.add('hidden');
  });
  el.appendChild(closeBtn);

  el.classList.remove('hidden', 'is-error');
  if (opts.type === 'error') el.classList.add('is-error');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.add('hidden'), opts.actionLabel ? 5500 : 3400);
}

function attachBottomSheetDrag(sheetEl, onDismiss) {
  if (!sheetEl || sheetEl.dataset.dragBound) return;
  sheetEl.dataset.dragBound = '1';
  let startY = 0;
  let curDy = 0;
  let tracking = false;
  sheetEl.addEventListener('touchstart', (e) => {
    if (window.innerWidth >= 768) return;
    if (e.touches.length !== 1) return;
    const isHandle = !!e.target.closest?.('.dufs-menu-sheet-handle, .dufs-menu-sheet-head, .dufs-modal-head, .dufs-row-sheet-head');
    if (!isHandle && sheetEl.scrollTop > 4) return;
    startY = e.touches[0].clientY;
    curDy = 0;
    tracking = true;
    sheetEl.style.transition = 'none';
  }, { passive: true });
  sheetEl.addEventListener('touchmove', (e) => {
    if (!tracking || e.touches.length !== 1) return;
    const dy = e.touches[0].clientY - startY;
    if (dy > 0) {
      curDy = dy;
      sheetEl.style.transform = 'translateY(' + Math.round(dy) + 'px)';
    }
  }, { passive: true });
  const endDrag = () => {
    if (!tracking) return;
    tracking = false;
    sheetEl.style.transition = 'transform 0.2s cubic-bezier(0.32, 0.72, 0, 1)';
    if (curDy > 80) {
      sheetEl.style.transform = 'translateY(100%)';
      setTimeout(() => {
        sheetEl.style.transform = '';
        sheetEl.style.transition = '';
        if (typeof onDismiss === 'function') onDismiss();
      }, 170);
    } else {
      sheetEl.style.transform = '';
      setTimeout(() => { sheetEl.style.transition = ''; }, 200);
    }
  };
  sheetEl.addEventListener('touchend', endDrag, { passive: true });
  sheetEl.addEventListener('touchcancel', endDrag, { passive: true });
}

function openModal(opts) {
  const overlay = document.getElementById('dufsModalOverlay');
  const titleEl = document.getElementById('dufsModalTitle');
  const descEl = document.getElementById('dufsModalDesc');
  const bodyEl = document.getElementById('dufsModalBody');
  const footEl = document.getElementById('dufsModalFoot');
  const cancelBtn = document.getElementById('dufsModalCancelBtn');
  const saveBtn = document.getElementById('dufsModalSaveBtn');
  if (!overlay) return;

  imagePreviewState = { list: [], index: -1, zoom: 1 };
  overlay.dataset.seq = String(++modalSeq);
  overlay.classList.toggle('is-sheet', !!opts.isSheet);
  const dlg = overlay.querySelector('.dufs-modal-dialog');
  if (dlg) {
    dlg.style.transform = '';
    if (opts.isSheet) attachBottomSheetDrag(dlg, () => closeModal(false));
  }
  titleEl.textContent = opts.title || 'MAXNET';
  descEl.textContent = opts.desc || '';
  bodyEl.innerHTML = opts.html || '';

  if (footEl) footEl.classList.toggle('hidden', !!opts.hideFooter);
  cancelBtn.classList.toggle('hidden', !!opts.hideCancel);
  cancelBtn.textContent = opts.cancelLabel || 'Cancel';
  saveBtn.textContent = opts.saveLabel || 'Confirm';
  saveBtn.className = 'dufs-btn ' + (opts.danger ? 'dufs-btn-danger' : 'dufs-btn-primary') + (opts.hideSave ? ' hidden' : '');
  modalConfirmCb = typeof opts.onSave === 'function' ? opts.onSave : null;
  modalCancelCb = typeof opts.onCancel === 'function' ? opts.onCancel : null;
  modalBeforeCloseCb = typeof opts.onBeforeClose === 'function' ? opts.onBeforeClose : null;

  overlay.classList.remove('hidden');
  bodyEl.querySelectorAll('input').forEach(inp => {
    inp.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        saveBtn?.click();
      }
    });
  });
  const firstInp = opts.noAutoFocus ? null : bodyEl.querySelector('input, textarea');
  if (firstInp) {
    setTimeout(() => {
      firstInp.focus();
      if (typeof opts.onAfterOpen === 'function') {
        opts.onAfterOpen(firstInp);
      } else if (firstInp.select && firstInp.tagName === 'INPUT') {
        firstInp.select();
      }
    }, 30);
  } else if (typeof opts.onAfterOpen === 'function') {
    setTimeout(() => opts.onAfterOpen(bodyEl), 30);
  }
}

function closeModal(fromSave) {
  if (!fromSave && modalBeforeCloseCb) {
    try {
      if (modalBeforeCloseCb() === false) return;
    } catch (e) {}
  }
  const media = document.getElementById('dufsModalMediaPlayer');
  if (media) {
    try { media.pause(); } catch (e) {}
    try { media.removeAttribute('src'); media.load(); } catch (e) {}
  }
  const cbCancel = modalCancelCb;
  modalConfirmCb = null;
  modalCancelCb = null;
  modalBeforeCloseCb = null;
  imagePreviewState = { list: [], index: -1, zoom: 1 };
  const overlay = document.getElementById('dufsModalOverlay');
  if (overlay) {
    overlay.classList.add('hidden');
    overlay.classList.remove('is-sheet');
  }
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

  const syncViewportHeight = () => {
    const h = window.visualViewport ? window.visualViewport.height : window.innerHeight;
    document.documentElement.style.setProperty('--vvh', Math.max(320, Math.round(h)) + 'px');
  };
  syncViewportHeight();
  window.visualViewport?.addEventListener('resize', syncViewportHeight);
  window.visualViewport?.addEventListener('scroll', syncViewportHeight);
  window.addEventListener('resize', syncViewportHeight);

  document.addEventListener('click', (e) => {
    const t = e.target;
    if (t.closest?.('#dufsTopMenuPopover, #dufsTopMenuBtn, #dufsSearchSortPopover, #dufsSearchSortBtn, #dufsFabSheet, #dufsQuickFab, #dufsRowActionMenu, button[data-act="more"]')) {
      return;
    }
    closeTopPopovers();
  });

  document.addEventListener('keydown', (e) => {
    const overlay = document.getElementById('dufsModalOverlay');
    const modalOpen = overlay && !overlay.classList.contains('hidden');
    const ae = document.activeElement;
    const isTyping = !!(ae && (ae.tagName === 'INPUT' || ae.tagName === 'TEXTAREA' || ae.tagName === 'SELECT' || ae.isContentEditable));

    if (e.key === 'Escape') {
      const popWasOpen = ['dufsTopMenuPopover', 'dufsSearchSortPopover', 'dufsFabSheet', 'dufsRowActionMenu'].some(
        id => !document.getElementById(id)?.classList.contains('hidden')
      );
      closeTopPopovers();
      if (modalOpen) {
        closeModal(false);
      } else if (popWasOpen) {
        return;
      } else if (isStoragePageOpen()) {
        closeStoragePage();
      } else if (isTyping && ae && ae.id === 'search') {
        ae.blur();
      } else if (selectedItems.size > 0) {
        clearSelection();
      }
      return;
    }

    if (modalOpen && imagePreviewState.list.length > 1) {
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        stepImagePreview(-1);
        return;
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        stepImagePreview(1);
        return;
      }
    }

    if (modalOpen || isTyping || !DATA || DATA.kind !== 'Index') return;

    if (e.key === '/') {
      const inp = document.getElementById('search');
      if (inp && !inp.classList.contains('hidden') && !isStoragePageOpen()) {
        e.preventDefault();
        closeTopPopovers();
        inp.focus();
        inp.select();
      }
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
      e.preventDefault();
      selectAllVisible();
    } else if (e.key === 'F2') {
      if (selectedItems.size === 1 && DATA.allow_upload && DATA.allow_delete) {
        e.preventDefault();
        promptRename(Array.from(selectedItems)[0]);
      }
    } else if (e.key === 'Delete') {
      if (selectedItems.size > 0 && DATA.allow_delete) {
        e.preventDefault();
        promptDeleteSelected();
      }
    } else if (e.key === 'Backspace') {
      const relDir = getRelDir();
      if (relDir || PARAMS.q) {
        e.preventDefault();
        if (PARAMS.q) {
          spaNavigate(baseUrl(), true);
        } else {
          const upRel = relDir.split('/').slice(0, -1).join('/');
          spaNavigate(upRel ? itemUrlForRel(upRel, true) : (DATA.uri_prefix || '/'), true);
        }
      }
    }
  });

  setupAuthUi();
  document.body.classList.toggle('is-editor-mode', DATA.kind !== 'Index');

  if (DATA.kind === 'Index') {
    document.title = 'Storage Explorer';
    document.getElementById('dufsIndexPage')?.classList.remove('hidden');
    setupIndexUi();
  } else {
    document.title = 'Editor | ' + (decodeURIComponent(DATA.href || '').split('/').filter(Boolean).pop() || 'File');
    document.getElementById('dufsEditorPage')?.classList.remove('hidden');
    await setupStandaloneEditorUi();
  }
});

function isAtContainerRoot() {
  return !!(cachedInfo && cachedInfo.is_container_root && !getRelDir() && !PARAMS.q);
}

function guardContainerRootWrite() {
  if (!isAtContainerRoot()) return false;
  showToast('Open a USB drive folder (e.g. /sda) first before creating or uploading files', 'error');
  return true;
}

function setupAuthUi() {
  const $login = document.querySelector('.login-btn');
  const $logout = document.querySelector('.logout-btn');
  const $logoutLbl = document.getElementById('dufsLogoutMenuLbl');
  if (!DATA.auth) return;
  if (DATA.user) {
    $logout?.classList.remove('hidden');
    if ($logout) $logout.title = 'Logout';
    if ($logoutLbl) $logoutLbl.textContent = 'Logout';
    $logout?.addEventListener('click', async () => {
      closeTopPopovers();
      setFilesSessionToken('');
      try {
        await fetch('/logout', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Accept': 'application/json' }
        });
      } catch (e) {}
      try {
        await fetch('/files/session', {
          method: 'DELETE',
          credentials: 'same-origin'
        });
      } catch (e) {}
      window.location.href = '/_auth/login?logged_out=1';
    });
  } else {
    $login?.classList.remove('hidden');
    $login?.addEventListener('click', () => {
      closeTopPopovers();
      window.location.href = '/_auth/login';
    });
  }
}

function closeTopPopovers(exceptId) {
  const sheetIds = ['dufsTopMenuPopover', 'dufsSearchSortPopover', 'dufsFabSheet', 'dufsRowActionMenu'];
  let anyOpen = false;
  sheetIds.forEach(id => {
    const el = document.getElementById(id);
    if (!el) return;
    if (exceptId !== id) {
      el.classList.add('hidden');
      el.style.transform = '';
    } else if (!el.classList.contains('hidden')) {
      anyOpen = true;
    }
  });
  document.getElementById('dufsMenuBackdrop')?.classList.toggle('hidden', !anyOpen);
  document.body.classList.toggle('has-menu-open', exceptId === 'dufsTopMenuPopover' && anyOpen);
  document.body.classList.toggle('has-sort-open', exceptId === 'dufsSearchSortPopover' && anyOpen);
  document.getElementById('dufsTopMenuBtn')?.setAttribute('aria-expanded', (exceptId === 'dufsTopMenuPopover' && anyOpen) ? 'true' : 'false');
  document.getElementById('dufsSearchSortBtn')?.setAttribute('aria-expanded', (exceptId === 'dufsSearchSortPopover' && anyOpen) ? 'true' : 'false');
}

function isStoragePageOpen() {
  const sp = document.getElementById('dufsStoragePage');
  return !!(sp && !sp.classList.contains('hidden'));
}

async function closeStoragePage(refreshExplorer = true) {
  const sp = document.getElementById('dufsStoragePage');
  if (!sp || sp.classList.contains('hidden')) return;
  sp.classList.add('hidden');
  document.getElementById('dufsTopStorageInfo')?.classList.add('hidden');
  document.body.classList.remove('is-storage-mode');
  document.getElementById('dufsIndexPage')?.classList.remove('hidden');
  if (window.location.hash === '#storage') {
    try { history.replaceState({ dufsSpa: true }, '', window.location.pathname + window.location.search); } catch (e) {}
  }
  syncFolderHeaderUi();
  if (refreshExplorer) {
    await fetchStorageInfoQuiet();
    const firstSeg = getRelDir().split('/').filter(Boolean)[0] || '';
    const firstDrv = (Array.isArray(cachedInfo?.drives) ? cachedInfo.drives : []).find(d => d.name === firstSeg);
    if (cachedInfo?.is_container_root && firstSeg && (!firstDrv || !firstDrv.mounted)) {
      await spaNavigate(DATA.uri_prefix || '/', true);
    } else {
      await reloadCurrentListing();
    }
  }
}

function syncTopMenuState() {
  const gridSw = document.getElementById('dufsSwitchGrid');
  if (gridSw) gridSw.checked = viewMode === 'grid';
  const sysSw = document.getElementById('dufsSwitchSys');
  if (sysSw) sysSw.checked = !!showSystemFiles;
  const themeSw = document.getElementById('dufsSwitchTheme');
  if (themeSw) {
    const t = document.documentElement.getAttribute('data-theme') || 'dark';
    themeSw.checked = t !== 'light';
  }
  const globSw = document.getElementById('dufsSwitchGlobalSearch');
  if (globSw) globSw.checked = !!searchRecursive;
  const viewBtn = document.getElementById('dufsTopViewToggleBtn');
  if (viewBtn) {
    viewBtn.title = viewMode === 'grid' ? 'Switch to List View' : 'Switch to Grid View';
    viewBtn.innerHTML = viewMode === 'grid'
      ? '<svg viewBox="0 0 24 24"><line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><line x1="3" y1="6" x2="3.01" y2="6"/><line x1="3" y1="12" x2="3.01" y2="12"/><line x1="3" y1="18" x2="3.01" y2="18"/></svg>'
      : '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>';
  }
  const canUp = !!DATA?.allow_upload;
  const atRoot = isAtContainerRoot();
  document.getElementById('dufsQuickFab')?.classList.toggle('hidden', !canUp || atRoot);
}

let spaNavSeq = 0;
let activeNavAbort = null;
let lastRenderedBaseUrl = window.location.pathname + window.location.search;

function syncFolderHeaderUi() {
  const relDir = getRelDir();
  const drvs = Array.isArray(cachedInfo?.drives) ? cachedInfo.drives : [];
  let folderName = 'MAXNET';
  let docTitle = 'MAXNET Storage';
  if (PARAMS.q) {
    folderName = 'Search';
    docTitle = 'Search: ' + PARAMS.q;
  } else if (relDir) {
    const first = relDir.split('/')[0];
    const mDrv = drvs.find(d => d.name === first);
    if (relDir === first && mDrv) folderName = mDrv.display_name || first;
    else folderName = relDir.split('/').pop();
    docTitle = folderName + ' • Storage';
  } else if (cachedInfo?.active_drive?.display_name && !cachedInfo?.is_container_root) {
    folderName = cachedInfo.active_drive.display_name;
    docTitle = folderName + ' • Storage';
  }
  const hdrTitle = document.getElementById('dufsTopFolderTitle');
  if (hdrTitle) hdrTitle.textContent = folderName;
  document.body.classList.toggle('is-root-container', isAtContainerRoot());
  document.title = docTitle;
}

function renderSkeletonList() {
  const listEl = document.getElementById('dufsListContainer');
  if (!listEl || viewMode === 'grid') return;
  listEl.innerHTML = Array.from({ length: 6 }, () => `
    <div class="dufs-skeleton-row" aria-hidden="true">
      <div class="dufs-skel-box"></div>
      <div class="dufs-skel-lines">
        <div class="dufs-skel-line is-title"></div>
        <div class="dufs-skel-line is-meta"></div>
      </div>
    </div>
  `).join('');
}

function syncActiveFilterChip() {
  // Duplicate filter chip removed from breadcrumb strip; inline top search box shows active query directly
}

async function spaNavigate(rawUrl, pushHistory = true) {
  const seq = ++spaNavSeq;
  if (activeNavAbort) {
    try { activeNavAbort.abort(); } catch (e) {}
    activeNavAbort = null;
  }
  const ac = new AbortController();
  activeNavAbort = ac;
  const skelTimer = setTimeout(() => { if (seq === spaNavSeq) renderSkeletonList(); }, 120);
  const timeoutId = setTimeout(() => { try { ac.abort(); } catch (e) {} }, 8500);
  let targetUrl;
  try {
    targetUrl = new URL(rawUrl, window.location.origin);
  } catch (e) {
    clearTimeout(timeoutId);
    window.location.href = rawUrl;
    return;
  }
  const qVal = targetUrl.searchParams.get('q') || '';
  const cleanSearch = qVal ? ('?q=' + encodeURIComponent(qVal)) : '';
  const finalHref = targetUrl.pathname + cleanSearch;
  const jsonUrl = targetUrl.pathname + (qVal ? ('?q=' + encodeURIComponent(qVal) + '&json') : '?json');
  try {
    const res = await fetch(jsonUrl, { credentials: 'same-origin', signal: ac.signal });
    clearTimeout(timeoutId);
    clearTimeout(skelTimer);
    if (seq !== spaNavSeq) return;
    if (res.status === 401) {
      window.location.href = '/_auth/login?next=' + encodeURIComponent(finalHref);
      return;
    }
    if (!res.ok) {
      window.location.href = finalHref;
      return;
    }
    const fresh = await res.json();
    if (!fresh || fresh.kind !== 'Index') {
      window.location.href = finalHref;
      return;
    }
    if (pushHistory && (window.location.pathname + window.location.search) !== finalHref) {
      try { history.pushState({ dufsSpa: true }, '', finalHref); } catch (e) { window.location.href = finalHref; return; }
    }
    lastRenderedBaseUrl = finalHref;
    if (typeof window.closeWorkspaceEditor === 'function') window.closeWorkspaceEditor(true);
    closeStoragePage(false);
    syncParamsFromUrl();
    DATA = Object.assign({}, DATA, fresh);
    selectedItems.clear();
    lastClickedIdx = -1;
    localSearchQuery = '';
    searchRecursive = !!PARAMS.q;
    closeTopPopovers();

    const inp = document.getElementById('search');
    const clr = document.getElementById('dufsClearSearchBtn');
    if (inp) {
      inp.value = PARAMS.q || '';
      const atRoot = isAtContainerRoot();
      if (atRoot) {
        inp.placeholder = 'Filter connected drives... (/)';
      } else {
        inp.placeholder = searchRecursive ? 'Search all subfolders (2+ chars)...' : 'Search in current folder... (/)';
      }
    }
    clr?.classList.toggle('hidden', !PARAMS.q);
    syncTopMenuState();
    syncFolderHeaderUi();
    syncActiveFilterChip();
    renderBreadcrumbs();
    renderFileList();
    updateSelectionBar();
    fetchStorageInfoQuiet();
  } catch (e) {
    clearTimeout(timeoutId);
    clearTimeout(skelTimer);
    if (e && e.name === 'AbortError') {
      if (seq === spaNavSeq && qVal) {
        showToast('Search timed out to protect router responsiveness; try narrowing folder first', 'error');
      }
      return;
    }
    window.location.href = finalHref;
  }
}

function setupIndexUi() {
  syncFolderHeaderUi();

  window.addEventListener('popstate', () => {
    const edOpen = !document.getElementById('dufsEditorPage')?.classList.contains('hidden');
    if (edOpen && !window.location.hash.startsWith('#edit=')) {
      if (typeof window.closeWorkspaceEditor === 'function') window.closeWorkspaceEditor(true);
      const curBase = window.location.pathname + window.location.search;
      if (curBase === lastRenderedBaseUrl) return;
    }
    if (isStoragePageOpen() && window.location.hash !== '#storage') {
      closeStoragePage(false);
      const curBase = window.location.pathname + window.location.search;
      if (curBase === lastRenderedBaseUrl) return;
    }
    if (DATA && DATA.kind === 'Index') {
      spaNavigate(window.location.href, false);
    }
  });

  const canUp = !!DATA.allow_upload;
  document.querySelectorAll('.dufs-write-only').forEach(el => {
    el.classList.toggle('hidden', !canUp);
  });

  document.getElementById('dufsMenuUploadFiles')?.addEventListener('click', () => {
    closeTopPopovers();
    if (guardContainerRootWrite()) return;
    document.getElementById('dufsUploadInput')?.click();
  });
  document.getElementById('dufsMenuUploadFolder')?.addEventListener('click', () => {
    closeTopPopovers();
    if (guardContainerRootWrite()) return;
    document.getElementById('dufsUploadFolderInput')?.click();
  });
  document.getElementById('dufsUploadInput')?.addEventListener('change', (e) => {
    const files = e.target?.files;
    if (files && files.length > 0 && !guardContainerRootWrite()) queueUploads(Array.from(files));
    e.target.value = '';
  });
  document.getElementById('dufsUploadFolderInput')?.addEventListener('change', (e) => {
    const files = e.target?.files;
    if (files && files.length > 0) {
      if (!guardContainerRootWrite()) queueUploads(Array.from(files));
    } else {
      showToast('Pick a specific subfolder to upload on mobile devices', 'error');
    }
    e.target.value = '';
  });
  document.getElementById('dufsUploadCancelBtn')?.addEventListener('click', cancelUploads);

  document.querySelectorAll('#dufsSortMenu .dufs-sort-chip').forEach(btn => {
    btn.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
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
      } catch (err) {}
      renderSortBarUi();
      renderFileList();
      updateSelectionBar();
    });
  });
  document.getElementById('dufsSortDirBtn')?.addEventListener('click', (e) => {
    e.preventDefault();
    e.stopPropagation();
    sortDir = sortDir === 'asc' ? 'desc' : 'asc';
    try { localStorage.setItem('dufs_sort_dir', sortDir); } catch (err) {}
    renderSortBarUi();
    renderFileList();
    updateSelectionBar();
  });
  renderSortBarUi();

  const toggleViewModeAction = (forceVal) => {
    viewMode = typeof forceVal === 'boolean' ? (forceVal ? 'grid' : 'list') : (viewMode === 'grid' ? 'list' : 'grid');
    try { localStorage.setItem('dufs_view_mode', viewMode); } catch (e) {}
    syncTopMenuState();
    const listEl = document.getElementById('dufsListContainer');
    if (listEl) {
      listEl.classList.remove('is-view-anim');
      void listEl.offsetWidth;
      listEl.classList.add('is-view-anim');
    }
    renderFileList();
  };
  document.getElementById('dufsTopViewToggleBtn')?.addEventListener('click', () => toggleViewModeAction());

  if (canUp) bindDropZone();

  const toggleSysFilesAction = (forceVal) => {
    showSystemFiles = typeof forceVal === 'boolean' ? forceVal : !showSystemFiles;
    try { localStorage.setItem('dufs_show_system', showSystemFiles ? '1' : '0'); } catch (e) {}
    syncTopMenuState();
    renderFileList();
    updateSelectionBar();
    showToast(showSystemFiles ? 'Showing system files (lost+found, hidden)' : 'Hiding system files');
  };

  document.getElementById('dufsBtnSelectAll')?.addEventListener('click', toggleSelectAll);
  document.getElementById('dufsBtnInvertSel')?.addEventListener('click', invertSelection);
  const brandBtn = document.getElementById('dufsBrandHomeBtn');
  const goBrandHome = () => {
    closeTopPopovers();
    if (!document.getElementById('dufsEditorPage')?.classList.contains('hidden')) {
      document.getElementById('dufsEditorBackBtn')?.click();
      return;
    }
    if (isStoragePageOpen()) {
      closeStoragePage(false);
    }
    spaNavigate(DATA.uri_prefix || '/', true);
  };
  brandBtn?.addEventListener('click', goBrandHome);
  brandBtn?.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      goBrandHome();
    }
  });

  const openSheetEl = (sheetEl) => {
    if (!sheetEl) return false;
    const isClosed = sheetEl.classList.toggle('hidden');
    if (!isClosed) {
      attachBottomSheetDrag(sheetEl, () => closeTopPopovers());
      document.getElementById('dufsMenuBackdrop')?.classList.remove('hidden');
    } else {
      document.getElementById('dufsMenuBackdrop')?.classList.add('hidden');
    }
    return !isClosed;
  };

  const searchSortBtn = document.getElementById('dufsSearchSortBtn');
  const searchSortPop = document.getElementById('dufsSearchSortPopover');
  searchSortBtn?.addEventListener('click', (e) => {
    e.preventDefault();
    e.stopPropagation();
    closeTopPopovers('dufsSearchSortPopover');
    syncTopMenuState();
    renderSortBarUi();
    const opened = openSheetEl(searchSortPop);
    document.body.classList.toggle('has-sort-open', opened);
    searchSortBtn.setAttribute('aria-expanded', opened ? 'true' : 'false');
  });
  document.getElementById('dufsSortCloseBtn')?.addEventListener('click', () => closeTopPopovers());

  document.getElementById('dufsTopUnlockBtn')?.addEventListener('click', (e) => {
    e.stopPropagation();
    promptFilesUnlockModal();
  });

  const topMenuBtn = document.getElementById('dufsTopMenuBtn');
  const topMenuPop = document.getElementById('dufsTopMenuPopover');
  const menuBackdrop = document.getElementById('dufsMenuBackdrop');
  topMenuBtn?.addEventListener('click', (e) => {
    e.stopPropagation();
    closeTopPopovers('dufsTopMenuPopover');
    syncTopMenuState();
    const opened = openSheetEl(topMenuPop);
    document.body.classList.toggle('has-menu-open', opened);
    topMenuBtn.setAttribute('aria-expanded', opened ? 'true' : 'false');
  });

  const fabBtn = document.getElementById('dufsQuickFab');
  const fabSheet = document.getElementById('dufsFabSheet');
  fabBtn?.addEventListener('click', (e) => {
    e.stopPropagation();
    closeTopPopovers('dufsFabSheet');
    syncTopMenuState();
    openSheetEl(fabSheet);
  });
  document.getElementById('dufsFabCloseBtn')?.addEventListener('click', () => closeTopPopovers());
  document.getElementById('dufsFabUploadFiles')?.addEventListener('click', () => {
    closeTopPopovers();
    if (!guardContainerRootWrite()) document.getElementById('dufsUploadInput')?.click();
  });
  document.getElementById('dufsFabUploadFolder')?.addEventListener('click', () => {
    closeTopPopovers();
    if (!guardContainerRootWrite()) document.getElementById('dufsUploadFolderInput')?.click();
  });
  document.getElementById('dufsFabNewFolder')?.addEventListener('click', () => { closeTopPopovers(); promptNewFolder(); });
  document.getElementById('dufsFabNewFile')?.addEventListener('click', () => { closeTopPopovers(); promptNewFile(); });
  document.getElementById('dufsFabEditor')?.addEventListener('click', () => { closeTopPopovers(); openQuickHtmlEditorPrompt(); });

  const hdrEl = document.getElementById('dufsTopHeader');
  document.getElementById('dufsTopSearchBtn')?.addEventListener('click', () => {
    hdrEl?.classList.add('is-search-active');
    setTimeout(() => document.getElementById('search')?.focus(), 40);
  });
  document.getElementById('dufsSearchCollapseBtn')?.addEventListener('click', () => {
    hdrEl?.classList.remove('is-search-active');
    if (localSearchQuery || PARAMS.q) {
      document.getElementById('dufsClearSearchBtn')?.click();
    }
  });
  if (PARAMS.q) hdrEl?.classList.add('is-search-active');

  document.getElementById('dufsMenuCloseBtn')?.addEventListener('click', () => closeTopPopovers());
  menuBackdrop?.addEventListener('click', () => closeTopPopovers());
  document.getElementById('dufsMenuActNewFolder')?.addEventListener('click', () => { closeTopPopovers(); promptNewFolder(); });
  document.getElementById('dufsMenuActNewFile')?.addEventListener('click', () => { closeTopPopovers(); promptNewFile(); });
  document.getElementById('dufsMenuActEditor')?.addEventListener('click', () => { closeTopPopovers(); openQuickHtmlEditorPrompt(); });
  document.getElementById('dufsMenuActRefresh')?.addEventListener('click', () => { closeTopPopovers(); reloadCurrentListing(); });
  document.getElementById('dufsMenuActShares')?.addEventListener('click', () => { closeTopPopovers(); openSharesManagerModal(); });
  document.getElementById('dufsMenuActTrash')?.addEventListener('click', () => { closeTopPopovers(); openTrashBinModal(); });
  document.getElementById('dufsMenuActInfo')?.addEventListener('click', () => { closeTopPopovers(); openStoragePage(); });
  document.getElementById('dufsSwitchGrid')?.addEventListener('change', (e) => toggleViewModeAction(!!e.target.checked));
  document.getElementById('dufsSwitchSys')?.addEventListener('change', (e) => toggleSysFilesAction(!!e.target.checked));
  document.getElementById('dufsSwitchTheme')?.addEventListener('change', () => {
    window.toggleDufsTheme && window.toggleDufsTheme();
    syncTopMenuState();
  });
  syncTopMenuState();

  document.getElementById('dufsSelClearBtn')?.addEventListener('click', clearSelection);
  document.getElementById('dufsSelZipBtn')?.addEventListener('click', downloadSelectedZip);
  document.getElementById('dufsSelCopyBtn')?.addEventListener('click', () => promptBulkTransfer('copy'));
  document.getElementById('dufsSelMoveBtn')?.addEventListener('click', () => promptBulkTransfer('move'));
  document.getElementById('dufsSelDeleteBtn')?.addEventListener('click', promptDeleteSelected);

  const form = document.getElementById('dufsSearchForm');
  const inp = document.getElementById('search');
  const clr = document.getElementById('dufsClearSearchBtn');
  const globSw = document.getElementById('dufsSwitchGlobalSearch');
  const globHint = document.getElementById('dufsGlobalSearchHint');
  const globRow = globSw?.closest('.dufs-menu-toggle-row');

  const syncSearchScopeUi = () => {
    const atRoot = isAtContainerRoot();
    if (atRoot && searchRecursive && !PARAMS.q) {
      searchRecursive = false;
    }
    if (globSw) {
      globSw.disabled = atRoot;
      globSw.checked = !atRoot && !!searchRecursive;
    }
    if (globRow) globRow.classList.toggle('is-disabled', atRoot);
    if (globHint) globHint.classList.toggle('hidden', !atRoot);
    if (inp) {
      if (atRoot) {
        inp.placeholder = 'Filter connected drives... (/)';
      } else {
        inp.placeholder = searchRecursive ? 'Search all subfolders (2+ chars)...' : 'Search in current folder... (/)';
      }
    }
  };

  if (!DATA.allow_search) {
    document.getElementById('dufsTopSearchWrap')?.classList.add('hidden');
  } else {
    if (PARAMS.q && inp) {
      inp.value = PARAMS.q;
      clr?.classList.remove('hidden');
      searchRecursive = true;
    }
    syncSearchScopeUi();

    globSw?.addEventListener('change', () => {
      if (isAtContainerRoot()) {
        globSw.checked = false;
        searchRecursive = false;
        syncSearchScopeUi();
        return;
      }
      searchRecursive = !!globSw.checked;
      syncSearchScopeUi();
      const qVal = (inp?.value || '').trim();
      if (searchRecursive) {
        localSearchQuery = '';
        if (qVal.length >= 2) spaNavigate(baseUrl() + '?q=' + encodeURIComponent(qVal), true);
        else {
          if (qVal.length === 1) showToast('Type 2+ characters to search subfolders');
          renderFileList();
        }
      } else {
        if (PARAMS.q) {
          localSearchQuery = qVal;
          spaNavigate(baseUrl(), true);
        } else {
          localSearchQuery = qVal;
          syncActiveFilterChip();
          renderFileList();
          updateSelectionBar();
        }
      }
    });

    inp?.addEventListener('input', () => {
      const qVal = (inp.value || '').trim();
      clr?.classList.toggle('hidden', !qVal);
      clearTimeout(searchDebounceTimer);
      searchDebounceTimer = setTimeout(() => {
        if (searchRecursive && !isAtContainerRoot()) {
          if (!qVal) spaNavigate(baseUrl(), true);
          else if (qVal.length >= 2) spaNavigate(baseUrl() + '?q=' + encodeURIComponent(qVal), true);
        } else {
          localSearchQuery = qVal;
          syncActiveFilterChip();
          renderFileList();
          updateSelectionBar();
        }
      }, searchRecursive ? 380 : 200);
    });
    form?.addEventListener('submit', (e) => {
      e.preventDefault();
      clearTimeout(searchDebounceTimer);
      const qVal = (inp?.value || '').trim();
      closeTopPopovers();
      if (searchRecursive && !isAtContainerRoot()) {
        if (qVal && qVal.length < 2) {
          showToast('Type at least 2 characters for subfolder search', 'error');
          return;
        }
        spaNavigate(qVal ? (baseUrl() + '?q=' + encodeURIComponent(qVal)) : baseUrl(), true);
      } else {
        localSearchQuery = qVal;
        syncActiveFilterChip();
        renderFileList();
        updateSelectionBar();
      }
    });
    const clearSearchAction = () => {
      clearTimeout(searchDebounceTimer);
      if (inp) inp.value = '';
      localSearchQuery = '';
      clr?.classList.add('hidden');
      syncActiveFilterChip();
      if (PARAMS.q) spaNavigate(baseUrl(), true);
      else {
        renderFileList();
        updateSelectionBar();
      }
    };
    clr?.addEventListener('click', clearSearchAction);
    document.getElementById('dufsActiveFilterClearBtn')?.addEventListener('click', clearSearchAction);
  }

  window.syncFolderHeaderUi = syncFolderHeaderUi;
  window.dufsRefreshList = reloadCurrentListing;
  window.syncSearchScopeUi = syncSearchScopeUi;
  syncActiveFilterChip();
  renderBreadcrumbs();
  renderFileList();
  updateSelectionBar();
  fetchStorageInfoQuiet();
}

async function fetchStorageInfoQuiet() {
  try {
    const rel = getRelDir();
    const qUrl = '/files/info' + (rel ? ('?rel=' + encodeURIComponent(rel)) : '');
    const res = await wsdFetch(qUrl, { silent: true });
    const capUnlockBtn = document.getElementById('dufsTopUnlockBtn');

    if (res.status === 401) {
      if (capUnlockBtn) capUnlockBtn.classList.remove('hidden');
      return;
    }
    if (!res.ok) return;
    const d = await res.json();
    if (d && d.status === 'ok') {
      cachedInfo = d;
      if (capUnlockBtn) capUnlockBtn.classList.add('hidden');
      syncFolderHeaderUi();
      if (typeof window.syncSearchScopeUi === 'function') window.syncSearchScopeUi();
      renderBreadcrumbs();

      const allDrvs = Array.isArray(d.drives) ? d.drives.filter(Boolean) : [];
      const atRoot = isAtContainerRoot();

      // Re-render root list once /files/info returns drive metadata (drive icons, progress bars, ejected cards)
      if (atRoot && (document.querySelector('#dufsListContainer .dufs-fm-row-icon.cat-dir') || !document.querySelector('#dufsListContainer .dufs-drv-list-track') || allDrvs.length > 0)) {
        renderFileList();
      }

      const warnBanner = document.getElementById('dufsSysWarnBanner');
      const warnText = document.getElementById('dufsSysWarnText');
      if (warnBanner) {
        warnBanner.classList.toggle('hidden', !d.is_system_path);
        if (d.is_system_path && warnText) {
          warnText.textContent = d.is_root_path
            ? 'Warning: Router Root (/) is shared. Read-Only mode is recommended.'
            : ('Viewing router folder (' + (d.mount_path || '/tmp') + '). Read-Only mode is recommended.');
        }
      }

      const menuTrashBadge = document.getElementById('dufsMenuTrashCount');
      const menuDotBadge = document.getElementById('dufsMenuDotBadge');
      const trashCnt = Number(d.trash_count) || 0;
      const badgeTxt = trashCnt > 99 ? '99+' : String(trashCnt);
      if (menuTrashBadge) {
        menuTrashBadge.textContent = badgeTxt;
        menuTrashBadge.classList.toggle('hidden', trashCnt <= 0);
      }
      if (menuDotBadge) {
        menuDotBadge.classList.toggle('hidden', trashCnt <= 0);
      }
    }
  } catch (e) {}
}

function openDriveSwitcherModal() {
  const drvs = Array.isArray(cachedInfo?.drives) ? cachedInfo.drives : [];
  if (drvs.length === 0) {
    openStorageInfoModal();
    return;
  }
  const rowsHtml = drvs.map(d => {
    const sub = [
      d.fs_type || '--',
      d.mounted ? `${d.used_space || '--'} / ${d.total_space || '--'} (${d.used_pct || 0}%)` : 'Unmounted',
      d.temp_c != null ? `${d.temp_c}°C` : '',
      d.usb_standard || d.media_type || ''
    ].filter(Boolean).join(' • ');
    return `
      <div class="dufs-share-item" style="cursor:pointer;" data-switch-drv="${escapeHtml(d.name)}">
        <div style="display:flex;align-items:center;gap:10px;min-width:0;flex:1;">
          <div class="dufs-fm-row-icon cat-usb" style="width:36px;height:36px;">${ICONS.usb}</div>
          <div class="dufs-share-item-info">
            <div class="dufs-share-item-name">${d.label && d.label !== d.name ? escapeHtml(d.label) + ' (/' + escapeHtml(d.name) + ')' : '/' + escapeHtml(d.name)}</div>
            <div class="dufs-share-item-meta">${escapeHtml(sub)}</div>
          </div>
        </div>
        <div class="dufs-share-item-actions">
          <button type="button" class="dufs-btn dufs-btn-secondary" data-manage-drv="${escapeHtml(d.name)}" style="height:28px;padding:0 10px;font-size:11px;">Settings</button>
        </div>
      </div>
    `;
  }).join('');

  openModal({
    title: 'Connected Drives',
    desc: 'Select a USB partition to browse or open hardware tools.',
    hideCancel: true,
    saveLabel: 'Close',
    html: `<div class="dufs-share-list">${rowsHtml}</div>`
  });

  const body = document.getElementById('dufsModalBody');
  body?.querySelectorAll('[data-manage-drv]').forEach(btn => {
    btn.addEventListener('click', (e) => {
      e.stopPropagation();
      const name = btn.getAttribute('data-manage-drv');
      closeModal(true);
      openStorageInfoModal(name);
    });
  });
  body?.querySelectorAll('[data-switch-drv]').forEach(row => {
    row.addEventListener('click', () => {
      const name = row.getAttribute('data-switch-drv');
      closeModal(true);
      if (cachedInfo?.is_container_root && name) {
        spaNavigate(itemUrlForRel(name, true), true);
      }
    });
  });
}

function openQuickHtmlEditorPrompt() {
  if (guardContainerRootWrite()) return;
  const relDir = getRelDir();
  const candidates = (Array.isArray(DATA?.paths) ? DATA.paths : [])
    .filter(p => !String(p.path_type || '').toLowerCase().includes('dir') && (isHtmlDocExt(p.name) || /\.(css|js)$/i.test(p.name)));
  const optsHtml = candidates.slice(0, 8).map(p => {
    const r = joinRel(relDir, p.name);
    return `<button type="button" class="dufs-sort-chip" data-open-ed="${escapeHtml(r)}" style="padding:0 10px;">${escapeHtml(p.name)}</button>`;
  }).join('');

  openModal({
    title: 'HTML Live Editor',
    desc: 'Open or create an HTML page with real-time sandboxed preview.',
    saveLabel: 'Open in Editor',
    html: `
      <div style="display:flex;flex-direction:column;gap:10px;">
        <div>
          <label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:5px;">New or Existing Filename</label>
          <input id="dufsQuickEdName" class="dufs-input" placeholder="e.g. preview.html" value="page.html" style="font-family:var(--font-mono);">
        </div>
        ${optsHtml ? `<div><div style="font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:6px;">Open from Current Folder</div><div style="display:flex;flex-wrap:wrap;gap:6px;">${optsHtml}</div></div>` : ''}
      </div>
    `,
    onSave: async () => {
      const name = (document.getElementById('dufsQuickEdName')?.value || '').trim().replace(/[\\/]/g, '');
      if (!name) {
        showToast('Filename required', 'error');
        return false;
      }
      const rel = joinRel(relDir, name);
      const exists = (Array.isArray(DATA?.paths) ? DATA.paths : []).some(p => p.name === name);
      if (!exists) {
        if (!DATA.allow_upload) {
          showToast('Read-Only mode cannot create files', 'error');
          return false;
        }
        const starter = /\.html?$/i.test(name)
          ? '<!doctype html>\n<html>\n<head>\n  <meta charset="utf-8">\n  <style>\n    body { font-family: sans-serif; padding: 24px; background: #0f172a; color: #f8fafc; }\n    .card { padding: 20px; border-radius: 14px; background: #1e293b; border: 1px solid #334155; }\n  </style>\n</head>\n<body>\n  <div class="card">\n    <h2>Live WebUI Preview</h2>\n    <p>Edit code on the left to see instant updates.</p>\n  </div>\n</body>\n</html>\n'
          : '';
        const putRes = await fetch(itemUrlForRel(rel, false), { method: 'PUT', credentials: 'same-origin', body: new Blob([starter], { type: 'text/plain' }) });
        if (!putRes.ok) {
          showToast(formatHttpErr(putRes.status, 'Unable to create file'), 'error');
          return false;
        }
        await reloadCurrentListing();
      }
      setTimeout(() => {
        if (typeof window.openWorkspaceEditor === 'function') window.openWorkspaceEditor(rel);
      }, 40);
    }
  });
  document.getElementById('dufsModalBody')?.querySelectorAll('[data-open-ed]').forEach(btn => {
    btn.addEventListener('click', () => {
      const r = btn.getAttribute('data-open-ed');
      closeModal(true);
      if (r && typeof window.openWorkspaceEditor === 'function') window.openWorkspaceEditor(r);
    });
  });
}

let activeStoragePageDrive = '';

async function openStorageInfoModal(initialDriveName) {
  return openStoragePage(initialDriveName);
}

async function openStoragePage(initialDriveName) {
  const sp = document.getElementById('dufsStoragePage');
  if (!sp) return;
  closeTopPopovers();
  document.getElementById('dufsIndexPage')?.classList.add('hidden');
  document.getElementById('dufsEditorPage')?.classList.add('hidden');
  document.getElementById('dufsTopEditorInfo')?.classList.add('hidden');
  document.body.classList.remove('is-editor-mode');
  document.body.classList.add('is-storage-mode');
  document.getElementById('dufsTopStorageInfo')?.classList.remove('hidden');
  sp.classList.remove('hidden');
  if (window.location.hash !== '#storage') {
    try { history.pushState({ dufsStorage: true }, '', window.location.pathname + window.location.search + '#storage'); } catch (e) {}
  }
  sp.innerHTML = '<div class="dufs-sp-card"><div style="font-weight:700;">Loading USB storage diagnostics...</div></div>';

  let drivesResp = null;
  try {
    const res = await wsdFetch('/files/drives');
    if (res.status === 401) return;
    if (res.ok) drivesResp = await res.json();
  } catch (e) {}
  try {
    const r2 = await wsdFetch('/files/info');
    if (r2.ok) cachedInfo = await r2.json();
  } catch (e) {}

  const drives = Array.isArray(drivesResp?.drives) ? drivesResp.drives : (Array.isArray(cachedInfo?.drives) ? cachedInfo.drives : []);
  const fcap = drivesResp?.capabilities || cachedInfo?.capabilities || {};
  const relFirst = (getRelDir() || '').split('/')[0];
  let selectedName = initialDriveName || activeStoragePageDrive || relFirst || (drives[0]?.name || '');
  if (selectedName && !drives.some(d => d.name === selectedName)) {
    selectedName = drives[0]?.name || '';
  }

  const renderPageForDrive = (drvName) => {
    activeStoragePageDrive = drvName;
    const d = drives.find(x => x.name === drvName) || drives[0] || null;
    const davUrl = window.location.origin + (DATA.uri_prefix || '/');
    const modeTxt = DATA.allow_upload && DATA.allow_delete
      ? 'Read & Write'
      : (DATA.allow_upload ? 'Upload Only' : 'Read-Only');
    const drvTitleLabel = d ? (d.label && d.label !== d.name ? `${d.label} (/${d.name})` : `/${d.name}`) : 'Storage Info';
    document.title = drvTitleLabel + ' · Storage';

    const topBarHtml = `
      <div class="dufs-sp-topbar">
        <div class="dufs-sp-head-left">
          <button type="button" id="dufsSpBackBtn" class="dufs-header-back-btn" title="Back to Explorer">
            <svg viewBox="0 0 24 24"><line x1="19" y1="12" x2="5" y2="12"/><polyline points="12 19 5 12 12 5"/></svg>
          </button>
          <span class="dufs-sp-title">${escapeHtml(drvTitleLabel)}</span>
        </div>
        <button type="button" id="dufsSpRefreshBtn" class="dufs-btn dufs-btn-ghost" style="height:34px;padding:0 12px;font-size:12px;">Refresh</button>
      </div>
    `;

    const tabsHtml = drives.length > 1 ? `
      <div class="dufs-drv-tabs" style="margin-bottom:0;">
        ${drives.map(x => `<button type="button" class="dufs-drv-tab-btn${x.name === d?.name ? ' is-active' : ''}" data-sp-tab="${escapeHtml(x.name)}">${x.label && x.label !== x.name ? escapeHtml(x.label) + ' ' : ''}/${escapeHtml(x.name)}</button>`).join('')}
      </div>
    ` : '';

    if (!d) {
      sp.innerHTML = `
        ${topBarHtml}
        <div class="dufs-sp-card">
          <div class="dufs-sp-card-head">
            <span class="dufs-sp-card-icon">${ICONS.usb}</span>
            <span class="dufs-sp-card-title">No USB Drive Connected</span>
          </div>
          <div style="font-size:12.5px;color:var(--text-dim);">Connect a USB flash drive or external SSD to view storage health, eject safely, rename, or format.</div>
        </div>
      `;
      document.getElementById('dufsSpBackBtn')?.addEventListener('click', () => closeStoragePage());
      document.getElementById('dufsSpRefreshBtn')?.addEventListener('click', () => openStoragePage(activeStoragePageDrive));
      return;
    }

    const usedStr = d.used_space && d.used_space !== '--' ? d.used_space : fmtBytes(d.used_bytes || 0);
    const freeStr = d.free_space && d.free_space !== '--' ? d.free_space : fmtBytes(d.avail_bytes || 0);
    const totalStr = d.total_space && d.total_space !== '--' ? d.total_space : fmtBytes(d.size_bytes || 0);
    const resBytes = Number(d.reserved_bytes) || 0;
    const resStr = d.reserved_space && d.reserved_space !== '0 B' ? d.reserved_space : fmtBytes(resBytes);
    const pct = Math.max(0, Math.min(100, Number(d.used_pct) || 0));
    const tempClass = d.temp_c == null ? '' : (d.temp_c >= 65 ? ' is-warn' : ' is-ok');
    const healthClass = String(d.health_status || '').includes('Warning') ? ' is-warn' : ' is-ok';
    const curFsLow = String(d.fs_type || '').toLowerCase();
    const hwModel = [d.vendor, d.model].filter(Boolean).join(' ').trim() || d.media_type || 'USB Storage';

    const fmts = [
      { key: 'ext4', label: 'EXT4', ok: !!fcap.ext4 },
      { key: 'exfat', label: 'exFAT', ok: !!fcap.exfat },
      { key: 'vfat', label: 'FAT32', ok: !!fcap.vfat },
      { key: 'ntfs', label: 'NTFS', ok: !!fcap.ntfs }
    ];
    const anyFormatAvail = fmts.some(f => f.ok);
    const defaultFmt = (fmts.find(f => f.ok && f.key === curFsLow) || fmts.find(f => f.ok) || fmts[0]).key;
    const missingToolsList = fmts.filter(f => !f.ok).map(f => f.label).join(', ');
    const mountBadge = d.mounted
      ? '<span class="dufs-drv-pill is-ok">Mounted</span>'
      : (d.ejected ? '<span class="dufs-drv-pill is-warn">Ejected</span>' : '<span class="dufs-drv-pill">Unmounted</span>');

    const iconHeart = '<svg viewBox="0 0 24 24"><path d="M22 12h-4l-3 9L9 3l-3 9H2"/></svg>';
    const iconFmt = '<svg viewBox="0 0 24 24"><path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>';
    const iconEject = '<svg class="dufs-sp-btn-svg" viewBox="0 0 24 24"><polygon points="5 15 12 6 19 15 5 15"/><line x1="5" y1="19" x2="19" y2="19"/></svg>';
    const iconMount = '<svg class="dufs-sp-btn-svg" viewBox="0 0 24 24"><path d="M12 2v10"/><path d="M18.4 6.6a9 9 0 1 1-12.77.04"/></svg>';
    const iconBrowse = '<svg class="dufs-sp-btn-svg" viewBox="0 0 24 24"><path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/></svg>';

    sp.innerHTML = `
      ${topBarHtml}
      ${tabsHtml}
      <div class="dufs-sp-hero" data-active-drv="${escapeHtml(d.name)}" data-default-fmt="${escapeHtml(defaultFmt)}">
        <div class="dufs-sp-hero-top">
          <div class="dufs-sp-hero-id">
            <div class="dufs-hdr-drive-icon" style="width:44px;height:44px;border-radius:13px;">${ICONS.usb}</div>
            <div style="min-width:0;">
              <div style="font-weight:800;font-size:15px;">${escapeHtml(d.label || ('Drive /' + d.name))}</div>
              <div style="font-family:var(--font-mono);font-size:11.5px;color:var(--text-dim);margin-top:2px;">${escapeHtml(d.dev_path)} · ${escapeHtml(hwModel)}</div>
            </div>
          </div>
          <div class="dufs-drv-health-row">
            ${mountBadge}
            <span class="dufs-hdr-fs-pill" style="padding:3px 9px;font-size:11px;">${escapeHtml(d.fs_type || 'RAW')}</span>
            ${d.usb_standard ? `<span class="dufs-drv-pill">${escapeHtml(d.usb_standard)}</span>` : ''}
          </div>
        </div>

        ${d.mounted ? `
          <div class="dufs-sp-cap-inline">
            <div class="dufs-sp-cap-meta">
              <span><strong>${escapeHtml(usedStr)}</strong> / ${escapeHtml(totalStr)} (${escapeHtml(freeStr)} free)</span>
              <strong style="color:var(--mn-accent);">${pct}%</strong>
            </div>
            <div class="dufs-upload-track" style="height:7px;">
              <div class="dufs-cap-fill${pct >= 90 ? ' is-crit' : (pct >= 75 ? ' is-warn' : '')}" style="width:${pct}%"></div>
            </div>
          </div>
        ` : `<div style="font-size:12px;color:var(--text-dim);">Partition unmounted (${escapeHtml(totalStr)} capacity). Mount drive to browse files.</div>`}

        <div class="dufs-sp-actions-row">
          <button type="button" id="dufsSpBrowseBtn" class="dufs-btn dufs-btn-primary" ${d.mounted ? '' : 'disabled'}>${iconBrowse}Browse Files</button>
          ${d.mounted
            ? `<button type="button" id="dufsSpEjectBtn" class="dufs-btn dufs-btn-secondary">${iconEject}Safely Eject</button>`
            : `<button type="button" id="dufsSpMountBtn" class="dufs-btn dufs-btn-primary">${iconMount}Mount Drive</button>`}
        </div>
      </div>

      <div class="dufs-sp-grid">
        <div class="dufs-sp-card">
          <div class="dufs-sp-card-head">
            <span class="dufs-sp-card-icon">${iconHeart}</span>
            <span class="dufs-sp-card-title">Hardware &amp; Health</span>
          </div>
          <div class="dufs-sp-kv-grid-2col">
            <div class="dufs-sp-stat-box">
              <div class="dufs-sp-stat-k">Media</div>
              <div class="dufs-sp-stat-v">${escapeHtml(d.media_type || 'USB Drive')}</div>
            </div>
            <div class="dufs-sp-stat-box">
              <div class="dufs-sp-stat-k">I/O Errors</div>
              <div class="dufs-sp-stat-v">${Number(d.io_errors || 0)}</div>
            </div>
            <div class="dufs-sp-stat-box">
              <div class="dufs-sp-stat-k">Temp</div>
              <div class="dufs-sp-stat-v">${escapeHtml(d.temp_status || 'N/A')}</div>
            </div>
            <div class="dufs-sp-stat-box">
              <div class="dufs-sp-stat-k">Health</div>
              <div class="dufs-sp-stat-v">${escapeHtml(d.health_status || 'Healthy')}</div>
            </div>
          </div>
          ${d.serial ? `
            <div class="dufs-sp-copy-row" data-sp-copy-val="${escapeHtml(d.serial)}" title="Tap to copy Serial">
              <span class="dufs-sp-kv-k">Serial</span>
              <span class="dufs-sp-copy-val">${escapeHtml(d.serial)}</span>
            </div>
          ` : ''}
          <div class="dufs-sp-copy-row" data-sp-copy-val="${escapeHtml(d.uuid || '--')}" title="Tap to copy UUID">
            <span class="dufs-sp-kv-k">UUID</span>
            <span class="dufs-sp-copy-val">${escapeHtml(d.uuid || '--')}</span>
          </div>
          <div class="dufs-sp-kv-row" style="font-size:11.5px;"><span class="dufs-sp-kv-k">Access</span><span class="dufs-sp-kv-v">${escapeHtml(modeTxt)}${resBytes > 0 ? ' • ' + escapeHtml(resStr) + ' sys reserved' : ''}</span></div>
        </div>

        <div class="dufs-sp-card">
          <div class="dufs-sp-card-head">
            <span class="dufs-sp-card-icon">${ICONS.tag}</span>
            <span class="dufs-sp-card-title">Capacity &amp; Volume Label</span>
          </div>
          ${d.mounted ? `
            <div class="dufs-sp-cap-tiles">
              <div class="dufs-sp-cap-tile">
                <span class="dufs-sp-cap-tile-lbl">Used</span>
                <span class="dufs-sp-cap-tile-val">${escapeHtml(usedStr)}</span>
              </div>
              <div class="dufs-sp-cap-tile">
                <span class="dufs-sp-cap-tile-lbl">Free</span>
                <span class="dufs-sp-cap-tile-val" style="color:var(--mn-accent);">${escapeHtml(freeStr)}</span>
              </div>
              <div class="dufs-sp-cap-tile">
                <span class="dufs-sp-cap-tile-lbl">Total</span>
                <span class="dufs-sp-cap-tile-val">${escapeHtml(totalStr)}</span>
              </div>
            </div>
          ` : ''}
          <div style="display:flex;gap:8px;margin-top:2px;">
            <input id="dufsDrvRenameInp" class="dufs-input" value="${escapeHtml(d.label || '')}" placeholder="Volume name" ${d.can_rename ? '' : 'disabled'} style="font-family:var(--font-mono);font-size:12px;">
            <button type="button" id="dufsDrvRenameBtn" class="dufs-btn dufs-btn-primary" ${d.can_rename ? '' : 'disabled'} style="flex-shrink:0;">Rename</button>
          </div>
          ${!d.can_rename && d.rename_reason ? `<div style="font-size:11px;color:var(--text-dim);">${escapeHtml(d.rename_reason)}.</div>` : ''}
        </div>

        ${anyFormatAvail ? `
          <div class="dufs-sp-card is-full is-danger">
            <div class="dufs-sp-card-head" style="justify-content:space-between;">
              <div style="display:flex;align-items:center;gap:8px;">
                <span class="dufs-sp-card-icon">${iconFmt}</span>
                <span class="dufs-sp-card-title" style="color:var(--danger);">Format Partition</span>
              </div>
              <span style="font-family:var(--font-mono);font-size:11px;color:var(--text-dim);">${escapeHtml(d.dev_path)}</span>
            </div>
            <div class="dufs-fmt-grid" id="dufsFmtPickerGrid">
              ${fmts.map(f => `<button type="button" class="dufs-fmt-pill${f.key === defaultFmt && f.ok ? ' is-active' : ''}" data-fmt-val="${f.key}" ${f.ok ? '' : 'disabled title="Formatting binary not installed in current firmware"'}>${f.label}</button>`).join('')}
            </div>
            ${missingToolsList ? `<div style="font-size:11px;color:var(--text-dim);">Disabled tools (${escapeHtml(missingToolsList)}) included in next firmware build.</div>` : ''}
            <div class="dufs-sp-fmt-inputs">
              <input id="dufsFmtLabelInp" class="dufs-input" value="${escapeHtml(d.label || '')}" placeholder="New Volume Label" style="font-family:var(--font-mono);font-size:12px;">
              <input id="dufsFmtConfirmInp" class="dufs-input" placeholder='Type "${escapeHtml(d.name)}" to confirm' style="font-family:var(--font-mono);font-size:12px;">
            </div>
            <button type="button" id="dufsDrvFormatBtn" class="dufs-btn dufs-btn-danger" style="width:100%;">Format /${escapeHtml(d.name)}</button>
          </div>
        ` : `
          <div class="dufs-sp-card is-full" style="padding:10px 12px;">
            <button type="button" id="dufsFmtUnavailableToggle" class="dufs-fmt-collapsed-banner">
              <span>Format Partition (Unavailable in current firmware)</span>
              <span style="font-size:11px;color:var(--text-dim);">${escapeHtml(d.dev_path)}</span>
            </button>
            <div id="dufsFmtUnavailableNote" class="hidden" style="font-size:11.5px;color:var(--text-dim);padding:4px 2px 2px;">
              Partition formatting tools (${escapeHtml(missingToolsList)}) are queued for the next firmware image build.
            </div>
          </div>
        `}
      </div>
    `;

    let chosenFmt = defaultFmt;
    document.getElementById('dufsSpBackBtn')?.addEventListener('click', () => closeStoragePage());
    document.getElementById('dufsSpRefreshBtn')?.addEventListener('click', () => openStoragePage(selectedName));
    sp.querySelectorAll('[data-sp-tab]').forEach(btn => {
      btn.addEventListener('click', () => renderPageForDrive(btn.getAttribute('data-sp-tab')));
    });
    sp.querySelectorAll('[data-sp-copy-val]').forEach(row => {
      row.addEventListener('click', () => copyTextSafe(row.getAttribute('data-sp-copy-val') || '', 'Copied'));
    });
    document.getElementById('dufsFmtUnavailableToggle')?.addEventListener('click', () => {
      document.getElementById('dufsFmtUnavailableNote')?.classList.toggle('hidden');
    });

    document.getElementById('dufsSpBrowseBtn')?.addEventListener('click', () => {
      closeStoragePage(false);
      if (cachedInfo?.is_container_root) {
        spaNavigate(itemUrlForRel(d.name, true), true);
      } else {
        spaNavigate(DATA.uri_prefix || '/', true);
      }
    });

    document.getElementById('dufsSpEjectBtn')?.addEventListener('click', async () => {
      const btn = document.getElementById('dufsSpEjectBtn');
      btn.disabled = true;
      btn.textContent = 'Safely Ejecting...';
      try {
        const res = await wsdFetch('/files/disk/eject', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ device: selectedName })
        });
        const out = await res.json().catch(() => ({}));
        if (!res.ok || out.status !== 'ok') {
          showToast(out.message || 'Cannot eject: close active files and retry', 'error');
        } else {
          showToast(out.message || 'Drive safely ejected');
          await openStoragePage(selectedName);
          fetchStorageInfoQuiet();
        }
      } catch (e) {
        showToast('Eject failed: ' + e.message, 'error');
      } finally {
        btn.disabled = false;
      }
    });

    document.getElementById('dufsSpMountBtn')?.addEventListener('click', async () => {
      const btn = document.getElementById('dufsSpMountBtn');
      btn.disabled = true;
      btn.textContent = 'Mounting...';
      try {
        const res = await wsdFetch('/files/disk/mount', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ device: selectedName })
        });
        const out = await res.json().catch(() => ({}));
        if (!res.ok || out.status !== 'ok') {
          showToast(out.message || 'Mount failed', 'error');
        } else {
          showToast(out.message || 'Drive mounted');
          await openStoragePage(selectedName);
          fetchStorageInfoQuiet();
        }
      } catch (e) {
        showToast('Mount failed: ' + e.message, 'error');
      } finally {
        btn.disabled = false;
      }
    });

    sp.querySelectorAll('#dufsFmtPickerGrid .dufs-fmt-pill').forEach(btn => {
      btn.addEventListener('click', () => {
        if (btn.disabled) return;
        chosenFmt = btn.getAttribute('data-fmt-val') || 'ext4';
        sp.querySelectorAll('#dufsFmtPickerGrid .dufs-fmt-pill').forEach(b => b.classList.toggle('is-active', b === btn));
      });
    });

    document.getElementById('dufsDrvRenameBtn')?.addEventListener('click', async () => {
      const btn = document.getElementById('dufsDrvRenameBtn');
      const newLabel = (document.getElementById('dufsDrvRenameInp')?.value || '').trim();
      btn.disabled = true;
      try {
        const res = await wsdFetch('/files/disk/rename', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ device: selectedName, label: newLabel })
        });
        const out = await res.json().catch(() => ({}));
        if (!res.ok || out.status !== 'ok') {
          showToast(out.message || 'Rename failed', 'error');
        } else {
          showToast(out.message || 'Drive renamed');
          await openStoragePage(selectedName);
          fetchStorageInfoQuiet();
        }
      } catch (e) {
        showToast('Rename failed: ' + e.message, 'error');
      } finally {
        btn.disabled = false;
      }
    });

    document.getElementById('dufsDrvFormatBtn')?.addEventListener('click', async () => {
      const btn = document.getElementById('dufsDrvFormatBtn');
      const confirmVal = (document.getElementById('dufsFmtConfirmInp')?.value || '').trim();
      const lblVal = (document.getElementById('dufsFmtLabelInp')?.value || '').trim();
      if (confirmVal !== selectedName) {
        showToast('Type "' + selectedName + '" in confirmation box to format', 'error');
        return;
      }
      btn.disabled = true;
      btn.textContent = 'Formatting /' + selectedName + '...';
      try {
        const res = await wsdFetch('/files/disk/format', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            device: selectedName,
            fs_type: chosenFmt,
            label: lblVal,
            confirm: confirmVal
          })
        });
        const out = await res.json().catch(() => ({}));
        if (!res.ok || out.status !== 'ok') {
          showToast(out.message || 'Format failed', 'error');
        } else {
          showToast(out.message || 'Drive formatted cleanly');
          await openStoragePage(selectedName);
          fetchStorageInfoQuiet();
        }
      } catch (e) {
        showToast('Format failed: ' + e.message, 'error');
      } finally {
        btn.disabled = false;
        btn.textContent = 'Format /' + selectedName;
      }
    });
  };

  renderPageForDrive(selectedName);
}

async function reloadCurrentListing() {
  try {
    const qUrl = baseUrl() + (PARAMS.q ? ('?q=' + encodeURIComponent(PARAMS.q) + '&json') : '?json');
    const res = await fetch(qUrl);
    if (!res.ok) {
      if ((res.status === 404 || res.status === 400) && getRelDir()) {
        await spaNavigate(DATA.uri_prefix || '/', true);
        return;
      }
      throw new Error('Reload failed');
    }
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
  const rootLabel = cachedInfo?.is_container_root
    ? 'Drives'
    : ((cachedInfo?.mount_path || '').split('/').filter(Boolean).pop() || 'Storage');
  let html = '<a id="dufsRootCrumb" class="dufs-fm-crumb' + (parts.length === 0 ? ' is-current' : '') + '" href="' + escapeHtml(rootUrl) + '">' + escapeHtml(rootLabel) + '</a>';
  let acc = '';
  parts.forEach((p, idx) => {
    acc = joinRel(acc, p);
    const isLast = idx === parts.length - 1;
    html += '<span class="dufs-fm-crumb-sep">&rsaquo;</span>';
    if (isLast) {
      html += '<span class="dufs-fm-crumb is-current">' + escapeHtml(p) + '</span>';
    } else {
      html += '<a class="dufs-fm-crumb" href="' + escapeHtml(itemUrlForRel(acc, true)) + '">' + escapeHtml(p) + '</a>';
    }
  });
  bc.innerHTML = html;
  bc.scrollLeft = bc.scrollWidth;
  bc.querySelectorAll('a.dufs-fm-crumb').forEach(a => {
    a.addEventListener('click', (e) => {
      e.preventDefault();
      const href = a.getAttribute('href');
      if (href) spaNavigate(href, true);
    });
  });
}

function renderSortBarUi() {
  document.querySelectorAll('#dufsSortMenu .dufs-sort-chip').forEach(btn => {
    const key = btn.getAttribute('data-sort') || '';
    btn.classList.toggle('is-active', key === sortKey);
  });
  const dirBtn = document.getElementById('dufsSortDirBtn');
  if (dirBtn) {
    dirBtn.innerHTML = sortDir === 'asc' ? '&#9650; Asc' : '&#9660; Desc';
  }
  const sortTrigLbl = document.getElementById('dufsSortTriggerLabel');
  if (sortTrigLbl) {
    const labels = { name: 'Name', size: 'Size', mtime: 'Date', type: 'Type' };
    sortTrigLbl.innerHTML = (labels[sortKey] || 'Name') + ' ' + (sortDir === 'asc' ? '&#9650;' : '&#9660;');
  }
}

function getSortedPaths() {
  const qLoc = (!searchRecursive && localSearchQuery) ? localSearchQuery.toLowerCase() : '';
  const paths = (Array.isArray(DATA?.paths) ? DATA.paths : [])
    .filter(item => isVisiblePathEntry(item) && (!qLoc || String(item?.name || '').toLowerCase().includes(qLoc)));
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
    } else if (sortKey === 'type') {
      const ta = getExtName(a.name) || getFileCategory(a.name, ad === 0);
      const tb = getExtName(b.name) || getFileCategory(b.name, bd === 0);
      const cmp = ta.localeCompare(tb, undefined, { sensitivity: 'base' });
      if (cmp !== 0) return cmp * dirMul;
    }
    return String(a.name || '').localeCompare(String(b.name || ''), undefined, { numeric: true, sensitivity: 'base' }) * dirMul;
  });
  return paths;
}

function buildItemActionButtonsHtml(relPath, name, isDir) {
  const encRel = escapeHtml(relPath);
  return '<button type="button" class="dufs-row-more-btn" title="More actions" aria-label="More actions" data-act="more" data-rel="' + encRel + '" data-dir="' + (isDir ? '1' : '0') + '">' + ICONS.more + '</button>';
}

function openItemDetailsModal(relPath, isDir) {
  const fname = relPath.split('/').pop() || relPath;
  const entry = (Array.isArray(DATA?.paths) ? DATA.paths : []).find(p => joinRel(getRelDir(), p.name) === relPath) || {};
  const sizeBytes = Number(entry.size) || 0;
  const sizeStr = isDir ? 'Folder' : (fmtBytes(sizeBytes) + ' (' + sizeBytes.toLocaleString() + ' bytes)');
  const typeStr = isDir ? 'Directory' : ((getExtName(fname).toUpperCase() || 'FILE') + ' (' + getFileCategory(fname, false) + ')');
  const modStr = fmtDate(entry.mtime) || '--';

  openModal({
    title: 'Properties',
    desc: fname,
    hideCancel: true,
    saveLabel: 'Close',
    html: `
      <div style="display:flex;flex-direction:column;gap:8px;font-size:12px;">
        <div style="padding:11px 14px;border-radius:12px;background:var(--card-inner);border:1px solid var(--border-main);display:flex;flex-direction:column;gap:7px;">
          <div style="display:flex;justify-content:space-between;gap:8px;"><span style="color:var(--text-dim);">Name</span><span style="font-weight:700;word-break:break-all;text-align:right;">${escapeHtml(fname)}</span></div>
          <div style="display:flex;justify-content:space-between;gap:8px;"><span style="color:var(--text-dim);">Path</span><span style="font-family:var(--font-mono);color:var(--mn-accent);word-break:break-all;text-align:right;">/${escapeHtml(relPath)}</span></div>
          <div style="display:flex;justify-content:space-between;gap:8px;"><span style="color:var(--text-dim);">Type</span><span style="font-family:var(--font-mono);font-weight:600;">${escapeHtml(typeStr)}</span></div>
          <div style="display:flex;justify-content:space-between;gap:8px;"><span style="color:var(--text-dim);">Size</span><span style="font-family:var(--font-mono);font-weight:700;">${escapeHtml(sizeStr)}</span></div>
          <div style="display:flex;justify-content:space-between;gap:8px;"><span style="color:var(--text-dim);">Modified</span><span style="font-family:var(--font-mono);">${escapeHtml(modStr)}</span></div>
        </div>
        ${!isDir ? '<button type="button" id="dufsPropsHashBtn" class="dufs-btn dufs-btn-ghost" style="width:100%;">Calculate Checksums (SHA-256 / MD5 / SHA-1)</button>' : ''}
      </div>
    `
  });
  document.getElementById('dufsPropsHashBtn')?.addEventListener('click', () => {
    closeModal(true);
    openFileHashModal(relPath);
  });
}

let rowMenuOpenedAt = 0;

function openRowActionMenu(anchorBtn, relPath, isDir) {
  const menu = document.getElementById('dufsRowActionMenu');
  if (!menu) return;
  rowMenuOpenedAt = Date.now();
  const name = relPath.split('/').pop() || relPath;
  const dlHref = itemUrlForRel(relPath, false);
  const canOpenTab = !isDir && (isNewTabDocExt(name) || isImageExt(name));
  const canEdit = !isDir && isTextExt(name);
  const isDriveMountRow = isAtContainerRoot() && isDir;
  const cat = isDriveMountRow ? 'usb' : getFileCategory(name, isDir);
  const iconSvg = isDriveMountRow ? ICONS.usb : (ICONS[cat] || ICONS.file);
  const matchedEntry = (Array.isArray(DATA?.paths) ? DATA.paths : []).find(p => joinRel(getRelDir(), p.name) === relPath);
  const sizeSub = isDriveMountRow ? 'USB Storage Drive' : (isDir ? 'Folder' : fmtBytes(matchedEntry?.size || 0));

  let html = '<div class="dufs-menu-sheet-handle" aria-hidden="true"></div>' +
    '<div class="dufs-row-sheet-head">' +
      '<div class="dufs-fm-row-icon cat-' + cat + '" style="flex-shrink:0;">' + iconSvg + '</div>' +
      '<div style="min-width:0;flex:1;">' +
        '<div style="font-size:15px;font-weight:700;color:var(--text-main);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">' + escapeHtml(name) + '</div>' +
        '<div style="font-size:11.5px;color:var(--text-dim);">' + escapeHtml(sizeSub) + '</div>' +
      '</div>' +
      '<button type="button" class="dufs-menu-close-btn" data-menu-act="close" aria-label="Close">&times;</button>' +
    '</div>' +
    '<div class="dufs-sheet-scroll">';

  if (isDriveMountRow) {
    html += '<button type="button" class="dufs-popover-item" data-menu-act="open" role="menuitem">' + ICONS.folder + '<span>Open Drive</span></button>';
    html += '<button type="button" class="dufs-popover-item" data-menu-act="drvinfo" role="menuitem">' + ICONS.usb + '<span>Drive Info, Health &amp; Format</span></button>';
    html += '<button type="button" class="dufs-popover-item" data-menu-act="dlzip" role="menuitem">' + ICONS.download + '<span>Download (.zip)</span></button>';
  } else {
    const isSelItem = selectedItems.has(relPath);
    if (!isDir) {
      html += '<button type="button" class="dufs-popover-item" data-menu-act="dl" role="menuitem">' + ICONS.download + '<span>Download</span></button>';
    } else {
      html += '<button type="button" class="dufs-popover-item" data-menu-act="dlzip" role="menuitem">' + ICONS.download + '<span>Download (.zip)</span></button>';
    }
    if (!isDir) {
      html += '<button type="button" class="dufs-popover-item" data-menu-act="share" role="menuitem">' + ICONS.share + '<span>Share Link</span></button>';
    }
    if (canEdit) {
      html += '<button type="button" class="dufs-popover-item" data-menu-act="edit" role="menuitem">' + ICONS.edit + '<span>' + (DATA.allow_upload ? 'Edit &amp; Live Preview' : 'View Code / Preview') + '</span></button>';
    }
    if (canOpenTab) {
      html += '<a class="dufs-popover-item" href="' + escapeHtml(dlHref) + '" target="_blank" rel="noopener noreferrer" role="menuitem">' + ICONS.extLink + '<span>Open in New Tab</span></a>';
    }
    html += '<button type="button" class="dufs-popover-item" data-menu-act="select" role="menuitem">' + ICONS.check + '<span>' + (isSelItem ? 'Deselect' : 'Select') + '</span></button>';
    if (DATA.allow_upload && DATA.allow_delete) {
      html += '<button type="button" class="dufs-popover-item" data-menu-act="rename" role="menuitem">' + ICONS.tag + '<span>Rename</span></button>';
      html += '<button type="button" class="dufs-popover-item" data-menu-act="move" role="menuitem">' + ICONS.folder + '<span>Move to...</span></button>';
    }
    if (DATA.allow_upload) {
      html += '<button type="button" class="dufs-popover-item" data-menu-act="copy" role="menuitem">' + ICONS.folder + '<span>Copy to...</span></button>';
    }
    html += '<button type="button" class="dufs-popover-item" data-menu-act="props" role="menuitem">' + ICONS.info + '<span>Details / Properties</span></button>';
    if (DATA.allow_delete) {
      html += '<button type="button" class="dufs-popover-item is-danger" data-menu-act="delete" role="menuitem">' + ICONS.trash + '<span>Delete</span></button>';
    }
  }
  html += '</div>';

  menu.innerHTML = html;
  menu.style.left = '';
  menu.style.top = '';
  closeTopPopovers('dufsRowActionMenu');
  menu.classList.remove('hidden');
  document.getElementById('dufsMenuBackdrop')?.classList.remove('hidden');
  attachBottomSheetDrag(menu, () => closeTopPopovers());

  menu.querySelectorAll('[data-menu-act]').forEach(el => {
    el.addEventListener('click', () => {
      const act = el.getAttribute('data-menu-act');
      closeTopPopovers();
      if (act === 'close') return;
      if (act === 'open') openItem(relPath, true);
      else if (act === 'drvinfo') openStorageInfoModal(name);
      else if (act === 'select') {
        const idx = visibleOrderedRels.indexOf(relPath);
        toggleRowSelection(relPath, idx, false);
      } else if (act === 'dl') triggerFastDownload(relPath);
      else if (act === 'dlzip') {
        const zUrl = itemUrlForRel(relPath, true) + '?zip';
        const a = document.createElement('a');
        a.href = zUrl;
        a.download = name + '.zip';
        document.body.appendChild(a);
        a.click();
        setTimeout(() => a.remove(), 200);
      } else if (act === 'edit') openTextEditorModal(relPath);
      else if (act === 'share') openPublicShareModal(relPath);
      else if (act === 'rename') promptRename(relPath);
      else if (act === 'move') promptBulkTransfer('move', [relPath]);
      else if (act === 'copy') promptBulkTransfer('copy', [relPath]);
      else if (act === 'props') openItemDetailsModal(relPath, isDir);
      else if (act === 'delete') promptDeleteSingle(relPath);
    });
  });
}

function revokeThumbResources() {
  if (activeThumbObserver) {
    try { activeThumbObserver.disconnect(); } catch (e) {}
    activeThumbObserver = null;
  }
  activeThumbUrls.forEach(u => {
    try { URL.revokeObjectURL(u); } catch (e) {}
  });
  activeThumbUrls.clear();
}

function loadLazyGridMedia(cardEl) {
  const imgEl = cardEl.querySelector('.dufs-grid-img-thumb[data-thumb-src], .dufs-grid-img-thumb[data-vid-src]');
  if (!imgEl || imgEl.dataset.thumbLoaded) return;
  imgEl.dataset.thumbLoaded = '1';
  const fallback = imgEl.nextElementSibling;
  const imgUrl = imgEl.getAttribute('data-thumb-src');
  const vidUrl = imgEl.getAttribute('data-vid-src');

  if (imgUrl) {
    fetch(imgUrl, { credentials: 'same-origin' })
      .then(r => { if (!r.ok) throw new Error('thumb'); return r.blob(); })
      .then(blob => {
        const objUrl = URL.createObjectURL(blob);
        activeThumbUrls.add(objUrl);
        imgEl.onload = () => {
          imgEl.classList.remove('hidden');
          fallback?.classList.add('hidden');
          URL.revokeObjectURL(objUrl);
          activeThumbUrls.delete(objUrl);
        };
        imgEl.onerror = () => {
          URL.revokeObjectURL(objUrl);
          activeThumbUrls.delete(objUrl);
        };
        imgEl.src = objUrl;
      })
      .catch(() => {});
    return;
  }

  if (vidUrl) {
    const vid = document.createElement('video');
    vid.muted = true;
    vid.playsInline = true;
    vid.preload = 'metadata';
    let done = false;
    const cleanupVid = () => {
      try { vid.pause(); } catch (e) {}
      try { vid.removeAttribute('src'); vid.load(); } catch (e) {}
    };
    const captureFrame = () => {
      if (done) return;
      done = true;
      try {
        const w = Math.min(320, vid.videoWidth || 320);
        const h = Math.min(200, Math.round((vid.videoHeight || 180) * (w / (vid.videoWidth || 320)))) || 180;
        const c = document.createElement('canvas');
        c.width = w;
        c.height = h;
        const ctx = c.getContext('2d');
        ctx?.drawImage(vid, 0, 0, w, h);
        c.toBlob(blob => {
          cleanupVid();
          if (!blob) return;
          const objUrl = URL.createObjectURL(blob);
          activeThumbUrls.add(objUrl);
          imgEl.onload = () => {
            imgEl.classList.remove('hidden');
            fallback?.classList.add('hidden');
            URL.revokeObjectURL(objUrl);
            activeThumbUrls.delete(objUrl);
          };
          imgEl.onerror = () => {
            URL.revokeObjectURL(objUrl);
            activeThumbUrls.delete(objUrl);
          };
          imgEl.src = objUrl;
        }, 'image/jpeg', 0.72);
      } catch (e) {
        cleanupVid();
      }
    };
    vid.addEventListener('seeked', captureFrame, { once: true });
    vid.addEventListener('loadeddata', () => {
      try { vid.currentTime = Math.min(0.6, (vid.duration || 1) * 0.15); } catch (e) { captureFrame(); }
    }, { once: true });
    vid.addEventListener('error', cleanupVid, { once: true });
    vid.src = vidUrl;
  }
}

function observeGridThumbnails(container) {
  if (!('IntersectionObserver' in window)) {
    container.querySelectorAll('.dufs-grid-card').forEach(loadLazyGridMedia);
    return;
  }
  if (!activeThumbObserver) {
    activeThumbObserver = new IntersectionObserver((entries) => {
      entries.forEach(en => {
        if (en.isIntersecting) {
          activeThumbObserver?.unobserve(en.target);
          loadLazyGridMedia(en.target);
        }
      });
    }, { rootMargin: '120px' });
  }
  container.querySelectorAll('.dufs-grid-card').forEach(c => activeThumbObserver.observe(c));
}

function buildEntryCardHtml(item, idx, relDir, isGrid) {
  const isDir = String(item.path_type || '').toLowerCase().includes('dir');
  const name = String(item.name || '');
  const relPath = joinRel(relDir, name);
  const isSel = selectedItems.has(relPath);
  const drvs = Array.isArray(cachedInfo?.drives) ? cachedInfo.drives : [];
  const rootDrive = (isAtContainerRoot() && isDir) ? drvs.find(d => d.name === name) : null;
  const cat = rootDrive ? 'usb' : getFileCategory(name, isDir);
  const ext = !isDir ? getExtName(name) : (rootDrive?.fs_type || '');
  const iconSvg = rootDrive ? ICONS.usb : (ICONS[cat] || ICONS.file);
  const extPill = ext ? `<span class="dufs-ext-badge cat-${cat}">${escapeHtml(ext)}</span>` : '';
  const encRel = escapeHtml(relPath);
  const encName = escapeHtml(name);
  const displayTitle = rootDrive
    ? (rootDrive.label && rootDrive.label !== name ? rootDrive.label + ' (/' + name + ')' : '/' + name)
    : name;

  const drvPct = rootDrive ? Math.max(0, Math.min(100, Number(rootDrive.used_pct) || 0)) : 0;
  const drvLvlCls = drvPct >= 90 ? ' is-crit' : (drvPct >= 75 ? ' is-warn' : '');

  if (isGrid) {
    const sizeText = rootDrive
      ? `${rootDrive.used_space || '--'} / ${rootDrive.total_space || '--'}`
      : (isDir ? 'Folder' : fmtBytes(item.size));
    let thumbHtml = `<div class="dufs-grid-stage-icon">${iconSvg}</div>`;
    if (!isDir && isThumbImageExt(name)) {
      const thumbUrl = wsdBaseUrl() + '/files/thumb?path=' + encodeURIComponent(relPath);
      thumbHtml = `<img class="dufs-grid-img-thumb hidden" data-thumb-src="${escapeHtml(thumbUrl)}" alt="${encName}"><div class="dufs-grid-stage-icon">${iconSvg}</div>`;
    } else if (!isDir && isVideoExt(name)) {
      const ftParam = filesSessionToken ? ('&ft=' + encodeURIComponent(filesSessionToken)) : '';
      const vidPreview = wsdBaseUrl() + '/files/stream?path=' + encodeURIComponent(relPath) + ftParam;
      thumbHtml = `<img class="dufs-grid-img-thumb hidden" data-vid-src="${escapeHtml(vidPreview)}" alt="${encName}"><div class="dufs-grid-stage-icon">${iconSvg}</div><span class="dufs-grid-play-badge">&#9654; VIDEO</span>`;
    }
    const gridProgHtml = rootDrive && rootDrive.mounted
      ? `<div class="dufs-drv-list-track" style="margin-top:4px;" title="${drvPct}% used"><div class="dufs-cap-fill${drvLvlCls}" style="width:${drvPct}%"></div></div>`
      : '';
    return `
      <div class="dufs-grid-card${isSel ? ' is-fm-selected' : ''}" data-idx="${idx}" data-rel="${encRel}" data-dir="${isDir ? '1' : '0'}" title="${escapeHtml(displayTitle)}">
        <div class="dufs-grid-stage is-tinted-${cat}">
          ${thumbHtml}
          <div class="dufs-grid-sel-overlay"><span class="dufs-sel-badge" aria-hidden="true">${ICONS.check}</span></div>
          <button type="button" class="dufs-grid-more-btn" data-stop="1" title="More actions" aria-label="More actions" data-act="more" data-rel="${encRel}" data-dir="${isDir ? '1' : '0'}">${ICONS.more}</button>
        </div>
        <div class="dufs-grid-card-body">
          <div class="dufs-grid-name" title="${escapeHtml(displayTitle)}">${escapeHtml(displayTitle)}</div>
          <div class="dufs-grid-meta">${extPill}<span>${escapeHtml(sizeText)}</span></div>
          ${gridProgHtml}
        </div>
      </div>
    `;
  }

  let meta = '';
  let listProgHtml = '';
  if (rootDrive) {
    meta = rootDrive.mounted
      ? `${rootDrive.used_space || '--'} / ${rootDrive.total_space || '--'}`
      : (rootDrive.ejected ? 'Safely Ejected' : 'Unmounted');
    if (rootDrive.mounted) {
      listProgHtml = `<div class="dufs-drv-list-track" role="progressbar" aria-valuenow="${drvPct}" aria-valuemin="0" aria-valuemax="100"><div class="dufs-cap-fill${drvLvlCls}" style="width:${drvPct}%"></div></div>`;
    }
  } else {
    const sizeText = isDir ? 'Folder' : fmtBytes(item.size);
    const timeText = fmtDate(item.mtime);
    meta = [sizeText, timeText].filter(Boolean).join(' • ');
  }
  return `
    <div class="setting-row-item setting-clickable-row${isSel ? ' is-fm-selected' : ''}" data-idx="${idx}" data-rel="${encRel}" data-dir="${isDir ? '1' : '0'}" title="${escapeHtml(displayTitle)}">
      <div style="display:flex; align-items:center; gap:10px; min-width:0; flex:1;">
        <div class="dufs-fm-row-icon cat-${cat}">${iconSvg}<span class="dufs-sel-badge" aria-hidden="true">${ICONS.check}</span></div>
        <div class="setting-label-col">
          <div class="dufs-drv-list-head">
            <span class="setting-label-bold" title="${escapeHtml(displayTitle)}">${escapeHtml(displayTitle)}</span>
            ${rootDrive && rootDrive.mounted ? `<span class="dufs-drv-row-pct${drvLvlCls}">${drvPct}%</span>` : ''}
          </div>
          <span class="setting-label-sub">${extPill}${escapeHtml(meta)}</span>
          ${listProgHtml}
        </div>
      </div>
      <div class="dufs-fm-item-actions" data-stop="1">
        ${buildItemActionButtonsHtml(relPath, name, isDir)}
      </div>
    </div>
  `;
}

function renderFileList() {
  const listEl = document.getElementById('dufsListContainer');
  if (!listEl) return;

  const seq = ++listRenderSeq;
  revokeThumbResources();

  const paths = getSortedPaths();
  const relDir = getRelDir();
  visibleOrderedRels = paths.map(p => joinRel(relDir, p.name));
  const isGrid = viewMode === 'grid';
  listEl.classList.toggle('dufs-grid-mode', isGrid);
  let headHtml = '';

  if (relDir && !PARAMS.q && !isGrid && !localSearchQuery) {
    const upRel = relDir.split('/').slice(0, -1).join('/');
    const upHref = upRel ? itemUrlForRel(upRel, true) : (DATA.uri_prefix || '/');
    headHtml += `
      <div class="setting-row-item setting-clickable-row dufs-parent-row" data-up-href="${escapeHtml(upHref)}">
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
    const searching = !!(PARAMS.q || localSearchQuery);
    if (searching) {
      headHtml += `
        <div class="mn-empty-state" style="grid-column:1/-1;">
          <div>No matching files or folders found.</div>
          <div class="mn-empty-actions">
            <button type="button" id="dufsEmptyClearSearchBtn" class="dufs-btn dufs-btn-ghost">Clear Search</button>
          </div>
        </div>
      `;
    } else if (isAtContainerRoot()) {
      const attachedDrvs = Array.isArray(cachedInfo?.drives) ? cachedInfo.drives : [];
      if (attachedDrvs.length > 0) {
        headHtml += `
          <div class="mn-empty-state" style="grid-column:1/-1;">
            <div>USB storage is safely ejected / unmounted (${attachedDrvs.map(x => '/' + escapeHtml(x.name)).join(', ')}).</div>
            <div class="mn-empty-actions">
              <button type="button" id="dufsEmptyMountBtn" class="dufs-btn dufs-btn-primary">Mount /${escapeHtml(attachedDrvs[0].name)}</button>
              <button type="button" id="dufsEmptyManageDrvBtn" class="dufs-btn dufs-btn-ghost">Storage Manager</button>
            </div>
          </div>
        `;
      } else {
        headHtml += '<div class="mn-empty-state" style="grid-column:1/-1;">No USB storage drives detected. Plug in a USB drive or SSD to begin.</div>';
      }
    } else if (DATA.allow_upload) {
      headHtml += `
        <div class="mn-empty-state" style="grid-column:1/-1;">
          <div>This folder is empty.</div>
          <div class="mn-empty-actions">
            <button type="button" id="dufsEmptyUploadBtn" class="dufs-btn dufs-btn-primary">Upload Files</button>
            <button type="button" id="dufsEmptyNewFolderBtn" class="dufs-btn dufs-btn-ghost">New Folder</button>
          </div>
        </div>
      `;
    } else {
      headHtml += '<div class="mn-empty-state" style="grid-column:1/-1;">This folder is empty.</div>';
    }
    listEl.innerHTML = headHtml;
    document.getElementById('dufsEmptyClearSearchBtn')?.addEventListener('click', () => document.getElementById('dufsClearSearchBtn')?.click());
    document.getElementById('dufsEmptyUploadBtn')?.addEventListener('click', () => document.getElementById('dufsUploadInput')?.click());
    document.getElementById('dufsEmptyNewFolderBtn')?.addEventListener('click', promptNewFolder);
    document.getElementById('dufsEmptyManageDrvBtn')?.addEventListener('click', () => openStoragePage());
    document.getElementById('dufsEmptyMountBtn')?.addEventListener('click', async () => {
      const drv0 = Array.isArray(cachedInfo?.drives) ? cachedInfo.drives[0] : null;
      if (!drv0) return;
      const btn = document.getElementById('dufsEmptyMountBtn');
      if (btn) { btn.disabled = true; btn.textContent = 'Mounting...'; }
      try {
        const res = await wsdFetch('/files/disk/mount', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ device: drv0.name })
        });
        const out = await res.json().catch(() => ({}));
        if (res.ok && out.status === 'ok') {
          showToast(out.message || 'Drive mounted');
          await fetchStorageInfoQuiet();
          await reloadCurrentListing();
        } else {
          showToast(out.message || 'Mount failed', 'error');
        }
      } catch (e) {
        showToast('Mount failed: ' + e.message, 'error');
      } finally {
        if (btn) btn.disabled = false;
      }
    });
    bindListRowEvents(listEl);
    return;
  }

  const firstEnd = Math.min(paths.length, RENDER_CHUNK_SIZE);
  let initialHtml = headHtml;
  for (let i = 0; i < firstEnd; i++) {
    initialHtml += buildEntryCardHtml(paths[i], i, relDir, isGrid);
  }
  listEl.innerHTML = initialHtml;
  bindListRowEvents(listEl);
  if (isGrid) observeGridThumbnails(listEl);

  if (firstEnd < paths.length) {
    let cursor = firstEnd;
    const pumpChunk = () => {
      if (seq !== listRenderSeq) return;
      const nextEnd = Math.min(paths.length, cursor + RENDER_CHUNK_SIZE);
      const wrap = document.createElement('div');
      let chunkHtml = '';
      for (let i = cursor; i < nextEnd; i++) {
        chunkHtml += buildEntryCardHtml(paths[i], i, relDir, isGrid);
      }
      wrap.innerHTML = chunkHtml;
      const nodes = Array.from(wrap.children);
      const frag = document.createDocumentFragment();
      nodes.forEach(n => frag.appendChild(n));
      listEl.appendChild(frag);
      nodes.forEach(n => {
        bindListRowEvents(n.parentElement === listEl ? n : listEl);
      });
      if (isGrid) observeGridThumbnails(listEl);
      cursor = nextEnd;
      if (cursor < paths.length) requestAnimationFrame(pumpChunk);
    };
    requestAnimationFrame(pumpChunk);
  }
}

function toggleRowSelection(rel, idx, shiftKey) {
  if (isAtContainerRoot()) {
    showToast('Open a drive to select files or folders', 'error');
    return;
  }
  const listEl = document.getElementById('dufsListContainer');
  if (!rel || !listEl) return;
  const nextChecked = !selectedItems.has(rel);
  if (shiftKey && lastClickedIdx >= 0 && idx >= 0 && visibleOrderedRels.length > 0) {
    const start = Math.min(lastClickedIdx, idx);
    const end = Math.max(lastClickedIdx, idx);
    for (let i = start; i <= end; i++) {
      const itemRel = visibleOrderedRels[i];
      if (!itemRel) continue;
      if (nextChecked) selectedItems.add(itemRel);
      else selectedItems.delete(itemRel);
      listEl.querySelector('[data-idx="' + i + '"]')?.classList.toggle('is-fm-selected', nextChecked);
    }
  } else {
    if (nextChecked) selectedItems.add(rel);
    else selectedItems.delete(rel);
    listEl.querySelectorAll('[data-idx="' + idx + '"]').forEach(el => {
      el.classList.toggle('is-fm-selected', nextChecked);
    });
  }
  if (idx >= 0) lastClickedIdx = idx;
  updateSelectionBar();
}

let suppressRowClick = { rel: '', until: 0 };

function bindListRowEvents(scopeRoot) {
  const listEl = scopeRoot || document.getElementById('dufsListContainer');
  if (!listEl) return;

  const isSingleNode = listEl !== document.getElementById('dufsListContainer');
  const targetsUp = isSingleNode ? (listEl.hasAttribute('data-up-href') ? [listEl] : []) : listEl.querySelectorAll('[data-up-href]');
  targetsUp.forEach(el => {
    el.addEventListener('click', () => {
      spaNavigate(el.getAttribute('data-up-href') || '/', true);
    });
  });

  listEl.querySelectorAll('[data-stop="1"]').forEach(el => {
    el.addEventListener('click', (e) => e.stopPropagation());
    el.addEventListener('pointerdown', (e) => e.stopPropagation());
  });

  listEl.querySelectorAll('button[data-act="dl"]').forEach(btn => {
    btn.addEventListener('click', () => triggerFastDownload(btn.getAttribute('data-rel') || ''));
  });
  listEl.querySelectorAll('button[data-act="drvinfo"]').forEach(btn => {
    btn.addEventListener('click', (e) => {
      e.stopPropagation();
      const rel = btn.getAttribute('data-rel') || '';
      const drvName = rel.split('/').filter(Boolean)[0] || rel;
      openStoragePage(drvName);
    });
  });
  listEl.querySelectorAll('button[data-act="more"]').forEach(btn => {
    btn.addEventListener('click', (e) => {
      e.stopPropagation();
      const rel = btn.getAttribute('data-rel') || '';
      const isDir = btn.getAttribute('data-dir') === '1';
      openRowActionMenu(btn, rel, isDir);
    });
  });

  const rows = isSingleNode && listEl.hasAttribute('data-rel') ? [listEl] : listEl.querySelectorAll('[data-rel]');
  rows.forEach(row => {
    if (!row.classList.contains('setting-row-item') && !row.classList.contains('dufs-grid-card')) return;
    let holdTimer = null;
    let startX = 0;
    let startY = 0;

    const clearHold = () => {
      if (holdTimer) {
        clearTimeout(holdTimer);
        holdTimer = null;
      }
    };

    row.addEventListener('pointerdown', (e) => {
      if (e.pointerType === 'mouse' && e.button !== 0) return;
      if (e.target.closest?.('[data-stop="1"]')) return;
      clearHold();
      startX = e.clientX;
      startY = e.clientY;
      holdTimer = setTimeout(() => {
        holdTimer = null;
        const rel = row.getAttribute('data-rel') || '';
        const idx = parseInt(row.getAttribute('data-idx') || '-1', 10);
        suppressRowClick = { rel, until: Date.now() + 450 };
        try { navigator.vibrate?.(15); } catch (err) {}
        toggleRowSelection(rel, idx, false);
      }, 400);
    });

    row.addEventListener('pointermove', (e) => {
      if (!holdTimer) return;
      if (Math.hypot(e.clientX - startX, e.clientY - startY) > 10) {
        clearHold();
      }
    });
    row.addEventListener('pointerup', clearHold);
    row.addEventListener('pointercancel', clearHold);
    row.addEventListener('pointerleave', clearHold);

    row.addEventListener('contextmenu', (e) => {
      if (e.target.closest?.('[data-stop="1"]')) return;
      e.preventDefault();
      clearHold();
      const rel = row.getAttribute('data-rel') || '';
      const idx = parseInt(row.getAttribute('data-idx') || '-1', 10);
      toggleRowSelection(rel, idx, e.shiftKey);
    });

    row.addEventListener('click', (e) => {
      const rel = row.getAttribute('data-rel') || '';
      if (suppressRowClick.rel === rel && Date.now() < suppressRowClick.until) {
        suppressRowClick = { rel: '', until: 0 };
        e.preventDefault();
        return;
      }
      const idx = parseInt(row.getAttribute('data-idx') || '-1', 10);
      if (selectedItems.size > 0 || e.ctrlKey || e.metaKey || e.shiftKey) {
        e.preventDefault();
        toggleRowSelection(rel, idx, e.shiftKey);
        return;
      }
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

  const visible = getSortedPaths();
  const n = selectedItems.size;
  const total = visible.length;
  if (bar) bar.classList.toggle('hidden', n === 0);
  document.body.classList.toggle('has-sel-bar', n > 0);
  document.documentElement.style.setProperty('--sel-bar-offset', (n > 0 && bar) ? (Math.max(84, bar.offsetHeight + 18) + 'px') : '0px');
  if (cnt) cnt.textContent = n + ' selected';
  if (copyBtn) copyBtn.classList.toggle('hidden', !DATA?.allow_upload);
  if (moveBtn) moveBtn.classList.toggle('hidden', !(DATA?.allow_upload && DATA?.allow_delete));
  if (delBtn) delBtn.classList.toggle('hidden', !DATA?.allow_delete);

  if (selAllBtn) {
    const allSel = total > 0 && n === total;
    selAllBtn.classList.toggle('is-primary', allSel);
    selAllBtn.title = allSel ? 'Deselect All' : 'Select All (Ctrl/Cmd+A)';
    selAllBtn.setAttribute('aria-label', selAllBtn.title);
  }
}

function selectAllVisible() {
  const relDir = getRelDir();
  const paths = getSortedPaths();
  if (paths.length === 0) return;
  paths.forEach(p => selectedItems.add(joinRel(relDir, p.name)));
  renderFileList();
  updateSelectionBar();
}

function toggleSelectAll() {
  const paths = getSortedPaths();
  if (paths.length === 0) return;
  if (selectedItems.size === paths.length) {
    selectedItems.clear();
    renderFileList();
    updateSelectionBar();
  } else {
    selectAllVisible();
  }
}

function invertSelection() {
  const relDir = getRelDir();
  const paths = getSortedPaths();
  if (paths.length === 0) return;
  paths.forEach(p => {
    const r = joinRel(relDir, p.name);
    if (selectedItems.has(r)) selectedItems.delete(r);
    else selectedItems.add(r);
  });
  renderFileList();
  updateSelectionBar();
}

function clearSelection() {
  selectedItems.clear();
  lastClickedIdx = -1;
  renderFileList();
  updateSelectionBar();
}

function setLightboxZoom(z) {
  const imgEl = document.getElementById('dufsPreviewImg');
  const lblEl = document.getElementById('dufsPreviewZoomResetBtn');
  const clamped = Math.max(1, Math.min(4, Number(z) || 1));
  imagePreviewState.zoom = clamped;
  if (imgEl) {
    imgEl.style.transform = clamped === 1 ? '' : ('scale(' + clamped.toFixed(2) + ')');
    imgEl.style.cursor = clamped > 1 ? 'zoom-out' : 'zoom-in';
  }
  if (lblEl) lblEl.textContent = Math.round(clamped * 100) + '%';
}

function updateImagePreviewModalContent() {
  const list = imagePreviewState.list;
  const idx = imagePreviewState.index;
  if (!list.length || idx < 0 || idx >= list.length) return;
  const rel = list[idx];
  const fname = rel.split('/').pop() || 'Image';
  const directUrl = itemUrlForRel(rel, false);
  const titleEl = document.getElementById('dufsModalTitle');
  const descEl = document.getElementById('dufsModalDesc');
  const imgEl = document.getElementById('dufsPreviewImg');
  const cntEl = document.getElementById('dufsPreviewCounter');
  const prevBtn = document.getElementById('dufsPreviewPrevBtn');
  const nextBtn = document.getElementById('dufsPreviewNextBtn');
  const dlEl = document.getElementById('dufsPreviewDlLink');

  const itemObj = (Array.isArray(DATA?.paths) ? DATA.paths : []).find(p => joinRel(getRelDir(), p.name) === rel);
  const sizePart = (itemObj && itemObj.size) ? fmtBytes(itemObj.size) : '';
  if (titleEl) titleEl.textContent = fname;
  if (descEl) descEl.textContent = sizePart ? (sizePart + ' • Loading...') : 'Image Preview';
  setLightboxZoom(1);
  if (imgEl) {
    imgEl.onload = () => {
      if (descEl && imgEl.naturalWidth) {
        descEl.textContent = (sizePart ? sizePart + ' • ' : '') + imgEl.naturalWidth + ' × ' + imgEl.naturalHeight;
      }
    };
    imgEl.src = directUrl;
    imgEl.alt = fname;
  }
  if (cntEl) cntEl.textContent = (idx + 1) + ' / ' + list.length;
  if (prevBtn) prevBtn.disabled = idx <= 0;
  if (nextBtn) nextBtn.disabled = idx >= list.length - 1;
  if (dlEl) {
    dlEl.href = getDownloadUrl(rel);
    dlEl.setAttribute('download', fname);
  }
}

function stepImagePreview(delta) {
  const next = imagePreviewState.index + delta;
  if (next < 0 || next >= imagePreviewState.list.length) return;
  imagePreviewState.index = next;
  updateImagePreviewModalContent();
}

function bindEditorGutter(gutterEl, taEl) {
  if (!gutterEl || !taEl) return;
  const syncLines = () => {
    const count = Math.max(1, String(taEl.value || '').split('\n').length);
    let out = '';
    for (let i = 1; i <= count; i++) out += (i === 1 ? '' : '\n') + i;
    gutterEl.textContent = out;
  };
  const syncScroll = () => {
    gutterEl.scrollTop = taEl.scrollTop;
  };
  syncLines();
  taEl.addEventListener('input', syncLines);
  taEl.addEventListener('scroll', syncScroll);
}

async function openTextEditorModal(relPath) {
  if (typeof window.openWorkspaceEditor === 'function') {
    await window.openWorkspaceEditor(relPath);
    return;
  }
}

async function openItem(relPath, isDir) {
  if (isDir) {
    spaNavigate(itemUrlForRel(relPath, true), true);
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
        desc: 'Image Preview',
        hideCancel: true,
        saveLabel: 'Close',
        html: `
          <div style="padding:8px;border-radius:12px;background:var(--card-inner);border:1px solid var(--border-main);">
            <div class="dufs-lightbox-stage" id="dufsLightboxStage">
              <img id="dufsPreviewImg" class="dufs-lightbox-img" src="${escapeHtml(directUrl)}" alt="${escapeHtml(fname)}">
            </div>
            <div class="dufs-img-nav-row">
              <div style="display:flex;align-items:center;gap:5px;">
                <button type="button" id="dufsPreviewPrevBtn" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 10px;font-size:11px;">&larr; Prev</button>
                <span id="dufsPreviewCounter" class="dufs-img-counter">${idx + 1} / ${imgs.length}</span>
                <button type="button" id="dufsPreviewNextBtn" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 10px;font-size:11px;">Next &rarr;</button>
              </div>
              <div style="display:flex;align-items:center;gap:4px;">
                <button type="button" id="dufsPreviewZoomOutBtn" class="dufs-speed-pill" title="Zoom Out">-</button>
                <button type="button" id="dufsPreviewZoomResetBtn" class="dufs-speed-pill is-active" title="Reset Zoom">100%</button>
                <button type="button" id="dufsPreviewZoomInBtn" class="dufs-speed-pill" title="Zoom In">+</button>
                <a id="dufsPreviewDlLink" href="${escapeHtml(fastDlUrl)}" download="${escapeHtml(fname)}" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 10px;font-size:11px;margin-left:4px;">Download</a>
              </div>
            </div>
          </div>
        `
      });
      imagePreviewState = { list: imgs, index: idx, zoom: 1 };
      document.getElementById('dufsPreviewPrevBtn')?.addEventListener('click', () => stepImagePreview(-1));
      document.getElementById('dufsPreviewNextBtn')?.addEventListener('click', () => stepImagePreview(1));
      document.getElementById('dufsPreviewZoomOutBtn')?.addEventListener('click', () => setLightboxZoom((imagePreviewState.zoom || 1) - 0.5));
      document.getElementById('dufsPreviewZoomResetBtn')?.addEventListener('click', () => setLightboxZoom(1));
      document.getElementById('dufsPreviewZoomInBtn')?.addEventListener('click', () => setLightboxZoom((imagePreviewState.zoom || 1) + 0.5));
      document.getElementById('dufsPreviewImg')?.addEventListener('dblclick', () => setLightboxZoom((imagePreviewState.zoom || 1) > 1 ? 1 : 2));
      document.getElementById('dufsLightboxStage')?.addEventListener('wheel', (e) => {
        if (!e.ctrlKey && e.deltaY) {
          e.preventDefault();
          setLightboxZoom((imagePreviewState.zoom || 1) + (e.deltaY < 0 ? 0.25 : -0.25));
        }
      }, { passive: false });
      updateImagePreviewModalContent();
      return;
    }

    const itemObj = (DATA?.paths || []).find(p => p.name === fname);
    const sizeLbl = (itemObj && itemObj.size) ? (fmtBytes(itemObj.size) + ' • ') : '';
    let bodyHtml = '';
    if (isVideoExt(fname)) {
      bodyHtml = `
        <video id="dufsModalMediaPlayer" src="${escapeHtml(streamUrl)}" data-fallback-src="${escapeHtml(directUrl)}" controls controlsList="nodownload noplaybackrate" disablePictureInPicture autoplay playsinline preload="metadata" onerror="if(!this.dataset.fb){this.dataset.fb='1';this.src=this.dataset.fallbackSrc||'';}" style="width:100%;max-height:60vh;border-radius:10px;background:#000;display:block;"></video>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;margin-top:10px;flex-wrap:wrap;">
          <div id="dufsSpeedBar" style="display:flex;align-items:center;gap:4px;flex-wrap:wrap;">
            ${['0.75', '1', '1.25', '1.5', '2'].map(r => `<button type="button" class="dufs-speed-pill${r === '1' ? ' is-active' : ''}" data-rate="${r}">${r}x</button>`).join('')}
          </div>
          <a href="${escapeHtml(fastDlUrl)}" download="${escapeHtml(fname)}" class="dufs-btn dufs-btn-ghost" style="height:28px;padding:0 12px;font-size:11px;">Download</a>
        </div>
      `;
    } else {
      bodyHtml = `
        <audio id="dufsModalMediaPlayer" src="${escapeHtml(streamUrl)}" data-fallback-src="${escapeHtml(directUrl)}" controls autoplay preload="metadata" onerror="if(!this.dataset.fb){this.dataset.fb='1';this.src=this.dataset.fallbackSrc||'';}" style="width:100%;"></audio>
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

  if (isPdfExt(fname)) {
    openModal({
      title: fname,
      desc: 'PDF Document Viewer',
      hideCancel: true,
      saveLabel: 'Close',
      noAutoFocus: true,
      html: `
        <div style="display:flex;flex-direction:column;gap:8px;">
          <div style="display:flex;justify-content:flex-end;gap:6px;">
            <a href="${escapeHtml(fastDlUrl)}" download="${escapeHtml(fname)}" class="dufs-speed-pill" style="text-decoration:none;">Download</a>
            <a href="${escapeHtml(directUrl)}" target="_blank" rel="noopener noreferrer" class="dufs-speed-pill is-active" style="text-decoration:none;">Open Tab</a>
          </div>
          <iframe class="dufs-sandbox-frame" src="${escapeHtml(directUrl)}" title="${escapeHtml(fname)}"></iframe>
        </div>
      `
    });
    return;
  }

  if (isHtmlDocExt(fname) || isTextExt(fname)) {
    if (typeof window.openWorkspaceEditor === 'function') {
      await window.openWorkspaceEditor(relPath);
      return;
    }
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
  if (guardContainerRootWrite()) return;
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
      const res = await fetch(itemUrlInCurrent(name, true), { method: 'MKCOL', credentials: 'same-origin' });
      if (!res.ok) {
        showToast(formatHttpErr(res.status, 'Failed to create folder (' + res.status + ')'), 'error');
        return false;
      }
      showToast('Created folder: ' + name);
      await reloadCurrentListing();
    }
  });
}

function promptNewFile() {
  if (guardContainerRootWrite()) return;
  openModal({
    title: 'New File',
    desc: 'Create an empty (0 B) or text file inside the current folder.',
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
      const rawContent = document.getElementById('dufsNewFileBody')?.value;
      const body = rawContent ?? '';
      if (!name) {
        showToast('File name required', 'error');
        return false;
      }
      const blob = new Blob([body], { type: 'text/plain' });
      const res = await fetch(itemUrlInCurrent(name, false), { method: 'PUT', credentials: 'same-origin', body: blob });
      if (!res.ok) {
        showToast(formatHttpErr(res.status, 'Failed to create file (' + res.status + ')'), 'error');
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
  const curEntry = (Array.isArray(DATA?.paths) ? DATA.paths : []).find(p => joinRel(getRelDir(), p.name) === relPath);
  const isDir = !!(curEntry && String(curEntry.path_type || '').toLowerCase().includes('dir'));
  openModal({
    title: 'Rename Item',
    desc: 'Enter the new name for this file or folder.',
    saveLabel: 'Rename',
    html: '<label style="display:block;font-size:11px;font-weight:700;color:var(--text-dim);margin-bottom:6px;">New Name</label><input id="dufsRenameInp" class="dufs-input" value="' + escapeHtml(curName) + '">',
    onAfterOpen: (inp) => {
      const dotIdx = !isDir ? curName.lastIndexOf('.') : -1;
      if (dotIdx > 0 && inp.setSelectionRange) {
        inp.setSelectionRange(0, dotIdx);
      } else if (inp.select) {
        inp.select();
      }
    },
    onSave: async () => {
      const newName = (document.getElementById('dufsRenameInp')?.value || '').trim().replace(/[\\/]/g, '');
      if (!newName || newName === curName) return;
      const srcUrl = itemUrlForRel(relPath, isDir);
      const dstUrl = itemUrlForRel(joinRel(dir, newName), isDir);
      const res = await fetch(srcUrl, { method: 'MOVE', credentials: 'same-origin', headers: { Destination: dstUrl } });
      if (!res.ok) {
        showToast(formatHttpErr(res.status, 'Rename failed (' + res.status + ')'), 'error');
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
  let sumBytes = 0;
  const relDir = getRelDir();
  (Array.isArray(DATA?.paths) ? DATA.paths : []).forEach(p => {
    const r = joinRel(relDir, p.name);
    if (items.includes(r) && p.size) sumBytes += Number(p.size) || 0;
  });
  const sizeNote = sumBytes > 0 ? (' (' + fmtBytes(sumBytes) + ')') : '';
  const targetLabel = items.length === 1
    ? '<strong>' + escapeHtml(singleName) + '</strong>' + escapeHtml(sizeNote)
    : ('<strong>' + items.length + '</strong> selected items' + escapeHtml(sizeNote));

  openModal({
    title: items.length === 1 ? 'Delete Item' : 'Delete Selected Items',
    desc: canTrash
      ? 'Move to Recycle Bin to restore later, or delete permanently.'
      : 'Router root (/) selected; Recycle Bin is disabled for flash safety.',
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
        <div style="font-size:11px; color:var(--text-dim); text-align:center;">Immediately erases from disk and cannot be undone.</div>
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
      updateSelectionBar();
      const undoIds = Array.isArray(d.moved_ids) ? d.moved_ids : [];
      showToast(d.message || 'Moved to Recycle Bin', undoIds.length > 0 ? {
        actionLabel: 'Undo',
        onAction: async () => {
          const rr = await wsdFetch('/files/trash/restore', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ ids: undoIds })
          });
          if (rr.ok) {
            showToast('Restored deleted item(s)');
            await reloadCurrentListing();
            fetchStorageInfoQuiet();
          } else {
            showToast('Unable to undo delete', 'error');
          }
        }
      } : undefined);
      await reloadCurrentListing();
      fetchStorageInfoQuiet();
    } catch (e) {
      showToast('Failed to move to Recycle Bin', 'error');
    }
  });

  document.getElementById('dufsDelPermBtn')?.addEventListener('click', async () => {
    closeModal(false);
    let okCnt = 0;
    let lastErr = '';
    const entryMap = new Map((Array.isArray(DATA?.paths) ? DATA.paths : []).map(p => [
      joinRel(getRelDir(), p.name),
      String(p.path_type || '').toLowerCase().includes('dir')
    ]));
    for (const rel of items) {
      const isDirHint = entryMap.get(rel) === true;
      try {
        let res = await fetch(itemUrlForRel(rel, isDirHint), { method: 'DELETE', credentials: 'same-origin' });
        if (!res.ok && (res.status === 404 || res.status === 405 || res.status === 409)) {
          res = await fetch(itemUrlForRel(rel, !isDirHint), { method: 'DELETE', credentials: 'same-origin' });
        }
        if (res.ok) {
          okCnt++;
          selectedItems.delete(rel);
        } else {
          const errTxt = await res.text().catch(() => '');
          lastErr = formatHttpErr(res.status, errTxt.trim() || ('Permanent delete failed (' + res.status + ')'));
        }
      } catch (e) {
        lastErr = e && e.message ? e.message : 'Permanent delete request failed';
      }
    }
    updateSelectionBar();
    if (okCnt > 0) {
      showToast('Permanently deleted ' + okCnt + ' item' + (okCnt === 1 ? '' : 's'));
      await reloadCurrentListing();
      fetchStorageInfoQuiet();
    } else {
      showToast(lastErr || 'Permanent delete failed', 'error');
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
        const dirLbl = formatParentFolderLabel(it.orig_rel);
        const metaParts = [dirLbl, it.is_dir ? 'Folder' : fmtBytes(it.size), fmtDate(it.deleted_at)].filter(Boolean).join(' • ');
        return `
          <div class="dufs-trash-item">
            <div class="dufs-trash-item-info">
              <div class="dufs-trash-item-name" title="${escapeHtml(it.orig_rel)}">${escapeHtml(it.name)}</div>
              <div class="dufs-trash-item-meta">${escapeHtml(metaParts)}</div>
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
      isSheet: true,
      hideFooter: true,
      html: renderTrashModalHtml(data)
    });
    bindTrashHandlers();
  } catch (e) {
    showToast('Unable to open Recycle Bin', 'error');
  }
}

function buildPublicShareDisplayUrl(shareObj, ipVer) {
  if (!shareObj) return '';
  const wantHttps = window.location.protocol === 'https:';
  if (ipVer === 'ipv6') {
    if (wantHttps && shareObj.https_url_v6) return shareObj.https_url_v6;
    return shareObj.http_url_v6 || shareObj.https_url_v6 || '';
  }
  if (ipVer === 'ipv4') {
    if (wantHttps && shareObj.https_url_v4) return shareObj.https_url_v4;
    if (shareObj.http_url_v4 || shareObj.https_url_v4) return shareObj.http_url_v4 || shareObj.https_url_v4 || '';
  }
  if (wantHttps && shareObj.https_url) return shareObj.https_url;
  return shareObj.http_url || shareObj.https_url || '';
}

async function openPublicShareModal(relPath) {
  const fname = relPath.split('/').pop() || 'File';
  let activeToken = '';
  let activeExpiryHours = 24;
  let activeIpVer = window.location.hostname.includes(':') ? 'ipv6' : 'ipv4';

  const upsertShare = async (payload) => {
    const res = await wsdFetch('/files/share', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(Object.assign({ path: relPath }, payload || {}))
    });
    if (!res.ok) {
      const errD = await res.json().catch(() => ({}));
      showToast(errD.message || errD.error || 'Failed to update share link', 'error');
      return null;
    }
    return await res.json();
  };

  try {
    const first = await upsertShare({});
    if (!first || !first.share) return;
    activeToken = first.share.token || '';
    if (first.share.expires_at === 0) activeExpiryHours = 0;

    let lastResObj = first;
    const renderBody = (resObj, chosenHours) => {
      const hasV6 = !!(resObj.https_url_v6 || resObj.http_url_v6);
      const hasV4 = !!(resObj.https_url_v4 || resObj.http_url_v4 || resObj.https_url || resObj.http_url);
      if (activeIpVer === 'ipv6' && !hasV6) activeIpVer = 'ipv4';
      const shareUrl = buildPublicShareDisplayUrl(resObj, activeIpVer) || buildPublicShareDisplayUrl(resObj);
      const hasPin = !!resObj.share?.has_pin;
      const qrHtml = (typeof window.generateQrSvg === 'function')
        ? window.generateQrSvg(shareUrl, 168)
        : '<div style="font-size:11px;color:var(--text-dim);">QR helper unavailable</div>';
      const expPresets = [
        { hours: 24, label: '24 Hours' },
        { hours: 1, label: '1 Hour' },
        { hours: 168, label: '7 Days' },
        { hours: 0, label: 'Never Expires' }
      ];
      const statusBadge = resObj.reused
        ? '<span class="dufs-ext-badge cat-dir" style="margin-right:6px;">REUSED EXISTING</span>'
        : '';
      const ipSwitcherHtml = (hasV4 && hasV6) ? `
          <div style="display:flex; align-items:center; justify-content:center; gap:6px; flex-wrap:wrap;" role="group" aria-label="Share IP Version">
            <button type="button" class="dufs-speed-pill${activeIpVer === 'ipv4' ? ' is-active' : ''}" data-share-ipver="ipv4">IPv4 (LAN)</button>
            <button type="button" class="dufs-speed-pill${activeIpVer === 'ipv6' ? ' is-active' : ''}" data-share-ipver="ipv6">IPv6 (Public)</button>
          </div>` : '';
      return `
        <div class="dufs-share-card">
          <div style="font-size:12px; color:var(--text-muted); text-align:center;">
            ${statusBadge}${hasPin ? 'Protected with PIN: viewers must enter your PIN for ' : 'Anyone with network reachability and this link or QR code can access '}<strong>${escapeHtml(fname)}</strong>.
          </div>
          ${ipSwitcherHtml}
          <div class="dufs-share-qr-wrap">${qrHtml}</div>
          <div class="dufs-share-url-row">
            <input type="text" id="dufsShareUrlInp" class="dufs-share-url-input" readonly value="${escapeHtml(shareUrl)}">
            <button type="button" id="dufsShareCopyBtn" class="dufs-btn dufs-btn-primary" style="height:36px;padding:0 14px;">Copy</button>
          </div>
          <div class="dufs-share-url-row" style="width:100%;">
            <input type="password" id="dufsSharePinInp" class="dufs-share-url-input" placeholder="${hasPin ? 'Enter new PIN to change (or clear)' : 'Optional PIN / password (blank = open)'}" autocomplete="off">
            <button type="button" id="dufsSharePinSetBtn" class="dufs-btn dufs-btn-secondary" style="height:36px;padding:0 12px;font-size:11.5px;">${hasPin ? 'Update PIN' : 'Set PIN'}</button>
            ${hasPin ? '<button type="button" id="dufsSharePinClrBtn" class="dufs-btn dufs-btn-secondary" style="height:36px;padding:0 10px;font-size:11.5px;">Unlock</button>' : ''}
          </div>
          <div style="width:100%; display:flex; align-items:center; justify-content:space-between; gap:6px; flex-wrap:wrap;">
            <div style="display:flex; align-items:center; gap:5px; flex-wrap:wrap;">
              ${expPresets.map(p => `<button type="button" class="dufs-speed-pill${p.hours === chosenHours ? ' is-active' : ''}" data-share-exp="${p.hours}">${p.label}</button>`).join('')}
            </div>
            <div style="display:flex; align-items:center; gap:6px;">
              <button type="button" id="dufsShareRegenBtn" class="dufs-btn dufs-btn-secondary" style="height:30px;padding:0 10px;font-size:11px;" title="Replace token">New Link</button>
              <a id="dufsShareOpenLink" href="${escapeHtml(shareUrl)}" target="_blank" rel="noopener noreferrer" class="dufs-btn dufs-btn-secondary" style="height:30px;padding:0 11px;font-size:11px;display:inline-flex;align-items:center;text-decoration:none;">Open</a>
              <button type="button" id="dufsShareRevokeBtn" class="dufs-btn dufs-btn-danger" style="height:30px;padding:0 11px;font-size:11px;">Revoke</button>
            </div>
          </div>
        </div>
      `;
    };

    const bindShareHandlers = () => {
      const bodyEl = document.getElementById('dufsModalBody');
      if (!bodyEl) return;
      const updateView = (next, hrs, toastMsg) => {
        if (!next || !next.share) return;
        lastResObj = next;
        activeToken = next.share.token || '';
        activeExpiryHours = hrs;
        bodyEl.innerHTML = renderBody(next, hrs);
        bindShareHandlers();
        if (toastMsg) showToast(toastMsg);
      };
      bodyEl.querySelectorAll('[data-share-ipver]').forEach(btn => {
        if (btn.disabled) return;
        btn.addEventListener('click', () => {
          const v = btn.getAttribute('data-share-ipver') || 'ipv4';
          if (v === activeIpVer) return;
          activeIpVer = v;
          bodyEl.innerHTML = renderBody(lastResObj, activeExpiryHours);
          bindShareHandlers();
        });
      });
      document.getElementById('dufsShareCopyBtn')?.addEventListener('click', () => {
        const val = document.getElementById('dufsShareUrlInp')?.value || '';
        if (val) copyTextSafe(val, 'Public link copied!');
      });
      document.getElementById('dufsSharePinSetBtn')?.addEventListener('click', async () => {
        const pin = (document.getElementById('dufsSharePinInp')?.value || '').trim();
        if (!pin) {
          showToast('Enter a PIN first', 'error');
          return;
        }
        const next = await upsertShare({ expiry_hours: activeExpiryHours, pin: pin });
        updateView(next, activeExpiryHours, 'PIN protection updated');
      });
      document.getElementById('dufsSharePinClrBtn')?.addEventListener('click', async () => {
        const next = await upsertShare({ expiry_hours: activeExpiryHours, clear_pin: true });
        updateView(next, activeExpiryHours, 'PIN removed (open share)');
      });
      document.getElementById('dufsShareRegenBtn')?.addEventListener('click', async () => {
        const next = await upsertShare({ expiry_hours: activeExpiryHours, regenerate: true });
        updateView(next, activeExpiryHours, 'Generated fresh share URL');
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
          const hrs = parseInt(btn.getAttribute('data-share-exp') || '24', 10) || 0;
          if (hrs === activeExpiryHours) return;
          const next = await upsertShare({ expiry_hours: hrs });
          updateView(next, hrs, 'Updated link expiry');
        });
      });
    };

    openModal({
      title: 'Public Share Link',
      desc: fname + ' • ' + (first.share.has_pin ? 'PIN Protected' : '24h Default Expiry'),
      hideCancel: true,
      saveLabel: 'Done',
      html: renderBody(first, activeExpiryHours)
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
    let listIpVer = window.location.hostname.includes(':') ? 'ipv6' : 'ipv4';

    const renderList = (shares) => {
      if (!Array.isArray(shares) || shares.length === 0) {
        return '<div class="mn-empty-state">No active public links. Use the menu on any file to create a link and QR code.</div>';
      }
      const anyV4 = shares.some(s => s && (s.https_url_v4 || s.http_url_v4 || s.https_url || s.http_url));
      const anyV6 = shares.some(s => s && (s.https_url_v6 || s.http_url_v6));
      if (listIpVer === 'ipv6' && !anyV6) listIpVer = 'ipv4';
      const missingCount = shares.filter(s => s && s.missing).length;
      const ipMgrPills = (anyV4 && anyV6) ? `
          <div style="display:flex;align-items:center;gap:5px;flex-wrap:wrap;">
            <button type="button" class="dufs-speed-pill${listIpVer === 'ipv4' ? ' is-active' : ''}" data-mgr-ipver="ipv4">IPv4</button>
            <button type="button" class="dufs-speed-pill${listIpVer === 'ipv6' ? ' is-active' : ''}" data-mgr-ipver="ipv6">IPv6 (Public)</button>
          </div>` : '<div></div>';
      const topBar = (anyV4 && anyV6 || missingCount > 0) ? `
        <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;margin-bottom:10px;flex-wrap:wrap;">
          ${ipMgrPills}
          ${missingCount > 0 ? `<button type="button" id="dufsCleanMissingSharesBtn" class="dufs-btn dufs-btn-danger" style="height:30px;padding:0 12px;font-size:11px;">Clean Missing (${missingCount})</button>` : ''}
        </div>
      ` : '';
      return topBar + '<div class="dufs-share-list">' + shares.map(s => {
        const shareUrl = buildPublicShareDisplayUrl(s, listIpVer) || buildPublicShareDisplayUrl(s);
        const expText = s.expires_at > 0 ? ('Expires ' + fmtDate(s.expires_at)) : 'Never expires';
        const dlText = (s.downloads || 0) + ' download' + (s.downloads === 1 ? '' : 's');
        const dirText = formatParentFolderLabel(s.rel_path);
        const pinTag = s.has_pin ? ' <span class="dufs-ext-badge cat-doc">PIN</span>' : '';
        const disAttr = s.missing ? ' disabled aria-disabled="true"' : '';
        return `
          <div class="dufs-share-item">
            <div class="dufs-share-item-info">
              <div class="dufs-share-item-name">${escapeHtml(s.name)}${pinTag}${s.missing ? ' <span style="color:var(--danger);font-size:10px;">(Missing)</span>' : ''}</div>
              <div class="dufs-share-item-meta">${escapeHtml(dirText)} • ${escapeHtml(expText)} • ${escapeHtml(dlText)}</div>
            </div>
            <div class="dufs-share-item-actions">
              <button type="button" class="dufs-btn dufs-btn-secondary" data-sh-copy="${escapeHtml(shareUrl)}" style="height:28px;padding:0 10px;font-size:11px;"${disAttr}>Copy</button>
              ${s.missing
                ? '<button type="button" class="dufs-btn dufs-btn-secondary" style="height:28px;padding:0 10px;font-size:11px;" disabled>Open</button>'
                : `<a href="${escapeHtml(shareUrl)}" target="_blank" rel="noopener noreferrer" class="dufs-btn dufs-btn-secondary" style="height:28px;padding:0 10px;font-size:11px;display:inline-flex;align-items:center;text-decoration:none;">Open</a>`}
              <button type="button" class="dufs-btn dufs-btn-danger" data-sh-revoke="${escapeHtml(s.token)}" style="height:28px;padding:0 10px;font-size:11px;">Revoke</button>
            </div>
          </div>
        `;
      }).join('') + '</div>';
    };

    const bindHandlers = (curShares) => {
      const bodyEl = document.getElementById('dufsModalBody');
      if (!bodyEl) return;
      bodyEl.querySelectorAll('[data-mgr-ipver]').forEach(btn => {
        if (btn.disabled) return;
        btn.addEventListener('click', () => {
          const v = btn.getAttribute('data-mgr-ipver') || 'ipv4';
          if (v === listIpVer) return;
          listIpVer = v;
          bodyEl.innerHTML = renderList(curShares);
          bindHandlers(curShares);
        });
      });
      bodyEl.querySelectorAll('[data-sh-copy]').forEach(btn => {
        if (btn.disabled) return;
        btn.addEventListener('click', () => copyTextSafe(btn.getAttribute('data-sh-copy') || '', 'Link copied!'));
      });
      document.getElementById('dufsCleanMissingSharesBtn')?.addEventListener('click', async () => {
        const missingToks = (Array.isArray(curShares) ? curShares : []).filter(s => s && s.missing && s.token).map(s => s.token);
        if (!missingToks.length) return;
        await Promise.all(missingToks.map(tok => wsdFetch('/files/share?token=' + encodeURIComponent(tok), { method: 'DELETE', silent: true })));
        showToast('Cleaned ' + missingToks.length + ' missing share link' + (missingToks.length === 1 ? '' : 's'));
        const r2 = await wsdFetch('/files/share', { silent: true });
        if (r2.ok) {
          const d2 = await r2.json();
          bodyEl.innerHTML = renderList(d2.shares || []);
          bindHandlers(d2.shares || []);
        }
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
              bindHandlers(d2.shares || []);
            }
          }
        });
      });
    };

    openModal({
      title: 'Public Share Links',
      desc: 'Active no-password share URLs on your network.',
      isSheet: true,
      hideFooter: true,
      html: renderList(data.shares || [])
    });
    bindHandlers(data.shares || []);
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

function promptBulkTransfer(mode, explicitItems) {
  const items = Array.isArray(explicitItems) && explicitItems.length > 0 ? explicitItems.slice() : Array.from(selectedItems);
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
  const res = await fetch(itemUrlForRel(target, true), { method: 'MKCOL', credentials: 'same-origin' });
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
    if (isAtContainerRoot()) return;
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
    if (guardContainerRootWrite()) return;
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

function computeRollingUploadSpeed() {
  const now = performance.now();
  let curLoaded = 0;
  for (const it of uploadSessionItems) {
    if (it.status === 'done') curLoaded += it.size;
    else if (it.status === 'uploading') curLoaded += Math.min(it.size, it.loaded);
  }
  uploadSpeedSamples.push({ t: now, b: curLoaded });
  while (uploadSpeedSamples.length > 2 && now - uploadSpeedSamples[0].t > 1200) {
    uploadSpeedSamples.shift();
  }
  if (uploadSpeedSamples.length >= 2) {
    const first = uploadSpeedSamples[0];
    const last = uploadSpeedSamples[uploadSpeedSamples.length - 1];
    const dt = (last.t - first.t) / 1000;
    const db = last.b - first.b;
    if (dt >= 0.2 && db >= 0) {
      const windowBps = db / dt;
      uploadEmaBps = uploadEmaBps > 0 ? (0.35 * windowBps + 0.65 * uploadEmaBps) : windowBps;
    }
  }
  return curLoaded;
}

function renderUploadQueueUi(forceList) {
  const bar = document.getElementById('dufsUploadBar');
  const lbl = document.getElementById('dufsUploadLabel');
  const statsEl = document.getElementById('dufsUploadStats');
  const pctEl = document.getElementById('dufsUploadPct');
  const fillEl = document.getElementById('dufsUploadFill');
  const cancelBtn = document.getElementById('dufsUploadCancelBtn');
  const dismissBtn = document.getElementById('dufsUploadDismissBtn');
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
  let errCount = 0;
  let pendingCount = 0;
  const activeItems = [];

  for (const it of uploadSessionItems) {
    if (it.status === 'cancelled' || it.status === 'skipped') continue;
    totalBytes += it.size;
    if (it.status === 'done') {
      loadedBytes += it.size;
      doneCount++;
    } else if (it.status === 'uploading') {
      loadedBytes += Math.min(it.size, it.loaded);
      activeItems.push(it);
    } else if (it.status === 'error') {
      errCount++;
    } else {
      pendingCount++;
    }
  }

  const activeTotalCount = uploadSessionItems.filter(it => it.status !== 'cancelled' && it.status !== 'skipped').length;
  const pct = totalBytes > 0 ? Math.min(100, Math.round((loadedBytes * 100) / totalBytes)) : (doneCount > 0 ? 100 : 0);
  const remBytes = Math.max(0, totalBytes - loadedBytes);
  const etaSec = (uploadEmaBps > 2048 && remBytes > 0) ? Math.ceil(remBytes / uploadEmaBps) : 0;

  if (lbl) {
    if (activeItems.length > 0) {
      const names = activeItems.map(a => a.name).join(', ');
      const curIdx = Math.min(activeTotalCount, doneCount + 1);
      lbl.textContent = 'Uploading (' + curIdx + '/' + activeTotalCount + '): ' + names + (pendingCount > 0 ? ' • ' + pendingCount + ' queued' : '');
    } else if (pendingCount > 0) {
      lbl.textContent = 'Queued ' + pendingCount + ' / ' + activeTotalCount + ' file(s)...';
    } else if (errCount > 0) {
      lbl.textContent = doneCount + ' uploaded • ' + errCount + ' failed';
    } else {
      lbl.textContent = 'Upload complete (' + doneCount + '/' + activeTotalCount + ')';
    }
  }
  if (statsEl) {
    const parts = [activeItems.length > 0 ? fmtSpeed(uploadEmaBps) : (errCount > 0 ? 'Attention needed' : 'Finished')];
    if (activeItems.length > 0 && etaSec > 0) parts.push('~' + fmtEta(etaSec) + ' left');
    parts.push(fmtBytes(loadedBytes) + ' / ' + fmtBytes(totalBytes));
    statsEl.textContent = parts.join(' • ');
  }
  if (pctEl) pctEl.textContent = pct + '%';
  if (fillEl) fillEl.style.width = pct + '%';

  const stillWorking = activeItems.length > 0 || pendingCount > 0;
  cancelBtn?.classList.toggle('hidden', !stillWorking);
  dismissBtn?.classList.toggle('hidden', stillWorking);

  const now = Date.now();
  if (listEl && (forceList || now - lastQueueUiDomTs >= 150)) {
    lastQueueUiDomTs = now;
    listEl.classList.remove('hidden');
    const visibleItems = uploadSessionItems.slice(-40);
    listEl.innerHTML = visibleItems.map(it => {
      let badgeCls = 'is-pending';
      let badgeTxt = 'Queued';
      let itemPct = 0;
      if (it.status === 'uploading') {
        badgeCls = 'is-active';
        itemPct = it.size > 0 ? Math.min(100, Math.round((it.loaded * 100) / it.size)) : 0;
        badgeTxt = itemPct + '%';
      } else if (it.status === 'done') {
        badgeCls = 'is-done';
        itemPct = 100;
        badgeTxt = 'Done';
      } else if (it.status === 'error') {
        badgeCls = 'is-error';
        badgeTxt = it.error || 'Error';
      } else if (it.status === 'cancelled' || it.status === 'skipped') {
        badgeCls = 'is-pending';
        badgeTxt = it.status === 'skipped' ? 'Skipped' : 'Cancelled';
      }
      const itemBtns = (it.status === 'pending' || it.status === 'uploading')
        ? '<button type="button" class="dufs-uq-btn" data-uq-cancel="' + it.id + '" title="Cancel this upload">&times;</button>'
        : (it.status === 'error' || it.status === 'cancelled'
          ? '<button type="button" class="dufs-uq-btn" data-uq-retry="' + it.id + '" title="Retry upload">&#8635;</button>'
          : '');
      return `
        <div class="dufs-uq-row">
          <div class="dufs-uq-top">
            <span class="dufs-uq-name" title="${escapeHtml(it.relPath)}">${escapeHtml(it.name)}</span>
            <span class="dufs-uq-meta">
              <span>${escapeHtml(fmtBytes(it.size))}</span>
              <span class="dufs-uq-badge ${badgeCls}">${escapeHtml(badgeTxt)}</span>
              ${itemBtns}
            </span>
          </div>
          <div class="dufs-uq-mini-track"><div class="dufs-uq-mini-fill" style="width:${itemPct}%"></div></div>
        </div>
      `;
    }).join('');

    listEl.querySelectorAll('[data-uq-cancel]').forEach(btn => {
      btn.addEventListener('click', () => cancelSingleUpload(parseInt(btn.getAttribute('data-uq-cancel'), 10)));
    });
    listEl.querySelectorAll('[data-uq-retry]').forEach(btn => {
      btn.addEventListener('click', () => retrySingleUpload(parseInt(btn.getAttribute('data-uq-retry'), 10)));
    });
  }
}

function uniqueAutoRenameRel(relPath, occupiedSet) {
  const parts = String(relPath || '').split('/');
  const fname = parts.pop() || 'file';
  const dir = parts.join('/');
  const dot = fname.lastIndexOf('.');
  const stem = dot > 0 ? fname.slice(0, dot) : fname;
  const ext = dot > 0 ? fname.slice(dot) : '';
  let n = 1;
  while (n < 999) {
    const candName = stem + ' (' + n + ')' + ext;
    const candRel = joinRel(dir, candName);
    if (!occupiedSet.has(candRel)) {
      occupiedSet.add(candRel);
      return { relPath: candRel, name: candName };
    }
    n++;
  }
  return { relPath, name: fname };
}

function promptUploadConflictChoice(collisions) {
  return new Promise((resolve) => {
    let settled = false;
    const finish = (choice) => {
      if (!settled) { settled = true; resolve(choice); }
    };
    const preview = collisions.slice(0, 4).map(c => '<div style="font-family:var(--font-mono);font-size:11.5px;">&bull; ' + escapeHtml(c.name) + '</div>').join('');
    openModal({
      title: 'File Already Exists',
      desc: collisions.length === 1 ? ('"' + collisions[0].name + '" already exists in this folder.') : (collisions.length + ' files already exist in this folder.'),
      hideCancel: true,
      hideSave: true,
      onCancel: () => finish('skip'),
      html: `
        <div style="display:flex;flex-direction:column;gap:10px;">
          <div style="padding:8px 10px;border-radius:10px;background:var(--card-inner);border:1px solid var(--border-main);">${preview}${collisions.length > 4 ? '<div style="font-size:11px;color:var(--text-dim);margin-top:4px;">+' + (collisions.length - 4) + ' more</div>' : ''}</div>
          <div style="display:flex;flex-wrap:wrap;gap:8px;justify-content:flex-end;">
            <button type="button" id="dufsConfSkipBtn" class="dufs-btn dufs-btn-ghost">Skip</button>
            <button type="button" id="dufsConfRenameBtn" class="dufs-btn dufs-btn-ghost">Keep Both</button>
            <button type="button" id="dufsConfOverwriteBtn" class="dufs-btn dufs-btn-primary">Overwrite</button>
          </div>
        </div>
      `
    });
    document.getElementById('dufsConfSkipBtn')?.addEventListener('click', () => { finish('skip'); closeModal(true); });
    document.getElementById('dufsConfRenameBtn')?.addEventListener('click', () => { finish('rename'); closeModal(true); });
    document.getElementById('dufsConfOverwriteBtn')?.addEventListener('click', () => { finish('overwrite'); closeModal(true); });
  });
}

async function queueUploads(items) {
  const baseDir = getRelDir();
  if (!uploadActive) {
    uploadSessionItems = [];
    uploadQueue = [];
    uploadEmaBps = 0;
    uploadSpeedSamples = [];
    uploadCancelled = false;
    uploadBatchStartMs = performance.now();
    createdDirsCache.clear();
  }

  const existingSet = new Set(
    (Array.isArray(DATA?.paths) ? DATA.paths : []).map(p => joinRel(baseDir, p.name))
  );
  uploadSessionItems.forEach(it => { if (it.status !== 'skipped' && it.status !== 'cancelled') existingSet.add(it.relPath); });

  const prepared = [];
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
    prepared.push({
      id: ++uploadItemSeq,
      file: f,
      relPath,
      name: f.name || relPath.split('/').pop() || 'file',
      size: Number(f.size) || 0,
      loaded: 0,
      status: 'pending',
      error: ''
    });
  });

  if (prepared.length === 0) return;

  const collisions = prepared.filter(rec => existingSet.has(rec.relPath));
  if (collisions.length > 0) {
    const choice = await promptUploadConflictChoice(collisions);
    if (choice === 'skip') {
      collisions.forEach(c => { c.status = 'skipped'; });
    } else if (choice === 'rename') {
      collisions.forEach(c => {
        const renamed = uniqueAutoRenameRel(c.relPath, existingSet);
        c.relPath = renamed.relPath;
        c.name = renamed.name;
      });
    }
  }

  let added = 0;
  prepared.forEach(rec => {
    uploadSessionItems.push(rec);
    if (rec.status === 'pending') {
      uploadQueue.push(rec);
      added++;
    }
  });

  if (added === 0) {
    renderUploadQueueUi(true);
    return;
  }
  if (uploadActive) {
    showToast('Added ' + added + ' file' + (added === 1 ? '' : 's') + ' to upload queue');
  }
  renderUploadQueueUi(true);

  if (!uploadActive && uploadQueue.length > 0) {
    processUploadQueue();
  }
}

function cancelSingleUpload(itemId) {
  const rec = uploadSessionItems.find(it => it.id === itemId);
  if (!rec) return;
  rec.status = 'cancelled';
  uploadQueue = uploadQueue.filter(it => it.id !== itemId);
  const xhr = activeXhrs.get(itemId);
  if (xhr) {
    try { xhr.abort(); } catch (e) {}
    activeXhrs.delete(itemId);
  }
  renderUploadQueueUi(true);
}

function retrySingleUpload(itemId) {
  const rec = uploadSessionItems.find(it => it.id === itemId);
  if (!rec) return;
  rec.status = 'pending';
  rec.loaded = 0;
  rec.error = '';
  uploadQueue.push(rec);
  renderUploadQueueUi(true);
  if (!uploadActive) {
    uploadCancelled = false;
    processUploadQueue();
  }
}

function cancelUploads() {
  uploadCancelled = true;
  uploadQueue = [];
  uploadSessionItems.forEach(it => {
    if (it.status === 'pending' || it.status === 'uploading') it.status = 'cancelled';
  });
  activeXhrs.forEach(xhr => {
    try { xhr.abort(); } catch (e) {}
  });
  activeXhrs.clear();
  const bar = document.getElementById('dufsUploadBar');
  if (bar) bar.classList.add('hidden');
  showToast('Upload cancelled');
}

async function ensureDirTree(relParent) {
  const clean = String(relParent || '').replace(/^\/+|\/+$/g, '');
  if (!clean) return;
  const parts = clean.split('/').filter(Boolean);
  const base = String(getRelDir() || '').replace(/^\/+|\/+$/g, '');
  const baseParts = base ? base.split('/').filter(Boolean) : [];
  const isContainer = !!(cachedInfo && cachedInfo.is_container_root);
  let acc = '';
  for (let i = 0; i < parts.length; i++) {
    acc = joinRel(acc, parts[i]);
    // Never MKCOL already-open ancestor directories or protected USB container drive roots (e.g. /sda)
    if (i < baseParts.length && parts[i] === baseParts[i]) {
      createdDirsCache.add(acc);
      continue;
    }
    if (isContainer && i === 0) {
      createdDirsCache.add(acc);
      continue;
    }
    if (createdDirsCache.has(acc)) continue;
    const res = await fetch(itemUrlForRel(acc, true), { method: 'MKCOL', credentials: 'same-origin' });
    if (res.ok || res.status === 405 || res.status === 301) {
      createdDirsCache.add(acc);
    } else {
      throw new Error(formatHttpErr(res.status, 'Failed to create folder ' + acc + ' (' + res.status + ')'));
    }
  }
}

async function uploadSingleRecord(rec) {
  rec.status = 'uploading';
  rec.loaded = 0;
  rec.error = '';
  renderUploadQueueUi(true);

  const parentRel = rec.relPath.split('/').slice(0, -1).join('/');
  if (parentRel) await ensureDirTree(parentRel);
  if (uploadCancelled || rec.status === 'cancelled') return;

  const targetUrl = itemUrlForRel(rec.relPath, false);
  await new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    activeXhrs.set(rec.id, xhr);

    xhr.open('PUT', targetUrl, true);
    xhr.withCredentials = true;
    xhr.upload.onprogress = (ev) => {
      if (!ev.lengthComputable) return;
      rec.loaded = Math.min(rec.size || ev.total, ev.loaded);
      computeRollingUploadSpeed();
      renderUploadQueueUi(false);
    };
    xhr.onload = () => {
      activeXhrs.delete(rec.id);
      if (xhr.status >= 200 && xhr.status < 300) resolve();
      else reject(new Error(formatHttpErr(xhr.status, 'HTTP ' + xhr.status)));
    };
    xhr.onabort = () => {
      activeXhrs.delete(rec.id);
      resolve();
    };
    xhr.onerror = () => {
      activeXhrs.delete(rec.id);
      reject(new Error('Network dropped'));
    };
    xhr.send(rec.file);
  });
}

async function processUploadQueue() {
  uploadActive = true;
  renderUploadQueueUi(true);

  let uploaded = 0;
  let failed = 0;
  const runWorker = async () => {
    while (!uploadCancelled) {
      const rec = uploadQueue.shift();
      if (!rec) break;
      if (rec.status === 'cancelled' || rec.status === 'skipped') continue;
      try {
        await uploadSingleRecord(rec);
        if (!uploadCancelled && rec.status === 'uploading') {
          rec.status = 'done';
          rec.loaded = rec.size;
          uploaded++;
        }
      } catch (err) {
        rec.status = 'error';
        rec.error = err.message || 'Failed';
        failed++;
      }
      computeRollingUploadSpeed();
      renderUploadQueueUi(true);
    }
  };

  try {
    const workers = [];
    for (let w = 0; w < MAX_UPLOAD_CONCURRENCY; w++) {
      workers.push(runWorker());
    }
    await Promise.all(workers);

    if (!uploadCancelled) {
      if (failed > 0 && uploaded > 0) {
        showToast('Uploaded ' + uploaded + ' file(s), ' + failed + ' failed', 'error');
      } else if (failed > 0) {
        showToast(uploadSessionItems.find(it => it.status === 'error')?.error || ('Upload failed (' + failed + ' file(s))'), 'error');
      } else if (uploaded > 0) {
        showToast('Uploaded ' + uploaded + ' file' + (uploaded === 1 ? '' : 's'));
      }
    }
  } finally {
    uploadActive = false;
    uploadCancelled = false;
    const hasErr = uploadSessionItems.some(it => it.status === 'error');
    if (!hasErr) {
      uploadQueue = [];
      uploadSessionItems = [];
      const bar = document.getElementById('dufsUploadBar');
      if (bar) bar.classList.add('hidden');
    } else {
      renderUploadQueueUi(true);
    }
    await reloadCurrentListing();
    fetchStorageInfoQuiet();
  }
}

document.getElementById('dufsUploadDismissBtn')?.addEventListener('click', () => {
  uploadSessionItems = [];
  uploadQueue = [];
  document.getElementById('dufsUploadBar')?.classList.add('hidden');
});

async function setupStandaloneEditorUi() {
  if (typeof window.setupStandaloneWorkspaceEditor === 'function') {
    await window.setupStandaloneWorkspaceEditor();
    return;
  }
}
