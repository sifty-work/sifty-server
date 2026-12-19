const site = new URLSearchParams(location.search).get('site');
const valid = /^https:\/\/[^/?#*@\s]+$/.test(site || '');
const button = document.getElementById('allow');
document.getElementById('site').textContent = valid ? site : '';
button.hidden = !valid;

button.addEventListener('click', async () => {
  const granted = await chrome.permissions.request({ origins: [site + '/*'] }).catch(() => false);
  if (granted) window.close();
  else document.getElementById('refused').hidden = false;
});
