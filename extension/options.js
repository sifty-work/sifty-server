document.querySelector('header').prepend(SiftyPanel.logo());
const input = document.getElementById('addresses');
const status = document.getElementById('status');
const keyInput = document.getElementById('api-key');
const keyState = document.getElementById('key-state');
const refusalText = document.getElementById('refusal-text');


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
    const r = await fetch(address + '/api/extension/key-info', { credentials: 'include' });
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
  const addresses = await siftyAddresses();
  const address = addresses[0];
  if (!address) { keyState.textContent = 'No Sifty address'; return; }
  let provider = '';
  try {
    const r = await fetch(address + '/api/extension/key-info', { credentials: 'include' });
    if (r.ok) { const d = await r.json(); provider = d.provider || ''; }
  } catch {}
  if (!provider) { keyState.textContent = 'No provider configured'; return; }
  chrome.runtime.sendMessage({ kind: 'check-key', provider }, (result) => {
    if (!result) { keyState.textContent = 'Extension error'; return; }
    keyState.textContent = result.keyState || 'Unknown';
    if (refusalText) refusalText.textContent = result.refusalText || '';
  });
});
