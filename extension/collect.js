var SiftyPlan = typeof module !== 'undefined' ? require('./plan.js') : SiftyPlan;

var SiftyCollect = (() => {
  const { isSubmitLike, norm } = SiftyPlan;
  const SKIP_TYPES = new Set(['hidden', 'submit', 'button', 'image', 'reset', 'password', 'color', 'range']);
  const TEXT_TYPES = new Set(['email', 'tel', 'url', 'number']);
  const KINDS = {
    text: 'short_text', email: 'email', tel: 'phone', url: 'link', number: 'number', date: 'date', textarea: 'long_text',
    select: 'choice', radio: 'choice', combobox: 'choice', checkboxes: 'multiple_choice', checkbox: 'yes_no', yesno: 'yes_no', file: 'file', custom: 'custom',
  };
  const MARK = /\s*([*✱]+|\(required\))\s*$/i;
  const PLACEHOLDER_OPTION = /^(select|choose|please)\b|^[-–—.\s]+$/i;
  const DATE_FORMAT = /^(?=.*(yyyy|yy))(?=.*mm)(?=.*dd).+$/i;

  const squash = (s) => String(s || '').replace(/\s+/g, ' ').trim();
  const cleaned = (raw) => {
    const t = squash(raw).slice(0, 300);
    return { label: t.replace(MARK, '').trim(), required: MARK.test(t) };
  };

  const nearest = (n, pred) => {
    for (let p = n; p; p = p.parent()) if (pred(p)) return p;
    return null;
  };

  const labelledBy = (n) => squash((n.attr('aria-labelledby') || '').split(/\s+/).map((id) => n.byId(id)).filter(Boolean).map((x) => x.text()).join(' '));

  const ownLabel = (n) => {
    const id = n.attr('id');
    const wrapping = nearest(n.parent(), (p) => p.tag === 'label');
    return squash(id ? n.labelsFor(id).map((l) => l.textWithout(n)).join(' ') : '') ||
      squash(wrapping ? wrapping.textWithout(n) : '') ||
      labelledBy(n) ||
      squash(n.attr('aria-label'));
  };

  const preceding = (start, alone) => {
    const caption = precedingCaption(start, alone);
    return caption ? squash(caption.text()) : '';
  };

  const groupName = (start) => {
    let p = start;
    for (let i = 0; i < 6 && p; i++, p = p.parent()) {
      const role = norm(p.attr('role'));
      if (p.tag !== 'fieldset' && role !== 'radiogroup' && role !== 'group') continue;
      const legend = p.tag === 'fieldset' ? p.find('legend') : null;
      const t = labelledBy(p) || squash(p.attr('aria-label')) || (legend ? squash(legend.text()) : '');
      if (t) return t;
    }
    return '';
  };

  const groupLabel = (start, alone) => groupName(start) || preceding(start, alone);

  const labelledNode = (n) => (n.attr('aria-labelledby') || '').split(/\s+/).map((id) => n.byId(id)).filter(Boolean).pop() || null;

  const ownCaption = (n) => {
    const id = n.attr('id');
    return (id && n.labelsFor(id).pop()) || nearest(n.parent(), (p) => p.tag === 'label') || labelledNode(n);
  };

  const aloneIn = (controls, mine, consumed) => (box) => !!box && controls.every((c) => {
    const other = c.tag === 'button' || norm(c.attr('type')) === 'hidden';
    return !nearest(c.parent(), (p) => p === box) || mine.includes(c) || (other && !consumed.has(c.raw));
  });

  const precedingCaption = (start, alone) => {
    for (let i = 0, p = start; i < 5 && p && p.tag !== 'body' && p.tag !== 'html'; i++, p = p.parent()) {
      if (squash(p.prevText())) return alone(p.prevNode().parent()) ? p.prevNode() : null;
    }
    return null;
  };

  const legendOf = (n) => {
    const legend = n.tag === 'fieldset' ? n.find('legend') : null;
    return legend && squash(legend.text()) ? legend : null;
  };

  const groupCaption = (start, alone) => {
    for (let i = 0, p = start; i < 6 && p; i++, p = p.parent()) {
      const role = norm(p.attr('role'));
      if (p.tag !== 'fieldset' && role !== 'radiogroup' && role !== 'group') continue;
      if (labelledBy(p)) return labelledNode(p);
      if (squash(p.attr('aria-label'))) return null;
      if (legendOf(p)) return legendOf(p);
    }
    return precedingCaption(start, alone);
  };

  const ownTextNode = (n, alone) => {
    for (let i = 0, p = n.parent(); i < 5 && p && p.tag !== 'body' && p.tag !== 'html' && alone(p); i++, p = p.parent()) {
      const found = p.firstText();
      if (found) return found;
    }
    return null;
  };

  const controlCaption = (n, alone) => (ownLabel(n) ? ownCaption(n) : legendOf(nearest(n, (p) => p.tag === 'fieldset') || n) || precedingCaption(n, alone) || ownTextNode(n, alone));

  const questionOf = (n, controls, alone) => {
    const before = preceding(n, alone);
    return groupName(n) || (controls.some((c) => c !== n && ownLabel(c) === before) ? '' : before);
  };

  const controlName = (n, alone) => {
    const fieldset = nearest(n, (p) => p.tag === 'fieldset');
    const legend = fieldset ? fieldset.find('legend') : null;
    return ownLabel(n) || (legend ? squash(legend.text()) : '') || preceding(n, alone);
  };

  const controlLabel = (n, alone) => {
    const own = ownTextNode(n, alone);
    return controlName(n, alone) || (own ? squash(own.text()) : '') || squash(n.attr('placeholder'));
  };

  const isRequired = (n, fromLabel) => n.attr('required') !== null || n.attr('aria-required') === 'true' || fromLabel;

  const optionOf = (n) => {
    const own = ownLabel(n);
    const value = n.attr('value') || '';
    return { value, label: cleaned(own || value).label };
  };

  const selectOptions = (n) => n.options()
    .filter((o) => o.value !== '' || !PLACEHOLDER_OPTION.test(squash(o.label)))
    .map((o) => ({ value: o.value, label: squash(o.label) }));

  const selectValue = (n) => {
    const all = n.options();
    const chosen = all.find((o) => o.selected);
    const first = all.find((o) => o.value !== '' && !PLACEHOLDER_OPTION.test(squash(o.label)));
    return chosen && chosen.value !== '' && !PLACEHOLDER_OPTION.test(chosen.label) && (chosen.defaultSelected || chosen !== first) ? chosen.label : '';
  };

  const yesNoGroups = (controls) => {
    const groups = new Map();
    for (const n of controls) {
      const word = n.tag === 'button' ? norm(n.text()) : '';
      if ((word !== 'yes' && word !== 'no') || !n.visible() || isSubmitLike(n)) continue;
      const parent = n.parent();
      if (!groups.has(parent.raw)) groups.set(parent.raw, { parent });
      groups.get(parent.raw)[word] = n;
    }
    return [...groups.values()].filter((g) => g.yes && g.no);
  };

  const radioOrCheckbox = (n, type) => n.tag === 'input' && (type === 'radio' || type === 'checkbox');

  const collect = (doc) => {
    const controls = doc.controls();
    const fields = [];
    const handles = {};
    const consumed = new Set();
    const at = new Map();
    const add = (n, field, handle, position = controls.indexOf(n)) => {
      const base = n.attr('name') || n.attr('id') || 'field-' + (fields.length + 1);
      let key = base;
      for (let i = 2; handles[key]; i++) key = base + '#' + i;
      fields.push({ key, ...field, kind: KINDS[field.kind], control: field.kind });
      at.set(key, position);
      handles[key] = handle;
    };
    const readable = (n) => {
      const type = norm(n.attr('type')) || 'text';
      if (consumed.has(n.raw) || n.tag === 'button') return false;
      if (n.tag === 'input' && SKIP_TYPES.has(type)) return false;
      if (n.attr('aria-hidden') === 'true' || isSubmitLike(n)) return false;
      return type === 'file' || n.visible();
    };

    const pairs = yesNoGroups(controls);
    for (const g of pairs) controls.filter((c) => c.parent().raw === g.parent.raw).forEach((c) => consumed.add(c.raw));
    const alone = (mine) => aloneIn(controls, mine, consumed);

    for (const g of pairs) {
      const siblings = controls.filter((c) => c.parent().raw === g.parent.raw);
      const text = cleaned(groupLabel(g.parent, alone(siblings)));
      const hidden = siblings.find((c) => c.tag === 'input');
      const pressed = g.yes.attr('aria-pressed') === 'true' ? 'yes' : g.no.attr('aria-pressed') === 'true' ? 'no' : '';
      add(hidden || g.yes, {
        label: text.label,
        kind: 'yesno',
        required: isRequired(hidden || g.yes, text.required),
        options: [{ value: 'yes', label: 'Yes' }, { value: 'no', label: 'No' }],
        value: pressed,
      }, { kind: 'yesno', nodes: { yes: g.yes, no: g.no }, caption: groupCaption(g.parent, alone(siblings)) });
    }

    const members = new Map();
    const groupKey = (n, type) => type + ':' + (n.attr('name') || n.attr('id') || 'at-' + controls.indexOf(n));
    for (const n of controls.filter(readable)) {
      const type = norm(n.attr('type')) || 'text';
      if (!radioOrCheckbox(n, type)) continue;
      const gk = groupKey(n, type);
      members.set(gk, (members.get(gk) || []).concat(n));
    }

    for (const n of controls.filter(readable)) {
      const type = norm(n.attr('type')) || 'text';
      if (radioOrCheckbox(n, type)) {
        const gk = groupKey(n, type);
        if (members.has(gk) && members.get(gk)[0] === n) addGroup(add, type === 'radio', members.get(gk), controls, alone);
        continue;
      }
      let kind = 'text';
      let options = [];
      let value = squash(n.value());
      let format = '';
      if (n.combo()) kind = 'combobox';
      else if (n.tag === 'select') {
        kind = 'select';
        options = selectOptions(n);
        value = selectValue(n);
      } else if (n.tag === 'textarea') kind = 'textarea';
      else if (type === 'file') kind = 'file';
      else if (type === 'date') {
        kind = 'date';
        format = 'YYYY-MM-DD';
      } else if (TEXT_TYPES.has(type)) kind = type;
      const text = cleaned(kind === 'file' ? groupLabel(n, alone([n])) || controlLabel(n, alone([n])) : controlLabel(n, alone([n])));
      const placeholder = squash(n.attr('placeholder'));
      if (kind === 'text' && DATE_FORMAT.test(placeholder)) format = placeholder;
      const field = { label: text.label, kind, required: isRequired(n, text.required), options, value };
      if (format) field.format = format;
      add(n, field, { kind, node: n, widget: n.combo(), many: kind === 'combobox' && n.many(), caption: kind === 'file' && groupLabel(n, alone([n])) ? groupCaption(n, alone([n])) : controlCaption(n, alone([n])) });
    }

    const addCustom = (n, text, required, caption, position, widget = n) => {
      if (text.label) add(n, { label: text.label, kind: 'custom', required, options: [], value: '' }, { kind: 'custom', node: n, widget, caption }, position);
    };
    const customs = (doc.customs ? doc.customs() : []).filter((n) => n.solid() && n.attr('aria-hidden') !== 'true' && !n.hasControl());
    customs.filter((n) => !customs.some((o) => nearest(o.parent(), (p) => p === n))).forEach((n, i) => {
      const text = cleaned(ownLabel(n) || preceding(n, alone([n])));
      addCustom(n, text, text.required, ownLabel(n) ? ownCaption(n) : precedingCaption(n, alone([n])), controls.length + i);
    });
    const behindWidget = (n) => {
      const type = norm(n.attr('type')) || 'text';
      const native = n.tag === 'select' || (n.tag === 'input' && !SKIP_TYPES.has(type) && type !== 'file' && !radioOrCheckbox(n, type));
      return native && !consumed.has(n.raw) && !n.visible() && n.attr('aria-hidden') !== 'true' ? n.standIn() : null;
    };
    for (const n of controls) {
      const widget = behindWidget(n);
      if (!widget) continue;
      const text = cleaned(controlName(n, alone([n])));
      addCustom(n, text, isRequired(n, text.required), controlCaption(n, alone([n])), controls.indexOf(n), widget);
    }

    fields.sort((a, b) => at.get(a.key) - at.get(b.key));
    return { fields, handles };
  };

  const addGroup = (add, radio, nodes, controls, alone) => {
    const options = nodes.map(optionOf);
    const single = !radio && nodes.length === 1;
    const text = cleaned(groupLabel(nodes[0], alone(nodes)));
    const own = options[0].label;
    const mine = single ? cleaned(ownLabel(nodes[0])) : null;
    const labelled = !!mine && !!mine.label && !/^(yes|no)$/i.test(mine.label);
    const marked = labelled ? mine.required || cleaned(questionOf(nodes[0], controls, alone(nodes))).required : text.required;
    const kind = radio ? 'radio' : single ? 'checkbox' : 'checkboxes';
    const labels = nodes.filter((m) => m.checked()).map((m) => options[nodes.indexOf(m)].label);
    const field = {
      label: labelled ? mine.label : text.label || own,
      kind,
      required: isRequired(nodes[0], marked),
      options,
      value: kind === 'checkboxes' ? '' : labels[0] || '',
    };
    if (kind === 'checkboxes') field.values = labels;
    add(nodes[0], field, { kind, nodes, caption: labelled ? ownCaption(nodes[0]) : groupCaption(nodes[0], alone(nodes)) });
  };

  return { collect };
})();

if (typeof module !== 'undefined') module.exports = SiftyCollect;
