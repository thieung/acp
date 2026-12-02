'use strict';
// acp web: renders with DOM APIs and textContent only. Every change goes preview -> apply, and the
// server refuses an apply whose preview is stale.
(() => {
  // ------------------------------------------------------------ helpers

  function h(tag, props, ...kids) {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(props || {})) {
      if (v == null || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k === 'text') el.textContent = v;
      else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
      else if (k === 'dataset') Object.assign(el.dataset, v);
      else el.setAttribute(k, v === true ? '' : v);
    }
    for (const kid of kids.flat(Infinity)) {
      if (kid == null || kid === false) continue;
      el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
    }
    return el;
  }

  function svg(tag, attrs, ...kids) {
    const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
    for (const kid of kids) el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
    return el;
  }

  const store = {
    get(k) { try { return sessionStorage.getItem(k); } catch { return null; } },
    set(k, v) { try { sessionStorage.setItem(k, v); } catch { /* private window */ } },
    local(k, v) {
      try {
        if (v === undefined) return localStorage.getItem(k);
        localStorage.setItem(k, v);
      } catch { /* storage blocked */ }
      return null;
    },
  };

  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  // The acp desktop app loads this page in its own window and names itself in the user agent.
  const inApp = /\bacp-desktop\//.test(navigator.userAgent);
  const toArray = (v) => (Array.isArray(v) ? v : []);
  // The server sets <html lang>: English unless acp runs with ACP_LANG=vi or a Vietnamese locale.
  const LANG = document.documentElement.lang === 'vi' ? 'vi' : 'en';
  const tx = (en, vi) => (LANG === 'vi' ? vi : en);

  // ------------------------------------------------------------ state

  const SECTIONS = [
    { id: 'overview', label: tx('Overview', 'Tổng quan') },
    { id: 'projects', label: tx('Projects & Skills', 'Dự án & Skill'), module: 'projects' },
    { id: 'agentkit', label: 'AgentKit & Runtime', module: 'agentkit' },
    { id: 'hooks', label: tx('Hooks, MCP & Settings', 'Hook, MCP & Cài đặt'), module: 'hooks' },
  ];
  const MODULE_LABEL = { projects: tx('Projects & Skills', 'Dự án & Skill'), agentkit: 'AgentKit & Runtime', hooks: tx('Hooks, MCP & Settings', 'Hook, MCP & Cài đặt') };
  const SEVERITY = {
    error: { label: tx('Error', 'Lỗi'), rank: 0 },
    warn: { label: tx('To fix', 'Cần sửa'), rank: 1 },
    decide: { label: tx('Your call', 'Bạn quyết định'), rank: 2 },
    info: { label: tx('Note', 'Để ý'), rank: 3 },
  };
  // A fix may carry its own note, saying what it really changes.
  const SAFETY = {
    safe: { label: tx('Safe', 'An toàn'), cls: 'ok', note: tx('Only adds or fixes links acp made; safe to run again and again.', 'Chỉ thêm hoặc sửa liên kết acp tạo ra; chạy lại bao nhiêu lần cũng được.') },
    backup: { label: tx('Backed up', 'Có bản sao lưu'), cls: 'accent', note: tx('acp copies the old files to runtime/backups before changing them.', 'acp chép lại tệp cũ vào runtime/backups trước khi đổi.') },
    confirm: { label: tx('Needs your confirmation', 'Cần bạn xác nhận'), cls: 'decide', note: tx('This change edits your choices or downloads new software. Read it carefully before applying.', 'Thay đổi này đổi lựa chọn của bạn hoặc tải phần mềm mới. Đọc kỹ rồi mới áp dụng.') },
  };
  // What each change leaves alone, from how acp is built: it never removes or replaces files git tracks.
  const KEEPS = {
    link: [tx('Files Git tracks', 'Tệp Git đang theo dõi'), tx('The original skills in the control plane', 'Skill gốc trong control plane'), tx('The project\'s source code', 'Mã nguồn của dự án')],
    sync: [tx('Files Git tracks', 'Tệp Git đang theo dõi'), tx('The original skills in the control plane', 'Skill gốc trong control plane'), tx('The project\'s source code', 'Mã nguồn của dự án')],
    adopt: [tx('Files Git tracks', 'Tệp Git đang theo dõi'), tx('Old copies go to runtime/backups; nothing is deleted', 'Bản cũ được cất vào runtime/backups, không bị xoá')],
    'skills.apply': [tx('Skill folders on this machine', 'Thư mục skill trên máy'), tx('Other projects', 'Các dự án khác')],
    'kit.apply': [tx('The project\'s personal skills', 'Skill cá nhân của dự án'), tx('Other projects', 'Các dự án khác')],
    'global.apply': [tx('Real skill folders (only links acp made change)', 'Thư mục skill thật (chỉ đổi liên kết acp tạo)'), tx('Projects', 'Các dự án')],
    'hooks.install': [tx('Other hooks in the settings file', 'Các hook khác trong tệp cài đặt')],
    'hooks.uninstall': [tx('Other hooks in the settings file', 'Các hook khác trong tệp cài đặt')],
    'setup.install-ak': [tx('Your skills and projects', 'Skill và dự án của bạn')],
    'setup.link-cli': [tx('No other file in ~/.local/bin', 'Không đụng tới file nào khác trong ~/.local/bin')],
    'setup.install-clt': [tx('It only opens Apple\'s installer dialog', 'Chỉ mở hộp thoại cài đặt của Apple')],
    'connect.apply': [tx('Other MCP servers stay as they are', 'Không đổi các MCP server khác')],
    upgrade: [tx('Personal skills', 'Skill cá nhân'), tx('Files Git tracks', 'Tệp Git đang theo dõi')],
    add: [tx('The source code in the repo; acp only adds its manifest and links', 'Mã nguồn trong repo; acp chỉ thêm khai báo và liên kết')],
    new: [tx('Other folders on this machine', 'Các thư mục khác trên máy'), tx('No commit is made; files already in the folder still show in git status', 'Không tạo commit; tệp có sẵn trong thư mục vẫn hiện trong git status')],
  };
  // How a scan fix maps to the dashboard's preview and apply kinds.
  const FIX = {
    link: (a) => ({ preview: 'link.preview', apply: 'link', args: { path: a[0] } }),
    sync: (a) => ({ preview: 'sync.preview', apply: 'sync', args: { id: a[0] } }),
    adopt: (a) => ({ preview: 'adopt.preview', apply: 'adopt', args: { id: a[0] } }),
    add: (a) => ({ preview: 'add.preview', apply: 'add', args: { path: a[0] } }),
    global: () => ({ preview: 'global.preview', apply: 'global.apply', args: {} }),
    bots: () => ({ preview: 'bots.preview', apply: 'bots.apply', args: {} }),
    'hooks.install': () => ({ preview: 'hooks.install.preview', apply: 'hooks.install', args: {} }),
    'setup.install-ak': () => ({ preview: 'setup.install-ak.preview', apply: 'setup.install-ak', args: {} }),
    upgrade: (a) => {
      const args = {};
      for (let i = 0; i + 1 < a.length; i += 2) {
        if (a[i] === '--channel') args.channel = a[i + 1];
        if (a[i] === '--kit') args.kit = a[i + 1];
      }
      return { preview: 'upgrade.preview', apply: 'upgrade', args };
    },
    'kit.add': (a) => ({ preview: 'kit.preview', apply: 'kit.apply', args: { id: a[0] } }),
    'skills.set': (a) => {
      const args = { id: a[0] };
      for (let i = 1; i + 1 < a.length; i += 2) {
        if (a[i] === '--add') args.add = a[i + 1].split(',');
        if (a[i] === '--remove') args.remove = a[i + 1].split(',');
      }
      return { preview: 'skills.preview', apply: 'skills.apply', args };
    },
  };

  let token = store.get('acp.token');
  const state = {
    section: store.get('acp.section') || 'overview',
    tech: store.local('acp.tech') === '1',
    status: null, setup: null, hooks: null, global: null, connect: null, scan: null, scanAt: null,
    glossary: {}, scanning: false, loadError: null,
  };

  // ------------------------------------------------------------ API

  async function api(path, opts = {}) {
    const headers = {};
    if (token) headers.Authorization = 'Bearer ' + token;
    if (opts.body) headers['Content-Type'] = 'application/json';
    let res;
    try {
      res = await fetch(path, { method: opts.method || 'GET', headers, body: opts.body ? JSON.stringify(opts.body) : undefined });
    } catch {
      if (inApp) {
        toast(tx('The session has ended.', 'Phiên làm việc đã hết.'), { label: tx('Sign in again', 'Đăng nhập lại'), onclick: restartApp });
        return { status: 0, data: { error: tx('The session has ended.', 'Phiên làm việc đã hết.') } };
      }
      return { status: 0, data: { error: tx('Cannot reach acp web. Is it still running in the terminal?', 'Không kết nối được acp web. Nó còn chạy trong terminal không?') } };
    }
    let data = null;
    try { data = await res.json(); } catch { /* empty body */ }
    if (res.status === 401 && path !== '/api/session') {
      token = null;
      store.set('acp.token', '');
      renderSignIn();
    }
    return { status: res.status, data };
  }

  async function runOp(kind, args, digest) {
    const r = await api('/api/run', { method: 'POST', body: { kind, args: args || {}, digest } });
    if (r.status !== 202) return { error: (r.data && r.data.error) || 'HTTP ' + r.status, status: r.status };
    for (;;) {
      await sleep(300);
      const o = await api('/api/ops/' + r.data.op);
      if (o.status !== 200) return { error: (o.data && o.data.error) || 'HTTP ' + o.status, status: o.status };
      if (o.data.state === 'done') return o.data;
    }
  }

  const dataOf = (env) => (env && env.data) || {};

  async function load(what) {
    state.loadError = null;
    const jobs = {
      status: () => api('/api/status'),
      setup: () => api('/api/setup'),
      hooks: () => api('/api/hooks'),
      global: () => api('/api/global'),
      // The connect preview only reads the agents' config files; it never runs claude or codex.
      connect: async () => {
        const op = await runOp('connect.preview', {});
        return op.error ? { status: op.status || 502, data: { error: op.error } } : { status: 200, data: op.envelope };
      },
    };
    const names = what || Object.keys(jobs);
    const results = await Promise.all(names.map((n) => jobs[n]()));
    names.forEach((n, i) => {
      const r = results[i];
      if (r.status === 200) state[n] = r.data;
      else state.loadError = (r.data && r.data.error) || 'HTTP ' + r.status;
    });
  }

  async function loadScan() {
    const r = await api('/api/scan');
    if (r.status === 200) {
      state.scan = r.data;
      state.scanAt = new Date();
    }
  }

  async function loadGlossary() {
    const r = await api('/api/explain');
    if (r.status === 200) for (const t of toArray(r.data.glossary)) state.glossary[t.term] = t.meaning;
  }

  // ------------------------------------------------------------ small pieces

  function term(word, label) {
    const btn = h('button', { class: 'term', type: 'button', text: label || word, 'aria-haspopup': 'dialog' });
    btn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      closePop();
      const meaning = state.glossary[word];
      if (!meaning) return;
      const pop = h('div', { class: 'pop', role: 'tooltip', id: 'pop' }, h('b', { text: word }), meaning);
      document.body.append(pop);
      const r = btn.getBoundingClientRect();
      const left = Math.min(window.scrollX + r.left, window.scrollX + document.documentElement.clientWidth - pop.offsetWidth - 16);
      pop.style.left = Math.max(8, left) + 'px';
      pop.style.top = window.scrollY + r.bottom + 6 + 'px';
      btn.setAttribute('aria-describedby', 'pop');
    });
    return btn;
  }

  function closePop() {
    const pop = document.getElementById('pop');
    if (pop) pop.remove();
    document.querySelectorAll('[aria-describedby="pop"]').forEach((el) => el.removeAttribute('aria-describedby'));
  }

  function tag(cls, text) { return h('span', { class: 'tag ' + cls, text }); }
  function tech(...kids) { return state.tech ? kids : null; }
  function btn(label, onclick, cls) { return h('button', { class: 'btn ' + (cls || ''), type: 'button', onclick }, label); }

  // toast shows a short message; one with an action stays until it is used or replaced.
  function toast(text, action) {
    const old = document.querySelector('.toast');
    if (old) old.remove();
    const t = h('div', { class: 'toast', role: 'status' }, h('span', { text }),
      action ? h('button', { class: 'btn', type: 'button', text: action.label, onclick: () => { t.remove(); action.onclick(); } }) : null);
    document.body.append(t);
    if (!action) setTimeout(() => t.remove(), 3200);
  }

  // restartApp asks the desktop app for a fresh acp web and a new sign-in link.
  function restartApp() {
    const bridge = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.acp;
    if (bridge) bridge.postMessage('restart');
    else toast(tx('Quit and reopen the acp app.', 'Đóng rồi mở lại ứng dụng acp.'));
  }

  function findings(module) {
    const all = toArray(dataOf(state.scan).findings);
    const list = module ? all.filter((f) => f.module === module) : all;
    return list.slice().sort((a, b) => SEVERITY[a.severity].rank - SEVERITY[b.severity].rank);
  }

  function counts(list) {
    const c = { error: 0, warn: 0, decide: 0, info: 0 };
    for (const f of list) c[f.severity]++;
    return c;
  }

  // ------------------------------------------------------------ sheet

  let lastFocus = null;

  function openSheet(title, body, footer) {
    closeSheet();
    lastFocus = document.activeElement;
    const close = btn(tx('Close', 'Đóng'), closeSheet, 'quiet');
    const sheet = h('aside', { class: 'sheet', role: 'dialog', 'aria-modal': 'true', 'aria-label': title },
      h('header', {}, h('h2', { text: title }), close),
      h('div', { class: 'body' }, body),
      h('footer', {}, footer || []));
    const overlay = h('div', { class: 'overlay', onclick: closeSheet });
    document.body.append(overlay, sheet);
    close.focus();
    return sheet;
  }

  function closeSheet() {
    document.querySelectorAll('.sheet, .overlay').forEach((el) => el.remove());
    if (lastFocus && lastFocus.isConnected) lastFocus.focus();
    lastFocus = null;
  }

  document.addEventListener('keydown', (ev) => {
    if (ev.key === 'Escape') { closePop(); closeSheet(); }
  });
  document.addEventListener('click', closePop);

  // Lines from a preview envelope: what changes, what is wrong, what is already right.
  function previewLines(env) {
    const d = dataOf(env);
    const out = { changes: [], issues: [], ok: [] };
    for (const log of toArray(d.logs)) {
      out.changes.push(...toArray(log.changes));
      out.issues.push(...toArray(log.issues));
      out.ok.push(...toArray(log.ok));
    }
    // acp hooks reports one state per settings file instead of logs.
    for (const t of toArray(d.targets)) {
      const s = t.state || '';
      if (s.startsWith('would install')) out.changes.push(tx('+ Add acp\'s SessionStart hook to ', '+ Thêm hook SessionStart của acp vào ') + t.name);
      else if (s.startsWith('would uninstall')) out.changes.push(tx('- Remove acp\'s SessionStart hook from ', '- Gỡ hook SessionStart của acp khỏi ') + t.name);
      else if (s.startsWith('unreadable') || s.includes('unexpected shape')) out.issues.push(t.name + tx(': cannot read the settings file, left alone', ': không đọc được tệp cài đặt, để nguyên'));
      else out.ok.push(s);
    }
    return out;
  }

  function lineList(lines, cls, sign) {
    return h('ul', { class: 'changes ' + cls }, lines.map((l) => {
      const m = /^([+~\-!])\s(.*)$/.exec(l);
      return h('li', {}, h('span', { class: 'sign', text: m ? m[1] : sign }), h('span', { text: m ? m[2] : l }));
    }));
  }

  // openFix previews a change and applies it only from that preview.
  function openFix(title, fix, safety) {
    const s = SAFETY[safety] || SAFETY.safe;
    const body = h('div', { class: 'stack' });
    const apply = btn(tx('Apply', 'Áp dụng'), null, 'primary');
    apply.disabled = true;
    const again = btn(tx('Preview again', 'Xem trước lại'), () => preview(), '');
    again.classList.add('hidden');
    openSheet(title, body, [again, apply]);
    let digest = null;
    let confirmed = safety !== 'confirm';

    async function preview() {
      digest = null;
      confirmed = safety !== 'confirm';
      apply.disabled = true;
      again.classList.add('hidden');
      body.replaceChildren(h('p', { class: 'muted', text: tx('Previewing; nothing has changed yet…', 'Đang xem trước, chưa thay đổi gì…') }));
      const op = await runOp(fix.preview, fix.args);
      if (op.error) {
        body.replaceChildren(h('div', { class: 'notice error', text: op.error }));
        again.classList.remove('hidden');
        return;
      }
      // The server gives no digest for a preview that failed, so Apply stays disabled.
      digest = op.envelope && op.envelope.error ? null : op.digest;
      const lines = previewLines(op.envelope);
      const d = dataOf(op.envelope);
      const parts = [
        h('div', { class: 'row' }, tag(s.cls, s.label), h('span', { class: 'muted', text: fix.note || s.note })),
      ];
      if (op.envelope && op.envelope.error) {
        parts.push(h('div', { class: 'notice error', text: tx('Preview failed: ', 'Không xem trước được: ') + op.envelope.error + tx('. Nothing can be applied yet.', '. Chưa thể áp dụng.') }));
      }
      parts.push(h('div', { class: 'part' }, h('h3', { text: tx('Will change', 'Sẽ thay đổi') }),
        lines.changes.length ? lineList(lines.changes, '', '+') : h('p', { class: 'muted', text: d.text && !lines.ok.length ? tx('See the details below.', 'Xem chi tiết bên dưới.') : tx('Nothing to change.', 'Không có gì cần đổi.') })));
      if (lines.issues.length) parts.push(h('div', { class: 'part' }, h('h3', { text: tx('Needs your attention', 'Cần bạn xem') }), lineList(lines.issues, 'issues', '!')));
      parts.push(h('div', { class: 'part' }, h('h3', { text: tx('Left alone', 'Không đụng tới') }),
        lineList([...(KEEPS[fix.apply] || []), ...(lines.ok.length ? [lines.ok.length + tx(' already right, kept as is', ' mục đã đúng, giữ nguyên')] : [])], 'keep', '✓')));
      if (safety === 'confirm') {
        const box = h('input', { type: 'checkbox', id: 'confirm-box' });
        box.checked = confirmed;
        box.addEventListener('change', () => { confirmed = box.checked; apply.disabled = !(digest && confirmed); });
        parts.push(h('label', { class: 'confirm', for: 'confirm-box' }, box, h('span', { text: tx('I have read the preview and want to apply this change.', 'Tôi đã đọc phần xem trước và muốn áp dụng thay đổi này.') })));
      }
      parts.push(h('details', {}, h('summary', { text: tx('Technical details', 'Chi tiết kỹ thuật') }),
        h('pre', { text: ['$ acp ' + (op.envelope.kind || '').replace(/^acp\./, '').replace(/\./g, ' '), d.text || ''].join('\n') })));
      body.replaceChildren(...parts);
      apply.disabled = !(digest && confirmed);
      again.classList.remove('hidden');
    }

    apply.addEventListener('click', async () => {
      apply.disabled = true;
      again.classList.add('hidden');
      const pending = h('p', { class: 'muted', text: tx('Applying…', 'Đang áp dụng…') });
      body.prepend(pending);
      const op = await runOp(fix.apply, fix.args, digest);
      pending.remove();
      if (op.error) {
        body.prepend(h('div', { class: 'notice error', text: op.status === 409 ? op.error + tx(' Press "Preview again".', ' Bấm "Xem trước lại".') : op.error }));
        again.classList.remove('hidden');
        return;
      }
      const env = op.envelope || {};
      const ok = env.exit_code === 0;
      const lines = previewLines(env);
      apply.classList.add('hidden');
      body.replaceChildren(...[
        h('div', { class: 'notice ' + (ok ? 'ok' : 'error'), text: ok ? tx('Applied.', 'Đã áp dụng.') : tx('acp reported an error: ', 'acp báo lỗi: ') + (env.error || tx('see the details', 'xem chi tiết')) }),
        lines.changes.length ? h('div', { class: 'part' }, h('h3', { text: tx('Changed', 'Đã thay đổi') }), lineList(lines.changes, '', '+')) : null,
        lines.issues.length ? h('div', { class: 'part' }, h('h3', { text: tx('Still open', 'Còn lại') }), lineList(lines.issues, 'issues', '!')) : null,
        h('details', {}, h('summary', { text: tx('Technical details', 'Chi tiết kỹ thuật') }), h('pre', { text: dataOf(env).text || '' })),
        !ok && fix.retry ? h('div', { class: 'row' }, btn(fix.retry.label, fix.retry.run, 'primary')) : null,
      ].filter(Boolean));
      toast(ok ? tx('Applied. Scanning again…', 'Đã áp dụng. Đang quét lại…') : tx('Applying failed.', 'Có lỗi khi áp dụng.'));
      await load();
      if (state.scan) await scanNow();
      else render();
    });

    preview();
  }

  function openExplain(f) {
    const parts = [
      [tx('What happened', 'Chuyện gì'), f.what], [tx('Why it matters', 'Vì sao quan trọng'), f.why], [tx('If you ignore it', 'Nếu bỏ qua'), f.ignore], [tx('What to do', 'Nên làm gì'), f.todo],
    ].map(([title, text]) => h('div', { class: 'part' }, h('h3', { text: title }), h('p', { text: text || '' })));
    const terms = h('div', { class: 'part' });
    const raw = tech(h('details', { open: true }, h('summary', { text: tx('Technical details', 'Thông tin kỹ thuật') }),
      h('pre', { text: [f.code + '  ' + f.subject, f.raw || '', f.fix ? '$ ' + f.fix.command : ''].filter(Boolean).join('\n') })));
    const copy = btn(tx('Copy to ask an AI', 'Chép để hỏi AI'), async () => {
      const text = [tx('I use acp to sync skills for my AI agents. acp scan reports:', 'Tôi dùng acp để đồng bộ skill cho trợ lý AI. acp scan báo:'), f.title, '',
        tx('What happened: ', 'Chuyện gì: ') + f.what, tx('Why: ', 'Vì sao: ') + f.why, tx('What to do: ', 'Nên làm gì: ') + f.todo, '',
        tx('Code: ', 'Mã: ') + f.code, f.raw ? tx('Details:\n', 'Chi tiết:\n') + f.raw : '', f.fix ? tx('Fix command: ', 'Lệnh sửa: ') + f.fix.command : '',
        '', tx('Please explain this and tell me whether I should follow it.', 'Giải thích giúp tôi và cho biết có nên làm theo không.')].filter((l) => l !== null).join('\n');
      try { await navigator.clipboard.writeText(text); toast(tx('Copied. Paste it into a chat with an AI.', 'Đã chép. Dán vào cuộc trò chuyện với AI.')); } catch { toast(tx('The browser does not allow copying.', 'Trình duyệt không cho chép.')); }
    });
    const footer = [copy];
    if (f.fix && FIX[f.fix.kind]) footer.push(btn(tx('See the fix', 'Xem cách sửa'), () => openFix(f.title, FIX[f.fix.kind](f.fix.args || []), f.fix.safety), 'primary'));
    openSheet(f.title, [h('div', { class: 'row' }, tag(f.severity, SEVERITY[f.severity].label), h('span', { class: 'muted', text: MODULE_LABEL[f.module] })), ...parts, terms, raw], footer);
    api('/api/explain?code=' + encodeURIComponent(f.code)).then((r) => {
      const list = toArray(r.data && r.data.glossary);
      if (!list.length) return;
      terms.append(h('h3', { text: tx('Terms', 'Thuật ngữ') }), h('dl', { class: 'facts' }, list.flatMap((t) => [h('dt', { text: t.term }), h('dd', { text: t.meaning })])));
    });
  }

  function findingRow(f) {
    const actions = [btn(tx('Why?', 'Vì sao?'), () => openExplain(f), 'quiet')];
    const fixable = f.fix && FIX[f.fix.kind];
    if (fixable) actions.push(btn(tx('Fix…', 'Sửa…'), () => openFix(f.title, FIX[f.fix.kind](f.fix.args || []), f.fix.safety)));
    // The catalog's todo is written for the terminal; here the Fix… button is the preview.
    return h('div', { class: 'finding ' + f.severity },
      h('div', { class: 'row' }, tag(f.severity, SEVERITY[f.severity].label), h('span', { class: 'title', text: f.title })),
      h('p', { class: 'muted', text: fixable ? tx('Press "Fix…" to preview. Nothing changes until you apply.', 'Bấm "Sửa…" để xem trước. Chưa có gì thay đổi cho tới khi bạn áp dụng.') : f.todo }),
      tech(h('p', { class: 'cmd muted', text: f.code + ' · ' + f.subject })),
      h('div', { class: 'row' }, actions));
  }

  function findingList(list, emptyText) {
    if (!state.scan) return h('div', { class: 'empty', text: tx('Not scanned yet. Press "Scan now" on Overview to check.', 'Chưa quét. Bấm "Quét ngay" ở Tổng quan để kiểm tra.') });
    if (!list.length) return h('div', { class: 'empty', text: emptyText });
    return h('div', { class: 'findings' }, list.map(findingRow));
  }

  // ------------------------------------------------------------ sections

  function healthSentence() {
    if (!state.scan) return tx('Scan to see what still needs fixing on this machine.', 'Bấm quét để xem máy này còn gì cần sửa.');
    const c = counts(findings());
    const parts = [];
    if (c.error) parts.push(c.error + tx(c.error === 1 ? ' error' : ' errors', ' lỗi'));
    if (c.warn) parts.push(c.warn + tx(c.warn === 1 ? ' thing to fix' : ' things to fix', ' việc cần sửa'));
    if (c.decide) parts.push(c.decide + tx(c.decide === 1 ? ' decision waiting for you' : ' decisions waiting for you', ' việc chờ bạn quyết định'));
    if (!parts.length) return c.info ? tx('All good. ' + c.info + (c.info === 1 ? ' thing' : ' things') + ' worth a look.', 'Mọi thứ ổn. Có ' + c.info + ' điều nên để ý.') : tx('All good.', 'Mọi thứ đang ổn.');
    return tx('Found ', 'Có ') + parts.join(', ') + '.';
  }

  function ring(ready, total) {
    const r = 48;
    const len = 2 * Math.PI * r;
    const frac = total ? ready / total : 0;
    return svg('svg', { class: 'ring', viewBox: '0 0 120 120', role: 'img', 'aria-label': tx(ready + ' of ' + total + ' projects ready', ready + ' trên ' + total + ' dự án sẵn sàng') },
      svg('circle', { class: 'track', cx: 60, cy: 60, r, fill: 'none', 'stroke-width': 12 }),
      svg('circle', { class: 'value', cx: 60, cy: 60, r, fill: 'none', 'stroke-width': 12, 'stroke-linecap': 'round',
        'stroke-dasharray': (frac * len).toFixed(1) + ' ' + len.toFixed(1), transform: 'rotate(-90 60 60)' }),
      svg('text', { x: 60, y: 58, 'text-anchor': 'middle', 'font-size': 24, 'font-weight': 600 }, ready + '/' + total),
      svg('text', { x: 60, y: 80, 'text-anchor': 'middle', 'font-size': 11, opacity: 0.7 }, tx('ready', 'sẵn sàng')));
  }

  async function scanNow() {
    state.scanning = true;
    render();
    const op = await runOp('scan', {});
    state.scanning = false;
    if (op.error) toast(op.error);
    else { state.scan = op.envelope; state.scanAt = new Date(); }
    render();
  }

  function overview() {
    const projects = toArray(dataOf(state.status).projects);
    const ready = projects.filter((p) => p.healthy).length;
    const steps = h('ul', { class: 'steps' }, Object.entries(MODULE_LABEL).map(([m, label]) => {
      const n = state.scan && !state.scanning ? findings(m).length : null;
      return h('li', {}, h('span', { class: 'dot ' + (state.scanning ? 'run' : state.scan ? 'done' : '') }),
        h('span', { text: label }), n != null ? h('span', { class: 'muted', text: n ? '· ' + n + tx(' found', ' mục') : tx('· ok', '· ổn') }) : null);
    }));
    const when = state.scanAt ? tx('Last scan: ', 'Lần quét gần nhất: ') + state.scanAt.toLocaleTimeString(tx(undefined, 'vi-VN'), { hour: '2-digit', minute: '2-digit' }) : tx('No scan in this session yet.', 'Chưa quét lần nào trong phiên này.');
    const scanBtn = btn(state.scanning ? tx('Scanning…', 'Đang quét…') : tx('Scan now', 'Quét ngay'), scanNow, 'primary big');
    scanBtn.disabled = state.scanning;
    const hero = h('section', { class: 'card hero' }, ring(ready, projects.length),
      h('div', { class: 'stack' },
        h('p', { class: 'sentence', text: healthSentence() }),
        h('p', { class: 'muted' }, when, tx(' A scan only reads; it changes nothing on this machine.', ' Quét chỉ đọc, không thay đổi gì trên máy.')),
        h('div', { class: 'row' }, scanBtn),
        steps));
    const modules = h('div', { class: 'grid' }, SECTIONS.filter((s) => s.module).map((s) => {
      const list = state.scan ? findings(s.module) : [];
      const c = counts(list);
      return h('button', { class: 'card module', type: 'button', onclick: () => go(s.id) },
        h('h3', { text: s.label }),
        h('span', { class: 'num', text: state.scan ? String(list.length) : '–' }),
        h('div', { class: 'row' },
          c.error ? tag('error', c.error + tx(c.error === 1 ? ' error' : ' errors', ' lỗi')) : null,
          c.warn ? tag('warn', c.warn + tx(' to fix', ' cần sửa')) : null,
          c.decide ? tag('decide', c.decide + tx(c.decide === 1 ? ' decision' : ' decisions', ' quyết định')) : null,
          state.scan && !list.length ? tag('ok', tx('OK', 'Ổn')) : null));
    }));
    return [hero, modules,
      h('div', { class: 'section-head' }, h('h2', { text: tx('Needs attention', 'Cần chú ý') })),
      findingList(findings(), tx('Nothing to fix.', 'Không có gì cần sửa.'))];
  }

  function moduleFindings(module) {
    const list = state.scan ? findings(module) : [];
    if (state.scan && !list.length) return null;
    return [h('h2', { text: tx('Needs attention here', 'Cần chú ý ở đây') }), findingList(list, '')];
  }

  function projectsSection() {
    const d = dataOf(state.status);
    const projects = toArray(d.projects);
    const head = h('div', { class: 'section-head' },
      LANG === 'vi'
        ? h('p', { class: 'lead' }, 'Mỗi dự án có bản chính và các ', term('worktree'), '. acp gắn ', term('skill'), ' của ',
          term('AgentKit'), ' và skill cá nhân vào cả hai bằng ', term('liên kết'), '.')
        : h('p', { class: 'lead' }, 'Each project has a main checkout and its ', term('worktree', 'worktrees'), '. acp puts ',
          term('AgentKit'), ' ', term('skill', 'skills'), ' and your personal skills into both as ', term('link', 'links'), '.'),
      h('div', { class: 'row' },
        btn(tx('New project', 'Tạo dự án mới'), openNew),
        btn(tx('Add project', 'Thêm dự án'), openAdd),
        btn(tx('Sync all', 'Đồng bộ tất cả'), () => openFix(tx('Sync every project', 'Đồng bộ mọi dự án'), { preview: 'sync.preview', apply: 'sync', args: { all: true } }, 'safe'))));
    const cards = projects.map((p) => {
      const ak = p.agentkit || {};
      const facts = [
        ['AgentKit', ak.kit ? [ak.kit, ak.channel, ak.pin].filter(Boolean).join(' · ') : tx('Not used', 'Không dùng')],
        [tx('AgentKit skills', 'Skill AgentKit'), ak.skills != null ? String(ak.skills) : '–'],
        toArray(ak.extra_kits).length ? [tx('Extra kits', 'Kit thêm'), toArray(ak.extra_kits).map((k) => [k.kit, k.pin].filter(Boolean).join(' · ')).join(', ')] : null,
        [tx('Personal skills', 'Skill cá nhân'), p.personal ? p.personal.linked + '/' + p.personal.total + tx(' linked', ' đã gắn') : '–'],
        ['Worktree', p.worktrees ? p.worktrees.linked + '/' + p.worktrees.total + tx(' linked', ' đã gắn') : '–'],
      ].filter(Boolean);
      if (state.tech) facts.push([tx('Folder', 'Thư mục'), p.repo]);
      return h('article', { class: 'card' },
        h('div', { class: 'row' }, h('h3', { text: p.id }), p.healthy ? tag('ok', tx('OK', 'Ổn')) : tag('warn', tx('Needs sync', 'Cần đồng bộ'))),
        h('dl', { class: 'facts' }, facts.flatMap(([k, v]) => [h('dt', { text: k }), h('dd', { text: v })])),
        toArray(p.notes).length ? h('ul', { class: 'changes issues' }, p.notes.map((n) => h('li', {}, h('span', { class: 'sign', text: '!' }), h('span', { text: n })))) : null,
        h('div', { class: 'row' },
          btn(tx('Sync', 'Đồng bộ'), () => openFix(tx('Sync ', 'Đồng bộ ') + p.id, { preview: 'sync.preview', apply: 'sync', args: { id: p.id } }, 'safe'), p.healthy ? '' : 'primary'),
          btn('Skill', () => openSkills(p.id)),
          ak.kit ? null : btn(tx('Add AgentKit', 'Thêm AgentKit'), () => openFix(tx('Add AgentKit to ', 'Thêm AgentKit cho ') + p.id, { preview: 'kit.preview', apply: 'kit.apply', args: { id: p.id } }, 'confirm')),
          btn(tx('Adopt old copies', 'Gom bản sao cũ'), () => openFix(tx('Adopt old copies in the worktrees of ', 'Gom bản sao cũ trong worktree của ') + p.id, { preview: 'adopt.preview', apply: 'adopt', args: { id: p.id } }, 'backup'), 'quiet')));
    });
    return [head, moduleFindings('projects'), h('h2', { text: tx('Projects', 'Dự án') }),
      projects.length ? h('div', { class: 'grid' }, cards) : h('div', { class: 'empty', text: tx('No projects yet. Press "Add project".', 'Chưa có dự án nào. Bấm "Thêm dự án".') })];
  }

  function openAdd() {
    const input = h('input', { type: 'text', placeholder: tx('/Users/you/projects/my-project', '/Users/ban/projects/ten-du-an'), 'aria-label': tx('Repo path', 'Đường dẫn repo') });
    const go2 = btn(tx('Preview', 'Xem trước'), () => {
      const path = input.value.trim();
      if (!path.startsWith('/')) { toast(tx('Enter a full path that starts with /', 'Nhập đường dẫn đầy đủ, bắt đầu bằng /')); return; }
      openFix(tx('Add ', 'Thêm ') + path, { preview: 'add.preview', apply: 'add', args: { path } }, 'safe');
    }, 'primary');
    openSheet(tx('Add project', 'Thêm dự án'), [h('p', { text: tx('The path of a Git repo on this machine. acp adds it to the fleet and links its skills.', 'Đường dẫn tới repo Git trên máy này. acp thêm nó vào danh sách và gắn skill.') }), input], [go2]);
    input.focus();
  }

  // openNew creates a folder (or git-inits one) and adds it, AgentKit for the ticked runtimes.
  function openNew() {
    const path = h('input', { type: 'text', placeholder: tx('/Users/you/projects/new-project', '/Users/ban/projects/du-an-moi'), 'aria-label': tx('Project folder', 'Thư mục dự án') });
    const id = h('input', { type: 'text', placeholder: tx('default: the folder name', 'mặc định: tên thư mục'), 'aria-label': tx('Project id', 'Mã dự án') });
    const skills = h('input', { type: 'text', placeholder: tx('e.g. html, html-plan', 'vd: html, html-plan'), 'aria-label': tx('Personal skills', 'Skill cá nhân') });
    const boxes = ['claude', 'codex'].map((r) => {
      const box = h('input', { type: 'checkbox', value: r });
      box.checked = r === 'claude';
      return { r, box, label: h('label', {}, box, h('span', { text: r === 'claude' ? 'Claude Code' : 'Codex' })) };
    });
    const go2 = btn(tx('Preview', 'Xem trước'), () => {
      const p = path.value.trim();
      const runtimes = boxes.filter((b) => b.box.checked).map((b) => b.r);
      if (!p.startsWith('/')) { toast(tx('Enter a full path that starts with /', 'Nhập đường dẫn đầy đủ, bắt đầu bằng /')); return; }
      if (!runtimes.length) { toast(tx('Pick at least one agent', 'Chọn ít nhất một trợ lý')); return; }
      const args = { path: p, runtimes };
      if (id.value.trim()) args.id = id.value.trim();
      const list = skills.value.split(',').map((x) => x.trim()).filter(Boolean);
      if (list.length) args.skills = list;
      const title = tx('Create ', 'Tạo ') + p;
      const fix = { preview: 'new.preview', apply: 'new', args };
      fix.retry = { label: tx('Run again to finish', 'Chạy lại để hoàn tất'), run: () => openFix(title, fix, 'confirm') };
      openFix(title, fix, 'confirm');
    }, 'primary');
    openSheet(tx('New project', 'Tạo dự án mới'), [
      h('p', { text: tx('acp creates the folder (or runs git init in an existing one), adds it to the fleet, installs AgentKit for the agents you pick and links skills. The parent folder must exist and be inside your home folder.', 'acp tạo thư mục (hoặc git init thư mục có sẵn), thêm vào danh sách, cài AgentKit cho trợ lý bạn chọn và gắn skill. Thư mục cha phải có sẵn và nằm trong thư mục nhà của bạn.') }),
      path,
      h('div', { class: 'checks' }, boxes.map((b) => b.label)),
      id, skills], [go2]);
    path.focus();
  }

  async function openSkills(id) {
    const body = h('div', { class: 'stack' }, h('p', { class: 'muted', text: tx('Loading…', 'Đang tải…') }));
    const next = btn(tx('Preview', 'Xem trước'), null, 'primary');
    next.disabled = true;
    openSheet(tx('Skills of ', 'Skill của ') + id, body, [next]);
    const r = await api('/api/skills/' + encodeURIComponent(id));
    if (r.status !== 200) { body.replaceChildren(h('div', { class: 'notice error', text: (r.data && r.data.error) || tx('Could not load', 'Không tải được') })); return; }
    const d = dataOf(r.data);
    const ak = d.agentkit || {};
    const personal = d.personal || {};
    const akSelected = new Set(ak.mode === 'all' ? toArray(ak.catalog) : toArray(ak.selected));
    const personalSelected = new Set(Object.keys(personal.selected || {}));
    const want = new Map();
    function group(title, catalog, selected) {
      return h('div', { class: 'part' }, h('h3', { text: title + ' (' + selected.size + '/' + catalog.length + ')' }),
        catalog.length ? h('div', { class: 'checks' }, catalog.map((name) => {
          const box = h('input', { type: 'checkbox' });
          box.checked = selected.has(name);
          const label = h('label', {}, box, h('span', { text: name }));
          box.addEventListener('change', () => {
            if (box.checked === selected.has(name)) want.delete(name); else want.set(name, box.checked);
            label.classList.toggle('changed', want.has(name));
            next.disabled = want.size === 0;
          });
          return label;
        })) : h('p', { class: 'muted', text: tx('None.', 'Không có.') }));
    }
    body.replaceChildren(...[
      h('p', { class: 'muted', text: tx('Tick to add, untick to remove. Nothing changes until you apply.', 'Đánh dấu để thêm, bỏ đánh dấu để gỡ. Chưa có gì thay đổi cho tới khi bạn áp dụng.') }),
      ak.kit ? group(tx('AgentKit skills · ', 'Skill AgentKit · ') + ak.kit, toArray(ak.catalog), akSelected) : null,
      ...toArray(ak.extra_kits).map((k) => group(tx('AgentKit skills · ', 'Skill AgentKit · ') + k.kit, toArray(k.catalog),
        new Set(k.mode === 'all' ? toArray(k.catalog) : toArray(k.selected)))),
      group(tx('Personal skills', 'Skill cá nhân'), toArray(personal.catalog), personalSelected)].filter(Boolean));
    next.addEventListener('click', () => {
      const add = [...want].filter(([, v]) => v).map(([k]) => k);
      const remove = [...want].filter(([, v]) => !v).map(([k]) => k);
      openFix(tx('Change the skills of ', 'Đổi skill của ') + id, { preview: 'skills.preview', apply: 'skills.apply', args: { id, add, remove } }, 'confirm');
    });
  }

  // loginForm signs in with an AgentKit API key. The key goes to the server once, on submit, and
  // the field is cleared whatever the answer.
  function loginForm() {
    const input = h('input', { type: 'password', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'off',
      placeholder: 'ak_live_…', 'aria-label': tx('AgentKit API key', 'API key của AgentKit') });
    const submit = h('button', { class: 'btn primary', type: 'submit', text: tx('Sign in', 'Đăng nhập') });
    const note = h('div', { class: 'notice error hidden', role: 'alert' });
    const form = h('form', { class: 'login' },
      h('label', { class: 'muted', text: tx('Paste your AgentKit API key to sign in.', 'Dán API key của AgentKit để đăng nhập.') }),
      h('div', { class: 'row' }, input, submit),
      h('a', { href: 'https://agentkit.best', target: '_blank', rel: 'noopener noreferrer', text: tx('Get an API key', 'Lấy API key') }),
      note);
    form.addEventListener('submit', async (ev) => {
      ev.preventDefault();
      const key = input.value.trim();
      input.value = '';
      if (!key) { input.focus(); return; }
      submit.disabled = true;
      note.classList.add('hidden');
      const r = await api('/api/login', { method: 'POST', body: { key } });
      submit.disabled = false;
      const login = dataOf(r.data).login;
      if (r.status === 200 && login && login.authenticated) {
        toast(tx('Signed in to AgentKit.', 'Đã đăng nhập AgentKit.'));
        await load();
        render();
        return;
      }
      if (r.status === 401 || r.status === 0) return; // the page already shows how to sign in again
      note.textContent = tx('Sign-in failed: ', 'Không đăng nhập được: ') + ((r.data && r.data.error) || 'HTTP ' + r.status);
      note.classList.remove('hidden');
    });
    return form;
  }

  const CHANNEL_TERM = { beta: tx('Beta channel', 'kênh Beta'), stable: tx('Stable channel', 'kênh Stable') };

  function agentkitSection() {
    const d = dataOf(state.setup);
    const ak = d.ak || {};
    const login = d.login || {};
    const pins = d.pins || {};
    const channel = d.channel || 'beta';
    const akCard = h('article', { class: 'card' },
      h('div', { class: 'row' }, h('h3', {}, tx('The ', 'Công cụ '), term('AgentKit', 'ak'), tx(' tool', '')), ak.version ? tag('ok', tx('Installed', 'Đã cài')) : tag('error', tx('Not installed', 'Chưa cài'))),
      h('dl', { class: 'facts' },
        h('dt', { text: tx('Version', 'Phiên bản') }), h('dd', { text: ak.version || '–' }),
        h('dt', { text: tx('Sign in', 'Đăng nhập') }), h('dd', { text: login.authenticated ? tx('Signed in', 'Đã đăng nhập') + (login.method ? ' (' + login.method + ')' : '') : tx('Not signed in', 'Chưa đăng nhập') }),
        h('dt', { text: tx('Health', 'Tình trạng') }), h('dd', { text: d.healthy ? tx('OK', 'Ổn') : tx('Needs a look', 'Cần xem lại') }),
        tech(h('dt', { text: tx('Path', 'Đường dẫn') }), h('dd', { class: 'cmd', text: ak.path || '–' }))),
      login.authenticated ? null : ak.version ? loginForm() : h('p', { class: 'muted', text: tx('Install ak first, then sign in here with an API key.', 'Cài ak trước, rồi đăng nhập bằng API key ở đây.') }),
      h('div', { class: 'row' }, btn(ak.version ? tx('Reinstall ak', 'Cài lại ak') : tx('Install ak', 'Cài ak'), () => openFix(tx('Install the ak tool', 'Cài công cụ ak'), { preview: 'setup.install-ak.preview', apply: 'setup.install-ak', args: {} }, 'confirm'))));
    const pinRows = Object.entries(pins).flatMap(([ch, kits]) => Object.entries(kits || {}).map(([kit, v]) => h('div', {}, h('span', {}, h('b', { text: kit }), ' · ', ch), h('span', { class: 'muted', text: v }))));
    const channelCard = h('article', { class: 'card' },
      h('div', { class: 'row' }, h('h3', {}, tx('Release channel: ', 'Kênh phát hành: '), term(CHANNEL_TERM[channel] || channel))),
      h('p', { class: 'muted', text: state.glossary[CHANNEL_TERM[channel]] || '' }),
      pinRows.length ? h('div', { class: 'list' }, pinRows) : h('p', { class: 'muted', text: tx('No version pinned yet.', 'Chưa ghim phiên bản nào.') }),
      h('div', { class: 'row' }, btn(tx('Check for updates', 'Tìm bản mới'), () => openFix(tx('Update AgentKit', 'Cập nhật AgentKit'), { preview: 'upgrade.preview', apply: 'upgrade', args: d.channel ? { channel: d.channel } : {} }, 'confirm'))));
    // The terminal's acp: link-cli points ~/.local/bin/acp at the binary serving this page.
    const cli = d.cli || {};
    const cliCard = h('article', { class: 'card' },
      h('div', { class: 'row' }, h('h3', { text: tx('acp in the Terminal', 'Lệnh acp trong Terminal') }),
        cli.current ? tag('ok', tx('Uses this one', 'Dùng bản này')) : cli.target ? tag('warn', tx('Points to another acp', 'Trỏ tới acp khác')) : tag('info', tx('Not set up', 'Chưa có'))),
      h('p', { class: 'muted', text: tx('Typing acp in the Terminal runs the acp of this app, so everything uses the same acp.', 'Gõ acp trong Terminal sẽ chạy đúng bản acp của ứng dụng này, để mọi nơi dùng chung một acp.') }),
      tech(h('p', { class: 'cmd muted', text: (cli.path || '~/.local/bin/acp') + (cli.target ? ' → ' + cli.target : '') })),
      cli.current ? null : h('div', { class: 'row' }, btn(tx('Use this acp in the Terminal', 'Dùng acp này trong Terminal'), () => openFix(tx('Use this acp in the Terminal', 'Dùng acp này trong Terminal'), { preview: 'setup.link-cli.preview', apply: 'setup.link-cli', args: {}, note: tx('acp in the Terminal will run the copy inside this app. Read carefully before applying.', 'Lệnh acp trong Terminal sẽ chạy bản trong ứng dụng này. Đọc kỹ rồi mới áp dụng.') }, 'confirm'))));
    // Only macOS reports the Command Line Tools; git needs them.
    const clt = d.clt;
    const cltCard = clt ? h('article', { class: 'card' },
      h('div', { class: 'row' }, h('h3', { text: tx('Apple\'s Command Line Tools', 'Command Line Tools của Apple') }), clt.installed ? tag('ok', tx('Installed', 'Đã cài')) : tag('warn', tx('Not installed', 'Chưa cài'))),
      h('p', { class: 'muted', text: tx('acp needs git, and on a Mac git comes with these Apple tools.', 'acp cần git, và git trên Mac đi kèm bộ công cụ này của Apple.') }),
      clt.installed ? null : h('div', { class: 'row' }, btn(tx('Install Command Line Tools', 'Cài Command Line Tools'), () => openFix(tx('Install Apple\'s Command Line Tools', 'Cài Command Line Tools của Apple'), { preview: 'setup.install-clt.preview', apply: 'setup.install-clt', args: {}, note: tx('Opens Apple\'s dialog to download and install the Command Line Tools. Read carefully before applying.', 'Mở hộp thoại của Apple để tải và cài Command Line Tools. Đọc kỹ rồi mới áp dụng.') }, 'confirm'), 'primary'))) : null;
    const homes = toArray(state.hooks && state.hooks.homes);
    const homeCard = h('article', { class: 'card' },
      h('h3', { text: tx('AI agents on this machine', 'Trợ lý AI trên máy') }),
      h('div', { class: 'list' }, homes.map((home) => h('div', {},
        h('div', { class: 'row' }, h('b', { text: home.label }), home.exists ? tag('ok', home.skills + tx(home.skills === 1 ? ' skill' : ' skills', ' skill')) : tag('info', tx('Not installed', 'Chưa cài'))),
        tech(h('span', { class: 'cmd muted', text: home.folder }))))));
    return [h('p', { class: 'lead' }, term('AgentKit'), tx(' installs ready-made skills and agents into each project through the ak tool. Here you see its version, channel and the AI agents on this machine.', ' cài bộ skill và agent dựng sẵn vào từng dự án qua công cụ ak. Ở đây bạn xem phiên bản, kênh và các trợ lý AI trên máy.')),
      moduleFindings('agentkit'), h('div', { class: 'grid' }, akCard, channelCard, cliCard, cltCard, homeCard)];
  }

  function hookState(s) {
    if (s === 'installed') return tag('ok', tx('Installed', 'Đã cài'));
    if (s === 'not installed') return tag('warn', tx('Not installed', 'Chưa cài'));
    if (s.startsWith('old Python hook')) return tag('warn', tx('Old Python version', 'Bản Python cũ'));
    if (s.startsWith('installed with another path')) return tag('warn', tx('Points to another acp', 'Trỏ tới acp khác'));
    if (s.startsWith('not found')) return tag('info', tx('No settings file', 'Chưa có tệp cài đặt'));
    if (s.startsWith('unreadable')) return tag('error', tx('Unreadable', 'Không đọc được'));
    if (s.includes('unexpected shape')) return tag('error', tx('Unexpected shape, left alone', 'Cấu trúc lạ, để nguyên'));
    return tag('info', s);
  }

  function hooksSection() {
    const inv = state.hooks || {};
    const acpTargets = toArray(dataOf(inv.acp).targets);
    const all = state.scan ? findings('hooks') : [];
    const marks = (file, event, command) => all.filter((f) => f.params && f.params.file === file &&
      (f.code === 'hook_duplicate' ? f.params.event === event && f.params.command === command
        : f.code === 'hook_target_missing' ? f.params.event === event && f.raw === command : false));
    const acpCard = h('article', { class: 'card' },
      h('h3', {}, tx('acp\'s worktree ', ''), term('hook'), tx('', ' tự gắn worktree của acp')),
      h('p', { class: 'muted', text: tx('When you start a session in a worktree, this hook links its skills.', 'Khi bạn mở một phiên mới trong worktree, hook này gắn skill cho nó.') }),
      h('div', { class: 'list' }, acpTargets.map((t) => h('div', {}, h('div', { class: 'row' }, h('b', { text: t.name }), hookState(t.state || '')), tech(h('span', { class: 'cmd muted', text: t.path }))))),
      h('div', { class: 'row' },
        btn(tx('Install hook', 'Cài hook'), () => openFix(tx('Install acp\'s hook', 'Cài hook của acp'), { preview: 'hooks.install.preview', apply: 'hooks.install', args: {} }, 'backup'), 'primary'),
        btn(tx('Remove hook', 'Gỡ hook'), () => openFix(tx('Remove acp\'s hook', 'Gỡ hook của acp'), { preview: 'hooks.uninstall.preview', apply: 'hooks.uninstall', args: {} }, 'backup'), 'quiet')));
    const settings = toArray(inv.settings).filter((s) => s.exists);
    const settingsCards = settings.map((s) => h('article', { class: 'card' },
      h('div', { class: 'row' }, h('h3', { text: s.name }), tag('info', toArray(s.hooks).length + tx(toArray(s.hooks).length === 1 ? ' hook' : ' hooks', ' hook'))),
      tech(h('p', { class: 'cmd muted', text: s.path })),
      toArray(s.hooks).length ? h('div', { class: 'list' }, s.hooks.map((hk) => {
        const m = marks(s.path, hk.event, hk.command);
        return h('div', {},
          h('div', { class: 'row' }, h('b', { text: hk.event }), hk.matcher ? h('span', { class: 'muted', text: hk.matcher }) : null,
            hk.kind === 'acp' ? tag('accent', 'acp') : hk.kind === 'legacy' ? tag('warn', tx('old Python acp', 'acp bản Python cũ')) : null,
            m.some((f) => f.code === 'hook_duplicate') ? tag('info', tx('Runs twice', 'Chạy hai lần')) : null,
            m.some((f) => f.code === 'hook_target_missing') ? tag('warn', tx('Missing file', 'Thiếu tệp')) : null),
          h('span', { class: 'cmd', text: hk.command }));
      })) : h('p', { class: 'muted', text: tx('No hooks.', 'Không có hook.') })));
    const missing = new Set(all.filter((f) => f.code === 'mcp_command_missing').map((f) => f.params.source + '\u0000' + f.params.server));
    const servers = toArray(inv.mcp);
    const mcpCard = h('article', { class: 'card' },
      h('h3', {}, tx('', 'Máy chủ '), term('MCP'), tx(' servers', '')),
      servers.length ? h('div', { class: 'list' }, servers.map((s) => h('div', {},
        h('div', { class: 'row' }, h('b', { text: s.name }), s.remote ? tag('info', tx('Remote', 'Từ xa')) : null,
          missing.has(s.source + '\u0000' + s.name) ? tag('warn', tx('Cannot run', 'Không chạy được')) : null),
        h('span', { class: 'muted', text: s.source }),
        s.remote ? null : h('span', { class: 'cmd', text: s.command })))) : h('p', { class: 'muted', text: tx('No MCP servers configured.', 'Chưa cấu hình máy chủ MCP nào.') }),
      h('p', { class: 'muted', text: tx('Only names and commands are shown; arguments, environment variables and URLs can hold secrets, so they are hidden.', 'Chỉ hiện tên và lệnh; tham số, biến môi trường và địa chỉ có thể chứa khoá bí mật nên không hiện.') }));
    const conn = dataOf(state.connect);
    const agents = toArray(conn.agents);
    const AGENT = { claude: 'Claude Code', codex: 'Codex' };
    const AGENT_STATE = {
      ok: ['ok', tx('Connected', 'Đã kết nối')], missing: ['info', tx('Not connected', 'Chưa kết nối')], stale: ['warn', tx('Needs update', 'Cần cập nhật')], 'not installed': ['info', tx('Not installed', 'Chưa cài')],
    };
    const connectCard = h('article', { class: 'card' },
      h('h3', { text: tx('Connect AI agents', 'Kết nối trợ lý AI') }),
      h('p', { class: 'muted' }, tx('Lets Claude Code and Codex use acp\'s ', 'Cho Claude Code và Codex dùng máy chủ '), term('MCP'), tx(' server to read the status and explain findings. The server only reads; it changes nothing on its own.', ' của acp để xem tình trạng và giải thích lỗi. Máy chủ này chỉ đọc, không tự thay đổi gì.')),
      state.connect && state.connect.error ? h('div', { class: 'notice error', text: state.connect.error }) : null,
      agents.length ? h('div', { class: 'list' }, agents.map((ag) => {
        const st = AGENT_STATE[ag.state] || ['info', ag.state];
        return h('div', {}, h('div', { class: 'row' }, h('b', { text: AGENT[ag.name] || ag.name }), tag(st[0], st[1])),
          tech(ag.cli ? h('span', { class: 'cmd muted', text: ag.cli }) : null));
      })) : null,
      agents.some((ag) => ag.state === 'missing' || ag.state === 'stale')
        ? h('div', { class: 'row' }, btn(tx('Connect', 'Kết nối'), () => openFix(tx('Connect AI agents to acp', 'Kết nối trợ lý AI với acp'), { preview: 'connect.preview', apply: 'connect.apply', args: {}, note: tx('Claude Code and Codex get the read-only acp MCP server. Read carefully before applying.', 'Claude Code và Codex sẽ có thêm máy chủ MCP acp, chỉ đọc. Đọc kỹ rồi mới áp dụng.') }, 'confirm'), 'primary'))
        : null);
    const g = previewLines(state.global);
    const globalCard = h('article', { class: 'card' },
      h('div', { class: 'row' }, h('h3', { text: tx('Account-wide skills', 'Skill dùng chung cho tài khoản') }), g.changes.length || g.issues.length ? tag('warn', tx('Out of sync', 'Chưa khớp')) : tag('ok', tx('In sync', 'Khớp'))),
      h('p', { class: 'muted', text: tx('Skills in global-skills.json are linked into each agent\'s home folder.', 'Skill trong global-skills.json được gắn vào thư mục home của từng trợ lý.') }),
      g.changes.length ? lineList(g.changes.slice(0, 8), '', '+') : null,
      g.issues.length ? lineList(g.issues.slice(0, 8), 'issues', '!') : null,
      h('div', { class: 'row' }, btn(tx('Apply', 'Áp dụng'), () => openFix(tx('Link account-wide skills', 'Gắn skill dùng chung'), { preview: 'global.preview', apply: 'global.apply', args: {} }, 'safe'))));
    return [h('p', { class: 'lead' }, tx('The ', ''), term('hook', tx('hooks', 'hook')), tx(', ', ', máy chủ '), term('MCP'), tx(' servers and shared settings of the AI agents on this machine.', ' và cài đặt dùng chung của các trợ lý AI trên máy.')),
      moduleFindings('hooks'), h('div', { class: 'grid' }, acpCard, connectCard, globalCard, mcpCard), h('h2', { text: tx('Settings files', 'Tệp cài đặt') }),
      settingsCards.length ? h('div', { class: 'grid' }, settingsCards) : h('div', { class: 'empty', text: tx('No settings files found.', 'Không tìm thấy tệp cài đặt nào.') })];
  }

  // ------------------------------------------------------------ frame

  function go(id) {
    state.section = id;
    store.set('acp.section', id);
    render();
    window.scrollTo(0, 0);
  }

  function setTheme(t) {
    if (t === 'auto') document.documentElement.removeAttribute('data-theme');
    else document.documentElement.setAttribute('data-theme', t);
    store.local('acp.theme', t);
  }

  function render() {
    const app = document.getElementById('app');
    const techBox = h('input', { type: 'checkbox' });
    techBox.checked = state.tech;
    techBox.addEventListener('change', () => { state.tech = techBox.checked; store.local('acp.tech', state.tech ? '1' : '0'); render(); });
    const theme = store.local('acp.theme') || 'auto';
    const themeBtn = btn({ auto: tx('Theme: auto', 'Giao diện: tự động'), light: tx('Theme: light', 'Giao diện: sáng'), dark: tx('Theme: dark', 'Giao diện: tối') }[theme], () => {
      setTheme({ auto: 'light', light: 'dark', dark: 'auto' }[theme]);
      render();
    }, 'quiet');
    const tabs = h('nav', { class: 'tabs', 'aria-label': tx('Sections', 'Mục') }, SECTIONS.map((s) => {
      const n = s.module && state.scan ? findings(s.module).filter((f) => f.severity !== 'info').length : 0;
      return h('button', { type: 'button', 'aria-current': state.section === s.id ? 'page' : null, onclick: () => go(s.id) },
        s.label, n ? h('span', { class: 'count', text: String(n) }) : null);
    }));
    const view = { overview, projects: projectsSection, agentkit: agentkitSection, hooks: hooksSection }[state.section] || overview;
    app.replaceChildren(h('div', { class: 'shell' },
      h('header', { class: 'top' },
        h('div', { class: 'brand' }, h('b', { text: 'acp' }), h('span', { class: 'muted', text: tx('skills for the AI agents on this machine', 'skill cho trợ lý AI trên máy này') })),
        h('div', { class: 'controls' }, h('label', { class: 'switch' }, techBox, tx('Show technical details', 'Hiện thông tin kỹ thuật')), themeBtn)),
      tabs,
      state.loadError ? h('div', { class: 'notice error', text: state.loadError }) : null,
      h('main', { class: 'stack' }, view())));
  }

  function renderSignIn() {
    closeSheet();
    const card = inApp
      ? h('div', { class: 'card signin' },
        h('h1', { text: tx('The session has ended', 'Phiên làm việc đã hết') }),
        h('p', { text: tx('Press the button below to start a new session.', 'Bấm nút dưới đây để mở một phiên mới.') }),
        h('div', { class: 'row' }, btn(tx('Sign in again', 'Đăng nhập lại'), restartApp, 'primary')))
      : h('div', { class: 'card signin' },
        h('h1', { text: tx('Open acp web again', 'Mở lại acp web') }),
        h('p', { text: tx('This session has ended or its sign-in link was used already. Run the command below in a terminal again and open the link it prints.', 'Phiên này đã hết hoặc liên kết đăng nhập đã được dùng. Chạy lại lệnh dưới đây trong terminal rồi mở liên kết nó in ra.') }),
        h('pre', { text: 'acp web' }));
    document.getElementById('app').replaceChildren(h('div', { class: 'shell' }, card));
  }

  async function boot() {
    const theme = store.local('acp.theme');
    if (theme && theme !== 'auto') setTheme(theme);
    const m = /code=([0-9a-f]+)/.exec(location.hash);
    if (m) {
      history.replaceState(null, '', location.pathname);
      const r = await api('/api/session', { method: 'POST', body: { code: m[1] } });
      if (r.status === 200) { token = r.data.token; store.set('acp.token', token); }
    }
    if (!token) { renderSignIn(); return; }
    document.getElementById('app').replaceChildren(h('div', { class: 'shell' }, h('p', { class: 'muted', text: tx('Loading…', 'Đang tải…') })));
    await Promise.all([load(), loadScan(), loadGlossary()]);
    if (token) render();
  }

  // A new `acp web` run opened in the same tab only changes the hash.
  window.addEventListener('hashchange', () => { if (/code=/.test(location.hash)) boot(); });
  boot();
})();
