importScripts('address.js', 'pages.js');

const PAGE_SCRIPTS = ['plan.js', 'pages.js', 'collect.js', 'dom.js', 'fill.js', 'panel.js', 'submit.js', 'content.js'];

const OPEN_TIMEOUT_MS = 30000;
const RUN_LIMIT_MS = 600000;

const inject = async (tabId, mode) => {
  if (await broken()) throw new Error('The extension needs a reload: press the reload arrow on its card in chrome://extensions.');
  await chrome.scripting.executeScript({ target: { tabId }, func: (m) => { window.siftyMode = m; }, args: [mode] });
  return chrome.scripting.executeScript({ target: { tabId }, files: PAGE_SCRIPTS });
};

const refused = (e) => ({ error: 'inject', message: String((e && e.message) || e || '').slice(0, 300) });

const readable = (file) => fetch(chrome.runtime.getURL(file)).then((res) => (res.ok ? res : null), () => null);

const broken = async () => {
  const disk = await readable('manifest.json');
  const folder = disk && (await disk.json().catch(() => null));
  const scripts = await Promise.all(PAGE_SCRIPTS.map(readable));
  return !(folder && folder.version === chrome.runtime.getManifest().version && scripts.every(Boolean));
};

chrome.action.onClicked.addListener((tab) => {
  inject(tab.id, 'fill');
});

const session = {
  get: async (key, fallback) => (await chrome.storage.session.get({ [key]: fallback }))[key],
  set: (key, value) => chrome.storage.session.set({ [key]: value }),
};

const outcomes = async () => (await chrome.storage.local.get({ outcomes: {} })).outcomes;

const rememberOrigin = async (id, origin) => session.set('origins', { ...(await session.get('origins', {})), [id]: origin });

const rememberTab = async (address, id, origin) => {
  await session.set('tabs', { ...(await session.get('tabs', {})), [address]: id });
  await rememberOrigin(id, origin);
};

const originOfTab = async (tab) => {
  const list = await siftyAddresses();
  const origin = tab && (await session.get('origins', {}))[tab.id];
  return list.includes(origin) ? origin : list[0];
};

const running = async () => {
  const run = await session.get('running', null);
  return run && Date.now() - run.at < RUN_LIMIT_MS ? run : null;
};

const finish = async (run, pressed, reason) => {
  const all = await outcomes();
  all[run.address] = { pressed, at: new Date().toISOString(), ...(pressed ? {} : { reason }) };
  await chrome.storage.local.set({ outcomes: all });
  await session.set('running', null);
};

chrome.tabs.onRemoved.addListener(async (id) => {
  const run = await running();
  if (run && run.tab === id) await finish(run, false, 'the page changed');
});

const PROVIDERS = {
  openai: { use: 'model', url: 'https://api.openai.com/v1/chat/completions', test: 'gpt-4o-mini' },
  anthropic: { use: 'model', url: 'https://api.anthropic.com/v1/messages', test: 'claude-haiku-5-5' },
  tavily: { use: 'search', url: 'https://api.tavily.com/search' },
  firecrawl: { use: 'search', url: 'https://api.firecrawl.dev/v2/search' },
};

const providerFor = (name, use) => (typeof name === 'string' && Object.hasOwn(PROVIDERS, name) && PROVIDERS[name].use === use ? PROVIDERS[name] : null);

const formHosts = () => chrome.runtime.getManifest().host_permissions
  .filter((p) => p.startsWith('https://') && p !== SIFTY_DEFAULT_ADDRESS + '/*')
  .map((p) => new URL(p.replace(/\*$/, '')).hostname)
  .filter((host) => !Object.values(PROVIDERS).some((v) => new URL(v.url).hostname === host));

const formPage = (raw) => {
  let u;
  try { u = new URL(raw); } catch { return null; }
  if (u.protocol !== 'https:' || u.username || u.password || !formHosts().includes(u.hostname)) return null;
  return u;
};

const openAndInject = (u, from, mode, remember) => new Promise((resolve) => {
  let tabId = null;
  let handled = false;
  const early = [];
  const end = (answer) => {
    clearTimeout(timer);
    chrome.tabs.onUpdated.removeListener(onUpdated);
    resolve(answer);
  };
  const settle = (id, change, now) => {
    if (handled || id !== tabId || change.status !== 'complete') return;
    handled = true;
    if (!formPage(now && now.url)) return end({ error: 'moved' });
    inject(id, mode).then(() => end({ opened: true }), (e) => end(refused(e)));
  };
  const onUpdated = (...event) => (tabId === null ? early.push(event) : settle(...event));
  const timer = setTimeout(() => end({ error: 'timeout' }), OPEN_TIMEOUT_MS);
  chrome.tabs.onUpdated.addListener(onUpdated);
  const where = from ? { windowId: from.windowId, openerTabId: from.id, index: from.index + 1 } : {};
  chrome.tabs.create({ url: SiftyPages.formAddress(u.href), active: true, ...where }).then((tab) => {
    tabId = tab.id;
    remember(tab.id);
    early.forEach((event) => settle(...event));
  }, () => end({ error: 'open' }));
});

let starting = false;

const submit = async (u, repeat, from, origin) => {
  if (starting) return { error: 'busy' };
  starting = true;
  try {
    const address = SiftyPages.formAddress(u.href);
    if (await running()) return { error: 'busy' };
    const done = (await outcomes())[address];
    if (done && done.pressed && !repeat) return { error: 'pressed', at: done.at };
    const claim = (id) => session.set('running', { address, tab: id, at: Date.now() });
    await claim(null);
    const known = (await session.get('tabs', {}))[address];
    const tab = known === undefined ? null : await chrome.tabs.get(known).catch(() => null);
    let answer;
    if (tab && SiftyPages.postingAddress(tab.url || '') === SiftyPages.postingAddress(u.href)) {
      await claim(known);
      await rememberOrigin(known, origin);
      await chrome.tabs.update(known, { active: true });
      answer = await inject(known, 'submit').then(() => ({ opened: true }), refused);
    } else {
      answer = await openAndInject(u, from, 'submit', (id) => Promise.all([claim(id), rememberTab(address, id, origin)]));
    }
    if (answer.error) await session.set('running', null);
    return answer.error ? answer : { started: true };
  } finally {
    starting = false;
  }
};

const KEY_ALARM = 'model-key-poll';
const PAGE_LIMIT = 8 * 1024 * 1024;
const ALLOW_PAGE = { width: 460, height: 300 };

const siteOf = (pattern) => {
  const found = /^(https:\/\/[^/*]+)\/\*$/.exec(pattern);
  return found ? found[1] : null;
};

const allowedSites = async () => {
  const fixed = chrome.runtime.getManifest().host_permissions;
  const { origins } = await chrome.permissions.getAll();
  return origins.filter((pattern) => !fixed.includes(pattern)).map(siteOf).filter(Boolean);
};

const siteOfAddress = (raw) => {
  try {
    const u = new URL(raw);
    return u.protocol === 'https:' && !u.username && !u.password ? u.origin : null;
  } catch {
    return null;
  }
};

const keyStore = (act, mode) => new Promise((resolve, reject) => {
  const open = indexedDB.open('sifty-model-key', 1);
  open.onupgradeneeded = () => open.result.createObjectStore('keys');
  open.onerror = () => reject(open.error);
  open.onsuccess = () => {
    const req = act(open.result.transaction('keys', mode).objectStore('keys'));
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  };
});

const savedKey = async () => (await chrome.storage.local.get({ modelKey: null })).modelKey;

const anyKey = async () => (await savedKey()) || (await savedSearchKey()) || (await allowedSites()).length > 0;

const keepAlarm = () => chrome.alarms.create(KEY_ALARM, { periodInMinutes: 0.5 });

const savedSearchKey = async () => (await chrome.storage.local.get({ searchKey: null })).searchKey;

const decrypted = async (saved, slot = 'model') => {
  const cryptoKey = await keyStore((s) => s.get(slot), 'readonly');
  const plain = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: new Uint8Array(saved.iv) }, cryptoKey, new Uint8Array(saved.data));
  return new TextDecoder().decode(plain);
};

const askProvider = async (provider, key, { model, prompt, schema, temperature, maxTokens }) => {
  const messages = [{ role: 'user', content: prompt }];
  const anthropic = provider === 'anthropic';
  const body = anthropic
    ? { model, max_tokens: maxTokens || 4096, messages, ...(typeof temperature === 'number' ? { temperature } : {}), ...(schema ? { tools: [{ name: 'answer', description: 'The answer.', input_schema: schema }], tool_choice: { type: 'tool', name: 'answer' } } : {}) }
    : { model, messages, ...(maxTokens ? { max_tokens: maxTokens } : {}), ...(typeof temperature === 'number' ? { temperature } : {}), ...(schema ? { response_format: { type: 'json_schema', json_schema: { name: 'output', strict: false, schema } } } : {}) };
  const headers = anthropic
    ? { 'Content-Type': 'application/json', 'x-api-key': key, 'anthropic-version': '2023-06-01', 'anthropic-dangerous-direct-browser-access': 'true' }
    : { 'Content-Type': 'application/json', Authorization: 'Bearer ' + key };
  const alive = setInterval(() => chrome.runtime.getPlatformInfo(), 20000);
  try {
    const res = await fetch(PROVIDERS[provider].url, { method: 'POST', headers, body: JSON.stringify(body), signal: AbortSignal.timeout(240000) });
    const raw = await res.text().catch(() => '');
    if (!res.ok) return { status: res.status, refusal: raw.split(key).join('').slice(0, 300) };
    const data = JSON.parse(raw);
    if (anthropic) {
      const part = (data.content || []).find((c) => (schema ? c.type === 'tool_use' : c.type === 'text'));
      const text = part ? (schema ? JSON.stringify(part.input) : part.text) : null;
      return { status: res.status, text, inTokens: (data.usage || {}).input_tokens || 0, outTokens: (data.usage || {}).output_tokens || 0 };
    }
    const text = data.choices && data.choices[0] && data.choices[0].message.content;
    return { status: res.status, text: typeof text === 'string' ? text : null, inTokens: (data.usage || {}).prompt_tokens || 0, outTokens: (data.usage || {}).completion_tokens || 0 };
  } catch {
    return { status: 0 };
  } finally {
    clearInterval(alive);
  }
};

const stateOf = (status) => (status === 401 || status === 403 ? 'refused' : status === 429 ? 'waiting' : status >= 200 && status < 500 ? 'working' : null);

const remember = (state, text) => chrome.storage.local.set({ keyStatus: { state, at: Date.now(), ...(text ? { text } : {}) } });

const postTo = (address, path, body) => fetch(address + path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), credentials: 'include' });

const sealed = async (provider, key, slot) => {
  const cryptoKey = await crypto.subtle.generateKey({ name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const data = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, cryptoKey, new TextEncoder().encode(key));
  await keyStore((s) => s.put(cryptoKey, slot), 'readwrite');
  return { provider, iv: Array.from(iv), data: Array.from(new Uint8Array(data)), savedAt: Date.now() };
};

const saveKey = async (address, msg) => {
  const key = typeof msg.key === 'string' ? msg.key.trim() : '';
  if (!providerFor(msg.provider, 'model') || !key) return { error: 'refused' };
  await chrome.storage.local.set({ modelKey: await sealed(msg.provider, key, 'model'), keyStatus: null });
  keepAlarm();
  const tried = await askProvider(msg.provider, key, { model: PROVIDERS[msg.provider].test, prompt: 'Reply with one word.', maxTokens: 1 });
  const state = stateOf(tried.status);
  if (!state) return { error: 'failed' };
  await remember(state, state === 'refused' ? tried.refusal : '');
  await postTo(address, '/api/extension/model-key', { state }).catch(() => null);
  return { state };
};

const searchStateOf = (status) => (status === 401 || status === 403 ? 'refused' : [402, 429, 432, 433].includes(status) ? 'quota' : status >= 200 && status < 300 ? 'working' : null);

const rememberSearch = (state) => chrome.storage.local.set({ searchStatus: { state, at: Date.now() } });

const listed = (provider, data) => {
  const items = provider === 'tavily' ? data && data.results : data && data.data && data.data.web;
  if (!Array.isArray(items)) return null;
  const out = [];
  for (const item of items) {
    if (out.length === 10) break;
    if (!item || typeof item.url !== 'string' || !/^https?:\/\//i.test(item.url)) continue;
    out.push({ title: typeof item.title === 'string' ? item.title : '', url: item.url });
  }
  return out;
};

const searchProvider = async (provider, key, query) => {
  const body = provider === 'tavily' ? { query, max_results: 10 } : { query, limit: 10 };
  try {
    const res = await fetch(PROVIDERS[provider].url, { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + key }, body: JSON.stringify(body), signal: AbortSignal.timeout(60000) });
    if (!res.ok) return { status: res.status };
    const data = await res.json().catch(() => null);
    return { status: res.status, results: listed(provider, data) };
  } catch {
    return { status: 0 };
  }
};

const searchAnswer = (state, results) => {
  if (state === 'refused') return { failure: 'refused' };
  if (state === 'quota') return { failure: 'limit' };
  return state === 'working' && results ? { results } : { failure: 'failed' };
};

const runSearch = async (task) => {
  const saved = await savedSearchKey();
  if (!saved || task.provider !== saved.provider || typeof task.query !== 'string') return { failure: 'failed' };
  let key;
  try { key = await decrypted(saved, 'search'); } catch { return { failure: 'failed' }; }
  const done = await searchProvider(saved.provider, key, task.query);
  const state = searchStateOf(done.status);
  if (state) await rememberSearch(state);
  return searchAnswer(state, done.results);
};

const announceSearchKey = async (provider, state) => {
  await Promise.all((await siftyAddresses()).map((address) => postTo(address, '/api/extension/search-key', { provider, state }).catch(() => null)));
};

const checkSearchKey = async () => {
  const saved = await savedSearchKey();
  if (!saved) return { error: 'failed' };
  let key;
  try { key = await decrypted(saved, 'search'); } catch { return { error: 'failed' }; }
  const state = searchStateOf((await searchProvider(saved.provider, key, 'Sifty')).status);
  if (!state) return { error: 'failed' };
  await rememberSearch(state);
  await announceSearchKey(saved.provider, state);
  return { provider: saved.provider, state };
};

const searchKeyMessage = async (msg) => {
  if (msg.kind === 'search-key-status') {
    const saved = await savedSearchKey();
    if (!saved) return { state: 'none' };
    const status = (await chrome.storage.local.get({ searchStatus: null })).searchStatus;
    return { provider: saved.provider, state: status ? status.state : 'unchecked' };
  }
  if (msg.kind === 'search-key-remove') {
    const saved = await savedSearchKey();
    await keyStore((s) => s.delete('search'), 'readwrite');
    await chrome.storage.local.set({ searchKey: null, searchStatus: null });
    if (saved) await announceSearchKey(saved.provider, 'none');
    return {};
  }
  if (msg.kind === 'search-key-check') return checkSearchKey();
  const key = typeof msg.key === 'string' ? msg.key.trim() : '';
  if (msg.kind !== 'search-key-save' || !providerFor(msg.provider, 'search') || !key) return { error: 'refused' };
  await chrome.storage.local.set({ searchKey: await sealed(msg.provider, key, 'search'), searchStatus: null });
  keepAlarm();
  const state = searchStateOf((await searchProvider(msg.provider, key, 'Sifty')).status);
  if (state) await rememberSearch(state);
  await announceSearchKey(msg.provider, state || 'none');
  return state ? { provider: msg.provider, state } : { error: 'failed' };
};

const runPage = async (task) => {
  const site = siteOfAddress(task.url);
  if (!site || !(await allowedSites()).includes(site)) return { failure: 'failed' };
  try {
    const res = await fetch(task.url, { credentials: 'omit', signal: AbortSignal.timeout(60000) });
    const body = await res.text();
    if (body.length > PAGE_LIMIT) return { failure: 'failed' };
    return { status: res.status, contentType: res.headers.get('Content-Type') || '', url: res.url, retryAfter: res.headers.get('Retry-After') || '', body };
  } catch {
    return { failure: 'failed' };
  }
};

const runTask = async (task) => {
  if (task && task.type === 'page') return runPage(task);
  if (task && task.type === 'search') return runSearch(task);
  const saved = await savedKey();
  if (!saved || !task || task.type !== 'model' || task.provider !== saved.provider || typeof task.prompt !== 'string') return { failure: 'failed' };
  let key;
  try { key = await decrypted(saved); } catch { return { failure: 'failed' }; }
  const done = await askProvider(saved.provider, key, { model: task.model, prompt: task.prompt, schema: task.schema, temperature: task.temperature });
  const state = stateOf(done.status);
  if (state && state !== 'working') await remember(state, state === 'refused' ? done.refusal : '');
  if (state === 'refused') return { failure: 'refused' };
  if (state === 'waiting') return { failure: 'limit' };
  if (state !== 'working' || done.status !== 200 || typeof done.text !== 'string') return { failure: 'failed' };
  await remember('working', '');
  return { text: done.text, inTokens: done.inTokens, outTokens: done.outTokens };
};

const polling = new Set();

const drain = async (address) => {
  if (polling.has(address)) return;
  polling.add(address);
  try {
    for (;;) {
      const sites = await allowedSites();
      const query = sites.map((site) => 'sites=' + encodeURIComponent(site)).join('&');
      const res = await fetch(address + '/api/extension/tasks' + (query ? '?' + query : ''), { credentials: 'include' }).catch(() => null);
      if (!res || res.status !== 200) return;
      const task = await res.json().catch(() => null);
      if (!task || !['string', 'number'].includes(typeof task.id)) return;
      const result = await runTask(task).catch(() => ({ failure: 'failed' }));
      await postTo(address, '/api/extension/tasks/' + encodeURIComponent(task.id), result).catch(() => null);
    }
  } finally {
    polling.delete(address);
  }
};

const poll = async () => { await Promise.all((await siftyAddresses()).map(drain)); };

chrome.alarms.onAlarm.addListener(async (alarm) => {
  if (alarm.name === KEY_ALARM && (await anyKey())) poll();
});

anyKey().then((saved) => { if (saved) keepAlarm(); });

chrome.permissions.onAdded.addListener(() => { keepAlarm(); poll(); });

const external = async (msg, sender) => {
  const origin = sender && sender.origin;
  if (!msg || typeof origin !== 'string') return { error: 'refused' };
  if (msg.kind === 'use-address') {
    if (siftyOrigin(origin) !== origin) return { error: 'refused' };
    if (!origin.startsWith('https://')) {
      await chrome.tabs.create({ url: chrome.runtime.getURL('options.html') + '?address=' + encodeURIComponent(origin) });
      return { error: 'confirm' };
    }
    const list = await siftyAddresses();
    await chrome.storage.local.set({ addresses: [origin, ...list.filter((a) => a !== origin)] });
    return { ok: true };
  }
  if (!(await siftyAddresses()).includes(origin)) {
    return msg.kind === 'ping' && siftyOrigin(origin) === origin ? { error: 'address' } : { error: 'refused' };
  }
  if (msg.kind === 'save-key') return saveKey(origin, msg);
  if (msg.kind === 'open-options') {
    await chrome.runtime.openOptionsPage();
    return {};
  }
  if (msg.kind === 'wake') {
    poll();
    return {};
  }
  if (msg.kind === 'ping') {
    return { version: chrome.runtime.getManifest().version, hosts: formHosts(), sites: await allowedSites(), ...((await broken()) ? { broken: true } : {}) };
  }
  if (msg.kind === 'allow-site') {
    const site = siteOfAddress(msg.url);
    if (!site) return { error: 'site' };
    await chrome.windows.create({ url: chrome.runtime.getURL('allow.html') + '?site=' + encodeURIComponent(site), type: 'popup', focused: true, ...ALLOW_PAGE });
    return {};
  }
  if (msg.kind === 'fill' && typeof msg.url === 'string') {
    const u = formPage(msg.url);
    return u ? openAndInject(u, sender.tab, 'fill', (id) => rememberTab(SiftyPages.formAddress(u.href), id, origin)) : { error: 'host' };
  }
  if (msg.kind === 'submit' && typeof msg.url === 'string') {
    const u = formPage(msg.url);
    return u ? submit(u, msg.repeat === true, sender.tab, origin) : { error: 'host' };
  }
  if (msg.kind === 'status' && typeof msg.url === 'string') {
    const address = SiftyPages.formAddress(msg.url);
    const run = await running();
    return run && run.address === address ? { running: true } : (await outcomes())[address] || {};
  }
  if (msg.kind === 'answers' && msg.set === undefined) {
    const stored = await chrome.storage.local.get({ formAnswers: {} });
    return { answers: stored.formAnswers };
  }
  if (msg.kind === 'answers' && msg.set !== null && typeof msg.set === 'object') {
    const allowed = ['gender', 'race', 'ethnicity', 'disability', 'veteran'];
    const keys = Object.keys(msg.set);
    for (const k of keys) {
      if (!allowed.includes(k)) return { error: 'refused' };
      const v = msg.set[k];
      if (!v || !Array.isArray(v.codes) || (v.self !== undefined && typeof v.self !== 'string')) return { error: 'refused' };
    }
    const existing = await chrome.storage.local.get({ formAnswers: {} });
    await chrome.storage.local.set({ formAnswers: { ...existing.formAnswers, ...msg.set } });
    return {};
  }
  return { error: 'refused' };
};

chrome.runtime.onMessageExternal.addListener((msg, sender, respond) => {
  external(msg, sender).then(respond);
  return true;
});

const call = async (msg, sender) => {
  if (msg.kind !== 'ask') return { error: 'refused' };
  const address = await originOfTab(sender.tab);
  try {
    const res = await fetch(address + '/api/extension/fill', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(msg.body), credentials: 'include' });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) return { error: 'http', status: res.status, message: data.error || '', address };
    return { data, address };
  } catch {
    return { error: 'offline' };
  }
};

const ofRun = (run, sender) => run && sender.tab && sender.tab.id === run.tab;

const cv = async (sender) => {
  if (!ofRun(await running(), sender)) return { error: 'refused' };
  const address = await originOfTab(sender.tab);
  try {
    const res = await fetch(address + '/api/extension/cv', { credentials: 'include' });
    if (res.status === 404) return { error: 'nocv' };
    if (!res.ok) return { error: 'http', status: res.status };
    const named = /filename="?([^";]+)"?/.exec(res.headers.get('Content-Disposition') || '');
    let binary = '';
    for (const b of new Uint8Array(await res.arrayBuffer())) binary += String.fromCharCode(b);
    return { name: named ? named[1] : 'CV.pdf', type: res.headers.get('Content-Type') || 'application/pdf', data: btoa(binary) };
  } catch {
    return { error: 'offline' };
  }
};

const font = async () => {
  const res = await readable('fonts/tiny5.woff2');
  if (!res) return { error: 'missing' };
  let binary = '';
  for (const b of new Uint8Array(await res.arrayBuffer())) binary += String.fromCharCode(b);
  return { data: btoa(binary) };
};

const outcome = async (msg, sender) => {
  const run = await running();
  if (!ofRun(run, sender) || typeof msg.pressed !== 'boolean') return { error: 'refused' };
  await finish(run, msg.pressed, String(msg.reason || '').slice(0, 300));
  return {};
};

const fromOptions = (sender) => {
  const page = chrome.runtime.getURL('options.html');
  const url = sender && sender.url;
  return !!sender && sender.id === chrome.runtime.id && typeof url === 'string' && url.startsWith(page) && (url.length === page.length || '?#'.includes(url[page.length]));
};

chrome.runtime.onMessage.addListener((msg, sender, respond) => {
  const kind = msg && msg.kind;
  if (typeof kind === 'string' && kind.startsWith('search-key-')) {
    (fromOptions(sender) ? searchKeyMessage(msg) : Promise.resolve({ error: 'refused' })).then(respond);
    return true;
  }
  (kind === 'cv' ? cv(sender) : kind === 'font' ? font() : kind === 'outcome' ? outcome(msg, sender) : call(msg, sender)).then(respond);
  return true;
});
