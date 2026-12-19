const { test, mock } = require('node:test');
const assert = require('node:assert/strict');
const { plan } = require('./plan.js');
const { collect } = require('./collect.js');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { webcrypto } = require('node:crypto');

class Text {
  constructor(s) { this.s = s; this.tag = '#text'; }
  text() { return this.s; }
  textWithout() { return this.s; }
  hasControl() { return false; }
}

class El {
  constructor(tag, attrs, kids) {
    this.tag = tag;
    this.attrs = attrs;
    this.kids = kids.map((k) => (typeof k === 'string' ? new Text(k) : k));
    this.kids.forEach((k) => { k.up = this; });
    this.raw = this;
  }
  attr(n) { return n in this.attrs ? String(this.attrs[n]) : null; }
  parent() { return this.up || null; }
  text() { return this.kids.map((k) => k.text()).join(' '); }
  textWithout(x) { return this === x ? '' : this.kids.map((k) => k.textWithout(x)).join(' '); }
  hasControl() { return ['input', 'select', 'textarea'].includes(this.tag) || this.kids.some((k) => k.hasControl()); }
  prevNode() {
    if (!this.up) return null;
    const sibs = this.up.kids;
    for (let i = sibs.indexOf(this) - 1; i >= 0; i--) {
      if (sibs[i] instanceof El && !sibs[i].hasControl() && sibs[i].text().trim()) return sibs[i];
    }
    return null;
  }
  prevText() { return this.prevNode() ? this.prevNode().text() : ''; }
  all() { return this.kids.flatMap((k) => (k instanceof El ? [k, ...k.all()] : [])); }
  find(tag) { return this.all().find((k) => k.tag === tag) || null; }
  root() { return this.up ? this.up.root() : this; }
  byId(id) { return this.root().all().find((k) => k.attrs.id === id) || null; }
  labelsFor(id) { return this.root().all().filter((k) => k.tag === 'label' && k.attrs.for === id); }
  visible() { return !this.attrs.hiddenBox; }
  solid() { return this.visible(); }
  standIn() {
    const next = this.up.kids[this.up.kids.indexOf(this) + 1];
    return next instanceof El && next.visible() && next.tag !== 'button' && !next.hasControl() ? next : null;
  }
  many() { return false; }
  combo() { return this.attrs.role === 'combobox' ? this : this.up && this.up.combo(); }
  firstText() {
    for (const k of this.kids) {
      const found = k instanceof El ? (['input', 'textarea', 'select', 'button'].includes(k.tag) || k.attrs.hiddenBox ? null : k.firstText()) : k.s.trim() ? this : null;
      if (found) return found;
    }
    return null;
  }
  value() { return this.attrs.value || ''; }
  checked() { return !!this.attrs.checked; }
  hasForm() { return this.parent() !== null && (this.parent().tag === 'form' || this.parent().hasForm()); }
  options() {
    return this.kids.filter((k) => k.tag === 'option').map((o) => ({ value: o.attrs.value, label: o.text(), selected: !!(o.attrs.selected || o.attrs.chosen), defaultSelected: !!o.attrs.selected }));
  }
}

const h = (tag, attrs = {}, ...kids) => new El(tag, attrs, kids);
const docOf = (root) => ({
  controls: () => root.all().filter((n) => ['input', 'textarea', 'select', 'button'].includes(n.tag) || n.attrs.role === 'combobox'),
  customs: () => root.all().filter((n) => n.tag.includes('-')),
});

const field = (key, control, label, extra = {}) => ({ key, control, label, required: false, options: [], value: '', ...extra });

test('fill plan never touches a file, a consent box, a prefilled field or a submit control', () => {
  const yesNo = [{ value: 'yes', label: 'Yes' }, { value: 'no', label: 'No' }];
  const fields = [
    field('name', 'text', 'Full name'),
    field('email', 'email', 'Email'),
    field('start', 'date', 'Start date', { format: 'DD.MM.YYYY' }),
    field('city', 'text', 'City', { value: 'Lisbon' }),
    field('cv', 'file', 'Resume'),
    field('go', 'submit', 'Submit application'),
    field('auth', 'radio', 'Work authorisation', { options: yesNo }),
    field('country', 'select', 'Country', { options: [{ value: 'pt', label: 'Portugal' }, { value: 'de', label: 'Germany' }] }),
    field('remote', 'yesno', 'Remote?', { options: yesNo }),
    field('office', 'combobox', 'Office'),
    field('c1', 'checkbox', 'I consent to being contacted', { options: [{ value: 'y', label: 'Yes' }] }),
    field('c2', 'checkbox', 'Read the privacy policy', { options: [{ value: 'y', label: 'Yes' }] }),
    field('c3', 'checkbox', 'Processing of personal data', { options: [{ value: 'y', label: 'Yes' }] }),
    field('c4', 'checkbox', 'Newsletter', { options: [{ value: 'y', label: 'I agree to the terms' }] }),
  ];
  const answers = fields.map((f) => ({ key: f.key, value: { start: '2026-03-09', country: 'Germany', remote: 'No', auth: 'Yes' }[f.key] || 'Yes', source: 'My data', note: '' }));
  const byKey = Object.fromEntries(plan(fields, { answers, left: [] }).map((e) => [e.key, e]));
  const doing = new Set(['fill', 'select', 'check', 'press', 'combo']);

  for (const key of ['cv', 'city', 'c1', 'c2', 'c3', 'c4']) assert.ok(!doing.has(byKey[key].action), key + ' must not be filled');
  assert.equal(byKey.go, undefined);
  assert.equal(byKey.cv.reason, 'Attach this yourself');
  assert.equal(byKey.c1.reason, 'Your consent');
  assert.deepEqual([byKey.city.action, byKey.city.source], ['kept', 'page']);
  assert.deepEqual([byKey.name.action, byKey.name.value], ['fill', 'Yes']);
  assert.equal(byKey.start.value, '09.03.2026');
  assert.deepEqual([byKey.country.action, byKey.country.options], ['select', ['de']]);
  assert.deepEqual([byKey.remote.action, byKey.remote.option], ['press', 'no']);
  assert.equal(byKey.office.action, 'combo');

  const place = field('place', 'select', 'Place', { options: [{ value: 'pt', label: 'Portugal' }] });
  assert.equal(plan([place], { answers: [{ key: 'place', value: 'Lisbon', values: ['Lisbon', ''], source: 'my_data' }], left: [] })[0].reason, 'Choose: Lisbon');

  const pairIn = (wrapper, attrs) => {
    const root = h('div', {}, wrapper(h('div', {}, h('label', {}, 'Relocate?'), h('div', {}, h('button', attrs, 'Yes'), h('button', attrs, 'No')))));
    return collect(docOf(root)).fields.map((f) => f.kind);
  };
  assert.deepEqual(pairIn((d) => h('form', {}, d), {}), []);
  assert.deepEqual(pairIn((d) => d, { type: 'submit' }), []);
  assert.deepEqual(pairIn((d) => h('div', { class: 'application--submit' }, d), { type: 'button' }), []);
  assert.deepEqual(pairIn((d) => d, {}), ['yes_no']);
});

test('collector reads labels, required marks, kinds and options', () => {
  const opt = (value, label, extra = {}) => h('option', { value, ...extra }, label);
  const root = h('div', {},
    h('form', {},
      h('label', { for: 'first' }, 'First name', h('span', {}, '*')),
      h('input', { id: 'first', type: 'text' }),
      h('label', {}, 'Email', h('input', { type: 'email', name: 'email' })),
      h('label', {}, 'Country', h('select', { name: 'country' }, opt('', 'Select ...'), opt('de', 'Germany'), opt('fr', 'France'))),
      h('span', { id: 'portfolio-label' }, 'Portfolio link'),
      h('input', { id: 'portfolio', type: 'text', 'aria-labelledby': 'portfolio-label' }),
      h('fieldset', {},
        h('legend', {}, 'Work authorisation'),
        h('label', {}, h('input', { type: 'radio', name: 'auth', value: 'yes' }), h('span', {}, 'Yes')),
        h('label', {}, h('input', { type: 'radio', name: 'auth', value: 'no', checked: true }), h('span', {}, 'No'))),
      h('ul', {},
        h('li', {}, h('div', { class: 'label' }, 'Nickname'), h('div', {}, h('input', { type: 'text', name: 'nick' }))),
        h('li', {}, h('div', { class: 'label' }, 'Referred by?', h('span', {}, '✱')), h('div', {}, h('input', { type: 'text', name: 'ref' })))),
      h('label', {}, 'Resume', h('input', { type: 'file', name: 'cv' })),
      h('input', { type: 'hidden', name: 'token', value: 'x' }),
      h('input', { type: 'submit', name: 'send', value: 'Send' }),
      h('input', { type: 'text', name: 'trap', 'aria-hidden': 'true' }),
      h('input', { type: 'text', name: 'offscreen', hiddenBox: true }),
      h('button', { type: 'submit' }, 'Apply')));
  const { fields } = collect(docOf(root));
  const by = Object.fromEntries(fields.map((f) => [f.key, f]));

  assert.deepEqual(fields.map((f) => f.key), ['first', 'email', 'country', 'portfolio', 'auth', 'nick', 'ref', 'cv']);
  assert.deepEqual([by.first.label, by.first.required, by.first.kind], ['First name', true, 'short_text']);
  assert.deepEqual([by.email.label, by.email.kind], ['Email', 'email']);
  assert.equal(by.country.label, 'Country');
  assert.deepEqual(by.country.options, [{ value: 'de', label: 'Germany' }, { value: 'fr', label: 'France' }]);
  assert.equal(by.portfolio.label, 'Portfolio link');
  assert.equal(by.auth.label, 'Work authorisation');
  assert.deepEqual(by.auth.options, [{ value: 'yes', label: 'Yes' }, { value: 'no', label: 'No' }]);
  assert.deepEqual([by.auth.kind, by.auth.value], ['choice', 'No']);
  assert.equal(by.cv.kind, 'file');
  assert.deepEqual([by.nick.label, by.nick.required], ['Nickname', false]);
  assert.deepEqual([by.ref.label, by.ref.required], ['Referred by?', true]);

  const ashby = (mk) => mk('div', { class: 'ashby-job-posting-right-pane' },
    mk('div', { class: 'tabs' }, mk('div', {}, 'Overview'), mk('div', {}, 'Application')),
    mk('div', {},
      mk('div', { class: '_autofillPane_1dcj3_450 ashby-application-form-autofill-upload' },
        mk('div', { class: '_root_xd2v0_1 ashby-application-form-autofill-input-root' },
          mk('input', { type: 'file', tabindex: '-1' }),
          mk('div', { class: '_hint', hiddenBox: true }, 'Hidden hint'),
          mk('div', { class: '_heading' }, 'Autofill from resume'),
          mk('div', { class: '_description' }, 'Upload your resume here to autofill key application fields.'),
          mk('button', { type: 'button' }, 'Upload file'))),
      mk('div', { class: 'ashby-application-form-field-entry' }, mk('label', { for: 'name' }, 'Name'), mk('input', { id: 'name', type: 'text', name: 'name' })),
      mk('div', { class: 'input-wrapper' }, mk('label', { id: 'phone-label', for: 'phone', class: 'label' }, 'Phone'),
        mk('div', { class: 'iti' }, mk('button', { type: 'button', class: 'iti__selected-country' }), mk('input', { id: 'phone', type: 'tel' })))));
  const tabbed = collect(docOf(h('div', {}, ashby(h)))).fields;
  assert.deepEqual(tabbed.map((f) => f.label), ['Autofill from resume', 'Name', 'Phone']);
  assert.deepEqual(plan(tabbed, { answers: [], left: [] }).filter((e) => e.action === 'attach').map((e) => [e.label, e.reason]), [['Autofill from resume', 'Attach this yourself']]);
  assert.deepEqual(collect(SiftyDom.page(boxes(ashby(bx)).doc)).fields.filter((f) => f.control === 'file').map((f) => f.label), ['Autofill from resume']);
});

const manifest = JSON.parse(fs.readFileSync(path.join(__dirname, 'manifest.json'), 'utf8'));

const storageArea = (initial) => {
  const data = { ...initial };
  return {
    get: async (defaults) => ({ ...defaults, ...structuredClone(Object.fromEntries(Object.entries(data).filter(([k]) => k in defaults))) }),
    set: async (values) => { Object.assign(data, structuredClone(values)); },
    dump: () => structuredClone(data),
  };
};

const OWN = 'chrome-extension://sifty-test/';
const WAIT_FOR_STATE_MS = 5000;

const fakeIndexedDB = (kept) => {
  const reply = (result, work) => {
    const req = {};
    setImmediate(() => { if (work) work(); req.result = result(); req.onsuccess(); });
    return req;
  };
  const store = { get: (k) => reply(() => kept[k]), put: (v, k) => reply(() => undefined, () => { kept[k] = v; }), delete: (k) => reply(() => undefined, () => { delete kept[k]; }) };
  return { open: () => reply(() => ({ createObjectStore() {}, transaction: () => ({ objectStore: () => store }) })) };
};

const startWorker = (address = 'http://localhost:5173', hooks = {}) => {
  const calls = { created: [], injected: [], removed: 0, tabs: {}, sync: [], alarms: [], kept: {}, options: 0 };
  const external = [];
  const internal = [];
  const updated = [];
  const modes = {};
  let nextTab = 7;
  const chrome = {
    runtime: { id: 'sifty-test', openOptionsPage: async () => { calls.options++; }, onMessage: { addListener: (f) => internal.push(f) }, onMessageExternal: { addListener: (f) => external.push(f) }, getManifest: () => manifest, getURL: (f) => OWN + f, getPlatformInfo: async () => ({}) },
    alarms: { create: (name, info) => calls.alarms.push([name, info]), onAlarm: { addListener: (f) => { calls.alarm = f; } } },
    action: { onClicked: { addListener: (f) => { calls.click = f; } } },
    permissions: { getAll: async () => ({ origins: [...manifest.host_permissions, ...(hooks.allowed || [])] }), onAdded: { addListener() {} } },
    storage: { local: storageArea({ addresses: [].concat(address) }), session: storageArea({}), sync: { get: async () => { calls.sync.push('get'); return {}; }, set: async () => { calls.sync.push('set'); } } },
    scripting: {
      executeScript: async (o) => {
        calls.injected.push(o);
        if (hooks.refuse) throw new Error(hooks.refuse);
        if (o.func) modes[o.target.tabId] = o.args[0];
        if (o.files && hooks.page) hooks.page(o.target.tabId, modes[o.target.tabId]);
      },
    },
    tabs: {
      create: async (o) => { const id = nextTab++; calls.created.push(o); calls.tabs[id] = o.url; return { id }; },
      get: async (id) => { if (!(id in calls.tabs)) throw new Error('no tab'); return { id, url: calls.tabs[id] }; },
      update: async () => ({}),
      onRemoved: { addListener() {} },
      onUpdated: { addListener: (f) => updated.push(f), removeListener: (f) => { calls.removed++; updated.splice(updated.indexOf(f), 1); } },
    },
  };
  const fetchOwn = async (url, init) => {
    if (!url.startsWith(OWN)) return hooks.fetch(url, init);
    const file = url.slice(OWN.length);
    const bytes = hooks.folder && file in hooks.folder ? hooks.folder[file] : fs.readFileSync(path.join(__dirname, file));
    if (bytes === null) throw new TypeError('Failed to fetch');
    return { ok: true, status: 200, json: async () => JSON.parse(String(bytes)), arrayBuffer: async () => Uint8Array.from(bytes).buffer };
  };
  const ctx = vm.createContext({ chrome, URL, setTimeout, clearTimeout, setInterval, clearInterval, AbortSignal, TextEncoder, TextDecoder, crypto: webcrypto, indexedDB: fakeIndexedDB(calls.kept), btoa, Uint8Array, fetch: fetchOwn, importScripts: (...files) => files.forEach((f) => vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), ctx)) });
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'worker.js'), 'utf8'), ctx);
  const send = (msg, origin) => new Promise((resolve) => external[0](msg, { origin }, (r) => resolve(JSON.parse(JSON.stringify(r)))));
  const fromPage = (msg, tabId) => new Promise((resolve) => internal[0](msg, { tab: { id: tabId } }, (r) => resolve(JSON.parse(JSON.stringify(r)))));
  const fromSender = (msg, sender) => new Promise((resolve) => internal[0](msg, sender, (r) => resolve(JSON.parse(JSON.stringify(r)))));
  const settle = () => new Promise((r) => setImmediate(r));
  const loaded = async (url, id = 7) => { calls.tabs[id] = url; for (const f of [...updated]) f(id, { status: 'complete' }, { url }); await settle(); };
  const stored = async () => (await chrome.storage.local.get({ addresses: null })).addresses;
  const until = async (done, state) => {
    const end = Date.now() + WAIT_FOR_STATE_MS;
    while (!done()) {
      if (Date.now() > end) throw new Error(`never reached: ${state}`);
      await settle();
    }
  };
  return { calls, send, fromPage, fromSender, loaded, settle, stored, until, local: chrome.storage.local };
};

const scriptFiles = (calls) => calls.injected.filter((o) => o.files).map((o) => o.files);

test('a message from any page other than the configured Sifty address opens nothing', async () => {
  const w = startWorker('http://localhost:5173');
  const fill = { kind: 'fill', url: 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001' };
  for (const origin of ['https://evil.example', 'http://localhost:5174', 'http://localhost', 'http://127.0.0.1:5173', undefined]) {
    assert.deepEqual(await w.send(fill, origin), { error: 'refused' }, String(origin));
    assert.deepEqual(await w.send({ kind: 'ping' }, origin), { error: origin && origin.startsWith('http://') ? 'address' : 'refused' }, String(origin));
  }
  assert.equal(w.calls.created.length, 0);
});

test('use-address from the Sifty site makes it the extension\'s address', async () => {
  const local = 'http://localhost:5173';
  const w = startWorker(local);
  assert.deepEqual(await w.send({ kind: 'use-address' }, 'https://www.sifty.work'), { ok: true });
  assert.deepEqual(await w.stored(), ['https://www.sifty.work', local]);
});

test('use-address from a local address only opens the options for the user to save', async () => {
  const w = startWorker('https://www.sifty.work');
  for (const origin of ['http://localhost:5173', 'http://127.0.0.1:7300']) {
    assert.deepEqual(await w.send({ kind: 'use-address' }, origin), { error: 'confirm' }, origin);
  }
  assert.deepEqual(await w.stored(), ['https://www.sifty.work']);
  assert.deepEqual(w.calls.created.map((c) => c.url.split('/').pop()), ['options.html?address=http%3A%2F%2Flocalhost%3A5173', 'options.html?address=http%3A%2F%2F127.0.0.1%3A7300']);
});

test('use-address from any other origin changes nothing', async () => {
  const w = startWorker('http://localhost:5173');
  for (const origin of ['https://evil.example', 'http://localhost.evil.example', 'https://www.sifty.work.evil.example', 'http://www.sifty.work', 'https://localhost:5173', 'not an origin', undefined]) {
    assert.deepEqual(await w.send({ kind: 'use-address' }, origin), { error: 'refused' }, String(origin));
  }
  assert.deepEqual(await w.stored(), ['http://localhost:5173']);
});

const loadAddresses = (stored) => {
  const ctx = vm.createContext({ URL, chrome: { storage: { local: storageArea(stored) } } });
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'address.js'), 'utf8'), ctx);
  return { addresses: async () => JSON.parse(JSON.stringify(await vm.runInContext('siftyAddresses()', ctx))), origin: (text) => vm.runInContext('siftyOrigin', ctx)(text) };
};

test('the Sifty site is the default address and the only https address the options accept', async () => {
  assert.deepEqual(await loadAddresses({}).addresses(), ['https://www.sifty.work']);
  const { origin } = loadAddresses({});
  for (const refused of ['https://example.org', 'http://www.sifty.work', 'https://www.sifty.work.example.org', 'https://evil-sifty.work']) {
    assert.equal(origin(refused), null, refused);
  }
  assert.equal(origin('https://www.sifty.work/inbox'), 'https://www.sifty.work');
  assert.equal(origin('http://localhost:5173/x'), 'http://localhost:5173');
});

test('a fill request for a host outside the job boards opens nothing, and ping lists only the job boards', async () => {
  const w = startWorker();
  const origin = 'http://localhost:5173';
  for (const url of ['https://example.com/apply', 'http://jobs.lever.co/acme/1', 'https://jobs.lever.co.evil.example/acme/1', 'https://user:pw@jobs.lever.co/acme/1', 'http://localhost:5173/', 'not a url', 'https://acme.recruitee.com/o/platform-engineer']) {
    assert.deepEqual(await w.send({ kind: 'fill', url }, origin), { error: 'host' }, url);
  }
  assert.deepEqual(await w.send({ kind: 'submit', url: 'https://acme.recruitee.com/o/platform-engineer' }, origin), { error: 'host' });
  assert.equal(w.calls.created.length, 0);
  const ping = await w.send({ kind: 'ping' }, origin);
  assert.equal(ping.version, manifest.version);
  assert.ok(ping.hosts.includes('jobs.lever.co'));
  assert.ok(!ping.hosts.includes('acme.recruitee.com') && !ping.hosts.includes('recruitee.com'));
  assert.ok(!ping.hosts.some((h) => h === 'localhost' || h === '127.0.0.1' || h === 'www.sifty.work'));
});

test('an opened tab gets the same scripts as the button, only on the page it was opened for', async () => {
  const w = startWorker();
  const origin = 'http://localhost:5173';
  const board = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001';

  w.calls.click({ id: 3 });
  await w.settle();
  const button = scriptFiles(w.calls)[0];
  assert.ok(button.includes('plan.js') && button.includes('content.js'));
  w.calls.injected.length = 0;

  const answer = w.send({ kind: 'fill', url: board }, origin);
  await w.settle();
  assert.equal(w.calls.created.length, 1);
  await w.loaded(board);
  assert.deepEqual(await answer, { opened: true });
  assert.deepEqual(scriptFiles(w.calls), [button]);
  assert.equal(w.calls.removed, 1);

  w.calls.injected.length = 0;
  const redirected = w.send({ kind: 'fill', url: board }, origin);
  await w.settle();
  await w.loaded('https://login.example.com/sso', 8);
  assert.deepEqual(await redirected, { error: 'moved' });
  assert.equal(w.calls.injected.length, 0);
  assert.equal(w.calls.removed, 2);
});

test('the form page is reported to Sifty as its posting', () => {
  const { postingAddress, formAddress } = require('./pages.js');
  const ashby = 'https://jobs.ashbyhq.com/acme/5d0b8f2e-0000-4000-8000-000000000001';
  const lever = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001';
  const workable = 'https://apply.workable.com/acme/j/ABC123DEF4';
  const greenhouse = 'https://job-boards.greenhouse.io/acme/jobs/4001';
  const unknown = 'https://careers.example.com/jobs/4001/apply';

  assert.equal(postingAddress(ashby + '/application'), ashby);
  assert.equal(postingAddress(lever + '/apply'), lever);
  assert.equal(postingAddress(workable + '/apply/'), workable);
  for (const unchanged of [ashby, lever, workable, greenhouse, unknown]) assert.equal(postingAddress(unchanged), unchanged);

  assert.equal(formAddress(ashby), ashby + '/application');
  assert.equal(formAddress(lever), lever + '/apply');
  assert.equal(formAddress(workable), workable + '/apply/');
  assert.equal(formAddress(ashby + '/application'), ashby + '/application');
  assert.equal(formAddress(greenhouse), greenhouse);
  assert.equal(formAddress(unknown), unknown);

  const { embeddedPosting } = require('./pages.js');
  const company = 'https://careers.example.com/open-roles';
  const board = 'https://boards.greenhouse.io/acme/jobs/4001';
  assert.equal(embeddedPosting(['https://cdn.example.com/app.js', 'https://job-boards.greenhouse.io/embed/job_app?for=acme&token=4001'], company), board);
  assert.equal(embeddedPosting(['https://boards.greenhouse.io/embed/job_board/js?for=acme'], company + '?gh_jid=4001'), board);
  for (const none of [[[], company + '?gh_jid=4001'], [['https://boards.greenhouse.io/embed/job_board/js?for=acme'], company], [['https://boards.greenhouse.io/embed/job_app?for=acme&token=x'], company], [['https://evil.example/embed/job_app?for=acme&token=4001'], company]]) {
    assert.equal(embeddedPosting(...none), '', JSON.stringify(none));
  }
});

test('the standard answers of the server fill the yes and no groups and the countries list of the page', () => {
  const group = (type, legend, name, labels) => h('fieldset', {},
    h('legend', {}, legend),
    ...labels.map((l) => h('label', {}, h('input', { type, name, value: l.toLowerCase() }), h('span', {}, l))));
  const page = () => h('div', {}, h('form', {},
    group('radio', 'Will you now or in the future require sponsorship?', 'spons', ['Yes', 'No']),
    group('radio', 'Are you legally authorized to work in the country of this role?', 'auth', ['Yes', 'No']),
    group('checkbox', 'Countries you anticipate working in', 'where', ['United Kingdom', 'France']),
    group('radio', 'Are you authorized to work in those locations?', 'whereAuth', ['Yes', 'No']),
    group('radio', 'Will you require sponsorship for those locations?', 'whereSpons', ['Yes', 'No']),
    group('radio', 'Open to relocation?', 'reloc', ['Yes', 'No']),
    group('radio', 'Have you ever been employed by Acme?', 'former', ['Yes', 'No']),
    group('radio', 'Have you previously applied to Acme?', 'applied', ['Yes', 'No'])));
  const rows = [
    { answers: { spons: ['Yes'], auth: ['No'] }, chosen: { spons: 'yes', auth: 'no' } },
    { answers: { spons: ['No'], auth: ['Yes'] }, chosen: { spons: 'no', auth: 'yes' } },
    { answers: { where: ['United Kingdom'], whereAuth: ['Yes'], whereSpons: ['No'] }, chosen: { where: 'united kingdom', whereAuth: 'yes', whereSpons: 'no' } },
    { answers: { where: ['United Kingdom', 'France'] }, chosen: { where: 'united kingdom,france' } },
    { answers: { reloc: ['Yes'] }, chosen: { reloc: 'yes' } },
    { answers: { former: ['Yes'] }, chosen: { former: 'yes' } },
    { answers: { applied: ['Yes'] }, chosen: { applied: 'yes' } },
  ];
  for (const row of rows) {
    const answers = Object.entries(row.answers).map(([key, values]) => ({ key, value: values[0], values, source: 'my_data', note: '' }));
    const entries = plan(collect(docOf(page())).fields, { answers, left: [] }).filter((e) => e.key in row.answers);
    assert.deepEqual(Object.fromEntries(entries.map((e) => [e.key, e.options.join(',')])), row.chosen);
    for (const e of entries) assert.equal(e.action, e.key === 'where' ? 'check' : 'select', e.key);
  }
});

const startSearchField = (optionTexts, many = false) => {
  const clock = { elapsed: 0, typedAt: null };
  const clicked = [];

  class FakeInput {
    constructor() {
      this.tagName = 'INPUT';
      this.parentElement = null;
      this.text = '';
    }
    get ownerDocument() { return doc; }
    get value() { return this.text; }
    set value(v) { this.text = v; }
    getAttribute(name) { return name === 'role' ? 'combobox' : null; }
    focus() {}
    dispatchEvent(ev) {
      if (ev.type === 'input') clock.typedAt = this.text ? clock.elapsed : null;
      return true;
    }
    click() {}
  }

  const makeOption = (text) => ({
    tagName: 'DIV',
    textContent: text,
    parentElement: null,
    get ownerDocument() { return doc; },
    getAttribute: () => null,
    getClientRects: () => [{}],
    dispatchEvent: () => true,
    click: () => { clicked.push(text); },
  });

  const options = optionTexts.map(makeOption);
  const input = new FakeInput();
  const doc = {
    defaultView: { HTMLInputElement: FakeInput, Event: class { constructor(type) { this.type = type; } }, MouseEvent: class { constructor(type) { this.type = type; } } },
    querySelectorAll: (sel) => (sel === '[role="option"]' && clock.typedAt !== null && clock.elapsed - clock.typedAt >= 600 ? options : []),
  };

  const ctx = vm.createContext({ setTimeout: (...a) => setTimeout(...a), console });
  for (const f of ['plan.js', 'dom.js', 'fill.js']) vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), ctx);

  const run = async (value, ...more) => {
    const entry = { key: 'location', label: 'Location', action: 'combo', value, values: [value, ...more] };
    const pending = vm.runInContext('SiftyFill', ctx).apply(entry, { node: { raw: input }, many });
    let done = null;
    pending.then((r) => { done = r; });
    for (let i = 0; i < 100 && !done; i++) {
      await new Promise((r) => setImmediate(r));
      clock.elapsed += 50;
      mock.timers.tick(50);
    }
    await new Promise((r) => setImmediate(r));
    return JSON.parse(JSON.stringify(done));
  };

  return { input, clicked, run };
};

test('a search field gets the suggestion that appears after typing, never one that lacks a word of the answer', async () => {
  mock.timers.enable({ apis: ['setTimeout'] });
  try {
    const found = startSearchField(['Paris, Texas, United States', 'Paris, \u00cele-de-France, France']);
    const filled = await found.run('Paris, France');
    assert.equal(filled.action, 'combo');
    assert.deepEqual(found.clicked, ['Paris, \u00cele-de-France, France']);

    const missing = startSearchField(['Paris, Texas, United States', 'Lyon, France']);
    const left = await missing.run('Paris, France');
    assert.deepEqual([left.action, left.reason], ['choose', 'Choose: Paris, France']);
    assert.deepEqual(missing.clicked, []);
    assert.equal(missing.input.value, '');

    const several = startSearchField(['Spanish', 'English', 'French (Canada)', 'French'], true);
    const spoken = await several.run('English', 'French');
    assert.equal(spoken.action, 'combo');
    assert.deepEqual(several.clicked, ['English', 'French']);

    const partial = startSearchField(['Spanish', 'English'], true);
    const some = await partial.run('English', 'Klingon');
    assert.deepEqual([some.action, some.reason], ['choose', 'Choose: Klingon']);
    assert.deepEqual(partial.clicked, ['English']);

    const single = startSearchField(['Spanish', 'English', 'French']);
    const first = await single.run('English', 'French');
    assert.equal(first.action, 'combo');
    assert.deepEqual(single.clicked, ['English']);
  } finally {
    mock.timers.reset();
  }
});

const pageContext = vm.createContext({ URL });
for (const f of ['plan.js', 'pages.js', 'submit.js', 'dom.js']) vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), pageContext);
const SiftySubmit = vm.runInContext('SiftySubmit', pageContext);
const SiftyDom = vm.runInContext('SiftyDom', pageContext);
const plain = (v) => JSON.parse(JSON.stringify(v));

const pageView = {
  atob: (s) => atob(s),
  Event: class { constructor(type) { this.type = type; } },
  File: class { constructor(parts, name, options) { this.parts = parts; this.name = name; this.type = options.type; } },
  DataTransfer: class { constructor() { this.files = []; this.items = { add: (f) => this.files.push(f) }; } },
};

class Piece {
  constructor(cls, own = {}, kids = []) {
    Object.assign(this, { cls, own, kids, parentElement: null, tagName: own.tag || 'DIV' });
    kids.forEach((k) => { k.parentElement = this; });
  }
  get textContent() { return this.own.text || ''; }
  get value() { return this.own.typed || ''; }
  getAttribute(n) { return this.own.attrs && n in this.own.attrs ? this.own.attrs[n] : null; }
  is(sel) {
    const classes = [...sel.matchAll(/\[class\*="([^"]+)"\]/g)].map((m) => m[1]);
    return classes.length ? classes.some((c) => this.cls.includes(c)) : ['INPUT', 'SELECT', 'TEXTAREA'].includes(this.tagName) || this.getAttribute('role') === 'combobox';
  }
  querySelectorAll(sel) { return this.kids.flatMap((k) => (k.is(sel) ? [k] : []).concat(k.querySelectorAll(sel))); }
  closest(sel) { return this.is(sel) ? this : this.parentElement && this.parentElement.closest(sel); }
}

const searchField = ({ chips = [], typed = '', open = false, neighbour = false }) => {
  const input = new Piece('select__input', { tag: 'INPUT', typed, attrs: { role: 'combobox', 'aria-expanded': String(open) } });
  const list = open ? [new Piece('select__option', { text: 'English' }), new Piece('select__option', { text: 'French' })] : [];
  const own = new Piece('select__value-container--is-multi', {}, [...chips.map((c) => new Piece('select__multi-value__label', { text: c })), new Piece('select__input-container', {}, [input]), ...list]);
  if (neighbour) {
    const other = new Piece('select__input', { tag: 'INPUT', attrs: { role: 'combobox' } });
    new Piece('select', {}, [own, new Piece('select__value-container', {}, [new Piece('select__single-value', { text: 'No' }), other])]);
  }
  const wrapped = SiftyDom.wrap(input);
  const el = h('input', { role: 'combobox', name: 'languages', required: true });
  el.value = () => wrapped.value();
  el.many = () => wrapped.many();
  return h('label', {}, 'Languages', el);
};

const applyForm = ({ name = 'Ada Example', statement = false, languages = null, refuseFiles = false, extra = [] } = {}) => {
  const log = { presses: [], clicked: [], files: [], events: [] };
  const box = (key, text, extra) => h('label', {}, h('input', { type: 'checkbox', name: key, ...extra }), h('span', {}, text));
  const root = h('div', {},
    h('form', {},
      h('label', {}, 'Full name', h('input', { type: 'text', name: 'name', required: true, value: name })),
      h('label', {}, 'City', h('input', { type: 'text', name: 'city' })),
      ...(languages ? [searchField(languages)] : []),
      h('label', {}, 'Resume', h('input', { type: 'file', name: 'resume', required: true })),
      h('label', {}, 'Cover letter', h('input', { type: 'file', name: 'cover' })),
      box('privacy', 'I agree to the privacy policy', { required: true }),
      box('news', 'Send me job news', {}),
      ...(statement ? [box('truth', 'I confirm the information is true', { required: true })] : []),
      ...extra,
      h('button', { type: 'button' }, 'Cancel'),
      h('button', { type: 'submit' }, 'Submit application')));
  for (const el of root.all().filter((n) => n.tag === 'input' || n.tag === 'button')) {
    const own = el.attrs;
    el.raw = {
      ownerDocument: { defaultView: pageView },
      get checked() { return !!own.checked; },
      click() {
        if (own.type === 'checkbox') own.checked = !own.checked;
        (own.type === 'submit' ? log.presses : log.clicked).push(own.name || el.text());
      },
      set files(list) {
        if (refuseFiles) throw new Error('the page refused the file');
        own.value = 'C:\\fakepath\\' + list[0].name;
        log.files.push({ field: own.name, name: list[0].name, bytes: list[0].parts[0].length });
      },
      dispatchEvent(ev) { log.events.push(own.name + ':' + ev.type); },
    };
  }
  const named = (key) => root.all().find((n) => n.attrs.name === key);
  return { root, log, ticked: (key) => !!named(key).attrs.checked, fileValue: (key) => named(key).attrs.value || '' };
};

const serverAnswer = (extra = {}) => ({
  answers: [{ key: 'name', value: 'Ada Example', source: 'my_data', note: '' }],
  left: [
    { key: 'resume', reason: 'Attach your CV to the form yourself', role: 'cv' },
    { key: 'cover', reason: 'Attach this file to the form yourself' },
    { key: 'privacy', reason: 'Your consent', role: 'consent' },
    { key: 'news', reason: 'Your consent', role: 'consent' },
    { key: 'truth', reason: 'Sifty has no answer for this yet' },
  ],
  ...extra,
});

const posting = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001';
const cvFile = { name: 'cv.pdf', type: 'application/pdf', data: btoa('%PDF-1.4 invented bytes') };

const runPage = (form, options = {}) => {
  const outcomes = [];
  const filled = [];
  const result = SiftySubmit.run({
    mode: 'submit',
    data: serverAnswer(),
    found: collect(docOf(form.root)),
    expected: posting,
    href: () => posting + '/apply',
    stopped: () => false,
    read: () => collect(docOf(form.root)),
    controls: () => docOf(form.root).controls(),
    cv: async () => cvFile,
    wait: async () => {},
    report: async (o) => { outcomes.push(o); },
    filled: (list) => { filled.push(...list); },
    ...options,
  });
  return result.then((r) => ({ result: plain(r), outcomes: plain(outcomes), filled: plain(filled) }));
};

const startBrowser = (options = {}) => {
  const forms = {};
  const pages = [];
  const w = startWorker('http://localhost:5173', {
    fetch: async () => {
      await options.gate;
      return { status: 200, ok: true, headers: { get: (n) => (n === 'Content-Type' ? 'application/pdf' : 'attachment; filename=cv.pdf') }, arrayBuffer: async () => new TextEncoder().encode('%PDF-1.4 invented bytes').buffer };
    },
    page: (tabId, mode) => {
      forms[tabId] = forms[tabId] || applyForm();
      const here = () => w.calls.tabs[tabId];
      pages.push(runPage(forms[tabId], {
        mode,
        expected: require('./pages.js').postingAddress(here()),
        href: here,
        cv: () => w.fromPage({ kind: 'cv' }, tabId),
        report: (o) => w.fromPage({ kind: 'outcome', ...o }, tabId),
      }));
    },
  });
  return { w, forms, pages };
};

const sifty = 'http://localhost:5173';
const modesInjected = (calls) => calls.injected.filter((o) => o.func).map((o) => o.args[0]);

test('a submit control is pressed only on a Submit application request, never by Auto-fill or the button', async () => {
  const b = startBrowser();
  const { w, forms } = b;
  const quiet = (form) => assert.deepEqual([form.log.presses, form.log.clicked, form.log.files, form.ticked('privacy'), form.ticked('news')], [[], [], [], false, false]);

  w.calls.click({ id: 3 });
  await w.settle();
  const fillOpened = w.send({ kind: 'fill', url: posting }, sifty);
  await w.settle();
  await w.loaded(posting + '/apply');
  assert.deepEqual(await fillOpened, { opened: true });
  assert.deepEqual(modesInjected(w.calls), ['fill', 'fill']);
  await Promise.all(b.pages);
  quiet(forms[3]);
  quiet(forms[7]);

  let letGo;
  const held = startBrowser({ gate: new Promise((r) => { letGo = r; }) });
  const second = held.w;
  second.calls.click({ id: 3 });
  const filled = second.send({ kind: 'fill', url: posting }, sifty);
  await second.settle();
  await second.loaded(posting + '/apply');
  await filled;
  const first = await second.send({ kind: 'submit', url: posting }, sifty);
  const again = await second.send({ kind: 'submit', url: posting }, sifty);
  assert.deepEqual([first, again], [{ started: true }, { error: 'busy' }]);
  assert.deepEqual(await second.send({ kind: 'status', url: posting }, sifty), { running: true });
  letGo();
  await Promise.all(held.pages);
  assert.deepEqual(held.forms[7].log.presses, ['Submit application']);
  assert.equal((await second.send({ kind: 'status', url: posting }, sifty)).pressed, true);

  const other = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000002';
  const moved = startBrowser();
  const opened = moved.w.send({ kind: 'fill', url: other }, sifty);
  await moved.w.settle();
  await moved.w.loaded(other + '/apply');
  await opened;
  await Promise.all(moved.pages);
  moved.w.calls.tabs[7] = 'https://login.example.com/sso';
  const pending = moved.w.send({ kind: 'submit', url: other }, sifty);
  assert.deepEqual(await moved.w.send({ kind: 'submit', url: other }, sifty), { error: 'busy' });
  await moved.w.settle();
  await moved.w.loaded('https://login.example.com/sso', 8);
  assert.deepEqual(await pending, { error: 'moved' });
  await Promise.all(moved.pages);
  assert.deepEqual(moved.forms[7].log.presses, []);
  assert.equal(moved.forms[8], undefined);

  const form = applyForm();
  let at = posting + '/apply';
  const wandered = await runPage(form, { cv: async () => { at = 'https://example.com/elsewhere'; return cvFile; }, href: () => at });
  assert.deepEqual([wandered.result, form.log.presses], [{ pressed: false, reason: 'the page changed' }, []]);
});

test('a submit request presses nothing while a required field is empty, and only from the Sifty address', async () => {
  const empty = applyForm({ name: '' });
  const missing = await runPage(empty, { data: serverAnswer({ answers: [] }) });
  assert.deepEqual([missing.result, missing.outcomes, empty.log.presses], [{ pressed: false, reason: 'Full name need you' }, [{ pressed: false, reason: 'Full name need you' }], []]);

  const drafted = applyForm();
  const unsure = await runPage(drafted, { data: serverAnswer({ answers: [{ key: 'name', value: 'Ada Example', source: 'drafted', note: '', confirm: true }] }) });
  assert.deepEqual([unsure.result, drafted.log.presses], [{ pressed: false, reason: 'Full name need you' }, []]);

  const relocation = applyForm({ extra: [h('label', {}, 'Open to relocation?', h('input', { type: 'text', name: 'reloc', required: true }))] });
  const reason = 'Left to you: relocation is not set in your profile';
  const unset = await runPage(relocation, { data: serverAnswer({ left: serverAnswer().left.concat([{ key: 'reloc', reason }]) }) });
  assert.deepEqual([unset.result, unset.outcomes, relocation.log.presses], [{ pressed: false, reason: 'Open to relocation? need you' }, [{ pressed: false, reason: 'Open to relocation? need you' }], []]);

  const statement = applyForm({ statement: true });
  const stopped = await runPage(statement);
  assert.deepEqual(stopped.result, { pressed: false, reason: 'I confirm the information is true need you' });
  assert.deepEqual(stopped.filled, [{ key: 'resume', source: 'files' }, { key: 'privacy', source: 'ticked' }]);
  assert.deepEqual([statement.ticked('privacy'), statement.ticked('news'), statement.ticked('truth'), statement.log.presses], [true, false, false, []]);

  const clean = applyForm();
  const sent = await runPage(clean);
  assert.deepEqual([sent.result, sent.outcomes], [{ pressed: true }, [{ pressed: true }]]);
  assert.deepEqual(sent.filled, [{ key: 'resume', source: 'files' }, { key: 'privacy', source: 'ticked' }]);
  assert.deepEqual([clean.ticked('privacy'), clean.ticked('news'), clean.log.presses], [true, false, ['Submit application']]);
  assert.deepEqual(clean.log.files, [{ field: 'resume', name: 'cv.pdf', bytes: 23 }]);
  assert.deepEqual([clean.fileValue('cover'), clean.log.events], ['', ['resume:input', 'resume:change']]);

  const consentAlso = (...keys) => serverAnswer({ left: serverAnswer().left.concat(keys.map((key) => ({ key, reason: 'Your consent', role: 'consent' }))) });
  const markedOnItsOwn = applyForm({ extra: [
    h('label', { for: 'why' }, 'Why do you want to work here? *'),
    h('textarea', { id: 'why', name: 'why', value: 'The team and the product' }),
    h('label', {}, h('input', { type: 'checkbox', name: 'policy' }), h('span', {}, 'I agree to the processing of my personal data *')),
    h('label', {}, h('input', { type: 'checkbox', name: 'jobs' }), h('span', {}, 'I agree to receive job news by e-mail')),
  ] });
  const own = await runPage(markedOnItsOwn, { data: consentAlso('policy', 'jobs') });
  assert.deepEqual([own.result, markedOnItsOwn.ticked('policy'), markedOnItsOwn.ticked('jobs'), markedOnItsOwn.log.presses], [{ pressed: true }, true, false, ['Submit application']]);

  const askedAbove = applyForm({ extra: [
    h('fieldset', {}, h('legend', {}, 'Do you agree to the privacy policy? *'), h('label', {}, h('input', { type: 'checkbox', name: 'policy' }), h('span', {}, 'I agree'))),
  ] });
  const heading = await runPage(askedAbove, { data: consentAlso('policy') });
  assert.deepEqual([heading.result, askedAbove.ticked('policy'), askedAbove.log.presses], [{ pressed: true }, true, ['Submit application']]);

  const chosen = applyForm({ languages: { chips: ['English', 'French'] } });
  const withChips = await runPage(chosen);
  assert.deepEqual([withChips.result, chosen.log.presses], [{ pressed: true }, ['Submit application']]);

  const unchosen = applyForm({ languages: { typed: 'Eng', open: true, neighbour: true } });
  const withoutChips = await runPage(unchosen);
  assert.deepEqual([withoutChips.result, unchosen.log.presses], [{ pressed: false, reason: 'Languages need you' }, []]);

  const noCv = applyForm();
  const refused = await runPage(noCv, { cv: async () => ({ error: 'nocv' }) });
  assert.deepEqual([refused.result, noCv.log.presses, noCv.log.files, refused.filled], [{ pressed: false, reason: 'mark your CV in Profile › Files' }, [], [], []]);

  const jammed = applyForm({ refuseFiles: true });
  const unattached = await runPage(jammed);
  assert.deepEqual([unattached.result, jammed.log.presses, unattached.filled], [{ pressed: false, reason: 'Resume need you' }, [], [{ key: 'privacy', source: 'ticked' }]]);

  const signedOut = applyForm();
  const unsigned = await runPage(signedOut, { cv: async () => ({ error: 'http', status: 401 }) });
  assert.deepEqual([unsigned.result, signedOut.log.presses, signedOut.log.files], [{ pressed: false, reason: 'sign in to Sifty' }, [], []]);

  const b = startBrowser();
  for (const origin of ['https://evil.example', 'http://localhost:5174']) {
    assert.deepEqual(await b.w.send({ kind: 'submit', url: posting }, origin), { error: 'refused' });
  }
  assert.equal(b.w.calls.created.length, 0);

  const started = b.w.send({ kind: 'submit', url: posting }, sifty);
  await b.w.settle();
  await b.w.loaded(posting + '/apply');
  assert.deepEqual(await started, { started: true });
  await Promise.all(b.pages);
  assert.deepEqual(b.forms[7].log.presses, ['Submit application']);
  assert.deepEqual(b.forms[7].log.files.map((f) => f.name), ['cv.pdf']);
  const refusedAgain = await b.w.send({ kind: 'submit', url: posting }, sifty);
  assert.equal(refusedAgain.error, 'pressed');
  assert.match(refusedAgain.at, /^\d{4}-\d\d-\d\dT/);
  assert.equal(b.w.calls.created.length, 1);
  assert.deepEqual(b.forms[7].log.presses, ['Submit application']);
  assert.deepEqual(await b.w.send({ kind: 'submit', url: posting, repeat: true }, sifty), { started: true });
  await Promise.all(b.pages);
  assert.deepEqual(b.forms[7].log.presses, ['Submit application', 'Submit application']);
});

test('a Sifty page on any listed address is answered from that address, an unlisted one is told so and opens nothing', async () => {
  const first = 'http://127.0.0.1:5101';
  const second = 'http://localhost:5102';
  const fetched = [];
  const w = startWorker([first, second, 'http://example.com', 'https://127.0.0.1.example.com'], {
    fetch: async (url) => {
      fetched.push(url);
      return { status: 200, ok: true, json: async () => ({}), headers: { get: () => null }, arrayBuffer: async () => new TextEncoder().encode('%PDF-1.4 invented bytes').buffer };
    },
  });
  const board = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001';
  const other = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000002';
  const third = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000003';

  assert.equal((await w.send({ kind: 'ping' }, first)).version, manifest.version);
  assert.equal((await w.send({ kind: 'ping' }, second)).version, manifest.version);

  const filled = w.send({ kind: 'fill', url: board }, second);
  await w.settle();
  await w.loaded(board + '/apply', 7);
  assert.deepEqual(await filled, { opened: true });
  await w.fromPage({ kind: 'ask', body: {} }, 7);
  assert.deepEqual(fetched, [second + '/api/extension/fill']);

  fetched.length = 0;
  w.calls.click({ id: 3 });
  await w.settle();
  await w.fromPage({ kind: 'ask', body: {} }, 3);
  assert.deepEqual(fetched, [first + '/api/extension/fill']);

  const created = w.calls.created.length;
  const injected = w.calls.injected.length;
  const tried = async (kind, url, origin) => {
    const answer = w.send({ kind, url }, origin);
    await w.settle();
    await w.loaded(url + '/apply', 8);
    return answer;
  };
  assert.deepEqual(await w.send({ kind: 'ping' }, 'http://localhost:5103'), { error: 'address' });
  assert.deepEqual(await tried('fill', board, 'http://localhost:5103'), { error: 'refused' });
  assert.deepEqual(await tried('submit', third, 'http://localhost:5103'), { error: 'refused' });
  for (const origin of ['http://example.com', 'https://127.0.0.1.example.com']) {
    assert.deepEqual(await w.send({ kind: 'ping' }, origin), { error: 'refused' }, origin);
    assert.deepEqual(await tried('fill', board, origin), { error: 'refused' }, origin);
    assert.deepEqual(await tried('submit', third, origin), { error: 'refused' }, origin);
  }
  assert.deepEqual([w.calls.created.length, w.calls.injected.length], [created, injected]);
  assert.deepEqual(await w.send({ kind: 'status', url: third }, second), {});

  fetched.length = 0;
  const submitted = w.send({ kind: 'submit', url: other }, second);
  await w.settle();
  await w.loaded(other + '/apply', 8);
  assert.deepEqual(await submitted, { started: true });
  await w.fromPage({ kind: 'cv' }, 8);
  assert.deepEqual(fetched, [second + '/api/extension/cv']);
});

test("an injection Chrome refuses is reported with Chrome's own text, for fill and for submit", async () => {
  const origin = 'http://localhost:5173';
  const board = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001';
  const reason = 'Cannot access contents of the page. Invented reason.';
  const w = startWorker(origin, { refuse: reason });
  const filled = w.send({ kind: 'fill', url: board }, origin);
  await w.settle();
  await w.loaded(board + '/apply');
  assert.deepEqual(await filled, { error: 'inject', message: reason });
  const created = w.calls.created.length;
  const first = await w.send({ kind: 'submit', url: board }, origin);
  const again = await w.send({ kind: 'submit', url: board }, origin);
  assert.deepEqual([first, again], [{ error: 'inject', message: reason }, { error: 'inject', message: reason }]);
  assert.equal(w.calls.created.length, created);
  assert.deepEqual(await w.send({ kind: 'status', url: board }, origin), {});
});

test('ping says the extension is broken when its folder holds another version or misses a page script, and a fill then injects nothing', async () => {
  const origin = 'http://localhost:5173';
  const board = 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001';
  const ping = (folder) => startWorker(origin, { folder }).send({ kind: 'ping' }, origin);
  const whole = await ping({});
  assert.deepEqual([whole.version, whole.broken], [manifest.version, undefined]);
  assert.equal((await ping({ 'manifest.json': JSON.stringify({ ...manifest, version: '9.9.9' }) })).broken, true);
  assert.equal((await ping({ 'fill.js': null })).broken, true);
  const w = startWorker(origin, { folder: { 'fill.js': null } });
  const filled = w.send({ kind: 'fill', url: board }, origin);
  await w.settle();
  await w.loaded(board + '/apply');
  assert.deepEqual(await filled, { error: 'inject', message: 'The extension needs a reload: press the reload arrow on its card in chrome://extensions.' });
  assert.equal(w.calls.injected.length, 0);
});

test('a custom control is listed for the user and never filled', async () => {
  const note = 'Fill this on the form; Sifty cannot read this control.';
  const page = (...controls) => h('div', {}, h('form', {}, ...controls));
  const experience = h('x-select', { id: 'experience' }, 'Choose');
  const read = collect(docOf(page(
    h('x-spacer', {}),
    h('label', { for: 'experience' }, 'Experience *'), experience,
    h('label', { for: 'hidden' }, 'Hidden one'), h('x-select', { id: 'hidden', hiddenBox: true }),
    h('label', { for: 'wrapped' }, 'Has a field inside'), h('x-wrap', { id: 'wrapped' }, h('input', { type: 'text', name: 'inner' })))));
  assert.deepEqual(read.fields.map((f) => [f.key, f.label, f.control, f.kind, f.required]), [['inner', 'Has a field inside', 'text', 'short_text', false], ['experience', 'Experience', 'custom', 'custom', true]]);
  const left = plan(read.fields, { answers: [], left: [{ key: 'experience', reason: note }, { key: 'inner', reason: 'Sifty has no answer for this yet' }] });
  assert.deepEqual(left.filter((e) => e.key === 'experience').map((e) => [e.action, e.reason]), [['left', note]]);

  const answered = plan(read.fields, { answers: [{ key: 'experience', value: '5 years', source: 'my_data' }, { key: 'experience', extensionKey: 'gender', extensionOptions: ['a'] }], left: [] });
  assert.deepEqual(answered.filter((e) => e.key === 'experience').map((e) => e.action), ['left']);

  const only = collect(docOf(page(h('label', { for: 'a' }, 'Start date'), h('x-date', { id: 'a' }), h('label', { for: 'b' }, 'Level'), h('x-level', { id: 'b' }))));
  assert.deepEqual(only.fields.map((f) => f.label), ['Start date', 'Level']);
  assert.deepEqual(plan(only.fields, { answers: [], left: [] }).map((e) => e.action), ['left', 'left']);

  const widget = (...siblings) => collect(docOf(page(h('div', { class: 'f' }, h('label', {}, 'Experience'), h('select', { name: 'application_experience', required: true, hiddenBox: true }, h('option', { value: 'a' }, '0-2 years')), ...siblings))));
  const behind = widget(h('div', { class: 'nice-select' }, 'Select'));
  assert.deepEqual(behind.fields.map((f) => [f.key, f.label, f.control, f.kind, f.required]), [['application_experience', 'Experience', 'custom', 'custom', true]]);
  const asked = plan(behind.fields, { answers: [{ key: 'application_experience', value: '0-2 years', source: 'my_data' }], left: [{ key: 'application_experience', reason: note }] });
  assert.deepEqual(asked.map((e) => [e.action, e.reason]), [['left', note]]);
  assert.deepEqual([widget().fields.length, widget(h('div', { class: 'nice-select', hiddenBox: true }, 'Select')).fields.length], [0, 0]);

  const form = applyForm({ extra: [h('label', { for: 'level' }, 'Level'), h('x-level', { id: 'level' })] });
  const submitted = await runPage(form);
  assert.deepEqual([submitted.result, form.log.presses, form.log.clicked], [{ pressed: true }, ['Submit application'], ['privacy']]);
});

test('a custom control is outlined in amber on its visible widget, never on the hidden native control, and the outline goes on Close', () => {
  const nice = h('div', { class: 'nice-select' }, 'Select');
  const native = h('select', { name: 'application_experience', hiddenBox: true }, h('option', { value: 'a' }, '0-2 years'));
  const own = h('x-level', { id: 'level' });
  const read = collect(docOf(h('div', {}, h('form', {}, h('div', { class: 'f' }, h('label', {}, 'Experience'), native, nice), h('label', { for: 'level' }, 'Level'), own))));
  assert.deepEqual(['application_experience', 'level'].map((k) => [read.handles[k].kind, read.handles[k].widget.raw === read.handles[k].node.raw]), [['custom', false], ['custom', true]]);
  assert.equal(read.handles.application_experience.widget.raw, nice);

  const b = loadPanel();
  const panel = b.Panel.create(() => {});
  const widget = new b.Fake('div');
  const hidden = new b.Fake('select');
  panel.mark(widget, null, '', 'left');
  assert.deepEqual([widget.style.outline, widget.style.outlineOffset, hidden.style.outline, widget.children.length], ['2px solid #6b5300', '2px', '', 0]);
  panel.close();
  assert.deepEqual([widget.style.outline, widget.style.outlineOffset], ['', '']);
});

class Box {
  constructor(tag, attrs, kids) {
    Object.assign(this, { tagName: tag.toUpperCase(), nodeType: 1, attrs, parentElement: null });
    this.childNodes = kids.map((k) => (typeof k === 'string' ? Object.assign(new Box('#text', {}, []), { nodeType: 3, nodeValue: k }) : k));
    this.childNodes.forEach((k) => { k.parentElement = this; });
  }
  getAttribute(n) { return n in this.attrs ? String(this.attrs[n]) : null; }
  get textContent() { return this.nodeType === 3 ? this.nodeValue : this.childNodes.map((c) => c.textContent).join(''); }
  get children() { return this.childNodes.filter((c) => c.nodeType === 1); }
  get ownerDocument() { return this.parentElement ? this.parentElement.ownerDocument : this.doc; }
  get nextElementSibling() { return this.parentElement.children[this.parentElement.children.indexOf(this) + 1] || null; }
  get previousElementSibling() { return this.parentElement.children[this.parentElement.children.indexOf(this) - 1] || null; }
  get size() { return this.attrs.box || [100, 20]; }
  get offsetWidth() { return this.size[0]; }
  get offsetHeight() { return this.size[1]; }
  getClientRects() { return this.attrs.hiddenBox ? [] : [{ width: this.size[0], height: this.size[1] }]; }
  matches(sel) {
    const control = ['INPUT', 'TEXTAREA', 'SELECT'].includes(this.tagName) || this.getAttribute('role') === 'combobox';
    return sel.startsWith('input, textarea') ? control || this.tagName === 'BUTTON' : sel.startsWith('input:not') ? control : sel === '[role="combobox"]' ? this.getAttribute('role') === 'combobox' : sel === '*';
  }
  closest(sel) { return this.matches(sel) ? this : this.parentElement && this.parentElement.closest ? this.parentElement.closest(sel) : null; }
  querySelectorAll(sel) { return this.children.flatMap((c) => (c.matches(sel) ? [c] : []).concat(c.querySelectorAll(sel))); }
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
  get value() { return this.attrs.value || ''; }
}
const boxes = (...inBody) => {
  const body = new Box('body', {}, inBody);
  const root = new Box('html', {}, [new Box('head', {}, [new Box('title', {}, ['Careers at Example Co'])]), body]);
  root.doc = {
    documentElement: root,
    defaultView: { getComputedStyle: (e) => ({ visibility: e.attrs.invisible ? 'hidden' : 'visible' }) },
    getElementById: (id) => root.querySelectorAll('*').find((e) => e.attrs.id === id) || null,
    querySelectorAll: (sel) => (sel === 'iframe, frame' ? [] : root.querySelectorAll(sel)),
  };
  return { doc: root.doc, body };
};
const bx = (tag, attrs, ...kids) => new Box(tag, attrs, kids);

test('a hidden native list or custom element is listed only with a visible widget and a label of its own, never under the page title, and the outline never lands on the page body', () => {
  const labels = (...inBody) => collect(SiftyDom.page(boxes(...inBody, bx('form', {}, bx('label', {}, 'Name', bx('input', { type: 'text', name: 'name' })))).doc)).fields.map((f) => f.label);
  const native = (attrs, ...after) => bx('div', { class: 'banner' }, bx('select', { id: 'lang', invisible: true, ...attrs }, bx('option', { value: 'en' }, 'English')), ...after);

  assert.deepEqual(labels(native({ 'aria-label': 'Language' }, bx('div', { class: 'sr-only', box: [0, 0] }))), ['Name']);
  assert.deepEqual(labels(native({ 'aria-label': 'Language' }, bx('div', { class: 'sr-only', box: [1, 1] }))), ['Name']);
  assert.deepEqual(labels(native({}, bx('div', { class: 'pick' }, 'English'))), ['Name']);
  assert.deepEqual(labels(native({ 'aria-label': 'Language' }, bx('div', { class: 'pick' }, 'English'))), ['Language', 'Name']);

  assert.deepEqual(labels(bx('x-pick', { box: [0, 0], 'aria-label': 'Level' })), ['Name']);
  assert.deepEqual(labels(bx('x-pick', {})), ['Name']);
  assert.deepEqual(labels(bx('x-pick', { 'aria-label': 'Level' })), ['Name', 'Level']);

  const empty = bx('div', { class: 'sr-only', box: [0, 0] });
  const lone = bx('div', { box: [4, 4] });
  const card = bx('div', {}, lone);
  const shown = bx('div', { class: 'pick' });
  boxes(empty, card, shown);
  assert.deepEqual([SiftyDom.outlineTarget(empty, empty), SiftyDom.outlineTarget(lone, lone) === card, SiftyDom.outlineTarget(shown, shown) === shown], [null, true, true]);
});

test('the panel button is 36 px tall and the unmatched note keeps the fragment margins on any host page', () => {
  const css = openPanel(sampleModel({ unmatched: true })).b.host().shadow.children.find((c) => c.tagName === 'STYLE').textContent;
  const rule = (selector) => {
    const body = css.split('}').map((r) => r.trim()).find((r) => r.startsWith(selector + '{')) || selector + '{';
    return Object.fromEntries(body.slice(selector.length + 1).split(';').filter(Boolean).map((d) => [d.slice(0, d.indexOf(':')).trim(), d.slice(d.indexOf(':') + 1).trim()]));
  };
  const btn = rule('.btn');
  const [pad, line] = [parseFloat(btn.padding), parseFloat(btn.font.split('/')[1])];
  const content = Math.max(parseFloat(btn['min-height']) - (rule('*,*::before,*::after')['box-sizing'] === 'border-box' ? 2 * pad : 0), line);
  assert.deepEqual([btn.font.startsWith('500 14px/20px'), btn.padding, 2 * pad + content], [true, '8px 14px', 36]);
  assert.equal(rule('.msg').margin, '14px 0');
});

test('the panel clips a long list to its rounded shape and keeps a 20 px band under the scroll area', () => {
  const css = openPanel(sampleModel({ unmatched: true })).b.host().shadow.children.find((c) => c.tagName === 'STYLE').textContent;
  const rule = (selector) => {
    const body = css.split('}').map((r) => r.trim()).find((r) => r.startsWith(selector + '{')) || selector + '{';
    return Object.fromEntries(body.slice(selector.length + 1).split(';').filter(Boolean).map((d) => [d.slice(0, d.indexOf(':')).trim(), d.slice(d.indexOf(':') + 1).trim()]));
  };
  const [panel, scroll] = [rule('.sp'), rule('.sp-body')];
  const inside = parseFloat(scroll.padding.split(/\s+/)[2] || 0);
  assert.deepEqual([panel.overflow, scroll.overflow, inside, parseFloat(panel['padding-bottom']) + inside], ['hidden', 'auto', 0, 20]);
});

const loadPanel = ({ width = 1440, height = 900, globals = {} } = {}) => {
  const heard = {};
  const win = {
    innerWidth: width,
    innerHeight: height,
    addEventListener: (type, f) => { (heard[type] = heard[type] || []).push(f); },
    removeEventListener: (type, f) => { heard[type] = (heard[type] || []).filter((g) => g !== f); },
    fire: (type, event = {}) => (heard[type] || []).slice().forEach((f) => f(event)),
    getComputedStyle: (el, pseudo) => ({ content: pseudo && el.attrs['data-after'] ? { yes: '"*"', clear: '""' }[el.attrs['data-after']] : 'none', display: el.style.display || (el.tagName === 'SPAN' ? 'inline' : 'block') }),
  };
  class Text { constructor(s) { this.nodeType = 3; this.nodeValue = s; this.textContent = s; } }
  class Fake {
    constructor(tag) {
      Object.assign(this, { tagName: tag.toUpperCase(), nodeType: 1, childNodes: [], parentElement: null, attrs: {}, on: {}, className: '' });
      const props = {};
      this.style = { props, outline: '', outlineOffset: '', cssText: '', setProperty: (k, v) => { props[k] = v; } };
    }
    get textContent() { return this.childNodes.map((c) => c.textContent).join(''); }
    set textContent(t) { this.childNodes = t === '' ? [] : [new Text(t)]; }
    get children() { return this.childNodes.filter((c) => c.nodeType === 1); }
    getAttribute(n) { return n in this.attrs ? this.attrs[n] : null; }
    setAttribute(n, v) { this.attrs[n] = String(v); }
    appendChild(c) { if (c.remove) c.remove(); this.childNodes.push(c); c.parentElement = this; return c; }
    append(...cs) { cs.forEach((c) => this.appendChild(c)); }
    remove() { if (this.parentElement) this.parentElement.childNodes = this.parentElement.childNodes.filter((c) => c !== this); this.parentElement = null; }
    attachShadow() { this.shadow = new Fake('#shadow'); this.shadow.host = this; return this.shadow; }
    closest(tag) { for (let p = this; p; p = p.parentElement) if (p.tagName === tag.toUpperCase()) return p; return null; }
    addEventListener(type, f) { (this.on[type] = this.on[type] || []).push(f); }
    click() { (this.on.click || []).forEach((f) => f({})); }
    after(c) { const sibs = this.parentElement.childNodes; if (c.remove) c.remove(); sibs.splice(sibs.indexOf(this) + 1, 0, c); c.parentElement = this.parentElement; }
    getBoundingClientRect() {
      const place = this.parentElement.host.style.props;
      const [width, height] = this.className === 'bar' ? [150, 40] : [360, 420];
      const right = win.innerWidth - parseFloat(place['--r'] || 16);
      const top = parseFloat(place['--t'] || 16);
      return { left: right - width, right, top, bottom: top + height, width, height };
    }
  }
  const doc = { createElement: (t) => new Fake(t), createElementNS: (_, t) => new Fake(t), documentElement: new Fake('html'), body: new Fake('body') };
  const ctx = vm.createContext({ window: win, document: doc, URL, ...globals });
  for (const f of ['plan.js', 'pages.js', 'dom.js', 'fill.js', 'panel.js']) vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), ctx);
  const Panel = vm.runInContext('SiftyPanel', ctx);
  const Dom = vm.runInContext('SiftyDom', ctx);
  const host = () => doc.documentElement.childNodes[0];
  const shown = () => host().shadow.children.filter((c) => c.tagName !== 'STYLE');
  return { win, doc, Panel, Dom, Fake, host, shown };
};

const everything = (n) => [n, ...(n.childNodes || []).flatMap(everything), ...(n.shadow ? everything(n.shadow) : [])];
const withClass = (n, cls) => everything(n).filter((x) => x.className && x.className.split(' ').includes(cls));
const labelled = (root, label) => everything(root).find((n) => n.attrs && n.attrs['aria-label'] === label);
const entry = (label, action, extra = {}) => ({ key: label, label, action, ...extra });
const sampleModel = (extra = {}) => ({
  status: '',
  tone: '',
  entries: [entry('Full name', 'fill', { source: 'my_data' }), entry('Country', 'kept', { source: 'page' }), entry('Resume', 'attach', { reason: 'Attach this yourself' }),
    entry('Experience', 'left', { reason: 'Fill this on the form; Sifty cannot read this control.' }), entry('Privacy notice', 'consent', { reason: 'Your consent' })],
  vacancy: null,
  open: 'http://localhost:5173/',
  unmatched: false,
  company: '',
  ...extra,
});
const openPanel = (model, options) => {
  const b = loadPanel(options);
  const panel = b.Panel.create(() => {});
  panel.render(model);
  return { b, panel, view: b.shown()[0] };
};

test('the panel links a matched page to its vacancy and an unmatched page to an Inbox search', () => {
  const { companyOf } = require('./pages.js');
  const matched = openPanel(sampleModel({ vacancy: { id: 7, profile: 2, title: 'Platform Engineer', company: 'Fernhill Labs', list: 'Shortlist' } })).view;
  const link = withClass(matched, 'btn')[0];
  assert.deepEqual([link.textContent, link.href, link.target], ['Open in Sifty ↗', 'http://localhost:5173/?vacancy=7&profile=2', '_blank']);
  assert.equal(withClass(matched, 'vc')[0].textContent, 'Fernhill Labs · Shortlist');
  assert.equal(withClass(openPanel(sampleModel({ vacancy: { id: 7, title: 'Platform Engineer', company: 'Fernhill Labs', list: 'Inbox' } })).view, 'btn')[0].href, 'http://localhost:5173/?vacancy=7');

  const posting = (organization) => ({ '@type': 'JobPosting', title: 'Platform Engineer', hiringOrganization: organization });
  const graph = JSON.stringify({ '@context': 'https://schema.org', '@graph': [{ '@type': 'WebSite', name: 'Jobboard' }, posting({ '@type': 'Organization', name: 'Fernhill Labs' })] });
  const listed = JSON.stringify([posting('Northwind Games')]);
  const pages = [['Northwind Games', 'https://x.example/jobs/1', 'Northwind Games', []], ['', 'https://jobs.lever.co/fernhill/0a1b2c3d', 'fernhill', ['not json']], ['', 'https://careers.fernhilllabs.example/jobs/1', 'fernhilllabs', []],
    ['Jobboard', 'https://jobboard.example/jobs/1583809-engineer', 'Fernhill Labs', [graph]], ['', 'https://jobs.hiringhost.example/northwind/engineer', 'Northwind Games', ['not json', listed]],
    ['', 'https://jobs.hiringhost.example/fernhill/apply', 'Fernhill Labs', [], 'Apply - Senior Product Manager - Fernhill Labs'],
    ['Jobboard', 'https://jobboard.example/jobs/1', 'Northwind Games', [], 'Backend Engineer at Northwind Games | Jobboard'],
    ['Jobboard', 'https://jobboard.example/jobs/2', 'Fernhill Labs', [], 'Data Engineer - Fernhill Labs - Jobboard'],
    ['', 'https://jobs.lever.co/fernhill/0a1b2c3d', 'fernhill', [], 'Fernhill Labs - Data Engineer - Remote'],
    ['', 'https://careers.fernhilllabs.example/jobs/3', 'fernhilllabs', [], 'Senior Engineer - Remote']];
  for (const [site, href, want, structured, title] of pages) {
    const company = companyOf(site, href, structured, title);
    const view = openPanel(sampleModel({ unmatched: true, company })).view;
    const find = withClass(view, 'btn')[0];
    assert.deepEqual([company, find.textContent, new URL(find.href).searchParams.get('search')], [want, 'Find in Sifty ↗', want], href);
    assert.ok(view.textContent.includes('This page is not linked to a vacancy in Sifty'), href);
    assert.ok(!/copy/i.test(view.textContent), href);
  }
  assert.ok(!/copy|not linked/i.test(matched.textContent));
});

test('a field the page filled is listed as Already on the page', () => {
  const opt = (value, label, extra = {}) => h('option', { value, ...extra }, label);
  const root = h('div', {}, h('form', {},
    h('label', {}, 'City', h('input', { type: 'text', name: 'city', value: 'Lisbon' })),
    h('label', {}, 'Country', h('select', { name: 'country' }, opt('', 'Select'), opt('de', 'Germany', { selected: true }), opt('fr', 'France'))),
    h('label', {}, 'Level', h('select', { name: 'level' }, opt('', 'Select'), opt('a', 'Junior'), opt('b', 'Senior', { chosen: true }))),
    h('label', {}, 'Region', h('select', { name: 'region' }, opt('eu', 'Europe', { chosen: true }), opt('na', 'America'))),
    h('label', {}, 'Phone', h('input', { type: 'text', name: 'phone' }))));
  const { fields } = collect(docOf(root));
  const by = Object.fromEntries(fields.map((f) => [f.key, f.value]));
  assert.deepEqual(by, { city: 'Lisbon', country: 'Germany', level: 'Senior', region: '', phone: '' });

  const entries = plan(fields, { answers: [{ key: 'region', value: 'Europe', source: 'my_data' }], left: [{ key: 'phone', reason: 'Sifty has no answer for this yet' }] });
  const view = openPanel(sampleModel({ entries })).view;
  const rows = (title) => labelled(view, title);
  const lines = (title) => withClass(rows(title), 'rows')[0].children.map((li) => li.textContent);
  assert.deepEqual(lines('Filled'), ['CityAlready on the page', 'CountryAlready on the page', 'LevelAlready on the page', 'RegionMy data']);
  assert.deepEqual(lines('For you'), ['PhoneSifty has no answer for this yet']);
  for (const title of ['Filled', 'For you']) assert.equal(withClass(rows(title), 'n')[0].textContent, String(lines(title).length), title);
  assert.deepEqual(entries.filter((e) => e.action === 'kept').map((e) => e.key), ['city', 'country', 'level']);
});

test('the panel folds to a bar, moves, and leaves the page usable', () => {
  const b = loadPanel();
  const panel = b.Panel.create(() => {});
  panel.render(sampleModel());
  const classes = () => b.shown().map((v) => v.className);
  const button = (label) => labelled(b.shown()[0], label);
  const corner = () => { const r = b.shown()[0].getBoundingClientRect(); return [r.right, r.top]; };
  const drag = (from, to) => {
    const head = withClass(b.shown()[0], 'sp-head')[0];
    head.on.pointerdown[0]({ button: 0, clientX: from[0], clientY: from[1], target: head, preventDefault() {} });
    b.win.fire('pointermove', { clientX: to[0], clientY: to[1] });
    b.win.fire('pointerup');
  };

  assert.deepEqual(classes(), ['sp']);
  button('Fold to a bar').click();
  assert.deepEqual(classes(), ['bar']);
  assert.deepEqual(withClass(b.shown()[0], 'cnt').map((c) => c.textContent), ['3 for you', '2 filled']);
  withClass(b.shown()[0], 'open')[0].click();
  assert.deepEqual(classes(), ['sp']);

  drag([1000, 100], [900, 150]);
  assert.deepEqual([b.host().style.props['--r'], b.host().style.props['--t']], ['116px', '66px']);
  const placed = corner();
  button('Fold to a bar').click();
  assert.deepEqual(corner(), placed);
  withClass(b.shown()[0], 'open')[0].click();
  assert.deepEqual([classes(), corner()], [['sp'], placed]);

  drag([900, 150], [-2000, 150]);
  assert.equal(b.host().style.props['--r'], '1080px');
  b.win.innerWidth = 800;
  b.win.innerHeight = 450;
  b.win.fire('resize');
  assert.deepEqual([b.host().style.props['--r'], b.host().style.props['--t']], ['440px', '30px']);

  const phone = loadPanel({ width: 390, height: 800 });
  const sheet = phone.Panel.create(() => {});
  sheet.render(sampleModel());
  const room = () => phone.doc.body.children.filter((n) => n.getAttribute('data-sifty') === 'room').map((n) => n.style.cssText);
  assert.deepEqual(room(), ['height:calc(52vh + 16px);pointer-events:none']);
  const head = withClass(phone.shown()[0], 'sp-head')[0];
  head.on.pointerdown[0]({ button: 0, clientX: 300, clientY: 700, target: head, preventDefault() {} });
  phone.win.fire('pointermove', { clientX: 100, clientY: 100 });
  assert.equal(phone.host().style.props['--r'], undefined);
  labelled(phone.shown()[0], 'Fold to a bar').click();
  assert.deepEqual([phone.shown()[0].className, room()], ['bar', []]);
  withClass(phone.shown()[0], 'open')[0].click();
  assert.equal(room().length, 1);
  labelled(phone.shown()[0], 'Close').click();
  assert.deepEqual([room(), phone.doc.documentElement.childNodes.length], [[], 0]);
});

test('marks sit in the label\'s line and are never read as label text', () => {
  const caption = (key) => { const c = handles[key].caption; return c ? c.raw : null; };
  const cv = h('div', { class: 'q' }, 'CV');
  const legend = h('legend', {}, 'Work authorisation');
  const own = h('label', { for: 'a' }, 'Full name');
  const wrapping = h('label', {}, 'Email', h('input', { type: 'email', name: 'b' }));
  const question = h('div', { class: 'q' }, 'Resume');
  const root = h('div', {}, h('form', {}, own, h('input', { id: 'a', type: 'text', name: 'a' }), wrapping,
    h('fieldset', {}, legend, h('label', {}, h('input', { type: 'radio', name: 'c', value: 'yes' }), h('span', {}, 'Yes')), h('label', {}, h('input', { type: 'radio', name: 'c', value: 'no' }), h('span', {}, 'No'))),
    h('div', { class: 'field' }, question, h('input', { type: 'file', name: 'd' })),
    h('input', { type: 'text', name: 'e', 'aria-label': 'Nickname' }),
    h('div', { class: 'field' }, cv, h('input', { type: 'file', name: 'g' }), h('button', { type: 'button' }, 'Upload'), h('input', { type: 'hidden', name: 'token' })),
    h('div', { class: 'tabs' }, 'Overview Application'), h('div', { class: 'pane' }, h('div', {}, h('input', { type: 'file', name: 'f' })))));
  const { handles } = collect(docOf(root));
  assert.deepEqual(['a', 'b', 'c', 'd', 'e', 'f', 'g'].map(caption), [own, wrapping, legend, question, null, null, cv]);

  const b = loadPanel();
  const panel = b.Panel.create(() => {});
  const label = new b.Fake('label');
  label.textContent = 'Full name';
  const input = new b.Fake('input');
  const lone = new b.Fake('input');
  label.appendChild(input);
  const read = () => b.Dom.wrap(label).textWithout(b.Dom.wrap(input)).replace(/\s+/g, ' ').trim();
  const before = read();
  panel.mark(input, label, 'Sifty', 'filled');
  panel.mark(lone, null, 'Your consent', 'left');
  const tag = label.children.filter((c) => c.getAttribute('data-sifty') === 'tag');
  assert.deepEqual([label.childNodes.at(-1), tag.length], [tag[0], 1]);
  assert.equal(read(), before);
  assert.deepEqual(tag[0].shadow.children.filter((c) => c.tagName === 'SPAN').map((c) => [c.textContent, c.className]), [['Sifty', 'tag']]);
  assert.doesNotMatch(tag[0].style.cssText, /position/);
  assert.deepEqual([input.style.outline, lone.style.outline, b.doc.documentElement.childNodes.length], ['2px solid #3db328', '2px solid #6b5300', 1]);

  panel.mark(input, label, 'Your consent', 'left');
  assert.deepEqual([label.children.length, tag[0].shadow.children.at(-1).className], [2, 'tag you']);

  const required = new b.Fake('label');
  required.textContent = 'Email';
  const star = new b.Fake('span');
  star.textContent = '*';
  required.appendChild(star);
  const email = new b.Fake('input');
  panel.mark(email, required, 'Sifty', 'filled');
  assert.deepEqual(required.children.map((c) => c.getAttribute('data-sifty') || c.textContent), ['*', 'tag']);

  const field = new b.Fake('div');
  const generated = new b.Fake('label');
  generated.attrs['data-after'] = 'yes';
  generated.textContent = 'Name';
  generated.style.display = 'block';
  field.appendChild(generated);
  const name = new b.Fake('input');
  panel.mark(name, generated, 'Sifty', 'filled');
  assert.deepEqual([field.children.map((c) => c.getAttribute('data-sifty') || c.tagName), generated.style.display], [['LABEL', 'tag'], 'inline-block']);
  const clear = new b.Fake('label');
  clear.attrs['data-after'] = 'clear';
  clear.textContent = 'Phone';
  clear.style.display = 'block';
  panel.mark(new b.Fake('input'), clear, 'Sifty', 'filled');
  assert.deepEqual([clear.children.map((c) => c.getAttribute('data-sifty')), clear.style.display], [['tag'], 'block']);

  const shared = new b.Fake('label');
  shared.attrs['data-after'] = 'yes';
  shared.textContent = 'Contact';
  shared.style.display = 'block';
  field.appendChild(shared);
  panel.mark(new b.Fake('input'), shared, 'Sifty', 'filled');
  panel.mark(new b.Fake('input'), shared, 'Your consent', 'left');
  panel.close();
  assert.deepEqual([field.children.map((c) => c.tagName), generated.style.display, shared.style.display], [['LABEL', 'LABEL'], 'block', 'block']);
  assert.deepEqual([label.children.filter((c) => c.getAttribute('data-sifty')).length, input.style.outline, lone.style.outline, b.doc.documentElement.childNodes.length], [0, '', '', 0]);

  const nested = loadPanel();
  const second = nested.Panel.create(() => {});
  const make = (tag, text, ...kids) => {
    const e = new nested.Fake(tag);
    if (text) e.textContent = text;
    kids.forEach((k) => e.appendChild(k));
    return e;
  };
  const names = (e) => e.childNodes.map((c) => (c.nodeType === 3 ? c.nodeValue : c.getAttribute('data-sifty') || c.tagName));
  const control = () => new nested.Fake('input');

  const textA = make('div', 'LinkedIn profile');
  const captionA = make('label', '', make('div', '', textA));
  const textB = make('div', 'Full Name', make('span', '*'));
  const captionB = make('label', '', make('div', '', textB));
  const textC = make('div', 'Profile URL');
  const wrapped = make('label', '', make('div', '', textC), make('div', '', control(), make('span', 'Up to 200 characters')));
  const textD = make('div', 'Are you legally authorized to work here?', make('span', '*'));
  const choices = make('div', '', make('label', '', control(), make('span', 'Yes')));
  const asking = make('div', '', textD);
  const answered = make('label', '', asking, choices);
  const heading = make('heading', 'Work authorization *');
  const drawn = make('div', 'Phone');
  drawn.attrs['data-after'] = 'yes';
  drawn.style.display = 'block';
  const drawnCaption = make('label', '', make('div', '', drawn));
  const marked = [[control(), captionA], [control(), captionB], [wrapped.children[1].children[0], wrapped], [choices.children[0].children[0], asking], [control(), heading], [control(), drawnCaption]];
  for (const [field, caption] of marked) second.mark(field, caption, 'Sifty', 'filled');

  assert.deepEqual([names(textA), names(captionA.children[0]), names(captionA)], [['LinkedIn profile', 'tag'], ['DIV'], ['DIV']]);
  assert.deepEqual(names(textB), ['Full Name', 'SPAN', 'tag']);
  assert.deepEqual([names(textC), names(wrapped)], [['Profile URL', 'tag'], ['DIV', 'DIV']]);
  assert.deepEqual([names(textD), names(asking), names(answered)], [['Are you legally authorized to work here?', 'SPAN', 'tag'], ['DIV'], ['DIV', 'DIV']]);
  assert.deepEqual([names(heading), names(drawnCaption.children[0]), drawn.style.display], [['Work authorization *', 'tag'], ['DIV', 'tag'], 'inline-block']);
  second.close();
  const left = (e) => everything(e).filter((x) => x.getAttribute && x.getAttribute('data-sifty')).length;
  assert.deepEqual([[captionA, captionB, wrapped, answered, heading, drawnCaption].map(left), drawn.style.display, nested.doc.documentElement.childNodes.length], [[0, 0, 0, 0, 0, 0], 'block', 0]);
});

test('the panel loads the brand font once, and a missing FontFace changes nothing', async () => {
  const bytes = fs.readFileSync(path.join(__dirname, 'fonts', 'tiny5.woff2'));
  const settle = () => new Promise((r) => setImmediate(r));
  const missing = loadPanel();
  missing.Panel.create(() => {}).render(sampleModel());
  await settle();
  assert.deepEqual([missing.host().getAttribute('data-brand'), missing.shown().map((v) => v.className)], [null, ['sp']]);

  const asked = [];
  const added = [];
  const FontFace = class { constructor(family, data) { Object.assign(this, { family, data }); } async load() { return this; } };
  const chrome = { runtime: { sendMessage: async (m) => { asked.push(m.kind); return { data: bytes.toString('base64') }; } } };
  const loaded = loadPanel({ globals: { FontFace, chrome, atob } });
  loaded.doc.fonts = { add: (f) => added.push(f) };
  for (let i = 0; i < 2; i++) {
    const panel = loaded.Panel.create(() => {});
    panel.render(sampleModel());
    await settle();
    assert.equal(loaded.host().getAttribute('data-brand'), '');
    panel.close();
  }
  assert.deepEqual([asked, added.map((f) => [f.family, Buffer.from(f.data).equals(bytes)])], [['font'], [['Sifty Tiny5', true]]]);

  const w = startWorker();
  assert.deepEqual(await w.fromPage({ kind: 'font' }, 7), { data: bytes.toString('base64') });
});

const fillWorld = (formAnswers = {}) => {
  const chrome = { storage: { local: { get: async (d) => { if (formAnswers instanceof Error) throw formAnswers; return { ...d, formAnswers }; } } } };
  const ctx = vm.createContext({ chrome, setTimeout });
  for (const f of ['plan.js', 'dom.js', 'fill.js']) vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), ctx);
  return vm.runInContext('SiftyFill', ctx);
};

const fakeView = (log, refuse) => {
  class Control {
    get value() { return this.own.value || ''; }
    set value(v) {
      log.written.push(v);
      this.own.value = refuse(this, v) ? '' : v;
    }
  }
  const Event = class { constructor(type) { this.type = type; } };
  return { Control, view: { HTMLInputElement: Control, HTMLSelectElement: Control, HTMLTextAreaElement: Control, Event, MouseEvent: Event } };
};

const wired = (root, refuse = () => false) => {
  const log = { written: [] };
  const { Control, view } = fakeView(log, (raw, v) => (raw.el.tag === 'select' ? raw.el.options().every((o) => o.value !== v) : refuse(raw.el, v)));
  for (const el of root.all().filter((n) => ['input', 'select', 'textarea'].includes(n.tag))) {
    const raw = Object.assign(new Control(), { el, own: el.attrs, tagName: el.tag.toUpperCase(), ownerDocument: { defaultView: view }, getAttribute: (n) => el.attr(n), dispatchEvent: () => true, click: () => { el.attrs.checked = true; } });
    Object.defineProperty(raw, 'checked', { get: () => !!el.attrs.checked });
    el.raw = raw;
  }
  return log;
};

const absorb = async (SiftyFill, root, response) => {
  const { fields, handles } = collect(docOf(root));
  const rows = [];
  for (const e of plan(fields, response)) rows.push(SiftyFill.DOING.has(e.action) ? await SiftyFill.apply(e, handles[e.key]) : e);
  return plain(rows);
};

const forYou = /undefined|null|Choose:\s*$/;

test('a field the page did not take is left to the user with the value it refused', async () => {
  const row = (label, input) => h('div', {}, h('div', { class: 'application-label full-width text' }, h('div', { class: 'text' }, label)), h('div', { class: 'application-field full-width' }, input));
  const root = h('div', {}, h('form', {},
    row('Desired Salary', h('input', { class: 'card-field-input', type: 'number', name: 'salary', required: 'required' })),
    row('Start date', h('input', { class: 'card-field-input', type: 'date', name: 'start' })),
    row('City', h('input', { class: 'card-field-input', type: 'text', name: 'city' }))));
  const log = wired(root, (el) => el.attrs.type !== 'text');
  const SiftyFill = fillWorld();
  const rows = await absorb(SiftyFill, root, { answers: [
    { key: 'salary', value: '150000 USD per year', source: 'my_data' },
    { key: 'start', value: 'as soon as possible', source: 'my_data' },
    { key: 'city', value: 'Lisbon', source: 'my_data' },
  ], left: [] });
  const by = Object.fromEntries(rows.map((r) => [r.key, r]));

  assert.deepEqual([by.salary.action, by.salary.reason], ['left', 'The page did not take "150000 USD per year"; fill it yourself.']);
  assert.deepEqual([by.start.action, by.start.reason], ['left', 'The page did not take "as soon as possible"; fill it yourself.']);
  assert.deepEqual([by.city.action, by.city.reason], ['fill', undefined]);
  assert.deepEqual(rows.map((r) => SiftyFill.DOING.has(r.action)), [false, false, true]);
  assert.deepEqual(log.written, ['150000 USD per year', 'as soon as possible', 'Lisbon']);

  const view = openPanel(sampleModel({ entries: rows })).view;
  const lines = (title) => withClass(labelled(view, title), 'rows')[0].children.map((li) => li.textContent);
  assert.deepEqual(lines('For you'), ['Desired SalaryThe page did not take "150000 USD per year"; fill it yourself.', 'Start dateThe page did not take "as soon as possible"; fill it yourself.']);
  assert.equal(lines('Filled').length, 1);
  assert.ok(lines('Filled')[0].startsWith('City'));
  for (const title of ['Filled', 'For you']) assert.equal(withClass(labelled(view, title), 'n')[0].textContent, String(lines(title).length), title);
  assert.ok(!lines('For you').concat(lines('Filled')).some((l) => forYou.test(l)));
});

test('a form answer is filled only from the extension\'s own storage', async () => {
  const opt = (value, label) => h('option', { value }, label);
  const ashby = (name, title, labels) => h('fieldset', { class: '_container_1258i_28 _fieldEntry_1jxsh_28 ashby-application-form-input-radio-group' },
    h('label', { class: '_heading_f7cvd_52 _label_1jxsh_42 ashby-application-form-question-title', for: name }, title),
    ...labels.map((l, i) => h('div', { class: '_option_1258i_34 false ashby-application-form-input-radio-group-option' },
      h('span', { class: '_container_132c8_28' }, h('span', { class: '_circle_132c8_77' }), h('input', { type: 'radio', id: name + '-labeled-radio-' + i, name, class: 'ashby-application-form-input-radio-group-option-radio', value: l })),
      h('label', { for: name + '-labeled-radio-' + i }, l))));
  const radios = () => h('div', {}, h('form', {},
    ashby('eeoc_gender', 'Gender', ['Male', 'Female', 'Decline to self-identify']),
    ashby('eeoc_veteran', 'Veteran Status', ['I identify as one or more of the classifications of protected veteran listed above', 'I am not a protected veteran', 'I decline to self-identify for protected veteran status'])));
  const asking = (key, extensionKey, extensionOptions) => ({ key, extensionKey, extensionOptions });
  const radioAnswers = { answers: [asking('eeoc_gender', 'gender', ['man', 'woman', 'undisclosed']), asking('eeoc_veteran', 'veteran', ['veteran', 'not_veteran', 'undisclosed'])], left: [] };
  const checked = (root, name) => root.all().filter((n) => n.attrs.name === name).map((n) => !!n.attrs.checked);
  const by = (rows) => Object.fromEntries(rows.map((r) => [r.key, r]));
  const reasons = [];
  const seen = (rows) => rows.forEach((r) => reasons.push(r.reason || ''));
  const said = { none: 'Not in your Application form answers', off: 'Your saved answer is not one of its options', here: 'Choose your saved answer here yourself' };

  const [entry] = plan(collect(docOf(radios())).fields, radioAnswers);
  assert.deepEqual([entry.action, entry.extensionKey, entry.extensionOptions, entry.options.map((o) => o.label)], ['extension', 'gender', ['man', 'woman', 'undisclosed'], ['Male', 'Female', 'Decline to self-identify']]);

  const lost = await absorb(fillWorld(new Error('Extension context invalidated')), radios(), radioAnswers);
  seen(lost);
  assert.deepEqual(lost.map((r) => [r.action, r.reason]), [['choose', said.here], ['choose', said.here]]);

  const nothing = radios();
  wired(nothing);
  const bare = await absorb(fillWorld({}), nothing, radioAnswers);
  seen(bare);
  assert.deepEqual(bare.map((r) => [r.key, r.action, r.reason]), [['eeoc_gender', 'left', said.none], ['eeoc_veteran', 'left', said.none]]);
  assert.deepEqual([checked(nothing, 'eeoc_gender'), checked(nothing, 'eeoc_veteran')], [[false, false, false], [false, false, false]]);

  const mixed = radios();
  wired(mixed);
  const SiftyFill = fillWorld({ gender: { codes: ['nonbinary'], self: '' }, veteran: { codes: ['not_veteran'], self: '' } });
  const some = by(await absorb(SiftyFill, mixed, radioAnswers));
  seen(Object.values(some));
  assert.deepEqual([some.eeoc_gender.action, some.eeoc_gender.reason], ['left', said.off]);
  assert.deepEqual([some.eeoc_veteran.action, SiftyFill.DOING.has(some.eeoc_veteran.action)], ['extension', true]);
  assert.deepEqual([checked(mixed, 'eeoc_gender'), checked(mixed, 'eeoc_veteran')], [[false, false, false], [false, true, false]]);

  const lever = () => h('div', {}, h('form', {}, h('div', { class: 'application-question' },
    h('div', { class: 'application-label' }, h('div', { class: 'text' }, 'Gender')),
    h('div', { class: 'application-field' }, h('select', { name: 'eeo[gender]' }, opt('', 'Select...'), opt('1', 'Male'), opt('2', 'Female'), opt('3', 'Decline to self-identify'))))));
  const leverAnswers = { answers: [asking('eeo[gender]', 'gender', ['man', 'woman', 'undisclosed'])], left: [] };
  const code = lever();
  const leverLog = wired(code);
  const picked = await absorb(fillWorld({ gender: { codes: ['woman'], self: '' } }), code, leverAnswers);
  seen(picked);
  assert.deepEqual([picked[0].action, code.find('select').attrs.value, leverLog.written], ['extension', '2', ['2']]);
  const stray = lever();
  wired(stray);
  const unmatched = await absorb(fillWorld({ gender: { codes: ['nonbinary'], self: '' } }), stray, leverAnswers);
  seen(unmatched);
  assert.deepEqual([unmatched[0].reason, stray.find('select').attrs.value || ''], [said.off, '']);

  const pronouns = h('div', {}, h('form', {}, h('label', {}, 'Pronouns', h('input', { class: 'card-field-input', type: 'text', name: 'pronouns' }))));
  const typed = wired(pronouns);
  const own = await absorb(fillWorld({ pronouns: { codes: [], self: 'she/her' } }), pronouns, { answers: [asking('pronouns', 'pronouns', [])], left: [] });
  seen(own);
  assert.deepEqual([own[0].action, pronouns.find('input').attrs.value, typed.written], ['extension', 'she/her', ['she/her']]);

  const greenhouse = () => h('div', {}, h('form', {}, h('div', { class: 'select__container' },
    h('label', { id: 'gender-label', for: 'gender', class: 'label select__label' }, 'Gender'),
    h('div', { class: 'select-shell' }, h('div', { class: 'select__control' }, h('div', { class: 'select__value-container' },
      h('input', { class: 'select__input', id: 'gender', type: 'text', 'aria-autocomplete': 'list', role: 'combobox' })))))));
  const comboAnswers = { answers: [asking('gender', 'gender', [])], left: [] };
  const closed = greenhouse();
  const closedLog = wired(closed);
  const left = await absorb(fillWorld({ gender: { codes: ['woman'], self: '' } }), closed, comboAnswers);
  seen(left);
  assert.deepEqual([left[0].action, left[0].reason, closedLog.written, closed.find('input').attrs.value || ''], ['left', said.here, [], '']);
  const empty = await absorb(fillWorld({}), greenhouse(), comboAnswers);
  seen(empty);
  assert.deepEqual([empty[0].action, empty[0].reason], ['left', said.none]);

  assert.ok(!reasons.some((r) => forYou.test(r)), reasons.join(' | '));
});

test('a combobox and the text input inside it are one field, outlined on its box', async () => {
  const log = { written: [], clicked: [] };
  const { view } = fakeView(log, () => false);
  const input = bx('input', { type: 'text', name: 'location' });
  const wrapper = bx('div', { role: 'combobox', class: 'location-box' }, input);
  const { doc } = boxes(bx('form', {}, bx('label', {}, 'Set Your Location', wrapper)));
  const suggestion = Object.assign(bx('div', { role: 'option' }, 'Lisbon, Portugal'), { dispatchEvent: () => true, click() { log.clicked.push('Lisbon, Portugal'); } });
  Object.assign(doc.defaultView, view);
  suggestion.doc = doc;
  Object.assign(input, { own: input.attrs, focus() {}, dispatchEvent: () => true, click() {} });
  doc.querySelectorAll = (sel) => (sel === '[role="option"]' ? [suggestion] : sel === 'iframe, frame' ? [] : doc.documentElement.querySelectorAll(sel));

  const read = collect(SiftyDom.page(doc));
  assert.deepEqual(read.fields.map((f) => [f.key, f.label, f.control]), [['location', 'Set Your Location', 'combobox']]);
  assert.deepEqual([read.handles.location.node.raw === input, read.handles.location.widget.raw === wrapper], [true, true]);

  const SiftyFill = fillWorld();
  const run = async (answers, left = []) => {
    const rows = [];
    for (const e of plan(read.fields, { answers, left })) rows.push(SiftyFill.DOING.has(e.action) ? await SiftyFill.apply(e, read.handles[e.key]) : e);
    const view = openPanel(sampleModel({ entries: plain(rows) })).view;
    const lines = (title) => (labelled(view, title) ? withClass(labelled(view, title), 'rows')[0].children.map((li) => li.textContent) : []);
    for (const title of ['Filled', 'For you'].filter((t) => labelled(view, t))) assert.equal(withClass(labelled(view, title), 'n')[0].textContent, String(lines(title).length), title);
    return [lines('Filled').length, lines('For you').length];
  };
  assert.deepEqual(await run([], [{ key: 'location', reason: 'No answer' }]), [0, 1]);
  assert.deepEqual(log.written, []);
  assert.deepEqual(await run([{ key: 'location', value: 'Lisbon', source: 'my_data' }]), [1, 0]);
  assert.deepEqual([log.written, log.clicked], [['Lisbon'], ['Lisbon, Portugal']]);

  const own = bx('input', { type: 'text', name: 'place', role: 'combobox' });
  const single = collect(SiftyDom.page(boxes(bx('form', {}, bx('label', {}, 'Place', own))).doc));
  assert.deepEqual([single.fields.length, single.handles.place.widget.raw === own], [1, true]);
});

const modelKey = 'sk-test-invented-key-0123456789';
const home = 'http://localhost:5173';
const answerOf = (status, body) => ({ ok: status >= 200 && status < 300, status, text: async () => (typeof body === 'string' ? body : JSON.stringify(body)), json: async () => body });
const completion = { choices: [{ message: { content: 'ok' } }], usage: { prompt_tokens: 3, completion_tokens: 1 } };

const modelWorld = ({ provider = () => answerOf(200, completion), queue = [] } = {}) => {
  const sent = [];
  const w = startWorker(home, {
    fetch: async (url, init = {}) => {
      sent.push({ url, init });
      if (url.startsWith('https://api.')) return provider(url, init);
      if (url === home + '/api/extension/tasks') return queue.length ? answerOf(200, queue.shift()) : answerOf(204, '');
      return answerOf(200, {});
    },
  });
  const toSifty = () => sent.filter((r) => r.url.startsWith(home));
  const toProvider = () => sent.filter((r) => r.url.startsWith('https://api.'));
  const posted = () => toSifty().filter((r) => r.init.method === 'POST').map((r) => [r.url.slice(home.length), JSON.parse(r.init.body)]);
  return { ...w, sent, toSifty, toProvider, posted };
};

const task = (extra = {}) => ({ id: 't1', type: 'model', prompt: 'Say ok.', provider: 'openai', model: 'gpt-test', kind: 'draft_answers', ...extra });

test('the extension takes a key only from a listed Sifty page and answers every page without it', async () => {
  const w = modelWorld();
  const save = { kind: 'save-key', provider: 'openai', key: modelKey };
  const answers = [];
  for (const origin of ['https://evil.example', 'http://localhost:5174', 'https://www.sifty.work', 'http://example.com', undefined]) {
    answers.push(await w.send(save, origin));
  }
  assert.deepEqual(answers, Array(5).fill({ error: 'refused' }));
  assert.equal(w.sent.length, 0);
  assert.equal((await w.local.get({ modelKey: null })).modelKey, null);
  assert.deepEqual(w.calls.kept, {});

  for (const bad of [{ provider: 'other', key: modelKey }, { provider: 'openai', key: '  ' }, { provider: 'openai', key: 7 }, { provider: 'openai' }]) {
    assert.deepEqual(await w.send({ kind: 'save-key', ...bad }, home), { error: 'refused' });
  }
  assert.equal(w.sent.length, 0);

  assert.deepEqual(await w.send(save, home), { state: 'working' });
  assert.deepEqual(w.posted(), [['/api/extension/model-key', { state: 'working' }]]);
  assert.equal((await w.local.get({ modelKey: null })).modelKey.provider, 'openai');

  for (const msg of [save, { kind: 'ping' }, { kind: 'wake' }, { kind: 'status', url: 'https://jobs.lever.co/acme/1' }, { kind: 'answers' }, { kind: 'nothing' }]) {
    for (const origin of [home, 'https://evil.example', 'http://localhost:5174']) answers.push(await w.send(msg, origin));
  }
  await w.settle();
  const ping = await w.send({ kind: 'ping' }, home);
  assert.ok(!ping.hosts.some((host) => host.startsWith('api.')));
  for (const url of ['https://api.openai.com/v1/models', 'https://api.anthropic.com/v1/messages']) {
    assert.deepEqual(await w.send({ kind: 'fill', url }, home), { error: 'host' }, url);
    assert.deepEqual(await w.send({ kind: 'submit', url }, home), { error: 'host' }, url);
  }
  assert.equal(answers.length, 23);
  for (const a of answers) assert.ok(!JSON.stringify(a).includes(modelKey), JSON.stringify(a));
});

test('the key goes only to its provider and an error echoing it is never posted to Sifty', async () => {
  const echo = { error: { message: 'Incorrect API key provided: ' + modelKey } };
  let calls = 0;
  const w = modelWorld({
    provider: () => (++calls === 1 ? answerOf(200, completion) : answerOf(401, echo)),
    queue: [task(), task({ id: 't2', type: 'embed' }), task({ id: 't3', provider: 'anthropic' })],
  });
  assert.deepEqual(await w.send({ kind: 'save-key', provider: 'openai', key: modelKey }, home), { state: 'working' });
  await w.send({ kind: 'wake' }, home);
  await w.until(() => w.posted().length === 4, 'four posts to Sifty');

  assert.deepEqual(w.posted().slice(1), [
    ['/api/extension/tasks/t1', { failure: 'refused' }],
    ['/api/extension/tasks/t2', { failure: 'failed' }],
    ['/api/extension/tasks/t3', { failure: 'failed' }],
  ]);
  assert.equal(w.toProvider().length, 2);
  const providers = ['https://api.openai.com/v1/chat/completions', 'https://api.anthropic.com/v1/messages'];
  for (const r of w.sent) {
    if (JSON.stringify(r).includes(modelKey)) assert.ok(providers.includes(r.url), r.url);
  }
  assert.equal(w.toProvider().length, w.sent.filter((r) => JSON.stringify(r).includes(modelKey)).length);
  for (const r of w.toSifty()) assert.ok(!JSON.stringify(r).includes(modelKey) && !JSON.stringify(r).includes('Incorrect'), r.url);
  const status = (await w.local.get({ keyStatus: null })).keyStatus;
  assert.equal(status.state, 'refused');
  assert.ok(status.text.includes('Incorrect API key provided') && !status.text.includes(modelKey));

  const claude = modelWorld();
  assert.deepEqual(await claude.send({ kind: 'save-key', provider: 'anthropic', key: modelKey }, home), { state: 'working' });
  const [only] = claude.toProvider();
  assert.equal(only.url, 'https://api.anthropic.com/v1/messages');
  assert.deepEqual([only.init.headers['x-api-key'], only.init.headers['anthropic-version'], only.init.headers['anthropic-dangerous-direct-browser-access']], [modelKey, '2023-06-01', 'true']);
});

test('the extension stores the key encrypted in local storage only and never in sync storage', async () => {
  const w = modelWorld();
  assert.deepEqual(await w.send({ kind: 'save-key', provider: 'anthropic', key: modelKey }, home), { state: 'working' });
  assert.deepEqual(w.calls.sync, []);
  const saved = (await w.local.get({ modelKey: null })).modelKey;
  assert.equal(saved.provider, 'anthropic');
  assert.ok(saved.iv.length === 12 && saved.data.length > modelKey.length);
  const everything = JSON.stringify(w.local.dump());
  assert.ok(!everything.includes(modelKey));
  assert.ok(!Buffer.from(saved.data).toString('latin1').includes(modelKey));
  assert.equal(w.calls.kept.model.extractable, false);
  assert.ok(w.calls.alarms.some(([, info]) => info.periodInMinutes === 0.5));
});

test('a page task is read as a visitor only for a site the user allowed, and its answer goes only to the Sifty address that handed it', async () => {
  const board = 'https://jobs.board.example';
  const queue = [
    { id: 'p1', type: 'page', url: board + '/feed.xml' },
    { id: 'p2', type: 'page', url: 'https://other.example/jobs' },
    { id: 'p3', type: 'page', url: 'http://jobs.board.example/feed.xml' },
    { id: 'p4', type: 'page', url: 'https://user:pw@jobs.board.example/feed.xml' },
    { id: 'p5', type: 'page', url: 'https://jobs.lever.co/acme' },
  ];
  const sent = [];
  const w = startWorker(home, {
    allowed: [board + '/*'],
    fetch: async (url, init = {}) => {
      sent.push({ url, init });
      if (url.startsWith(home + '/api/extension/tasks') && !init.method) return queue.length ? answerOf(200, queue.shift()) : answerOf(204, '');
      if (url.startsWith(board)) return { status: 200, url, headers: { get: (name) => ({ 'Content-Type': 'application/rss+xml', 'Retry-After': '30' })[name] || null }, text: async () => '<rss></rss>' };
      return answerOf(200, {});
    },
  });
  const posted = () => sent.filter((r) => r.init.method === 'POST').map((r) => [r.url, JSON.parse(r.init.body)]);

  assert.deepEqual((await w.send({ kind: 'ping' }, home)).sites, [board]);
  await w.send({ kind: 'wake' }, home);
  await w.until(() => posted().length === 5, 'five answers to Sifty');

  assert.deepEqual(posted(), [
    [home + '/api/extension/tasks/p1', { status: 200, contentType: 'application/rss+xml', url: board + '/feed.xml', retryAfter: '30', body: '<rss></rss>' }],
    ...['p2', 'p3', 'p4', 'p5'].map((id) => [home + '/api/extension/tasks/' + id, { failure: 'failed' }]),
  ]);
  const elsewhere = sent.filter((r) => !r.url.startsWith(home));
  assert.deepEqual(elsewhere.map((r) => r.url), [board + '/feed.xml']);
  assert.deepEqual([elsewhere[0].init.credentials, Object.keys(elsewhere[0].init).sort()], ['omit', ['credentials', 'signal']]);
  assert.ok(sent.some((r) => r.url === home + '/api/extension/tasks?sites=' + encodeURIComponent(board)));
  assert.ok(sent.filter((r) => r.init.method === 'POST').every((r) => r.url.startsWith(home + '/api/extension/tasks/')));
  assert.deepEqual(manifest.optional_host_permissions, ['https://*/*']);
  assert.ok(!manifest.host_permissions.some((p) => p.includes(board) || p === 'https://*/*'));

  const none = startWorker(home, { fetch: async () => answerOf(204, '') });
  assert.deepEqual((await none.send({ kind: 'ping' }, home)).sites, []);
});

const searchKey = 'tvly-test-invented-key-0123456789';
const optionsPage = { id: 'sifty-test', url: OWN + 'options.html', tab: { id: 3, url: OWN + 'options.html' } };
const employerPage = { id: 'sifty-test', url: 'https://jobs.lever.co/acme/1', tab: { id: 7, url: 'https://jobs.lever.co/acme/1' } };
const hit = (n) => ({ title: 'Opening ' + n, url: 'https://acme.example/jobs/' + n });
const searchTask = (extra = {}) => ({ id: 's1', type: 'search', provider: 'tavily', query: 'data engineer remote', ...extra });

test('the search key goes only to its search provider and an error echoing it is never posted to Sifty', async () => {
  const echo = { detail: 'Unauthorized: invalid key ' + searchKey };
  const listing = { results: [{ title: 'Skipped', url: 'ftp://acme.example/file' }, { title: 'No address' }, ...Array.from({ length: 11 }, (_, n) => hit(n))] };
  let asked = 0;
  const w = modelWorld({
    provider: () => (++asked < 3 ? answerOf(200, listing) : answerOf(401, echo)),
    queue: [searchTask(), searchTask({ id: 's2', provider: 'firecrawl' }), searchTask({ id: 's3', query: 7 }), searchTask({ id: 's4' })],
  });
  const save = { kind: 'search-key-save', provider: 'tavily', key: searchKey };

  assert.deepEqual(await w.fromSender(save, employerPage), { error: 'refused' });
  assert.deepEqual(await w.fromSender(save, { ...employerPage, tab: undefined }), { error: 'refused' });
  assert.deepEqual(await w.fromSender(save, { id: 'other', url: OWN + 'options.html' }), { error: 'refused' });
  assert.deepEqual(await w.fromSender(save, { id: 'sifty-test', url: OWN + 'options.html.evil' }), { error: 'refused' });
  assert.deepEqual(await w.fromSender(save, { id: 'sifty-test', url: 'https://evil.example/?' + OWN + 'options.html' }), { error: 'refused' });
  assert.deepEqual(await w.fromSender({ kind: 'search-key-status' }, employerPage), { error: 'refused' });
  assert.deepEqual(await w.send(save, home), { error: 'refused' });
  assert.deepEqual(await w.send({ kind: 'save-key', provider: 'tavily', key: searchKey }, home), { error: 'refused' });
  assert.equal(w.sent.length, 0);
  assert.deepEqual(await w.local.get({ searchKey: null }), { searchKey: null });

  for (const provider of ['brave', 'langsearch', 'openai', 'toString', undefined]) {
    assert.deepEqual(await w.fromSender({ ...save, provider }, optionsPage), { error: 'refused' }, String(provider));
  }
  assert.deepEqual(await w.fromSender({ ...save, key: '  ' }, optionsPage), { error: 'refused' });
  assert.equal(w.sent.length, 0);

  assert.deepEqual(await w.fromSender(save, optionsPage), { provider: 'tavily', state: 'working' });
  assert.deepEqual(w.posted(), [['/api/extension/search-key', { provider: 'tavily', state: 'working' }]]);
  const [first] = w.toProvider();
  assert.equal(first.url, 'https://api.tavily.com/search');
  assert.deepEqual([first.init.headers.Authorization, JSON.parse(first.init.body)], ['Bearer ' + searchKey, { query: 'Sifty', max_results: 10 }]);
  assert.equal(w.calls.kept.search.extractable, false);
  assert.ok(!JSON.stringify(w.local.dump()).includes(searchKey));
  assert.deepEqual(await w.fromSender({ kind: 'search-key-status' }, optionsPage), { provider: 'tavily', state: 'working' });
  assert.deepEqual(await w.send({ kind: 'open-options' }, 'https://evil.example'), { error: 'refused' });
  assert.deepEqual([await w.send({ kind: 'open-options' }, home), w.calls.options], [{}, 1]);

  const ours = Array.from({ length: 10 }, (_, n) => hit(n));
  await w.calls.alarm({ name: 'model-key-poll' });
  await w.until(() => w.posted().length === 5, 'four task answers posted to Sifty');
  assert.deepEqual(w.posted().slice(1), [
    ['/api/extension/tasks/s1', { results: ours }],
    ['/api/extension/tasks/s2', { failure: 'failed' }],
    ['/api/extension/tasks/s3', { failure: 'failed' }],
    ['/api/extension/tasks/s4', { failure: 'refused' }],
  ]);
  assert.equal(w.toProvider().length, 3);
  for (const r of w.sent) {
    if (JSON.stringify(r).includes(searchKey)) assert.equal(r.url, 'https://api.tavily.com/search');
  }
  assert.equal(w.toProvider().length, w.sent.filter((r) => JSON.stringify(r).includes(searchKey)).length);
  for (const r of w.toSifty()) assert.ok(!JSON.stringify(r).includes(searchKey) && !JSON.stringify(r).includes('Unauthorized'), r.url);
  assert.equal((await w.local.get({ searchStatus: null })).searchStatus.state, 'refused');

  assert.deepEqual(await w.fromSender({ kind: 'search-key-remove' }, optionsPage), {});
  assert.deepEqual(w.posted().at(-1), ['/api/extension/search-key', { provider: 'tavily', state: 'none' }]);
  assert.deepEqual([await w.local.get({ searchKey: null }), w.calls.kept.search], [{ searchKey: null }, undefined]);

  let fired = 0;
  const fire = modelWorld({ provider: () => (++fired <= 2 ? answerOf(200, { data: { web: [hit(1), { title: 'Bad', url: 'javascript:alert(1)' }] } }) : answerOf(429, 'slow down ' + searchKey)), queue: [searchTask({ provider: 'firecrawl' })] });
  assert.deepEqual(await fire.fromSender({ ...save, provider: 'firecrawl' }, optionsPage), { provider: 'firecrawl', state: 'working' });
  const [call] = fire.toProvider();
  assert.deepEqual([call.url, call.init.headers.Authorization, JSON.parse(call.init.body)], ['https://api.firecrawl.dev/v2/search', 'Bearer ' + searchKey, { query: 'Sifty', limit: 10 }]);
  await fire.send({ kind: 'wake' }, home);
  await fire.until(() => fire.posted().length === 2, 'the firecrawl task answered');
  assert.deepEqual(fire.posted()[1], ['/api/extension/tasks/s1', { results: [hit(1)] }]);
  assert.deepEqual(await fire.fromSender({ kind: 'search-key-check' }, optionsPage), { provider: 'firecrawl', state: 'quota' });
  assert.deepEqual(fire.posted().at(-1), ['/api/extension/search-key', { provider: 'firecrawl', state: 'quota' }]);
  for (const r of fire.toSifty()) assert.ok(!JSON.stringify(r).includes(searchKey) && !JSON.stringify(r).includes('slow down'), r.url);
});
