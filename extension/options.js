document.querySelector('header').prepend(SiftyPanel.logo());
const input = document.getElementById('addresses');
const status = document.getElementById('status');

const show = async () => { input.value = (await siftyAddresses()).join('\n'); };

const offered = siftyOrigin(new URLSearchParams(location.search).get('address'));

show().then(async () => {
  const list = await siftyAddresses();
  if (offered && !list.includes(offered)) {
    input.value = [offered, ...list].join('\n');
    status.textContent = 'Press Save to use ' + offered + '.';
  }
});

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
