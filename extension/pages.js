var SiftyPages = (() => {
  const FORM_PAGES = {
    'jobs.ashbyhq.com': 'application',
    'jobs.lever.co': 'apply',
    'jobs.eu.lever.co': 'apply',
    'apply.workable.com': 'apply/',
  };

  const segments = (path) => path.split('/').filter(Boolean);

  const parse = (href) => {
    try { return new URL(href); } catch { return null; }
  };

  const formPageOf = (u) => (u && Object.prototype.hasOwnProperty.call(FORM_PAGES, u.hostname) ? FORM_PAGES[u.hostname] : null);

  const endsWithForm = (u, page) => {
    const parts = segments(u.pathname);
    return parts.length > 1 && parts[parts.length - 1] === page.replace(/\/$/, '');
  };

  const formAddress = (href) => {
    const u = parse(href);
    const page = formPageOf(u);
    if (!page || endsWithForm(u, page) || segments(u.pathname).length < 2) return href;
    u.pathname = '/' + segments(u.pathname).join('/') + '/' + page;
    return u.href;
  };

  const postingAddress = (href) => {
    const u = parse(href);
    const page = formPageOf(u);
    if (!page || !endsWithForm(u, page)) return href;
    u.pathname = '/' + segments(u.pathname).slice(0, -1).join('/');
    return u.href;
  };

  return { formAddress, postingAddress };
})();

if (typeof module !== 'undefined') module.exports = SiftyPages;
