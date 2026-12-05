document.querySelector('header').prepend(SiftyPanel.logo());
const input = document.getElementById('addresses');
const status = document.getElementById('status');
const keyInput = document.getElementById('api-key');
const keyState = document.getElementById('key-state');
const refusalText = document.getElementById('refusal-text');

const PROVIDER_URL = {
  openai: 'https://api.openai.com/v1/chat/completions',
  anthropic: 'https://api.anthropic.com/v1/messages',
};
const TEST_MODEL = { openai: 'gpt-4o-mini', anthropic: 'claude-haiku-5-5' };

const show = async () => { input.value = (await siftyAddresses()).join('\n'); };

const offered = siftyOrigin(new URLSearchParams(location.search).get('address'));

show().then(async () => {
  const list = await siftyAddresses();
  if (offered && !list.includes(offered)) {
    input.value = [offered, ...list].join('\n');
    status.textContent = 'Press Save to use ' + offered + '.';
  }
});

const showKeyState = async () => {
  const addresses = await siftyAddresses();
  const address = addresses[0];
  if (!address) return;
  try {
    const r = await fetch(address + '/api/account/models', { credentials: 'include' });
    if (!r.ok) return;
    const data = await r.json();
    if (data.keyState) keyState.textContent = data.keyState + (data.keySavedAt ? ' — saved ' + new Date(data.keySavedAt).toLocaleDateString() : '');
  } catch {}
  const stored = await chrome.storage.local.get({ lastRefusalText: '' });
  if (refusalText) refusalText.textContent = stored.lastRefusalText || '';
};

chrome.storage.local.get({ apiKey: '' }).then((stored) => {
  if (stored.apiKey) keyInput.value = '•'.repeat(16);
});

showKeyState();

document.getElementById('save').addEventListener('click', async () => {
  const lines = input.value.split('\n').map((l) => l.trim()).filter(Boolean);
  const bad = lines.find((l) => !siftyOrigin(l));
  if (bad !== undefined) {
    status.textContent = 'Not a Sifty address: ' + bad;
    return;
  }
  await chrome.storage.local.set({ addresses: lines.map(siftyOrigin) });
  await show();
  status.textContent = 'Saved';
});

document.getElementById('save-key').addEventListener('click', async () => {
  const val = keyInput.value.trim();
  if (!val || val === '•'.repeat(16)) { keyState.textContent = 'Enter a key first'; return; }
  const keySavedAt = new Date().toISOString();
  await chrome.storage.local.set({ apiKey: val, keySavedAt });
  keyInput.value = '•'.repeat(16);
  keyState.textContent = 'Saved';
  showKeyState();
});

document.getElementById('check-key').addEventListener('click', async () => {
  keyState.textContent = 'Checking…';
  if (refusalText) refusalText.textContent = '';
  const stored = await chrome.storage.local.get({ apiKey: '', keySavedAt: '' });
  if (!stored.apiKey) { keyState.textContent = 'No key saved'; return; }
  const addresses = await siftyAddresses();
  const address = addresses[0];
  if (!address) { keyState.textContent = 'No Sifty address'; return; }
  let provider = '';
  try {
    const r = await fetch(address + '/api/account/models', { credentials: 'include' });
    if (r.ok) { const d = await r.json(); provider = d.provider || ''; }
  } catch {}
  if (!provider) { keyState.textContent = 'No provider configured'; return; }
  const url = PROVIDER_URL[provider];
  if (!url) { keyState.textContent = 'Unknown provider'; return; }
  let r2;
  try {
    if (provider === 'openai') {
      r2 = await fetch(url, { method: 'POST', headers: { 'Authorization': 'Bearer ' + stored.apiKey, 'Content-Type': 'application/json' }, body: JSON.stringify({ model: TEST_MODEL[provider], messages: [{ role: 'user', content: 'hi' }], max_tokens: 1 }) });
    } else {
      r2 = await fetch(url, { method: 'POST', headers: { 'x-api-key': stored.apiKey, 'anthropic-version': '2023-06-01', 'anthropic-dangerous-direct-browser-access': 'true', 'Content-Type': 'application/json' }, body: JSON.stringify({ model: TEST_MODEL[provider], messages: [{ role: 'user', content: 'hi' }], max_tokens: 1 }) });
    }
  } catch { keyState.textContent = 'Network error'; return; }
  if (r2.status === 401 || r2.status === 403) {
    let msg = '';
    try { const d = await r2.json(); msg = String((d.error && (d.error.message || d.error)) || '').slice(0, 300); } catch {}
    await chrome.storage.local.set({ lastRefusalText: msg });
    keyState.textContent = 'Refused';
    if (refusalText) refusalText.textContent = msg;
    return;
  }
  if (r2.status === 429) { keyState.textContent = 'Rate limited'; return; }
  if (!r2.ok) { keyState.textContent = 'Error ' + r2.status; return; }
  await chrome.storage.local.set({ lastRefusalText: '' });
  keyState.textContent = 'Working';
});
