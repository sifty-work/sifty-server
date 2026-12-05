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

const formHosts = () => chrome.runtime.getManifest().host_permissions
  .filter((p) => p.startsWith('https://') && p !== SIFTY_DEFAULT_ADDRESS + '/*')
  .map((p) => new URL(p.replace(/\*$/, '')).hostname);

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
  if (msg.kind === 'open-options') {
    return openOptions();
  }
  if (msg.kind === 'model-call') {
    relayLoop(origin);
    return {};
  }
  if (msg.kind === 'ping') {
    return { version: chrome.runtime.getManifest().version, hosts: formHosts(), ...((await broken()) ? { broken: true } : {}) };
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

const PROVIDER_URL = {
  openai: 'https://api.openai.com/v1/chat/completions',
  anthropic: 'https://api.anthropic.com/v1/messages',
};

const relayProviderCall = async (key, provider, model, prompt, schema, temperature) => {
  const url = PROVIDER_URL[provider];
  if (!url) return { failClass: 'failed' };
  const ac = new AbortController();
  const abortTimer = setTimeout(() => ac.abort(), 4 * 60 * 1000);
  const keepAlive = setInterval(() => chrome.runtime.getPlatformInfo(), 20000);
  let r;
  try {
    if (provider === 'openai') {
      const body = { model, messages: [{ role: 'user', content: prompt }], max_tokens: 4096 };
      if (temperature !== undefined && temperature !== null) body.temperature = temperature;
      if (schema) body.response_format = { type: 'json_schema', json_schema: { name: 'result', schema, strict: true } };
      r = await fetch(url, { method: 'POST', headers: { 'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal: ac.signal });
    } else {
      const body = { model, messages: [{ role: 'user', content: prompt }], max_tokens: 4096 };
      if (temperature !== undefined && temperature !== null) body.temperature = temperature;
      if (schema) { body.tools = [{ name: 'result', input_schema: schema }]; body.tool_choice = { type: 'tool', name: 'result' }; }
      r = await fetch(url, { method: 'POST', headers: { 'x-api-key': key, 'anthropic-version': '2023-06-01', 'anthropic-dangerous-direct-browser-access': 'true', 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal: ac.signal });
    }
  } catch { return { failClass: 'failed' }; } finally { clearTimeout(abortTimer); clearInterval(keepAlive); }
  if (r.status === 401 || r.status === 403) {
    let refusalText = '';
    try { const d = await r.json(); refusalText = String((d.error && (d.error.message || d.error)) || '').slice(0, 300); } catch {}
    return { failClass: 'refused', refusalText };
  }
  if (r.status === 429) return { failClass: 'limit' };
  if (!r.ok) return { failClass: 'failed' };
  let data;
  try { data = await r.json(); } catch { return { failClass: 'failed' }; }
  if (provider === 'openai') {
    const c = data.choices && data.choices[0];
    if (!c) return { failClass: 'failed' };
    return { text: c.message.content || '', inTokens: (data.usage || {}).prompt_tokens || 0, outTokens: (data.usage || {}).completion_tokens || 0 };
  }
  const block = data.content && data.content[0];
  if (!block) return { failClass: 'failed' };
  const text = block.type === 'tool_use' ? JSON.stringify(block.input) : (block.text || '');
  return { text, inTokens: (data.usage || {}).input_tokens || 0, outTokens: (data.usage || {}).output_tokens || 0 };
};

const relayLoop = async (address) => {
  const stored = await chrome.storage.local.get({ apiKey: '', keySavedAt: '' });
  const { apiKey, keySavedAt } = stored;
  if (!apiKey || !keySavedAt) return;
  let res;
  try {
    res = await fetch(address + '/api/extension/model-calls?waitSecs=20&keySavedAt=' + encodeURIComponent(keySavedAt), { credentials: 'include' });
  } catch { return; }
  if (res.status !== 200) return;
  let call;
  try { call = await res.json(); } catch { return; }
  if (!call || !call.id) return;
  const answer = await relayProviderCall(apiKey, call.provider, call.model, call.prompt, call.schema, call.temperature)
    .catch(() => ({ failClass: 'failed' }));
  const { refusalText, ...postAnswer } = answer;
  if (answer.failClass === 'refused' && refusalText) {
    chrome.storage.local.set({ lastRefusalText: refusalText });
  } else if (answer.text) {
    chrome.storage.local.set({ lastRefusalText: '' });
  }
  try {
    await fetch(address + '/api/extension/model-calls/' + call.id, { method: 'POST', headers: { 'Content-Type': 'application/json' }, credentials: 'include', body: JSON.stringify(postAnswer) });
  } catch {}
};

chrome.alarms.onAlarm.addListener(async (alarm) => {
  if (alarm.name !== 'relay') return;
  const addresses = await siftyAddresses();
  for (const address of addresses) relayLoop(address);
});

chrome.alarms.create('relay', { periodInMinutes: 0.5 });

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

const outcome = async (msg, sender) => {
  const run = await running();
  if (!ofRun(run, sender) || typeof msg.pressed !== 'boolean') return { error: 'refused' };
  await finish(run, msg.pressed, String(msg.reason || '').slice(0, 300));
  return {};
};

const openOptions = async () => {
  await chrome.tabs.create({ url: chrome.runtime.getURL('options.html') });
  return {};
};

const TEST_MODEL = { openai: 'gpt-4o-mini', anthropic: 'claude-haiku-5-5' };

chrome.runtime.onMessage.addListener((msg, sender, respond) => {
  const kind = msg && msg.kind;
  if (kind === 'check-key') {
    chrome.storage.local.get({ apiKey: '' }).then(async (stored) => {
      if (!stored.apiKey) { respond({ keyState: 'No key saved' }); return; }
      const provider = msg.provider;
      const model = TEST_MODEL[provider];
      if (!model) { respond({ keyState: 'Unknown provider' }); return; }
      const r = await relayProviderCall(stored.apiKey, provider, model, 'hi', null, null);
      if (r.failClass === 'refused') {
        const text = r.refusalText || '';
        await chrome.storage.local.set({ lastRefusalText: text });
        respond({ keyState: 'Refused', refusalText: text });
      } else if (r.failClass === 'limit') {
        respond({ keyState: 'Rate limited' });
      } else if (r.failClass === 'failed') {
        respond({ keyState: 'Error' });
      } else {
        await chrome.storage.local.set({ lastRefusalText: '' });
        respond({ keyState: 'Working' });
      }
    });
    return true;
  }
  if (kind === 'open-options') { openOptions().then(respond); return true; }
  if (kind === 'model-call') {
    originOfTab(sender.tab).then((address) => { relayLoop(address); respond({}); });
    return true;
  }
  (kind === 'cv' ? cv(sender) : kind === 'outcome' ? outcome(msg, sender) : call(msg, sender)).then(respond);
  return true;
});
