var SIFTY_DEFAULT_ADDRESS = 'https://www.sifty.work';

var siftyOrigin = (text) => {
  if (typeof text !== 'string') return null;
  try {
    const u = new URL(text);
    const local = u.protocol === 'http:' && (u.hostname === '127.0.0.1' || u.hostname === 'localhost');
    return local || u.origin === SIFTY_DEFAULT_ADDRESS ? u.origin : null;
  } catch {
    return null;
  }
};

var siftyAddresses = async () => {
  const stored = await chrome.storage.local.get({ addresses: null });
  const listed = Array.isArray(stored.addresses) ? stored.addresses : [];
  const valid = [...new Set(listed.map(siftyOrigin).filter(Boolean))];
  return valid.length ? valid : [SIFTY_DEFAULT_ADDRESS];
};
