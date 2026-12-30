import assert from 'node:assert/strict';
import test from 'node:test';
import {
  computeFixedGridLayout,
  createFontSizeStabilizer,
  invalidateDomFontMetrics,
  viewportSizeKey,
} from '../src/layout.ts';

test('viewportSizeKey rounds subpixel jitter to stable integer key', () => {
  assert.equal(viewportSizeKey(1000.2, 470.4), '1000x470');
  assert.equal(viewportSizeKey(999.8, 470.1), '1000x470');
  assert.equal(viewportSizeKey(768, 920), '768x920');
});

test('createFontSizeStabilizer locks immediately when fontSize is unchanged', () => {
  const stabilizer = createFontSizeStabilizer();
  const key = viewportSizeKey(1024, 520);

  const step1 = stabilizer.step(key, 18, 18);
  assert.deepEqual(step1, { fontSize: 18, shouldReschedule: false });

  // Subsequent calls for the same viewport remain locked without rescheduling.
  const step2 = stabilizer.step(key, 18, 19);
  assert.deepEqual(step2, { fontSize: 18, shouldReschedule: false });
});

test('createFontSizeStabilizer breaks N <-> N+1 quantization oscillation and locks smaller size', () => {
  // Simulate Acer Chromebook Tab 10 landscape where Math.ceil(charHeight * dpr)
  // makes measured cellHeightPerPx non-monotonic between 18px and 19px:
  // at 18px -> ratio 1.3056 -> idealByHeight = floor(598 / (24 * 1.3056)) = 19
  // at 19px -> ratio 1.3158 -> idealByHeight = floor(598 / (24 * 1.3158)) = 18
  const stabilizer = createFontSizeStabilizer();
  const vw = 1024;
  const vh = 610; // targetH = 610 * 0.98 = 597.8
  const key = viewportSizeKey(vw, vh);

  const ratioForFontSize = (fs: number): number => (fs >= 19 ? 1.3158 : 1.3056);

  let currentFs = 16;
  let iterations = 0;
  let shouldReschedule = true;

  while (shouldReschedule && iterations < 20) {
    iterations++;
    const plan = computeFixedGridLayout({
      viewportWidth: vw,
      viewportHeight: vh,
      cols: 80,
      rows: 24,
      scaleMode: 'maximize',
      scaleRatio: 0.98,
      queryScale: null,
      baseFontSize: 16,
      minFontSize: 10,
      maxFontSize: 48,
      cellWidthPerPx: 0.5,
      cellHeightPerPx: ratioForFontSize(currentFs),
    });
    const decision = stabilizer.step(key, currentFs, plan.fontSize);
    currentFs = decision.fontSize;
    shouldReschedule = decision.shouldReschedule;
  }

  assert.equal(shouldReschedule, false, 'stabilizer must terminate oscillation');
  assert.ok(iterations <= 4, `expected convergence within 4 passes, got ${iterations}`);
  assert.equal(currentFs, 18, 'must lock at smaller non-overflowing fontSize (18)');

  // Redundant ResizeObserver callback for the same rounded viewport stays locked at 18.
  const redundant = stabilizer.step(viewportSizeKey(vw + 0.3, vh - 0.2), currentFs, 19);
  assert.deepEqual(redundant, { fontSize: 18, shouldReschedule: false });
});

test('createFontSizeStabilizer enforces maxPasses cap for non-repeating drift', () => {
  const stabilizer = createFontSizeStabilizer(2);
  const key = viewportSizeKey(900, 500);

  const s1 = stabilizer.step(key, 16, 18);
  assert.deepEqual(s1, { fontSize: 18, shouldReschedule: true });

  const s2 = stabilizer.step(key, 18, 20);
  assert.deepEqual(s2, { fontSize: 20, shouldReschedule: true });

  // Third step hits maxPasses (2) and locks at the smaller of (current=20, proposed=21).
  const s3 = stabilizer.step(key, 20, 21);
  assert.deepEqual(s3, { fontSize: 20, shouldReschedule: false });
});

test('createFontSizeStabilizer resets on viewport change and explicit reset()', () => {
  const stabilizer = createFontSizeStabilizer();

  // Lock on landscape viewport.
  assert.deepEqual(stabilizer.step('1024x500', 18, 18), { fontSize: 18, shouldReschedule: false });
  assert.deepEqual(stabilizer.step('1024x500', 18, 19), { fontSize: 18, shouldReschedule: false });

  // Rotating to portrait unlocks and allows new fontSize convergence.
  assert.deepEqual(stabilizer.step('768x820', 18, 15), { fontSize: 15, shouldReschedule: true });
  assert.deepEqual(stabilizer.step('768x820', 15, 15), { fontSize: 15, shouldReschedule: false });

  // Explicit reset (e.g., after fonts loadingdone) unlocks even on the same viewport.
  stabilizer.reset();
  assert.deepEqual(stabilizer.step('768x820', 15, 16), { fontSize: 16, shouldReschedule: true });
});

test('invalidateDomFontMetrics toggles fontFamily to flush WidthCache and refreshes rows', () => {
  const observedFonts: string[] = [];
  const refreshedRanges: Array<[number, number]> = [];
  let fontValue = "'Sarasa Fixed TC', monospace";

  const fakeTerm = {
    rows: 24,
    options: {
      get fontFamily(): string {
        return fontValue;
      },
      set fontFamily(next: string) {
        if (next !== fontValue) {
          fontValue = next;
          observedFonts.push(next);
        }
      },
    },
    refresh(start: number, end: number): void {
      refreshedRanges.push([start, end]);
    },
  };

  invalidateDomFontMetrics(fakeTerm, "'Sarasa Fixed TC', monospace");

  assert.equal(observedFonts.length, 2, 'must assign an alternate fontFamily then restore canonical');
  assert.notEqual(observedFonts[0].trim(), "'Sarasa Fixed TC', monospace");
  assert.equal(observedFonts[1], "'Sarasa Fixed TC', monospace");
  assert.equal(fontValue, "'Sarasa Fixed TC', monospace");
  assert.deepEqual(refreshedRanges, [[0, 23]]);

  // Also works when canonicalFontFamily does not end with ', monospace' and rows is 0.
  observedFonts.length = 0;
  refreshedRanges.length = 0;
  fontValue = "'Sarasa Fixed TC'";
  fakeTerm.rows = 0;

  invalidateDomFontMetrics(fakeTerm, "'Sarasa Fixed TC'");
  assert.equal(observedFonts.length, 2);
  assert.equal(observedFonts[1], "'Sarasa Fixed TC'");
  assert.deepEqual(refreshedRanges, [[0, 0]]);
});
