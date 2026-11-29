importScripts('address.js', 'pages.js');

const PAGE_SCRIPTS = ['plan.js', 'pages.js', 'collect.js', 'dom.js', 'fill.js', 'panel.js', 'content.js'];

const OPEN_TIMEOUT_MS = 30000;

const inject = (tabId) => chrome.scripting.executeScript({ target: { tabId }, files: PAGE_SCRIPTS });

chrome.action.onClicked.addListener((tab) => {
  inject(tab.id);
});

const formHosts = () => chrome.runtime.getManifest().host_permissions
  .filter((p) => p.startsWith('https://'))
  .map((p) => new URL(p.replace(/\*$/, '')).hostname);

const formPage = (raw) => {
  let u;
  try { u = new URL(raw); } catch { return null; }
  if (u.protocol !== 'https:' || u.username || u.password || !formHosts().includes(u.hostname)) return null;
  return u;
};

const openAndInject = (u, from) => new Promise((resolve) => {
  let tabId = null;
  let handled = false;
  const early = [];
  const finish = (answer) => {
    clearTimeout(timer);
    chrome.tabs.onUpdated.removeListener(onUpdated);
    resolve(answer);
  };
  const settle = (id, change, now) => {
    if (handled || id !== tabId || change.status !== 'complete') return;
    handled = true;
    if (!formPage(now && now.url)) return finish({ error: 'moved' });
    inject(id).then(() => finish({ opened: true }), () => finish({ error: 'inject' }));
  };
  const onUpdated = (...event) => (tabId === null ? early.push(event) : settle(...event));
  const timer = setTimeout(() => finish({ error: 'timeout' }), OPEN_TIMEOUT_MS);
  chrome.tabs.onUpdated.addListener(onUpdated);
  const where = from ? { windowId: from.windowId, openerTabId: from.id, index: from.index + 1 } : {};
  chrome.tabs.create({ url: SiftyPages.formAddress(u.href), active: true, ...where }).then((tab) => {
    tabId = tab.id;
    early.forEach((event) => settle(...event));
  }, () => finish({ error: 'open' }));
});

const external = async (msg, sender) => {
  let origin;
  try { origin = new URL(await siftyAddress()).origin; } catch { return { error: 'refused' }; }
  if (!sender || sender.origin !== origin || !msg) return { error: 'refused' };
  if (msg.kind === 'ping') {
    return { version: chrome.runtime.getManifest().version, hosts: formHosts() };
  }
  if (msg.kind === 'fill' && typeof msg.url === 'string') {
    const u = formPage(msg.url);
    return u ? openAndInject(u, sender.tab) : { error: 'host' };
  }
  return { error: 'refused' };
};

chrome.runtime.onMessageExternal.addListener((msg, sender, respond) => {
  external(msg, sender).then(respond);
  return true;
});

const route = (msg) => {
  if (msg.kind === 'ask') return ['POST', '/api/extension/fill', JSON.stringify(msg.body)];
  if (msg.kind === 'poll' && Number.isInteger(msg.form)) return ['GET', '/api/extension/fill/' + msg.form, undefined];
  return null;
};

const call = async (msg) => {
  const r = route(msg);
  if (!r) return { error: 'refused' };
  const address = await siftyAddress();
  try {
    const res = await fetch(address + r[1], { method: r[0], headers: r[2] ? { 'Content-Type': 'application/json' } : {}, body: r[2] });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) return { error: 'http', status: res.status, message: data.error || '' };
    return { data, address };
  } catch {
    return { error: 'offline' };
  }
};

chrome.runtime.onMessage.addListener((msg, sender, respond) => {
  call(msg).then(respond);
  return true;
});
