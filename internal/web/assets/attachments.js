/* Reusable attachment & project-path composer controller for AgentInk.
   Supports:
   - Cmd+V / Ctrl+V clipboard screenshot paste -> POST /v1/attachments
   - Drag & drop images/documents -> POST /v1/attachments
   - File picker button (images, PDFs, docs, logs)
   - Project path picker button & @path autocomplete -> GET /v1/files/search
   DOM-node only, strict CSP safe. */

function formatFileSize(bytes) {
  if (!bytes || bytes < 0) return '';
  if (bytes >= 1 << 20) return `${(bytes / (1 << 20)).toFixed(1)} MB`;
  if (bytes >= 1 << 10) return `${Math.round(bytes / (1 << 10))} KB`;
  return `${bytes} B`;
}

export function composeTextWithAttachments(text, attachments) {
  const cleanText = String(text ?? '').trim();
  const list = Array.isArray(attachments) ? attachments : [];
  if (!list.length) return cleanText;

  const lines = list.map((a) => {
    const kind = a.kind === 'image' ? 'image' : a.kind === 'path' ? 'path' : 'file';
    return `[Attached ${kind}: ${a.path}]`;
  });

  if (!cleanText) return lines.join('\n');
  return `${cleanText}\n\n${lines.join('\n')}`;
}

export function attachComposerEnhancements({
  el,
  showBanner,
  dropZoneEl,
  textarea,
  chipsEl,
  fileInputEl,
  attachFileBtn,
  attachPathBtn,
  pathPickerEl,
  getScope,
  onChange,
  onUploadError,
  onOpenFile,
}) {
  const state = {
    items: [], // [{ uid, kind: 'image'|'file'|'path', name, path, url, size }]
    uploading: 0,
    pickerOpen: false,
    pickerMode: 'button', // 'button' | 'at'
    atStart: -1,
    atEnd: -1,
    pickerResults: [],
    pickerActiveIdx: 0,
    searchSeq: 0,
  };

  let uidCounter = 1;

  function notifyChange() {
    renderChips();
    if (typeof onChange === 'function') onChange(state.items);
  }

  function renderChips() {
    if (!chipsEl) return;
    const hasAnything = state.items.length > 0 || state.uploading > 0;
    chipsEl.hidden = !hasAnything;
    if (!hasAnything) {
      chipsEl.replaceChildren();
      return;
    }

    const nodes = state.items.map((item) =>
      el(
        'div',
        { class: `attach-chip is-${item.kind}`, title: item.path },
        item.kind === 'image' && item.url
          ? el('img', { src: item.url, alt: item.name, class: 'attach-chip-thumb' })
          : el('span', { class: 'attach-chip-badge mono-meta' }, item.kind === 'path' ? '@' : 'DOC'),
        el(
          'button',
          {
            type: 'button',
            class: 'attach-chip-label',
            onClick: () => {
              if (item.kind === 'image' && item.url) {
                window.open(item.url, '_blank', 'noopener,noreferrer');
              } else if (typeof onOpenFile === 'function') {
                onOpenFile({ path: item.path, label: item.name });
              }
            },
          },
          el('span', { class: 'attach-chip-name' }, item.name),
          item.size ? el('span', { class: 'mono-meta attach-chip-size' }, formatFileSize(item.size)) : null,
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'attach-chip-remove',
            'aria-label': `Remove ${item.name}`,
            onClick: () => {
              state.items = state.items.filter((x) => x.uid !== item.uid);
              notifyChange();
            },
          },
          '×',
        ),
      ),
    );

    if (state.uploading > 0) {
      nodes.push(
        el(
          'span',
          { class: 'attach-chip is-uploading mono-meta', role: 'status' },
          state.uploading === 1 ? 'Uploading attachment…' : `Uploading ${state.uploading} attachments…`,
        ),
      );
    }

    chipsEl.replaceChildren(...nodes);
  }

  async function uploadFile(file) {
    if (!file) return;
    state.uploading += 1;
    renderChips();
    try {
      const form = new FormData();
      const name = file.name && file.name !== 'image.png'
        ? file.name
        : `screenshot-${new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19)}.png`;
      form.append('file', file, name);

      const res = await fetch('/v1/attachments', {
        method: 'POST',
        headers: { 'X-AgentInk-Upload': '1' },
        body: form,
        signal: AbortSignal.timeout(30_000),
      });
      if (!res.ok) {
        let msg = `HTTP ${res.status}`;
        try {
          const payload = await res.json();
          if (payload?.error) msg = payload.error;
        } catch {
          // keep HTTP status
        }
        throw new Error(msg);
      }
      const data = await res.json();
      state.items.push({
        uid: uidCounter++,
        kind: data.is_image ? 'image' : 'file',
        name: data.name || name,
        path: data.path,
        url: data.url || '',
        size: data.size || file.size || 0,
      });
      notifyChange();
    } catch (err) {
      showBanner(`Could not attach ${file.name || 'file'}: ${err.message}`, 'error');
      if (typeof onUploadError === 'function') {
        onUploadError(err, file);
      }
    } finally {
      state.uploading = Math.max(0, state.uploading - 1);
      renderChips();
    }
  }

  async function uploadFiles(fileList) {
    const files = Array.from(fileList || []).filter(Boolean);
    for (const f of files) {
      await uploadFile(f);
    }
  }

  function addPathAttachment(item) {
    if (!item?.abs) return;
    if (!state.items.some((x) => x.kind === 'path' && x.path === item.abs)) {
      state.items.push({
        uid: uidCounter++,
        kind: 'path',
        name: item.rel || item.abs.split('/').pop() || item.abs,
        path: item.abs,
        url: '',
        size: 0,
      });
    }
    if (state.pickerMode === 'at' && textarea && state.atStart >= 0 && state.atEnd >= state.atStart) {
      const val = textarea.value;
      const before = val.slice(0, state.atStart);
      const after = val.slice(state.atEnd);
      const insert = `${item.rel || item.abs} `;
      textarea.value = `${before}${insert}${after}`;
      const pos = before.length + insert.length;
      textarea.setSelectionRange(pos, pos);
      textarea.dispatchEvent(new Event('input', { bubbles: true }));
    }
    closePathPicker();
    notifyChange();
    textarea?.focus();
  }

  function closePathPicker() {
    state.pickerOpen = false;
    state.pickerResults = [];
    state.atStart = -1;
    state.atEnd = -1;
    if (pathPickerEl) {
      pathPickerEl.hidden = true;
      pathPickerEl.replaceChildren();
    }
  }

  function renderPathPicker(queryVal = '', showSearchInput = false) {
    if (!pathPickerEl) return;
    state.pickerOpen = true;
    pathPickerEl.hidden = false;

    const listEl = el(
      'ul',
      { class: 'path-picker-list', role: 'listbox', 'aria-label': 'Project files' },
      ...(state.pickerResults.length
        ? state.pickerResults.map((item, idx) =>
            el(
              'li',
              { role: 'option', 'aria-selected': String(idx === state.pickerActiveIdx) },
              el(
                'button',
                {
                  type: 'button',
                  class: `path-picker-item${idx === state.pickerActiveIdx ? ' is-active' : ''}`,
                  onClick: () => addPathAttachment(item),
                },
                el('span', { class: 'path-picker-rel' }, item.rel),
              ),
            ),
          )
        : [el('li', { class: 'path-picker-empty mono-meta' }, 'No matching files in project.')]),
    );

    if (showSearchInput) {
      const existingInput = pathPickerEl.querySelector('.path-picker-search');
      if (existingInput) {
        const oldList = pathPickerEl.querySelector('.path-picker-list');
        if (oldList) oldList.replaceWith(listEl);
        else pathPickerEl.append(listEl);
        return;
      }
      const searchBox = el('input', {
        type: 'search',
        class: 'text-input path-picker-search',
        placeholder: 'Search project files (e.g. web.go, types.go)…',
        value: queryVal,
        'aria-label': 'Search project files to attach',
      });
      searchBox.addEventListener('input', () => {
        void fetchProjectFiles(searchBox.value, true);
      });
      searchBox.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') {
          e.preventDefault();
          closePathPicker();
          textarea?.focus();
        } else if (e.key === 'ArrowDown') {
          e.preventDefault();
          if (state.pickerResults.length) {
            state.pickerActiveIdx = (state.pickerActiveIdx + 1) % state.pickerResults.length;
            renderPathPicker(searchBox.value, true);
          }
        } else if (e.key === 'ArrowUp') {
          e.preventDefault();
          if (state.pickerResults.length) {
            state.pickerActiveIdx = (state.pickerActiveIdx - 1 + state.pickerResults.length) % state.pickerResults.length;
            renderPathPicker(searchBox.value, true);
          }
        } else if (e.key === 'Enter') {
          e.preventDefault();
          const chosen = state.pickerResults[state.pickerActiveIdx];
          if (chosen) addPathAttachment(chosen);
        }
      });

      const manualRow = el(
        'div',
        { class: 'path-picker-head' },
        searchBox,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => closePathPicker(),
          },
          'Close',
        ),
      );
      pathPickerEl.replaceChildren(manualRow, listEl);
      requestAnimationFrame(() => searchBox.focus());
    } else {
      pathPickerEl.replaceChildren(listEl);
    }
  }

  async function fetchProjectFiles(query, showSearchInput) {
    const seq = ++state.searchSeq;
    const scope = typeof getScope === 'function' ? getScope() || {} : {};
    const qs = new URLSearchParams({ q: query || '', limit: '25' });
    if (scope.project) qs.set('project', scope.project);
    if (scope.cwd) qs.set('cwd', scope.cwd);

    try {
      const res = await fetch(`/v1/files/search?${qs.toString()}`, { signal: AbortSignal.timeout(5000) });
      if (seq !== state.searchSeq) return;
      if (!res.ok) {
        state.pickerResults = [];
      } else {
        const data = await res.json();
        state.pickerResults = Array.isArray(data.files) ? data.files : [];
      }
      state.pickerActiveIdx = 0;
      renderPathPicker(query, showSearchInput);
    } catch {
      if (seq !== state.searchSeq) return;
      state.pickerResults = [];
      renderPathPicker(query, showSearchInput);
    }
  }

  // Clipboard screenshot / file paste on textarea
  textarea?.addEventListener('paste', (e) => {
    const items = e.clipboardData?.items;
    if (!items) return;
    const filesToUpload = [];
    for (const it of items) {
      if (it.kind === 'file') {
        const f = it.getAsFile();
        if (f) filesToUpload.push(f);
      }
    }
    if (filesToUpload.length > 0) {
      e.preventDefault();
      void uploadFiles(filesToUpload);
    }
  });

  // @project-file autocomplete while typing in textarea
  textarea?.addEventListener('input', () => {
    const pos = textarea.selectionStart ?? 0;
    const before = textarea.value.slice(0, pos);
    const m = before.match(/(?:^|\s)@([a-zA-Z0-9._/-]{0,80})$/);
    if (m) {
      state.pickerMode = 'at';
      state.atStart = pos - m[1].length - 1;
      state.atEnd = pos;
      void fetchProjectFiles(m[1], false);
    } else if (state.pickerOpen && state.pickerMode === 'at') {
      closePathPicker();
    }
  });

  // Capture-phase keyboard handler so Enter/Arrows select from @picker BEFORE Enter-to-submit fires!
  textarea?.addEventListener(
    'keydown',
    (e) => {
      if (!state.pickerOpen || state.pickerMode !== 'at') return;
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopImmediatePropagation();
        closePathPicker();
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        e.stopImmediatePropagation();
        if (state.pickerResults.length) {
          state.pickerActiveIdx = (state.pickerActiveIdx + 1) % state.pickerResults.length;
          renderPathPicker('', false);
        }
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        e.stopImmediatePropagation();
        if (state.pickerResults.length) {
          state.pickerActiveIdx = (state.pickerActiveIdx - 1 + state.pickerResults.length) % state.pickerResults.length;
          renderPathPicker('', false);
        }
      } else if ((e.key === 'Enter' || e.key === 'Tab') && !e.shiftKey && state.pickerResults.length) {
        e.preventDefault();
        e.stopImmediatePropagation();
        const chosen = state.pickerResults[state.pickerActiveIdx];
        if (chosen) addPathAttachment(chosen);
      }
    },
    true,
  );

  // Drag & drop onto composer
  if (dropZoneEl) {
    let dragDepth = 0;
    dropZoneEl.addEventListener('dragenter', (e) => {
      if (!e.dataTransfer?.types?.includes('Files')) return;
      e.preventDefault();
      dragDepth += 1;
      dropZoneEl.classList.add('is-dragover');
    });
    dropZoneEl.addEventListener('dragover', (e) => {
      if (!e.dataTransfer?.types?.includes('Files')) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'copy';
    });
    dropZoneEl.addEventListener('dragleave', () => {
      dragDepth = Math.max(0, dragDepth - 1);
      if (dragDepth === 0) dropZoneEl.classList.remove('is-dragover');
    });
    dropZoneEl.addEventListener('drop', (e) => {
      dragDepth = 0;
      dropZoneEl.classList.remove('is-dragover');
      const files = e.dataTransfer?.files;
      if (files && files.length > 0) {
        e.preventDefault();
        void uploadFiles(files);
      }
    });
  }

  attachFileBtn?.addEventListener('click', () => {
    fileInputEl?.click();
  });

  fileInputEl?.addEventListener('change', () => {
    if (fileInputEl.files && fileInputEl.files.length > 0) {
      void uploadFiles(fileInputEl.files);
      fileInputEl.value = '';
    }
  });

  attachPathBtn?.addEventListener('click', () => {
    if (state.pickerOpen && state.pickerMode === 'button') {
      closePathPicker();
      return;
    }
    state.pickerMode = 'button';
    void fetchProjectFiles('', true);
  });

  return {
    getItems() {
      return [...state.items];
    },
    hasItems() {
      return state.items.length > 0;
    },
    isUploading() {
      return state.uploading > 0;
    },
    compose(rawText) {
      return composeTextWithAttachments(rawText, state.items);
    },
    clear() {
      state.items = [];
      closePathPicker();
      notifyChange();
    },
    /* Drops the given getItems() entries and keeps whatever was added since. */
    discard(items) {
      state.items = state.items.filter((x) => !items.includes(x));
      notifyChange();
    },
    closePicker: closePathPicker,
  };
}
