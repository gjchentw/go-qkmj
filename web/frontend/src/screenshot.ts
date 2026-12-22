import type { IBufferCell, ITheme, Terminal } from '@xterm/xterm';

const ANSI_16_FALLBACK: string[] = [
  '#000000', '#cd0000', '#00cd00', '#cdcd00',
  '#0000ee', '#cd00cd', '#00cdcd', '#e5e5e5',
  '#7f7f7f', '#ff0000', '#00ff00', '#ffff00',
  '#5c5cff', '#ff00ff', '#00ffff', '#ffffff',
];

function buildAnsiPalette(theme: ITheme): string[] {
  return [
    theme.black ?? ANSI_16_FALLBACK[0],
    theme.red ?? ANSI_16_FALLBACK[1],
    theme.green ?? ANSI_16_FALLBACK[2],
    theme.yellow ?? ANSI_16_FALLBACK[3],
    theme.blue ?? ANSI_16_FALLBACK[4],
    theme.magenta ?? ANSI_16_FALLBACK[5],
    theme.cyan ?? ANSI_16_FALLBACK[6],
    theme.white ?? ANSI_16_FALLBACK[7],
    theme.brightBlack ?? ANSI_16_FALLBACK[8],
    theme.brightRed ?? ANSI_16_FALLBACK[9],
    theme.brightGreen ?? ANSI_16_FALLBACK[10],
    theme.brightYellow ?? ANSI_16_FALLBACK[11],
    theme.brightBlue ?? ANSI_16_FALLBACK[12],
    theme.brightMagenta ?? ANSI_16_FALLBACK[13],
    theme.brightCyan ?? ANSI_16_FALLBACK[14],
    theme.brightWhite ?? ANSI_16_FALLBACK[15],
  ];
}

function ansi256ToHex(index: number, palette16: string[]): string {
  if (index >= 0 && index < 16) {
    return palette16[index];
  }
  if (index >= 16 && index <= 231) {
    const n = index - 16;
    const levels = [0, 95, 135, 175, 215, 255];
    const r = levels[Math.floor(n / 36)];
    const g = levels[Math.floor((n % 36) / 6)];
    const b = levels[n % 6];
    return `rgb(${r},${g},${b})`;
  }
  if (index >= 232 && index <= 255) {
    const gray = 8 + (index - 232) * 10;
    return `rgb(${gray},${gray},${gray})`;
  }
  return palette16[7];
}

function rgbIntToCSS(val: number): string {
  const r = (val >> 16) & 0xff;
  const g = (val >> 8) & 0xff;
  const b = val & 0xff;
  return `rgb(${r},${g},${b})`;
}

function resolveColor(
  isDefault: boolean,
  isRGB: boolean,
  isPalette: boolean,
  colorVal: number,
  fallback: string,
  palette16: string[],
): string {
  if (isDefault) {
    return fallback;
  }
  if (isRGB) {
    return rgbIntToCSS(colorVal);
  }
  if (isPalette) {
    return ansi256ToHex(colorVal, palette16);
  }
  return fallback;
}

function cellColors(
  cell: IBufferCell,
  theme: ITheme,
  palette16: string[],
): { fg: string; bg: string } {
  const defaultFg = theme.foreground ?? '#e5e5e5';
  const defaultBg = theme.background ?? '#000000';
  let fg = resolveColor(
    cell.isFgDefault(),
    cell.isFgRGB(),
    cell.isFgPalette(),
    cell.getFgColor(),
    defaultFg,
    palette16,
  );
  let bg = resolveColor(
    cell.isBgDefault(),
    cell.isBgRGB(),
    cell.isBgPalette(),
    cell.getBgColor(),
    defaultBg,
    palette16,
  );
  if (cell.isInverse()) {
    const tmp = fg;
    fg = bg;
    bg = tmp;
  }
  return { fg, bg };
}

function makeScreenshotFilename(): string {
  const now = new Date();
  const pad = (n: number): string => String(n).padStart(2, '0');
  return `go-qkmj-${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}.png`;
}

/**
 * Renders the active xterm.js buffer directly onto an offscreen 2D canvas at >= 2x DPR
 * so screenshots stay sharp across WebGL, DOM fallback, and mobile Safari.
 */
export async function renderTerminalToPNGBlob(
  term: Terminal,
  theme: ITheme,
  fontFamily: string,
): Promise<Blob> {
  if ('fonts' in document) {
    await document.fonts.ready;
  }

  const cols = term.cols;
  const rows = term.rows;
  const fontSize = Math.max(16, Math.round(term.options.fontSize ?? 16));
  const lineHeightRatio = typeof term.options.lineHeight === 'number' && term.options.lineHeight > 0
    ? term.options.lineHeight
    : 1.0;
  const dpr = Math.max(2, window.devicePixelRatio || 2);
  const padX = Math.round(fontSize * 0.75);
  const padY = Math.round(fontSize * 0.6);

  const measureCanvas = document.createElement('canvas');
  const mctx = measureCanvas.getContext('2d');
  if (!mctx) {
    throw new Error('瀏覽器不支援 Canvas 2D 繪圖');
  }
  mctx.font = `400 ${fontSize}px ${fontFamily}`;
  const metrics = mctx.measureText('M');
  const cellW = Math.max(fontSize * 0.5, metrics.width);
  const cellH = Math.ceil(fontSize * lineHeightRatio);

  const logicalW = Math.ceil(cols * cellW + padX * 2);
  const logicalH = Math.ceil(rows * cellH + padY * 2);

  const canvas = document.createElement('canvas');
  canvas.width = Math.ceil(logicalW * dpr);
  canvas.height = Math.ceil(logicalH * dpr);

  const ctx = canvas.getContext('2d');
  if (!ctx) {
    throw new Error('無法建立截圖 Canvas context');
  }
  ctx.scale(dpr, dpr);

  const bgDefault = theme.background ?? '#000000';
  ctx.fillStyle = bgDefault;
  ctx.fillRect(0, 0, logicalW, logicalH);

  const palette16 = buildAnsiPalette(theme);
  const buf = term.buffer.active;
  const baseY = buf.viewportY;
  const reusableCell = buf.getNullCell();

  ctx.textBaseline = 'top';

  for (let row = 0; row < rows; row++) {
    const line = buf.getLine(baseY + row);
    if (!line) {
      continue;
    }
    const y = padY + row * cellH;

    for (let col = 0; col < cols; col++) {
      const cell = line.getCell(col, reusableCell);
      if (!cell) {
        continue;
      }
      const width = cell.getWidth();
      if (width === 0) {
        continue;
      }
      const x = padX + col * cellW;
      const drawW = cellW * width;
      const { fg, bg } = cellColors(cell, theme, palette16);

      if (bg !== bgDefault) {
        ctx.fillStyle = bg;
        ctx.fillRect(x, y, drawW + 0.5, cellH + 0.5);
      }

      if (cell.isInvisible()) {
        continue;
      }

      const ch = cell.getChars();
      if (ch && ch !== ' ') {
        const isBold = Boolean(cell.isBold());
        const isItalic = Boolean(cell.isItalic());
        const weight = isBold ? '700' : '400';
        const style = isItalic ? 'italic ' : '';
        ctx.font = `${style}${weight} ${fontSize}px ${fontFamily}`;
        ctx.fillStyle = fg;
        ctx.globalAlpha = cell.isDim() ? 0.65 : 1.0;
        const textY = y + Math.max(0, (cellH - fontSize) / 2);
        ctx.fillText(ch, x, textY);
        ctx.globalAlpha = 1.0;
      }

      if (cell.isUnderline()) {
        ctx.fillStyle = fg;
        ctx.fillRect(x, y + cellH - 2, drawW, 1);
      }
      if (cell.isStrikethrough()) {
        ctx.fillStyle = fg;
        ctx.fillRect(x, y + Math.floor(cellH / 2), drawW, 1);
      }
    }
  }

  return new Promise<Blob>((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) {
        resolve(blob);
      } else {
        reject(new Error('PNG 編碼失敗'));
      }
    }, 'image/png');
  });
}

export async function copyScreenshotToClipboard(
  term: Terminal,
  theme: ITheme,
  fontFamily: string,
): Promise<void> {
  if (typeof navigator.clipboard?.write !== 'function' || typeof ClipboardItem === 'undefined') {
    throw new Error('此瀏覽器不支援複製圖片，請改用「下載」');
  }
  const blob = await renderTerminalToPNGBlob(term, theme, fontFamily);
  await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })]);
}

export async function saveScreenshot(
  term: Terminal,
  theme: ITheme,
  fontFamily: string,
): Promise<'shared' | 'downloaded'> {
  const blob = await renderTerminalToPNGBlob(term, theme, fontFamily);
  const filename = makeScreenshotFilename();
  const isTouch = window.matchMedia('(pointer: coarse), (hover: none)').matches;

  if (isTouch && typeof navigator.canShare === 'function' && typeof File !== 'undefined') {
    const file = new File([blob], filename, { type: 'image/png' });
    if (navigator.canShare({ files: [file] })) {
      try {
        await navigator.share({ files: [file], title: 'go-qkmj 截圖' });
        return 'shared';
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') {
          return 'shared';
        }
        // Fall through to standard anchor download.
      }
    }
  }

  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 5000);
  return 'downloaded';
}
