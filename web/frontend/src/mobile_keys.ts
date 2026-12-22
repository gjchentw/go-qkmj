export interface VirtualKeySpec {
  label: string;
  subLabel?: string;
  data: string;
  className?: string;
  ariaLabel: string;
}

export const ACTION_KEYS: VirtualKeySpec[] = [
  { label: '0', subLabel: '過', data: '0', ariaLabel: '過 (0)' },
  { label: '1', subLabel: '吃', data: '1', ariaLabel: '吃 (1)' },
  { label: '2', subLabel: '碰', data: '2', ariaLabel: '碰 (2)' },
  { label: '3', subLabel: '槓', data: '3', ariaLabel: '槓 (3)' },
  { label: '4', subLabel: '胡', data: '4', className: 'pad-key-win', ariaLabel: '胡或自摸 (4)' },
  { label: '5', subLabel: '聽', data: '5', className: 'pad-key-riichi', ariaLabel: '聽牌 (5)' },
  { label: '6', subLabel: '九', data: '6', ariaLabel: '九么九和 (6)' },
];

export const NAV_KEYS: VirtualKeySpec[] = [
  { label: 'Esc', data: '\x1b', ariaLabel: 'Escape' },
  { label: 'Tab', data: '\t', ariaLabel: 'Tab' },
  { label: 'Enter', data: '\r', ariaLabel: 'Enter' },
  { label: 'Space', data: ' ', ariaLabel: '空白鍵' },
  { label: '←', data: '\x1b[D', ariaLabel: '左' },
  { label: '→', data: '\x1b[C', ariaLabel: '右' },
];

export const TILE_KEYS: VirtualKeySpec[] = Array.from({ length: 17 }, (_, i) => {
  const upper = String.fromCharCode(65 + i); // A..Q
  const lower = String.fromCharCode(97 + i); // a..q
  return {
    label: upper,
    data: lower,
    className: 'pad-key-tile',
    ariaLabel: `打牌 ${upper}`,
  };
});

function createKeyRow(
  keys: VirtualKeySpec[],
  rowClass: string,
  onSend: (data: string) => void,
): HTMLElement {
  const row = document.createElement('div');
  row.className = `key-row ${rowClass}`;

  for (const spec of keys) {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = spec.className ? `pad-key ${spec.className}` : 'pad-key';
    btn.setAttribute('aria-label', spec.ariaLabel);

    const mainSpan = document.createElement('span');
    mainSpan.textContent = spec.label;
    btn.appendChild(mainSpan);

    if (spec.subLabel) {
      const subSpan = document.createElement('span');
      subSpan.className = 'pad-key-sub';
      subSpan.textContent = spec.subLabel;
      btn.appendChild(subSpan);
    }

    // Prevent stealing focus so mobile OS soft keyboard is not summoned unexpectedly.
    btn.addEventListener('pointerdown', (e) => {
      e.preventDefault();
    });
    btn.addEventListener('click', (e) => {
      e.preventDefault();
      onSend(spec.data);
    });

    row.appendChild(btn);
  }
  return row;
}

export function renderMobileKeyPad(
  container: HTMLElement,
  onSend: (data: string) => void,
): void {
  container.textContent = '';
  container.append(
    createKeyRow(ACTION_KEYS, 'key-row-actions', onSend),
    createKeyRow(NAV_KEYS, 'key-row-nav', onSend),
    createKeyRow(TILE_KEYS, 'key-row-tiles', onSend),
  );
}
