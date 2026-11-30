document.querySelector('header').prepend(SiftyPanel.logo());
const input = document.getElementById('addresses');
const status = document.getElementById('status');

const show = async () => { input.value = (await siftyAddresses()).join('\n'); };
show();

document.getElementById('save').addEventListener('click', async () => {
  const lines = input.value.split('\n').map((l) => l.trim()).filter(Boolean);
  const bad = lines.find((l) => !siftyLocalOrigin(l));
  if (bad !== undefined) {
    status.textContent = 'Not an address on this computer: ' + bad;
    return;
  }
  await chrome.storage.local.set({ addresses: lines.map(siftyLocalOrigin) });
  await chrome.storage.local.remove('address');
  await show();
  status.textContent = 'Saved';
});
