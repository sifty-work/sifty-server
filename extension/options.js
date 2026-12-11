const brand = document.querySelector('.brand');
const mark = SiftyPanel.logo();
mark.setAttribute('class', 'mark');
mark.setAttribute('aria-hidden', 'true');
mark.setAttribute('focusable', 'false');
brand.prepend(mark);

const input = document.getElementById('addresses');
const status = document.getElementById('status');
const editor = document.getElementById('editor');

const el = (tag, cls, text, attrs = {}) => {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  return node;
};

const line = (extra) => ({ stroke: 'currentColor', 'stroke-width': 1.6, ...extra });
const shape = (extra) => line({ fill: 'none', ...extra });
const ICONS = {
  warn: [['path', shape({ d: 'M10 2.5 18 17H2z', 'stroke-linejoin': 'round' })], ['path', line({ d: 'M10 8v4.2', 'stroke-linecap': 'round' })], ['circle', { cx: 10, cy: 14.6, r: 1, fill: 'currentColor' }]],
  retry: [['path', shape({ d: 'M16 10a6 6 0 1 1-1.8-4.3', 'stroke-linecap': 'round' })], ['path', shape({ d: 'M16.2 3.2v3.6h-3.6', 'stroke-linecap': 'round', 'stroke-linejoin': 'round' })]],
  help: [['circle', shape({ cx: 10, cy: 10, r: 8 })], ['path', shape({ d: 'M7.8 7.6a2.3 2.3 0 1 1 3.2 2.1c-.6.3-1 .8-1 1.5v.4', 'stroke-linecap': 'round' })], ['circle', { cx: 10, cy: 14.4, r: 1, fill: 'currentColor' }]],
};

const icon = (name) => {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 20 20');
  svg.setAttribute('aria-hidden', 'true');
  for (const [tag, attrs] of ICONS[name]) {
    const part = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs)) part.setAttribute(k, v);
    svg.appendChild(part);
  }
  return svg;
};

const message = (cls, icon_, id, ...lines) => {
  const body = el('div');
  body.append(...lines);
  const msg = el('div', 'msg ' + cls, undefined, { role: 'status', ...(id ? { id } : {}) });
  msg.append(icon(icon_), body);
  return msg;
};

const NAMES = { openai: 'OpenAI', anthropic: 'Anthropic' };
const WORDS = {
  none: { word: 'No key', cls: 'broken', icon: 'warn', say: (p) => 'Your model work waits until the extension has your ' + p + ' key.', primary: true },
  working: { word: 'Working', say: (p) => p + ' accepted the key on its last check.' },
  refused: { word: 'Refused', cls: 'broken', icon: 'warn', say: () => 'Background work stops until you save a new key.', primary: true },
  waiting: { word: 'Waiting', cls: 'retry', icon: 'retry', say: (p) => p + ' asked Sifty to slow down. Background work resumes in ten minutes; work you start still goes.' },
};
const TEN_MINUTES = 600000;

const heard = async (address) => {
  try {
    const res = await fetch(address + '/api/extension/model-key', { credentials: 'include' });
    return res.ok ? await res.json() : null;
  } catch {
    return null;
  }
};

const shownState = (server, local) => {
  if (server === 'refused') return { state: 'refused', text: local && local.state === 'refused' ? local.text : '' };
  if (server !== 'not-connected') return { state: server in WORDS ? server : 'none' };
  if (!local) return { state: 'none' };
  return { state: local.state === 'waiting' && Date.now() - local.at > TEN_MINUTES ? 'working' : local.state, text: local.text };
};

const showKey = async () => {
  const address = (await siftyAddresses())[0];
  const rows = document.getElementById('key-rows');
  const about = document.getElementById('about');
  const answer = await heard(address);
  const name = answer && NAMES[answer.provider];
  about.textContent = 'Sifty does your work with your own key. It stays in this browser and goes only to ' + (name || 'your provider') + '.';
  const provider = el('div', 'row');
  provider.append(el('div', 'label', 'Provider'));
  rows.replaceChildren(provider);
  const button = (primary) => {
    const actions = el('div', 'actions');
    actions.append(el('a', 'btn' + (primary ? ' primary' : ''), 'Open Settings › Models', { href: address + '/?settings=models', target: '_blank', rel: 'noopener' }));
    return actions;
  };
  if (!answer) {
    provider.append(el('div', 'value', 'Sifty did not answer at ' + address + '.'), button(false));
    return;
  }
  if (!name) {
    provider.append(message('decide', 'help', '', el('div', 't', 'Choose OpenAI or Anthropic in Sifty, Settings › Models, then type its key there.')), button(true));
    return;
  }
  provider.append(el('div', 'value', name));
  const local = (await chrome.storage.local.get({ keyStatus: null })).keyStatus;
  const shown = shownState(answer.keyState, local);
  const view = WORDS[shown.state];
  const key = el('div', 'row');
  key.append(el('div', 'label', 'Your key'));
  if (view.icon) {
    const lines = [el('div', 't', view.word), el('div', 'd', view.say(name))];
    if (shown.state === 'refused' && shown.text) lines.push(el('div', 'quote', shown.text));
    key.append(message(view.cls, view.icon, 'key-state', ...lines));
  } else {
    const state = el('div', 'state', undefined, { id: 'key-state', role: 'status' });
    state.append(el('span', 'word-ok', view.word));
    key.append(state, el('div', 'note', view.say(name)));
  }
  const way = el('div', 'row');
  way.append(el('div', 'value', 'Type your key in Sifty, Settings › Models.'), button(!!view.primary));
  rows.append(key, way);
};

const SEARCH_NAMES = { tavily: 'Tavily', firecrawl: 'Firecrawl' };
const SEARCH_WORDS = { none: 'No key', unchecked: 'Not checked', working: 'Working', refused: 'Refused', quota: 'Quota used up' };

const searchAsk = (kind, extra) => chrome.runtime.sendMessage({ kind, ...extra }).catch(() => ({ error: 'failed' }));

const chooseSearchProvider = (provider) => {
  for (const b of document.querySelectorAll('#search-provider button')) {
    const on = b.dataset.provider === provider;
    b.classList.toggle('on', on);
    b.setAttribute('aria-checked', on ? 'true' : 'false');
  }
};

const showSearch = async (problem) => {
  const answer = await searchAsk('search-key-status');
  const state = answer && answer.state in SEARCH_WORDS ? answer.state : 'none';
  const name = SEARCH_NAMES[answer && answer.provider];
  const line = el('span', state === 'working' ? 'word-ok' : 'label', SEARCH_WORDS[state] + (name && state !== 'none' ? ' · ' + name : ''));
  document.getElementById('search-state').replaceChildren(line);
  document.getElementById('search-note').textContent = problem || '';
  if (name) chooseSearchProvider(answer.provider);
};

const searchDo = async (kind, extra) => {
  const answer = await searchAsk(kind, extra);
  await showSearch(answer && answer.error ? 'The provider did not give a clear answer. Try again.' : '');
};

document.getElementById('search-save').addEventListener('click', async () => {
  const keyField = document.getElementById('search-key');
  const key = keyField.value.trim();
  if (!key) return;
  keyField.value = '';
  await searchDo('search-key-save', { provider: document.querySelector('#search-provider button[aria-checked="true"]').dataset.provider, key });
});

for (const b of document.querySelectorAll('#search-provider button')) b.addEventListener('click', () => chooseSearchProvider(b.dataset.provider));

document.getElementById('search-check').addEventListener('click', () => searchDo('search-key-check'));
document.getElementById('search-remove').addEventListener('click', () => searchDo('search-key-remove'));

const showAddresses = async () => {
  const list = await siftyAddresses();
  document.getElementById('address-list').replaceChildren(...list.map((a) => el('div', 'addr', a)));
  input.value = list.join('\n');
};

const offered = siftyOrigin(new URLSearchParams(location.search).get('address'));

showAddresses().then(async () => {
  const list = await siftyAddresses();
  if (offered && !list.includes(offered)) {
    input.value = [offered, ...list].join('\n');
    editor.hidden = false;
    status.textContent = 'Press Save to use ' + offered + '.';
  }
});

document.getElementById('edit').addEventListener('click', () => { editor.hidden = false; });

document.getElementById('save').addEventListener('click', async () => {
  const lines = input.value.split('\n').map((l) => l.trim()).filter(Boolean);
  const bad = lines.find((l) => !siftyOrigin(l));
  if (bad !== undefined) {
    status.textContent = 'Not a Sifty address: ' + bad;
    return;
  }
  await chrome.storage.local.set({ addresses: lines.map(siftyOrigin) });
  await showAddresses();
  status.textContent = 'Saved';
  showKey();
});

showKey();
showSearch();
