(function (globalScope) {
  'use strict';

  // Lightweight ISO-18004 QR Code SVG Generator (Versions 1-10, ECC Level M, Byte Mode)
  // Zero external dependencies for offline router UI usage.

  const QR_VERSIONS_M = [
    null,
    { size: 21, totalData: 16, ecPerBlock: 10, g1Blocks: 1, g1Data: 16, g2Blocks: 0, g2Data: 0, remBits: 0, align: [] },
    { size: 25, totalData: 28, ecPerBlock: 16, g1Blocks: 1, g1Data: 28, g2Blocks: 0, g2Data: 0, remBits: 7, align: [6, 18] },
    { size: 29, totalData: 44, ecPerBlock: 26, g1Blocks: 1, g1Data: 44, g2Blocks: 0, g2Data: 0, remBits: 7, align: [6, 22] },
    { size: 33, totalData: 64, ecPerBlock: 18, g1Blocks: 2, g1Data: 32, g2Blocks: 0, g2Data: 0, remBits: 7, align: [6, 26] },
    { size: 37, totalData: 86, ecPerBlock: 24, g1Blocks: 2, g1Data: 43, g2Blocks: 0, g2Data: 0, remBits: 7, align: [6, 30] },
    { size: 41, totalData: 108, ecPerBlock: 16, g1Blocks: 4, g1Data: 27, g2Blocks: 0, g2Data: 0, remBits: 7, align: [6, 34] },
    { size: 45, totalData: 124, ecPerBlock: 18, g1Blocks: 4, g1Data: 31, g2Blocks: 0, g2Data: 0, remBits: 0, align: [6, 22, 38] },
    { size: 49, totalData: 154, ecPerBlock: 22, g1Blocks: 2, g1Data: 38, g2Blocks: 2, g2Data: 39, remBits: 0, align: [6, 24, 42] },
    { size: 53, totalData: 182, ecPerBlock: 22, g1Blocks: 3, g1Data: 36, g2Blocks: 2, g2Data: 37, remBits: 0, align: [6, 26, 46] },
    { size: 57, totalData: 216, ecPerBlock: 26, g1Blocks: 4, g1Data: 43, g2Blocks: 1, g2Data: 44, remBits: 0, align: [6, 28, 50] }
  ];

  const GF_EXP = new Uint8Array(512);
  const GF_LOG = new Uint8Array(256);
  (function initGfTables() {
    let x = 1;
    for (let i = 0; i < 255; i++) {
      GF_EXP[i] = x;
      GF_LOG[x] = i;
      x <<= 1;
      if (x & 0x100) x ^= 0x11d;
    }
    for (let i = 255; i < 512; i++) GF_EXP[i] = GF_EXP[i - 255];
  })();

  function gfMul(a, b) {
    if (a === 0 || b === 0) return 0;
    return GF_EXP[GF_LOG[a] + GF_LOG[b]];
  }

  function rsGeneratorPoly(ecLen) {
    let poly = [1];
    for (let i = 0; i < ecLen; i++) {
      const next = new Array(poly.length + 1).fill(0);
      const factor = GF_EXP[i];
      for (let j = 0; j < poly.length; j++) {
        next[j] ^= poly[j];
        next[j + 1] ^= gfMul(poly[j], factor);
      }
      poly = next;
    }
    return poly;
  }

  function rsRemainder(data, ecLen) {
    const gen = rsGeneratorPoly(ecLen);
    const res = new Array(data.length + ecLen).fill(0);
    for (let i = 0; i < data.length; i++) res[i] = data[i];
    for (let i = 0; i < data.length; i++) {
      const coef = res[i];
      if (coef !== 0) {
        for (let j = 0; j < gen.length; j++) {
          res[i + j] ^= gfMul(gen[j], coef);
        }
      }
    }
    return res.slice(data.length);
  }

  function computeBchFormat(maskIdx) {
    // ECC Level M = 00
    const data = (0 << 3) | (maskIdx & 7);
    let rem = data << 10;
    for (let i = 14; i >= 10; i--) {
      if ((rem >> i) & 1) rem ^= 0x537 << (i - 10);
    }
    return ((data << 10) | rem) ^ 0x5412;
  }

  function computeBchVersion(ver) {
    let rem = ver << 12;
    for (let i = 17; i >= 12; i--) {
      if ((rem >> i) & 1) rem ^= 0x1f25 << (i - 12);
    }
    return (ver << 12) | rem;
  }

  function encodeQrPayloadBytes(bytes) {
    let ver = 0;
    for (let v = 1; v < QR_VERSIONS_M.length; v++) {
      const ccBits = v >= 10 ? 16 : 8;
      const neededBits = 4 + ccBits + bytes.length * 8;
      if (Math.ceil(neededBits / 8) <= QR_VERSIONS_M[v].totalData) {
        ver = v;
        break;
      }
    }
    if (!ver) return null;

    const cfg = QR_VERSIONS_M[ver];
    const bits = [];
    const pushBits = function (val, n) {
      for (let i = n - 1; i >= 0; i--) bits.push((val >> i) & 1);
    };
    pushBits(0b0100, 4); // Byte mode
    pushBits(bytes.length, ver >= 10 ? 16 : 8);
    for (let i = 0; i < bytes.length; i++) pushBits(bytes[i], 8);

    const capBits = cfg.totalData * 8;
    const term = Math.min(4, capBits - bits.length);
    for (let i = 0; i < term; i++) bits.push(0);
    while (bits.length % 8 !== 0) bits.push(0);

    const dataBytes = [];
    for (let i = 0; i < bits.length; i += 8) {
      let v = 0;
      for (let b = 0; b < 8; b++) v = (v << 1) | bits[i + b];
      dataBytes.push(v);
    }
    const padCycle = [0xec, 0x11];
    let pi = 0;
    while (dataBytes.length < cfg.totalData) {
      dataBytes.push(padCycle[pi++ & 1]);
    }

    const blocks = [];
    const ecBlocks = [];
    let offset = 0;
    for (let i = 0; i < cfg.g1Blocks; i++) {
      const blk = dataBytes.slice(offset, offset + cfg.g1Data);
      offset += cfg.g1Data;
      blocks.push(blk);
      ecBlocks.push(rsRemainder(blk, cfg.ecPerBlock));
    }
    for (let i = 0; i < cfg.g2Blocks; i++) {
      const blk = dataBytes.slice(offset, offset + cfg.g2Data);
      offset += cfg.g2Data;
      blocks.push(blk);
      ecBlocks.push(rsRemainder(blk, cfg.ecPerBlock));
    }

    const codewords = [];
    const maxD = Math.max(cfg.g1Data, cfg.g2Data || 0);
    for (let i = 0; i < maxD; i++) {
      for (let b = 0; b < blocks.length; b++) {
        if (i < blocks[b].length) codewords.push(blocks[b][i]);
      }
    }
    for (let i = 0; i < cfg.ecPerBlock; i++) {
      for (let b = 0; b < ecBlocks.length; b++) {
        codewords.push(ecBlocks[b][i]);
      }
    }

    const allBits = [];
    for (let idx = 0; idx < codewords.length; idx++) {
      const cw = codewords[idx];
      for (let b = 7; b >= 0; b--) allBits.push((cw >> b) & 1);
    }
    for (let i = 0; i < cfg.remBits; i++) allBits.push(0);

    return { ver: ver, cfg: cfg, allBits: allBits };
  }

  function buildMatrixBase(ver, cfg) {
    const n = cfg.size;
    const grid = Array.from({ length: n }, function () { return new Int8Array(n).fill(-1); });
    const func = Array.from({ length: n }, function () { return new Uint8Array(n); });

    const setF = function (r, c, val) {
      if (r >= 0 && r < n && c >= 0 && c < n) {
        grid[r][c] = val ? 1 : 0;
        func[r][c] = 1;
      }
    };

    const drawFinder = function (r0, c0) {
      for (let dr = -1; dr <= 7; dr++) {
        for (let dc = -1; dc <= 7; dc++) {
          const r = r0 + dr;
          const c = c0 + dc;
          if (r < 0 || r >= n || c < 0 || c >= n) continue;
          const inOuter = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
          const onRing = dr === 0 || dr === 6 || dc === 0 || dc === 6;
          const inCenter = dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4;
          setF(r, c, inOuter && (onRing || inCenter) ? 1 : 0);
        }
      }
    };
    drawFinder(0, 0);
    drawFinder(0, n - 7);
    drawFinder(n - 7, 0);

    for (let i = 8; i < n - 8; i++) {
      setF(6, i, i % 2 === 0 ? 1 : 0);
      setF(i, 6, i % 2 === 0 ? 1 : 0);
    }

    setF(n - 8, 8, 1);

    const pts = cfg.align;
    for (let ri = 0; ri < pts.length; ri++) {
      const r0 = pts[ri];
      for (let ci = 0; ci < pts.length; ci++) {
        const c0 = pts[ci];
        if ((r0 === 6 && c0 === 6) || (r0 === 6 && c0 === n - 7) || (r0 === n - 7 && c0 === 6)) continue;
        for (let dr = -2; dr <= 2; dr++) {
          for (let dc = -2; dc <= 2; dc++) {
            const onEdge = Math.abs(dr) === 2 || Math.abs(dc) === 2;
            setF(r0 + dr, c0 + dc, onEdge || (dr === 0 && dc === 0) ? 1 : 0);
          }
        }
      }
    }

    for (let i = 0; i < 9; i++) {
      if (i !== 6) {
        func[8][i] = 1;
        func[i][8] = 1;
      }
    }
    for (let i = 0; i < 8; i++) {
      func[8][n - 1 - i] = 1;
      if (i < 7) func[n - 1 - i][8] = 1;
    }

    if (ver >= 7) {
      const vBits = computeBchVersion(ver);
      for (let i = 0; i < 18; i++) {
        const bit = (vBits >> i) & 1;
        const a = Math.floor(i / 3);
        const b = i % 3;
        setF(a, n - 11 + b, bit);
        setF(n - 11 + b, a, bit);
      }
    }

    return { grid: grid, func: func };
  }

  function maskBit(maskIdx, r, c) {
    switch (maskIdx) {
      case 0: return (r + c) % 2 === 0;
      case 1: return r % 2 === 0;
      case 2: return c % 3 === 0;
      case 3: return (r + c) % 3 === 0;
      case 4: return (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
      case 5: return ((r * c) % 2) + ((r * c) % 3) === 0;
      case 6: return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
      case 7: return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
      default: return false;
    }
  }

  function applyMaskAndPenalty(baseGrid, func, n, allBits, maskIdx) {
    const grid = baseGrid.map(function (row) { return Int8Array.from(row); });
    let bitIdx = 0;
    let up = true;
    for (let col = n - 1; col >= 1; col -= 2) {
      if (col === 6) col = 5;
      for (let step = 0; step < n; step++) {
        const r = up ? n - 1 - step : step;
        for (let dc = 0; dc < 2; dc++) {
          const c = col - dc;
          if (!func[r][c]) {
            const bit = bitIdx < allBits.length ? allBits[bitIdx++] : 0;
            grid[r][c] = bit ^ (maskBit(maskIdx, r, c) ? 1 : 0);
          }
        }
      }
      up = !up;
    }

    const fmt = computeBchFormat(maskIdx);
    for (let i = 0; i < 15; i++) {
      const bit = (fmt >> i) & 1;
      if (i < 6) grid[i][8] = bit;
      else if (i < 8) grid[i + 1][8] = bit;
      else grid[n - 15 + i][8] = bit;
      if (i < 8) grid[8][n - 1 - i] = bit;
      else if (i < 9) grid[8][15 - i] = bit;
      else grid[8][14 - i] = bit;
    }

    let penalty = 0;
    for (let r = 0; r < n; r++) {
      let run = 1;
      for (let c = 1; c < n; c++) {
        if (grid[r][c] === grid[r][c - 1]) run++;
        else { if (run >= 5) penalty += run - 2; run = 1; }
      }
      if (run >= 5) penalty += run - 2;
    }
    for (let c = 0; c < n; c++) {
      let run = 1;
      for (let r = 1; r < n; r++) {
        if (grid[r][c] === grid[r - 1][c]) run++;
        else { if (run >= 5) penalty += run - 2; run = 1; }
      }
      if (run >= 5) penalty += run - 2;
    }
    for (let r = 0; r < n - 1; r++) {
      for (let c = 0; c < n - 1; c++) {
        const v = grid[r][c];
        if (v === grid[r][c + 1] && v === grid[r + 1][c] && v === grid[r + 1][c + 1]) penalty += 3;
      }
    }
    return { grid: grid, penalty: penalty };
  }

  function generateQrMatrix(text) {
    const bytes = new TextEncoder().encode(String(text || ''));
    const enc = encodeQrPayloadBytes(bytes);
    if (!enc) return null;
    const gridData = buildMatrixBase(enc.ver, enc.cfg);
    let best = null;
    for (let m = 0; m < 8; m++) {
      const res = applyMaskAndPenalty(gridData.grid, gridData.func, enc.cfg.size, enc.allBits, m);
      if (!best || res.penalty < best.penalty) best = res;
    }
    return best ? best.grid : null;
  }

  function generateQrSvg(text, size) {
    const px = typeof size === 'number' && size > 0 ? size : 180;
    const matrix = generateQrMatrix(text);
    if (!matrix) {
      return '<div style="width:' + px + 'px;height:' + px + 'px;display:flex;align-items:center;justify-content:center;border:1px dashed var(--border-main, rgba(148,163,184,0.35));border-radius:12px;font-size:11px;color:var(--text-dim, #94a3b8);">URL too long for QR</div>';
    }
    const n = matrix.length;
    const q = 3;
    const dim = n + q * 2;
    let paths = '';
    for (let r = 0; r < n; r++) {
      for (let c = 0; c < n; c++) {
        if (matrix[r][c] === 1) {
          paths += 'M' + (c + q) + ',' + (r + q) + 'h1v1h-1z';
        }
      }
    }
    return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ' + dim + ' ' + dim + '" width="' + px + '" height="' + px + '" shape-rendering="crispEdges" role="img" aria-label="QR Code" style="background:#ffffff;border-radius:10px;padding:4px;box-shadow:0 4px 16px rgba(0,0,0,0.22);display:block;"><rect width="' + dim + '" height="' + dim + '" fill="#ffffff"/><path d="' + paths + '" fill="#09090b"/></svg>';
  }

  globalScope.generateQrMatrix = generateQrMatrix;
  globalScope.generateQrSvg = generateQrSvg;
})(typeof window !== 'undefined' ? window : globalThis);
