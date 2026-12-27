/* AgentInk — Zero-build shadcn-inspired composable UI primitives ("Leśny zielnik").
 * Strict CSP safe: pure DOM node builders, zero inline style attributes, CSSOM only.
 */

/**
 * Safe DOM element builder. Never accepts raw HTML sinks or string style attributes.
 * @param {string} tag
 * @param {Record<string, unknown>} [props]
 * @param {...(Node|string|null|undefined|false)} children
 * @returns {HTMLElement}
 */
export function uiEl(tag, props, ...children) {
  const node = document.createElement(tag);
  if (props) {
    for (const [key, val] of Object.entries(props)) {
      if (val === undefined || val === null || val === false) continue;
      if (key === 'className') {
        node.className = String(val);
      } else if (key === 'textContent') {
        node.textContent = String(val);
      } else if (key === 'dataset' && typeof val === 'object') {
        for (const [dk, dv] of Object.entries(val)) {
          if (dv !== undefined && dv !== null) node.dataset[dk] = String(dv);
        }
      } else if (key.startsWith('on') && typeof val === 'function') {
        node.addEventListener(key.slice(2).toLowerCase(), val);
      } else if (val === true) {
        node.setAttribute(key, '');
      } else if (key !== 'style') {
        node.setAttribute(key, String(val));
      }
    }
  }
  for (const child of children) {
    if (child === null || child === undefined || child === false) continue;
    if (typeof child === 'string' || typeof child === 'number') {
      node.appendChild(document.createTextNode(String(child)));
    } else if (child instanceof Node) {
      node.appendChild(child);
    }
  }
  return node;
}

/**
 * shadcn-style Badge primitive.
 * @param {{ label: string, variant?: 'default'|'secondary'|'outline'|'agent'|'destructive'|'success'|'warning', title?: string }} opts
 */
export function ShadBadge({ label, variant = 'outline', title }) {
  return uiEl('span', {
    className: `shad-badge shad-badge-${variant}`,
    textContent: label,
    title: title || undefined,
  });
}

/**
 * shadcn-style Card primitive with structured header, body, and optional footer.
 */
export function ShadCard({ title, description, badge, headerActions, body, footer, className = '' }) {
  const card = uiEl('article', { className: `shad-card ${className}`.trim() });
  if (title || description || badge || headerActions) {
    const titleRow = uiEl('div', { className: 'shad-card-title-row' });
    if (title) titleRow.appendChild(uiEl('h3', { className: 'shad-card-title', textContent: title }));
    if (badge) titleRow.appendChild(badge);

    const headMain = uiEl('div', { className: 'shad-card-head-main' }, titleRow);
    if (description) {
      headMain.appendChild(uiEl('p', { className: 'shad-card-desc', textContent: description }));
    }

    const head = uiEl('div', { className: 'shad-card-header' }, headMain);
    if (headerActions) head.appendChild(headerActions);
    card.appendChild(head);
  }
  if (body) {
    card.appendChild(uiEl('div', { className: 'shad-card-body' }, body));
  }
  if (footer) {
    card.appendChild(uiEl('div', { className: 'shad-card-footer' }, footer));
  }
  return card;
}

/**
 * shadcn-style Collapsible built on native <details> + <summary> (no heading inside summary).
 */
export function ShadCollapsible({ label, meta, statusBadge, content, defaultOpen = false, className = '' }) {
  const details = uiEl('details', {
    className: `shad-collapsible ${className}`.trim(),
    open: defaultOpen || undefined,
  });

  const summary = uiEl(
    'summary',
    { className: 'shad-collapsible-trigger' },
    uiEl('span', { className: 'shad-collapsible-label', textContent: label }),
    meta ? uiEl('span', { className: 'shad-collapsible-meta', textContent: meta }) : null,
    statusBadge || null,
  );
  details.appendChild(summary);

  const body = uiEl('div', { className: 'shad-collapsible-content' }, content);
  details.appendChild(body);
  return details;
}

/**
 * shadcn-style Tabs / Segmented Switcher primitive.
 */
export function ShadSegmented({ options, value, onChange, ariaLabel, compact = false }) {
  const group = uiEl('div', {
    className: `shad-segmented ${compact ? 'is-compact' : ''}`.trim(),
    role: 'group',
    'aria-label': ariaLabel || 'Options',
  });

  const buttons = [];
  for (const opt of options) {
    const active = opt.value === value;
    const btn = uiEl('button', {
      type: 'button',
      className: `shad-seg-btn ${active ? 'is-active' : ''}`.trim(),
      'aria-pressed': active ? 'true' : 'false',
      title: opt.title || undefined,
      textContent: opt.label,
      onClick: () => {
        for (const b of buttons) {
          const isMe = b === btn;
          b.classList.toggle('is-active', isMe);
          b.setAttribute('aria-pressed', isMe ? 'true' : 'false');
        }
        if (onChange) onChange(opt.value);
      },
    });
    buttons.push(btn);
    group.appendChild(btn);
  }
  return group;
}

/**
 * shadcn-style Alert / Callout primitive (used for inline tool approvals and test results).
 */
export function ShadAlert({ variant = 'default', title, description, actions }) {
  const role = variant === 'destructive' ? 'alert' : 'status';
  const box = uiEl('div', { className: `shad-alert shad-alert-${variant}`, role });
  if (title) box.appendChild(uiEl('div', { className: 'shad-alert-title', textContent: title }));
  if (description) box.appendChild(uiEl('div', { className: 'shad-alert-desc', textContent: description }));
  if (actions) box.appendChild(uiEl('div', { className: 'shad-alert-actions' }, actions));
  return box;
}
