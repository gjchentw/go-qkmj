export type ScaleMode = 'fit' | 'maximize' | 'fixed';

export interface FixedGridLayoutInput {
  viewportWidth: number;
  viewportHeight: number;
  cols: number;
  rows: number;
  scaleMode: ScaleMode;
  scaleRatio: number;
  queryScale: number | null;
  baseFontSize: number;
  minFontSize: number;
  maxFontSize: number;
  cellWidthPerPx: number;
  cellHeightPerPx: number;
}

export interface FixedGridLayoutResult {
  fontSize: number;
  cssScale: number;
}

const MIN_QUERY_SCALE = 0.25;
const MAX_QUERY_SCALE = 2.0;
const MIN_MAXIMIZE_FILL = 0.1;
const MAX_MAXIMIZE_FILL = 1.0;
const HARD_MIN_FONT_SIZE = 6;
const HARD_MAX_FONT_SIZE = 128;

function clamp(val: number, lo: number, hi: number): number {
  return Math.min(Math.max(val, lo), hi);
}

/**
 * Parses an optional `?scale=<float>` query parameter and clamps it to [0.25, 2.0].
 * Returns null if missing or invalid.
 */
export function parseScaleQuery(search: string): number | null {
  if (!search) {
    return null;
  }
  const params = new URLSearchParams(search);
  const raw = params.get('scale');
  if (raw === null || raw.trim() === '') {
    return null;
  }
  const parsed = Number(raw);
  if (!Number.isFinite(parsed) || parsed <= 0) {
    return null;
  }
  return clamp(parsed, MIN_QUERY_SCALE, MAX_QUERY_SCALE);
}

/**
 * Computes a downscale-only CSS scale factor (<= 1.0) so a rendered terminal box
 * always fits completely inside the viewport without clipping. Never upscales.
 */
export function computeDownscaleFactor(
  viewportWidth: number,
  viewportHeight: number,
  renderedWidth: number,
  renderedHeight: number,
): number {
  if (
    !Number.isFinite(viewportWidth) ||
    !Number.isFinite(viewportHeight) ||
    !Number.isFinite(renderedWidth) ||
    !Number.isFinite(renderedHeight) ||
    viewportWidth <= 0 ||
    viewportHeight <= 0 ||
    renderedWidth <= 0 ||
    renderedHeight <= 0
  ) {
    return 1;
  }
  if (renderedWidth <= viewportWidth && renderedHeight <= viewportHeight) {
    return 1;
  }
  return Math.min(1, viewportWidth / renderedWidth, viewportHeight / renderedHeight);
}

/**
 * Computes the optimal crisp native integer fontSize and downscale-only CSS fallback
 * for a fixed Cols x Rows terminal grid.
 */
export function computeFixedGridLayout(input: FixedGridLayoutInput): FixedGridLayoutResult {
  const vw = Math.max(1, input.viewportWidth);
  const vh = Math.max(1, input.viewportHeight);
  const cols = Math.max(1, input.cols);
  const rows = Math.max(1, input.rows);
  const cwPerPx = input.cellWidthPerPx > 0 ? input.cellWidthPerPx : 0.5;
  const chPerPx = input.cellHeightPerPx > 0 ? input.cellHeightPerPx : 1.0;

  const minFs = clamp(Math.round(input.minFontSize || 10), HARD_MIN_FONT_SIZE, 64);
  const maxFs =
    input.maxFontSize > 0
      ? clamp(Math.round(input.maxFontSize), minFs, HARD_MAX_FONT_SIZE)
      : HARD_MAX_FONT_SIZE;
  const baseFs = clamp(Math.round(input.baseFontSize || 16), HARD_MIN_FONT_SIZE, HARD_MAX_FONT_SIZE);
  const queryMultiplier = input.queryScale !== null && input.queryScale > 0 ? input.queryScale : 1;
  const ratio = Number.isFinite(input.scaleRatio) && input.scaleRatio > 0 ? input.scaleRatio : 1;

  let fontSize: number;
  let targetW = vw;
  let targetH = vh;

  if (input.scaleMode === 'fixed') {
    const rawFs = Math.round(baseFs * ratio * queryMultiplier);
    fontSize = clamp(rawFs, minFs, maxFs);
  } else {
    const fill = clamp(ratio * queryMultiplier, MIN_MAXIMIZE_FILL, MAX_MAXIMIZE_FILL);
    targetW = vw * fill;
    targetH = vh * fill;
    const idealByWidth = targetW / (cols * cwPerPx);
    const idealByHeight = targetH / (rows * chPerPx);
    const idealFs = Math.floor(Math.min(idealByWidth, idealByHeight));
    fontSize = clamp(idealFs, minFs, maxFs);
  }

  const estW = cols * cwPerPx * fontSize;
  const estH = rows * chPerPx * fontSize;
  const boundW = input.scaleMode === 'fixed' ? vw : Math.min(vw, targetW);
  const boundH = input.scaleMode === 'fixed' ? vh : Math.min(vh, targetH);
  const cssScale = computeDownscaleFactor(boundW, boundH, estW, estH);

  return { fontSize, cssScale };
}
