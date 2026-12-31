// Minimal QR Code encoder (byte mode, EC level L, versions 1-8). No dependencies.
// Ported from the standard QR Code specification; enough for short URLs.

type VersionSpec = {
  size: number;
  data: number;
  ec: number;
  blocks: number;
  align: number[];
};

const GF_EXP: number[] = new Array(512);
const GF_LOG: number[] = new Array(256);
{
  let x = 1;
  for (let i = 0; i < 255; i++) {
    GF_EXP[i] = x;
    GF_LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i++) GF_EXP[i] = GF_EXP[i - 255];
}

function gfMul(a: number, b: number): number {
  if (a === 0 || b === 0) return 0;
  return GF_EXP[GF_LOG[a] + GF_LOG[b]];
}

function rsDivisor(degree: number): number[] {
  const result: number[] = new Array(degree).fill(0);
  result[degree - 1] = 1;
  let root = 1;
  for (let i = 0; i < degree; i++) {
    for (let j = 0; j < result.length; j++) {
      result[j] = gfMul(result[j], root);
      if (j + 1 < result.length) result[j] ^= result[j + 1];
    }
    root = gfMul(root, 2);
  }
  return result;
}

function rsRemainder(data: number[], divisor: number[]): number[] {
  const result: number[] = divisor.map(() => 0);
  for (const b of data) {
    const factor = b ^ (result.shift() ?? 0);
    result.push(0);
    divisor.forEach((coef, i) => {
      result[i] ^= gfMul(coef, factor);
    });
  }
  return result;
}

const VERSIONS: (VersionSpec | null)[] = [
  null,
  { size: 21, data: 19, ec: 7, blocks: 1, align: [] },
  { size: 25, data: 34, ec: 10, blocks: 1, align: [6, 18] },
  { size: 29, data: 55, ec: 15, blocks: 1, align: [6, 22] },
  { size: 33, data: 80, ec: 20, blocks: 1, align: [6, 26] },
  { size: 37, data: 108, ec: 26, blocks: 1, align: [6, 30] },
  { size: 41, data: 136, ec: 18, blocks: 2, align: [6, 34] },
  { size: 45, data: 156, ec: 20, blocks: 2, align: [6, 22, 38] },
  { size: 49, data: 194, ec: 24, blocks: 2, align: [6, 24, 42] },
];

function makeBits(codewords: number[]): number[] {
  const bits: number[] = [];
  for (const cw of codewords) {
    for (let i = 7; i >= 0; i--) bits.push((cw >> i) & 1);
  }
  return bits;
}

function encodeData(text: string): { version: number; spec: VersionSpec; codewords: number[] } {
  const bytes: number[] = [];
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (code < 0x80) {
      bytes.push(code);
    } else if (code < 0x800) {
      bytes.push(0xc0 | (code >> 6), 0x80 | (code & 0x3f));
    } else {
      bytes.push(0xe0 | (code >> 12), 0x80 | ((code >> 6) & 0x3f), 0x80 | (code & 0x3f));
    }
  }
  let version = 1;
  while (version <= 8 && bytes.length > (VERSIONS[version]?.data ?? 0) - 2) version++;
  if (version > 8) throw new Error("qr: text too long");
  const spec = VERSIONS[version]!;

  // Mode indicator 0100 + 8-bit byte count + data.
  const bits: number[] = [];
  const pushBits = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) bits.push((val >> i) & 1);
  };
  pushBits(0b0100, 4);
  pushBits(bytes.length, 8);
  for (const b of bytes) pushBits(b, 8);
  const capacityBits = spec.data * 8;
  for (let i = 0; i < 4 && bits.length < capacityBits; i++) bits.push(0);
  while (bits.length % 8 !== 0) bits.push(0);
  const dataCodewords: number[] = [];
  for (let i = 0; i < bits.length; i += 8) {
    let v = 0;
    for (let j = 0; j < 8; j++) v = (v << 1) | bits[i + j];
    dataCodewords.push(v);
  }
  const pad = [0xec, 0x11];
  let pi = 0;
  while (dataCodewords.length < spec.data) dataCodewords.push(pad[pi++ % 2]);

  const blockLen = spec.data / spec.blocks;
  const blocks: number[][] = [];
  const ecBlocks: number[][] = [];
  const divisor = rsDivisor(spec.ec);
  for (let i = 0; i < spec.blocks; i++) {
    const block = dataCodewords.slice(i * blockLen, (i + 1) * blockLen);
    blocks.push(block);
    ecBlocks.push(rsRemainder(block, divisor));
  }
  const interleaved: number[] = [];
  for (let i = 0; i < blockLen; i++) for (const b of blocks) interleaved.push(b[i]);
  for (let i = 0; i < spec.ec; i++) for (const b of ecBlocks) interleaved.push(b[i]);
  return { version, spec, codewords: interleaved };
}

function maskBit(mask: number, x: number, y: number): boolean {
  switch (mask) {
    case 0:
      return (x + y) % 2 === 0;
    case 1:
      return y % 2 === 0;
    case 2:
      return x % 3 === 0;
    case 3:
      return (x + y) % 3 === 0;
    case 4:
      return (Math.floor(x / 3) + Math.floor(y / 2)) % 2 === 0;
    case 5:
      return ((x * y) % 2) + ((x * y) % 3) === 0;
    case 6:
      return (((x * y) % 2) + ((x * y) % 3)) % 2 === 0;
    default:
      return (((x + y) % 2) + ((x * y) % 3)) % 2 === 0;
  }
}

function penalty(modules: number[][]): number {
  const size = modules.length;
  let score = 0;
  // Rule 1: runs of five or more same-colour modules in a row/column.
  for (let y = 0; y < size; y++) {
    let runColor = -1;
    let runLen = 0;
    for (let x = 0; x < size; x++) {
      const c = modules[y][x];
      if (c === runColor) {
        runLen++;
        if (runLen === 5) score += 3;
        else if (runLen > 5) score += 1;
      } else {
        runColor = c;
        runLen = 1;
      }
    }
  }
  for (let x = 0; x < size; x++) {
    let runColor = -1;
    let runLen = 0;
    for (let y = 0; y < size; y++) {
      const c = modules[y][x];
      if (c === runColor) {
        runLen++;
        if (runLen === 5) score += 3;
        else if (runLen > 5) score += 1;
      } else {
        runColor = c;
        runLen = 1;
      }
    }
  }
  // Rule 2: 2x2 blocks of one colour.
  for (let y = 0; y < size - 1; y++) {
    for (let x = 0; x < size - 1; x++) {
      const c = modules[y][x];
      if (c === modules[y][x + 1] && c === modules[y + 1][x] && c === modules[y + 1][x + 1]) score += 3;
    }
  }
  // Rule 3: finder-like 1:1:3:1:1 pattern with four light modules on a side.
  const patternA = [1, 0, 1, 1, 1, 0, 1, 0, 0, 0, 0];
  const patternB = [0, 0, 0, 0, 1, 0, 1, 1, 1, 0, 1];
  const matchAt = (get: (index: number) => number, start: number, pat: number[]): boolean => {
    for (let i = 0; i < 11; i++) if (get(start + i) !== pat[i]) return false;
    return true;
  };
  for (let y = 0; y < size; y++) {
    for (let x = 0; x <= size - 11; x++) {
      const get = (i: number) => modules[y][i];
      if (matchAt(get, x, patternA) || matchAt(get, x, patternB)) score += 40;
    }
  }
  for (let x = 0; x < size; x++) {
    for (let y = 0; y <= size - 11; y++) {
      const get = (i: number) => modules[i][x];
      if (matchAt(get, y, patternA) || matchAt(get, y, patternB)) score += 40;
    }
  }
  // Rule 4: dark/light balance.
  let dark = 0;
  for (const row of modules) for (const c of row) dark += c;
  const percent = (dark * 100) / (size * size);
  score += Math.floor(Math.abs(percent - 50) / 5) * 10;
  return score;
}

// qrMatrix returns the module matrix of a QR code for text (true = dark module).
export function qrMatrix(text: string): boolean[][] {
  const { version, spec, codewords } = encodeData(text);
  const size = spec.size;
  const modules: number[][] = Array.from({ length: size }, () => new Array<number>(size).fill(0));
  const reserved: boolean[][] = Array.from({ length: size }, () => new Array<boolean>(size).fill(false));
  const setFn = (r: number, c: number, dark: boolean) => {
    if (r < 0 || c < 0 || r >= size || c >= size) return;
    modules[r][c] = dark ? 1 : 0;
    reserved[r][c] = true;
  };

  const drawFinder = (r0: number, c0: number) => {
    for (let r = -1; r <= 7; r++) {
      for (let c = -1; c <= 7; c++) {
        const dark =
          (r >= 0 && r <= 6 && (c === 0 || c === 6)) ||
          (c >= 0 && c <= 6 && (r === 0 || r === 6)) ||
          (r >= 2 && r <= 4 && c >= 2 && c <= 4);
        setFn(r0 + r, c0 + c, dark);
      }
    }
  };
  drawFinder(0, 0);
  drawFinder(0, size - 7);
  drawFinder(size - 7, 0);

  for (let i = 0; i < size; i++) {
    if (!reserved[6][i]) setFn(6, i, i % 2 === 0);
    if (!reserved[i][6]) setFn(i, 6, i % 2 === 0);
  }

  const lastAlign = size - 7;
  for (const r of spec.align) {
    for (const c of spec.align) {
      if ((r === 6 && c === 6) || (r === 6 && c === lastAlign) || (r === lastAlign && c === 6)) continue;
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          const dark = Math.max(Math.abs(dr), Math.abs(dc)) !== 1;
          setFn(r + dr, c + dc, dark);
        }
      }
    }
  }

  // Dark module and reserved format-information areas.
  setFn(4 * version + 9, 8, true);
  for (let i = 0; i <= 8; i++) {
    if (!reserved[8][i]) reserved[8][i] = true;
    if (!reserved[i][8]) reserved[i][8] = true;
  }
  for (let i = 0; i < 8; i++) reserved[8][size - 1 - i] = true;
  for (let i = 0; i < 7; i++) reserved[size - 1 - i][8] = true;

  // Version information (versions 7 and 8).
  if (version >= 7) {
    let rem = version;
    for (let i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >>> 11) * 0x1f25);
    const bits = (version << 12) | rem;
    for (let i = 0; i < 18; i++) {
      const dark = ((bits >> i) & 1) === 1;
      const a = size - 11 + (i % 3);
      const b = Math.floor(i / 3);
      setFn(b, a, dark);
      setFn(a, b, dark);
    }
  }

  // Place data bits in zig-zag columns.
  const bits = makeBits(codewords);
  let bitIndex = 0;
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let vert = 0; vert < size; vert++) {
      for (let j = 0; j < 2; j++) {
        const x = right - j;
        const upward = ((right + 1) & 2) === 0;
        const y = upward ? size - 1 - vert : vert;
        if (!reserved[y][x]) {
          modules[y][x] = bitIndex < bits.length ? bits[bitIndex] : 0;
          bitIndex++;
        }
      }
    }
  }

  const applyMask = (mask: number) => {
    for (let y = 0; y < size; y++) {
      for (let x = 0; x < size; x++) {
        if (!reserved[y][x] && maskBit(mask, x, y)) modules[y][x] ^= 1;
      }
    }
  };
  const drawFormat = (mask: number) => {
    const data = (0b01 << 3) | mask;
    let rem = data;
    for (let i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
    const bits = ((data << 10) | rem) ^ 0x5412;
    const get = (i: number) => (bits >> i) & 1;
    // First copy around the top-left finder (row 8 / col 8).
    for (let i = 0; i <= 5; i++) modules[i][8] = get(i);
    modules[7][8] = get(6);
    modules[8][8] = get(7);
    modules[8][7] = get(8);
    for (let i = 9; i < 15; i++) modules[8][14 - i] = get(i);
    // Second copy split between the bottom-left and top-right corners.
    for (let i = 0; i < 8; i++) modules[8][size - 1 - i] = get(i);
    for (let i = 8; i < 15; i++) modules[size - 15 + i][8] = get(i);
    modules[size - 8][8] = 1;
  };

  let bestMask = 0;
  let bestScore = Infinity;
  for (let mask = 0; mask < 8; mask++) {
    applyMask(mask);
    drawFormat(mask);
    const score = penalty(modules);
    if (score < bestScore) {
      bestScore = score;
      bestMask = mask;
    }
    applyMask(mask); // undo
  }
  applyMask(bestMask);
  drawFormat(bestMask);
  return modules.map((row) => row.map((c) => c === 1));
}
