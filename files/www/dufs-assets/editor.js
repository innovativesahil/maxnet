/* ==============================================================================
   MAXNET STORAGE WORKSPACE EDITOR (HTML / CSS / MD / JSON / CODE REAL-TIME SPLIT PREVIEW)
   Uses opaque sandbox="allow-scripts" (no allow-same-origin) to prevent any router XSS.
   ============================================================================== */
(function () {
  let activeState = {
    relPath: '',
    fileName: 'Untitled.html',
    rawUrl: '',
    initialText: '',
    canSave: false,
    isSpa: false,
    mode: 'split',
    wrap: false,
    mobilePreview: false,
    bound: false
  };
  let previewDebounce = null;

  function escHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function fileExt(name) {
    const idx = String(name || '').lastIndexOf('.');
    return idx > 0 ? name.slice(idx + 1).toLowerCase() : '';
  }

  function supportsLiveVisualPreview(name) {
    const ext = fileExt(name);
    return ext === 'html' || ext === 'htm' || ext === 'svg';
  }

  function isPlainTextExt(ext) {
    return ext === 'txt' || ext === 'text' || ext === 'log' || ext === 'nfo' || ext === 'csv';
  }

  const LANG_DISPLAY = {
    html: 'HTML', htm: 'HTML', svg: 'SVG', xml: 'XML', xhtml: 'HTML',
    css: 'CSS', scss: 'SCSS', less: 'LESS',
    js: 'JavaScript', mjs: 'JavaScript', cjs: 'JavaScript', jsx: 'JSX',
    ts: 'TypeScript', tsx: 'TSX',
    json: 'JSON', jsonc: 'JSON',
    py: 'Python', pyw: 'Python',
    go: 'Go',
    sh: 'Shell', bash: 'Bash', ash: 'Shell', zsh: 'Shell',
    yaml: 'YAML', yml: 'YAML', toml: 'TOML', ini: 'INI', conf: 'Config', cfg: 'Config', uci: 'UCI Config',
    md: 'Markdown', markdown: 'Markdown', mdx: 'Markdown',
    c: 'C', h: 'C Header', cpp: 'C++', hpp: 'C++ Header', rs: 'Rust', java: 'Java',
    kt: 'Kotlin', php: 'PHP', rb: 'Ruby', lua: 'Lua', sql: 'SQL',
    txt: 'Plain Text', text: 'Plain Text', log: 'Log Text', nfo: 'Text'
  };

  const KW_GENERAL = new Set([
    'abstract', 'and', 'as', 'async', 'await', 'break', 'case', 'catch', 'chan', 'class', 'const', 'continue',
    'default', 'defer', 'def', 'del', 'do', 'elif', 'else', 'enum', 'except', 'export', 'extends', 'fallthrough',
    'false', 'finally', 'for', 'from', 'func', 'function', 'global', 'go', 'goto', 'if', 'implements', 'import',
    'in', 'instanceof', 'interface', 'is', 'lambda', 'let', 'local', 'map', 'match', 'new', 'nil', 'none', 'nonlocal',
    'not', 'null', 'of', 'or', 'package', 'pass', 'private', 'protected', 'pub', 'public', 'raise', 'range', 'return',
    'select', 'self', 'static', 'struct', 'super', 'switch', 'then', 'this', 'throw', 'true', 'try', 'type', 'typeof',
    'undefined', 'use', 'var', 'void', 'while', 'with', 'yield', 'fi', 'done', 'esac', 'then', 'elif', 'SELECT',
    'FROM', 'WHERE', 'INSERT', 'INTO', 'VALUES', 'UPDATE', 'SET', 'DELETE', 'CREATE', 'TABLE', 'ORDER', 'BY', 'JOIN',
    'True', 'False', 'None'
  ]);

  function highlightTokenStream(ext, src) {
    if (ext === 'html' || ext === 'htm' || ext === 'svg' || ext === 'xml' || ext === 'xhtml') {
      // Escape segments outside matched markup tokens cleanly
      const re = /<!--[\s\S]*?-->|<\/?[A-Za-z_][\w:-]*|"(?:\\[\s\S]|[^"\\])*"|'(?:\\[\s\S]|[^'\\])*'|\b[A-Za-z_:][\w:.-]*(?=\s*=)/g;
      let out = '';
      let last = 0;
      let m;
      while ((m = re.exec(src)) !== null) {
        if (m.index > last) out += escHtml(src.slice(last, m.index));
        const tok = m[0];
        if (tok.startsWith('<!--')) out += '<span class="tok-com">' + escHtml(tok) + '</span>';
        else if (tok.startsWith('<')) out += '<span class="tok-tag">' + escHtml(tok) + '</span>';
        else if (tok.startsWith('"') || tok.startsWith("'")) out += '<span class="tok-str">' + escHtml(tok) + '</span>';
        else out += '<span class="tok-attr">' + escHtml(tok) + '</span>';
        last = re.lastIndex;
      }
      if (last < src.length) out += escHtml(src.slice(last));
      return out;
    }

    if (ext === 'json' || ext === 'jsonc') {
      const re = /\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\[\s\S]|[^"\\])*"\s*(?=:)|"(?:\\[\s\S]|[^"\\])*"|\b(?:true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g;
      let out = '';
      let last = 0;
      let m;
      while ((m = re.exec(src)) !== null) {
        if (m.index > last) out += escHtml(src.slice(last, m.index));
        const tok = m[0];
        if (tok.startsWith('//') || tok.startsWith('/*')) out += '<span class="tok-com">' + escHtml(tok) + '</span>';
        else if (tok.startsWith('"')) {
          const isKey = m.index + tok.length < src.length && src[m.index + tok.length] === ':';
          out += '<span class="' + (isKey ? 'tok-key' : 'tok-str') + '">' + escHtml(tok) + '</span>';
        } else if (/^(true|false|null)$/.test(tok)) {
          out += '<span class="tok-kw">' + escHtml(tok) + '</span>';
        } else {
          out += '<span class="tok-num">' + escHtml(tok) + '</span>';
        }
        last = re.lastIndex;
      }
      if (last < src.length) out += escHtml(src.slice(last));
      return out;
    }

    const usesHashCom = ['py', 'pyw', 'sh', 'bash', 'ash', 'zsh', 'yaml', 'yml', 'toml', 'ini', 'conf', 'cfg', 'uci', 'rb'].includes(ext);
    const re = usesHashCom
      ? /#[^\n]*|\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\[\s\S]|[^"\\])*"|'(?:\\[\s\S]|[^'\\])*'|`(?:\\[\s\S]|[^`\\])*`|@[A-Za-z_][\w.]*|\b0x[0-9a-fA-F]+\b|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][\w]*(?=\s*\()|\b[A-Za-z_][\w]*\b/g
      : /\/\/[^\n]*|\/\*[\s\S]*?\*\/|--[^\n]*|"(?:\\[\s\S]|[^"\\])*"|'(?:\\[\s\S]|[^'\\])*'|`(?:\\[\s\S]|[^`\\])*`|#[0-9a-fA-F]{3,8}\b|\b0x[0-9a-fA-F]+\b|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][\w]*(?=\s*\()|\b[A-Za-z_][\w]*\b/g;

    let out = '';
    let last = 0;
    let m;
    while ((m = re.exec(src)) !== null) {
      if (m.index > last) out += escHtml(src.slice(last, m.index));
      const tok = m[0];
      if (tok.startsWith('//') || tok.startsWith('/*') || (usesHashCom && tok.startsWith('#')) || tok.startsWith('--')) {
        out += '<span class="tok-com">' + escHtml(tok) + '</span>';
      } else if (tok.startsWith('"') || tok.startsWith("'") || tok.startsWith('`')) {
        out += '<span class="tok-str">' + escHtml(tok) + '</span>';
      } else if (tok.startsWith('@')) {
        out += '<span class="tok-attr">' + escHtml(tok) + '</span>';
      } else if (/^#[0-9a-fA-F]+$/.test(tok) || /^(?:0x[0-9a-fA-F]+|\d)/.test(tok)) {
        out += '<span class="tok-num">' + escHtml(tok) + '</span>';
      } else if (KW_GENERAL.has(tok)) {
        out += '<span class="tok-kw">' + escHtml(tok) + '</span>';
      } else {
        const nextIdx = m.index + tok.length;
        if (src.slice(nextIdx, nextIdx + 8).trimStart().startsWith('(')) {
          out += '<span class="tok-fn">' + escHtml(tok) + '</span>';
        } else {
          out += escHtml(tok);
        }
      }
      last = re.lastIndex;
    }
    if (last < src.length) out += escHtml(src.slice(last));
    return out;
  }

  function syncSyntaxHighlight() {
    const ta = document.getElementById('editor');
    const hlPre = document.getElementById('dufsEditorHighlight');
    const splitWrap = document.getElementById('dufsEditorSplitWrap');
    if (!ta || !hlPre || !splitWrap) return;
    const codeEl = hlPre.querySelector('code') || hlPre;
    const ext = fileExt(activeState.fileName);
    const val = ta.value || '';

    if (isPlainTextExt(ext) || val.length > 262144) {
      splitWrap.classList.remove('has-syntax-hl');
      splitWrap.classList.toggle('is-plain-txt', isPlainTextExt(ext));
      codeEl.textContent = '';
      return;
    }

    splitWrap.classList.remove('is-plain-txt');
    splitWrap.classList.add('has-syntax-hl');
    const rendered = val.endsWith('\n') ? (highlightTokenStream(ext, val) + ' ') : highlightTokenStream(ext, val);
    codeEl.innerHTML = rendered;
    hlPre.scrollTop = ta.scrollTop;
    hlPre.scrollLeft = ta.scrollLeft;
    hlPre.classList.toggle('is-wrap', activeState.wrap);
  }

  function renderSimpleMarkdown(mdText) {
    const src = String(mdText || '');
    const lines = src.replace(/\r\n/g, '\n').split('\n');
    const out = [];
    let inCode = false;
    for (const raw of lines) {
      if (raw.trim().startsWith('```')) {
        out.push(inCode ? '</code></pre>' : '<pre><code>');
        inCode = !inCode;
        continue;
      }
      if (inCode) {
        out.push(escHtml(raw) + '\n');
        continue;
      }
      const line = escHtml(raw);
      if (/^###\s+/.test(line)) out.push('<h3>' + line.replace(/^###\s+/, '') + '</h3>');
      else if (/^##\s+/.test(line)) out.push('<h2>' + line.replace(/^##\s+/, '') + '</h2>');
      else if (/^#\s+/.test(line)) out.push('<h1>' + line.replace(/^#\s+/, '') + '</h1>');
      else if (/^[-*]\s+/.test(line)) out.push('<li>' + line.replace(/^[-*]\s+/, '') + '</li>');
      else if (/^>\s+/.test(line)) out.push('<blockquote>' + line.replace(/^>\s+/, '') + '</blockquote>');
      else if (!line.trim()) out.push('<div style="height:8px;"></div>');
      else out.push('<p>' + line.replace(/`([^`]+)`/g, '<code>$1</code>').replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>') + '</p>');
    }
    if (inCode) out.push('</code></pre>');
    return `<!doctype html><html><head><meta charset="utf-8"><style>body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;padding:20px 24px;line-height:1.6;color:#111827;background:#ffffff;max-width:780px;margin:0 auto;}h1,h2,h3{margin:16px 0 8px;border-bottom:1px solid #e5e7eb;padding-bottom:4px;}pre{background:#111827;color:#e5e7eb;padding:12px;border-radius:10px;overflow:auto;font-size:13px;}code{background:#f3f4f6;padding:2px 6px;border-radius:5px;font-family:monospace;}pre code{background:transparent;padding:0;}blockquote{border-left:3px solid #10b981;margin:8px 0;padding:4px 12px;color:#4b5563;background:#f9fafb;}</style></head><body>${out.join('\n')}</body></html>`;
  }

  function buildSandboxedSrcdoc(ext, content) {
    const val = String(content || '');
    if (ext === 'html' || ext === 'htm') {
      return val;
    }
    if (ext === 'svg') {
      return `<!doctype html><html><body style="margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#111827;">${val}</body></html>`;
    }
    if (ext === 'css') {
      return `<!doctype html><html><head><meta charset="utf-8"><style>${val}</style></head><body style="font-family:sans-serif;padding:20px;"><div class="card preview-card"><h2>CSS Preview</h2><p>Live stylesheet rules applied below.</p><button class="btn">Primary Button</button></div></body></html>`;
    }
    if (ext === 'md' || ext === 'markdown') {
      return renderSimpleMarkdown(val);
    }
    return `<!doctype html><html><head><meta charset="utf-8"><style>body{margin:0;padding:16px 20px;font-family:ui-monospace,monospace;font-size:13px;line-height:1.55;background:#0f172a;color:#e2e8f0;white-space:pre-wrap;word-break:break-word;}</style></head><body>${escHtml(val)}</body></html>`;
  }

  function syncGutter() {
    const gutter = document.getElementById('dufsStandaloneGutter');
    const ta = document.getElementById('editor');
    if (!gutter || !ta) return;
    const count = Math.max(1, String(ta.value || '').split('\n').length);
    const lines = [];
    for (let i = 1; i <= count; i++) lines.push(i);
    gutter.textContent = lines.join('\n');
    gutter.scrollTop = ta.scrollTop;
  }

  function syncCursorStats() {
    const ta = document.getElementById('editor');
    const curEl = document.getElementById('dufsEditorCursorInfo');
    const synEl = document.getElementById('dufsEditorSyntaxInfo');
    const dirtyEl = document.getElementById('dufsEditorDirtyBadge');
    if (!ta) return;

    const val = ta.value || '';
    const pos = ta.selectionStart || 0;
    const head = val.slice(0, pos);
    const lines = head.split('\n');
    const ln = lines.length;
    const col = lines[lines.length - 1].length + 1;
    if (curEl) curEl.textContent = `Ln ${ln}, Col ${col} · ${val.length.toLocaleString()} chars`;
    if (dirtyEl) dirtyEl.classList.toggle('hidden', !activeState.canSave || val === activeState.initialText);

    const ext = fileExt(activeState.fileName);
    const langLbl = LANG_DISPLAY[ext] || (ext ? ext.toUpperCase() : 'Plain Text');
    if (synEl) {
      if (ext === 'json') {
        try {
          JSON.parse(val || '{}');
          synEl.textContent = 'JSON · Valid';
          synEl.style.color = 'var(--mn-accent)';
        } catch (err) {
          synEl.textContent = 'JSON Error: ' + (err.message || '').slice(0, 48);
          synEl.style.color = 'var(--danger)';
        }
      } else {
        synEl.textContent = langLbl + (supportsLiveVisualPreview(activeState.fileName) ? ' · Live Preview' : '');
        synEl.style.color = '';
      }
    }
  }

  function refreshLivePreview() {
    if (!supportsLiveVisualPreview(activeState.fileName)) return;
    const ta = document.getElementById('editor');
    const iframe = document.getElementById('dufsEditorPreviewFrame');
    const jsonPre = document.getElementById('dufsEditorJsonPreview');
    if (!ta || !iframe) return;
    const val = ta.value || '';
    const ext = fileExt(activeState.fileName);

    if (jsonPre) jsonPre.classList.add('hidden');
    iframe.classList.remove('hidden');
    // Replace iframe node with fresh detached clone so srcdoc NEVER creates duplicate browser history entries
    const nextFrame = iframe.cloneNode(false);
    nextFrame.setAttribute('sandbox', 'allow-scripts');
    nextFrame.setAttribute('referrerpolicy', 'no-referrer');
    nextFrame.srcdoc = buildSandboxedSrcdoc(ext, val);
    iframe.replaceWith(nextFrame);
  }

  function setEditorMode(mode, skipPreview) {
    const canPrev = supportsLiveVisualPreview(activeState.fileName);
    const cleanMode = canPrev && ['code', 'split', 'preview'].includes(mode) ? mode : 'code';
    activeState.mode = cleanMode;
    const splitWrap = document.getElementById('dufsEditorSplitWrap');
    if (splitWrap) splitWrap.setAttribute('data-mode', cleanMode);
    document.querySelectorAll('#dufsEditorModeSeg .dufs-ed-mode-btn').forEach(btn => {
      btn.classList.toggle('is-active', btn.getAttribute('data-ed-mode') === cleanMode);
    });
    if (!skipPreview && canPrev && cleanMode !== 'code') refreshLivePreview();
  }

  async function saveActiveEditorFile() {
    if (!activeState.canSave || !activeState.rawUrl) return false;
    const ta = document.getElementById('editor');
    const val = ta ? ta.value : '';
    const saveBtn = document.getElementById('dufsEditorSave');
    if (saveBtn) saveBtn.disabled = true;
    try {
      const res = await fetch(activeState.rawUrl, {
        method: 'PUT',
        credentials: 'same-origin',
        body: new Blob([val], { type: 'text/plain' })
      });
      if (!res.ok) {
        if (typeof window.formatHttpErr === 'function') {
          window.showToast(window.formatHttpErr(res.status, 'Failed to save file'), 'error');
        } else {
          window.showToast && window.showToast('Save failed (' + res.status + ')', 'error');
        }
        return false;
      }
      activeState.initialText = val;
      syncCursorStats();
      window.showToast && window.showToast('Saved ' + activeState.fileName);
      return true;
    } catch (e) {
      window.showToast && window.showToast('Failed to save file', 'error');
      return false;
    } finally {
      if (saveBtn) saveBtn.disabled = false;
    }
  }

  function hideWorkspaceDom(shouldRefresh) {
    const editorPage = document.getElementById('dufsEditorPage');
    if (!editorPage || editorPage.classList.contains('hidden')) return;
    editorPage.classList.add('hidden');
    document.getElementById('dufsTopEditorInfo')?.classList.add('hidden');
    document.getElementById('dufsIndexPage')?.classList.remove('hidden');
    document.body.classList.remove('is-editor-mode');
    if (typeof window.syncFolderHeaderUi === 'function') window.syncFolderHeaderUi();
    if (shouldRefresh && typeof window.dufsRefreshList === 'function') window.dufsRefreshList();
  }

  function closeWorkspaceEditor(fromPopstate) {
    const editorPage = document.getElementById('dufsEditorPage');
    if (!editorPage || editorPage.classList.contains('hidden')) return;
    const ta = document.getElementById('editor');
    const isDirty = !!(activeState.canSave && ta && ta.value !== activeState.initialText);
    if (!fromPopstate && isDirty) {
      if (!window.confirm('Discard unsaved changes to ' + activeState.fileName + '?')) {
        return;
      }
    }
    if (!activeState.isSpa) {
      const backHref = document.getElementById('dufsEditorBackBtn')?.dataset.href || './';
      window.location.href = backHref;
      return;
    }
    const dirtyChanged = isDirty && !fromPopstate;
    hideWorkspaceDom(dirtyChanged || false);
    if (!fromPopstate && window.location.hash.startsWith('#edit=')) {
      try {
        history.back();
      } catch (e) {
        try { history.replaceState({ dufsSpa: true }, '', window.location.pathname + window.location.search); } catch (err) {}
      }
    }
  }
  window.closeWorkspaceEditor = closeWorkspaceEditor;

  function bindEditorOnce() {
    if (activeState.bound) return;
    activeState.bound = true;

    const ta = document.getElementById('editor');
    const gutter = document.getElementById('dufsStandaloneGutter');
    const hlPre = document.getElementById('dufsEditorHighlight');
    ta?.addEventListener('input', () => {
      syncGutter();
      syncSyntaxHighlight();
      syncCursorStats();
      clearTimeout(previewDebounce);
      if (supportsLiveVisualPreview(activeState.fileName) && activeState.mode !== 'code') {
        previewDebounce = setTimeout(refreshLivePreview, 150);
      }
    });
    ta?.addEventListener('scroll', () => {
      if (gutter) gutter.scrollTop = ta.scrollTop;
      if (hlPre) {
        hlPre.scrollTop = ta.scrollTop;
        hlPre.scrollLeft = ta.scrollLeft;
      }
    });
    ta?.addEventListener('click', syncCursorStats);
    ta?.addEventListener('keyup', syncCursorStats);
    ta?.addEventListener('keydown', (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault();
        saveActiveEditorFile();
        return;
      }
      if (e.key === 'Tab') {
        e.preventDefault();
        const start = ta.selectionStart || 0;
        const end = ta.selectionEnd || 0;
        const v = ta.value || '';
        ta.value = v.slice(0, start) + '  ' + v.slice(end);
        ta.selectionStart = ta.selectionEnd = start + 2;
        syncGutter();
        syncCursorStats();
        clearTimeout(previewDebounce);
        if (activeState.mode !== 'code') previewDebounce = setTimeout(refreshLivePreview, 150);
      }
    });

    document.querySelectorAll('#dufsEditorModeSeg .dufs-ed-mode-btn').forEach(btn => {
      btn.addEventListener('click', () => {
        setEditorMode(btn.getAttribute('data-ed-mode'));
      });
    });

    const wrapBtn = document.getElementById('dufsEditorWrapBtn');
    wrapBtn?.addEventListener('click', () => {
      activeState.wrap = !activeState.wrap;
      wrapBtn.setAttribute('aria-pressed', activeState.wrap ? 'true' : 'false');
      wrapBtn.classList.toggle('is-active', activeState.wrap);
      ta?.classList.toggle('is-wrap', activeState.wrap);
      document.getElementById('dufsEditorHighlight')?.classList.toggle('is-wrap', activeState.wrap);
    });

    const sizeBtn = document.getElementById('dufsPreviewSizeBtn');
    const stage = document.getElementById('dufsEditorFrameStage');
    sizeBtn?.addEventListener('click', () => {
      activeState.mobilePreview = !activeState.mobilePreview;
      sizeBtn.textContent = activeState.mobilePreview ? '390px' : 'Full';
      stage?.classList.toggle('is-mobile-frame', activeState.mobilePreview);
    });

    document.getElementById('dufsPreviewRefreshBtn')?.addEventListener('click', refreshLivePreview);
    document.getElementById('dufsEditorSave')?.addEventListener('click', saveActiveEditorFile);
    document.getElementById('dufsEditorBackBtn')?.addEventListener('click', () => closeWorkspaceEditor(false));

    window.addEventListener('beforeunload', (e) => {
      const ed = document.getElementById('editor');
      const open = !document.getElementById('dufsEditorPage')?.classList.contains('hidden');
      if (open && activeState.canSave && ed && ed.value !== activeState.initialText) {
        e.preventDefault();
        e.returnValue = '';
      }
    });
  }

  async function launchWorkspace(opts) {
    bindEditorOnce();
    activeState.relPath = opts.relPath || '';
    activeState.fileName = opts.fileName || 'file.txt';
    activeState.rawUrl = opts.rawUrl || '';
    activeState.canSave = !!opts.canSave;
    activeState.isSpa = !!opts.isSpa;
    activeState.initialText = '';

    const indexPage = document.getElementById('dufsIndexPage');
    const editorPage = document.getElementById('dufsEditorPage');
    const topEdInfo = document.getElementById('dufsTopEditorInfo');
    const topEdName = document.getElementById('dufsTopEditorName');
    const titleEl = document.getElementById('dufsEditorTitle');
    const dlBtn = document.getElementById('dufsEditorDownload');
    const tabBtn = document.getElementById('dufsEditorOpenTab');
    const saveBtn = document.getElementById('dufsEditorSave');
    const backBtn = document.getElementById('dufsEditorBackBtn');
    const notEdEl = document.getElementById('dufsNotEditable');
    const splitEl = document.getElementById('dufsEditorSplitWrap');
    const ta = document.getElementById('editor');

    document.body.classList.remove('is-storage-mode');
    document.body.classList.add('is-editor-mode');
    indexPage?.classList.add('hidden');
    document.getElementById('dufsStoragePage')?.classList.add('hidden');
    document.getElementById('dufsTopStorageInfo')?.classList.add('hidden');
    editorPage?.classList.remove('hidden');
    topEdInfo?.classList.remove('hidden');
    if (topEdName) topEdName.textContent = 'Editor • ' + activeState.fileName;
    if (titleEl) titleEl.textContent = activeState.fileName;
    if (dlBtn) {
      dlBtn.href = opts.downloadUrl || activeState.rawUrl || '#';
      dlBtn.setAttribute('download', activeState.fileName);
    }
    if (tabBtn) {
      tabBtn.href = activeState.rawUrl || '#';
      tabBtn.classList.toggle('hidden', !activeState.rawUrl);
    }
    if (backBtn && opts.backUrl) backBtn.dataset.href = opts.backUrl;

    document.title = 'Editor | ' + activeState.fileName;
    if (saveBtn) saveBtn.classList.toggle('hidden', !activeState.canSave);
    if (ta) ta.readOnly = !activeState.canSave;

    if (opts.nonEditable) {
      splitEl?.classList.add('hidden');
      if (notEdEl) {
        notEdEl.classList.remove('hidden');
        notEdEl.textContent = 'Binary or oversized file cannot be edited directly here. Use Download instead.';
      }
      return;
    }

    notEdEl?.classList.add('hidden');
    splitEl?.classList.remove('hidden');

    const ext = fileExt(activeState.fileName);
    const hasVisualPreview = supportsLiveVisualPreview(activeState.fileName);
    const modeSegEl = document.getElementById('dufsEditorModeSeg');
    if (modeSegEl) modeSegEl.classList.toggle('hidden', !hasVisualPreview);

    const wrapBtnEl = document.getElementById('dufsEditorWrapBtn');
    activeState.wrap = isPlainTextExt(ext);
    if (wrapBtnEl) {
      wrapBtnEl.setAttribute('aria-pressed', activeState.wrap ? 'true' : 'false');
      wrapBtnEl.classList.toggle('is-active', activeState.wrap);
    }
    ta?.classList.toggle('is-wrap', activeState.wrap);
    document.getElementById('dufsEditorHighlight')?.classList.toggle('is-wrap', activeState.wrap);

    if (topEdName) topEdName.textContent = (isPlainTextExt(ext) ? 'Text' : (hasVisualPreview ? 'HTML' : 'Code')) + ' · ' + activeState.fileName;

    const defaultMode = hasVisualPreview ? 'split' : 'code';
    setEditorMode(opts.initialMode || defaultMode, true);

    if (activeState.isSpa) {
      const editHash = '#edit=' + encodeURIComponent(activeState.relPath || activeState.fileName || 'file');
      if (!window.location.hash.startsWith('#edit=')) {
        try {
          history.pushState({ dufsEditor: true, relPath: activeState.relPath }, '', window.location.pathname + window.location.search + editHash);
        } catch (e) {}
      }
    }

    if (ta) {
      ta.value = 'Loading ' + activeState.fileName + '...';
      syncGutter();
      syncSyntaxHighlight();
    }

    try {
      const res = await fetch(activeState.rawUrl, { credentials: 'same-origin' });
      if (!res.ok) throw new Error('HTTP ' + res.status);
      const txt = await res.text();
      activeState.initialText = txt;
      if (ta) {
        ta.value = txt;
        syncGutter();
        syncSyntaxHighlight();
        syncCursorStats();
      }
      refreshLivePreview();
    } catch (err) {
      if (ta) ta.value = '';
      window.showToast && window.showToast('Unable to load file: ' + (err.message || ''), 'error');
    }
  }

  window.openWorkspaceEditor = async function (relPath, opts) {
    const fname = String(relPath || '').split('/').pop() || 'file.txt';
    const rawUrl = typeof window.itemUrlForRel === 'function'
      ? window.itemUrlForRel(relPath, false)
      : ('/' + String(relPath || '').split('/').filter(Boolean).map(encodeURIComponent).join('/'));
    const dlUrl = typeof window.getDownloadUrl === 'function' ? window.getDownloadUrl(relPath) : rawUrl;
    const canSave = !!(window.DATA && window.DATA.allow_upload);
    await launchWorkspace({
      relPath,
      fileName: fname,
      rawUrl,
      downloadUrl: dlUrl,
      canSave,
      isSpa: true,
      initialMode: opts && opts.mode
    });
  };

  window.setupStandaloneWorkspaceEditor = async function () {
    const cleanUrl = window.location.href.split(/[?#]/)[0];
    const name = decodeURIComponent(cleanUrl.split('/').filter(Boolean).pop() || 'File');
    const backUrl = cleanUrl.split('/').slice(0, -1).join('/') + '/';
    const editable = !!(window.DATA && window.DATA.editable);
    const canSave = !!(window.DATA && window.DATA.kind === 'Edit' && window.DATA.allow_upload);
    await launchWorkspace({
      relPath: '',
      fileName: name,
      rawUrl: cleanUrl,
      downloadUrl: cleanUrl,
      backUrl,
      canSave,
      isSpa: false,
      nonEditable: !editable
    });
  };
})();
