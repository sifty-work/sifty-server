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

const startWorker = (address = 'http://localhost:5173') => {
  const calls = { created: [], injected: [], removed: 0 };
  const external = [];
  const updated = [];
  const chrome = {
    runtime: { onMessage: { addListener() {} }, onMessageExternal: { addListener: (f) => external.push(f) }, getManifest: () => manifest },
    action: { onClicked: { addListener: (f) => { calls.click = f; } } },
    storage: { local: { get: async (d) => ({ ...d, address }) } },
    scripting: { executeScript: async (o) => { calls.injected.push(o); } },
    tabs: {
      create: async (o) => { calls.created.push(o); return { id: 7 }; },
      onUpdated: { addListener: (f) => updated.push(f), removeListener: (f) => { calls.removed++; updated.splice(updated.indexOf(f), 1); } },
    },
  };
  const ctx = vm.createContext({ chrome, URL, setTimeout, clearTimeout, importScripts: (...files) => files.forEach((f) => vm.runInContext(fs.readFileSync(path.join(__dirname, f), 'utf8'), ctx)) });
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'worker.js'), 'utf8'), ctx);
  const send = (msg, origin) => new Promise((resolve) => external[0](msg, { origin }, (r) => resolve(JSON.parse(JSON.stringify(r)))));
  const settle = () => new Promise((r) => setImmediate(r));
  const loaded = async (url) => { for (const f of [...updated]) f(7, { status: 'complete' }, { url }); await settle(); };
  return { calls, send, loaded, settle };
};

const scriptFiles = (calls) => calls.injected.filter((o) => o.files).map((o) => o.files);

test('a message from any page other than the configured Sifty address opens nothing', async () => {
  const w = startWorker('http://localhost:5173');
  const fill = { kind: 'fill', url: 'https://jobs.lever.co/acme/0a1b2c3d-0000-4000-8000-000000000001' };
  for (const origin of ['https://evil.example', 'http://localhost:5174', 'http://localhost', 'http://127.0.0.1:5173', undefined]) {
    assert.deepEqual(await w.send(fill, origin), { error: 'refused' }, String(origin));
    assert.deepEqual(await w.send({ kind: 'ping' }, origin), { error: 'refused' }, String(origin));
  }
  assert.equal(w.calls.created.length, 0);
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
  assert.ok(!ping.hosts.some((h) => h === 'localhost' || h === '127.0.0.1'));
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
  await w.loaded('https://login.example.com/sso');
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

const startSearchField = (optionTexts) => {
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

  const run = async (value) => {
    const entry = { key: 'location', label: 'Location', action: 'combo', value };
    const pending = vm.runInContext('SiftyFill', ctx).apply(entry, { node: { raw: input } });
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
  } finally {
    mock.timers.reset();
  }
});
