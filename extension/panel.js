var SiftyPanel = (() => {
  const FONT = "'IBM Plex Sans',system-ui,-apple-system,'Segoe UI',sans-serif";
  const MONO = "'IBM Plex Mono',ui-monospace,monospace";
  const SHEET_WIDTH = 768;
  const CSS = `
    *,*::before,*::after{box-sizing:border-box}
    .sp{position:fixed;top:var(--t,16px);right:var(--r,16px);width:360px;max-height:min(680px,calc(100vh - 32px));display:flex;flex-direction:column;padding-bottom:20px;overflow:hidden;background:#26262b;color:#f4f4f5;border-radius:14px;font:500 14px/20px ${FONT};-webkit-font-smoothing:antialiased}
    .sp button{font:inherit;color:inherit;border:0;padding:0;background:none;cursor:pointer}
    .sp-head{flex:none;display:flex;align-items:center;gap:8px;height:56px;padding:0 8px 0 10px;cursor:grab;user-select:none;touch-action:none}
    .grip{width:20px;height:20px;color:#a1a1aa;flex:none}
    .grip svg{width:20px;height:20px;display:block}
    .brand{display:flex;align-items:center;gap:10px}
    .brand .mark{height:18px;width:auto;display:block}
    .word{font:600 15px/18px ${FONT};letter-spacing:.14em;background:linear-gradient(90deg,#b2b04f,#3db328 30%,#22aa6e 55%,#258f99 78%,#3a95d0);-webkit-background-clip:text;background-clip:text;color:transparent}
    :host([data-brand]) .word{font:400 28.8px/18px 'Sifty Tiny5',ui-monospace,monospace;letter-spacing:0;padding-top:2px}
    .ib{width:40px;height:40px;border-radius:8px;display:flex;align-items:center;justify-content:center;color:#a1a1aa;flex:none}
    .ib:hover{background:#303035;color:#f4f4f5}
    .ib svg{width:20px;height:20px}
    .ib.first{margin-left:auto}
    .sp-body{overflow:auto;padding:4px 20px 0;overscroll-behavior:contain}
    .vt{margin:0;font:600 17px/24px ${FONT};color:#f4f4f5}
    .vc{margin:2px 0 0;font:400 12px/16px ${FONT};color:#a1a1aa}
    .btn{display:inline-flex;align-items:center;gap:6px;margin-top:12px;padding:8px 14px;min-height:36px;border-radius:8px;background:#3a3a40;color:#f4f4f5;font:500 14px/20px ${FONT};text-decoration:none}
    .btn:hover{background:#303035}
    .status{display:flex;align-items:baseline;gap:8px;margin-top:8px;padding:8px 10px;border-radius:8px;background:#3a3a40;color:#f4f4f5}
    .dot{flex:none;width:7px;height:7px;border-radius:50%;background:#3db328}
    .busy .dot{animation:pulse 1.2s infinite}
    .done{background:#2d4a2a;color:#a6e39b}
    .warn{color:#e6c661}.warn .dot{background:#e6c661}
    .error{color:#f2a46b}.error .dot{background:#f2a46b}
    @keyframes pulse{0%,100%{opacity:1}50%{opacity:.3}}
    .msg{display:grid;grid-template-columns:18px minmax(0,1fr);column-gap:8px;margin:14px 0;color:#8fc6e3}
    .msg svg{width:18px;height:18px;margin-top:1px}
    .msg .t{font:600 14px/20px ${FONT}}
    .grp{margin-top:24px}
    .cap{display:flex;align-items:baseline;gap:6px;margin:0 0 12px;font:400 12px/16px ${FONT};color:#a1a1aa}
    .cap .n{font:500 12px/16px ${MONO};color:#a1a1aa}
    .rows{list-style:none;margin:0;padding:0;display:grid;gap:12px}
    .rows li{display:grid;gap:2px}
    .rows .l{font:500 14px/20px ${FONT};color:#f4f4f5}
    .rows .s{font:400 12px/16px ${FONT};color:#a1a1aa}
    .rows .y{font:400 12px/16px ${FONT};color:#e6c661}
    .bar{position:fixed;top:var(--t,16px);right:var(--r,16px);display:flex;align-items:center;gap:6px;height:40px;padding:0 2px 0 6px;background:#26262b;color:#f4f4f5;border-radius:8px;font:500 14px/20px ${FONT};-webkit-font-smoothing:antialiased}
    .bar .grip{cursor:grab;touch-action:none}
    .bar .open{display:flex;align-items:center;gap:10px;height:40px;padding:0 4px 0 2px;border:0;background:none;color:inherit;font:inherit;cursor:pointer;border-radius:8px}
    .bar .open:hover{background:#303035}
    .bar .mark{height:14px;width:auto;display:block}
    .bar .cnt{font:500 12px/16px ${MONO}}
    .bar .cnt.cf{color:#a1a1aa}
    .bar .cnt.cy{color:#e6c661}
    .bar .chev{width:20px;height:20px;color:#a1a1aa}
    @media (max-width:767px){
      .sp{top:auto;bottom:8px;left:8px;right:8px;width:auto;max-height:52vh}
      .bar{top:var(--t,8px);right:var(--r,8px)}
    }
    @media (prefers-reduced-motion:reduce){.busy .dot{animation:none}}
  `;
  const TAG_CSS = `.tag{display:inline-flex;align-items:center;margin-left:8px;padding:2px 7px;border-radius:7px;background:#26262b;color:#f4f4f5;font:600 12px/16px ${FONT};vertical-align:1px;white-space:nowrap;-webkit-font-smoothing:antialiased}.you{color:#e6c661}`;
  const TONES = { filled: '#3db328', left: '#6b5300' };
  const ICONS = {
    grip: [7, 13].flatMap((cx) => [5, 10, 15].map((cy) => ['circle', { cx, cy, r: 1.5, fill: 'currentColor' }])),
    fold: [['path', { d: 'M5 10h10', stroke: 'currentColor', 'stroke-width': 1.8, 'stroke-linecap': 'round', fill: 'none' }]],
    close: [['path', { d: 'M6 6l8 8M14 6l-8 8', stroke: 'currentColor', 'stroke-width': 1.8, 'stroke-linecap': 'round', fill: 'none' }]],
    chev: [['path', { d: 'M6 8l4 4 4-4', stroke: 'currentColor', 'stroke-width': 1.8, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', fill: 'none' }]],
    info: [['circle', { cx: 10, cy: 10, r: 7.25, stroke: 'currentColor', 'stroke-width': 1.5, fill: 'none' }], ['path', { d: 'M10 9v5', stroke: 'currentColor', 'stroke-width': 1.6, 'stroke-linecap': 'round' }], ['circle', { cx: 10, cy: 6.4, r: 1, fill: 'currentColor' }]],
  };
  const CELLS = [[11,0,3,'#abac48'],[19,0,5,'#738f2d'],[28,0,5,'#3db328'],[37,0,6,'#24ab3e'],[45,0,8,'#23986a'],[54,0,7,'#23858f'],[64,0,6,'#2675a9'],[74,0,4,'#255c98'],[83,0,4,'#203472'],[93,0,2,'#1b1f4c'],
    [2,10,3,'#7c7441'],[11,10,3,'#b2b04f'],[19,10,5,'#718b2f'],[28,10,5,'#3ead27'],[37,10,6,'#24a93f'],[45,10,8,'#21986a'],[54,10,7,'#258f99'],
    [11,20,3,'#b0ae4a'],[19,20,5,'#718e2e'],[28,20,5,'#3db126'],[37,20,6,'#22aa3e'],[45,20,8,'#209668'],[54,20,7,'#238994'],[64,20,6,'#267bb1'],[74,20,4,'#255a9a'],[83,20,4,'#203374'],
    [37,30,6,'#1d9c37'],[45,30,8,'#1a8c5f'],[54,30,7,'#20828d'],[64,30,6,'#2375ab'],[74,30,4,'#225593'],[83,30,4,'#1e3172'],[93,30,2,'#1b1f4f'],
    [2,40,3,'#7b7240'],[11,40,3,'#9d9e43'],[19,40,5,'#6d8a28'],[28,40,5,'#35a01f'],[37,40,6,'#1d9c35'],[45,40,8,'#1c8c5f'],[54,40,7,'#1e848c'],[64,40,6,'#2171a8'],[74,40,4,'#1f558e'],[83,40,4,'#1d316f']];
  const logo = () => {
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('viewBox', '0 0 97 47');
    for (const [x, y, w, fill] of CELLS) {
      const r = document.createElementNS(ns, 'rect');
      for (const [k, v] of Object.entries({ x, y, width: w, height: 7, rx: 0.6, fill })) r.setAttribute(k, v);
      svg.appendChild(r);
    }
    return svg;
  };
  const SOURCES = { my_data: 'My data', qa: 'Questions & Answers', drafted: 'Drafted', user: 'Your answer', files: 'Profile › Files', ticked: 'ticked on Submit', page: 'Already on the page' };
  const short = (s) => (s.length > 90 ? s.slice(0, 88).trimEnd() + '…' : s);
  const listed = (e) => SiftyFill.DOING.has(e.action) || e.action === 'kept';
  const clamp = (v, low, high) => Math.max(low, Math.min(v, high));

  const icon = (name, cls) => {
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    for (const [k, v] of Object.entries({ viewBox: '0 0 20 20', 'aria-hidden': 'true', focusable: 'false', class: cls || '' })) svg.setAttribute(k, v);
    for (const [tag, attrs] of ICONS[name]) {
      const part = document.createElementNS(ns, tag);
      for (const [k, v] of Object.entries(attrs)) part.setAttribute(k, v);
      svg.appendChild(part);
    }
    return svg;
  };

  const create = (onClose) => {
    const host = document.createElement('div');
    host.style.cssText = 'all:initial;position:fixed;top:0;left:0;z-index:2147483647';
    const root = host.attachShadow({ mode: 'closed' });
    const style = document.createElement('style');
    style.textContent = CSS;
    root.appendChild(style);
    document.documentElement.appendChild(host);
    const loadBrandFont = async () => {
      if (!window.siftyBrandFont) {
        const res = await chrome.runtime.sendMessage({ kind: 'font' });
        const face = new FontFace('Sifty Tiny5', Uint8Array.from(atob(res.data), (c) => c.charCodeAt(0)));
        document.fonts.add(await face.load());
        window.siftyBrandFont = true;
      }
      host.setAttribute('data-brand', '');
    };
    loadBrandFont().catch(() => {});
    const marks = [];
    let model = null;
    let view = null;
    let body = null;
    let folded = false;
    let placed = false;
    let spacer = null;
    let gone = false;

    const el = (tag, text, parent, cls) => {
      const e = document.createElement(tag);
      if (text) e.textContent = text;
      if (cls) e.className = cls;
      if (parent) parent.appendChild(e);
      return e;
    };

    const sheeted = () => !folded && window.innerWidth < SHEET_WIDTH;

    const put = (right, top) => {
      const r = view.getBoundingClientRect();
      host.style.setProperty('--r', clamp(right, 0, window.innerWidth - r.width) + 'px');
      host.style.setProperty('--t', clamp(top, 0, window.innerHeight - r.height) + 'px');
      placed = true;
    };

    const drag = (handle) => {
      handle.addEventListener('pointerdown', (down) => {
        if (down.button !== 0 || down.target.closest('button') || sheeted()) return;
        const r = view.getBoundingClientRect();
        const from = { x: down.clientX, y: down.clientY, right: window.innerWidth - r.right, top: r.top };
        const move = (m) => put(from.right - (m.clientX - from.x), from.top + (m.clientY - from.y));
        const up = () => {
          window.removeEventListener('pointermove', move);
          window.removeEventListener('pointerup', up);
        };
        window.addEventListener('pointermove', move);
        window.addEventListener('pointerup', up);
        down.preventDefault();
      });
    };

    const room = () => {
      const need = !gone && sheeted();
      if (need && !spacer) {
        spacer = el('div', '', document.body);
        spacer.setAttribute('data-sifty', 'room');
        spacer.style.cssText = 'height:calc(52vh + 16px);pointer-events:none';
      } else if (!need && spacer) {
        spacer.remove();
        spacer = null;
      }
    };

    const settle = () => {
      room();
      if (placed && !sheeted()) {
        const r = view.getBoundingClientRect();
        put(window.innerWidth - r.right, r.top);
      }
    };

    const section = (title, items, detailClass) => {
      if (!items.length) return;
      const s = el('section', '', body, 'grp');
      s.setAttribute('aria-label', title);
      const cap = el('h3', title, s, 'cap');
      el('span', String(items.length), cap, 'n');
      const ul = el('ul', '', s, 'rows');
      for (const [label, detail] of items) {
        const li = el('li', '', ul);
        el('span', short(label), li, 'l');
        if (detail) el('span', detail, li, detailClass);
      }
    };

    const iconButton = (name, title, label, cls, onClick) => {
      const b = el('button', '', null, cls);
      b.setAttribute('type', 'button');
      b.setAttribute('aria-label', label);
      b.setAttribute('title', title);
      b.appendChild(icon(name));
      b.addEventListener('click', onClick);
      return b;
    };

    const grip = (parent) => {
      const g = el('span', '', parent, 'grip');
      g.setAttribute('title', 'Drag to move');
      g.appendChild(icon('grip'));
      return g;
    };

    const logoMark = () => {
      const m = logo();
      m.setAttribute('class', 'mark');
      return m;
    };

    const panel = (m) => {
      const box = el('aside', '', null, 'sp');
      box.setAttribute('role', 'dialog');
      box.setAttribute('aria-label', 'Sifty');
      box.setAttribute('aria-modal', 'false');
      const head = el('div', '', box, 'sp-head');
      grip(head);
      const brand = el('span', '', head, 'brand');
      brand.setAttribute('aria-label', 'Sifty');
      brand.appendChild(logoMark());
      el('span', 'SIFTY', brand, 'word');
      head.append(iconButton('fold', 'Fold', 'Fold to a bar', 'ib first', () => fold(true)), iconButton('close', 'Close', 'Close', 'ib', () => close()));
      drag(head);
      body = el('div', '', box, 'sp-body');
      if (m.status) {
        const s = el('div', '', body, 'status ' + m.tone);
        el('span', '', s, 'dot');
        el('span', m.status, s);
      }
      const note = (text) => {
        const p = el('p', '', body, 'msg');
        p.setAttribute('role', 'status');
        p.appendChild(icon('info'));
        el('span', text, p, 't');
      };
      if (m.linked) {
        note('Linked to ' + [m.vacancy.title, m.vacancy.company].join(' · '));
      } else if (m.vacancy) {
        el('h2', m.vacancy.title, body, 'vt');
        el('p', [m.vacancy.company, m.vacancy.list].filter(Boolean).join(' · '), body, 'vc');
      } else if (m.unmatched) {
        note('This page is not linked to a vacancy in Sifty');
      }
      if (m.open) {
        const a = el('a', m.linked ? 'Continue in Sifty ↗' : m.unmatched ? 'Find in Sifty ↗' : 'Open in Sifty ↗', body, 'btn');
        a.href = SiftyPages.siftyLink(m.open, m.vacancy, m.unmatched ? m.company : '', m.linked);
        a.target = '_blank';
        a.rel = 'noopener';
      }
      section('For you', m.entries.filter((e) => !listed(e) && e.action !== 'pending').map((e) => [e.label, e.reason]), 'y');
      section('Filled', m.entries.filter(listed).map((e) => [e.label, SOURCES[e.source] || e.source]), 's');
      return box;
    };

    const bar = (m) => {
      const box = el('div', '', null, 'bar');
      box.setAttribute('role', 'group');
      box.setAttribute('aria-label', 'Sifty, folded');
      drag(grip(box));
      const you = m.entries.filter((e) => !listed(e) && e.action !== 'pending').length;
      const filled = m.entries.filter(listed).length;
      const open = el('button', '', box, 'open');
      open.setAttribute('type', 'button');
      open.setAttribute('aria-label', 'Open the Sifty panel: ' + you + ' for you, ' + filled + ' filled');
      open.append(logoMark(), el('span', you + ' for you', null, 'cnt cy'), el('span', filled + ' filled', null, 'cnt cf'), icon('chev', 'chev'));
      open.addEventListener('click', () => fold(false));
      return box;
    };

    const render = (m) => {
      if (gone) return;
      model = m;
      const scrolled = body ? body.scrollTop : 0;
      if (view) view.remove();
      body = null;
      view = folded ? bar(m) : panel(m);
      root.appendChild(view);
      if (body) body.scrollTop = scrolled;
      settle();
    };

    const fold = (on) => {
      folded = on;
      render(model);
    };

    const CONTROLS = ['INPUT', 'SELECT', 'TEXTAREA', 'BUTTON'];
    const holdsControl = (n) => CONTROLS.includes(n.tagName) || [...n.children].some(holdsControl);
    const textParent = (n) => {
      for (const c of [...n.childNodes].reverse()) {
        if (c.nodeType === 3) {
          if (c.nodeValue.trim()) return n;
        } else if (c.nodeType === 1 && c.getAttribute('data-sifty') !== 'tag' && !holdsControl(c)) {
          const found = textParent(c);
          if (found) return found;
        }
      }
      return null;
    };
    const lines = new Map();
    const lineOf = (caption) => {
      if (!lines.has(caption)) {
        let line = textParent(caption) || caption;
        while (line !== caption && /^(inline|contents)/.test(window.getComputedStyle(line).display)) line = line.parentElement;
        lines.set(caption, line);
      }
      return lines.get(caption);
    };

    const tagOn = (caption) => {
      const line = lineOf(caption);
      const tag = el('span', '');
      tag.setAttribute('data-sifty', 'tag');
      tag.style.cssText = 'all:initial;display:inline';
      const shadow = tag.attachShadow({ mode: 'closed' });
      el('style', TAG_CSS, shadow);
      const display = line.style.display;
      if (['none', 'normal', '', '""'].includes(window.getComputedStyle(line, '::after').content)) line.appendChild(tag);
      else {
        line.style.display = 'inline-block';
        line.after(tag);
      }
      return { host: tag, label: el('span', '', shadow), restore: () => { line.style.display = display; } };
    };

    const mark = (target, caption, text, tone) => {
      let m = marks.find((x) => x.target === target);
      if (!m) {
        m = { target, outline: [target.style.outline, target.style.outlineOffset], ...(caption ? tagOn(caption) : {}) };
        marks.push(m);
      }
      target.style.outline = '2px solid ' + TONES[tone];
      target.style.outlineOffset = '2px';
      if (m.label) {
        m.label.textContent = text;
        m.label.className = tone === 'left' ? 'tag you' : 'tag';
      }
    };

    const close = () => {
      gone = true;
      window.removeEventListener('resize', settle);
      for (const m of [...marks].reverse()) {
        [m.target.style.outline, m.target.style.outlineOffset] = m.outline;
        if (m.host) {
          m.host.remove();
          m.restore();
        }
      }
      room();
      host.remove();
      onClose();
    };

    window.addEventListener('resize', settle);
    return { render, mark, close };
  };

  return { create, logo };
})();
