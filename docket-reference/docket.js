// docket.js
// The small interactive parts of the Docket reference screens. Plain JavaScript, no framework.
// The real app also handles the keyboard shortcuts and the command palette here.

document.addEventListener('DOMContentLoaded', () => {
  // Now: the All / Doing / Flagged filter. bevel.css draws aria-pressed="true" as a pressed button.
  const filters = document.querySelectorAll('[data-filter]');
  filters.forEach((btn) => {
    btn.addEventListener('click', () => {
      const pick = btn.dataset.filter;
      filters.forEach((b) => b.setAttribute('aria-pressed', String(b === btn)));
      document.querySelectorAll('[data-group]').forEach((group) => {
        group.hidden = pick !== 'all' && group.dataset.group !== pick;
      });
    });
  });

  // Task panel: the checklist, and the "2 of 4" count on the task row.
  const steps = document.querySelectorAll('.checklist input[type="checkbox"]');
  const progress = document.querySelector('[data-progress]');
  steps.forEach((box) => {
    box.addEventListener('change', () => {
      if (!progress) return;
      const count = [...steps].filter((b) => b.checked).length;
      progress.textContent = `${count} of ${steps.length}`;
    });
  });

  // Board: drag a card to another column to change its status.
  let dragged = null;
  document.querySelectorAll('.card[draggable]').forEach((card) => {
    card.addEventListener('dragstart', (e) => {
      dragged = card;
      card.classList.add('is-dragging');
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setData('text/plain', card.dataset.id);
    });
    card.addEventListener('dragend', () => {
      card.classList.remove('is-dragging');
      document.querySelectorAll('.col.is-over').forEach((c) => c.classList.remove('is-over'));
      dragged = null;
    });
  });
  document.querySelectorAll('.col').forEach((col) => {
    col.addEventListener('dragover', (e) => {
      if (!dragged) return;
      e.preventDefault();
      col.classList.add('is-over');
    });
    col.addEventListener('dragleave', (e) => {
      if (!col.contains(e.relatedTarget)) col.classList.remove('is-over');
    });
    col.addEventListener('drop', (e) => {
      e.preventDefault();
      col.classList.remove('is-over');
      if (!dragged) return;
      col.querySelector('.col-cards').append(dragged);
      dragged.classList.toggle('is-done', col.dataset.status === 'done');
      updateBoard();
    });
  });

  function updateBoard() {
    let open = 0;
    let done = 0;
    document.querySelectorAll('.col').forEach((col) => {
      const cards = col.querySelectorAll('.card').length;
      const earlier = Number(col.dataset.earlier || 0);
      col.querySelector('.col-head small').textContent = cards + earlier;
      if (col.dataset.status === 'done') done += cards + earlier;
      else open += cards;
    });
    const summary = document.querySelector('[data-summary]');
    const bar = document.querySelector('[data-progress-bar]');
    if (summary) summary.textContent = `${open} open · ${done} done`;
    if (bar) bar.style.width = `${Math.round((done / (done + open)) * 100)}%`;
  }

  // Notes: make a task from the selected line.
  document.querySelectorAll('[data-make]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const line = btn.closest('.note-line');
      line.querySelector('.note-tag')?.remove();
      line.classList.remove('is-selected');
      line.classList.add('is-new');
      const chip = document.createElement('a');
      chip.href = 'project.html';
      chip.className = 'chip';
      chip.innerHTML = '<svg width="12" height="12" viewBox="0 0 14 14" role="img" aria-label="Inbox"><circle cx="7" cy="7" r="5.5" fill="none" stroke="#5F9FF0" stroke-width="1.8" stroke-dasharray="2 2"/></svg>';
      chip.append(btn.dataset.make);
      btn.replaceWith(chip);
    });
  });

  // Search: filter the rows as the user types, and mark the first match in each.
  const q = document.querySelector('#q');
  if (q) {
    let status = 'all';
    let archived = false;
    const rows = [...document.querySelectorAll('[data-title]')];
    const marked = (text, i, n) => {
      const frag = document.createDocumentFragment();
      const m = document.createElement('mark');
      m.textContent = text.slice(i, i + n);
      frag.append(text.slice(0, i), m, text.slice(i + n));
      return frag;
    };
    const run = () => {
      const term = q.value.trim().toLowerCase();
      let count = 0;
      let hidden = 0;
      rows.forEach((row) => {
        const title = row.dataset.title;
        const body = row.dataset.body;
        const ti = term ? title.toLowerCase().indexOf(term) : -1;
        const bi = term && ti < 0 ? body.toLowerCase().indexOf(term) : -1;
        const hit = ti >= 0 || bi >= 0;
        const okStatus = status === 'all' || row.dataset.status === status;
        const okArchive = archived || !('archived' in row.dataset);
        if (hit && okStatus && !okArchive) hidden++;
        row.hidden = !(hit && okStatus && okArchive);
        if (row.hidden) return;
        count++;
        row.querySelector('.title').replaceChildren(ti >= 0 ? marked(title, ti, term.length) : title);
        row.querySelector('.snippet')?.remove();
        if (bi >= 0) {
          const start = Math.max(0, bi - 24);
          const snippet = document.createElement('span');
          snippet.className = 'snippet';
          snippet.append(start ? '…' : '', marked(body.slice(start), bi - start, term.length));
          row.querySelector('.stack').append(snippet);
        }
      });
      document.querySelectorAll('[data-results]').forEach((group) => {
        const n = group.querySelectorAll('[data-title]:not([hidden])').length;
        group.hidden = n === 0;
        group.querySelector('h2 small').textContent = n;
      });
      document.querySelector('[data-count]').textContent = term ? `${count} ${count === 1 ? 'task' : 'tasks'}` : '';
      const more = document.querySelector('[data-archive-more]');
      more.hidden = hidden === 0;
      more.firstChild.textContent = `${hidden} more in the archive · `;
      document.querySelector('[data-none]').hidden = !(term && count === 0 && hidden === 0);
    };
    q.addEventListener('input', run);
    const statusButtons = document.querySelectorAll('[data-status]:is(button)');
    statusButtons.forEach((btn) => {
      btn.addEventListener('click', () => {
        status = btn.dataset.status;
        statusButtons.forEach((b) => b.setAttribute('aria-pressed', String(b === btn)));
        run();
      });
    });
    document.querySelector('[data-show-archived]')?.addEventListener('click', (e) => {
      e.preventDefault();
      archived = true;
      run();
    });
    run();
  }

  // Archive: Restore takes the row off this screen. The app sends the change to the server.
  document.querySelectorAll('[data-restore]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const section = btn.closest('section');
      btn.closest('.task-row').remove();
      const left = section.querySelectorAll('.task-row').length;
      if (left) section.querySelector('h2 small').textContent = left;
      else section.remove();
    });
  });

  // New project: the key follows the name until the user types a key, and a key in use is an error.
  const nameIn = document.querySelector('#np-name');
  const keyIn = document.querySelector('#np-key');
  if (nameIn && keyIn) {
    const used = Object.fromEntries(keyIn.dataset.used.split(';').map((pair) => pair.split(':')));
    const group = keyIn.closest('[data-key-group]');
    const help = document.querySelector('#np-key-help');
    let edited = true;
    const autoKey = (name) => {
      const words = name.trim().split(/[^A-Za-z0-9]+/).filter(Boolean);
      if (words.length > 1) return words.slice(0, 4).map((w) => w[0]).join('').toUpperCase();
      const w = (words[0] || '').toUpperCase();
      return w.slice(0, 1) + w.slice(1).replace(/[AEIOU]/g, '').slice(0, 1);
    };
    const check = () => {
      const key = keyIn.value.toUpperCase();
      const owner = used[key];
      group.classList.toggle('error', Boolean(owner));
      help.replaceChildren();
      if (owner) {
        help.textContent = `${key} is in use by ${owner}.`;
      } else {
        const code = document.createElement('code');
        code.textContent = `${key || 'DK'}-1`;
        help.append('Task IDs start with it: ', code);
      }
    };
    nameIn.addEventListener('input', () => {
      if (!edited) keyIn.value = autoKey(nameIn.value);
      check();
    });
    keyIn.addEventListener('input', () => {
      edited = keyIn.value !== '';
      check();
    });
  }
});
