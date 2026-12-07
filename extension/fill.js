var SiftyFill = (() => {
  const { isSubmitLike, norm } = SiftyPlan;
  const DOING = new Set(['fill', 'select', 'check', 'press', 'combo', 'extension']);
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const HERE = 'Choose your saved answer here yourself';
  const view = (el) => el.ownerDocument.defaultView;

  const setValue = (el, v) => {
    const w = view(el);
    const proto = { SELECT: w.HTMLSelectElement, TEXTAREA: w.HTMLTextAreaElement }[el.tagName] || w.HTMLInputElement;
    Object.getOwnPropertyDescriptor(proto.prototype, 'value').set.call(el, v);
    el.dispatchEvent(new w.Event('input', { bubbles: true }));
    el.dispatchEvent(new w.Event('change', { bubbles: true }));
  };

  const click = (el) => {
    if (isSubmitLike(SiftyDom.wrap(el))) return false;
    const w = view(el);
    for (const type of ['mousedown', 'mouseup']) el.dispatchEvent(new w.MouseEvent(type, { bubbles: true, cancelable: true, view: w }));
    el.click();
    return true;
  };

  const tick = (el) => el.checked || (click(el) && el.checked);

  const visibleOption = (o) => o.getClientRects().length > 0;

  const words = (s) => String(s == null ? '' : s).toLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean);

  const choose = (options, value) => {
    const want = norm(value);
    if (!want) return null;
    const partial = options.filter((o) => norm(o.textContent).includes(want));
    const exact = options.find((o) => norm(o.textContent) === want);
    if (exact) return exact;
    if (partial.length === 1) return partial[0];
    const need = words(value);
    return options.find((o) => {
      const have = new Set(words(o.textContent));
      return need.every((w) => have.has(w));
    }) || null;
  };

  const SUGGESTION_WAIT_MS = 200;
  const SUGGESTION_TRIES = 15;

  const pick = async (el, value) => {
    if (el.tagName === 'INPUT') {
      el.focus();
      setValue(el, value);
    } else if (!click(el)) return false;
    for (let i = 0; i < SUGGESTION_TRIES; i++) {
      await sleep(SUGGESTION_WAIT_MS);
      const options = [...el.ownerDocument.querySelectorAll('[role="option"]')].filter(visibleOption);
      const found = choose(options, value);
      if (found && click(found)) {
        await sleep(100);
        return true;
      }
    }
    if (el.tagName === 'INPUT') setValue(el, '');
    return false;
  };

  const combo = async (e, h) => {
    const missing = [];
    for (const v of h.many ? e.values : [e.value]) if (!(await pick(h.node.raw, v))) missing.push(v);
    return missing.length ? { missing } : true;
  };

  const extension = async (e, h) => {
    const stored = await chrome.storage.local.get({ formAnswers: {} });
    const data = (stored.formAnswers || {})[e.extensionKey] || {};
    const codes = Array.isArray(data.codes) ? data.codes : [];
    if (codes.length === 0 && !data.self) return { reason: 'Not in your Application form answers' };
    const here = { reason: HERE };
    const i = e.extensionOptions.findIndex((c) => c && codes.includes(c));
    if (i >= 0 && e.options[i]) {
      const chosen = { ...e, options: [e.options[i].value], picks: [i] };
      const done = h.kind === 'checkbox' || h.kind === 'checkboxes' ? doers.check(chosen, h) : doers.select(chosen, h);
      return (await done) === true ? true : here;
    }
    if (e.options.length) return { reason: 'Your saved answer is not one of its options' };
    if (data.self && h.node && h.kind !== 'combobox') return doers.fill({ ...e, value: data.self }, h);
    return here;
  };

  const doers = {
    fill: (e, h) => {
      setValue(h.node.raw, e.value);
      return h.node.raw.value ? true : { reason: 'The page did not take "' + e.value + '"; fill it yourself.' };
    },
    select: (e, h) => {
      if (h.kind === 'select') return setValue(h.node.raw, e.options[0]), true;
      return tick(h.nodes[e.picks[0]].raw);
    },
    check: (e, h) => e.picks.every((i) => tick(h.nodes[i].raw)),
    press: (e, h) => {
      const b = h.nodes[e.option];
      return b.attr('aria-pressed') === 'true' || click(b.raw);
    },
    combo,
    extension,
  };

  const apply = async (e, h) => {
    let done = false;
    let missing = e.value;
    let reason = '';
    try {
      const r = await doers[e.action](e, h);
      done = r === true;
      if (r && r.missing) missing = r.missing.join(', ');
      if (r && r.reason) reason = r.reason;
    } catch {}
    if (done) return e;
    return reason ? { ...e, action: 'left', reason } : { ...e, action: 'choose', reason: missing ? 'Choose: ' + missing : HERE };
  };

  return { apply, DOING };
})();
