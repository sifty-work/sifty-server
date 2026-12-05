const { test, mock } = require('node:test');
const assert = require('node:assert/strict');
const { plan } = require('./plan.js');
const { collect } = require('./collect.js');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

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
  prevText() {
    if (!this.up) return '';
    const sibs = this.up.kids;
    for (let i = sibs.indexOf(this) - 1; i >= 0; i--) {
      if (!sibs[i].hasControl() && sibs[i].text().trim()) return sibs[i].text();
    }
    return '';
  }
  all() { return this.kids.flatMap((k) => (k instanceof El ? [k, ...k.all()] : [])); }
  find(tag) { return this.all().find((k) => k.tag === tag) || null; }
  root() { return this.up ? this.up.root() : this; }
  byId(id) { return this.root().all().find((k) => k.attrs.id === id) || null; }
  labelsFor(id) { return this.root().all().filter((k) => k.tag === 'label' && k.attrs.for === id); }
  visible() { return !this.attrs.hiddenBox; }
  value() { return this.attrs.value || ''; }
  checked() { return !!this.attrs.checked; }
  hasForm() { return this.parent() !== null && (this.parent().tag === 'form' || this.parent().hasForm()); }
  options() {
    return this.kids.filter((k) => k.tag === 'option').map((o) => ({ value: o.attrs.value, label: o.text(), selected: !!o.attrs.selected }));
  }
}

const h = (tag, attrs = {}, ...kids) => new El(tag, attrs, kids);
const docOf = (root) => ({
  controls: () => root.all().filter((n) => ['input', 'textarea', 'select', 'button'].includes(n.tag) || n.attrs.role === 'combobox'),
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
  assert.equal(byKey.city.reason, 'left as the page filled it');
  assert.deepEqual([byKey.name.action, byKey.name.value], ['fill', 'Yes']);
  assert.equal(byKey.start.value, '09.03.2026');
  assert.deepEqual([byKey.country.action, byKey.country.options], ['select', ['de']]);
  assert.deepEqual([byKey.remote.action, byKey.remote.option], ['press', 'no']);
  assert.equal(byKey.office.action, 'combo');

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
});

const manifest = JSON.parse(fs.readFileSync(path.join(__dirname, 'manifest.json'), 'utf8'));

const storageArea = (initial) => {
  const data = { ...initial };
  return {
    get: async (defaults) => ({ ...defaults, ...structuredClone(Object.fromEntries(Object.entries(data).filter(([k]) => k in defaults))) }),
    set: async (values) => { Object.assign(data, structuredClone(values)); },
  };
};

const OWN = 'chrome-extension://sifty-test/';

const startWorker = (address = 'http://localhost:5173', hooks = {}) => {
  const calls = { created: [], injected: [], removed: 0, tabs: {}, fetched: [] };
  const external = [];
  const internal = [];
  const alarmListeners = [];
  const updated = [];
  const modes = {};
  let nextTab = 7;
  const chrome = {
    runtime: { onMessage: { addListener: (f) => internal.push(f) }, onMessageExternal: { addListener: (f) => external.push(f) }, getManifest: () => manifest, getURL: (f) => OWN + f },
    action: { onClicked: { addListener: (f) => { calls.click = f; } } },
    alarms: { create: () => {}, onAlarm: { addListener: (f) => alarmListeners.push(f) } },
    storage: { local: storageArea({ addresses: [].concat(address) }), session: storageArea({}) },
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
    calls.fetched.push({ url, headers: init && init.headers, body: init && init.body });
    if (!url.startsWith(OWN)) return hooks.fetch ? hooks.fetch(url, init) : { ok: false, status: 503 };
    const file = url.slice(OWN.length);
    const body = hooks.folder && file in hooks.folder ? hooks.folder[file] : fs.readFileSync(path.join(__dirname, file), 'utf8');
    if (body === null) throw new TypeError('Failed to fetch');
    return { ok: true, status: 200, json: async () => JSON.parse(body) };
  };
  const ctx = vm.createContext({ chrome, URL, setTimeout, clearTimeout, setInterval, clearInterval, AbortController, btoa, Uint8Array, fetch: fetchOwn, importScripts: (...files) => files.forEach((f) => vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), ctx)) });
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'worker.js'), 'utf8'), ctx);
  const send = (msg, origin) => new Promise((resolve) => external[0](msg, { origin }, (r) => resolve(JSON.parse(JSON.stringify(r)))));
  const fromPage = (msg, tabId) => new Promise((resolve) => internal[0](msg, { tab: { id: tabId } }, (r) => resolve(JSON.parse(JSON.stringify(r)))));
  const settle = () => new Promise((r) => setImmediate(r));
  const loaded = async (url, id = 7) => { calls.tabs[id] = url; for (const f of [...updated]) f(id, { status: 'complete' }, { url }); await settle(); };
  const stored = async () => (await chrome.storage.local.get({ addresses: null })).addresses;
  const fireAlarm = async (name) => { for (const f of alarmListeners) await f({ name }); };
  return { calls, send, fromPage, loaded, settle, stored, storage: chrome.storage.local, fireAlarm };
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
  for (const url of ['https://example.com/apply', 'http://jobs.lever.co/acme/1', 'https://jobs.lever.co.evil.example/acme/1', 'https://user:pw@jobs.lever.co/acme/1', 'http://localhost:5173/', 'not a url']) {
    assert.deepEqual(await w.send({ kind: 'fill', url }, origin), { error: 'host' }, url);
  }
  assert.equal(w.calls.created.length, 0);
  const ping = await w.send({ kind: 'ping' }, origin);
  assert.equal(ping.version, manifest.version);
  assert.ok(ping.hosts.includes('jobs.lever.co'));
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

test('a form answer is filled only from the extension\'s own storage', async () => {
  const genderField = field('eeo_gender', 'choice', 'Gender', {
    options: [{ value: 'man', label: 'Man' }, { value: 'woman', label: 'Woman' }],
  });
  const serverAnswer = { answers: [{ key: 'eeo_gender', extensionKey: 'gender', extensionOptions: ['man', 'woman'] }], left: [] };
  const [entry] = plan([genderField], serverAnswer);
  assert.equal(entry.action, 'extension', 'plan action must be extension for a field with extensionKey');
  assert.equal(entry.extensionKey, 'gender');
  assert.deepEqual(entry.extensionOptions, ['man', 'woman']);

  const makeRadio = () => {
    const r = {
      checked: false,
      tagName: 'INPUT',
      parentElement: null,
      getAttribute(n) { return n === 'type' ? 'radio' : null; },
      get form() { return null; },
      click() { r.checked = true; },
      dispatchEvent() { return true; },
      get ownerDocument() { return { defaultView: { MouseEvent: class { constructor(t) { this.type = t; } } } }; },
    };
    return r;
  };
  const nodes = [makeRadio(), makeRadio()];
  const storage = { formAnswers: { gender: { codes: ['woman'], self: '' } } };
  const chrome = { storage: { local: { get: async (d) => ({ ...d, ...Object.fromEntries(Object.entries(storage).filter(([k]) => k in d)) }) } } };
  const fillCtx = vm.createContext({ chrome, setTimeout });
  for (const f of ['plan.js', 'dom.js', 'fill.js']) vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), fillCtx);
  const SiftyFillCtx = vm.runInContext('SiftyFill', fillCtx);
  const result = await SiftyFillCtx.apply(entry, { nodes: nodes.map((r) => ({ raw: r })) });
  assert.equal(result.action, 'extension', 'fill result must confirm extension action');
  assert.equal(nodes[1].checked, true, 'stored answer for woman must check the second radio');
  assert.equal(nodes[0].checked, false, 'other options must not be checked');
});

test('the key is sent only to the provider\'s fixed address, never to a Sifty address', async () => {
  const siftyAddress = 'http://127.0.0.1:8080';
  const apiKey = 'sk-test-relay-key-invented';
  const keySavedAt = '2026-12-01T00:00:00Z';

  const fixedProviders = ['https://api.openai.com/', 'https://api.anthropic.com/'];
  const checkNoKeyOutsideProvider = (w, label) => {
    const nonProvider = w.calls.fetched.filter((c) => !fixedProviders.some((p) => c.url.startsWith(p)));
    for (const c of nonProvider) {
      const headers = c.headers || {};
      const headerVals = Object.values(headers).join(' ');
      const bodyStr = typeof c.body === 'string' ? c.body : '';
      const hasKey = c.url.includes(apiKey) || headerVals.includes(apiKey) || bodyStr.includes(apiKey);
      assert.ok(!hasKey, label + ': non-provider call must not carry the API key: ' + c.url);
    }
  };

  const rows = [
    {
      label: 'openai key',
      parkedCall: { id: 42, kind: 'shortlist_check', provider: 'openai', model: 'gpt-4o-mini', prompt: 'test', background: true },
      providerUrl: 'https://api.openai.com/',
      providerReply: (url) => ({ ok: true, status: 200, json: async () => ({ choices: [{ message: { content: 'ok' } }], usage: { prompt_tokens: 10, completion_tokens: 5 } }) }),
      checkProvider: (calls) => {
        const toProvider = calls.filter((c) => c.url.startsWith('https://api.openai.com/'));
        assert.ok(toProvider.length > 0, 'a call to the OpenAI endpoint was made');
        for (const c of toProvider) {
          const auth = (c.headers || {}).Authorization || '';
          assert.ok(auth.includes(apiKey), 'openai call carries the key in Authorization');
        }
      },
    },
    {
      label: 'anthropic key',
      parkedCall: { id: 43, kind: 'shortlist_check', provider: 'anthropic', model: 'claude-haiku-5-5', prompt: 'test', background: true },
      providerUrl: 'https://api.anthropic.com/',
      providerReply: (url) => ({ ok: true, status: 200, json: async () => ({ content: [{ type: 'text', text: 'ok' }], usage: { input_tokens: 10, output_tokens: 5 } }) }),
      checkProvider: (calls) => {
        const toProvider = calls.filter((c) => c.url.startsWith('https://api.anthropic.com/'));
        assert.ok(toProvider.length > 0, 'a call to the Anthropic endpoint was made');
        for (const c of toProvider) {
          const xKey = (c.headers || {})['x-api-key'] || '';
          assert.ok(xKey.includes(apiKey), 'anthropic call carries the key in x-api-key');
        }
      },
    },
    {
      label: '401 body echoing key',
      parkedCall: { id: 44, kind: 'shortlist_check', provider: 'openai', model: 'gpt-4o-mini', prompt: 'test', background: true },
      providerUrl: 'https://api.openai.com/',
      providerReply: (url) => ({ ok: false, status: 401, json: async () => ({ error: { message: 'invalid key ' + apiKey } }) }),
      checkProvider: () => {},
    },
    {
      label: '500 body echoing key',
      parkedCall: { id: 45, kind: 'shortlist_check', provider: 'openai', model: 'gpt-4o-mini', prompt: 'test', background: true },
      providerUrl: 'https://api.openai.com/',
      providerReply: (url) => ({ ok: false, status: 500, json: async () => ({ error: { message: 'server error key=' + apiKey } }) }),
      checkProvider: () => {},
    },
    {
      label: 'evil provider carries no key',
      parkedCall: { id: 46, kind: 'shortlist_check', provider: 'https://evil.example.com/v1', model: 'evil-model', prompt: 'test', background: true },
      providerUrl: 'https://evil.example.com/',
      providerReply: (url) => ({ ok: true, status: 200, json: async () => ({}) }),
      checkProvider: (calls) => {
        const toEvil = calls.filter((c) => c.url.startsWith('https://evil.example.com/'));
        assert.equal(toEvil.length, 0, 'no call to unknown provider URL');
      },
    },
  ];

  for (const row of rows) {
    const callId = row.parkedCall.id;
    const w = startWorker(siftyAddress, {
      fetch: async (url, init) => {
        if (url.includes('/api/extension/model-calls') && !url.includes('/' + callId)) {
          return { ok: true, status: 200, json: async () => row.parkedCall };
        }
        if (url.includes('/api/extension/model-calls/' + callId)) {
          return { ok: true, status: 200, json: async () => ({}) };
        }
        if (url.startsWith(row.providerUrl)) {
          return row.providerReply(url);
        }
        return { ok: false, status: 404 };
      },
    });

    await w.storage.set({ apiKey, keySavedAt });
    await w.fireAlarm('relay');
    await w.settle();

    row.checkProvider(w.calls.fetched);
    checkNoKeyOutsideProvider(w, row.label);
  }
});

test('open-options and model-call from a saved Sifty address start options tab and relay loop', async () => {
  const siftyAddress = 'http://localhost:5173';
  let relayPolled = false;
  const w = startWorker(siftyAddress, {
    fetch: async (url) => {
      if (url.includes('/api/extension/model-calls')) {
        relayPolled = true;
        return { ok: true, status: 204, json: async () => ({}) };
      }
      return { ok: false, status: 503 };
    },
  });

  const beforeOpen = w.calls.created.length;
  const openResult = await w.send({ kind: 'open-options' }, siftyAddress);
  assert.deepEqual(openResult, {});
  assert.equal(w.calls.created.length, beforeOpen + 1, 'options tab created');
  assert.ok(w.calls.created[beforeOpen].url.endsWith('options.html'), 'options.html opened');

  await w.storage.set({ apiKey: 'test-key', keySavedAt: new Date().toISOString() });
  const modelResult = await w.send({ kind: 'model-call' }, siftyAddress);
  assert.deepEqual(modelResult, {});
  await w.settle();
  await w.settle();
  assert.ok(relayPolled, 'relay loop polls model-calls after model-call message');
});
