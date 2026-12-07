var SiftyDom = (() => {
  const CONTROLS = 'input, textarea, select, button, [role="combobox"]';
  const cache = new WeakMap();
  const SKIPPED = new Set(['SCRIPT', 'STYLE', 'SELECT', 'TEXTAREA']);

  const textOf = (node, skip) => {
    if (node === skip) return '';
    if (node.nodeType === 3) return node.nodeValue;
    if (node.nodeType !== 1 || SKIPPED.has(node.tagName) || node.getAttribute('data-sifty') !== null) return '';
    return [...node.childNodes].map((c) => textOf(c, skip)).join(' ');
  };

  const squash = (s) => String(s || '').replace(/\s+/g, ' ').trim();
  const isControl = (s) => s.matches(CONTROLS) || s.querySelector(CONTROLS);
  const LABELISH = /label|title|question|heading/i;

  const boxVisible = (x) => x.getClientRects().length > 0 && x.ownerDocument.defaultView.getComputedStyle(x).visibility !== 'hidden';

  const sized = (x) => [...x.getClientRects()].some((r) => r.width > 1 && r.height > 1);

  const outlineTarget = (start, fallback) => {
    for (let p = start; p; p = p.parentElement) {
      if (p.tagName === 'BODY' || p.tagName === 'HTML') return null;
      if (p.offsetWidth > 8 && p.offsetHeight > 8) return p;
    }
    return fallback;
  };

  const CHOSEN = '[class*="multi-value__label"], [class*="single-value"], [class*="singleValue"]';

  const OTHER_CONTROLS = 'input:not([type="hidden"]), select, textarea, [role="combobox"]';

  const comboValue = (el) => {
    let p = el.parentElement;
    for (let i = 0; i < 4 && p && ![...p.querySelectorAll(OTHER_CONTROLS)].some((c) => c !== el); i++, p = p.parentElement) {
      const chosen = [...p.querySelectorAll(CHOSEN)];
      if (chosen.length) return chosen.map((c) => c.textContent).join(', ');
    }
    return el.getAttribute('aria-expanded') === 'true' || el.closest('[class*="value-container"], [class*="ValueContainer"]') ? '' : el.value;
  };

  const wrap = (el) => {
    if (!el) return null;
    if (!cache.has(el)) {
      cache.set(el, {
        raw: el,
        tag: el.tagName.toLowerCase(),
        attr: (name) => el.getAttribute(name),
        parent: () => wrap(el.parentElement),
        text: () => textOf(el),
        textWithout: (x) => textOf(el, x && x.raw),
        find: (tag) => wrap(el.querySelector(tag)),
        byId: (id) => wrap(el.ownerDocument.getElementById(id)),
        labelsFor: (id) => [...el.ownerDocument.querySelectorAll('label[for]')].filter((l) => l.htmlFor === id).map(wrap),
        visible: () => boxVisible(el) || (!!el.labels && [...el.labels].some(boxVisible)),
        solid: () => boxVisible(el) && sized(el),
        value: () => (el.getAttribute('role') === 'combobox' ? comboValue(el) : el.value),
        many: () => !!el.closest('[class*="is-multi"]'),
        checked: () => !!el.checked,
        options: () => [...(el.options || [])].map((o) => ({ value: o.value, label: o.textContent, selected: o.selected, defaultSelected: o.defaultSelected })),
        hasForm: () => !!el.form,
        hasControl: () => el.matches(OTHER_CONTROLS) || !!el.querySelector(OTHER_CONTROLS),
        standIn: () => {
          const next = el.nextElementSibling;
          return next && boxVisible(next) && sized(next) && !isControl(next) ? wrap(next) : null;
        },
        prevNode: () => {
          const found = [];
          for (let s = el.previousElementSibling; s && found.length < 3; s = s.previousElementSibling) {
            if (!isControl(s) && squash(s.textContent)) found.push(s);
          }
          return wrap(found.find((s) => /^(LABEL|LEGEND|H[1-6])$/.test(s.tagName) || LABELISH.test(s.getAttribute('class') || '')) || found[0]);
        },
        prevText: () => {
          const best = wrap(el).prevNode();
          return best ? textOf(best.raw) : '';
        },
      });
    }
    return cache.get(el);
  };

  const documents = (doc) => [doc].concat([...doc.querySelectorAll('iframe, frame')].flatMap((f) => (f.contentDocument ? documents(f.contentDocument) : [])));

  const page = (doc) => ({
    controls: () => documents(doc).flatMap((d) => [...d.querySelectorAll(CONTROLS)]).map(wrap),
    customs: () => documents(doc).flatMap((d) => [...d.querySelectorAll('*')].filter((el) => el.tagName.includes('-'))).map(wrap),
  });

  const mainText = (doc) => ((doc.querySelector('main') || doc.body).innerText || '').slice(0, 20000);

  return { wrap, page, mainText, outlineTarget };
})();
