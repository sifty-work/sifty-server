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

  const BOARDS = new Set(['boards.greenhouse.io', 'job-boards.greenhouse.io', 'boards.eu.greenhouse.io', 'job-boards.eu.greenhouse.io', 'jobs.ashbyhq.com', 'jobs.gem.com', 'apply.workable.com', 'jobs.lever.co', 'jobs.eu.lever.co']);
  const GENERIC = new Set(['www', 'jobs', 'careers']);

  const employerOf = (scripts) => {
    const find = (node) => {
      if (Array.isArray(node)) return node.map(find).find(Boolean) || '';
      if (!node || typeof node !== 'object') return '';
      const org = [].concat(node.hiringOrganization)[0];
      const name = [].concat(node['@type']).includes('JobPosting') && (typeof org === 'string' ? org : org && org.name);
      return (typeof name === 'string' && name.trim()) || find(node['@graph']);
    };
    for (const text of scripts) {
      try {
        const name = find(JSON.parse(text));
        if (name) return name;
      } catch {}
    }
    return '';
  };

  const hostLabel = (u) => {
    const labels = u.hostname.split('.');
    while (labels.length > 2 && GENERIC.has(labels[0])) labels.shift();
    return labels[0];
  };

  const titleCompany = (title, known) => {
    const text = String(title || '').replace(/\s+/g, ' ').trim();
    const at = text.lastIndexOf(' at ');
    const named = at > 0 ? text.slice(at + 4).split(/ [-–|] /)[0].trim() : '';
    const parts = text.split(/ [-–|] /).map((p) => p.trim());
    const other = parts.length > 2 ? parts.reverse().find((p) => p && !/^(apply|application|careers|jobs)$/i.test(p) && !known.some((k) => k && k.toLowerCase() === p.toLowerCase())) : '';
    return named || other || '';
  };

  const companyOf = (siteName, href, structured = [], title = '') => {
    const site = String(siteName || '').trim();
    const u = parse(href);
    const onBoard = u && BOARDS.has(u.hostname);
    return employerOf(structured) || (onBoard && segments(u.pathname)[0]) || titleCompany(title, [site, u ? hostLabel(u) : '']) || site || (u && !onBoard ? hostLabel(u) : '');
  };

  const embeddedPosting = (sources, href) => {
    const frames = sources.map(parse).filter((u) => u && /(^|\.)greenhouse\.io$/.test(u.hostname) && u.searchParams.get('for'));
    const page = parse(href);
    const board = frames.length ? frames[0].searchParams.get('for') : '';
    const job = (frames.length && frames[0].searchParams.get('token')) || (page && page.searchParams.get('gh_jid')) || '';
    return /^[\w-]+$/.test(board) && /^\d+$/.test(job) ? 'https://boards.greenhouse.io/' + board + '/jobs/' + job : '';
  };

  const siftyLink = (base, vacancy, company, apply) => {
    const u = new URL('/', base);
    if (vacancy) {
      u.searchParams.set('vacancy', vacancy.id);
      if (vacancy.profile) u.searchParams.set('profile', vacancy.profile);
      if (apply) u.searchParams.set('apply', '1');
    } else if (company) u.searchParams.set('search', company);
    return u.href;
  };

  return { formAddress, postingAddress, companyOf, embeddedPosting, siftyLink };
})();

if (typeof module !== 'undefined') module.exports = SiftyPages;
