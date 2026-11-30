(async () => {
  if (window.siftyPanel) window.siftyPanel.close();
  let closed = false;
  const panel = SiftyPanel.create(() => { closed = true; });
  window.siftyPanel = panel;
  const me = {};
  window.siftyRun = me;
  const submitting = window.siftyMode === 'submit';
  const posting = SiftyPages.postingAddress(location.href);
  const model = { status: 'Reading the form…', tone: 'busy', entries: [], vacancy: null, open: '' };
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
    const first = (h.node || h.nodes[0] || h.nodes.yes).raw;
    const group = h.nodes ? first.closest('fieldset, [role="radiogroup"], [role="group"]') || first.parentElement : first;
    for (let p = group; p; p = p.parentElement) if (p.offsetWidth > 8 && p.offsetHeight > 8) return p;
    return first;
  };

  const markOnce = (e, text, tone) => {
    if (marked.has(e.key)) return;
    marked.add(e.key);
    panel.mark(target(e.key), text, tone);
  };

  const absorb = async (data) => {
    const entries = [];
    for (const e of SiftyPlan.plan(fields, data)) {
      if (done.has(e.key)) entries.push(done.get(e.key));
      else if (SiftyFill.DOING.has(e.action)) {
        const r = await SiftyFill.apply(e, handles[e.key]);
        done.set(e.key, r);
        if (r.action !== 'choose') markOnce(r, 'Sifty', 'filled');
        entries.push(r);
      } else {
        if (e.action === 'attach' || e.action === 'consent') markOnce(e, e.reason, 'left');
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
      panel.mark(target(key), 'Sifty', 'filled');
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

  const started = Date.now();
  let res = await ask({ kind: 'ask', body: { url: SiftyPages.postingAddress(location.href), title: document.title, text: SiftyDom.mainText(document), fields: fields.map(({ control, ...f }) => f) } });

  while (!closed) {
    if (res.error) {
      if (signedOut(res)) model.open = new URL('/', res.address).href;
      await halt(failure(res), signedOut(res) ? 'sign in to Sifty' : 'Sifty could not be reached');
      return;
    }
    const data = res.data;
    model.vacancy = data.vacancy;
    model.open = data.open ? new URL(data.open, res.address).href : '';
    await absorb(data);
    const pending = model.entries.filter((e) => e.action === 'pending').length;
    if (data.state !== 'drafting') {
      model.entries = model.entries.map((e) => (e.action === 'pending' ? { ...e, action: 'left', reason: 'No answer' } : e));
      model.status = '';
      show();
      if (submitting) await submit(data);
      return;
    }
    if (Date.now() - started > 300000) {
      await halt('Sifty did not finish the answers', 'Sifty could not be reached', 'warn');
      return;
    }
    model.tone = 'busy';
    model.status = pending ? 'Drafting ' + pending + (pending === 1 ? ' answer…' : ' answers…') : 'Drafting answers…';
    show();
    await sleep(2000);
    if (closed) break;
    res = await ask({ kind: 'poll', form: data.form });
  }
  if (submitting) await report({ pressed: false, reason: 'you closed the panel' });
})();
