var SiftyPanel = (() => {
  const FONT = "'IBM Plex Sans',system-ui,-apple-system,'Segoe UI',sans-serif";
  const CSS = `
    .box{position:fixed;top:16px;right:16px;width:340px;max-height:calc(100vh - 32px);overflow:auto;box-sizing:border-box;padding:14px 16px 16px;background:#17171a;color:#ececee;font:13px/1.45 ${FONT};-webkit-font-smoothing:antialiased;border:1px solid #2b2b2f;border-radius:14px;box-shadow:0 16px 40px rgba(0,0,0,.35)}
    .head{display:flex;align-items:center;gap:8px}
    .head svg{height:16px;width:auto;display:block}
    .name{font-weight:600;font-size:14px;letter-spacing:.01em}
    .x{all:unset;box-sizing:border-box;margin-left:auto;width:24px;height:24px;border-radius:999px;display:flex;align-items:center;justify-content:center;font:16px/1 ${FONT};color:#a3a3aa;cursor:pointer}
    .x:hover{background:#2b2b2f;color:#ececee}
    .title{margin-top:12px;font-weight:600;font-size:14px;color:#ececee}
    .company{font-size:12px;color:#a3a3aa}
    .status{display:flex;align-items:baseline;gap:8px;margin-top:12px;padding:8px 10px;border-radius:8px;background:#222225;color:#ececee}
    .dot{flex:none;width:7px;height:7px;border-radius:50%;background:#3db328}
    .busy .dot{animation:pulse 1.2s infinite}
    .done{background:#1f3a1b;color:#a6e39b}
    .warn{background:#3a2e12;color:#f5c46b}.warn .dot{background:#f5b544}
    .error{background:#3a1f1c;color:#f08a76}.error .dot{background:#f08a76}
    @keyframes pulse{0%,100%{opacity:1}50%{opacity:.3}}
    @media (prefers-reduced-motion:reduce){.busy .dot{animation:none}}
    .h{display:flex;align-items:center;gap:6px;margin:16px 0 6px}
    .h b{font-size:11px;font-weight:600;text-transform:uppercase;letter-spacing:.06em;color:#85858c}
    .h i{font-style:normal;font-size:11px;padding:0 6px;border-radius:999px;background:#222225;color:#a3a3aa;font-variant-numeric:tabular-nums}
    ul{list-style:none;margin:0;padding:0}
    li{display:flex;flex-wrap:wrap;align-items:baseline;gap:2px 6px;padding:6px 0;border-top:1px solid #222225;color:#ececee}
    li:first-child{border-top:0}
    .chip{display:inline-block;padding:1px 6px;border-radius:6px;background:#222225;color:#a3a3aa;font-size:11px;white-space:nowrap}
    .why{flex-basis:100%;font-size:12px;color:#f5c46b}
    .open{display:block;margin-top:16px;padding:9px 12px;border-radius:8px;background:#ececee;color:#0e0e10;font-weight:600;text-align:center;text-decoration:none}
    .open:hover{background:#fff}
    .mark{position:fixed;padding:2px 7px;border-radius:6px;font:600 11px/1.3 ${FONT};box-shadow:0 1px 3px rgba(0,0,0,.25);pointer-events:none}
    .filled{background:#3db328;color:#0e0e10}.left{background:#f5b544;color:#1a1204}
  `;
  const TONES = { filled: '#3db328', left: '#f5b544' };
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
  const SOURCES = { my_data: 'My data', qa: 'Questions & Answers', drafted: 'drafted', user: 'your answer', files: 'Profile › Files', ticked: 'ticked on Submit' };
  const short = (s) => (s.length > 90 ? s.slice(0, 88).trimEnd() + '…' : s);

  const create = (onClose) => {
    const host = document.createElement('div');
    host.style.cssText = 'all:initial;position:fixed;top:0;left:0;z-index:2147483647';
    const root = host.attachShadow({ mode: 'closed' });
    const style = document.createElement('style');
    style.textContent = CSS;
    const box = document.createElement('div');
    box.className = 'box';
    root.append(style, box);
    document.documentElement.appendChild(host);
    const marks = [];
    const outlines = [];

    const el = (tag, text, parent, cls) => {
      const e = document.createElement(tag);
      if (text) e.textContent = text;
      if (cls) e.className = cls;
      if (parent) parent.appendChild(e);
      return e;
    };

    const list = (title, items, chip) => {
      if (!items.length) return;
      const h = el('div', '', box, 'h');
      el('b', title, h);
      el('i', String(items.length), h);
      const ul = el('ul', '', box);
      for (const [label, detail] of items) {
        const li = el('li', short(label), ul);
        if (detail) el(chip ? 'span' : 'div', detail, li, chip ? 'chip' : 'why');
      }
    };

    const place = () => {
      for (const m of marks) {
        const r = m.target.getBoundingClientRect();
        m.node.style.top = Math.max(0, r.top - 8) + 'px';
        m.node.style.left = Math.max(0, r.right - m.node.offsetWidth) + 'px';
        m.node.style.display = r.width + r.height === 0 ? 'none' : '';
      }
    };

    const render = (model) => {
      box.textContent = '';
      const head = el('div', '', box, 'head');
      head.appendChild(logo());
      el('span', 'Sifty', head, 'name');
      const x = el('button', '×', head, 'x');
      x.setAttribute('aria-label', 'Close');
      x.addEventListener('click', () => close());
      if (model.vacancy) {
        if (model.vacancy.title) el('div', model.vacancy.title, box, 'title');
        if (model.vacancy.company) el('div', model.vacancy.company, box, 'company');
      }
      if (model.status) {
        const s = el('div', '', box, 'status ' + model.tone);
        el('span', '', s, 'dot');
        el('span', model.status, s);
      }
      list('Filled', model.entries.filter((e) => SiftyFill.DOING.has(e.action)).map((e) => [e.label, SOURCES[e.source] || e.source]), true);
      list('For you', model.entries.filter((e) => !SiftyFill.DOING.has(e.action) && e.action !== 'pending').map((e) => [e.label, e.reason]), false);
      if (model.open && model.vacancy && model.vacancy.id) {
        const a = el('a', 'Open in Sifty ↗', box, 'open');
        a.href = model.open + '?vacancy=' + model.vacancy.id;
        a.target = '_blank';
        a.rel = 'noopener';
      } else if (model.open && !(model.vacancy && model.vacancy.id)) {
        el('div', 'This page is not linked to a vacancy in Sifty', box, 'company');
        const company = (typeof document !== 'undefined' && document.querySelector('meta[property="og:site_name"]') || {}).content || (typeof document !== 'undefined' && document.title) || '';
        const a = el('a', 'Find in Sifty ↗', box, 'open');
        a.href = model.open + '?search=' + encodeURIComponent(company);
        a.target = '_blank';
        a.rel = 'noopener';
      }
      place();
    };

    const mark = (target, text, tone) => {
      const old = marks.find((m) => m.target === target);
      if (!old) outlines.push([target, target.style.outline, target.style.outlineOffset]);
      target.style.outline = '2px solid ' + TONES[tone];
      target.style.outlineOffset = '2px';
      const node = old ? old.node : el('span', '', root);
      node.textContent = text;
      node.className = 'mark ' + tone;
      if (!old) marks.push({ target, node });
      place();
    };

    const close = () => {
      window.removeEventListener('scroll', place, true);
      window.removeEventListener('resize', place);
      for (const [t, o, f] of outlines) {
        t.style.outline = o;
        t.style.outlineOffset = f;
      }
      host.remove();
      onClose();
    };

    window.addEventListener('scroll', place, true);
    window.addEventListener('resize', place);
    return { render, mark, close };
  };

  return { create, logo };
})();
