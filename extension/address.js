var SIFTY_DEFAULT_ADDRESS = 'http://127.0.0.1:8080';

var siftyLocalOrigin = (text) => {
  if (typeof text !== 'string') return null;
  try {
    const u = new URL(text);
    return u.protocol === 'http:' && (u.hostname === '127.0.0.1' || u.hostname === 'localhost') ? u.origin : null;
  } catch {
    return null;
  }
};

var siftyAddresses = async () => {
  const stored = await chrome.storage.local.get({ addresses: null, address: null });
  const listed = Array.isArray(stored.addresses) ? stored.addresses : [stored.address];
  const valid = [...new Set(listed.map(siftyLocalOrigin).filter(Boolean))];
  return valid.length ? valid : [SIFTY_DEFAULT_ADDRESS];
};
