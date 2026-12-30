import '@xterm/xterm/css/xterm.css';
import './style.css';
import { Terminal, type ITheme } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { Unicode11Addon } from '@xterm/addon-unicode11';
import {
  computeDownscaleFactor,
  computeFixedGridLayout,
  createFontSizeStabilizer,
  invalidateDomFontMetrics,
  parseScaleQuery,
  viewportSizeKey,
  type ScaleMode,
} from './layout.ts';
import { renderCommandMenu } from './commands.ts';
import { renderMobileKeyPad } from './mobile_keys.ts';
import { copyScreenshotToClipboard, saveScreenshot } from './screenshot.ts';

type CursorStyle = 'block' | 'underline' | 'bar';
type ConnState = 'connecting' | 'connected' | 'disconnected';

interface ClientUIConfig {
  title: string;
  lang: string;
  cols: number;
  rows: number;
  scaleMode: ScaleMode;
  scaleRatio: number;
  fontSize: number;
  minFontSize: number;
  maxFontSize: number;
  fontFamily: string;
  lineHeight: number;
  theme: ITheme;
  cursorStyle: CursorStyle;
  cursorBlink?: boolean;
  wsPath: string;
  closeMessage: string;
  scrollback?: number;
}

const DEFAULT_CONFIG: ClientUIConfig = {
  title: 'QKMJ 網路休閒麻將',
  lang: 'zh-Hant',
  cols: 80,
  rows: 24,
  scaleMode: 'maximize',
  scaleRatio: 0.98,
  fontSize: 16,
  minFontSize: 10,
  maxFontSize: 48,
  fontFamily: "'Sarasa Fixed TC', monospace",
  lineHeight: 1.0,
  theme: {
    background: '#000000',
    foreground: '#e5e5e5',
  },
  cursorStyle: 'block',
  wsPath: '/ws',
  closeMessage: '\r\n連線已關閉。\r\n',
  scrollback: 0,
};

const FONT_LOAD_TIMEOUT_MS = 1500;
const FONT_LOADING_DEBOUNCE_MS = 60;
const PRELOAD_FONT_SAMPLE =
  'W0─│┌┐└┘├┤┬┴┼═║╔╗╚╝╠╣╦╩╬█▉▇★※連往節點歡迎來到網路休閒麻將對話大廳請輸入你的名字萬筒條東南西北中發白';

function readClientConfig(): ClientUIConfig {
  const el = document.getElementById('kittyd-config');
  if (!el || !el.textContent) {
    return DEFAULT_CONFIG;
  }
  try {
    const raw = JSON.parse(el.textContent) as Partial<ClientUIConfig>;
    const cols = typeof raw.cols === 'number' && raw.cols > 0 ? Math.min(Math.round(raw.cols), 500) : 0;
    const rows = typeof raw.rows === 'number' && raw.rows > 0 ? Math.min(Math.round(raw.rows), 500) : 0;
    const fixedGrid = cols > 0 && rows > 0;
    let scaleMode: ScaleMode = fixedGrid ? 'maximize' : 'fit';
    if (fixedGrid && (raw.scaleMode === 'maximize' || raw.scaleMode === 'fixed')) {
      scaleMode = raw.scaleMode;
    }
    const wsPath =
      typeof raw.wsPath === 'string' && raw.wsPath.startsWith('/') && !raw.wsPath.includes('://')
        ? raw.wsPath
        : DEFAULT_CONFIG.wsPath;

    return {
      title: typeof raw.title === 'string' && raw.title.trim() ? raw.title : DEFAULT_CONFIG.title,
      lang: typeof raw.lang === 'string' && raw.lang.trim() ? raw.lang : DEFAULT_CONFIG.lang,
      cols: fixedGrid ? cols : 0,
      rows: fixedGrid ? rows : 0,
      scaleMode,
      scaleRatio: typeof raw.scaleRatio === 'number' && raw.scaleRatio > 0 ? raw.scaleRatio : 1.0,
      fontSize: typeof raw.fontSize === 'number' && raw.fontSize > 0 ? Math.round(raw.fontSize) : DEFAULT_CONFIG.fontSize,
      minFontSize:
        typeof raw.minFontSize === 'number' && raw.minFontSize > 0
          ? Math.round(raw.minFontSize)
          : DEFAULT_CONFIG.minFontSize,
      maxFontSize: typeof raw.maxFontSize === 'number' && raw.maxFontSize > 0 ? Math.round(raw.maxFontSize) : 0,
      fontFamily:
        typeof raw.fontFamily === 'string' && raw.fontFamily.trim() ? raw.fontFamily : DEFAULT_CONFIG.fontFamily,
      lineHeight: typeof raw.lineHeight === 'number' && raw.lineHeight > 0 ? raw.lineHeight : DEFAULT_CONFIG.lineHeight,
      theme: {
        ...DEFAULT_CONFIG.theme,
        ...(raw.theme && typeof raw.theme === 'object' ? raw.theme : {}),
      },
      cursorStyle:
        raw.cursorStyle === 'underline' || raw.cursorStyle === 'bar' ? raw.cursorStyle : DEFAULT_CONFIG.cursorStyle,
      cursorBlink: typeof raw.cursorBlink === 'boolean' ? raw.cursorBlink : undefined,
      wsPath,
      closeMessage:
        typeof raw.closeMessage === 'string' && raw.closeMessage !== ''
          ? raw.closeMessage
          : DEFAULT_CONFIG.closeMessage,
      scrollback: typeof raw.scrollback === 'number' && raw.scrollback >= 0 ? Math.round(raw.scrollback) : undefined,
    };
  } catch {
    return DEFAULT_CONFIG;
  }
}

async function waitForFonts(fontSize: number, timeoutMs: number): Promise<void> {
  if (!('fonts' in document)) {
    return;
  }
  const loadPromise = Promise.allSettled([
    document.fonts.load(`400 ${fontSize}px "Sarasa Fixed TC"`, PRELOAD_FONT_SAMPLE),
    document.fonts.load(`700 ${fontSize}px "Sarasa Fixed TC"`, PRELOAD_FONT_SAMPLE),
    document.fonts.ready,
  ]);
  await Promise.race([
    loadPromise,
    new Promise<void>((resolve) => {
      window.setTimeout(resolve, timeoutMs);
    }),
  ]);
}

function getStageViewportSize(stage: HTMLElement): { width: number; height: number } {
  const vv = window.visualViewport;
  const stageRect = stage.getBoundingClientRect();
  const width = vv ? Math.min(stageRect.width, vv.width) : stageRect.width;
  const height = stageRect.height;
  return { width: Math.max(1, width), height: Math.max(1, height) };
}

function measureScreenSize(termElem: HTMLElement): { width: number; height: number } {
  const screen = termElem.querySelector<HTMLElement>('.xterm-screen');
  if (screen && screen.offsetWidth > 0 && screen.offsetHeight > 0) {
    return { width: screen.offsetWidth, height: screen.offsetHeight };
  }
  return { width: termElem.offsetWidth, height: termElem.offsetHeight };
}

function createToastController(el: HTMLElement | null): (msg: string, kind?: 'info' | 'success' | 'error') => void {
  let timer = 0;
  return (msg: string, kind: 'info' | 'success' | 'error' = 'info'): void => {
    if (!el) {
      return;
    }
    el.textContent = msg;
    el.className = kind === 'info' ? 'toast' : `toast toast-${kind}`;
    el.hidden = false;
    window.clearTimeout(timer);
    timer = window.setTimeout(() => {
      el.hidden = true;
    }, 2600);
  };
}

function updateStatusUI(
  statusEl: HTMLElement | null,
  labelEl: HTMLElement | null,
  reconnectBtn: HTMLButtonElement | null,
  state: ConnState,
): void {
  const labels: Record<ConnState, string> = {
    connecting: '連線中',
    connected: '已連線',
    disconnected: '已斷線',
  };
  if (statusEl) {
    statusEl.className = `conn-status status-${state}`;
  }
  if (labelEl) {
    labelEl.textContent = labels[state];
  }
  if (reconnectBtn) {
    reconnectBtn.hidden = state !== 'disconnected';
  }
}

async function startTerminal(): Promise<void> {
  const stage = document.getElementById('stage');
  const wrap = document.getElementById('terminal-wrap');
  const elem = document.getElementById('terminal');
  if (!stage || !wrap || !elem) {
    return;
  }

  const connStatusEl = document.getElementById('conn-status');
  const connLabelEl = document.getElementById('conn-label');
  const reconnectBtn = document.getElementById('btn-reconnect') as HTMLButtonElement | null;
  const cmdBtn = document.getElementById('btn-commands') as HTMLButtonElement | null;
  const cmdPopover = document.getElementById('cmd-popover');
  const copyShotBtn = document.getElementById('btn-copy-shot') as HTMLButtonElement | null;
  const saveShotBtn = document.getElementById('btn-save-shot') as HTMLButtonElement | null;
  const fsBtn = document.getElementById('btn-fullscreen') as HTMLButtonElement | null;
  const fsEnterIcon = document.getElementById('icon-fs-enter');
  const fsExitIcon = document.getElementById('icon-fs-exit');
  const footerToggleBtn = document.getElementById('btn-footer-toggle') as HTMLButtonElement | null;
  const footerToggleLabel = document.getElementById('footer-toggle-label');
  const mobileKeysPanel = document.getElementById('mobile-keys-panel');
  const toast = createToastController(document.getElementById('toast'));

  const cfg = readClientConfig();
  document.title = cfg.title;
  document.documentElement.lang = cfg.lang;
  if (cfg.theme.background) {
    document.documentElement.style.backgroundColor = cfg.theme.background;
    document.body.style.backgroundColor = cfg.theme.background;
  }

  const fixedGrid = cfg.cols > 0 && cfg.rows > 0;
  document.body.classList.toggle('mode-fixed', fixedGrid);
  document.body.classList.toggle('mode-fit', !fixedGrid);
  document.body.classList.toggle('no-scrollback', fixedGrid && cfg.scrollback === 0);

  await waitForFonts(cfg.fontSize, FONT_LOAD_TIMEOUT_MS);

  const termOptions: ConstructorParameters<typeof Terminal>[0] = {
    fontFamily: cfg.fontFamily,
    fontSize: cfg.fontSize,
    lineHeight: cfg.lineHeight,
    customGlyphs: true,
    rescaleOverlappingGlyphs: true,
    allowProposedApi: true,
    cursorStyle: cfg.cursorStyle,
    theme: cfg.theme,
  };
  if (fixedGrid) {
    termOptions.cols = cfg.cols;
    termOptions.rows = cfg.rows;
  }
  if (cfg.cursorBlink !== undefined) {
    termOptions.cursorBlink = cfg.cursorBlink;
  }
  if (cfg.scrollback !== undefined) {
    termOptions.scrollback = cfg.scrollback;
  }

  const term = new Terminal(termOptions);
  let fitAddon: FitAddon | null = null;
  if (!fixedGrid) {
    fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
  }
  const unicode11Addon = new Unicode11Addon();
  term.loadAddon(unicode11Addon);
  term.unicode.activeVersion = '11';

  term.open(elem);

  const queryScale = parseScaleQuery(window.location.search);
  let cellWidthPerPx = 0.5;
  let cellHeightPerPx = cfg.lineHeight;
  const fontSizeStabilizer = createFontSizeStabilizer();

  const updateMeasuredCellRatios = (): void => {
    if (!fixedGrid) {
      return;
    }
    const currentFs = term.options.fontSize ?? cfg.fontSize;
    if (currentFs <= 0) {
      return;
    }
    const { width, height } = measureScreenSize(elem);
    if (width > 0 && height > 0) {
      const measuredW = width / (cfg.cols * currentFs);
      const measuredH = height / (cfg.rows * currentFs);
      if (measuredW > 0.25 && measuredW < 1.2) {
        cellWidthPerPx = measuredW;
      }
      if (measuredH > 0.5 && measuredH < 2.5) {
        cellHeightPerPx = measuredH;
      }
    }
  };

  let layoutFrame = 0;
  const scheduleLayout = (): void => {
    if (layoutFrame !== 0) {
      return;
    }
    layoutFrame = window.requestAnimationFrame(() => {
      layoutFrame = 0;
      applyLayout();
    });
  };

  const applyLayout = (): void => {
    if (!fixedGrid) {
      fitAddon?.fit();
      return;
    }
    updateMeasuredCellRatios();
    const { width: vw, height: vh } = getStageViewportSize(stage);
    const currentFs = term.options.fontSize ?? cfg.fontSize;
    const plan = computeFixedGridLayout({
      viewportWidth: vw,
      viewportHeight: vh,
      cols: cfg.cols,
      rows: cfg.rows,
      scaleMode: cfg.scaleMode,
      scaleRatio: cfg.scaleRatio,
      queryScale,
      baseFontSize: cfg.fontSize,
      minFontSize: cfg.minFontSize,
      maxFontSize: cfg.maxFontSize,
      cellWidthPerPx,
      cellHeightPerPx,
    });

    const decision = fontSizeStabilizer.step(viewportSizeKey(vw, vh), currentFs, plan.fontSize);
    const fontSizeChanged = currentFs !== decision.fontSize;
    if (fontSizeChanged) {
      term.options.fontSize = decision.fontSize;
      term.refresh(0, Math.max(0, term.rows - 1));
    }

    const { width: actualW, height: actualH } = measureScreenSize(elem);
    const fillMultiplier =
      cfg.scaleMode === 'maximize'
        ? Math.min(1.0, Math.max(0.1, cfg.scaleRatio * (queryScale ?? 1.0)))
        : 1.0;
    const boundW = Math.min(vw, vw * fillMultiplier);
    const boundH = Math.min(vh, vh * fillMultiplier);
    const measuredScale =
      actualW > 0 && actualH > 0
        ? computeDownscaleFactor(boundW, boundH, actualW, actualH)
        : plan.cssScale;
    const finalScale = Math.min(
      1,
      decision.shouldReschedule ? Math.min(plan.cssScale, measuredScale) : measuredScale,
    );

    wrap.style.transform = finalScale < 0.999 ? `scale(${finalScale.toFixed(6)})` : '';

    if (decision.shouldReschedule) {
      scheduleLayout();
    }
  };

  applyLayout();
  term.focus();

  let fontRefreshTimer = 0;
  if ('fonts' in document) {
    document.fonts.addEventListener('loadingdone', (event: Event) => {
      const loadEvent = event as FontFaceSetLoadEvent;
      if (Array.isArray(loadEvent.fontfaces) && loadEvent.fontfaces.length === 0) {
        return;
      }
      window.clearTimeout(fontRefreshTimer);
      fontRefreshTimer = window.setTimeout(() => {
        fontRefreshTimer = 0;
        invalidateDomFontMetrics(term, cfg.fontFamily);
        fontSizeStabilizer.reset();
        scheduleLayout();
      }, FONT_LOADING_DEBOUNCE_MS);
    });
  }

  // WebSocket lifecycle (manual reconnect only, no auto-reconnect loop).
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const wsUrl = `${protocol}//${window.location.host}${cfg.wsPath}`;
  const encoder = new TextEncoder();
  let socket: WebSocket | null = null;

  const sendRaw = (data: string): boolean => {
    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(encoder.encode(data));
      return true;
    }
    toast('目前尚未連線', 'error');
    return false;
  };

  const sendResize = (rows: number, cols: number): void => {
    if (socket && socket.readyState === WebSocket.OPEN && rows > 0 && cols > 0) {
      socket.send(JSON.stringify({ type: 'resize', rows, cols }));
    }
  };

  const connect = (resetTerminal: boolean): void => {
    if (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING)) {
      return;
    }
    if (resetTerminal) {
      term.reset();
    }
    updateStatusUI(connStatusEl, connLabelEl, reconnectBtn, 'connecting');
    const ws = new WebSocket(wsUrl);
    ws.binaryType = 'arraybuffer';
    socket = ws;

    ws.onopen = () => {
      if (socket !== ws) {
        return;
      }
      updateStatusUI(connStatusEl, connLabelEl, reconnectBtn, 'connected');
      applyLayout();
      if (fixedGrid) {
        sendResize(cfg.rows, cfg.cols);
      } else {
        sendResize(term.rows, term.cols);
      }
      term.focus();
    };

    ws.onmessage = (event: MessageEvent) => {
      if (socket !== ws) {
        return;
      }
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data));
      } else if (typeof event.data === 'string') {
        term.write(event.data);
      }
    };

    ws.onclose = () => {
      if (socket !== ws) {
        return;
      }
      socket = null;
      updateStatusUI(connStatusEl, connLabelEl, reconnectBtn, 'disconnected');
      term.write(cfg.closeMessage);
    };
  };

  reconnectBtn?.addEventListener('click', () => {
    connect(true);
  });

  term.onData((data: string) => {
    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(encoder.encode(data));
    }
  });

  if (!fixedGrid) {
    term.onResize(({ rows, cols }) => {
      sendResize(rows, cols);
    });
  }

  // Slash command popover
  const positionCmdPopover = (): void => {
    if (!cmdPopover || !cmdBtn || cmdPopover.hidden) {
      return;
    }
    const margin = 8;
    const btnRect = cmdBtn.getBoundingClientRect();
    const menuRect = cmdPopover.getBoundingClientRect();
    const vw = window.visualViewport?.width ?? window.innerWidth;
    const vh = window.visualViewport?.height ?? window.innerHeight;
    const top = Math.round(btnRect.bottom + 6);
    const maxLeft = Math.max(margin, vw - menuRect.width - margin);
    const left = Math.round(Math.min(Math.max(margin, btnRect.left), maxLeft));
    const maxHeight = Math.max(120, Math.floor(vh - top - margin));
    cmdPopover.style.top = `${top}px`;
    cmdPopover.style.left = `${left}px`;
    cmdPopover.style.maxHeight = `${Math.min(460, maxHeight)}px`;
  };

  const setCmdMenuOpen = (open: boolean): void => {
    if (!cmdPopover || !cmdBtn) {
      return;
    }
    cmdPopover.hidden = !open;
    cmdBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
    if (open) {
      positionCmdPopover();
    }
  };

  if (cmdPopover && cmdBtn) {
    renderCommandMenu(cmdPopover, (item) => {
      setCmdMenuOpen(false);
      const payload = item.autoSubmit ? `${item.command}\r` : item.command;
      if (sendRaw(payload)) {
        term.focus();
      }
    });
    cmdBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      setCmdMenuOpen(Boolean(cmdPopover.hidden));
    });
    document.addEventListener('click', (e) => {
      if (!cmdPopover.hidden && !cmdPopover.contains(e.target as Node) && e.target !== cmdBtn) {
        setCmdMenuOpen(false);
      }
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && !cmdPopover.hidden) {
        setCmdMenuOpen(false);
        term.focus();
      }
    });
  }

  // Screenshot buttons
  copyShotBtn?.addEventListener('click', async () => {
    try {
      await copyScreenshotToClipboard(term, cfg.theme, cfg.fontFamily);
      toast('已複製截圖到剪貼簿', 'success');
    } catch (err) {
      const msg = err instanceof Error ? err.message : '複製截圖失敗';
      toast(msg, 'error');
    }
    term.focus();
  });

  saveShotBtn?.addEventListener('click', async () => {
    try {
      const mode = await saveScreenshot(term, cfg.theme, cfg.fontFamily);
      toast(mode === 'shared' ? '已開啟分享／存相簿' : '已下載截圖 PNG', 'success');
    } catch (err) {
      const msg = err instanceof Error ? err.message : '下載截圖失敗';
      toast(msg, 'error');
    }
    term.focus();
  });

  // Fullscreen toggle (hide gracefully when unsupported)
  const canFullscreen = Boolean(document.fullscreenEnabled && document.documentElement.requestFullscreen);
  if (!canFullscreen && fsBtn) {
    fsBtn.hidden = true;
  } else if (fsBtn) {
    const syncFullscreenIcon = (): void => {
      const isFS = Boolean(document.fullscreenElement);
      if (fsEnterIcon) {
        fsEnterIcon.toggleAttribute('hidden', isFS);
      }
      if (fsExitIcon) {
        fsExitIcon.toggleAttribute('hidden', !isFS);
      }
      fsBtn.title = isFS ? '退出全螢幕' : '切換全螢幕';
      scheduleLayout();
    };
    fsBtn.addEventListener('click', async () => {
      try {
        if (document.fullscreenElement) {
          await document.exitFullscreen();
        } else {
          await document.documentElement.requestFullscreen();
        }
      } catch {
        toast('無法切換全螢幕', 'error');
      }
      term.focus();
    });
    document.addEventListener('fullscreenchange', syncFullscreenIcon);
  }

  // Mobile/tablet collapsible footer keypad
  if (mobileKeysPanel) {
    renderMobileKeyPad(mobileKeysPanel, (data) => {
      sendRaw(data);
    });
  }
  if (footerToggleBtn && mobileKeysPanel) {
    footerToggleBtn.addEventListener('click', () => {
      const nextCollapsed = !mobileKeysPanel.hidden;
      mobileKeysPanel.hidden = nextCollapsed;
      footerToggleBtn.setAttribute('aria-expanded', nextCollapsed ? 'false' : 'true');
      if (footerToggleLabel) {
        footerToggleLabel.textContent = nextCollapsed ? '展開按鍵' : '收合按鍵';
      }
      scheduleLayout();
    });
  }

  const handleViewportChange = (): void => {
    scheduleLayout();
    positionCmdPopover();
  };

  const resizeObserver = new ResizeObserver(() => {
    handleViewportChange();
  });
  resizeObserver.observe(stage);
  window.addEventListener('resize', handleViewportChange);
  window.addEventListener('orientationchange', handleViewportChange);
  window.visualViewport?.addEventListener('resize', handleViewportChange);

  connect(false);
}

void startTerminal();
