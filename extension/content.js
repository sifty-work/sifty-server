(async () => {
  if (window.siftyPanel) window.siftyPanel.close();
  let closed = false;
  const panel = SiftyPanel.create(() => { closed = true; });
  window.siftyPanel = panel;
  const me = {};
  window.siftyRun = me;
  const submitting = window.siftyMode === 'submit';
  const posting = SiftyPages.postingAddress(location.href);
  const model = { status: 'Reading the form…', tone: 'busy', entries: [], vacancy: null, open: '', unmatched: false, company: SiftyPages.companyOf((document.querySelector('meta[property="og:site_name"]') || {}).content, location.href, [...document.querySelectorAll('script[type="application/ld+json"]')].map((s) => s.textContent), document.title) };
  const show = () => panel.render(model);
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const ask = async (msg) => (await chrome.runtime.sendMessage(msg).catch(() => null)) || { error: 'unreachable' };
  const report = async (outcome) => {
    if (window.siftyRun === me) await ask({ kind: 'outcome', url: SiftyPages.formAddress(posting), ...outcome });
  };
  const halt = async (status, reason, tone = 'error') => {
    model.status = status;
    model.tone = tone;
    show();
    if (submitting) await report({ pressed: false, reason });
  };
  show();

  const read = () => SiftyCollect.collect(SiftyDom.page(document));
  let found = read();
  let before = -1;
  for (let i = 0; i < 20 && (!found.fields.length || found.fields.length !== before); i++) {
    before = found.fields.length;
    await sleep(500);
    found = read();
  }
  const { fields, handles } = found;
  if (!fields.length) {
    await halt('No form found on this page', 'no form found on this page', 'warn');
    return;
  }

  const done = new Map();
  const marked = new Set();

  const target = (key) => {
    const h = handles[key];
    const first = (h.widget || h.node || h.nodes[0] || h.nodes.yes).raw;
    const group = h.nodes ? first.closest('fieldset, [role="radiogroup"], [role="group"]') || first.parentElement : first;
    return SiftyDom.outlineTarget(group, first);
  };

  const caption = (key) => (handles[key].caption ? handles[key].caption.raw : null);

  const markOnce = (e, text, tone, tagged = true) => {
    if (marked.has(e.key)) return;
    marked.add(e.key);
    const box = target(e.key);
    if (box) panel.mark(box, tagged ? caption(e.key) : null, text, tone);
  };

  const absorb = async (data) => {
    const entries = [];
    for (const e of SiftyPlan.plan(fields, data)) {
      if (done.has(e.key)) entries.push(done.get(e.key));
      else if (SiftyFill.DOING.has(e.action)) {
        const r = await SiftyFill.apply(e, handles[e.key]);
        done.set(e.key, r);
        if (SiftyFill.DOING.has(r.action)) markOnce(r, 'Sifty', 'filled');
        entries.push(r);
      } else {
        if (e.action === 'attach' || e.action === 'consent') markOnce(e, e.reason, 'left');
        else if (handles[e.key].kind === 'custom') markOnce(e, '', 'left', false);
        entries.push(e);
      }
    }
    model.entries = entries;
  };

  const signedOut = (res) => res.error === 'http' && res.status === 401;
  const failure = (res) => {
    if (signedOut(res)) return 'Sign in to Sifty at ' + new URL(res.address).host;
    if (res.error === 'offline') return 'Sifty is not reachable right now. Try again in a minute.';
    if (res.error === 'http') return res.message || 'Sifty answered with an error (' + res.status + ')';
    return 'Sifty could not be reached';
  };

  const filled = (list) => {
    for (const { key, source } of list) {
      const entry = model.entries.find((e) => e.key === key);
      if (!entry) continue;
      done.set(key, { key, label: entry.label, action: 'fill', source });
      const box = target(key);
      if (box) panel.mark(box, caption(key), 'Sifty', 'filled');
    }
    model.entries = model.entries.map((e) => done.get(e.key) || e);
    show();
  };

  const submit = async (data) => {
    model.status = 'Submitting…';
    model.tone = 'busy';
    show();
    const result = await SiftySubmit.run({
      mode: window.siftyMode,
      data,
      found,
      expected: posting,
      href: () => location.href,
      stopped: () => closed,
      read,
      controls: () => SiftyDom.page(document).controls(),
      cv: () => ask({ kind: 'cv' }),
      wait: sleep,
      report,
      filled,
    });
    model.status = result.pressed ? 'Submitted: check the page for the confirmation.' : 'Not submitted: ' + result.reason;
    model.tone = result.pressed ? 'done' : 'warn';
    show();
  };

  const res = await ask({ kind: 'ask', body: { url: SiftyPages.postingAddress(location.href), posting: SiftyPages.embeddedPosting([...document.querySelectorAll('iframe[src], script[src]')].map((e) => e.src), location.href), title: document.title, heading: SiftyDom.heading(document), text: SiftyDom.mainText(document), fields: fields.map(({ control, value, values, ...f }) => f) } });
  if (closed) {
    if (submitting) await report({ pressed: false, reason: 'you closed the panel' });
    return;
  }
  if (res.error) {
    if (signedOut(res)) model.open = new URL('/', res.address).href;
    await halt(failure(res), signedOut(res) ? 'sign in to Sifty' : 'Sifty could not be reached');
    return;
  }
  const data = res.data;
  model.vacancy = data.vacancy;
  model.linked = data.linked;
  model.unmatched = !data.vacancy;
  model.open = new URL('/', res.address).href;
  await absorb(data);
  model.entries = model.entries.map((e) => (e.action === 'pending' ? { ...e, action: 'left', reason: 'No answer' } : e));
  model.status = '';
  show();
  if (submitting) await submit(data);
})();
