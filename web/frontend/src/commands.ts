export interface SlashCommandItem {
  command: string;
  label: string;
  autoSubmit: boolean;
}

export interface SlashCommandGroup {
  title: string;
  items: SlashCommandItem[];
}

export const SLASH_COMMAND_GROUPS: SlashCommandGroup[] = [
  {
    title: '大廳',
    items: [
      { command: '/table', label: '牌桌列表', autoSubmit: true },
      { command: '/free', label: '空桌列表', autoSubmit: true },
      { command: '/player', label: '線上玩家', autoSubmit: true },
      { command: '/serv', label: '開設牌桌', autoSubmit: true },
      { command: '/join ', label: '加入牌桌', autoSubmit: false },
    ],
  },
  {
    title: '牌桌',
    items: [
      { command: '/who', label: '同桌玩家', autoSubmit: true },
      { command: '/ai', label: '加入電腦', autoSubmit: true },
      { command: '/delbot', label: '請出電腦', autoSubmit: true },
      { command: '/leave', label: '離開牌桌', autoSubmit: true },
    ],
  },
  {
    title: '其他',
    items: [
      { command: '/stat', label: '查詢戰績', autoSubmit: true },
      { command: '/help', label: '指令說明', autoSubmit: true },
      { command: '/beep', label: '切換音效', autoSubmit: true },
      { command: '/quit', label: '登出離開', autoSubmit: true },
    ],
  },
];

export function renderCommandMenu(
  container: HTMLElement,
  onSelect: (item: SlashCommandItem) => void,
): void {
  container.textContent = '';
  for (const group of SLASH_COMMAND_GROUPS) {
    const groupEl = document.createElement('div');
    groupEl.className = 'cmd-group';

    const titleEl = document.createElement('div');
    titleEl.className = 'cmd-group-title';
    titleEl.textContent = group.title;
    groupEl.appendChild(titleEl);

    const gridEl = document.createElement('div');
    gridEl.className = 'cmd-grid';

    for (const item of group.items) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.role = 'menuitem';
      btn.className = item.autoSubmit ? 'cmd-item' : 'cmd-item cmd-item-prefill';

      const codeEl = document.createElement('span');
      codeEl.className = 'cmd-item-code';
      codeEl.textContent = item.command.trim();

      const descEl = document.createElement('span');
      descEl.className = 'cmd-item-desc';
      descEl.textContent = item.label;

      btn.append(codeEl, descEl);
      btn.addEventListener('click', () => onSelect(item));
      gridEl.appendChild(btn);
    }

    groupEl.appendChild(gridEl);
    container.appendChild(groupEl);
  }
}
