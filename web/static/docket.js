// docket.js
// Keyboard shortcuts and in-page updates for Docket. Plain JavaScript, no framework.
//
// The server makes every page, and every change is a plain form post that redirects
// back. Without this file, Docket still works with links and forms. With it:
// - links and forms go through fetch, and the new page replaces the old <body>, so
//   the page does not flash and the selected row stays where it was;
// - the keys in the spec work: j k Enter s t p f e c r v h l / Esc ⌘K ⇧⌘P ⌘Enter, and the edit-mode keys;
// - on the board, a card can be dragged to another column;
// - on the Notes page, ⌘Enter makes a task from the selected line, or in edit mode
//   from the line with the cursor;
// - the command palette (⌘K, ⇧⌘P, c) runs commands, goes to tasks, projects and views, and
//   adds a task from one line;
// - images that the user picks, pastes or drops on the task panel go to the open task;
// - the Search screen shows results while the user types.

(() => {
  'use strict';

  const $ = (sel, el = document) => el.querySelector(sel);
  const $$ = (sel, el = document) => [...el.querySelectorAll(sel)];

  // Query parameters that only carry a reopened dialog. They leave the address bar.
  // "made" carries the ID of a new task, and "moved" the new ID of a moved one, for the
  // note that names it.
  const DIALOG_PARAMS = ['dialog', 'err', 'field', 'sig', 'name', 'key', 'color', 'title', 'type', 'project', 'made', 'moved'];

  // ---------- Page swap ----------

  let queue = Promise.resolve();
  let nowFilter = 'all';

  // visit loads a page, or sends a form, and puts the resulting page in place.
  // Visits run one after the other, so fast key presses apply in order. opts may be a
  // function: it runs when the visit's turn comes, after the earlier visits have swapped
  // the page, so it reads the page as it is then. If it gives null, the visit is skipped.
  // The promise gives true when the page was put in place, or else the message that the
  // user saw, or false.
  function visit(url, opts = {}) {
    queue = queue.then(() => {
      const o = typeof opts === 'function' ? opts() : opts;
      if (o) return load(url, o);
    }).catch(() => {});
    return queue;
  }

  async function load(url, { method = 'GET', body = null, push = true } = {}) {
    const from = location.pathname + location.search;
    const sel = selectedRow();
    const prev = {
      id: sel ? rowId(sel) : null,
      index: sel ? rows().indexOf(sel) : gap,
      task: panel()?.dataset.task ?? null,
      path: location.pathname,
      scroll: window.scrollY,
      // The board scrolls sideways on a narrow screen.
      boardScroll: $('.board-scroll')?.scrollLeft ?? 0,
      // A change to a result of the Search screen, made with the cursor out of the search box.
      onResult: method !== 'GET' && !document.activeElement?.matches('[data-search-input]'),
    };
    let res;
    try {
      res = await fetch(url, { method, body, credentials: 'same-origin', headers: { Accept: 'text/html' } });
    } catch {
      return toast('Docket cannot reach the server.');
    }
    // A change to something that is gone, for example a step removed in another tab:
    // stay on this page, bring it up to date, and say so.
    if (res.status === 404 && method !== 'GET') {
      await load(location.href, { push: false });
      return toast('That is gone, perhaps changed in another tab. The page now shows the latest.');
    }
    // The notes, or the task in edit mode, changed after this page loaded. In edit mode the typed text stays, so the
    // user can copy it; otherwise the page shows the latest.
    if (res.status === 409 && method !== 'GET') {
      const text = (await res.text()).trim();
      if ($('[data-edit]')) {
        return toast(`${text} Copy your text, then reload the page to see the latest.`, 12000);
      }
      await load(location.href, { push: false });
      return toast(`${text} The page now shows the latest.`);
    }
    if (!res.ok && res.status !== 404) {
      const text = (await res.text()).trim();
      return toast(res.status >= 500 || !text ? 'Something went wrong. The change was not saved.' : text);
    }
    const doc = new DOMParser().parseFromString(await res.text(), 'text/html');
    // A floating menu and the palette live in the old body, so they go with it. An open
    // palette opens again on the new page, with the text in it. A search that is still
    // on its way is for the old page.
    closeMenu();
    const paletteText = pal ? pal.input.value : null;
    const paletteMode = pal ? pal.mode : 'all';
    pal = null;
    clearTimeout(searchTimer);
    searchSeq++;
    searchStale = false;
    document.title = doc.title;
    document.body.replaceWith(doc.body);

    // A form post that did not redirect has its own URL in res.url, which is not a page.
    const next = cleanURL(res.url);
    if (next !== location.href && (method === 'GET' || res.redirected)) {
      if (push && method === 'GET') history.pushState(null, '', next);
      else history.replaceState(null, '', next);
    }
    const samePage = location.pathname === prev.path;
    // Opening, closing or switching a task keeps the list or board where it was.
    const sameScreen = screenOf(location.pathname) === screenOf(prev.path);
    window.scrollTo(0, sameScreen ? prev.scroll : 0);
    const board = $('.board-scroll');
    if (board && sameScreen) {
      board.scrollLeft = prev.boardScroll;
      // The open panel makes the board narrower, so bring the opened card into view.
      if (!samePage) $('.card.is-selected')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }
    // On a narrow screen the task panel sits below the list, so a newly opened task scrolls into view.
    const opened = panel();
    const narrow = window.innerWidth < 960;
    if (narrow && opened && (!sameScreen || opened.dataset.task !== prev.task)) opened.scrollIntoView({ block: 'start' });
    // Esc on the Search screen goes back to the screen that the user came from.
    if (location.pathname === '/search' && prev.path !== '/search') rememberSearchFrom(from);
    init(prev, samePage);
    // After it closes, the page is shorter, so the row of the task scrolls into view.
    if (narrow && sameScreen && prev.task && !opened) selectedRow()?.scrollIntoView({ block: 'nearest' });
    if (paletteText !== null && !$('dialog[open]')) openPalette(paletteText, '', paletteMode);
    return true;
  }

  // screenOf gives the screen of a path without its open task: /p/KEY/3 is /p/KEY, and
  // /p/KEY/board/3 is /p/KEY/board.
  const screenOf = (path) => path.replace(/^(\/p\/[^/]+(?:\/board)?)\/\d+$/, '$1');

  function cleanURL(href) {
    const u = new URL(href, location.href);
    DIALOG_PARAMS.forEach((k) => u.searchParams.delete(k));
    return u.href;
  }

  // post sends one change, then shows the page that the server redirects to. fields may
  // be a function, which runs when the post's turn comes (see visit); null skips the post.
  // back is read then too, so it is the page that the earlier visits led to. The promise
  // gives what visit gives.
  function post(action, fields) {
    return visit(action, () => {
      const f = typeof fields === 'function' ? fields() : fields;
      if (!f) return null;
      const body = new FormData();
      Object.entries(f).forEach(([k, v]) => body.append(k, v));
      body.append('back', location.pathname + location.search);
      return { method: 'POST', body, push: false };
    });
  }

  // liveTask gives the row or panel of a task as the page shows it now, with its status,
  // type and flag, or null if the page no longer shows it.
  const liveTask = (ref) => $(`[data-task="${CSS.escape(ref)}"][data-status]`);

  // Messages of failed uploads that must stay in view, see uploadFailed.
  const FAILED_MS = 12000;
  let failed = [];

  // toast shows a short message at the foot of the window, and gives the message.
  function toast(text, ms = 5000) {
    const el = $('[data-toast]');
    if (!el) return text;
    el.textContent = [...failed, text].filter(Boolean).join(' ');
    if (failed.length) ms = Math.max(ms, FAILED_MS);
    el.hidden = false;
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => { el.hidden = true; }, ms);
    return text;
  }

  // The server shows a note when the user made or moved a task, for example "Made HR-12". It came
  // with the page, so it is put in again for screen readers to read, and then it goes.
  function serverToast() {
    const el = $('[data-toast]');
    if (el && failed.length) {
      toast(el.hidden ? '' : el.textContent.trim());
      return;
    }
    if (!el || el.hidden) return;
    const nodes = [...el.childNodes];
    el.replaceChildren();
    requestAnimationFrame(() => el.append(...nodes));
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => { el.hidden = true; }, 6000);
  }

  // init runs after the first load and after each swap.
  function init(prev, samePage = false) {
    // A dialog that the server opened, for example after a refused form, opens as a modal.
    $$('dialog[open]').forEach((d) => {
      d.close();
      showDialog(d);
    });

    applyFilter();
    reapplyMoves();

    gap = -1;
    if (!selectedRow() && prev) {
      const list = rows();
      const open = panel()?.dataset.task;
      // A task that moved to a different project has a new ID; it stays selected.
      const moved = $('[data-moved]')?.dataset.moved;
      const same = prev.id && (list.find((r) => rowId(r) === prev.id) || (moved && list.find((r) => rowId(r) === moved)));
      if (same) select(same, false);
      // The open task left the list, for example out of Inbox: s, t, p and f stay with it.
      else if (samePage && open && (!prev.id || prev.id === open)) gap = prev.index;
      else if (samePage && prev.index >= 0 && list.length) select(list[Math.min(prev.index, list.length - 1)], false);
    }

    const edit = $('[data-edit]');
    if (edit) {
      const field = $('[data-autofocus]', edit);
      field.focus();
      field.setSelectionRange(field.value.length, field.value.length);
    }
    initNotes();
    labelPanelResize();
    serverToast();

    // On the Search screen, the cursor is in the search box after each swap: on arrival,
    // and also after a filter link, Show or Hide, or Back, which load the same screen.
    // Out of the box, the letters typed would run the shortcuts on the first result.
    // After a change to a result, the cursor stays out: the box would scroll the page to
    // the top, and the next shortcut would go into it as text. With a task open, it stays
    // out too, so that the shortcuts change the task.
    const search = $('[data-search-input]');
    if (search && !panel() && !prev?.onResult && !$('dialog[open]')) {
      search.focus({ preventScroll: true });
      search.setSelectionRange(search.value.length, search.value.length);
    }
    if (search && !panel() && !selectedRow() && rows().length) select(rows()[0], false);

    $$('[data-key-input]').forEach((input) => {
      input.dataset.edited = String(input.value !== '');
      checkKey(input);
    });
  }

  // ---------- Width of the task panel ----------

  // The handle at the left edge of the task panel changes its width: a drag, or the
  // arrow keys when it has the focus (Shift for bigger steps). A double-click goes back
  // to the usual width. The width is kept for the next visits.
  const PANEL_WIDTH = 'docket.panelWidth';
  const PANEL_MIN = 300;
  const LIST_MIN = 400;

  function panelMax() {
    const split = $('.split');
    return split ? Math.max(PANEL_MIN, split.clientWidth - LIST_MIN) : Infinity;
  }

  function setPanelWidth(px, save = true) {
    const root = document.documentElement.style;
    if (px === null) {
      root.removeProperty('--panel-width');
      if (save) localStorage.removeItem(PANEL_WIDTH);
    } else {
      px = Math.round(Math.max(PANEL_MIN, Math.min(px, panelMax())));
      root.setProperty('--panel-width', `${px}px`);
      if (save) localStorage.setItem(PANEL_WIDTH, String(px));
    }
    labelPanelResize();
  }

  // labelPanelResize tells screen readers the width, as the separator role asks.
  function labelPanelResize() {
    const handle = $('[data-panel-resize]');
    const p = panel();
    if (!handle || !p) return;
    handle.setAttribute('aria-valuemin', String(PANEL_MIN));
    handle.setAttribute('aria-valuemax', String(Math.round(panelMax())));
    handle.setAttribute('aria-valuenow', String(Math.round(p.getBoundingClientRect().width)));
  }

  try {
    const saved = Number(localStorage.getItem(PANEL_WIDTH));
    if (saved > 0) document.documentElement.style.setProperty('--panel-width', `${saved}px`);
  } catch {
    // No storage: the panel has the usual width.
  }

  document.addEventListener('pointerdown', (e) => {
    const handle = e.target.closest?.('[data-panel-resize]');
    if (!handle || e.button !== 0 || !panel()) return;
    e.preventDefault();
    const right = panel().getBoundingClientRect().right;
    handle.setPointerCapture(e.pointerId);
    handle.classList.add('is-dragging');
    document.body.classList.add('is-resizing');
    let width = null;
    const drag = (ev) => {
      width = right - ev.clientX;
      setPanelWidth(width, false);
    };
    const end = () => {
      handle.removeEventListener('pointermove', drag);
      handle.removeEventListener('pointerup', end);
      handle.removeEventListener('pointercancel', end);
      handle.classList.remove('is-dragging');
      document.body.classList.remove('is-resizing');
      if (width !== null) setPanelWidth(width);
    };
    handle.addEventListener('pointermove', drag);
    handle.addEventListener('pointerup', end);
    handle.addEventListener('pointercancel', end);
  });

  document.addEventListener('dblclick', (e) => {
    if (e.target.closest?.('[data-panel-resize]')) setPanelWidth(null);
  });

  // In the capture phase, so the page's keys (h, l, the arrows) do not act as well.
  document.addEventListener('keydown', (e) => {
    if (!e.target.matches?.('[data-panel-resize]') || !panel()) return;
    const step = e.shiftKey ? 80 : 20;
    const width = panel().getBoundingClientRect().width;
    if (e.key === 'ArrowLeft') setPanelWidth(width + step);
    else if (e.key === 'ArrowRight') setPanelWidth(width - step);
    else if (e.key === 'Home') setPanelWidth(PANEL_MIN);
    else if (e.key === 'End') setPanelWidth(panelMax());
    else return;
    e.preventDefault();
  }, true);

  // ---------- Rows and selection ----------

  const rows = () => $$('[data-row]').filter((r) => r.offsetParent !== null);
  const selectedRow = () => $('[data-row].is-selected');
  const rowId = (row) => row.dataset.task || row.dataset.project || row.dataset.line;
  const panel = () => $('[data-panel]');
  // The place in the list of the open task's row, when the task left the list, or -1.
  // From there, j and k go on to the next or the previous row.
  let gap = -1;

  // closeTask closes the task panel, and gives false when no task is open.
  function closeTask() {
    const close = $('[data-close]');
    if (close) visit(close.href);
    return Boolean(close);
  }

  function select(row, scroll = true) {
    $$('[data-row].is-selected').forEach((r) => r.classList.remove('is-selected'));
    row.classList.add('is-selected');
    if (scroll) row.scrollIntoView({ block: 'nearest' });
  }

  function move(step) {
    const list = rows();
    if (!list.length) return;
    const i = list.indexOf(selectedRow());
    let next = i + step;
    if (i < 0 && gap >= 0) next = step > 0 ? gap : gap - 1;
    else if (i < 0) next = step > 0 ? 0 : list.length - 1;
    select(list[Math.max(0, Math.min(list.length - 1, next))]);
  }

  function rowLink(row) {
    return row.matches('a[href]') ? row : $('[data-open]', row);
  }

  // The task that s, t, p and f act on: the selected row, or else the open task.
  function currentTask() {
    const row = selectedRow();
    if (row && row.dataset.task && row.dataset.status) return { el: row, ...row.dataset };
    const p = panel();
    if (p && !p.matches('[data-edit]')) return { el: $('summary', p) || p, ...p.dataset };
    return null;
  }

  // ---------- Status, type and project menus ----------

  let menu = null;

  const MENU_LABELS = { status: 'Status of', type: 'Type of', project: 'Project of' };

  // menuValue gives the status or type of a task's row or panel, or the key of its
  // project, which is the start of its ID.
  const menuValue = (data, kind) => (kind === 'project' ? data.task.split('-')[0] : data[kind]);

  function openMenu(kind, task) {
    closeMenu();
    const tpl = $(`#menu-${kind}`);
    if (!tpl) return;
    const el = document.createElement('div');
    el.className = kind === 'project' ? 'menu menu-float menu-projects' : 'menu menu-float';
    el.setAttribute('role', 'menu');
    el.setAttribute('aria-label', `${MENU_LABELS[kind]} ${task.task}`);
    el.append(tpl.content.cloneNode(true));
    const current = menuValue(task, kind);
    const opts = $$('.opt', el);
    opts.forEach((o) => {
      const on = o.dataset.value === current;
      o.classList.toggle('is-active', on);
      o.setAttribute('aria-checked', String(on));
    });
    document.body.append(el);

    const r = task.el.getBoundingClientRect();
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    const left = Math.max(8, Math.min(r.left + 60, window.innerWidth - w - 8));
    const top = r.bottom + 4 + h > window.innerHeight ? Math.max(8, r.top - h - 4) : r.bottom + 4;
    el.style.left = `${left}px`;
    el.style.top = `${top}px`;

    // The menu may open before an earlier change has reached the page, so the
    // comparison waits for the post's turn.
    const pick = (value) => {
      closeMenu();
      if (!value) return;
      post(`/t/${task.task}/${kind}`, () => {
        const live = liveTask(task.task);
        return live && menuValue(live.dataset, kind) === value ? null : { [kind]: value };
      });
    };
    el.addEventListener('click', (e) => {
      const o = e.target.closest('.opt');
      if (o) pick(o.dataset.value);
    });
    menu = { el, opts, pick };
    (opts.find((o) => o.dataset.value === current) || opts[0])?.focus();
  }

  function closeMenu() {
    if (!menu) return;
    menu.el.remove();
    menu = null;
  }

  function menuKey(e) {
    const { opts } = menu;
    const i = opts.indexOf(document.activeElement);
    if (e.key === 'Escape' || e.key === 'Tab') {
      closeMenu();
    } else if (e.key === 'ArrowDown' || e.key === 'j') {
      opts[(i + 1) % opts.length].focus();
    } else if (e.key === 'ArrowUp' || e.key === 'k') {
      opts[(i - 1 + opts.length) % opts.length].focus();
    } else if (/^[1-9]$/.test(e.key) && opts[Number(e.key) - 1]) {
      menu.pick(opts[Number(e.key) - 1].dataset.value);
    } else if (e.key === 'Enter' || e.key === ' ') {
      if (i >= 0) menu.pick(opts[i].dataset.value);
    } else {
      return;
    }
    e.preventDefault();
  }

  // The Status, Type and Project buttons in the task panel are <details> menus with plain forms.
  function detailsKey(e, details) {
    const opts = $$('.opt', details);
    if (e.key === 'Escape') {
      details.open = false;
      $('summary', details).focus();
    } else if (/^[1-9]$/.test(e.key) && opts[Number(e.key) - 1]) {
      opts[Number(e.key) - 1].click();
    } else {
      return;
    }
    e.preventDefault();
  }

  // ---------- Dialogs ----------

  function showDialog(d) {
    d.showModal();
    const field = $('[data-autofocus]', d);
    if (field) {
      field.focus();
      field.select?.();
    }
  }

  function openDialog(name) {
    closeMenu();
    $$('dialog[open]').forEach((d) => d.close());
    const d = document.getElementById(name);
    if (d) showDialog(d);
  }

  // New project: the key follows the name until the user types a key, and a key in use is an error.
  function autoKey(name) {
    const words = name.trim().split(/[^A-Za-z0-9]+/).filter(Boolean);
    if (words.length > 1) return words.slice(0, 4).map((w) => w[0]).join('').toUpperCase().replace(/^[0-9]+/, '');
    const w = (words[0] || '').toUpperCase().replace(/^[0-9]+/, '');
    return w.slice(0, 1) + (w.slice(1).replace(/[AEIOU]/g, '').slice(0, 1) || w.slice(1, 2));
  }

  function checkKey(input) {
    const used = Object.fromEntries((input.dataset.used || '').split(';').filter(Boolean).map((pair) => {
      const at = pair.indexOf(':');
      return [pair.slice(0, at), pair.slice(at + 1)];
    }));
    const key = input.value.trim().toUpperCase();
    const owner = used[key];
    const group = input.closest('[data-key-group]');
    const help = document.getElementById(input.getAttribute('aria-describedby'));
    group.classList.toggle('error', Boolean(owner));
    input.setCustomValidity(owner ? `${key} is in use by ${owner}.` : '');
    help.replaceChildren();
    if (owner) {
      help.textContent = `${key} is in use by ${owner}.`;
    } else {
      const code = document.createElement('code');
      code.textContent = `${key || 'KEY'}-1`;
      help.append('Task IDs start with it: ', code);
    }
  }

  document.addEventListener('input', (e) => {
    const t = e.target;
    if (t.matches('[data-name-input]')) {
      const key = $('[data-key-input]', t.closest('form'));
      if (key && key.dataset.edited !== 'true') {
        key.value = autoKey(t.value);
        checkKey(key);
      }
    } else if (t.matches('[data-key-input]')) {
      t.dataset.edited = String(t.value !== '');
      checkKey(t);
    } else if (t.matches('[data-search-input]')) {
      searchSoon();
    } else if (pal && t === pal.input) {
      paletteChanged();
    }
  });

  // ---------- Edit mode in the task panel ----------

  function newStep(after) {
    const step = document.createElement('div');
    step.className = 'step';
    step.innerHTML = '<input type="hidden" name="step_id" value="0"><input type="text" name="step_text" class="input-block" aria-label="Checklist step" data-step>';
    after.after(step);
    return $('[data-step]', step);
  }

  // taskEdited tells whether the user changed anything in the edit form of a task.
  function taskEdited(form) {
    const kept = $$('[name="step_id"]', form).filter((i) => i.value !== '0').length;
    return kept !== Number($('[data-steps]', form).dataset.steps) ||
      $$('input, textarea', form).some((el) => el.value !== el.defaultValue);
  }

  function editKey(e, form) {
    const t = e.target;
    const mod = e.metaKey || e.ctrlKey;
    if (e.key === 'Escape' || (mod && e.key === 'Enter')) {
      e.preventDefault();
      form.requestSubmit();
      return;
    }
    if (t.id === 'ed-title' && e.key === 'Enter') {
      e.preventDefault();
      $('#ed-body', form).focus();
      return;
    }
    if (!t.matches('[data-step]')) return;
    const steps = $$('[data-step]', form);
    const i = steps.indexOf(t);
    if (e.key === 'Enter') {
      e.preventDefault();
      if (t.selectionStart === t.value.length) newStep(t.closest('.step')).focus();
    } else if (e.key === 'Backspace' && t.value === '' && steps.length > 1) {
      e.preventDefault();
      t.closest('.step').remove();
      const to = steps[i - 1] || steps[i + 1];
      to.focus();
      to.setSelectionRange(to.value.length, to.value.length);
    } else if (e.key === 'ArrowDown' && steps[i + 1]) {
      e.preventDefault();
      steps[i + 1].focus();
    } else if (e.key === 'ArrowUp' && steps[i - 1]) {
      e.preventDefault();
      steps[i - 1].focus();
    }
  }

  // ---------- Images of the open task ----------

  // Uploads run one after the other, beside the page visits and not in their queue: one can
  // take minutes on a slow connection, and the user goes on with other work.
  let uploads = Promise.resolve();

  // sendImages adds image files to the open task. The page stays as it is, so typed text
  // and open dialogs are not lost. In edit mode the images show after the user saves or
  // cancels. Images do not count as a change to the text, so the save still works.
  function sendImages(files) {
    const p = panel();
    if (!p || !files.length) return;
    const { id } = p.dataset;
    const max = Number(p.dataset.max);
    const other = files.find((f) => !/^image\/(png|jpeg|gif|webp)$/.test(f.type));
    if (other) {
      toast(`${other.name} is not a PNG, JPEG, GIF or WebP image.`);
      return;
    }
    uploads = uploads.then(() => uploadImages(id, files, max)).catch(() => {});
  }

  // uploadFailed shows that an upload failed. For FAILED_MS, a next toast comes after this
  // message and not in its place, and a new page shows it again, see toast and serverToast.
  function uploadFailed(text) {
    failed.push(text);
    clearTimeout(uploadFailed.timer);
    uploadFailed.timer = setTimeout(() => { failed = []; }, FAILED_MS);
    toast('');
  }

  // uploadImages sends each image in its own request, so that each has the server's full
  // time limit. It stops at the first one that fails. id is the task's lasting ID, and not
  // the one on the page, such as NL-14, which changes when the task moves.
  async function uploadImages(id, files, max) {
    const many = files.length > 1;
    toast(many ? `Adding ${files.length} images…` : 'Adding the image…', 120000);
    let added = 0;
    let shrunk = 0;
    let problem = '';
    for (const file of files) {
      const f = file.size > max ? await shrinkImage(file, max) : file;
      if (!f) {
        problem = `${file.name} is too large, and Docket cannot shrink it. An image has ${Math.floor(max / 1024)} KB or less.`;
        break;
      }
      problem = await uploadImage(id, f);
      if (problem) break;
      added++;
      if (f !== file) shrunk++;
      refreshImages(id);
    }
    if (!problem && many) toast(`Added ${added} images.${shrunk ? ` Docket shrank ${shrunk} of them.` : ''}`);
    else if (!problem) toast(shrunk ? 'Added the image. It was large, so Docket shrank it.' : 'Added the image.');
    else uploadFailed(many ? `Added ${added} of ${files.length} images. ${problem}` : problem);
  }

  // The largest image, in pixels, that Docket makes. dk has the same: WebP has no longer
  // side, and some browsers no larger canvas.
  const MAX_IMAGE_SIDE = 16383;
  const MAX_IMAGE_AREA = 1 << 24;

  // isMoving tells if an image file has more than one frame, from its data and not its
  // name. Each GIF counts as moving.
  function isMoving(buffer) {
    const data = new DataView(buffer);
    const text = (at, n) => (at + n <= data.byteLength ? String.fromCharCode(...new Uint8Array(buffer, at, n)) : '');
    if (text(0, 4) === 'GIF8') return true;
    if (text(0, 8) === '\x89PNG\r\n\x1a\n') {
      // An animated PNG has an acTL chunk before its first image data.
      for (let i = 8; text(i + 4, 4) && text(i + 4, 4) !== 'IDAT'; i += 12 + data.getUint32(i)) {
        if (text(i + 4, 4) === 'acTL') return true;
      }
    }
    return text(0, 4) === 'RIFF' && text(8, 8) === 'WEBPVP8X' && (data.getUint8(20) & 2) !== 0;
  }

  // shrinkImage makes a file of at most max bytes from an image: a WebP, or a JPEG if the
  // browser cannot make WebP. It lowers the quality before the size, and the size only as far
  // as max needs, so that the text of a screenshot stays readable, also of a long one. It gives null if it cannot, and for a moving image, which
  // would lose all but its first frame.
  async function shrinkImage(file, max) {
    let bitmap;
    try {
      if (isMoving(await file.arrayBuffer())) return null;
      bitmap = await createImageBitmap(file);
      const side = Math.max(bitmap.width, bitmap.height);
      const canvas = document.createElement('canvas');
      const ctx = canvas.getContext('2d');
      let type = 'image/webp';
      const encode = (quality) => {
        if (type === 'image/jpeg') {
          // A JPEG has no transparent parts, so they become white.
          ctx.globalCompositeOperation = 'destination-over';
          ctx.fillStyle = '#fff';
          ctx.fillRect(0, 0, canvas.width, canvas.height);
        }
        return new Promise((done) => { canvas.toBlob(done, type, quality); });
      };
      let scale = Math.min(1, MAX_IMAGE_SIDE / side, Math.sqrt(MAX_IMAGE_AREA / (bitmap.width * bitmap.height)));
      while (side * scale >= 100) {
        let size = Infinity;
        canvas.width = Math.max(1, Math.round(bitmap.width * scale)); // this also clears it
        canvas.height = Math.max(1, Math.round(bitmap.height * scale));
        ctx.imageSmoothingQuality = 'high';
        ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
        for (const quality of [0.9, 0.75, 0.6, 0.45, 0.3]) {
          // Safari makes only JPEG, and large ones: its 0.3 is about as good as 0.6 elsewhere,
          // and small text needs the pixels more.
          if (type === 'image/webp' && quality < 0.6) break;
          let blob = await encode(quality);
          if (blob?.type !== type) {
            type = 'image/jpeg';
            blob = await encode(quality);
          }
          // The server gives the name the ending of the new type.
          if (blob && blob.size <= max) return new File([blob], file.name, { type: blob.type });
          size = blob?.size ?? size;
        }
        scale *= Math.min(0.9, Math.max(0.3, Math.sqrt(max / size)));
      }
    } catch {
      // Not an image that the browser can read.
    } finally {
      bitmap?.close();
    }
    return null;
  }

  // uploadImage sends one image. It gives what went wrong, or '' when the image is added.
  async function uploadImage(id, file) {
    const body = new FormData();
    body.append('image', file, file.name);
    try {
      // The answer to an added image is a redirect to a page that is not needed here.
      const res = await fetch(`/tasks/${id}/images`, { method: 'POST', body, credentials: 'same-origin', redirect: 'manual' });
      if (res.type === 'opaqueredirect') return '';
      if (res.status === 404) return `The task is gone, so ${file.name} was not added.`;
      const text = res.status < 500 ? (await res.text()).trim() : '';
      return text || `Something went wrong. ${file.name} was not added.`;
    } catch {
      return `Docket cannot reach the server, or the connection is too slow to send ${file.name}.`;
    }
  }

  // refreshImages brings the images in the panel up to date, if the panel still shows the
  // task and is not in edit mode. The rest of the page stays, also the Add images button:
  // its file dialog can be open. It runs in the queue, so that it does not put back an image
  // that the user removes at the same time.
  function refreshImages(id) {
    const section = (doc) => $(`[data-panel][data-id="${id}"] [data-images]`, doc);
    const src = (li) => $('img', li).getAttribute('src');
    queue = queue.then(async () => {
      if (!section(document)) return;
      const res = await fetch(location.href, { credentials: 'same-origin', headers: { Accept: 'text/html' } });
      if (!res.ok) return;
      const fresh = section(new DOMParser().parseFromString(await res.text(), 'text/html'));
      const now = section(document);
      if (!fresh || !now) return;
      const list = $('.image-list', now);
      const freshList = $('.image-list', fresh);
      if (!list || !freshList) {
        list?.remove();
        if (freshList) now.prepend(freshList);
        return;
      }
      const items = [...freshList.children];
      const old = [...list.children];
      old.filter((o) => !items.some((n) => src(n) === src(o))).forEach((o) => o.remove());
      list.append(...items.filter((n) => !old.some((o) => src(n) === src(o)))); // new images are last
    }).catch(() => {});
  }

  // openImage shows an image of the task over the page. Esc, Close and a click beside the
  // image close it.
  function openImage(link) {
    const d = $('[data-image-viewer]');
    const name = $('img', link).alt;
    const img = $('[data-viewer-image]', d);
    img.src = link.href;
    img.alt = name;
    $('[data-viewer-name]', d).textContent = name;
    $('[data-viewer-link]', d).href = link.href;
    closeMenu();
    showDialog(d);
    d.scrollTop = 0;
  }

  document.addEventListener('paste', (e) => {
    const files = [...(e.clipboardData?.files ?? [])].filter((f) => f.type.startsWith('image/'));
    if (!files.length || !panel() || $('dialog[open]')) return;
    // Some programs copy text together with a picture of it. A text box takes the text.
    if (isTyping(e.target) && e.clipboardData.types.includes('text/plain')) return;
    e.preventDefault();
    sendImages(files);
  });

  // Files that are dropped on the task panel. A drop beside it does nothing: the browser
  // would leave Docket to open the file, and typed text would be lost. Cards have their own
  // drag, see Board.
  const isFileDrag = (e) => e.dataTransfer?.types.includes('Files');

  document.addEventListener('dragover', (e) => {
    if (!isFileDrag(e)) return;
    e.preventDefault();
    const p = e.target.closest?.('[data-panel]');
    e.dataTransfer.dropEffect = p ? 'copy' : 'none';
    p?.classList.add('is-over');
  });

  document.addEventListener('dragleave', (e) => {
    const p = e.target.closest?.('[data-panel]');
    if (p && !p.contains(e.relatedTarget)) p.classList.remove('is-over');
  });

  document.addEventListener('drop', (e) => {
    if (!isFileDrag(e)) return;
    e.preventDefault();
    const p = e.target.closest?.('[data-panel]');
    if (!p) return;
    p.classList.remove('is-over');
    sendImages([...e.dataTransfer.files]);
  });

  // ---------- Board ----------

  // Card moves that the server does not have yet: task ID → { status, n }. A page swap
  // from an earlier change shows a card where the server has it, so init moves these
  // cards back to where the user put them, and the next h or l starts from there.
  const pendingMoves = new Map();
  let moveCount = 0;

  // placeCard moves a card to a column at once, then saves its new status. The page
  // that the server sends back puts it in its exact place. The status to send is
  // checked when the post's turn comes, so a card that is already there is not sent again.
  function placeCard(card, col) {
    if (!showCard(card, col)) return;
    select(card);
    const ref = card.dataset.task;
    const status = col.dataset.col;
    const n = ++moveCount;
    pendingMoves.set(ref, { status, n });
    post(`/t/${ref}/status`, () => (liveTask(ref)?.dataset.status === status ? null : { status })).then(() => {
      if (pendingMoves.get(ref)?.n !== n) return; // a later move of this card is still to come
      pendingMoves.delete(ref);
      // The last move was not saved, for example because the server could not be reached:
      // put the card back in the column of the status that it still has.
      const live = liveTask(ref);
      const saved = live && $(`[data-col="${CSS.escape(live.dataset.status)}"]`);
      if (saved) showCard(live, saved);
    });
  }

  // showCard puts a card in a column on the page only. It gives false if the card is there already.
  function showCard(card, col) {
    const from = card.closest('[data-col]');
    const status = col.dataset.col;
    if (from === col) return false;
    const cards = $('.col-cards', col);
    // Done shows the most recently done task first; the other columns the newest task first.
    const seq = (c) => Number(c.dataset.task.split('-').pop());
    const before = status === 'done' ? cards.firstElementChild : [...cards.children].find((c) => seq(c) < seq(card));
    cards.insertBefore(card, before || null);
    card.classList.toggle('is-done', status === 'done');
    if (from) bumpCount(from, -1);
    bumpCount(col, 1);
    return true;
  }

  // reapplyMoves shows the moves that are not saved yet on a page that the server just sent.
  function reapplyMoves() {
    pendingMoves.forEach(({ status }, ref) => {
      const card = $(`.card[data-task="${CSS.escape(ref)}"]`);
      const col = $(`[data-col="${CSS.escape(status)}"]`);
      if (card && col) showCard(card, col);
    });
  }

  function bumpCount(col, n) {
    const count = $('.col-head small', col);
    if (count) count.textContent = String(Number(count.textContent) + n);
  }

  // h and l move the selected card one column to the left or right.
  function moveCard(step) {
    const card = selectedRow();
    if (!card || !card.matches('.card')) return false;
    const cols = $$('[data-col]');
    const to = cols[cols.indexOf(card.closest('[data-col]')) + step];
    if (to) placeCard(card, to);
    return true;
  }

  // Drag a card to a column. The column under the card is marked. The drag carries the
  // task ID in its own type, so other drags, such as files or text, are not taken as cards.
  const CARD_TYPE = 'application/x-docket-task';
  const isCardDrag = (e) => e.dataTransfer?.types.includes(CARD_TYPE);
  const unmarkColumns = (except) => $$('[data-col].is-over').forEach((c) => { if (c !== except) c.classList.remove('is-over'); });

  document.addEventListener('dragstart', (e) => {
    const card = e.target.closest?.('.card[data-task]');
    if (!card) return;
    // A drop would post a change and swap the page, losing an edit mode's typed text.
    if ($('[data-edit]')) {
      e.preventDefault();
      return;
    }
    closeMenu();
    card.classList.add('is-dragging');
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData(CARD_TYPE, card.dataset.task);
    e.dataTransfer.setData('text/plain', card.dataset.task);
  });

  document.addEventListener('dragover', (e) => {
    const col = isCardDrag(e) && e.target.closest?.('[data-col]');
    if (!col) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    unmarkColumns(col);
    col.classList.add('is-over');
  });

  document.addEventListener('dragleave', (e) => {
    const col = e.target.closest?.('[data-col]');
    if (col && !col.contains(e.relatedTarget)) col.classList.remove('is-over');
  });

  document.addEventListener('drop', (e) => {
    const col = isCardDrag(e) && e.target.closest?.('[data-col]');
    if (!col) return;
    e.preventDefault();
    unmarkColumns(null);
    if ($('[data-edit]')) return;
    // An earlier change may have swapped the page during the drag, so find the card as it is now.
    const card = $(`.card[data-task="${CSS.escape(e.dataTransfer.getData(CARD_TYPE))}"]`);
    if (card) placeCard(card, col);
  });

  // After a swap during the drag, dragend fires on a card that left the page, so it
  // does not reach here; the new page has no marks to clear then.
  document.addEventListener('dragend', () => {
    $$('.card.is-dragging').forEach((c) => c.classList.remove('is-dragging'));
    unmarkColumns(null);
  });

  // ---------- Notes ----------

  // The line of the source that a page swap puts the cursor or the selection on: set by
  // e (the selected line), by Esc and ⌘Enter in edit mode (the line with the cursor).
  // made is true when ⌘Enter asked for a task from it.
  let noteCaret = null;

  // The note line that contains source line n.
  const noteLineAt = (n) => $$('.note-line[data-line]').find((l) => Number(l.dataset.line) <= n && n <= Number(l.dataset.last));

  // initNotes runs after each swap: it puts the cursor or the selection back on its line.
  function initNotes() {
    const caret = noteCaret;
    noteCaret = null;
    if (!caret) return;
    const box = $('[data-notes-edit] textarea');
    if (!box) {
      const line = noteLineAt(caret.line);
      if (line) select(line);
      return;
    }
    const lines = box.value.split('\n');
    const end = lines.slice(0, caret.line).join('\n').length;
    box.focus();
    box.setSelectionRange(end, end);
    // The box grows with its text, so the page scrolls to the line.
    const height = parseFloat(getComputedStyle(box).lineHeight) || 20;
    const y = box.getBoundingClientRect().top + window.scrollY + (caret.line - 1) * height;
    if (y < window.scrollY || y > window.scrollY + window.innerHeight - 3 * height) window.scrollTo(0, Math.max(0, y - window.innerHeight / 3));
    if (caret.made) {
      // The task ID is at the end of the paragraph that holds the line.
      for (let i = caret.line - 1; i < lines.length && lines[i].trim() !== ''; i++) {
        const m = lines[i].match(/\[([A-Z][A-Z0-9]{1,3}-[0-9]+)\]\s*$/);
        if (m) {
          toast(`Made ${m[1]}. It is in Inbox.`);
          break;
        }
      }
    }
  }

  // makeTask makes a task from a line of the notes. The line and the notes' version are
  // read when the post's turn comes, so a line that has its task by then is not sent again.
  function makeTask(line) {
    const form = $('#note-make');
    if (!form || !line) return;
    const n = line.dataset.line;
    let sent = false;
    post(form.getAttribute('action'), () => {
      const live = $(`.note-line[data-line="${CSS.escape(n)}"]`);
      if (!live || live.dataset.ref) return null;
      sent = true;
      return { line: n, version: $('[data-notes-version]').value };
    }).then(() => {
      const live = $(`.note-line[data-line="${CSS.escape(n)}"]`);
      if (sent && live?.dataset.ref) toast(`Made ${live.dataset.ref}. It is in Inbox.`);
    });
  }

  // The line of a text box that has the cursor, counted from 1.
  const caretLine = (box) => box.value.slice(0, box.selectionStart).split('\n').length;

  // saveNotes sends the notes text, and with makeLine also makes a task from that line.
  // The box is read-only until the page comes back, so nothing typed in the meantime
  // is lost when the page is replaced. A second save waits for that too: sent at once,
  // it would carry the version that the first save makes old, and be refused.
  let notesSaving = false;
  function saveNotes(form, submitter, makeLine = 0) {
    if (notesSaving) return;
    const box = $('textarea', form);
    const body = new FormData(form, submitter);
    body.set('make_line', makeLine ? String(makeLine) : '');
    notesSaving = true;
    box.readOnly = true;
    visit(form.action, { method: 'POST', body, push: false }).then(() => {
      notesSaving = false;
      // The box is still here when the save was refused.
      box.readOnly = false;
    });
  }

  function notesKey(e, form) {
    const mod = e.metaKey || e.ctrlKey;
    const box = $('textarea', form);
    if (mod && e.key === 'Enter') {
      e.preventDefault();
      if (notesSaving) return;
      noteCaret = { line: caretLine(box), made: true };
      saveNotes(form, null, noteCaret.line);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      if (notesSaving) return;
      noteCaret = { line: caretLine(box) };
      saveNotes(form, null);
    }
  }

  // ---------- Search ----------

  // While the user types, the results part of the Search screen is fetched again and
  // put in place. The search box stays as it is, with the cursor and the typed text.
  // searchSeq drops an answer that a later search or a page swap has made old.
  // searchStale is true from a key press until its results are on the page.
  let searchTimer = null;
  let searchSeq = 0;
  let searchStale = false;

  function searchSoon() {
    searchStale = true;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(runSearch, 120);
  }

  // runSearch gives true when it put the results for the text in the box on the page,
  // and false when it failed or a later search or page swap made it old.
  async function runSearch() {
    clearTimeout(searchTimer);
    const form = $('[data-search-form]');
    if (!form) return false;
    const params = new URLSearchParams(new FormData(form));
    if (!params.get('q')?.trim()) params.delete('q');
    const qs = params.toString();
    const url = qs ? `/search?${qs}` : '/search';
    const n = ++searchSeq;
    let res;
    try {
      res = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'text/html' } });
    } catch {
      if (n === searchSeq) toast('Docket cannot reach the server.');
      return false;
    }
    if (!res.ok) {
      if (n === searchSeq) toast('Something went wrong. The search did not run.');
      return false;
    }
    const doc = new DOMParser().parseFromString(await res.text(), 'text/html');
    const fresh = $('[data-search-results]', doc);
    const old = $('[data-search-results]');
    if (n !== searchSeq || !fresh || !old) return false;
    old.replaceWith(fresh);
    // A new search closes the open task, whose links are for the old one.
    $$('[data-panel], [data-panel-resize]').forEach((el) => el.remove());
    searchStale = false;
    document.title = doc.title;
    history.replaceState(null, '', url);
    if (rows().length) select(rows()[0], false);
    return true;
  }

  const SEARCH_FROM = 'docket:search-from';

  function rememberSearchFrom(path) {
    try {
      sessionStorage.setItem(SEARCH_FROM, path);
    } catch {
      // No session storage: Esc goes to Now.
    }
  }

  // searchBack goes back to the screen that the user came to Search from.
  function searchBack() {
    let to = null;
    try {
      to = sessionStorage.getItem(SEARCH_FROM);
    } catch {
      // as above
    }
    visit(to && to.startsWith('/') && !to.startsWith('//') ? to : '/');
  }

  function searchKey(e) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    switch (e.key) {
      case 'ArrowDown':
        move(1);
        break;
      case 'ArrowUp':
        move(-1);
        break;
      case 'Enter': {
        // The results may be older than the text: then they come up to date first. Only
        // results for the text open: not old ones, when the search failed or a later
        // one took its place.
        const open = () => {
          const row = selectedRow();
          if (row && $('[data-search-input]') === e.target) visit(rowLink(row).href);
        };
        if (searchStale) runSearch().then((fresh) => { if (fresh) open(); });
        else open();
        break;
      }
      case 'Escape':
        if (!closeTask()) searchBack();
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  // ---------- Command palette ----------

  // The type tags and their labels, as the server has them (internal/quick, store.Type).
  const TYPE_TAGS = { bug: 'bugfix', bugfix: 'bugfix', enhancement: 'enhancement', feature: 'feature' };
  const TYPE_LABELS = { feature: ['Feature', 'label-info'], enhancement: ['Enhancement', 'label-success'], bugfix: ['Bug fix', 'label-important'] };

  // parseQuick reads a quick-add line, for example "hr fix log tailing #bug", as the
  // server does: the first word is the project key when isKey says so, and a type tag
  // can be anywhere. The palette uses it to show what Enter will make.
  function parseQuick(line, isKey) {
    let words = line.split(/\s+/).filter(Boolean);
    const t = { key: '', title: '', type: '' };
    if (words.length && isKey(words[0].toUpperCase())) {
      t.key = words[0].toUpperCase();
      words = words.slice(1);
    }
    const title = [];
    words.forEach((w) => {
      const lower = w.toLowerCase();
      if (lower.startsWith('#') && Object.hasOwn(TYPE_TAGS, lower.slice(1))) t.type = TYPE_TAGS[lower.slice(1)];
      else title.push(w);
    });
    t.title = title.join(' ');
    return t;
  }

  // pal is the open palette: its elements, the option that Enter runs, and the tasks for
  // Go to that came from the server for the text in the box.
  let pal = null;
  // The palette has three modes. "all" (⌘K) has the commands, the places to go and a new
  // task. "task" (New task, c, + Add task) and "project" (New project) make only that, and
  // show a hint for it. Backspace in an empty box goes from a mode to all.
  const PALETTE_MODES = {
    all: { label: '', name: 'Command or new task' },
    task: { label: 'New task', name: 'New task' },
    project: { label: 'New project', name: 'New project' },
  };

  function openPalette(text = '', error = '', mode = 'all') {
    closeMenu();
    $$('dialog[open]').forEach((d) => d.close());
    const d = $('[data-palette]');
    if (!d) return;
    const input = $('[data-palette-input]', d);
    if (!input.dataset.placeholderAll) input.dataset.placeholderAll = input.placeholder;
    pal = {
      d,
      input,
      list: $('[data-palette-list]', d),
      hint: $('[data-palette-hint]', d),
      items: $('template[data-palette-items]', d).content,
      mode: 'all',
      active: null,
      picked: false, // the user chose the active option with the arrows or the pointer
      tasks: [],
      tasksFor: null,
      tasksDone: false, // the server answered for tasksFor
      timer: null,
    };
    input.value = text;
    setPaletteMode(mode);
    d.showModal();
    input.focus();
    if (error) showPaletteError(error);
  }

  function setPaletteMode(mode) {
    const { d, input } = pal;
    pal.mode = PALETTE_MODES[mode] ? mode : 'all';
    const m = PALETTE_MODES[pal.mode];
    const chip = $('[data-palette-mode]', d);
    chip.textContent = m.label;
    chip.hidden = !m.label;
    $('[data-palette-label]', d).textContent = m.name;
    d.setAttribute('aria-label', pal.mode === 'all' ? 'Commands and new task' : m.name);
    const key = `placeholder${pal.mode[0].toUpperCase()}${pal.mode.slice(1)}`;
    input.placeholder = input.dataset[key] || '';
    const tab = $('[data-palette-tab]', d);
    if (tab) tab.hidden = pal.mode === 'project';
    $('[data-palette-back]', d).hidden = pal.mode === 'all';
    paletteChanged();
  }

  // resetPaletteHint puts the hint of the mode back, after an error took its place.
  function resetPaletteHint() {
    const tpl = $(`template[data-hint="${pal.mode}"]`, pal.d);
    if (tpl) pal.hint.replaceChildren(tpl.content.cloneNode(true));
    pal.hint.classList.remove('is-error');
  }

  function closePalette() {
    if (pal?.d.open) pal.d.close();
    pal = null;
  }

  function showPaletteError(text) {
    pal.hint.textContent = text;
    pal.hint.classList.add('is-error');
  }

  const paletteIcon = (name) => $(`[data-icon="${name}"]`, pal.items).firstElementChild.cloneNode(true);

  function el(tag, className, text) {
    const e = document.createElement(tag);
    if (className) e.className = className;
    if (text) e.textContent = text;
    return e;
  }

  // taskOption is the Create option for a quick-add line: what Enter will make.
  function taskOption(q, project) {
    const o = el('div', 'opt');
    o.setAttribute('role', 'option');
    o.dataset.id = 'create:task';
    o.dataset.create = '';
    const grow = el('span', 'grow');
    const name = el('strong', '', project.dataset.name);
    if (project.hasAttribute('data-archived')) {
      o.classList.add('is-disabled');
      o.setAttribute('aria-disabled', 'true');
      grow.append(name, ' is archived. Restore it to add tasks.');
      o.append(paletteIcon('plus'), grow);
      return o;
    }
    grow.append('New task in ', name, `: ${q.title}`);
    const [label, cls] = TYPE_LABELS[q.type || 'feature'];
    o.append(paletteIcon('plus'), grow, el('span', `label ${cls}`, label));
    return o;
  }

  // refOption goes to a task by its ID, for example NL-14, before the server's answer
  // for Go to comes. The server's option for the task takes its place, with the same id.
  function refOption(key, seq) {
    const o = el('div', 'opt');
    o.setAttribute('role', 'option');
    o.dataset.id = `task:${key}-${seq}`;
    o.dataset.href = `/p/${key}/${seq}`;
    o.append(el('span', 'task-id', `${key}-${seq}`), el('span', 'grow', 'Go to the task'));
    return o;
  }

  // The form of a task ID, as store.ParseRef reads it.
  const REF = /^([A-Za-z][A-Za-z0-9]{1,3})-([1-9][0-9]{0,8})$/;

  function searchOption(text) {
    const o = el('div', 'opt');
    o.setAttribute('role', 'option');
    o.dataset.id = 'search';
    o.dataset.href = `/search?${new URLSearchParams({ q: text })}`;
    o.append(paletteIcon('search'), el('span', 'grow', `Search for “${text}”`));
    return o;
  }

  // fetchTasks asks the server for the tasks that match the words, in one project when
  // the line starts with its key. The answer comes a little later and redraws the list.
  function fetchTasks(words, key) {
    const id = `${key}\n${words}`;
    if (pal.tasksFor === id) return;
    const p = pal;
    p.tasksFor = id;
    p.tasksDone = false;
    p.tasks = [];
    clearTimeout(p.timer);
    if (!words) return;
    p.timer = setTimeout(async () => {
      const params = new URLSearchParams({ q: words });
      if (key) params.set('project', key);
      try {
        const res = await fetch(`/goto?${params}`, { credentials: 'same-origin' });
        if (!res.ok) return;
        const tpl = document.createElement('template');
        tpl.innerHTML = await res.text();
        if (pal !== p || p.tasksFor !== id) return;
        p.tasks = $$('.opt', tpl.content);
        p.tasksDone = true;
        renderPalette();
      } catch {
        // No tasks for Go to; the rest of the palette still works.
      }
    }, 100);
  }

  // projectLine reads the line of the New project mode: the name, and the key in
  // brackets at the end, for example "Nightlight (NL)". Without one, the key comes from
  // the name, as in the New project dialog.
  function projectLine(text) {
    const m = /^(.*?)\s*\(\s*([^()]*?)\s*\)\s*$/.exec(text);
    const name = (m ? m[1] : text).trim();
    const key = (m ? m[2] : autoKey(name)).toUpperCase();
    return { name, key };
  }

  // projectOption is the Create option of the New project mode, or the reason why the
  // line cannot make a project.
  function projectOption(text) {
    const { name, key } = projectLine(text);
    if (!name) return null;
    const o = el('div', 'opt');
    o.setAttribute('role', 'option');
    o.dataset.id = 'create:project';
    o.dataset.createProject = '';
    const grow = el('span', 'grow');
    const owner = $$('.opt', pal.items).find((p) => p.dataset.key === key);
    let problem = '';
    if (!/^[A-Z][A-Z0-9]{1,3}$/.test(key)) problem = `${key || 'The key'}: a key is 2 to 4 letters or digits, and starts with a letter.`;
    else if (owner) problem = `${key} is in use by ${owner.dataset.name}. Put a different key in brackets.`;
    if (problem) {
      o.classList.add('is-disabled');
      o.setAttribute('aria-disabled', 'true');
      grow.textContent = problem;
      o.append(paletteIcon('plus'), grow);
      return o;
    }
    grow.append('New project ', el('strong', '', name));
    o.append(paletteIcon('plus'), grow, el('span', 'meta', `Task IDs ${key}-1`));
    return o;
  }

  // drawPalette shows the groups of options, and marks the one that Enter runs.
  function drawPalette(groups) {
    const { list } = pal;
    list.replaceChildren();
    let n = 0;
    groups.forEach(([label, opts]) => {
      if (!opts.length) return;
      const group = el('div');
      group.setAttribute('role', 'group');
      const head = el('h2', '', label);
      head.id = `palette-${label === 'Create' ? 'create' : 'goto'}`;
      group.setAttribute('aria-labelledby', head.id);
      group.append(head);
      opts.forEach((o) => {
        const c = document.importNode(o, true);
        c.id = `palette-opt-${n++}`;
        group.append(c);
      });
      list.append(group);
    });
    markActive(false);
  }

  // renderPalette builds the list for the text in the box. Create has the new task and
  // the commands; Go to has the project of the key, the views and projects that match,
  // the tasks from the server, and a search for the text.
  function renderPalette() {
    const { d, input, items } = pal;
    const text = input.value.trim();
    if (pal.mode === 'project') {
      const o = projectOption(text);
      pal.active = o ? o.dataset.id : null;
      drawPalette([['Create', o ? [o] : []]]);
      return;
    }
    const words = text.toLowerCase().split(/\s+/).filter(Boolean);
    const all = $$('.opt', items);
    const projectFor = (key) => all.find((o) => o.dataset.key === key);
    const q = parseQuick(text, (k) => Boolean(projectFor(k)));
    const matches = (o) => {
      const hay = o.dataset.match.toLowerCase().split(/\s+/);
      return words.every((w) => hay.some((h) => h.startsWith(w)));
    };
    const taskMode = pal.mode === 'task';
    if (!taskMode) fetchTasks(q.title, q.key);

    const target = projectFor(q.key || d.dataset.defaultKey);
    const newTask = q.title && target ? taskOption(q, target) : null;
    if (taskMode) {
      // Only the new task; with no project yet, the way to make one.
      const make = target ? newTask : all.find((o) => o.dataset.command === 'new-project');
      pal.active = make?.dataset.id ?? null;
      drawPalette([['Create', make ? [make] : []]]);
      return;
    }
    const commands = all.filter((o) => o.dataset.group === 'create' && (!words.length || matches(o)));
    // The project of the key is a place to go only while the line is the key alone. With a
    // title after it, the line is a new task in that project, and a "Project:" option
    // would look like the way to pick the project for it: Enter there would only go to
    // the project, and the task would not be made.
    const lineProject = q.key ? projectFor(q.key) : null;
    const keyProject = q.title ? null : lineProject;
    const places = all.filter((o) => o.dataset.group === 'goto' && o !== lineProject &&
      (words.length ? matches(o) : !o.hasAttribute('data-archived')));
    const create = [newTask, ...commands].filter(Boolean);
    // A line that is a task ID goes to the task also before the server answers, so a
    // quick Enter does not make a task named after the ID. When the answer has no such
    // task, the ID is not there.
    const ref = REF.exec(text);
    const refKey = ref && projectFor(ref[1].toUpperCase()) ? ref[1].toUpperCase() : '';
    let byID = pal.tasks.find((o) => o.dataset.id === `task:${text.toUpperCase()}`);
    const waiting = refKey && !byID && !pal.tasksDone ? refOption(refKey, ref[2]) : null;
    byID = byID || waiting;
    // The search is for the words of the title, without the key and the tags.
    const search = q.title ? searchOption(q.title) : null;
    const goTo = [keyProject, ...places, waiting, ...pal.tasks, search].filter(Boolean);

    // Enter goes to the task when the line is its ID, for example nl-14; with no such
    // task, it searches. It runs the new task when the line asks for one with a key or a
    // tag; otherwise the first view, project or command whose name matches, or
    // else the new task.
    const ids = [...create, ...goTo].map((o) => o.dataset.id);
    if (!pal.picked || !ids.includes(pal.active)) {
      pal.picked = false;
      // A place comes before a command, so a name never runs a command by chance:
      // "nl" goes to Nightlight, and only "archive" picks Archive project.
      const named = words.length ? [keyProject, ...places, ...commands].find(Boolean) : null;
      const first = byID || (ref && search) ||
        ((q.key || q.type) && newTask ? newTask : named || newTask || create[0] || goTo[0]);
      pal.active = first?.dataset.id ?? null;
    }
    drawPalette([['Create', create], ['Go to', goTo]]);
  }

  function markActive(scroll) {
    let current = null;
    $$('.opt', pal.list).forEach((o) => {
      const on = o.dataset.id === pal.active;
      o.classList.toggle('is-active', on);
      o.setAttribute('aria-selected', String(on));
      if (on) current = o;
    });
    if (current) {
      pal.input.setAttribute('aria-activedescendant', current.id);
      if (scroll) current.scrollIntoView({ block: 'nearest' });
    } else {
      pal.input.removeAttribute('aria-activedescendant');
    }
  }

  function setActive(o, scroll = true) {
    if (!o) return;
    pal.active = o.dataset.id;
    pal.picked = true;
    markActive(scroll);
  }

  // pickProject puts the next project key (or with Shift the one before) at the start of
  // the line, in place of the key that is there. Without a key, it starts from the
  // project that the new task would go into.
  function pickProject(step) {
    const keys = (pal.d.dataset.keys || '').split(' ').filter(Boolean);
    if (!keys.length) return;
    const { input } = pal;
    const line = input.value.replace(/^\s+/, '');
    const first = line.split(/\s/, 1)[0].toUpperCase();
    const isKey = Boolean($$('.opt', pal.items).find((o) => o.dataset.key === first));
    const rest = isKey ? line.slice(first.length).replace(/^\s+/, '') : line;
    const i = keys.indexOf(isKey ? first : pal.d.dataset.defaultKey);
    const next = i < 0 ? keys[step > 0 ? 0 : keys.length - 1] : keys[(i + step + keys.length) % keys.length];
    input.value = `${next.toLowerCase()} ${rest}`;
    input.setSelectionRange(input.value.length, input.value.length);
    paletteChanged();
  }

  function paletteChanged() {
    pal.picked = false;
    resetPaletteHint();
    renderPalette();
  }

  function runOption(o) {
    if (!o || o.classList.contains('is-disabled')) return;
    if (o.hasAttribute('data-create')) {
      // The palette closes at once. If the server refuses the task, it opens again with
      // the line, so nothing typed is lost.
      const line = pal.input.value;
      const key = pal.d.dataset.defaultKey;
      const mode = pal.mode;
      closePalette();
      post('/tasks', { quick: line, project: key }).then((done) => {
        if (done !== true && !$('dialog[open]')) openPalette(line, typeof done === 'string' ? done : '', mode);
      });
      return;
    }
    if (o.hasAttribute('data-create-project')) {
      // As for a task: if the server refuses the project, the palette opens again.
      const line = pal.input.value;
      const { name, key } = projectLine(line);
      closePalette();
      post('/projects', { name, key, palette: '1' }).then((done) => {
        if (done !== true && !$('dialog[open]')) openPalette(line, typeof done === 'string' ? done : '', 'project');
      });
      return;
    }
    const command = o.dataset.command;
    if (command === 'new-project') {
      // The New project command turns the palette into the New project mode.
      pal.input.value = '';
      setPaletteMode('project');
      return;
    }
    closePalette();
    if (command === 'archive-project') post(o.dataset.action, {});
    else if (command === 'archive-project') post(o.dataset.action, {});
    else if (o.dataset.href) visit(o.dataset.href);
  }

  // isPaletteKey is true for the keys that open and close the command palette: ⌘K and
  // ⇧⌘P (Ctrl K and Ctrl Shift P on other systems). With Shift and ⌘ held, some browsers
  // give "p" and some "P".
  const isPaletteKey = (e) => {
    const k = e.key.toLowerCase();
    return (e.metaKey || e.ctrlKey) && !e.altKey && ((!e.shiftKey && k === 'k') || (e.shiftKey && k === 'p'));
  };

  function paletteKey(e) {
    const opts = $$('.opt', pal.list);
    const i = opts.findIndex((o) => o.dataset.id === pal.active);
    if (isPaletteKey(e)) {
      closePalette();
    } else if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n')) {
      if (opts.length) setActive(opts[(i + 1) % opts.length]);
    } else if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p')) {
      if (opts.length) setActive(opts[(i - 1 + opts.length) % opts.length]);
    } else if (e.key === 'Enter') {
      runOption(opts[i]);
    } else if (e.key === 'Tab') {
      if (pal.mode !== 'project') pickProject(e.shiftKey ? -1 : 1);
    } else if (e.key === 'Backspace' && !pal.input.value && pal.mode !== 'all') {
      setPaletteMode('all');
    } else {
      return; // Esc closes the dialog natively.
    }
    e.preventDefault();
  }

  document.addEventListener('close', (e) => {
    if (pal && e.target === pal.d) pal = null;
  }, true);

  document.addEventListener('mousemove', (e) => {
    const o = pal && e.target.closest?.('[data-palette-list] .opt');
    if (o && o.dataset.id !== pal.active) setActive(o, false);
  });

  // ---------- Keyboard ----------

  const isTyping = (el) => el.matches?.('input:not([type="file"]), textarea, select, [contenteditable]') ?? false;

  document.addEventListener('keydown', (e) => {
    if (e.defaultPrevented || e.isComposing) return;
    if (menu) {
      menuKey(e);
      return;
    }
    if (pal) {
      paletteKey(e);
      return;
    }
    const dialog = $('dialog[open]');
    // ⌘K and ⇧⌘P open the command palette, also from a text box, but not over a dialog or in
    // an edit mode, whose typed text a command would lose. The edit mode can be open
    // with the focus outside it, for example after a click on the page.
    const editing = Boolean($('[data-edit]'));
    if (isPaletteKey(e)) {
      if (dialog || editing) return;
      e.preventDefault();
      openPalette();
      return;
    }
    if (dialog) {
      // Esc closes a modal dialog natively.
      if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
        e.preventDefault();
        $('form', dialog)?.requestSubmit();
      }
      return;
    }
    const edit = e.target.closest?.('[data-edit]');
    if (edit) {
      if (edit.matches('[data-notes-edit]')) notesKey(e, edit);
      else editKey(e, edit);
      return;
    }
    if (e.target.matches?.('[data-search-input]')) {
      searchKey(e);
      return;
    }
    // An edit mode open with the focus outside it: a key that changes a task or goes to
    // another page would swap the page and lose the typed text, so only j and k work.
    if (editing && !['j', 'k', 'ArrowDown', 'ArrowUp'].includes(e.key)) return;
    // ⌘Enter on the Notes page makes a task from the selected line.
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !isTyping(e.target)) {
      const line = selectedRow();
      if (!line?.matches('.note-line')) return;
      e.preventDefault();
      makeTask(line);
      return;
    }
    if (isTyping(e.target) || e.metaKey || e.ctrlKey || e.altKey) return;
    const details = $('details.menu-wrap[open]');
    if (details) {
      detailsKey(e, details);
      return;
    }
    // Enter and Space on a focused button or link do what the button or link does.
    if ((e.key === 'Enter' || e.key === ' ') && e.target.closest?.('a, button, summary, label')) return;

    const task = currentTask();
    switch (e.key) {
      case 'j':
      case 'ArrowDown':
        move(1);
        break;
      case 'k':
      case 'ArrowUp':
        move(-1);
        break;
      case 'Enter': {
        const row = selectedRow();
        const link = row && rowLink(row);
        if (!link) return;
        visit(link.href);
        break;
      }
      case 's':
      case 't':
      case 'p':
        if (!task) return;
        openMenu({ s: 'status', t: 'type', p: 'project' }[e.key], task);
        break;
      case 'f': {
        if (!task) return;
        // Read the flag when the post's turn comes, so f f turns it on and off again.
        const ref = task.task;
        post(`/t/${ref}/flag`, () => {
          const el = liveTask(ref);
          return el ? { flagged: el.dataset.flagged === 'true' ? 'false' : 'true' } : null;
        });
        break;
      }
      case 'e': {
        // An open task comes before the notes that it is open on.
        const taskLink = $('[data-panel] [data-edit-link]');
        const link = taskLink || $('[data-edit-link]');
        if (!link) return;
        // On the Notes page, the cursor goes to the end of the selected line.
        const line = selectedRow();
        if (!taskLink && line?.matches('.note-line')) noteCaret = { line: Number(line.dataset.last) };
        visit(link.href);
        break;
      }
      case 'c':
        if (editing) return;
        openPalette('', '', 'task');
        break;
      case '/': {
        // Search. On the Search screen, / goes back to the search box.
        if (editing) return;
        const box = $('[data-search-input]');
        if (box) {
          box.focus();
          box.select();
        } else {
          visit('/search');
        }
        break;
      }
      case 'h':
      case 'l':
        if (!moveCard(e.key === 'h' ? -1 : 1)) return;
        break;
      case 'v': {
        // The next project view: list, board, notes, and back to the list.
        const views = $$('[data-view]');
        if (!views.length) return;
        const i = views.findIndex((a) => a.getAttribute('aria-current') === 'page');
        visit(views[(i + 1) % views.length].href);
        break;
      }
      case 'r': {
        const button = selectedRow() && $('[data-restore]', selectedRow());
        if (!button) return;
        button.form.requestSubmit(button);
        break;
      }
      case 'Escape': {
        if (closeTask()) break;
        if (!$('[data-search-form]')) return;
        searchBack();
        break;
      }
      default:
        return;
    }
    e.preventDefault();
  });

  // ---------- Clicks, forms and history ----------

  function applyFilter() {
    $$('[data-filter]').forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.filter === nowFilter)));
    $$('[data-group]').forEach((g) => { g.hidden = nowFilter === 'all' ? 'empty' in g.dataset : g.dataset.group !== nowFilter; });
    const sel = selectedRow();
    if (sel && sel.offsetParent === null) sel.classList.remove('is-selected');
  }

  document.addEventListener('click', (e) => {
    if (menu && !menu.el.contains(e.target)) closeMenu();
    // One open details menu at a time; a click outside closes it.
    $$('details.menu-wrap[open]').forEach((d) => { if (!d.contains(e.target)) d.open = false; });

    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;

    const filter = e.target.closest('[data-filter]');
    if (filter) {
      nowFilter = filter.dataset.filter;
      applyFilter();
      return;
    }
    const option = pal && e.target.closest('[data-palette-list] .opt');
    if (option) {
      runOption(option);
      return;
    }
    // A click on the backdrop, outside the palette's box, closes it.
    if (pal && e.target === pal.d) {
      const r = pal.d.getBoundingClientRect();
      if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) closePalette();
      return;
    }
    const image = e.target.closest('.image-list a');
    if (image) {
      e.preventDefault();
      openImage(image);
      return;
    }
    // The viewer's own box has no empty part, so a click on the dialog itself is beside it.
    if (e.target.matches('[data-image-viewer]') || e.target.closest('[data-viewer-close]')) {
      $('[data-image-viewer]').close();
      return;
    }
    const paletteOpener = e.target.closest('[data-open-palette]');
    if (paletteOpener) {
      e.preventDefault();
      openPalette('', '', paletteOpener.dataset.openPalette || 'all');
      return;
    }
    const opener = e.target.closest('[data-open-dialog]');
    if (opener) {
      e.preventDefault();
      openDialog(opener.dataset.openDialog);
      return;
    }
    const make = e.target.closest('[data-make]');
    if (make) {
      e.preventDefault();
      const line = make.closest('.note-line');
      select(line, false);
      makeTask(line);
      return;
    }
    const row = e.target.closest('[data-row]');
    if (row) select(row, false);

    const a = e.target.closest('a[href]');
    if (!a || a.target || a.hasAttribute('download') || a.origin !== location.origin) return;
    if (a.pathname === location.pathname && a.search === location.search && a.hash) return;
    e.preventDefault();
    visit(a.href);
  });

  // Forms go through fetch. A Cancel button with formmethod="dialog" closes its dialog natively.
  document.addEventListener('submit', (e) => {
    const form = e.target;
    const submitter = e.submitter;
    const method = (submitter?.getAttribute('formmethod') || form.getAttribute('method') || 'get').toLowerCase();
    if (method !== 'post') return;
    e.preventDefault();
    if (form.dataset.confirm && !window.confirm(form.dataset.confirm)) return;
    if (form.matches('[data-notes-edit]') && !submitter?.hasAttribute('formaction')) {
      saveNotes(form, submitter);
      return;
    }
    if (form.matches('[data-edit]:not([data-notes-edit])')) {
      // With nothing to save, close the form: a save could only fail, if someone else changed the task.
      if (!taskEdited(form)) visit($('[data-cancel]', form).href, { push: false });
      // A second Esc must not send the form again after the first one saved it.
      else visit(form.action, () => form.isConnected && { method: 'POST', body: new FormData(form), push: false });
      return;
    }
    const action = submitter?.hasAttribute('formaction') ? submitter.formAction : form.action;
    visit(action, { method: 'POST', body: new FormData(form, submitter), push: false });
  });

  // A checklist box saves at once, and picked images go to the task at once.
  document.addEventListener('change', (e) => {
    const box = e.target;
    if (box.matches('[data-image-input]')) {
      sendImages([...box.files]);
      box.value = ''; // so that the same file can be picked again
      return;
    }
    if (!box.matches('[data-check]')) return;
    const p = box.closest('[data-panel]');
    post(`/t/${p.dataset.task}/check`, { item: box.dataset.check, done: String(box.checked) });
  });

  window.addEventListener('popstate', () => visit(location.href, { push: false }));

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', () => init(null));
  else init(null);

  // The first page may carry a reopened dialog's parameters; they leave the address bar.
  if (cleanURL(location.href) !== location.href) history.replaceState(null, '', cleanURL(location.href));
})();
