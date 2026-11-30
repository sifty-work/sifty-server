var SiftySubmit = (() => {
  const { norm, isSubmitLike } = SiftyPlan;
  const LABEL = /^(submit application|submit|apply)$/;
  const BUTTON_TYPES = new Set(['submit', 'image', 'button']);

  const hasValue = (f) => norm(f.value) !== '' || (f.values || []).length > 0;
  const need = (fields) => fields.map((f) => f.label || 'a field').join(', ') + ' need you';
  const nodeOf = (h) => h.node || h.nodes[0] || h.nodes.yes;

  const formOf = (n) => {
    for (let p = n; p; p = p.parent()) if (p.tag === 'form') return p.raw;
    return null;
  };

  const attach = (input, file) => {
    const w = input.ownerDocument.defaultView;
    const transfer = new w.DataTransfer();
    transfer.items.add(new w.File([Uint8Array.from(w.atob(file.data), (c) => c.charCodeAt(0))], file.name, { type: file.type }));
    input.files = transfer.files;
    for (const type of ['input', 'change']) input.dispatchEvent(new w.Event(type, { bubbles: true }));
  };

  const control = (controls, area) => {
    const text = (n) => norm(n.tag === 'input' ? n.attr('value') : n.text());
    const found = controls.filter((n) => (n.tag === 'button' || (n.tag === 'input' && BUTTON_TYPES.has(norm(n.attr('type')))))
      && n.visible() && n.attr('disabled') === null && n.attr('aria-disabled') !== 'true'
      && (!area || formOf(n) === area) && (isSubmitLike(n) || LABEL.test(text(n))));
    const named = found.filter((n) => text(n).includes('submit'));
    return found.length === 1 ? found[0] : named.length === 1 ? named[0] : null;
  };

  const run = async (env) => {
    if (env.mode !== 'submit') return null;
    const stop = async (reason) => {
      await env.report({ pressed: false, reason });
      return { pressed: false, reason };
    };
    const blocked = () => (env.stopped() ? 'you closed the panel' : SiftyPages.postingAddress(env.href()) !== env.expected ? 'the page changed' : null);
    let pressed = false;
    try {
      const { fields, handles } = env.found;
      const answers = env.data.answers || [];
      const role = new Map((env.data.left || []).map((l) => [l.key, l.role]));
      const unconfirmed = fields.filter((f) => answers.some((a) => a.key === f.key && a.confirm));
      if (unconfirmed.length) return await stop(need(unconfirmed));
      if (blocked()) return await stop(blocked());

      const cvFields = fields.filter((f) => f.control === 'file' && role.get(f.key) === 'cv');
      if (cvFields.length) {
        const file = await env.cv();
        if (file.error === 'nocv') return await stop('mark your CV in Profile › Files');
        if (file.error === 'http' && file.status === 401) return await stop('sign in to Sifty');
        if (file.error) return await stop('Sifty could not be reached');
        for (const f of cvFields) {
          try { attach(handles[f.key].node.raw, file); } catch {}
        }
      }
      for (const f of fields) {
        const box = handles[f.key].kind === 'checkbox' ? handles[f.key].nodes[0] : null;
        if (box && f.required && role.get(f.key) === 'consent' && !box.checked()) box.raw.click();
      }
      await env.wait(300);

      const again = env.read();
      const source = (f) => (role.get(f.key) === 'cv' && f.control === 'file' ? 'files' : role.get(f.key) === 'consent' && f.required ? 'ticked' : null);
      try { env.filled(again.fields.filter((f) => hasValue(f) && source(f)).map((f) => ({ key: f.key, source: source(f) }))); } catch {}
      const empty = again.fields.filter((f) => f.required && !hasValue(f));
      if (empty.length) return await stop(need(empty));
      if (blocked()) return await stop(blocked());
      const anchor = again.fields.find((f) => f.required) || again.fields[0];
      const button = control(env.controls(), anchor ? formOf(nodeOf(again.handles[anchor.key])) : null);
      if (!button) return await stop('no submit button found');
      button.raw.click();
      pressed = true;
      await env.report({ pressed: true });
      return { pressed: true };
    } catch {
      return pressed ? { pressed: true } : stop('the page changed');
    }
  };

  return { run };
})();
