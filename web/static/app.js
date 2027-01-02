/* Android 工具箱前端逻辑：纯原生 JS，无构建步骤 */
(() => {
  'use strict';

  // ---------- 基础工具 ----------
  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

  const esc = (s) =>
    String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

  const fmtBytes = (n) => {
    n = Number(n) || 0;
    if (n < 1024) return n + ' B';
    const units = ['KB', 'MB', 'GB', 'TB'];
    let i = -1;
    do { n /= 1024; i++; } while (n >= 1024 && i < units.length - 1);
    return n.toFixed(n >= 10 ? 1 : 2) + ' ' + units[i];
  };

  const fmtTime = (ts, ms) => {
    if (!ts) return '—';
    const d = new Date(ms ? ts : ts * 1000);
    if (Number.isNaN(d.getTime())) return '—';
    const pad = (x) => String(x).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  };

  // 毫秒 → 0:12 / 1:02:03（视频时长/进度用）
  // 时间点（HH:MM:SS），注意 fmtClock 只用于“时长”
  const clockOf = (v) => {
    const t = v instanceof Date ? v : new Date(v);
    if (isNaN(t.getTime())) return '--:--';
    const pad = (x) => String(x).padStart(2, '0');
    return `${pad(t.getHours())}:${pad(t.getMinutes())}:${pad(t.getSeconds())}`;
  };

  const fmtClock = (ms) => {
    const total = Math.round((Number(ms) || 0) / 1000);
    if (total <= 0) return '--:--';
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const sec = total % 60;
    const pad = (x) => String(x).padStart(2, '0');
    return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${m}:${pad(sec)}`;
  };

  const head = (addr) => (addr || '?').replace(/[^0-9A-Za-z\u4e00-\u9fa5]/g, '').slice(0, 2) || '?';

  const extOf = (name) => {
    const m = String(name || '').match(/\.([A-Za-z0-9]+)$/);
    return m ? m[1].toLowerCase() : '';
  };

  const debounce = (fn, wait = 320) => {
    let t;
    return (...args) => { clearTimeout(t); t = setTimeout(() => fn(...args), wait); };
  };

  async function api(path, opts = {}) {
    const res = await fetch(path, opts);
    const ct = res.headers.get('content-type') || '';
    let data;
    if (ct.includes('application/json')) data = await res.json().catch(() => ({}));
    else data = await res.text();
    if (!res.ok) throw new Error((data && data.error) || (typeof data === 'string' && data) || res.statusText);
    return data;
  }

  const postJSON = (path, body) =>
    api(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) });

  /** 读取 NDJSON 流式响应，逐条回调 */
  async function streamNDJSON(url, opts, onEvent, signal) {
    const res = await fetch(url, { ...opts, signal });
    if (!res.ok) {
      const text = await res.text();
      let msg = text;
      try { msg = JSON.parse(text).error || text; } catch (_) {}
      throw new Error(msg || res.statusText);
    }
    const reader = res.body.getReader();
    const dec = new TextDecoder();
    let buf = '';
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let idx;
      while ((idx = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, idx).trim();
        buf = buf.slice(idx + 1);
        if (!line) continue;
        try { onEvent(JSON.parse(line)); } catch (_) { /* 忽略半行 */ }
      }
    }
    if (buf.trim()) {
      try { onEvent(JSON.parse(buf.trim())); } catch (_) {}
    }
  }

  // ---------- toast ----------
  function toast(msg, kind = '') {
    const el = document.createElement('div');
    el.className = 'toast ' + kind;
    el.textContent = msg;
    $('#toastWrap').appendChild(el);
    setTimeout(() => {
      el.style.transition = 'opacity .25s, transform .25s';
      el.style.opacity = '0';
      el.style.transform = 'translateY(6px)';
      setTimeout(() => el.remove(), 260);
    }, 2600);
  }

  // ---------- 进度弹窗 ----------
  const Modal = (() => {
    const mask = $('#modal');
    let controller = null;

    function reset(title) {
      mask.classList.remove('info-mode');
      $('#modalTitle').textContent = title || '处理中';
      $('#modalLog').textContent = '';
      $('#modalResult').innerHTML = '';
      $('#modalFoot').innerHTML = '';
      $('#modalBar').style.width = '0%';
      $('#modalProgressText').textContent = '';
      mask.classList.remove('hidden');
    }
    function hide() {
      mask.classList.add('hidden');
      if (controller) { controller.abort(); controller = null; }
    }
    function log(msg) {
      const pre = $('#modalLog');
      pre.textContent += msg + '\n';
      pre.scrollTop = pre.scrollHeight;
    }
    function progress(done, total) {
      const pct = total > 0 ? Math.min(100, (done / total) * 100) : 0;
      $('#modalBar').style.width = pct.toFixed(1) + '%';
      $('#modalProgressText').textContent = total > 0 ? `${done} / ${total}（${pct.toFixed(0)}%）` : `${done}`;
    }
    function result(html) { $('#modalResult').innerHTML = html; }
    function addButton(label, cls, onClick) {
      const b = document.createElement('button');
      b.className = 'btn ' + (cls || 'ghost');
      b.textContent = label;
      b.onclick = onClick;
      $('#modalFoot').appendChild(b);
      return b;
    }
    $('#modalClose').onclick = hide;
    mask.addEventListener('click', (e) => { if (e.target === mask) hide(); });

    return {
      reset, hide, log, progress, result, addButton,
      setController(c) { controller = c; },
      open(title) { reset(title); },
      openInfo(title, html) {
        reset(title);
        mask.classList.add('info-mode');
        $('#modalResult').innerHTML = html;
      },
    };
  })();

  // ---------- 全局状态 ----------
  const state = {
    adb: null,
    devices: [],
    current: '',
    dataDir: '',
    loaded: {},
    sms: { box: 'all', q: '', offset: 0, total: 0, items: [] },
    calls: { filter: 'all', q: '', offset: 0, total: 0, filtered: 0, items: [], stats: null },
    photos: { bucket: '', offset: 0, total: 0, allTotal: 0, items: [], selected: new Set(), retry: 0, force: false, loading: false, info: new Map() },
    videos: { bucket: '', offset: 0, total: 0, allTotal: 0, items: [], buckets: [], retry: 0, force: false, loading: false, bytes: 0, durationSum: 0, playIndex: -1, selected: new Set() },
    files: { path: '/sdcard', entries: [], selected: new Set() },
    apps: { filter: 'third', q: '', selected: new Set() },
    logs: {
      buffer: 'main',
      level: 'I',
      tag: '',
      q: '',
      running: false,
      entries: [],
      max: 3000,
      buffers: [],
      ctl: null,
      shown: 0,
    },
    cast: { running: false, frames: 0, t0: 0, timer: null },
    perf: { timer: 0, data: null },
    storage: { path: '/sdcard', parent: '', total: 0, items: [] },
    notif: { timer: 0, items: [], filter: 'all', q: '' },
    traffic: { data: null, sort: 'total' },
    screenRec: { running: false, timer: 0, limit: 180, last: null },
    sync: null,
  };

  // 录制状态：rendered 是已渲染的行数，用于向服务端要增量
  const rec = { rendered: 0, total: 0, steps: 0, recording: false, timer: 0, replaying: false };

  // ---------- 设备状态 ----------
  function renderDevices() {
    const sel = $('#deviceSelect');
    const list = state.devices.filter((d) => d.state === 'device' || d.state === 'unauthorized' || d.state === 'offline');
    const prev = sel.value;
    sel.innerHTML = '';
    if (!list.length) {
      const o = document.createElement('option');
      o.textContent = '未检测到设备';
      o.value = '';
      sel.appendChild(o);
    } else {
      list.forEach((d) => {
        const o = document.createElement('option');
        o.value = d.serial;
        const model = d.model && d.model !== 'unknown' ? d.model.replace(/_/g, ' ') : d.serial.slice(0, 18);
        o.textContent = `${model} · ${d.serial.slice(0, 26)}${d.state === 'device' ? '' : '（' + d.state + '）'}`;
        sel.appendChild(o);
      });
    }
    if (state.current && list.some((d) => d.serial === state.current)) sel.value = state.current;
    else if (prev) sel.value = prev;

    const dot = $('#devDot');
    const online = list.filter((d) => d.state === 'device').length;
    dot.className = 'dot ' + (online ? '' : list.length ? 'warn' : 'err');
  }

  function renderAdbStatus() {
    const el = $('#adbStatus');
    const a = state.adb || {};
    if (!a.available) {
      el.innerHTML = '<span class="dot err"></span><span>adb 未就绪</span>';
      return;
    }
    const online = state.devices.filter((d) => d.state === 'device').length;
    el.innerHTML = `<span class="dot ${online ? '' : 'warn'}"></span><span>${online ? online + ' 台设备在线' : '无在线设备'} · adb 就绪</span>`;
  }

  function renderBanner() {
    const b = $('#banner');
    const a = state.adb || {};
    let msg = '';
    let kind = '';
    if (!a.available) {
      msg = a.error || 'adb 不可用，请安装 Android platform-tools 后重启本程序。';
    } else if (!state.devices.length) {
      msg = '未检测到设备：请用数据线连接手机，打开「开发者选项 → USB 调试」，并在手机上确认授权弹窗。';
      kind = 'info';
    } else if (!state.current) {
      msg = '检测到多台设备或设备未授权，请在左上角选择要操作的设备。';
      kind = 'info';
    }
    b.hidden = !msg;
    b.className = 'banner ' + kind;
    b.textContent = msg;
  }

  async function loadState() {
    try {
      const st = await api('/api/state');
      state.adb = st.adb;
      state.devices = st.devices || [];
      state.current = st.current || '';
      state.dataDir = st.dataDir || '';
      $('#dataDir').textContent = state.dataDir ? '数据目录：' + state.dataDir : '';
      renderDevices();
      renderAdbStatus();
      renderBanner();
    } catch (e) {
      toast('读取设备状态失败：' + e.message, 'err');
    }
  }

  // ---------- 视图切换 ----------
  const loaders = {
    overview: loadOverview,
    sms: loadSms,
    calls: loadCalls,
    photos: loadPhotos,
    videos: loadVideos,
    files: loadFiles,
    apps: loadApps,
    logs: loadLogs,
    cast: loadCast,
    perf: loadPerf,
    storage: () => loadStorage(state.storage.path),
    notif: loadNotifs,
    traffic: loadTraffic,
  };

  function switchView(name) {
    const prev = $('.view.active');
    $$('.nav-item').forEach((b) => b.classList.toggle('active', b.dataset.view === name));
    $$('.view').forEach((v) => v.classList.toggle('active', v.id === 'view-' + name));
    if (prev && prev.id === 'view-cast' && name !== 'cast') {
      stopCast(true); // 离开投屏页释放连接
      recStopPoll();
      loadRecFiles();
    }
    if (prev && prev.id === 'view-logs' && name !== 'logs') pauseLogStream(true); // 离开日志页停止拉日志
    if (name !== 'perf') stopPerfTimer(); // 离开性能页就别再轮询了
    if (name !== 'notif') stopNotifTimer();
    if (name === 'perf' && state.loaded.perf) startPerfTimer();
    if (name === 'notif' && state.loaded.notif) startNotifTimer();
    if (name === 'logs' && state.loaded.logs && !state.logs.running && state.current) startLogStream(); // 回到日志页继续
    if (name !== 'photos') document.body.classList.remove('has-selbar'); // 离开照片页收掉底部选择栏的偏移
    if (name === 'photos' && state.loaded.photos) {
      updatePhotoSelected(); // 回到照片页按现有选择恢复
      photoAutoFill(); // 之前一屏没填满的话继续补
    }
    if (name === 'videos' && state.loaded.videos) videoAutoFill();
    if (name !== 'videos' && state.videos.playIndex >= 0) closeVideo(); // 离开视频页停掉播放
    if (!state.loaded[name]) {
      state.loaded[name] = true;
      loaders[name]();
    }
  }

  $('#nav').addEventListener('click', (e) => {
    const btn = e.target.closest('.nav-item');
    if (btn) switchView(btn.dataset.view);
  });

  // ---------- 概览 ----------
  async function loadOverview() {
    const cards = $('#overviewCards');
    if (!state.current) {
      cards.innerHTML = '<div class="card"><div class="card-label">设备</div><div class="card-value">未连接</div><div class="card-sub">连接手机并开启 USB 调试后刷新</div></div>';
      $('#propList').innerHTML = '<p class="empty">暂无设备</p>';
      return;
    }
    cards.innerHTML = '<div class="card skeleton" style="grid-column: span 2"></div><div class="card skeleton"></div><div class="card skeleton"></div>';
    try {
      const info = await api('/api/device/info');
      renderOverview(info);
    } catch (e) {
      cards.innerHTML = `<div class="card" style="grid-column: span 2"><div class="card-label">读取失败</div><div class="card-sub">${esc(e.message)}</div></div>`;
      toast('读取系统信息失败：' + e.message, 'err');
    }
    loadSyncState().catch(() => {});
  }

  function renderOverview(info) {
    const p = info.propMap || {};
    const brand = p['ro.product.brand'] || '';
    const model = p['ro.product.marketname'] || p['ro.product.model'] || '';
    // 品牌名常常已经包含在机型里（Xiaomi / Xiaomi 14 Ultra），避免重复拼接
    const title = !brand || model.toLowerCase().startsWith(brand.toLowerCase()) ? model : `${brand} ${model}`;
    const android = p['ro.build.version.release'] || '?';
    const sdk = p['ro.build.version.sdk'] || '';
    const b = info.battery || {};
    const mem = info.memory || {};
    const storage = (info.storage || []).find((s) => s.mount.includes('/data')) || (info.storage || [])[0] || {};
    const storageLabel = (storage.mount || '').replace(/^\/data\/user\/0$/, '内部存储 /data');
    const memUsedPct = mem.totalKb ? Math.round((mem.usedKb / mem.totalKb) * 100) : 0;

    const cards = [
      {
        label: '设备',
        value: title.trim() || info.serial,
        sub: `Android ${android}（API ${sdk}）· 序列号 ${esc(info.serial)}`,
        wide: true,
      },
      {
        label: '电池',
        value: `${b.level || 0}%`,
        sub: `${esc(b.statusText || '—')} · ${b.temperature ? (b.temperature / 10).toFixed(1) + '°C' : '—'} · ${b.voltage ? b.voltage + ' mV' : '—'}`,
      },
      {
        label: '存储占用',
        value: storage.totalKb ? `${fmtBytes(storage.usedKb * 1024)} / ${fmtBytes(storage.totalKb * 1024)}` : '—',
        sub: storage.mount ? `${esc(storageLabel)} · 已用 ${storage.usePercent || 0}%` : '',
        bar: storage.usePercent || 0,
      },
      {
        label: '内存',
        value: `${fmtBytes(mem.usedKb * 1024)} / ${fmtBytes(mem.totalKb * 1024)}`,
        sub: `可用 ${fmtBytes(mem.availableKb * 1024)} · 已用 ${memUsedPct}%`,
        bar: memUsedPct,
      },
      {
        label: '屏幕',
        value: esc(info.screen && info.screen.size ? info.screen.size : '—'),
        sub: `密度 ${esc((info.screen && info.screen.density) || '—')}`,
      },
      {
        label: '运行状态',
        value: esc(info.uptime || '—'),
        sub: `${info.cpuCores || 0} 核 · ${esc(info.cpu || '—')}`,
      },
      {
        label: '数据总量',
        value: `${info.smsCount || 0} 条短信`,
        sub: `${info.photoCount || 0} 个照片文件已索引`,
      },
    ];

    $('#overviewCards').innerHTML = cards
      .map(
        (c) => `
      <div class="card" ${c.wide ? 'style="grid-column: span 2"' : ''}>
        <div class="card-label">${c.label}</div>
        <div class="card-value">${c.value}</div>
        ${c.sub ? `<div class="card-sub">${c.sub}</div>` : ''}
        ${c.bar != null ? `<div class="pbar" style="margin-top:10px"><div class="pbar-inner" style="width:${c.bar}%"></div></div>` : ''}
      </div>`
      )
      .join('');

    const props = info.props || [];
    $('#propCount').textContent = `${props.length} 项`;
    $('#propList').innerHTML = props.length
      ? `<dl>${props.map((kv) => `<div class="prop-row"><dt>${esc(kv.key)}</dt><dd>${esc(kv.value)}</dd></div>`).join('')}</dl>`
      : '<p class="empty">未读取到系统属性</p>';

    if (info.smsCount) setBadge('badgeSms', info.smsCount);
    if (info.photoCount) setBadge('badgePhotos', info.photoCount);
  }

  function setBadge(id, n) {
    const el = $('#' + id);
    if (!el) return;
    el.hidden = !n;
    el.textContent = n > 999 ? '999+' : n;
  }

  async function takeScreenshot() {
    if (!state.current) return toast('请先连接设备', 'err');
    const wrap = $('#shotWrap');
    wrap.innerHTML = '<p class="empty">截屏中…</p>';
    const img = new Image();
    img.src = '/api/device/screenshot?t=' + Date.now();
    img.onload = () => {
      wrap.innerHTML = '';
      wrap.appendChild(img);
      $('#shotTime').textContent = new Date().toLocaleTimeString('zh-CN', { hour12: false });
    };
    img.onerror = () => {
      wrap.innerHTML = '<p class="empty">截屏失败，请确认设备已授权</p>';
    };
  }

  // ---------- 短信 ----------
  async function loadSms(reset = true) {
    if (!state.current) {
      $('#smsList').innerHTML = '<p class="empty">请先连接设备</p>';
      return;
    }
    if (reset) {
      state.sms.offset = 0;
      state.sms.items = [];
      $('#smsList').innerHTML = '<p class="empty">读取短信中…</p>';
    }
    const { box, q, offset } = state.sms;
    const params = new URLSearchParams({ box, q, offset: String(offset), limit: '100' });
    try {
      const data = await api('/api/sms/list?' + params);
      state.sms.total = data.total;
      state.sms.items = reset ? data.items : state.sms.items.concat(data.items);
      state.sms.offset = state.sms.items.length;
      $('#smsSummary').textContent = `共 ${data.total} 条 · 未读 ${data.unread} 条${data.filtered !== data.total ? ` · 匹配 ${data.filtered} 条` : ''}`;
      setBadge('badgeSms', data.total);
      renderSms();
    } catch (e) {
      $('#smsList').innerHTML = `<p class="empty">读取失败：${esc(e.message)}</p>`;
    }
  }

  function renderSms() {
    const items = state.sms.items;
    if (!items.length) {
      $('#smsList').innerHTML = `<p class="empty">${state.sms.q ? '没有匹配的短信' : '这台设备上没有读到短信（部分系统需要 root 权限）'}</p>`;
      $('#smsMore').hidden = true;
      return;
    }
    $('#smsList').innerHTML = items
      .map((m) => {
        const tag = m.type === 1 ? `<span class="tag in">接收</span>` : m.type === 2 ? `<span class="tag out">发送</span>` : `<span class="tag">${esc(m.typeText)}</span>`;
        const unread = !m.read && m.type === 1 ? '<span class="tag unread">未读</span>' : '';
        return `
        <div class="sms-item" data-id="${m.id}" title="点击查看短信详情">
          <div class="sms-avatar">${esc(head(m.address))}</div>
          <div class="sms-main">
            <div class="sms-head">
              <span class="sms-addr">${esc(m.address)}</span>
              ${tag}${unread}
              <span class="sms-time">${fmtTime(m.date, true)}</span>
              <button class="btn sm danger sms-del" data-del="${m.id}">删除</button>
            </div>
            <div class="sms-body">${esc(m.body)}</div>
          </div>
        </div>`;
      })
      .join('');
    $('#smsMore').hidden = state.sms.items.length >= state.sms.total;
  }

  // 短信详情弹窗（字段来自 provider 全部列）
  async function showSmsDetail(id) {
    if (!state.current) return toast('请先连接设备', 'err');
    Modal.openInfo('短信详情', '<p class="empty">读取短信详情…</p>');
    Modal.addButton('关闭', 'ghost', Modal.hide);
    let d;
    try {
      d = await api('/api/sms/detail?id=' + id);
    } catch (err) {
      $('#modalResult').innerHTML = `<p class="empty">读取失败：${esc(err.message)}</p>`;
      return;
    }
    const m = d.message || {};
    const tag = m.type === 1 ? '<span class="tag in">接收</span>' : m.type === 2 ? '<span class="tag out">发送</span>' : `<span class="tag">${esc(m.typeText || '')}</span>`;
    const unread = m.read ? '' : '<span class="tag unread">未读</span>';
    const rows = (d.fields || []).filter((f) => f.key !== 'body');
    const extra = d.extra || [];
    const secHtml = (title, list) =>
      list.length
        ? `<div class="info-sec"><h4>${esc(title)}</h4>${list
            .map((f) => `<div class="info-row"><div class="info-k">${esc(f.label)}</div><div class="info-v">${esc(f.value)}</div></div>`)
            .join('')}</div>`
        : '';
    $('#modalResult').innerHTML = `
      <div class="sms-detail-head">
        <span class="sms-addr mono">${esc(m.address || '未知号码')}</span>
        ${tag}${unread}
        <span class="sms-time">${fmtTime(m.date, true)}</span>
      </div>
      <div class="sms-detail-body">${esc(m.body || '(无内容)')}</div>
      ${secHtml('短信字段', rows)}
      ${secHtml('其他字段', extra)}`;
    Modal.addButton('删除这条短信', 'danger', () => deleteSms([id], { fromModal: true }));
  }

  // 删除短信（单条或批量）
  async function deleteSms(ids, opts = {}) {
    if (!ids.length) return;
    const tip = ids.length === 1 ? '确认删除这条短信？删除后无法恢复。' : `确认删除选中的 ${ids.length} 条短信？删除后无法恢复。`;
    if (!confirm(tip)) return;
    try {
      const res = await postJSON('/api/sms/delete', { ids });
      const ok = (res.removed || []).length;
      const bad = res.failed || [];
      if (ok) toast(`已删除 ${ok} 条短信`, 'ok');
      if (bad.length) toast(`有 ${bad.length} 条删除失败：${bad[0].error}`, 'err');
      if (!ok && !bad.length) toast('没有删除任何短信', 'err');
      if (opts.fromModal && ok) Modal.hide();
      state.sms.items = state.sms.items.filter((m) => !(res.removed || []).includes(m.id));
      if (ok) loadSms(true);
    } catch (err) {
      toast('删除失败：' + err.message, 'err');
    }
  }

  // ---------- 通话记录 ----------
  function fmtDuration(sec) {
    const n = Number(sec) || 0;
    if (n <= 0) return '未接通';
    if (n < 60) return n + ' 秒';
    const m = Math.floor(n / 60);
    const s = n % 60;
    if (m < 60) return s ? `${m} 分 ${s} 秒` : `${m} 分`;
    return `${Math.floor(m / 60)} 小时 ${m % 60} 分`;
  }

  async function loadCalls(reset = true) {
    if (!state.current) {
      $('#callBody').innerHTML = '<tr><td colspan="4" class="empty">请先连接设备</td></tr>';
      return;
    }
    if (reset) {
      state.calls.offset = 0;
      state.calls.items = [];
      $('#callBody').innerHTML = '<tr><td colspan="4" class="empty">读取通话记录中…（通话记录较多时需要几秒）</td></tr>';
    }
    const { filter, q, offset } = state.calls;
    const params = new URLSearchParams({ filter, q, offset: String(offset), limit: '100' });
    try {
      const data = await api('/api/calls/list?' + params);
      state.calls.total = data.total;
      state.calls.filtered = data.filtered;
      state.calls.stats = data.stats || null;
      state.calls.items = reset ? data.items : state.calls.items.concat(data.items);
      state.calls.offset = state.calls.items.length;
      const st = data.stats || {};
      $('#callSummary').textContent =
        `共 ${data.total} 条 · 呼入 ${st.incoming || 0} · 呼出 ${st.outgoing || 0} · 未接 ${st.missed || 0} · 累计通话 ${st.talkText || '0 秒'}` +
        (data.filtered !== data.total ? ` · 当前匹配 ${data.filtered} 条` : '');
      renderCalls();
    } catch (e) {
      $('#callBody').innerHTML = `<tr><td colspan="4" class="empty">读取失败：${esc(e.message)}</td></tr>`;
    }
  }

  function renderCalls() {
    const items = state.calls.items;
    if (!items.length) {
      $('#callBody').innerHTML = `<tr><td colspan="4" class="empty">${state.calls.q || state.calls.filter !== 'all' ? '没有匹配的通话记录' : '这台设备上没有读到通话记录（部分系统需要通话记录权限）'}</td></tr>`;
      $('#callMore').hidden = true;
      return;
    }
    $('#callBody').innerHTML = items
      .map((c) => {
        const cls = c.type === 1 ? 'in' : c.type === 2 ? 'out' : '';
        const missed = c.missedCount > 1 ? `<span class="tag">×${c.missedCount}</span>` : '';
        const sub = [c.name, c.location, c.sim].filter(Boolean).map(esc).join(' · ');
        return `
        <tr class="call-row" data-call="${c.id}" title="点击查看通话详情">
          <td>
            <div class="call-num mono">${esc(c.number)}</div>
            ${sub ? `<div class="call-sub">${sub}</div>` : ''}
          </td>
          <td><span class="tag ${cls}">${esc(c.typeText)}</span>${missed}</td>
          <td class="muted">${fmtDuration(c.duration)}</td>
          <td class="muted">${fmtTime(c.date, true)}</td>
        </tr>`;
      })
      .join('');
    $('#callMore').hidden = state.calls.items.length >= state.calls.filtered;
  }

  async function showCallDetail(id) {
    if (!state.current) return toast('请先连接设备', 'err');
    Modal.openInfo('通话详情', '<p class="empty">读取通话记录…</p>');
    Modal.addButton('关闭', 'ghost', Modal.hide);
    let d;
    try {
      d = await api('/api/calls/detail?id=' + id);
    } catch (err) {
      $('#modalResult').innerHTML = `<p class="empty">读取失败：${esc(err.message)}</p>`;
      return;
    }
    const num = (d.fields || []).find((f) => f.key === 'number');
    const secHtml = (title, list) =>
      list.length
        ? `<div class="info-sec"><h4>${esc(title)}</h4>${list
            .map((f) => `<div class="info-row"><div class="info-k">${esc(f.label)}</div><div class="info-v">${esc(f.value)}</div></div>`)
            .join('')}</div>`
        : '';
    $('#modalResult').innerHTML = `
      <div class="sms-detail-head"><span class="sms-addr mono">${esc(num ? num.value : '')}</span></div>
      ${secHtml('通话字段', d.fields || [])}
      ${secHtml('其他字段', d.extra || [])}`;
  }

  // ---------- 照片 ----------
  async function loadPhotos(reset = true) {
    if (!state.current) {
      $('#photoGrid').innerHTML = '<p class="empty">请先连接设备</p>';
      // 页面刚打开时设备状态可能还没取回来，稍后再试一次
      setTimeout(() => { if (state.current) loadPhotos(true); }, 900);
      return;
    }
    if (!reset) {
      // 滚动触底会连续触发，正在拉或已经到底就不再发请求
      if (state.photos.loading || !photoHasMore()) return;
    }
    if (reset) {
      state.photos.offset = 0;
      state.photos.items = [];
      state.photos.selected.clear();
      state.photos.retry = 0;
      $('#photoGrid').innerHTML = '<p class="empty">正在扫描手机相册…</p>';
    }
    const params = new URLSearchParams({
      offset: String(state.photos.offset),
      limit: '60',
      bucket: state.photos.bucket,
    });
    if (reset && state.photos.force) {
      params.set('refresh', '1');
      state.photos.force = false;
    }
    const from = reset ? 0 : state.photos.items.length;
    state.photos.loading = true;
    setPhotoMore();
    try {
      const data = await api('/api/media/photos?' + params);
      if (data.scanning) {
        $('#photoSummary').textContent = '正在扫描手机相册（文件较多时需要十几秒）…';
        if (state.photos.retry++ < 20) {
          setTimeout(() => loadPhotos(false), 2000);
        }
        return;
      }
      state.photos.total = data.total;
      state.photos.allTotal = data.allTotal;
      state.photos.items = reset ? data.items : state.photos.items.concat(data.items);
      state.photos.offset = state.photos.items.length;
      $('#photoSummary').textContent = `共 ${data.allTotal} 张照片 · 当前筛选 ${data.total} 张`;
      setBadge('badgePhotos', data.allTotal);

      state.photos.buckets = data.buckets || [];
      renderBucketSelect();

      if (reset) renderPhotos();
      else appendPhotos(from);
    } catch (e) {
      if (reset) $('#photoGrid').innerHTML = `<p class="empty">读取照片失败：${esc(e.message)}</p>`;
      else $('#photoSummary').textContent = `加载更多失败：${e.message}（滚到底部可重试）`;
    } finally {
      state.photos.loading = false;
      setPhotoMore();
      photoAutoFill();
    }
  }

  // 还有没有下一页
  function photoHasMore() {
    return state.photos.items.length > 0 && state.photos.items.length < state.photos.total;
  }

  // 底部"加载更多"提示：加载中显示进度文案，加载完隐藏
  function setPhotoMore() {
    const box = $('#photoMore');
    const btn = $('#btnPhotoMore');
    const busy = state.photos.loading;
    box.hidden = !(busy || photoHasMore());
    box.classList.toggle('busy', busy);
    btn.textContent = busy ? '正在加载更多…' : '加载更多';
    btn.disabled = busy;
  }

  // 滚到接近底部（或列表还没填满一屏）时自动拉下一页
  function photoAutoFill(near = 500) {
    if (state.photos.loading || !photoHasMore()) return;
    if (!$('#view-photos').classList.contains('active')) return;
    const box = $('.views');
    if (box.scrollHeight - box.scrollTop - box.clientHeight < near) loadPhotos(false);
  }

  function photoCard(it, i) {
    const selected = state.photos.selected.has(it.path);
    return `
        <div class="photo ${selected ? 'selected' : ''}" data-index="${i}">
          <img loading="lazy" draggable="false" src="/api/media/thumb?path=${encodeURIComponent(it.path)}&w=320&v=${it.mtime}"
               alt="${esc(it.name)}" onerror="this.parentElement.classList.add('broken');this.remove()" />
          <input type="checkbox" class="pick" ${selected ? 'checked' : ''} />
          <div class="ph-meta">${esc(it.name)} · ${fmtBytes(it.size)}</div>
        </div>`;
  }

  // 追加下一页，不重排已渲染的卡片（缩略图不会闪）
  function appendPhotos(from) {
    const items = state.photos.items;
    if (!$('#photoGrid').querySelector('.photo')) {
      renderPhotos();
      return;
    }
    $('#photoGrid').insertAdjacentHTML(
      'beforeend',
      items.slice(from).map((it, k) => photoCard(it, from + k)).join('')
    );
    updatePhotoSelected();
  }

  function renderBucketSelect() {
    const sel = $('#photoBucket');
    const cur = state.photos.bucket;
    sel.innerHTML = `<option value="">全部相册（${state.photos.allTotal}）</option>` +
      state.photos.buckets
        .map((b) => `<option value="${esc(b.name)}">${esc(b.name)}（${b.count}）</option>`)
        .join('');
    sel.value = cur;
  }

  function renderPhotos() {
    const items = state.photos.items;
    if (!items.length) {
      $('#photoGrid').innerHTML = '<p class="empty">没有找到照片</p>';
      $('#photoMore').hidden = true;
      return;
    }
    $('#photoGrid').innerHTML = items.map((it, i) => photoCard(it, i)).join('');
    setPhotoMore();
    updatePhotoSelected();
  }

  function updatePhotoSelected() {
    const n = state.photos.selected.size;
    $('#photoSelected').textContent = n ? `已选择 ${n} 张` : '未选择（默认拉取全部）';
    $('#btnPhotoPull').textContent = n ? `拉取 ${n} 张到电脑` : '拉取全部到电脑';
    // 有选中就弹出底部操作栏（框选、勾选、全选都走这里）
    $('#photoSelCount').textContent = `已选 ${n} 张`;
    $('#photoSelBar').classList.toggle('hidden', n === 0);
    syncSelBar();
  }

  // 底部操作栏会顶起 toast 和"加载更多"，两个页面共用同一个 body 标记
  function syncSelBar() {
    const on = state.photos.selected.size > 0 || state.videos.selected.size > 0;
    document.body.classList.toggle('has-selbar', on);
  }

  // 清空当前选择，并把卡片上的勾一并撤掉
  function clearPhotoSelection() {
    state.photos.selected.clear();
    $$('.photo').forEach((card) => {
      card.classList.remove('selected');
      const cb = $('.pick', card);
      if (cb) cb.checked = false;
    });
    $('#photoSelectAll').checked = false;
    updatePhotoSelected();
  }

  $('#photoGrid').addEventListener('click', (e) => {
    if (Date.now() < MARQ.suppressUntil) return;
    const card = e.target.closest('.photo');
    if (!card) return;
    const idx = Number(card.dataset.index);
    if (e.target.classList.contains('pick')) {
      selectPhoto(idx, e.target.checked);
      e.stopPropagation();
      return;
    }
    openLightbox(idx);
  });

  function selectPhoto(idx, on) {
    const it = state.photos.items[idx];
    if (!it) return;
    if (on) state.photos.selected.add(it.path);
    else state.photos.selected.delete(it.path);
    const card = $$('.photo')[idx];
    if (card) card.classList.toggle('selected', on);
    updatePhotoSelected();
  }

  $('#photoSelectAll').addEventListener('change', (e) => {
    state.photos.items.forEach((it, i) => {
      if (e.target.checked) state.photos.selected.add(it.path);
      else state.photos.selected.delete(it.path);
      const card = $$('.photo')[i];
      if (card) {
        card.classList.toggle('selected', e.target.checked);
        const cb = $('.pick', card);
        if (cb) cb.checked = e.target.checked;
      }
    });
    updatePhotoSelected();
  });

  // ---------- 鼠标框选（照片页和视频页共用一套） ----------
  // surface 描述"当前页面的网格、卡片类名和选中集合"，框选逻辑只认 surface
  function surfaceOf(view) {
    if (view === 'videos') return { name: 'videos', grid: $('#videoGrid'), card: '.video-card' };
    return { name: 'photos', grid: $('#photoGrid'), card: '.photo' };
  }
  function activeSurface() {
    return surfaceOf($('#view-videos').classList.contains('active') ? 'videos' : 'photos');
  }
  function surfaceItems(sf) {
    return sf.name === 'videos' ? state.videos.items : state.photos.items;
  }
  function surfaceSet(sf) {
    return sf.name === 'videos' ? state.videos.selected : state.photos.selected;
  }
  function surfaceCards(sf) {
    return Array.from(sf.grid.querySelectorAll(sf.card));
  }
  function surfaceUpdate(sf) {
    if (sf.name === 'videos') updateVideoSelected();
    else updatePhotoSelected();
  }
  function surfaceRender(sf) {
    if (sf.name === 'videos') renderVideos();
    else renderPhotos();
  }
  function surfaceSelectAll(sf, on) {
    const cb = sf.name === 'videos' ? $('#videoSelectAll') : $('#photoSelectAll');
    if (cb) cb.checked = on;
  }

  const MARQ = {
    active: false, moved: false, additive: false,
    x0: 0, y0: 0, lastX: 0, lastY: 0,
    scroll0: 0, vy: 0, raf: 0, suppressUntil: 0, el: null,
    base: new Set(), prev: new Set(), fromCard: false, surf: null,
  };

  function marqOverlay() {
    if (!MARQ.el) {
      MARQ.el = document.createElement('div');
      MARQ.el.className = 'marquee';
      document.body.appendChild(MARQ.el);
    }
    return MARQ.el;
  }

  function marqRect() {
    const scroller = $('.views');
    const dy = scroller ? scroller.scrollTop - MARQ.scroll0 : 0;
    const ax = MARQ.x0;
    const ay = MARQ.y0 - dy;
    return {
      left: Math.min(ax, MARQ.lastX),
      right: Math.max(ax, MARQ.lastX),
      top: Math.min(ay, MARQ.lastY),
      bottom: Math.max(ay, MARQ.lastY),
    };
  }

  // 实时预览：命中框或已在起始选择集里的卡片都显示为选中
  function marqPaint() {
    const rect = marqRect();
    const el = marqOverlay();
    el.style.display = 'block';
    el.style.left = `${rect.left}px`;
    el.style.top = `${rect.top}px`;
    el.style.width = `${Math.max(0, rect.right - rect.left)}px`;
    el.style.height = `${Math.max(0, rect.bottom - rect.top)}px`;

    const sf = MARQ.surf;
    if (!sf) return;
    const items = surfaceItems(sf);
    surfaceCards(sf).forEach((card) => {
      const r = card.getBoundingClientRect();
      const hit = r.right >= rect.left && r.left <= rect.right && r.bottom >= rect.top && r.top <= rect.bottom;
      const it = items[Number(card.dataset.index)];
      const on = hit || !!(it && MARQ.base.has(it.path));
      card.classList.toggle('selected', on);
      const cb = card.querySelector('.pick');
      if (cb) cb.checked = on;
    });
  }

  function marqStop() {
    document.removeEventListener('mousemove', marqMove, true);
    document.removeEventListener('mouseup', marqEnd, true);
    document.removeEventListener('keydown', marqKey, true);
    if (MARQ.raf) cancelAnimationFrame(MARQ.raf);
    MARQ.raf = 0;
    MARQ.vy = 0;
    MARQ.active = false;
    MARQ.moved = false;
    if (MARQ.surf) MARQ.surf.grid.classList.remove('dragging');
    if (MARQ.el) MARQ.el.style.display = 'none';
  }

  function marqMove(e) {
    if (!MARQ.active) return;
    MARQ.lastX = e.clientX;
    MARQ.lastY = e.clientY;
    if (!MARQ.moved && Math.hypot(e.clientX - MARQ.x0, e.clientY - MARQ.y0) > 4) {
      MARQ.moved = true;
      if (MARQ.surf) MARQ.surf.grid.classList.add('dragging');
      if (!MARQ.additive && MARQ.surf && surfaceSet(MARQ.surf).size) {
        surfaceSet(MARQ.surf).clear();
        surfaceUpdate(MARQ.surf);
      }
      marqPaint();
    }
    if (!MARQ.moved) return;
    e.preventDefault();

    const sc = $('.views');
    MARQ.vy = 0;
    if (sc) {
      const r = sc.getBoundingClientRect();
      const edge = 48;
      if (e.clientY < r.top + edge) MARQ.vy = -Math.ceil(((r.top + edge - e.clientY) / edge) * 22);
      else if (e.clientY > r.bottom - edge) MARQ.vy = Math.ceil(((e.clientY - (r.bottom - edge)) / edge) * 22);
    }
    marqPaint();
  }

  function marqTick() {
    if (!MARQ.active) return;
    const sc = $('.views');
    if (MARQ.moved && MARQ.vy && sc) {
      const before = sc.scrollTop;
      sc.scrollTop = before + MARQ.vy;
      if (sc.scrollTop !== before) marqPaint();
    }
    MARQ.raf = requestAnimationFrame(marqTick);
  }

  function marqEnd() {
    if (!MARQ.active) return;
    const moved = MARQ.moved;
    const fromCard = MARQ.fromCard;
    const additive = MARQ.additive;
    const sf = MARQ.surf;
    marqStop();
    if (!sf) return;

    if (!moved) {
      // 空白处单击：清掉当前页面的选择
      if (!fromCard && !additive && surfaceSet(sf).size) {
        surfaceSet(sf).clear();
        surfaceCards(sf).forEach((card) => {
          card.classList.remove('selected');
          const cb = card.querySelector('.pick');
          if (cb) cb.checked = false;
        });
        surfaceUpdate(sf);
        surfaceSelectAll(sf, false);
      }
      return;
    }

    surfaceCards(sf).forEach((card) => {
      const it = surfaceItems(sf)[Number(card.dataset.index)];
      if (!it) return;
      if (card.classList.contains('selected')) surfaceSet(sf).add(it.path);
      else surfaceSet(sf).delete(it.path);
    });
    surfaceUpdate(sf);
    const items = surfaceItems(sf);
    surfaceSelectAll(sf, items.length > 0 && items.every((it) => surfaceSet(sf).has(it.path)));
    MARQ.suppressUntil = Date.now() + 150;
  }

  function marqKey(e) {
    if (e.key !== 'Escape' || !MARQ.active) return;
    e.stopPropagation();
    const prev = MARQ.prev;
    const sf = MARQ.surf;
    marqStop();
    if (!sf) return;
    const restored = new Set(prev);
    if (sf.name === 'videos') state.videos.selected = restored;
    else state.photos.selected = restored;
    surfaceRender(sf);
  }

  function marqStart(e) {
    if (e.button !== 0) return;
    const sf = activeSurface();
    if (!surfaceItems(sf).length) return;
    if (!sf.grid) return;
    if ($('#view-photos').classList.contains('active') === false && $('#view-videos').classList.contains('active') === false) return;
    if (e.target.closest('.view-head, .toolbar, .load-more, button, select, a, input, label')) return;
    if (window.matchMedia && window.matchMedia('(hover: none)').matches) return; // 触屏保持滚动

    const scroller = $('.views');
    MARQ.surf = sf;
    MARQ.active = true;
    MARQ.moved = false;
    MARQ.additive = e.shiftKey || e.ctrlKey || e.metaKey;
    MARQ.x0 = e.clientX;
    MARQ.y0 = e.clientY;
    MARQ.lastX = e.clientX;
    MARQ.lastY = e.clientY;
    MARQ.scroll0 = scroller ? scroller.scrollTop : 0;
    MARQ.vy = 0;
    MARQ.prev = new Set(surfaceSet(sf));
    MARQ.base = MARQ.additive ? new Set(surfaceSet(sf)) : new Set();
    MARQ.fromCard = !!e.target.closest(sf.card);
    document.addEventListener('mousemove', marqMove, true);
    document.addEventListener('mouseup', marqEnd, true);
    document.addEventListener('keydown', marqKey, true);
    MARQ.raf = requestAnimationFrame(marqTick);
    e.preventDefault();
  }

  $('.views').addEventListener('mousedown', marqStart);
  $('#photoGrid').addEventListener('dragstart', (e) => e.preventDefault());
  $('#videoGrid').addEventListener('dragstart', (e) => e.preventDefault());

  // ---------- 删除（照片 / 视频共用）：和拉取一样有进度条，中途可停 ----------
  async function runDelete(url, title, unit, paths, after) {
    const total = paths.length;
    Modal.open(title);
    Modal.log(`准备从手机删除 ${total} ${unit}（不可恢复）`);
    const ctrl = new AbortController();
    Modal.setController(ctrl);
    Modal.addButton('停止', 'ghost', () => Modal.hide());

    const count = (ev) => {
      const removed = (ev.removed || []).length;
      const failed = (ev.failed || []).length;
      Modal.progress(removed + failed, ev.total || total);
      const parts = [`已删除 ${removed} ${unit}`];
      if (failed) parts.push(`失败 ${failed} ${unit}`);
      Modal.result(
        `<div class="${failed ? '' : 'ok'}">${parts.join('，')}</div>` +
          (failed ? `<span class="path">${esc(ev.failed[0].path)}：${esc(ev.failed[0].error)}</span>` : '')
      );
    };

    try {
      const res = await streamNDJSON(
        url + (url.includes('?') ? '&' : '?') + 'stream=1',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ paths }),
          signal: ctrl.signal,
        },
        (ev) => {
          if (ev.type === 'log') Modal.log(ev.message);
          else if (ev.type === 'progress') {
            Modal.progress(ev.done, ev.total);
            if (ev.message) $('#modalProgressText').textContent += ` · ${ev.message}`;
          } else if (ev.type === 'done') {
            count(ev.result);
            after(ev.result.removed || [], ev.result.failed || []);
          } else if (ev.type === 'error') {
            Modal.log('错误：' + ev.message);
          }
        },
        ctrl.signal
      );
      return res;
    } catch (e) {
      if (e.name !== 'AbortError') {
        Modal.log('已中断或失败：' + e.message);
        toast('删除失败：' + e.message, 'err');
      }
    }
  }

  // ---------- 删除照片 ----------
  async function deletePhotos(paths) {
    if (!paths.length) return toast('请先选择要删除的照片', 'err');
    return runDelete('/api/media/delete', paths.length > 1 ? `删除 ${paths.length} 张照片` : '删除照片', '张', paths, (removed, failed) => {
      if (removed.length) applyPhotoDeleted(removed);
      if (failed.length) {
        toast(`已删除 ${removed.length} 张，${failed.length} 张失败：${failed[0].error}`, 'err');
      } else if (removed.length) {
        toast(`已从手机删除 ${removed.length} 张照片`, 'ok');
      }
    });
  }

  function applyPhotoDeleted(paths) {
    const gone = new Set(paths);
    const bucketHits = new Map();
    state.photos.items.forEach((it) => {
      if (gone.has(it.path)) bucketHits.set(it.Bucket || it.bucket, (bucketHits.get(it.Bucket || it.bucket) || 0) + 1);
    });
    paths.forEach((p) => {
      state.photos.selected.delete(p);
      state.photos.info.forEach((_, k) => { if (k.startsWith(p + '|')) state.photos.info.delete(k); });
    });
    state.photos.items = state.photos.items.filter((it) => !gone.has(it.path));
    const n = paths.length;
    state.photos.total = Math.max(0, state.photos.total - n);
    state.photos.allTotal = Math.max(0, state.photos.allTotal - n);
    state.photos.offset = state.photos.items.length;
    setBadge('badgePhotos', state.photos.allTotal);
    $('#photoSummary').textContent = `共 ${state.photos.allTotal} 张照片 · 当前筛选 ${state.photos.total} 张`;
    state.photos.buckets = (state.photos.buckets || []).map((b) => {
      const hit = bucketHits.get(b.name) || 0;
      return hit ? { ...b, count: Math.max(0, b.count - hit) } : b;
    });
    renderBucketSelect();
    $('#photoSelectAll').checked = false;
    renderPhotos();

    if ($('#lightbox').classList.contains('hidden')) return;
    if (!state.photos.items.length) return closeLightbox();
    if (LB.index >= state.photos.items.length) LB.index = state.photos.items.length - 1;
    paintLightbox();
  }

  function deleteSelectedPhotos() {
    if (!state.current) return toast('请先连接设备', 'err');
    const paths = Array.from(state.photos.selected);
    if (!paths.length) return toast('请先勾选要删除的照片', 'err');
    if (!confirm(`确认从手机删除选中的 ${paths.length} 张照片？\n删除后不可恢复。`)) return;
    deletePhotos(paths);
  }

  $('#btnPhotoDelete').addEventListener('click', deleteSelectedPhotos);

  // 底部操作栏：下载 / 删除 / 取消
  $('#btnSelDownload').addEventListener('click', () => {
    if (!state.photos.selected.size) return toast('请先选择照片', 'err');
    pullPhotos();
  });
  $('#btnSelDelete').addEventListener('click', deleteSelectedPhotos);
  $('#btnSelCancel').addEventListener('click', clearPhotoSelection);

  async function pullPhotos() {
    if (!state.current) return toast('请先连接设备', 'err');
    const paths = Array.from(state.photos.selected);
    const all = paths.length === 0;
    const total = all ? state.photos.total : paths.length;
    if (!total) return toast('没有可拉取的照片', 'err');

    Modal.open(all ? '拉取全部照片' : '拉取所选照片');
    Modal.log(`准备拉取 ${total} 张照片（保持原有相册目录结构）`);
    const ctrl = new AbortController();
    Modal.setController(ctrl);
    Modal.addButton('停止', 'ghost', () => Modal.hide());
    let finalDir = '';
    try {
      await streamNDJSON(
        '/api/media/pull',
        { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths, all, bucket: state.photos.bucket }), signal: ctrl.signal },
        (ev) => {
          if (ev.type === 'log') Modal.log(ev.message);
          else if (ev.type === 'progress') Modal.progress(ev.done, ev.total);
          else if (ev.type === 'done') {
            finalDir = ev.result.dir;
            Modal.progress(ev.result.total, ev.result.total);
            Modal.result(
              `<div class="ok">拉取完成：成功 ${ev.result.done} 个${ev.result.failed ? `，失败 ${ev.result.failed} 个` : ''}</div>
               <span class="path">${esc(ev.result.dir)}</span>`
            );
            Modal.addButton('打开目录', 'primary', () => revealDir(finalDir));
          } else if (ev.type === 'error') Modal.log('错误：' + ev.message);
        },
        ctrl.signal
      );
      toast('照片拉取完成', 'ok');
    } catch (e) {
      if (e.name !== 'AbortError') {
        Modal.log('已中断或失败：' + e.message);
        toast('拉取失败：' + e.message, 'err');
      }
    }
  }

  async function revealDir(dir) {
    try {
      await postJSON('/api/system/reveal', { path: dir });
    } catch (e) {
      toast('打开目录失败：' + e.message, 'err');
    }
  }

  // ---------- 大图预览：自适应窗口 + 缩放 + 拖拽 ----------
  // 图片本身按"适应窗口"等比显示（永不超过窗口），缩放通过 transform 完成，
  // 放大后超出的部分由视口裁剪，可按住拖拽查看。scale=1 表示 100% 适应尺寸。
  const LB = { index: 0, scale: 1, tx: 0, ty: 0, min: 1, max: 8 };

  const lbStage = () => $('#lbStage');
  const lbImg = () => $('#lbImg');

  // 预取过的图片：命中浏览器 HTTP 缓存（原图接口带 max-age），切图基本是瞬时的
  const lbPrefetched = new Set();
  // 已经解码过、切回去不用转圈的图
  const lbLoaded = new Set();

  function lbLoading(on, text) {
    const box = $('#lbLoading');
    if (!box) return;
    box.hidden = !on;
    if (on) {
      $('#lbLoadingText').textContent = text || '加载中…';
      $('#lbError').hidden = true;
    }
    const img = lbImg();
    img.classList.toggle('loading', on);
    if (on) img.classList.remove('ready');
  }

  function lbFail(msg) {
    lbLoading(false);
    const img = lbImg();
    img.classList.remove('loading', 'ready');
    $('#lbErrorText').textContent = msg || '图片加载失败';
    $('#lbError').hidden = false;
  }

  function lbPrefetch(idx) {
    const it = state.photos.items[idx];
    if (!it) return;
    const url = '/api/media/raw?path=' + encodeURIComponent(it.path);
    if (lbPrefetched.has(url)) return;
    lbPrefetched.add(url);
    const im = new Image();
    im.decoding = 'async';
    im.onload = () => lbLoaded.add(url);
    im.src = url;
  }

  function openLightbox(idx) {
    LB.index = idx;
    paintLightbox();
    $('#lightbox').classList.remove('hidden');
    lbReset(true);
  }

  function paintLightbox() {
    const it = state.photos.items[LB.index];
    if (!it) return closeLightbox();
    const img = lbImg();
    const url = '/api/media/raw?path=' + encodeURIComponent(it.path);
    // 先更新文字和加载态，点一下立刻有反馈，不用等图片下载完
    $('#lbName').textContent = `${it.name} · ${fmtBytes(it.size)} · ${fmtTime(it.mtime)}（${LB.index + 1}/${state.photos.items.length}）`;
    $('#lbDownload').href = url + '&download=1';
    lbReset(true);
    const known = lbLoaded.has(url); // 刚看过/预取完的图直接出，不闪转圈
    if (known) {
      lbLoading(false);
      img.classList.add('ready');
    } else {
      lbLoading(true, `加载中…（${LB.index + 1}/${state.photos.items.length}）`);
    }
    img.dataset.want = url;
    img.src = url;
    if (isInfoOpen()) loadPhotoInfo();
  }

  function closeLightbox() {
    $('#lightbox').classList.add('hidden');
    $('#lbName').textContent = '';
    lbReset(true);
    lbLoading(false);
    $('#lbError').hidden = true;
    const img = lbImg();
    img.classList.remove('loading', 'ready');
    img.dataset.want = '';
    img.src = '';
  }

  /** 把平移量限制在"图片边缘不脱离视口"的范围内：scale=1 时恒为 0 */
  function lbClamp() {
    const st = lbStage(), img = lbImg();
    if (!st || !img || !img.clientWidth || !img.clientHeight) return;
    const mx = Math.max(0, (img.clientWidth * LB.scale - st.clientWidth) / 2);
    const my = Math.max(0, (img.clientHeight * LB.scale - st.clientHeight) / 2);
    LB.tx = Math.min(mx, Math.max(-mx, LB.tx));
    LB.ty = Math.min(my, Math.max(-my, LB.ty));
  }

  function lbApply(instant) {
    const img = lbImg();
    img.style.transition = instant ? 'none' : '';
    img.style.transform = `translate(${LB.tx.toFixed(2)}px, ${LB.ty.toFixed(2)}px) scale(${LB.scale})`;
    $('#lbZoomReset').textContent = Math.round(LB.scale * 100) + '%';
  }

  /** 以 (cx, cy)（相对视口中心的像素偏移）为锚点缩放到 next */
  function lbZoomTo(next, cx = 0, cy = 0, instant = true) {
    next = Math.min(LB.max, Math.max(LB.min, next));
    if (Math.abs(next - LB.scale) < 1e-4) return;
    const k = next / LB.scale;
    LB.tx = cx - (cx - LB.tx) * k;
    LB.ty = cy - (cy - LB.ty) * k;
    LB.scale = next;
    if (next <= LB.min + 1e-4) { LB.tx = 0; LB.ty = 0; }
    lbClamp();
    lbApply(instant);
  }

  function lbReset(instant = true) {
    LB.scale = 1; LB.tx = 0; LB.ty = 0;
    lbApply(instant);
  }

  $('#lbClose').onclick = closeLightbox;
  $('#lbPrev').onclick = () => { if (LB.index > 0) { LB.index--; paintLightbox(); } };
  $('#lbNext').onclick = () => { if (LB.index < state.photos.items.length - 1) { LB.index++; paintLightbox(); } };
  $('#lbZoomIn').onclick = () => lbZoomTo(LB.scale * 1.4, 0, 0, false);
  $('#lbZoomOut').onclick = () => lbZoomTo(LB.scale / 1.4, 0, 0, false);
  $('#lbZoomReset').onclick = () => lbReset(false);

  // 图片加载完成后尺寸才可用，重新对齐一次；同时预热左右两张
  lbImg().addEventListener('load', () => {
    const img = lbImg();
    // 快速连点切图时，旧图的 load 可能晚到，丢掉过期的
    if (img.dataset.want && img.getAttribute('src') !== img.dataset.want) return;
    if ($('#lightbox').classList.contains('hidden')) return;
    lbLoading(false);
    img.classList.add('ready');
    lbLoaded.add(img.dataset.want);
    lbClamp();
    lbApply(true);
    lbPrefetch(LB.index + 1);
    lbPrefetch(LB.index - 1);
  });
  lbImg().addEventListener('error', () => {
    const img = lbImg();
    if (img.getAttribute('src') !== img.dataset.want) return; // 取消过或已被新图覆盖
    if ($('#lightbox').classList.contains('hidden')) return;
    lbFail('图片读不出来（可能已被删除，或设备已断开）');
  });
  $('#lbRetry').onclick = () => {
    const it = state.photos.items[LB.index];
    if (!it) return;
    const url = '/api/media/raw?path=' + encodeURIComponent(it.path) + '&t=' + Date.now();
    lbLoading(true, '重试中…');
    lbImg().dataset.want = url;
    lbImg().src = url;
  };

  // 滚轮缩放（锚点跟随光标）
  lbStage().addEventListener('wheel', (e) => {
    if ($('#lightbox').classList.contains('hidden')) return;
    e.preventDefault();
    const st = lbStage();
    const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? st.clientHeight : 1;
    const factor = Math.exp(-e.deltaY * unit * 0.0016);
    const r = st.getBoundingClientRect();
    lbZoomTo(LB.scale * factor, e.clientX - r.left - r.width / 2, e.clientY - r.top - r.height / 2, true);
  }, { passive: false });

  // 拖拽移动 + 双指捏合缩放（Pointer Events，兼容鼠标/触控）
  const lbPointers = new Map();
  let lbDrag = null;
  let lbPinch = null;

  function lbPinchInfo() {
    const pts = Array.from(lbPointers.values());
    const st = lbStage();
    const r = st.getBoundingClientRect();
    const a = pts[0], b = pts[1];
    return {
      dist: Math.hypot(a.x - b.x, a.y - b.y),
      cx: (a.x + b.x) / 2 - r.left - r.width / 2,
      cy: (a.y + b.y) / 2 - r.top - r.height / 2,
    };
  }

  lbStage().addEventListener('pointerdown', (e) => {
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    try { lbStage().setPointerCapture(e.pointerId); } catch (_) { /* 某些环境不支持指针捕获 */ }
    lbPointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (lbPointers.size === 1) {
      lbDrag = { x: e.clientX, y: e.clientY, tx: LB.tx, ty: LB.ty };
      lbStage().classList.add('dragging');
    } else if (lbPointers.size === 2) {
      lbDrag = null;
      lbPinch = lbPinchInfo();
    }
  });

  lbStage().addEventListener('pointermove', (e) => {
    const p = lbPointers.get(e.pointerId);
    if (!p) return;
    p.x = e.clientX;
    p.y = e.clientY;
    if (lbPointers.size >= 2) {
      const info = lbPinchInfo();
      if (lbPinch && lbPinch.dist > 0 && info.dist > 0) {
        lbZoomTo(LB.scale * (info.dist / lbPinch.dist), info.cx, info.cy, true);
      }
      lbPinch = info;
      return;
    }
    if (!lbDrag) return;
    LB.tx = lbDrag.tx + (e.clientX - lbDrag.x);
    LB.ty = lbDrag.ty + (e.clientY - lbDrag.y);
    lbClamp();
    lbApply(true);
  });

  function lbPointerEnd(e) {
    if (!lbPointers.has(e.pointerId)) return;
    lbPointers.delete(e.pointerId);
    if (lbPointers.size < 2) lbPinch = null;
    if (lbPointers.size === 1) {
      const p = Array.from(lbPointers.values())[0];
      lbDrag = { x: p.x, y: p.y, tx: LB.tx, ty: LB.ty };
    } else if (lbPointers.size === 0) {
      lbDrag = null;
      lbStage().classList.remove('dragging');
    }
  }
  lbStage().addEventListener('pointerup', lbPointerEnd);
  lbStage().addEventListener('pointercancel', lbPointerEnd);

  // 双击：在 100% 与 250% 之间切换
  lbStage().addEventListener('dblclick', (e) => {
    e.preventDefault();
    if (LB.scale > 1.01) {
      lbReset(false);
    } else {
      const r = lbStage().getBoundingClientRect();
      lbZoomTo(2.5, e.clientX - r.left - r.width / 2, e.clientY - r.top - r.height / 2, false);
    }
  });

  window.addEventListener('resize', () => {
    if ($('#lightbox').classList.contains('hidden')) return;
    lbClamp();
    lbApply(true);
  });

  // ---------- 照片详情面板 ----------
  const isInfoOpen = () => !$('#lbInfo').classList.contains('hidden');

  function setInfoOpen(open) {
    $('#lightbox').classList.toggle('info-open', open);
    $('#lbInfo').classList.toggle('hidden', !open);
    $('#lbInfoBtn').classList.toggle('on', open);
    lbReset(true); // 视口宽度变化，图片重新适应
    if (open) loadPhotoInfo();
  }

  async function loadPhotoInfo() {
    const it = state.photos.items[LB.index];
    if (!it) return;
    const key = it.path + '|' + it.mtime;
    const cached = state.photos.info.get(key);
    if (cached) return renderPhotoInfo(cached);

    $('#lbInfoTitle').textContent = '照片信息';
    $('#lbInfoBody').innerHTML = '<p class="lb-info-loading">正在读取照片信息（文件属性 / EXIF / 定位）…</p>';
    try {
      const data = await api('/api/media/info?path=' + encodeURIComponent(it.path));
      if (state.photos.info.size > 60) state.photos.info.clear();
      state.photos.info.set(key, data);
      const cur = state.photos.items[LB.index];
      if (!isInfoOpen() || !cur || cur.path !== it.path) return; // 已切走或已关闭
      renderPhotoInfo(data);
    } catch (e) {
      $('#lbInfoBody').innerHTML = `<p class="empty">读取失败：${esc(e.message)}</p>`;
    }
  }

  function renderPhotoInfo(d) {
    const exifNote = d.exifOk ? `${d.tagCount} 项 EXIF` : '无 EXIF';
    $('#lbInfoTitle').textContent = `${d.name} · ${exifNote}`;

    const gps = d.gps
      ? `<div class="lb-gps">
           <div class="lb-gps-coord">${d.gps.latitude.toFixed(6)}, ${d.gps.longitude.toFixed(6)}</div>
           <div class="lb-gps-links">
             <a href="${esc(d.gps.amapUrl)}" target="_blank" rel="noopener">高德地图</a>
             <a href="${esc(d.gps.osmUrl)}" target="_blank" rel="noopener">OpenStreetMap</a>
             <a href="${esc(d.gps.googleUrl)}" target="_blank" rel="noopener">Google 地图</a>
           </div>
         </div>`
      : '';

    const sections = (d.sections || [])
      .map(
        (s) => `
        <section class="lb-sec">
          <h4>${esc(s.title)}</h4>
          ${s.rows
            .map((r) => `<div class="lb-row"><span class="lb-k">${esc(r.key)}</span><span class="lb-v">${esc(r.value)}</span></div>`)
            .join('')}
        </section>`
      )
      .join('');

    $('#lbInfoBody').innerHTML = gps + sections;
    $('#lbInfoBody').scrollTop = 0;
  }

  $('#lbInfoBtn').onclick = () => setInfoOpen(!isInfoOpen());
  $('#lbInfoClose').onclick = () => setInfoOpen(false);

  $('#lbDelete').onclick = () => {
    const it = state.photos.items[LB.index];
    if (!it) return;
    if (!confirm(`确认从手机删除这张照片？\n${it.name}\n删除后不可恢复。`)) return;
    deletePhotos([it.path]);
  };

  document.addEventListener('keydown', (e) => {
    if ($('#lightbox').classList.contains('hidden')) return;
    if (e.key === 'Escape') {
      if (isInfoOpen()) setInfoOpen(false);
      else closeLightbox();
      return;
    }
    if (e.key === 'ArrowLeft') { $('#lbPrev').click(); return; }
    if (e.key === 'ArrowRight') { $('#lbNext').click(); return; }
    if (e.key === 'i' || e.key === 'I') { setInfoOpen(!isInfoOpen()); return; }
    if (e.key === '+' || e.key === '=') { lbZoomTo(LB.scale * 1.4, 0, 0, false); e.preventDefault(); return; }
    if (e.key === '-' || e.key === '_') { lbZoomTo(LB.scale / 1.4, 0, 0, false); e.preventDefault(); return; }
    if (e.key === '0') { lbReset(false); }
  });

  // ---------- 视频 ----------
  async function loadVideos(reset = true) {
    if (!state.current) {
      $('#videoGrid').innerHTML = '<p class="empty">请先连接设备</p>';
      setTimeout(() => { if (state.current) loadVideos(true); }, 900);
      return;
    }
    if (!reset && (state.videos.loading || !videoHasMore())) return;
    if (reset) {
      state.videos.offset = 0;
      state.videos.items = [];
      state.videos.retry = 0;
      state.videos.playIndex = -1;
      $('#videoGrid').innerHTML = '<p class="empty">正在读取手机视频（查媒体库需要几秒）…</p>';
    }
    const params = new URLSearchParams({
      offset: String(state.videos.offset),
      limit: '40',
      bucket: state.videos.bucket,
    });
    if (reset && state.videos.force) {
      params.set('refresh', '1');
      state.videos.force = false;
    }
    const from = reset ? 0 : state.videos.items.length;
    state.videos.loading = true;
    setVideoMore();
    try {
      const data = await api('/api/media/videos?' + params);
      if (data.scanning) {
        $('#videoSummary').textContent = '正在读取手机视频…';
        if (state.videos.retry++ < 10) setTimeout(() => loadVideos(false), 2000);
        return;
      }
      state.videos.total = data.total;
      state.videos.allTotal = data.allTotal;
      state.videos.bytes = data.bytes || 0;
      state.videos.durationSum = data.durationSum || 0;
      state.videos.items = reset ? data.items : state.videos.items.concat(data.items);
      state.videos.offset = state.videos.items.length;
      const filter = state.videos.bucket ? ` · 当前筛选 ${data.total} 个` : '';
      $('#videoSummary').textContent =
        `共 ${data.allTotal} 个视频 · 合计 ${fmtBytes(state.videos.bytes)} · 总时长 ${fmtClock(state.videos.durationSum)}${filter}`;
      setBadge('badgeVideos', data.allTotal);

      state.videos.buckets = data.buckets || [];
      renderVideoBucket();

      if (reset) renderVideos();
      else appendVideos(from);
    } catch (e) {
      if (reset) $('#videoGrid').innerHTML = `<p class="empty">读取视频失败：${esc(e.message)}</p>`;
      else $('#videoSummary').textContent = `加载更多失败：${e.message}（滚到底部可重试）`;
    } finally {
      state.videos.loading = false;
      setVideoMore();
      videoAutoFill();
    }
  }

  function videoHasMore() {
    return state.videos.items.length > 0 && state.videos.items.length < state.videos.total;
  }

  function setVideoMore() {
    const box = $('#videoMore');
    const btn = $('#btnVideoMore');
    const busy = state.videos.loading;
    box.hidden = !(busy || videoHasMore());
    box.classList.toggle('busy', busy);
    btn.textContent = busy ? '正在加载更多…' : '加载更多';
    btn.disabled = busy;
  }

  function videoAutoFill(near = 500) {
    if (state.videos.loading || !videoHasMore()) return;
    if (!$('#view-videos').classList.contains('active')) return;
    const box = $('.views');
    if (box.scrollHeight - box.scrollTop - box.clientHeight < near) loadVideos(false);
  }

  function renderVideoBucket() {
    const sel = $('#videoBucket');
    const cur = state.videos.bucket;
    sel.innerHTML = `<option value="">全部目录（${state.videos.allTotal}）</option>` +
      state.videos.buckets.map((b) => `<option value="${esc(b.name)}">${esc(b.name)}（${b.count}）</option>`).join('');
    sel.value = cur;
  }

  // 视频封面地址：优先按媒体库 id 取系统缩略图，没有 id 时才回退到按路径抽帧
  function videoCoverUrl(it, width) {
    const q = [`w=${width || 480}`];
    if (it.id) q.push('id=' + it.id);
    if (it.path) q.push('path=' + encodeURIComponent(it.path));
    q.push('v=' + (it.mtime || 0));
    return '/api/media/video/cover?' + q.join('&');
  }

  function videoCard(it, i) {
    const res = it.width && it.height ? ` · ${it.width}×${it.height}` : '';
    return `
        <div class="video-card${state.videos.selected.has(it.path) ? ' selected' : ''}" data-index="${i}" title="${esc(it.path)}">
          <div class="vc-thumb loading">
            <img class="vc-cover" src="${videoCoverUrl(it, 480)}" alt="" loading="lazy" decoding="async" />
            <span class="vc-play"></span>
            <em class="vc-dur">${fmtClock(it.duration)}</em>
            <input type="checkbox" class="pick" ${state.videos.selected.has(it.path) ? 'checked' : ''} />
          </div>
          <div class="vc-body">
            <b class="vc-name">${esc(it.name)}</b>
            <span class="vc-meta">${fmtBytes(it.size)}${res} · ${esc(it.bucket)}</span>
          </div>
        </div>`;
  }

  function renderVideos() {
    const items = state.videos.items;
    if (!items.length) {
      $('#videoGrid').innerHTML = '<p class="empty">手机上没有找到视频</p>';
      setVideoMore();
      return;
    }
    $('#videoGrid').innerHTML = items.map((it, i) => videoCard(it, i)).join('');
    setVideoMore();
    updateVideoSelected();
  }

  function appendVideos(from) {
    if (!$('#videoGrid').querySelector('.video-card')) {
      renderVideos();
      return;
    }
    $('#videoGrid').insertAdjacentHTML(
      'beforeend',
      state.videos.items.slice(from).map((it, k) => videoCard(it, from + k)).join('')
    );
    updateVideoSelected();
  }

  function updateVideoSelected() {
    const n = state.videos.selected.size;
    $('#videoSelected').textContent = n ? `已选择 ${n} 个` : '未选择（默认拉取全部）';
    $('#btnVideoPull').textContent = n ? `拉取 ${n} 个到电脑` : '拉取到电脑';
    $('#videoSelCount').textContent = `已选 ${n} 个`;
    $('#videoSelBar').classList.toggle('hidden', n === 0);
    syncSelBar();
  }

  function videoCards() {
    return Array.from($('#videoGrid').querySelectorAll('.video-card'));
  }

  function selectVideo(idx, on) {
    const it = state.videos.items[idx];
    if (!it) return;
    if (on) state.videos.selected.add(it.path);
    else state.videos.selected.delete(it.path);
    const card = videoCards()[idx];
    if (card) {
      card.classList.toggle('selected', on);
      const cb = card.querySelector('.pick');
      if (cb) cb.checked = on;
    }
    updateVideoSelected();
  }

  function clearVideoSelection() {
    state.videos.selected.clear();
    videoCards().forEach((card) => {
      card.classList.remove('selected');
      const cb = card.querySelector('.pick');
      if (cb) cb.checked = false;
    });
    $('#videoSelectAll').checked = false;
    updateVideoSelected();
  }

  // 打开播放器：直接从手机流式播放，不等整个文件拉下来
  function openVideo(i) {
    const it = state.videos.items[i];
    if (!it) return;
    state.videos.playIndex = i;
    const url = '/api/media/video/stream?path=' + encodeURIComponent(it.path) + '&id=' + (it.id || 0);
    $('#videoTitle').textContent = it.name;
    $('#videoInfo').innerHTML = `
      <div class="video-info">
        <div><span>时长</span><b>${fmtClock(it.duration)}</b></div>
        <div><span>大小</span><b>${fmtBytes(it.size)}</b></div>
        <div><span>分辨率</span><b>${it.width ? it.width + '×' + it.height : '未知'}</b></div>
        <div><span>拍摄/修改</span><b>${fmtTime(it.mtime)}</b></div>
        <div><span>目录</span><b>${esc(it.bucket)}</b></div>
        <div class="wide"><span>路径</span><b class="path" title="${esc(it.path)}">${esc(it.path)}</b></div>
      </div>`;
    const v = $('#videoPlayer');
    // 用列表里已缓存过的 480 封面当 poster：浏览器直接命中缓存，点开就不再是黑屏
    v.poster = videoCoverUrl(it, 480);
    $('#videoError').hidden = true;
    $('#videoLoading').hidden = false;
    $('#videoLoadingText').textContent = '正在从手机读取…';
    $('#videoModal').classList.remove('hidden');
    v.src = url;
    v.play().catch(() => { /* 自动播放被拦时用户点一下即可 */ });
  }

  function closeVideo() {
    const v = $('#videoPlayer');
    v.pause();
    v.removeAttribute('src');
    v.removeAttribute('poster');
    v.load();
    $('#videoModal').classList.add('hidden');
    state.videos.playIndex = -1;
  }

  async function pullVideos(paths) {
    if (!state.current) return toast('请先连接设备', 'err');
    const all = !paths || paths.length === 0;
    const total = all ? state.videos.total : paths.length;
    if (!total) return toast('没有可拉取的视频', 'err');

    Modal.open(all ? '拉取全部视频' : '拉取视频');
    Modal.log(`准备拉取 ${total} 个视频（保持原有目录结构）`);
    const ctrl = new AbortController();
    Modal.setController(ctrl);
    Modal.addButton('停止', 'ghost', () => Modal.hide());
    let finalDir = '';
    try {
      await streamNDJSON(
        '/api/media/video/pull',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ paths: paths || [], all, bucket: state.videos.bucket }),
          signal: ctrl.signal,
        },
        (ev) => {
          if (ev.type === 'log') Modal.log(ev.message);
          else if (ev.type === 'progress') Modal.progress(ev.done, ev.total);
          else if (ev.type === 'done') {
            finalDir = ev.result.dir;
            Modal.progress(ev.result.total, ev.result.total);
            Modal.result(
              `<div class="ok">拉取完成：成功 ${ev.result.done} 个${ev.result.failed ? `，失败 ${ev.result.failed} 个` : ''}</div>
               <span class="path">${esc(ev.result.dir)}</span>`
            );
            Modal.addButton('打开目录', 'primary', () => revealDir(finalDir));
          } else if (ev.type === 'error') Modal.log('错误：' + ev.message);
        },
        ctrl.signal
      );
      toast('视频拉取完成', 'ok');
    } catch (e) {
      if (e.name !== 'AbortError') {
        Modal.log('已中断或失败：' + e.message);
        toast('拉取失败：' + e.message, 'err');
      }
    }
  }

  // ---------- 文件 ----------
  async function loadFiles(path) {
    if (!state.current) {
      $('#fileBody').innerHTML = '<tr><td colspan="5" class="empty">请先连接设备</td></tr>';
      return;
    }
    if (path) state.files.path = path;
    state.files.selected.clear();
    $('#fileSelectAll').checked = false;
    $('#fileBody').innerHTML = '<tr><td colspan="5" class="empty">读取中…</td></tr>';
    try {
      const data = await api('/api/fs/list?path=' + encodeURIComponent(state.files.path));
      state.files.path = data.path;
      state.files.entries = data.entries;
      renderCrumbs(data.path, data.parent);
      renderFileRows(data.entries);
      $('#fileSummary').textContent = `${data.entries.length} 项 · ${data.path}`;
    } catch (e) {
      state.files.entries = [];
      $('#fileBody').innerHTML = `<tr><td colspan="5" class="empty">读取失败：${esc(e.message)}</td></tr>`;
    }
  }

  function renderCrumbs(path, parent) {
    const parts = path.split('/').filter(Boolean);
    let acc = '';
    const html = ['<span class="crumb" data-path="/sdcard">根目录</span>'];
    parts.forEach((p, i) => {
      acc += '/' + p;
      const cur = acc;
      html.push('<span class="crumb-sep">/</span>');
      html.push(`<span class="crumb ${i === parts.length - 1 ? 'last' : ''}" data-path="${esc(cur)}">${esc(p)}</span>`);
    });
    $('#crumbs').innerHTML = html.join('');
  }

  $('#crumbs').addEventListener('click', (e) => {
    const c = e.target.closest('.crumb');
    if (c) loadFiles(c.dataset.path);
  });

  function fileIcon(entry) {
    if (entry.dir) return '<span class="file-icon dir">📁</span>';
    const ext = extOf(entry.name);
    if (['jpg', 'jpeg', 'png', 'gif', 'webp', 'heic'].includes(ext)) return '<span class="file-icon img">🖼</span>';
    if (ext === 'apk') return '<span class="file-icon apk">📦</span>';
    if (['mp4', 'mov', 'mkv', 'avi'].includes(ext)) return '<span class="file-icon">🎬</span>';
    if (['mp3', 'wav', 'flac', 'm4a'].includes(ext)) return '<span class="file-icon">🎵</span>';
    if (['zip', 'rar', '7z', 'tar', 'gz'].includes(ext)) return '<span class="file-icon">🗜</span>';
    if (['txt', 'log', 'md', 'json', 'xml', 'csv'].includes(ext)) return '<span class="file-icon">📄</span>';
    return '<span class="file-icon">📄</span>';
  }

  function renderFileRows(entries) {
    if (!entries.length) {
      $('#fileBody').innerHTML = '<tr><td colspan="5" class="empty">这个目录是空的</td></tr>';
      return;
    }
    $('#fileBody').innerHTML = entries
      .map(
        (f, i) => `
      <tr class="${f.dir ? 'row-dir' : ''}" data-index="${i}">
        <td><input type="checkbox" class="file-pick" ${state.files.selected.has(f.path) ? 'checked' : ''} /></td>
        <td>
          <div class="name-cell">
            ${fileIcon(f)}
            <span class="nm" title="${esc(f.path)}">${esc(f.name)}</span>
          </div>
        </td>
        <td class="muted">${f.dir ? '—' : fmtBytes(f.size)}</td>
        <td class="muted">${fmtTime(f.mtime)}</td>
        <td>
          <div class="row-actions">
            ${
              f.dir
                ? ''
                : `<a class="btn sm ghost" href="/api/fs/download?path=${encodeURIComponent(f.path)}">下载</a>`
            }
            <button class="btn sm danger" data-act="del" data-path="${esc(f.path)}">删除</button>
          </div>
        </td>
      </tr>`
      )
      .join('');
  }

  $('#fileBody').addEventListener('click', async (e) => {
    const del = e.target.closest('[data-act="del"]');
    if (del) {
      const p = del.dataset.path;
      if (!confirm(`确认删除手机上的\n${p}\n（不可恢复）`)) return;
      try {
        await postJSON('/api/fs/remove', { paths: [p] });
        toast('已删除', 'ok');
        loadFiles();
      } catch (err) {
        toast('删除失败：' + err.message, 'err');
      }
      return;
    }
    const pick = e.target.classList.contains('file-pick');
    const row = e.target.closest('tr');
    if (!row) return;
    const entry = state.files.entries[Number(row.dataset.index)];
    if (!entry) return;
    if (pick) {
      if (e.target.checked) state.files.selected.add(entry.path);
      else state.files.selected.delete(entry.path);
      return;
    }
    if (entry.dir) loadFiles(entry.path);
  });

  $('#fileSelectAll').addEventListener('change', (e) => {
    if (e.target.checked) state.files.entries.forEach((f) => state.files.selected.add(f.path));
    else state.files.selected.clear();
    $$('.file-pick').forEach((cb) => { cb.checked = e.target.checked; });
  });

  async function uploadFiles(files) {
    if (!state.current) return toast('请先连接设备', 'err');
    if (!files || !files.length) return;
    const dir = state.files.path;
    const form = new FormData();
    form.append('path', dir);
    Array.from(files).forEach((f) => form.append('files', f));

    Modal.open('推送文件到手机');
    Modal.log(`目标目录：${dir}`);
    Modal.log(`共 ${files.length} 个文件：` + Array.from(files).map((f) => f.name).join('、'));
    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/api/fs/upload');
    xhr.upload.onprogress = (ev) => { if (ev.lengthComputable) Modal.progress(ev.loaded, ev.total); };
    xhr.onload = () => {
      try {
        const data = JSON.parse(xhr.responseText);
        if (xhr.status >= 200 && xhr.status < 300) {
          Modal.result(`<div class="ok">推送完成</div>` + data.pushed.map((p) => `<span class="path">${esc(p)}</span>`).join(''));
          Modal.addButton('刷新列表', 'primary', () => { Modal.hide(); loadFiles(); });
          toast('文件已推送到手机', 'ok');
        } else {
          Modal.log('失败：' + (data.error || xhr.statusText));
          toast('推送失败：' + (data.error || xhr.statusText), 'err');
        }
      } catch (err) {
        Modal.log('失败：' + xhr.responseText);
      }
    };
    xhr.onerror = () => toast('网络错误，推送失败', 'err');
    xhr.send(form);
  }

  $('#btnUpload').onclick = () => $('#fileInput').click();
  $('#fileInput').onchange = (e) => {
    uploadFiles(e.target.files);
    e.target.value = '';
  };

  const drop = $('#fileDrop');
  ['dragenter', 'dragover'].forEach((ev) =>
    drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.add('dragover'); })
  );
  ['dragleave', 'drop'].forEach((ev) =>
    drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.remove('dragover'); })
  );
  drop.addEventListener('drop', (e) => {
    if (e.dataTransfer && e.dataTransfer.files.length) uploadFiles(e.dataTransfer.files);
  });

  async function pullSelectedFiles() {
    const paths = Array.from(state.files.selected);
    if (!paths.length) return toast('请先勾选要拉取的文件', 'err');
    Modal.open('拉取文件到电脑');
    const ctrl = new AbortController();
    Modal.setController(ctrl);
    Modal.addButton('停止', 'ghost', () => Modal.hide());
    try {
      await streamNDJSON(
        '/api/fs/pull',
        { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths }), signal: ctrl.signal },
        (ev) => {
          if (ev.type === 'log') Modal.log(ev.message);
          else if (ev.type === 'progress') Modal.progress(ev.done, ev.total);
          else if (ev.type === 'done') {
            Modal.result(
              `<div class="ok">拉取完成：成功 ${ev.result.done} 个${ev.result.failed ? `，失败 ${ev.result.failed} 个` : ''}</div>
               <span class="path">${esc(ev.result.dir)}</span>`
            );
            Modal.addButton('打开目录', 'primary', () => revealDir(ev.result.dir));
          } else if (ev.type === 'error') Modal.log('错误：' + ev.message);
        },
        ctrl.signal
      );
    } catch (e) {
      if (e.name !== 'AbortError') toast('拉取失败：' + e.message, 'err');
    }
  }

  async function mkdir() {
    const name = prompt('新建文件夹名称（在当前目录下）');
    if (!name) return;
    try {
      await postJSON('/api/fs/mkdir', { path: state.files.path + '/' + name });
      toast('已创建 ' + name, 'ok');
      loadFiles();
    } catch (e) {
      toast('创建失败：' + e.message, 'err');
    }
  }

  // ---------- 应用 ----------
  async function loadApps() {
    if (!state.current) {
      $('#appBody').innerHTML = '<tr><td colspan="5" class="empty">请先连接设备</td></tr>';
      return;
    }
    $('#appBody').innerHTML = '<tr><td colspan="5" class="empty">读取中…</td></tr>';
    const params = new URLSearchParams({ filter: state.apps.filter, q: state.apps.q });
    try {
      const data = await api('/api/apps?' + params);
      $('#appSummary').textContent = `${data.total} 个应用`;
      renderApps(data.items);
    } catch (e) {
      $('#appBody').innerHTML = `<tr><td colspan="5" class="empty">读取失败：${esc(e.message)}</td></tr>`;
    }
  }

  function renderApps(items) {
    if (!items.length) {
      $('#appBody').innerHTML = '<tr><td colspan="5" class="empty">没有匹配的应用</td></tr>';
      return;
    }
    $('#appBody').innerHTML = items
      .map(
        (a) => `
      <tr>
        <td><input type="checkbox" class="app-pick" data-pkg="${esc(a.package)}" ${state.apps.selected.has(a.package) ? 'checked' : ''} /></td>
        <td class="mono"><span class="app-link" data-detail="${esc(a.package)}" title="${esc(a.package)}">${esc(a.package)}</span></td>
        <td class="muted">${a.versionCode || '—'}</td>
        <td>${a.system ? '<span class="tag">系统</span>' : '<span class="tag in">第三方</span>'}</td>
        <td>
          <div class="row-actions">
            <button class="btn sm primary" data-launch="${esc(a.package)}">启动</button>
            <button class="btn sm ghost" data-detail="${esc(a.package)}">详情</button>
            <button class="btn sm danger" data-uninstall="${esc(a.package)}">卸载</button>
          </div>
        </td>
      </tr>`
      )
      .join('');
    updateAppSel();
  }

  // 启动应用
  async function launchApp(pkg, btn) {
    if (!state.current) return toast('请先连接设备', 'err');
    if (btn) btn.disabled = true;
    try {
      const res = await postJSON('/api/apps/launch', { package: pkg });
      toast('已在手机上启动 ' + pkg + (res.component ? ' · ' + res.component : ''), 'ok');
      return res;
    } catch (err) {
      toast('启动失败：' + err.message, 'err');
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  // 强行停止应用
  async function stopApp(pkg) {
    try {
      await postJSON('/api/apps/stop', { package: pkg });
      toast('已停止 ' + pkg, 'ok');
    } catch (err) {
      toast('停止失败：' + err.message, 'err');
    }
  }

  // 应用详情弹窗
  async function showAppDetail(pkg) {
    if (!state.current) return toast('请先连接设备', 'err');
    Modal.openInfo('应用详情', '<p class="empty">读取应用信息…</p>');
    Modal.addButton('关闭', 'ghost', Modal.hide);
    let d;
    try {
      d = await api('/api/apps/detail?package=' + encodeURIComponent(pkg));
    } catch (err) {
      $('#modalResult').innerHTML = `<p class="empty">读取失败：${esc(err.message)}</p>`;
      return;
    }
    const kind = d.system ? '系统应用' : '第三方应用';
    const secs = (d.sections || [])
      .map(
        (sec) => `
      <div class="info-sec">
        <h4>${esc(sec.title)}</h4>
        ${sec.rows
          .map((r) => `<div class="info-row"><div class="info-k">${esc(r.key)}</div><div class="info-v">${esc(r.value)}</div></div>`)
          .join('')}
      </div>`
      )
      .join('');
    $('#modalResult').innerHTML = `
      <div class="app-head"><span class="app-pkg mono">${esc(d.package)}</span><span class="tag ${d.system ? '' : 'in'}">${kind}</span></div>
      <div class="app-sub">${d.launcher ? '启动界面 ' + esc(d.launcher) : '未找到可启动界面（后台服务型应用）'}</div>
      ${secs}`;

    Modal.addButton('启动', 'primary', () => launchApp(d.package));
    Modal.addButton('强制停止', 'ghost', () => stopApp(d.package));
    if (d.apkPath) {
      Modal.addButton('导出 APK', 'ghost', () => {
        location.href = '/api/fs/download?path=' + encodeURIComponent(d.apkPath);
      });
    }
    Modal.addButton('卸载', 'danger', async () => {
      if (!confirm(`确认从手机卸载 ${d.package}？`)) return;
      try {
        await postJSON('/api/apps/uninstall', { package: d.package });
        toast('已卸载 ' + d.package, 'ok');
        Modal.hide();
        loadApps();
      } catch (err) {
        toast('卸载失败：' + err.message, 'err');
      }
    });
  }

  $('#appBody').addEventListener('click', async (e) => {
    const pick = e.target.closest('.app-pick');
    if (pick) {
      if (pick.checked) state.apps.selected.add(pick.dataset.pkg);
      else state.apps.selected.delete(pick.dataset.pkg);
      updateAppSel();
      return;
    }

    const launch = e.target.closest('[data-launch]');
    if (launch) return launchApp(launch.dataset.launch, launch);

    const detail = e.target.closest('[data-detail]');
    if (detail) return showAppDetail(detail.dataset.detail);

    const btn = e.target.closest('[data-uninstall]');
    if (!btn) return;
    const pkg = btn.dataset.uninstall;
    if (!confirm(`确认从手机卸载 ${pkg}？`)) return;
    btn.disabled = true;
    try {
      await postJSON('/api/apps/uninstall', { package: pkg });
      toast('已卸载 ' + pkg, 'ok');
      loadApps();
    } catch (err) {
      toast('卸载失败：' + err.message, 'err');
    } finally {
      btn.disabled = false;
    }
  });

  async function installApk(file) {
    if (!state.current) return toast('请先连接设备', 'err');
    if (!file) return;
    if (!/\.apk$/i.test(file.name)) return toast('请选择 .apk 文件', 'err');

    Modal.open('安装 APK');
    Modal.log(`准备安装 ${file.name}（${fmtBytes(file.size)}）`);
    Modal.progress(0, 100);
    const form = new FormData();
    form.append('apk', file);
    const ctrl = new AbortController();
    Modal.setController(ctrl);
    try {
      await streamNDJSON(
        '/api/apps/install',
        { method: 'POST', body: form, signal: ctrl.signal },
        (ev) => {
          if (ev.type === 'log') {
            Modal.log(ev.message);
            if (/^\s*\d+%/.test(ev.message) || ev.message.includes('%')) {
              const m = ev.message.match(/(\d+)%/);
              if (m) Modal.progress(Number(m[1]), 100);
            }
          } else if (ev.type === 'done') {
            Modal.progress(100, 100);
            Modal.result(`<div class="ok">${esc(ev.result.message || '安装完成')}</div>`);
            Modal.addButton('完成', 'primary', () => { Modal.hide(); loadApps(); });
            toast('安装成功', 'ok');
          } else if (ev.type === 'error') {
            Modal.log('错误：' + ev.message);
            Modal.result(`<div style="color:#ff9d9d">安装失败：${esc(ev.message)}</div>`);
            toast('安装失败：' + ev.message, 'err');
          }
        },
        ctrl.signal
      );
    } catch (e) {
      if (e.name !== 'AbortError') {
        Modal.log('失败：' + e.message);
        toast('安装失败：' + e.message, 'err');
      }
    }
  }

  // ---------- 一键采集 ----------
  async function collect(includePhotos) {
    Modal.open('一键采集手机信息');
    Modal.log('开始采集：系统信息 → 短信 → 照片清单 → 应用 → 文件树');
    const ctrl = new AbortController();
    Modal.setController(ctrl);
    Modal.addButton('停止', 'ghost', () => Modal.hide());
    try {
      await streamNDJSON(
        '/api/collect',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ includePhotos }),
          signal: ctrl.signal,
        },
        (ev) => {
          if (ev.type === 'log') Modal.log(ev.message);
          else if (ev.type === 'progress') Modal.progress(ev.done, ev.total);
          else if (ev.type === 'done') {
            Modal.progress(1, 1);
            Modal.result(`
              <div class="ok">采集完成：短信 ${ev.result.sms} 条、照片 ${ev.result.photos} 个、文件 ${ev.result.files} 个</div>
              <div class="muted" style="margin-top:8px">报告目录（含 system-info.json / sms.csv / photos.json / apps.json / files.json / summary.md）</div>
              <span class="path">${esc(ev.result.dir)}</span>`);
            Modal.addButton('打开目录', 'primary', () => revealDir(ev.result.dir));
            Modal.addButton('关闭', 'ghost', () => Modal.hide());
            toast('采集完成', 'ok');
            if (state.loaded.overview) loadOverview();
          } else if (ev.type === 'error') {
            Modal.log('错误：' + ev.message);
          }
        },
        ctrl.signal
      );
    } catch (e) {
      if (e.name !== 'AbortError') {
        Modal.log('采集失败：' + e.message);
        toast('采集失败：' + e.message, 'err');
      }
    }
  }

  $('#btnCollect').onclick = () => {
    if (!state.current) return toast('请先连接设备', 'err');
    Modal.open('一键采集手机信息');
    Modal.log('将采集系统信息、全部短信、照片清单、应用列表和文件树，保存到本机数据目录。');
    Modal.addButton('仅采集清单', 'primary', () => collect(false));
    Modal.addButton('并复制全部照片', 'ghost', () => collect(true));
    Modal.addButton('取消', 'ghost', () => Modal.hide());
  };

  // ---------- 事件绑定 ----------
  $('#deviceSelect').onchange = async (e) => {
    try {
      await postJSON('/api/device/select', { serial: e.target.value });
      state.current = e.target.value;
      state.loaded = {};
      state.sms.items = [];
      state.photos.items = [];
      state.files.selected.clear();
      renderBanner();
      switchView($$('.nav-item.active')[0].dataset.view);
    } catch (err) {
      toast('切换设备失败：' + err.message, 'err');
    }
  };

  $('#btnRefreshDevices').onclick = async () => {
    await loadState();
    toast('设备列表已刷新');
  };

  $('#btnConnect').onclick = async () => {
    const addr = prompt('输入无线调试地址（手机与电脑需在同一网络）\n例如 192.168.1.20:5555');
    if (!addr) return;
    try {
      const r = await postJSON('/api/device/connect', { address: addr.trim() });
      toast(r.message || '连接成功', 'ok');
      await loadState();
    } catch (e) {
      toast('连接失败：' + e.message, 'err');
    }
  };

  $('#logBuffer').addEventListener('click', (e) => {
    const b = e.target.closest('.seg');
    if (!b || b.disabled) return;
    $$('#logBuffer .seg').forEach((x) => x.classList.toggle('active', x === b));
    state.logs.buffer = b.dataset.buffer;
    reloadLogs();
  });
  $('#logLevel').onchange = (e) => {
    state.logs.level = e.target.value;
    reloadLogs();
  };
  $('#logTag').addEventListener('input', debounce((e) => {
    state.logs.tag = e.target.value.trim();
    reloadLogs();
  }, 600));
  $('#logQuery').addEventListener('input', (e) => {
    state.logs.q = (e.target.value || '').trim().toLowerCase();
    applyLogQueryFilter();
  });
  $('#btnLogToggle').onclick = toggleLogStream;
  $('#btnLogReload').onclick = reloadLogs;
  $('#btnLogSave').onclick = saveLogFile;
  $('#btnLogClear').onclick = clearDeviceLogs;
  $('#logView').addEventListener('click', (e) => {
    const row = e.target.closest('.log-row');
    if (row) row.classList.toggle('expanded');
  });

  $('#btnCastStart').onclick = startCast;
  $('#btnCastStop').onclick = () => stopCast(false);
  $('#btnCastShot').onclick = castScreenshot;
  $('#btnCastFull').onclick = toggleCastFull;
  $('#castControl').onchange = () => {
    if (!$('#castControl').checked) {
      castFocusKeys(false);
      toast('已关闭鼠标键盘控制');
    }
  };
  bindCastInput();
  initRecordUI();
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && $('#castStage').classList.contains('full')) {
      toggleCastFull();
      e.stopPropagation();
    }
  });
  $('#castMode').onchange = () => {
    if (state.cast.running) { stopCast(true); startCast(); }
  };
  window.addEventListener('pagehide', () => stopCast(true));

  $('#btnReloadInfo').onclick = loadOverview;
  $('#btnScreenshot').onclick = takeScreenshot;

  $('#smsBox').addEventListener('click', (e) => {
    const b = e.target.closest('.seg');
    if (!b) return;
    $$('#smsBox .seg').forEach((s) => s.classList.toggle('active', s === b));
    state.sms.box = b.dataset.box;
    loadSms(true);
  });
  $('#smsSearch').addEventListener('input', debounce((e) => { state.sms.q = e.target.value.trim(); loadSms(true); }));
  $('#btnSmsReload').onclick = () => loadSms(true);
  $('#btnSmsMore').onclick = () => loadSms(false);
  $('#smsList').addEventListener('click', (e) => {
    const del = e.target.closest('[data-del]');
    if (del) {
      e.stopPropagation();
      return deleteSms([Number(del.dataset.del)]);
    }
    const item = e.target.closest('.sms-item');
    if (item) showSmsDetail(Number(item.dataset.id));
  });

  $('#callFilter').addEventListener('click', (e) => {
    const b = e.target.closest('.seg');
    if (!b) return;
    $$('#callFilter .seg').forEach((s) => s.classList.toggle('active', s === b));
    state.calls.filter = b.dataset.filter;
    loadCalls(true);
  });
  $('#callSearch').addEventListener('input', debounce((e) => { state.calls.q = e.target.value.trim(); loadCalls(true); }));
  $('#btnCallsReload').onclick = () => loadCalls(true);
  $('#btnCallMore').onclick = () => loadCalls(false);
  $('#callBody').addEventListener('click', (e) => {
    const row = e.target.closest('[data-call]');
    if (row) showCallDetail(Number(row.dataset.call));
  });

  $('#photoBucket').onchange = (e) => {
    state.photos.bucket = e.target.value;
    loadPhotos(true);
  };
  $('#btnPhotoRescan').onclick = () => {
    state.photos.force = true;
    state.photos.retry = 0;
    loadPhotos(true);
  };
  $('#btnPhotoPull').onclick = pullPhotos;
  $('#btnPhotoMore').onclick = () => loadPhotos(false);

  // 列表滚到底部自动加载下一页（照片 / 视频各自判断）
  $('.views').addEventListener('scroll', () => { photoAutoFill(); videoAutoFill(); }, { passive: true });

  $('#btnVideoMore').onclick = () => loadVideos(false);
  // 有选中就拉选中的，没有就拉全部（和照片页一致）
  $('#btnVideoPull').onclick = () => pullVideos(Array.from(state.videos.selected));
  $('#btnVideoRescan').onclick = () => {
    state.videos.force = true;
    state.videos.retry = 0;
    loadVideos(true);
  };
  $('#videoBucket').onchange = (e) => {
    state.videos.bucket = e.target.value;
    loadVideos(true);
  };

  // ---------- 删除视频 ----------
  async function deleteVideos(paths) {
    if (!paths.length) return toast('请先选择要删除的视频', 'err');
    return runDelete('/api/media/video/delete', paths.length > 1 ? `删除 ${paths.length} 个视频` : '删除视频', '个', paths, (removed, failed) => {
      if (removed.length) applyVideoDeleted(removed);
      if (failed.length) {
        toast(`已删除 ${removed.length} 个，${failed.length} 个失败：${failed[0].error}`, 'err');
      } else if (removed.length) {
        toast(`已从手机删除 ${removed.length} 个视频`, 'ok');
      }
    });
  }

  // 本地同步删掉的条目，别为了一个删除动作重新扫一遍媒体库
  function applyVideoDeleted(paths) {
    const gone = new Set(paths);
    const bucketHits = new Map();
    let bytes = 0;
    let dur = 0;
    state.videos.items.forEach((it) => {
      if (!gone.has(it.path)) return;
      bucketHits.set(it.bucket, (bucketHits.get(it.bucket) || 0) + 1);
      bytes += it.size || 0;
      dur += it.duration || 0;
    });
    paths.forEach((p) => state.videos.selected.delete(p));
    state.videos.items = state.videos.items.filter((it) => !gone.has(it.path));
    const n = paths.length;
    state.videos.total = Math.max(0, state.videos.total - n);
    state.videos.allTotal = Math.max(0, state.videos.allTotal - n);
    state.videos.bytes = Math.max(0, state.videos.bytes - bytes);
    state.videos.durationSum = Math.max(0, state.videos.durationSum - dur);
    state.videos.offset = state.videos.items.length;
    state.videos.buckets = (state.videos.buckets || []).map((b) => {
      const hit = bucketHits.get(b.name) || 0;
      return hit ? { ...b, count: Math.max(0, b.count - hit) } : b;
    });
    renderVideoBucket();
    const filter = state.videos.bucket ? ` · 当前筛选 ${state.videos.total} 个` : '';
    $('#videoSummary').textContent =
      `共 ${state.videos.allTotal} 个视频 · 合计 ${fmtBytes(state.videos.bytes)} · 总时长 ${fmtClock(state.videos.durationSum)}${filter}`;
    $('#videoSelectAll').checked = false;
    if (state.videos.playIndex >= 0) closeVideo(); // 索引会整体前移，正在播的先关掉
    renderVideos();
    videoAutoFill();
  }

  function deleteSelectedVideos() {
    if (!state.current) return toast('请先连接设备', 'err');
    const paths = Array.from(state.videos.selected);
    if (!paths.length) return toast('请先勾选要删除的视频', 'err');
    if (!confirm(`确认从手机删除选中的 ${paths.length} 个视频？\n删除后不可恢复。`)) return;
    deleteVideos(paths);
  }

  $('#btnVideoDelete').onclick = deleteSelectedVideos;
  $('#btnVidSelDelete').onclick = deleteSelectedVideos;
  $('#btnVidSelDownload').onclick = () => {
    if (!state.videos.selected.size) return toast('请先选择视频', 'err');
    pullVideos(Array.from(state.videos.selected));
  };
  $('#btnVidSelCancel').onclick = clearVideoSelection;
  // 封面加载完成淡入；失败则保留渐变底 + 播放按钮，不留破图
  $('#videoGrid').addEventListener(
    'load',
    (e) => {
      if (!e.target.classList || !e.target.classList.contains('vc-cover')) return;
      e.target.classList.add('in');
      const box = e.target.closest('.vc-thumb');
      if (box) box.classList.remove('loading');
    },
    true
  );
  $('#videoGrid').addEventListener(
    'error',
    (e) => {
      const img = e.target;
      if (!img.classList || !img.classList.contains('vc-cover')) return;
      const box = img.closest('.vc-thumb');
      if (box) {
        box.classList.remove('loading');
        box.classList.add('no-cover');
      }
      img.remove();
    },
    true
  );

  $('#videoGrid').addEventListener('click', (e) => {
    if (Date.now() < MARQ.suppressUntil) return;
    const card = e.target.closest('.video-card');
    if (!card) return;
    const idx = Number(card.dataset.index);
    if (e.target.classList.contains('pick')) {
      selectVideo(idx, e.target.checked);
      e.stopPropagation();
      return;
    }
    openVideo(idx);
  });

  $('#videoSelectAll').addEventListener('change', (e) => {
    state.videos.items.forEach((it, i) => {
      if (e.target.checked) state.videos.selected.add(it.path);
      else state.videos.selected.delete(it.path);
      const card = videoCards()[i];
      if (card) {
        card.classList.toggle('selected', e.target.checked);
        const cb = card.querySelector('.pick');
        if (cb) cb.checked = e.target.checked;
      }
    });
    updateVideoSelected();
  });

  // 播放器：拉取中/出错都要有反馈
  const vPlayer = $('#videoPlayer');
  const videoUrlOf = () => vPlayer.currentSrc || vPlayer.src || '';
  vPlayer.addEventListener('canplay', () => { $('#videoLoading').hidden = true; });
  vPlayer.addEventListener('playing', () => { $('#videoLoading').hidden = true; });
  vPlayer.addEventListener('waiting', () => {
    $('#videoLoading').hidden = false;
    $('#videoLoadingText').textContent = '正在缓冲…';
  });
  vPlayer.addEventListener('error', () => {
    $('#videoLoading').hidden = true;
    $('#videoError').hidden = false;
    $('#videoErrorText').textContent = '播放不了：文件读不出来，或浏览器不支持这个格式（如 HEVC / MKV），可以拉到电脑再看';
  });
  $('#videoClose').onclick = closeVideo;
  $('#btnVideoCloseFoot').onclick = closeVideo;
  $('#videoModal').addEventListener('click', (e) => { if (e.target.id === 'videoModal') closeVideo(); });
  $('#btnVideoPullOne').onclick = () => {
    const it = state.videos.items[state.videos.playIndex];
    if (it) pullVideos([it.path]);
  };
  $('#btnVideoDownload').onclick = () => {
    const url = videoUrlOf();
    if (!url) return;
    location.href = url + '&download=1';
  };

  $('#btnMkdir').onclick = mkdir;
  $('#btnPullSelected').onclick = pullSelectedFiles;

  $('#appFilter').addEventListener('click', (e) => {
    const b = e.target.closest('.seg');
    if (!b) return;
    $$('#appFilter .seg').forEach((s) => s.classList.toggle('active', s === b));
    state.apps.filter = b.dataset.filter;
    loadApps();
  });
  $('#appSearch').addEventListener('input', debounce((e) => { state.apps.q = e.target.value.trim(); loadApps(); }));
  $('#btnAppsReload').onclick = loadApps;
  $('#btnInstall').onclick = () => $('#apkInput').click();
  $('#apkInput').onchange = (e) => {
    installApk(e.target.files[0]);
    e.target.value = '';
  };


  // ---------- 实时性能 ----------
  const THERMAL_NAME = ['正常', '轻度', '中度', '严重', '危急', '紧急', '关机'];

  function statBar(pct, invert) {
    const v = Math.max(0, Math.min(100, pct || 0));
    // invert 用于“越高越好”的指标（比如电量）：颜色按剩余量判断
    const c = invert ? 100 - v : v;
    const cls = c >= 85 ? 'danger' : c >= 65 ? 'warn' : '';
    return `<div class="stat-bar ${cls}"><i style="width:${v.toFixed(1)}%"></i></div>`;
  }

  function startPerfTimer() {
    stopPerfTimer();
    if (!$('#perfAuto') || !$('#perfAuto').checked) return;
    state.perf.timer = setInterval(() => {
      if (!$('#view-perf').classList.contains('active')) return stopPerfTimer();
      if (!$('#perfAuto').checked) return stopPerfTimer();
      loadPerf(true);
    }, 2000);
  }

  function stopPerfTimer() {
    if (state.perf.timer) {
      clearInterval(state.perf.timer);
      state.perf.timer = 0;
    }
  }

  async function loadPerf(silent) {
    if (!state.current) {
      $('#perfCards').innerHTML = '<div class="stat-card"><div class="label">设备</div><div class="value">未连接</div></div>';
      $('#perfCoreGrid').innerHTML = '<p class="empty">暂无设备</p>';
      $('#perfProcBody').innerHTML = '<tr><td colspan="4" class="empty">暂无设备</td></tr>';
      return;
    }
    if (!$('#view-perf').classList.contains('active')) return;
    if (!silent && !state.perf.data) {
      $('#perfSummary').textContent = '读取中（并发 5 路 dumpsys，约 1s）…';
    }
    try {
      const d = await api('/api/stats');
      state.perf.data = d;
      renderPerf(d);
      state.loaded.perf = true;
      if ($('#perfAuto').checked) startPerfTimer();
    } catch (e) {
      if (!silent) {
        $('#perfSummary').textContent = '读取失败：' + e.message;
        toast('读取性能失败：' + e.message, 'err');
      }
    }
  }

  function renderPerf(d) {
    const b = d.battery || {};
    const m = d.memory || {};
    const cpu = d.cpuPercent || 0;
    const memPct = d.memPercent || 0;
    const hottest = (d.thermal || []).reduce((a, x) => (x.value > a ? x.value : a), 0);
    const usedGb = ((m.usedKb || 0) / 1048576).toFixed(1);
    const totalGb = ((m.totalKb || 0) / 1048576).toFixed(1);
    const availGb = ((m.availableKb || 0) / 1048576).toFixed(1);

    $('#perfSummary').innerHTML = `已开机 <b>${esc(d.uptime || '')}</b> · 负载 ${d.load1}/${d.load5}/${d.load15} · 采样 ${clockOf(new Date())}`;

    $('#perfCards').innerHTML = `
      <div class="stat-card">
        <div class="label">CPU 占用</div>
        <div class="value">${cpu.toFixed(1)}<small>%</small></div>
        <div class="sub">${(d.cores || []).length} 个核心 · 采样 0.3s</div>
        ${statBar(cpu)}
      </div>
      <div class="stat-card">
        <div class="label">内存占用</div>
        <div class="value">${usedGb}<small>/ ${totalGb} GB</small></div>
        <div class="sub">可用 ${availGb} GB · ${(m.usedKb ? m.usedKb : 0).toLocaleString()} KB 已用</div>
        ${statBar(memPct)}
      </div>
      <div class="stat-card">
        <div class="label">最高温度</div>
        <div class="value">${hottest ? hottest.toFixed(1) : '—'}<small>℃</small></div>
        <div class="sub">热状态 ${esc(THERMAL_NAME[d.thermalStatus] || d.thermalStatus || '未知')} · ${(d.thermal || []).length} 个传感器</div>
        ${statBar(Math.min(100, (hottest / 110) * 100))}
      </div>
      <div class="stat-card">
        <div class="label">电池</div>
        <div class="value">${b.level ?? '—'}<small>%</small></div>
        <div class="sub">${esc(b.statusText || '')} · ${((b.temperature || 0) / 10).toFixed(1)}℃ · ${b.voltage || '—'} mV</div>
        ${statBar(b.level || 0, true)}
      </div>`;

    $('#perfCores').textContent = `${(d.cores || []).length} 核`;
    $('#perfCoreGrid').innerHTML = (d.cores || [])
      .map((p, i) => `<div class="core"><b>CPU${i}</b><span>${p.toFixed(0)}%</span>${statBar(p)}</div>`)
      .join('') || '<p class="empty">无数据</p>';

    $('#perfThermalStatus').textContent = THERMAL_NAME[d.thermalStatus] || '';
    $('#perfThermal').innerHTML = (d.thermal || [])
      .map((t) => {
        const cls = t.value >= 80 ? 'burning' : t.value >= 60 ? 'hot' : '';
        return `<span class="chip ${cls}"><b>${esc(t.name)}</b> ${t.value.toFixed(1)}℃</span>`;
      })
      .join('') || '<span class="muted">该机型没有暴露温度传感器</span>';

    const procs = (d.processes || []).filter((x) => !/^(top|sleep)\b/.test(x.name));
    $('#perfProcBody').innerHTML = procs
      .map(
        (x) => `<tr>
          <td class="mono muted">${x.pid}</td>
          <td class="mono ellipsis" title="${esc(x.name)}">${esc(x.name)}</td>
          <td>${x.cpu.toFixed(1)}%</td>
          <td>${x.mem.toFixed(1)}%</td>
        </tr>`
      )
      .join('') || '<tr><td colspan="4" class="empty">没有进程数据</td></tr>';
  }

  // ---------- 目录体积 ----------
  async function loadStorage(path, force) {
    if (!state.current) {
      $('#duList').innerHTML = '<p class="empty">请先连接设备</p>';
      return;
    }
    path = path || state.storage.path || '/sdcard';
    $('#storageSummary').textContent = force ? '正在重新统计…' : '正在统计（整棵树大约要几秒）…';
    $('#duList').innerHTML = '<p class="empty">正在统计…</p>';
    try {
      const q = new URLSearchParams({ path });
      if (force) q.set('force', '1');
      const d = await api('/api/storage/du?' + q.toString());
      state.storage.path = d.path || path;
      state.storage.parent = d.parent || '';
      state.storage.total = d.totalBytes || 0;
      state.storage.items = (d.items || []).slice().sort((a, b) => b.bytes - a.bytes);
      state.loaded.storage = true;
      renderStorage(d);
    } catch (e) {
      $('#storageSummary').textContent = '统计失败：' + e.message;
      $('#duList').innerHTML = `<p class="empty">${esc(e.message)}</p>`;
    }
  }

  function renderStorage(d) {
    const items = state.storage.items;
    const total = state.storage.total || items.reduce((n, x) => n + x.bytes, 0);
    const dirCnt = items.filter((x) => x.dir).length;
    $('#storageSummary').innerHTML = `共 <b>${fmtBytes(total)}</b> · ${items.length} 项（${dirCnt} 个目录）· ${
      d && d.cached ? '缓存结果（60 秒内）' : '刚统计'
    }`;

    const crumbs = [`<span class="crumb" data-path="/sdcard">存储根目录</span>`];
    const rel = (state.storage.path || '/sdcard').replace(/^\/sdcard/, '');
    let acc = '/sdcard';
    rel.split('/').filter(Boolean).forEach((seg) => {
      acc += '/' + seg;
      crumbs.push(`<span class="muted">/</span><span class="crumb" data-path="${acc}">${esc(seg)}</span>`);
    });
    $('#storageCrumbs').innerHTML = crumbs.join(' ');
    $('#btnStorageUp').disabled = !state.storage.parent;

    if (!items.length) {
      $('#duList').innerHTML = '<p class="empty">这一层没有可读的子项</p>';
      return;
    }
    const max = items[0].bytes || 1;
    $('#duList').innerHTML = items
      .map((x) => {
        const pct = Math.max(1.2, (x.bytes / max) * 100);
        const share = total ? ((x.bytes / total) * 100).toFixed(1) : '0';
        return `<div class="du-row ${x.dir ? 'dir' : ''}" ${x.dir ? `data-path="${esc(x.path)}"` : ''}>
          <span class="muted">${x.dir ? '▸' : '·'}</span>
          <div class="du-name"><span class="nm" title="${esc(x.path)}">${esc(x.name)}</span></div>
          <div class="du-share">${share}%</div>
          <div class="du-bar"><i style="width:${pct.toFixed(1)}%"></i></div>
          <div class="du-size">${fmtBytes(x.bytes)}</div>
        </div>`;
      })
      .join('');
  }

  // ---------- 通知中心 ----------
  function startNotifTimer() {
    stopNotifTimer();
    if (!$('#notifAuto') || !$('#notifAuto').checked) return;
    state.notif.timer = setInterval(() => {
      if (!$('#view-notif').classList.contains('active')) return stopNotifTimer();
      if (!$('#notifAuto').checked) return stopNotifTimer();
      loadNotifs(true);
    }, 5000);
  }

  function stopNotifTimer() {
    if (state.notif.timer) {
      clearInterval(state.notif.timer);
      state.notif.timer = 0;
    }
  }

  async function loadNotifs(silent) {
    if (!state.current) {
      $('#notifList').innerHTML = '<p class="empty">请先连接设备</p>';
      return;
    }
    if (!$('#view-notif').classList.contains('active')) return;
    if (!silent) $('#notifList').innerHTML = '<p class="empty">读取中…</p>';
    try {
      const d = await api('/api/notifications');
      state.notif.items = d.items || [];
      state.notif.allCount = d.allCount || 0;
      state.notif.collectedAt = d.collectedAt;
      state.loaded.notif = true;
      renderNotifs();
      const badge = $('#badgeNotif');
      if (badge) {
        const n = state.notif.items.length;
        badge.hidden = !n;
        badge.textContent = n > 99 ? '99+' : String(n);
      }
      if ($('#notifAuto').checked) startNotifTimer();
    } catch (e) {
      if (!silent) {
        $('#notifSummary').textContent = '读取失败：' + e.message;
        $('#notifList').innerHTML = `<p class="empty">${esc(e.message)}</p>`;
      }
    }
  }

  function notifVisual(item) {
    if (item._vis) return item._vis;
    const pkg = item.package || '';
    const pick = (re) => (item[re] || '').match(new RegExp(re))?.[0];
    const short = pkg.split('.').pop() || '?';
    const t = (item.title || '').trim();
    item._vis = {
      // 中文应用标题首字比包名末段更有辨识度
      letter: (/[\u4e00-\u9fa5]/.test(t) ? t : short).slice(0, 1).toUpperCase(),
    };
    return item._vis;
  }

  function renderNotifs() {
    const f = state.notif.filter;
    const q = state.notif.q.trim().toLowerCase();
    const all = state.notif.items || [];
    let items = all;
    if (f === 'clearable') items = items.filter((x) => !x.ongoing);
    if (f === 'ongoing') items = items.filter((x) => x.ongoing);
    if (q) items = items.filter((x) => `${x.package} ${x.title} ${x.text}`.toLowerCase().includes(q));

    $('#notifSummary').innerHTML = `当前 <b>${all.length}</b> 条通知（系统中共 ${
      state.notif.allCount || all.length
    } 条）· ${all.length ? '采集于 ' + clockOf(state.notif.collectedAt) : '—'}`;
    $('#notifCount').textContent = `${items.length} / ${all.length}`;

    if (!items.length) {
      $('#notifList').innerHTML = '<p class="empty">没有匹配的通知</p>';
      return;
    }
    $('#notifList').innerHTML = items
      .map((x) => {
        const v = notifVisual(x);
        const when = x.when ? clockOf(x.when) : '';
        return `<div class="notif-item" data-key="${esc(x.key)}">
          <div class="notif-avatar">${esc(v.letter)}</div>
          <div class="notif-main">
            <div class="notif-title">${esc(x.title || x.package)}</div>
            ${x.text ? `<div class="notif-text">${esc(x.text)}</div>` : ''}
            <div class="notif-tag">${esc(x.package)}${x.channel ? ' · ' + esc(x.channel) : ''}</div>
          </div>
          <div class="notif-meta">${when}</div>
          <div class="notif-meta"><span class="notif-tag ${x.ongoing ? 'tag-ongoing' : ''}">${
            x.ongoing ? '常驻' : '普通'
          }</span></div>
        </div>`;
      })
      .join('');
  }

  // ---------- 流量 ----------
  async function loadTraffic() {
    if (!state.current) {
      $('#trafficBody').innerHTML = '<tr><td colspan="5" class="empty">请先连接设备</td></tr>';
      return;
    }
    $('#trafficBody').innerHTML = '<tr><td colspan="5" class="empty">读取中…</td></tr>';
    try {
      const d = await api('/api/net/usage');
      state.traffic.data = d;
      state.loaded.traffic = true;
      renderTraffic();
    } catch (e) {
      $('#trafficSummary').textContent = '读取失败：' + e.message;
      $('#trafficBody').innerHTML = `<tr><td colspan="5" class="empty">${esc(e.message)}</td></tr>`;
    }
  }

  function renderTraffic() {
    const d = state.traffic.data;
    if (!d) return;
    const sort = state.traffic.sort;
    const key = sort === 'rx' ? 'rx' : sort === 'tx' ? 'tx' : null;
    const apps = (d.apps || []).slice().sort((a, b) => (key ? b[key] - a[key] : b.rx + b.tx - (a.rx + a.tx)));
    const max = apps.length ? Math.max(...apps.map((a) => a.rx + a.tx)) || 1 : 1;
    const grand = d.totalRx + d.totalTx || 1;

    $('#trafficSummary').innerHTML = `自开机累计 · 采集于 ${clockOf(d.collectedAt)} · ${
      (d.ifaces || []).length
    } 个网络接口 · ${d.appCount || apps.length} 个应用有流量`;

    $('#trafficTotal').innerHTML = `
      <div><b>${fmtBytes(d.totalRx)}</b>总下行</div>
      <div><b>${fmtBytes(d.totalTx)}</b>总上行</div>
      <div><b>${fmtBytes(d.wifiRx)}</b>WiFi 下行</div>
      <div><b>${fmtBytes(d.wifiTx)}</b>WiFi 上行</div>
      <div><b>${fmtBytes(d.mobileRx)}</b>移动下行</div>
      <div><b>${fmtBytes(d.mobileTx)}</b>移动上行</div>`;

    $('#trafficBody').innerHTML = apps
      .slice(0, 120)
      .map((a) => {
        const sum = a.rx + a.tx;
        const pct = (sum / grand) * 100;
        return `<tr>
          <td class="mono ellipsis" title="${esc(a.package || '')}">${esc(a.name || a.package || '未知')}</td>
          <td class="muted">${a.uid}</td>
          <td>${fmtBytes(a.rx)}</td>
          <td>${fmtBytes(a.tx)}</td>
          <td><div class="traffic-bar" title="${pct.toFixed(2)}%"><i style="width:${Math.max(
          1,
          (sum / max) * 100
        )}%"></i></div></td>
        </tr>`;
      })
      .join('') || '<tr><td colspan="5" class="empty">没有流量数据</td></tr>';
  }

  // ---------- 屏幕录制 ----------
  function recScreenTick() {
    return api('/api/device/screen/record/state')
      .then((st) => {
        const r = state.screenRec;
        r.running = !!st.running;
        if (st.remote) r.remote = st.remote;
        if (!st.running) {
          stopScreenRecTimer();
          if (r.wasRunning && !r.finishing) {
            r.wasRunning = false;
            finishScreenRec(); // 到时限自动停了，直接保存
          }
          return;
        }
        r.wasRunning = true;
        const sec = Math.floor((st.elapsedMs || 0) / 1000);
        const lim = st.limitSec || r.limit || 180;
        const mmss = (x) => `${Math.floor(x / 60)}:${String(Math.floor(x % 60)).padStart(2, '0')}`;
        $('#recScreenState').innerHTML = `<span class="rec-dot"></span>录制中 ${mmss(sec)} / ${mmss(lim)}`;
        $('#btnScreenRec').innerHTML = `<span class="rec-dot"></span>录制中 ${mmss(sec)}`;
        $('#btnScreenRec').disabled = true;
        $('#btnScreenRecStop').disabled = false;
      })
      .catch(() => {});
  }

  function startScreenRecTimer() {
    stopScreenRecTimer();
    state.screenRec.timer = setInterval(() => {
      if (!$('#view-cast').classList.contains('active')) return stopScreenRecTimer();
      if (!state.screenRec.running) return stopScreenRecTimer();
      recScreenTick();
    }, 1000);
  }

  function stopScreenRecTimer() {
    if (state.screenRec.timer) {
      clearInterval(state.screenRec.timer);
      state.screenRec.timer = 0;
    }
  }

  async function startScreenRec() {
    if (!state.current) return toast('请先连接设备', 'err');
    $('#btnScreenRec').disabled = true;
    $('#btnScreenRec').innerHTML = '<span class="rec-dot"></span>启动中…';
    $('#recScreenState').textContent = '正在启动…';
    try {
      const r = await postJSON('/api/device/screen/record/start', { limit: 180, bitrate: 8000000 });
      state.screenRec.running = true;
      state.screenRec.wasRunning = true;
      state.screenRec.limit = r.limitSec || 180;
      state.screenRec.remote = r.remote || '';
      $('#recScreenHint').textContent = r.woke
        ? '屏幕原本是熄的，已自动点亮后开始录制；点「停止录屏」结束后自动拉回电脑。'
        : '录制中，点「停止录屏」结束后自动拉回电脑，再点「下载 MP4」保存。';
      $('#btnScreenRec').disabled = true;
      $('#btnScreenRecStop').disabled = false;
      recScreenTick();
      startScreenRecTimer();
      toast('开始录屏', 'ok');
    } catch (e) {
      $('#btnScreenRec').disabled = false;
      $('#btnScreenRec').textContent = '开始录屏';
      $('#recScreenState').textContent = '启动失败';
      toast('录屏失败：' + e.message, 'err');
    }
  }

  async function finishScreenRec() {
    const r0 = state.screenRec;
    if (r0.finishing) return; // 轮询和点击可能同时触发，只认一次
    r0.finishing = true;
    r0.wasRunning = false;
    stopScreenRecTimer();
    $('#btnScreenRecStop').disabled = true;
    $('#recScreenState').textContent = '正在保存…';
    try {
      const r = await postJSON('/api/device/screen/record/stop', {});
      if (!r.size) {
        $('#recScreenState').textContent = '录制文件为空';
        toast('录制文件为空，可能录得太短', 'err');
      } else {
        state.screenRec.last = r;
        $('#recScreenState').textContent = `已保存 ${r.name}（${fmtBytes(r.size)}）`;
        const a = $('#recScreenDownload');
        a.hidden = false;
        a.href = r.url;
        a.setAttribute('download', r.name);
        toast(`录屏已保存（${fmtBytes(r.size)}）`, 'ok');
      }
      loadScreenRecList();
    } catch (e) {
      $('#recScreenState').textContent = '保存失败';
      toast('保存录屏失败：' + e.message, 'err');
    } finally {
      r0.finishing = false;
      state.screenRec.running = false;
      $('#btnScreenRec').disabled = false;
      $('#btnScreenRec').textContent = '开始录屏';
      $('#btnScreenRecStop').disabled = true;
      $('#recScreenHint').textContent =
        '「开始录屏」在手机侧用 screenrecord 录 mp4（最长 180 秒），停止后自动拉回电脑，点上方「下载 MP4」保存。';
      stopScreenRecTimer();
    }
  }

  async function loadScreenRecList() {
    try {
      const d = await api('/api/screen/records');
      const items = d.items || [];
      // 页头的「下载 MP4」始终指向最近一段，刷新页面后也能直接下
      const dl = $('#recScreenDownload');
      if (dl) {
        if (items.length) {
          dl.hidden = false;
          dl.href = items[0].url;
          dl.setAttribute('download', items[0].name);
        } else {
          dl.hidden = true;
          dl.removeAttribute('href');
        }
      }
      $('#recScreenFiles').innerHTML = items.length
        ? items
            .slice(0, 6)
            .map(
              (f) =>
                `<div class="rec-file"><span class="muted">${esc(f.name)}</span><span class="muted">${fmtBytes(
                  f.size
                )}</span><a class="link" href="${f.url}" download="${esc(f.name)}" target="_blank">下载</a></div>`
            )
            .join('')
        : '';
    } catch (e) {
      /* 忽略 */
    }
  }

  // ---------- APK 批量提取 ----------
  function updateAppSel() {
    const n = state.apps.selected.size;
    const all = $('#appSelectAll');
    const rows = $$('#appBody .app-pick');
    if (all) {
      all.checked = rows.length > 0 && rows.every((c) => c.checked);
      all.indeterminate = !all.checked && rows.some((c) => c.checked);
    }
    $('#btnExtractApk').textContent = n ? `提取所选 APK（${n}）` : '提取所选 APK';
  }

  async function extractApks() {
    const pkgs = [...state.apps.selected];
    if (!pkgs.length) return toast('先勾选要提取的应用', 'err');
    Modal.open(`提取 APK（${pkgs.length} 个）`);
    Modal.log('开始提取：' + pkgs.join(', '));
    Modal.progress(0, 100);
    const ctl = new AbortController();
    Modal.setController(() => ctl.abort());
    try {
      await streamNDJSON(
        '/api/apps/apks',
        { method: 'POST', body: JSON.stringify({ packages: pkgs }) },
        (ev) => {
          if (ev.type === 'log') Modal.log(ev.message);
          if (ev.type === 'progress') Modal.progress(ev.done, ev.total, ev.message);
          if (ev.type === 'done') {
            const r = ev.result || {};
            Modal.progress(r.total || 0, r.total || 0);
            Modal.result(
              `完成：${r.files || 0} 个文件，共 ${fmtBytes(r.size || 0)}${
                r.failed && r.failed.length ? `，失败 ${r.failed.length}` : ''
              }<br><span class="muted">保存到 ${esc(r.dir || '')}</span>`
            );
          }
        },
        ctl.signal
      );
    } catch (e) {
      if (e.name !== 'AbortError') Modal.log('出错：' + e.message);
      else Modal.log('已停止');
    }
  }

  // ---------- 增量同步 ----------
  async function loadSyncState() {
    if (!state.current) {
      $('#syncLast').textContent = '请先连接设备';
      return;
    }
    try {
      const d = await api('/api/sync/state');
      state.sync = d;
      const fmt = (sec) => {
        if (!sec) return '尚未同步';
        const d = new Date(sec * 1000);
        const p = (x) => String(x).padStart(2, '0');
        return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
      };
      $('#syncLast').textContent = `上次同步 ${fmt(d.lastRun ? Date.parse(d.lastRun) / 1000 : 0)}`;
      $('#syncNewPhotos').textContent = d.newPhotos ?? '—';
      $('#syncNewVideos').textContent = d.newVideos ?? '—';
      $('#syncHint').textContent = `照片同步点 ${fmt(d.photosAt)} · 视频同步点 ${fmt(d.videosAt)} · 库里现有 ${
        d.totalPhotos || 0
      } 张照片 / ${d.totalVideos || 0} 个视频`;
    } catch (e) {
      $('#syncLast').textContent = '读取失败：' + e.message;
    }
  }

  async function runSync(kind) {
    if (!state.current) return toast('请先连接设备', 'err');
    const label = kind === 'photos' ? '拉取新增照片' : kind === 'videos' ? '拉取新增视频' : '拉取新增照片和视频';
    Modal.open(label);
    Modal.log('扫描媒体库（强制重扫，能看到刚拍的）…');
    Modal.progress(0, 100);
    const ctl = new AbortController();
    Modal.setController(() => ctl.abort());
    try {
      await streamNDJSON(
        '/api/sync/run',
        { method: 'POST', body: JSON.stringify({ photos: kind !== 'videos', videos: kind !== 'photos' }) },
        (ev) => {
          if (ev.type === 'log') Modal.log(ev.message);
          if (ev.type === 'progress') Modal.progress(ev.done, ev.total, ev.message);
          if (ev.type === 'done') {
            const r = ev.result || {};
            Modal.progress(r.total || 0, r.total || 0);
            Modal.result(
              `新增照片 ${r.photoCount || 0} 张、视频 ${r.videoCount || 0} 个${
                r.failed && r.failed.length ? `，失败 ${r.failed.length}` : ''
              }<br><span class="muted">保存到 ${esc(r.dir || '—')}</span>`
            );
            loadSyncState();
          }
        },
        ctl.signal
      );
    } catch (e) {
      if (e.name !== 'AbortError') Modal.log('出错：' + e.message);
      else Modal.log('已停止');
    }
  }


  // ---------- 新功能的事件绑定 ----------
  $('#btnPerfReload').onclick = () => loadPerf(false);
  $('#perfAuto').onchange = () => {
    if ($('#perfAuto').checked) {
      startPerfTimer();
      loadPerf(true);
    } else stopPerfTimer();
  };

  $('#btnStorageUp').onclick = () => {
    if (state.storage.parent) loadStorage(state.storage.parent, true);
  };
  $('#btnStorageRefresh').onclick = () => loadStorage(state.storage.path, true);
  $('#storageCrumbs').addEventListener('click', (e) => {
    const c = e.target.closest('.crumb');
    if (c) loadStorage(c.dataset.path, true);
  });
  $('#duList').addEventListener('click', (e) => {
    const r = e.target.closest('.du-row.dir');
    if (r && r.dataset.path) loadStorage(r.dataset.path, true);
  });

  $('#btnNotifReload').onclick = () => loadNotifs(false);
  $('#notifAuto').onchange = () => {
    if ($('#notifAuto').checked) {
      startNotifTimer();
      loadNotifs(true);
    } else stopNotifTimer();
  };
  $('#notifSearch').addEventListener(
    'input',
    debounce((e) => {
      state.notif.q = e.target.value;
      renderNotifs();
    }, 200)
  );
  $('#notifFilter').addEventListener('click', (e) => {
    const b = e.target.closest('.seg');
    if (!b) return;
    $$('#notifFilter .seg').forEach((x) => x.classList.toggle('active', x === b));
    state.notif.filter = b.dataset.filter;
    renderNotifs();
  });

  $('#btnTrafficReload').onclick = loadTraffic;
  $('#trafficSort').onchange = (e) => {
    state.traffic.sort = e.target.value;
    renderTraffic();
  };

  $('#btnScreenRec').onclick = startScreenRec;
  $('#btnScreenRecStop').onclick = finishScreenRec;

  $('#appSelectAll').onchange = (e) => {
    $$('#appBody .app-pick').forEach((c) => {
      c.checked = e.target.checked;
      if (c.checked) state.apps.selected.add(c.dataset.pkg);
      else state.apps.selected.delete(c.dataset.pkg);
    });
    updateAppSel();
  };
  $('#btnExtractApk').onclick = extractApks;

  $('#btnSyncRun').onclick = () => runSync('both');
  $('#btnSyncPhotos').onclick = () => runSync('photos');
  $('#btnSyncVideos').onclick = () => runSync('videos');
  $('#btnSyncReset').onclick = async () => {
    if (!confirm('清空同步点？下次会当作全量重新拉一次照片和视频。')) return;
    try {
      await postJSON('/api/sync/reset', {});
      toast('已重置同步点', 'ok');
      loadSyncState();
    } catch (e) {
      toast('重置失败：' + e.message, 'err');
    }
  };

  // ---------- 手机日志（logcat） ----------
  const LOG_LEVEL_NAME = { V: 'V', D: 'D', I: 'I', W: 'W', E: 'E', F: 'F', A: 'A', S: 'S' };

  async function loadLogs() {
    if (!state.current) {
      $('#logEmpty').textContent = '请先连接设备';
      return;
    }
    await loadLogBuffers();
    await reloadLogs();
  }

  async function loadLogBuffers() {
    const box = $('#logBuffer');
    if (state.logs.buffers.length) return;
    try {
      const data = await api('/api/logs/buffers');
      state.logs.buffers = data.buffers || [];
    } catch (e) {
      state.logs.buffers = [{ name: 'main', label: '主日志', available: true }];
    }
    box.innerHTML = state.logs.buffers
      .map(
        (b) => `<button class="seg${b.name === state.logs.buffer ? ' active' : ''}" data-buffer="${b.name}"
          ${b.available ? '' : 'disabled'} title="${esc(b.hint || '')}${b.available ? '' : '（该缓冲区不可用，内核日志通常需要 root）'}">${esc(b.label)}</button>`
      )
      .join('');
  }

  function logRowHTML(e) {
    const lv = LOG_LEVEL_NAME[e.level] || 'V';
    const time = (e.time || '').replace(/^\d\d-\d\d\s+/, '');
    if (e.raw) {
      return `<div class="log-row lv-V" data-raw="1"><span class="log-m">${esc(e.raw)}</span></div>`;
    }
    return `<div class="log-row lv-${lv}"><span class="log-t">${esc(time)}</span><span class="log-p">${esc(e.pid)}/${esc(e.tid)}</span><span class="log-lv">${lv}</span><span class="log-tag">${esc(e.tag)}</span><span class="log-m">${esc(e.msg)}</span></div>`;
  }

  function syncLogEmpty() {
    const c = state.logs;
    const el = $('#logEmpty');
    if (c.shown > 0) {
      el.hidden = true;
      return;
    }
    el.hidden = false;
    if (c.q) el.textContent = `没有匹配「${c.q}」的日志`;
    else if (c.running) el.textContent = '正在等待新日志…';
    else el.textContent = '缓冲区里暂时没有匹配的日志';
  }

  function logMatchesQuery(e) {
    const q = state.logs.q;
    if (!q) return true;
    return (e.tag + ' ' + e.msg + ' ' + (e.raw || '')).toLowerCase().includes(q);
  }

  function renderLogStats() {
    const c = state.logs;
    const total = c.entries.length;
    const buf = c.buffers.find((b) => b.name === c.buffer);
    const size = buf && buf.readable ? ` · 缓冲 ${buf.readable}` : '';
    const prefix = c.max < total ? `保留 ${total} 行 · ` : '';
    $('#logStats').textContent = `${prefix}显示 ${c.shown} / 共 ${total} 行${size}`;
  }

  /** 批量把新行塞进 DOM，超过上限时裁掉最老的，避免长时间跑卡死 */
  function appendLogRows(list) {
    const view = $('#logView');
    const atBottom = view.scrollHeight - view.scrollTop - view.clientHeight < 60;
    const frag = document.createDocumentFragment();
    let shownAdd = 0;
    for (const e of list) {
      if (!logMatchesQuery(e)) continue;
      const wrap = document.createElement('div');
      wrap.innerHTML = logRowHTML(e);
      frag.appendChild(wrap.firstChild);
      shownAdd++;
    }
    if (shownAdd) {
      view.appendChild(frag);
      state.logs.shown += shownAdd;
    }
    while (view.childElementCount > state.logs.max) {
      const first = view.firstChild;
      if (!first.classList.contains('filtered-out')) state.logs.shown--;
      view.removeChild(first);
    }
    renderLogStats();
    syncLogEmpty();
    if (atBottom && $('#logAuto').checked) view.scrollTop = view.scrollHeight;
  }

  async function reloadLogs() {
    const c = state.logs;
    pauseLogStream(true);
    c.entries = [];
    c.shown = 0;
    $('#logView').innerHTML = '';
    $('#logEmpty').hidden = false;
    $('#logEmpty').textContent = '正在读取日志…';
    try {
      const params = new URLSearchParams({ buffer: c.buffer, level: c.level, lines: '800' });
      if (c.tag) params.set('tag', c.tag);
      const data = await api('/api/logs/snapshot?' + params);
      const lines = data.lines || [];
      c.entries = lines.slice(-c.max);
      appendLogRows(c.entries);
      $('#logEmpty').hidden = c.shown > 0;
      if (!c.shown) $('#logEmpty').textContent = '缓冲区里暂时没有匹配的日志';
    } catch (e) {
      $('#logEmpty').hidden = false;
      $('#logEmpty').textContent = '读取日志失败：' + e.message;
    }
    startLogStream();
  }

  function logQueryString() {
    const c = state.logs;
    const params = new URLSearchParams({ buffer: c.buffer, level: c.level });
    if (c.tag) params.set('tag', c.tag);
    return params.toString();
  }

  async function startLogStream() {
    const c = state.logs;
    if (c.running || !state.current) return;
    stopLogStream();
    c.running = true;
    c.ctl = new AbortController();
    $('#btnLogToggle').textContent = '暂停';
    let pending = [];
    let scheduled = false;

    const flush = () => {
      scheduled = false;
      if (!pending.length) return;
      const batch = pending;
      pending = [];
      c.entries.push(...batch);
      if (c.entries.length > c.max) c.entries.splice(0, c.entries.length - c.max);
      appendLogRows(batch);
    };

    try {
      await streamNDJSON('/api/logs/stream?' + logQueryString(), {}, (ev) => {
        if (ev.type === 'line' && ev.entry) {
          pending.push(ev.entry);
          if (!scheduled) {
            scheduled = true;
            requestAnimationFrame(flush);
          }
        } else if (ev.type === 'error') {
          toast('日志流中断：' + ev.message, 'err');
        }
      }, c.ctl.signal);
      if (c.running) {
        c.running = false;
        $('#btnLogToggle').textContent = '继续';
      }
    } catch (e) {
      if (e.name === 'AbortError') return;
      c.running = false;
      $('#btnLogToggle').textContent = '继续';
      $('#logEmpty').hidden = state.logs.shown > 0;
      if (!state.logs.shown) $('#logEmpty').textContent = '日志流失败：' + e.message;
      toast('日志流失败：' + e.message, 'err');
    }
  }

  function stopLogStream() {
    const c = state.logs;
    if (c.ctl) {
      c.ctl.abort();
      c.ctl = null;
    }
    c.running = false;
  }

  function pauseLogStream(silent) {
    if (!state.logs.running) return;
    stopLogStream();
    $('#btnLogToggle').textContent = '继续';
    if (!silent) toast('已暂停，日志不再刷新');
  }

  function toggleLogStream() {
    if (state.logs.running) pauseLogStream(false);
    else startLogStream();
  }

  function applyLogQueryFilter() {
    const q = state.logs.q;
    const view = $('#logView');
    let shown = 0;
    for (const row of view.children) {
      const text = row.textContent.toLowerCase();
      const hit = !q || text.includes(q);
      row.classList.toggle('filtered-out', !hit);
      if (hit) shown++;
    }
    state.logs.shown = shown;
    renderLogStats();
    syncLogEmpty();
  }

  function saveLogFile() {
    const c = state.logs;
    if (!c.entries.length) return toast('还没有日志可保存', 'err');
    const text = c.entries
      .map((e) => (e.raw ? e.raw : `${e.time} ${e.pid} ${e.tid} ${e.level} ${e.tag}: ${e.msg}`))
      .join('\n');
    const d = new Date();
    const pad = (x) => String(x).padStart(2, '0');
    const name = `logcat-${c.buffer}-${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}${pad(d.getSeconds())}.log`;
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    toast('已保存 ' + name, 'ok');
  }

  async function clearDeviceLogs() {
    if (!state.current) return toast('请先连接设备', 'err');
    const label = state.logs.buffer;
    if (!confirm(`确认清空手机上的 ${label} 缓冲区日志？\n清空后原有日志不可恢复。`)) return;
    try {
      await postJSON('/api/logs/clear', { buffer: label });
      state.logs.entries = [];
      state.logs.shown = 0;
      $('#logView').innerHTML = '';
      $('#logEmpty').hidden = false;
      $('#logEmpty').textContent = '缓冲已清空，等待新日志…';
      renderLogStats();
      toast('已清空 ' + label + ' 缓冲区', 'ok');
    } catch (e) {
      toast('清空失败：' + e.message, 'err');
    }
  }

  // ---------- 实时屏幕（投屏） ----------
  async function loadCast() {
    if (!state.current) {
      $('#castFoot').textContent = '未连接设备';
      return;
    }
    recSync();
    recStartPoll();
    loadRecFiles();
    loadScreenRecList();
    recScreenTick().then(() => {
      if (state.screenRec.running) startScreenRecTimer();
    });
    try {
      const meta = await api('/api/device/screen/meta');
      const smoothOpt = $('#castMode').querySelector('option[value="smooth"]');
      if (!meta.smooth) {
        smoothOpt.disabled = true;
        smoothOpt.textContent = '流畅（本机未装 ffmpeg，不可用）';
        if ($('#castMode').value === 'smooth') $('#castMode').value = 'quality';
      }
      $('#castFoot').textContent = `流畅模式：${meta.smoothHint}${meta.smooth ? '' : '（不可用）'} · 省资源模式：${meta.quality}`;
    } catch (e) {
      $('#castFoot').textContent = '读取投屏能力失败：' + e.message;
    }
  }

  function castStreamURL() {
    const mode = $('#castMode').value;
    const w = $('#castWidth').value;
    const fps = $('#castFps').value;
    return `/api/device/screen/stream?mode=${mode}&w=${w}&q=75&fps=${fps}&t=${Date.now()}`;
  }

  const CRLFCRLF = [13, 10, 13, 10];

  function indexOfBytes(buf, pat, from = 0) {
    outer: for (let i = from; i <= buf.length - pat.length; i++) {
      for (let j = 0; j < pat.length; j++) if (buf[i + j] !== pat[j]) continue outer;
      return i;
    }
    return -1;
  }

  /**
   * 按边界从 MJPEG 字节流里切帧。Chrome 的 <img> 对 chunked 的
   * multipart/x-mixed-replace 不做增量渲染，所以由前端自己解析。
   */
  function castFeed(c, chunk, onFrame) {
    const merged = new Uint8Array(c.buf.length + chunk.length);
    merged.set(c.buf);
    merged.set(chunk, c.buf.length);
    c.buf = merged;
    for (;;) {
      const head = indexOfBytes(c.buf, CRLFCRLF);
      if (head < 0) return;
      const header = String.fromCharCode.apply(null, c.buf.subarray(0, head));
      const m = /Content-Length:\s*(\d+)/i.exec(header);
      const body = head + 4;
      if (!m) {
        c.buf = c.buf.subarray(body);
        continue;
      }
      const len = Number(m[1]);
      if (c.buf.length < body + len) return; // 这一帧还没凑齐
      const frame = c.buf.slice(body, body + len);
      c.buf = c.buf.subarray(body + len);
      onFrame(frame);
    }
  }

  async function castDraw(c, frame) {
    if (c.busy) return; // 解码跟不上时丢帧，保证低延迟
    c.busy = true;
    try {
      const bmp = await createImageBitmap(new Blob([frame], { type: 'image/jpeg' }));
      const cv = $('#castCanvas');
      if (cv.width !== bmp.width || cv.height !== bmp.height) {
        cv.width = bmp.width;
        cv.height = bmp.height;
      }
      cv.getContext('2d').drawImage(bmp, 0, 0);
      bmp.close();
      c.frames++;
      if (!c.painted) {
        c.painted = true;
        cv.hidden = false;
        $('#castPlaceholder').hidden = true;
      }
    } catch (_) {
      /* 单帧解不出来就跳过 */
    } finally {
      c.busy = false;
    }
  }

  async function startCast() {
    if (!state.current) return toast('请先连接设备', 'err');
    const c = state.cast;
    if (c.running) return;
    c.running = true;
    c.frames = 0;
    c.busy = false;
    c.painted = false;
    c.buf = new Uint8Array(0);
    c.t0 = Date.now();
    c.ctl = new AbortController();

    $('#castStatus').textContent = '连接中…';
    $('#btnCastStart').disabled = true;
    $('#btnCastStop').disabled = false;
    $('#castCanvas').hidden = true;
    $('#castPlaceholder').hidden = false;
    $('#castPlaceholder').textContent = '正在连接手机…';

    c.timer = setInterval(() => {
      const secs = Math.max(1, Math.round((Date.now() - c.t0) / 1000));
      $('#castStatus').textContent = `投屏中 · ${c.frames} 帧 · ${(c.frames / secs).toFixed(1)} fps · ${secs}s`;
    }, 1000);

    try {
      const res = await fetch(castStreamURL(), { signal: c.ctl.signal, cache: 'no-store' });
      if (!res.ok) {
        let msg = res.statusText;
        try { msg = (JSON.parse(await res.text()).error) || msg; } catch (_) {}
        throw new Error(msg);
      }
      const reader = res.body.getReader();
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        castFeed(c, value, (frame) => castDraw(c, frame));
      }
      if (c.running) stopCast(true), castNotice('连接已结束，可重新点「开始投屏」');
    } catch (e) {
      if (!c.running || e.name === 'AbortError') return;
      stopCast(true);
      castNotice('投屏失败：' + e.message + '（确认手机已授权 USB 调试，且没有其他投屏占用）');
      toast('投屏失败：' + e.message, 'err');
    }
  }

  function castNotice(text) {
    $('#castCanvas').hidden = true;
    $('#castPlaceholder').hidden = false;
    $('#castPlaceholder').textContent = text;
  }

  function stopCast(silent) {
    const c = state.cast;
    if (!c.running) return;
    castFocusKeys(false);
    c.running = false;
    clearInterval(c.timer);
    c.timer = null;
    if (c.ctl) { c.ctl.abort(); c.ctl = null; } // 断开推流，服务端随请求结束停止采屏
    c.buf = new Uint8Array(0);
    $('#castStatus').textContent = '未开始';
    $('#btnCastStart').disabled = false;
    $('#btnCastStop').disabled = true;
    castNotice('已停止投屏');
    if (!silent) toast('已停止投屏');
  }

  function toggleCastFull() {
    const stage = $('#castStage');
    const on = stage.classList.toggle('full');
    document.body.classList.toggle('cast-full', on);
    $('#btnCastFull').textContent = on ? '退出全屏' : '全屏';
  }

  // ---------- 投屏页的鼠标 / 键盘控制 ----------
  const CAST_KEYS = {
    Enter: 'ENTER',
    Backspace: 'DEL',
    Delete: 'FORWARD_DEL',
    Escape: 'BACK',
    Tab: 'TAB',
    ArrowUp: 'UP',
    ArrowDown: 'DOWN',
    ArrowLeft: 'LEFT',
    ArrowRight: 'RIGHT',
    Home: 'MOVE_HOME',
    End: 'MOVE_END',
    PageUp: 'PAGE_UP',
    PageDown: 'PAGE_DOWN',
  };

  function castControlOn() {
    const el = $('#castControl');
    return !!(el && el.checked) && state.cast.painted && state.cast.running;
  }

  // 归一化坐标：canvas 位图与 CSS 尺寸等比，直接按显示区域换算
  function castPoint(ev) {
    const cv = $('#castCanvas');
    const r = cv.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    return {
      nx: Math.min(1, Math.max(0, (ev.clientX - r.left) / r.width)),
      ny: Math.min(1, Math.max(0, (ev.clientY - r.top) / r.height)),
      fw: cv.width,
      fh: cv.height,
    };
  }

  let castErrAt = 0;
  function castInputFailed(e) {
    const now = Date.now();
    if (now - castErrAt < 2000) return; // 连续拖动时别刷屏
    castErrAt = now;
    toast('操作手机失败：' + e.message, 'err');
  }

  function castSend(path, body) {
    if (!state.current) return;
    postJSON(path, body).catch(castInputFailed);
  }

  function castFocusKeys(focus) {
    const keys = $('#castKeys');
    if (!keys) return;
    if (focus && castControlOn()) {
      keys.focus({ preventScroll: true });
      $('#castCanvas').classList.add('controlling');
    } else {
      keys.blur();
      $('#castCanvas').classList.remove('controlling');
    }
  }

  function bindCastInput() {
    const stage = $('#castStage');
    const cv = $('#castCanvas');
    const keys = $('#castKeys');
    let drag = null;
    let wheelAcc = 0;
    let wheelPoint = null;
    let wheelTimer = null;

    stage.addEventListener('pointerdown', (ev) => {
      if (!castControlOn() || ev.target !== cv) return;
      ev.preventDefault();
      castFocusKeys(true);
      const p = castPoint(ev);
      if (!p) return;
      if (ev.button === 2) { // 右键 = 返回
        castSend('/api/device/key', { key: 'BACK' });
        return;
      }
      if (ev.button === 1) { // 中键 = 桌面
        castSend('/api/device/key', { key: 'HOME' });
        return;
      }
      if (ev.button !== 0) return;
      drag = { x0: p.nx, y0: p.ny, x1: p.nx, y1: p.ny, t0: Date.now(), moved: false, fw: p.fw, fh: p.fh };
      cv.setPointerCapture(ev.pointerId);
    });

    stage.addEventListener('pointermove', (ev) => {
      if (!drag || !castControlOn()) return;
      const p = castPoint(ev);
      if (!p) return;
      drag.x1 = p.nx;
      drag.y1 = p.ny;
      // 阈值按设备像素算：手势抖动 8 像素以内仍算点击
      if (Math.abs(p.nx - drag.x0) * drag.fw > 8 || Math.abs(p.ny - drag.y0) * drag.fh > 8) drag.moved = true;
    });

    const releaseDrag = (ev) => {
      if (!drag) return;
      const d = drag;
      drag = null;
      if (!castControlOn()) return;
      const p = ev && ev.clientX != null ? castPoint(ev) : null;
      if (p) { d.x1 = p.nx; d.y1 = p.ny; }
      if (!d.moved) {
        castSend('/api/device/tap', { nx: d.x0, ny: d.y0, fw: d.fw, fh: d.fh });
        return;
      }
      const duration = Math.min(1500, Math.max(80, Date.now() - d.t0));
      castSend('/api/device/swipe', { nx1: d.x0, ny1: d.y0, nx2: d.x1, ny2: d.y1, fw: d.fw, fh: d.fh, duration });
    };
    stage.addEventListener('pointerup', releaseDrag);
    stage.addEventListener('pointercancel', releaseDrag);

    stage.addEventListener('contextmenu', (ev) => {
      if (castControlOn()) ev.preventDefault();
    });

    // 滚轮：80ms 窗口内的滚动量合并成一次滑动，避免一格滚轮刷出一条命令
    const flushWheel = () => {
      wheelTimer = null;
      const delta = wheelAcc;
      const p = wheelPoint;
      wheelAcc = 0;
      wheelPoint = null;
      if (!delta || !p || !castControlOn()) return;
      const distance = Math.min(0.5, Math.max(0.1, Math.abs(delta) / 800));
      castSend('/api/device/scroll', { nx: p.nx, ny: p.ny, fw: p.fw, fh: p.fh, delta, distance });
    };
    stage.addEventListener(
      'wheel',
      (ev) => {
        if (!castControlOn()) return;
        ev.preventDefault();
        const p = castPoint(ev);
        if (!p) return;
        wheelAcc += ev.deltaY;
        wheelPoint = p;
        if (!wheelTimer) wheelTimer = setTimeout(flushWheel, 80);
      },
      { passive: false }
    );

    // 键盘：先点画面让隐藏输入框拿到焦点，再转发到手机
    keys.addEventListener('keydown', (ev) => {
      if (!castControlOn()) return;
      if (ev.isComposing) return;
      const combo = ev.ctrlKey || ev.metaKey || ev.altKey;
      if (combo) {
        const name = (ev.key || '').toUpperCase();
        if (/^[A-Z0-9]$/.test(name)) {
          const mods = [];
          if (ev.ctrlKey) mods.push('CTRL');
          if (ev.altKey) mods.push('ALT');
          if (ev.metaKey) mods.push('META');
          if (ev.shiftKey) mods.push('SHIFT');
          ev.preventDefault();
          castSend('/api/device/key', { keys: mods.concat(name) });
        }
        return;
      }
      const mapped = CAST_KEYS[ev.key];
      if (mapped) {
        ev.preventDefault();
        castSend('/api/device/key', { key: mapped });
      }
    });

    // 普通字符（含输入法上屏的中文）走 input 事件，发完清空
    keys.addEventListener('input', () => {
      const text = keys.value;
      keys.value = '';
      if (!text || !castControlOn()) return;
      castSend('/api/device/text', { text });
    });
  }

  // ---------- 操作录制（投屏操作 → adb shell 脚本 → 重放） ----------

  function recLineEl(line) {
    const el = document.createElement('div');
    const isSleep = line.startsWith('sleep ');
    const isNote = line.startsWith('#');
    el.className = 'rec-line' + (isSleep ? ' rec-sleep' : isNote ? ' rec-note' : '');
    el.textContent = isSleep || isNote ? line : 'adb shell ' + line;
    return el;
  }

  function recAppend(lines) {
    if (!lines || !lines.length) return;
    const box = $('#recScript');
    const stick = box.scrollHeight - box.scrollTop - box.clientHeight < 64;
    lines.forEach((l) => box.appendChild(recLineEl(l)));
    rec.rendered += lines.length;
    if (stick) box.scrollTop = box.scrollHeight;
    $('#recEmpty').hidden = rec.rendered > 0;
  }

  function recClearLocal() {
    $('#recScript').innerHTML = '';
    rec.rendered = 0;
    rec.total = 0;
    rec.steps = 0;
    $('#recEmpty').hidden = false;
    $('#recEmpty').textContent = '开始录制后，这里会实时出现对应的 adb shell 脚本；停止后可保存，下次一键重放。';
  }

  function recUpdateUI() {
    const live = rec.recording;
    $('#btnRecStart').disabled = live;
    $('#btnRecStop').disabled = !live;
    $('#btnRecSave').disabled = rec.rendered === 0;
    $('#btnRecDownload').disabled = rec.rendered === 0;
    $('#btnRecReplay').disabled = rec.rendered === 0 || rec.replaying;
    const st = $('#recState');
    if (live) st.textContent = `录制中 · ${rec.steps} 步`;
    else if (rec.rendered) st.textContent = `已停止 · ${rec.steps} 步`;
    else st.textContent = '未录制';
    st.classList.toggle('rec-live', live && !rec.replaying);
  }

  async function recSync() {
    if (!state.current) return;
    try {
      const data = await api('/api/record/state?since=' + rec.rendered);
      if ((data.total || 0) < rec.rendered) recClearLocal(); // 服务端被清空过
      rec.recording = !!data.recording;
      rec.steps = data.steps || 0;
      rec.total = data.total || 0;
      recAppend(data.lines);
      recUpdateUI();
    } catch (e) {
      /* 轮询失败静默，下次再试 */
    }
  }

  function recStartPoll() {
    if (rec.timer) return;
    rec.timer = setInterval(recSync, 600);
  }

  function recStopPoll() {
    if (!rec.timer) return;
    clearInterval(rec.timer);
    rec.timer = 0;
  }

  async function recStart() {
    if (!state.current) {
      toast('先连接手机', 'err');
      return;
    }
    try {
      const r = await postJSON('/api/record/start', {});
      recClearLocal();
      rec.recording = true;
      recUpdateUI();
      recStartPoll();
      toast(`开始录制 · 分辨率 ${r.w}x${r.h}`, 'ok');
    } catch (e) {
      toast('开始录制失败：' + e.message, 'err');
    }
  }

  async function recStop() {
    try {
      await postJSON('/api/record/stop', {});
      rec.recording = false;
      recUpdateUI();
      await recSync();
      toast(`录制已停止，共 ${rec.steps} 步`, 'ok');
    } catch (e) {
      toast('停止录制失败：' + e.message, 'err');
    }
  }

  async function recReset() {
    try {
      await postJSON('/api/record/reset', {});
      recClearLocal();
      rec.recording = false;
      recUpdateUI();
    } catch (e) {
      toast('清空失败：' + e.message, 'err');
    }
  }

  async function recSave() {
    const def = 'record-' + new Date().toISOString().slice(0, 19).replace(/[-:T]/g, '').slice(0, 14);
    const name = prompt('保存为脚本名（可用英文/数字/下划线）', def);
    if (!name) return;
    try {
      const r = await postJSON('/api/record/save', { name });
      toast(`已保存为 ${r.name}.sh`, 'ok');
      loadRecFiles();
    } catch (e) {
      toast('保存失败：' + e.message, 'err');
    }
  }

  async function recReplay(payload) {
    if (rec.replaying) return;
    rec.replaying = true;
    recUpdateUI();
    const stateEl = $('#recState');
    try {
      await streamNDJSON(
        '/api/record/replay',
        { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload || {}) },
        (ev) => {
          if (ev.type === 'start') stateEl.textContent = `重放中 0/${ev.total}`;
          else if (ev.type === 'progress') stateEl.textContent = `重放中 ${ev.done}/${ev.total}`;
          else if (ev.type === 'list') { /* ignore */ }
          else if (ev.type === 'error') toast('重放中断：' + ev.message, 'err');
          else if (ev.type === 'done') toast(`重放完成：${ev.result.steps} 步`, 'ok');
        }
      );
    } catch (e) {
      if (e.name !== 'AbortError') toast('重放失败：' + e.message, 'err');
    } finally {
      rec.replaying = false;
      recUpdateUI();
      recSync();
    }
  }

  async function loadRecFiles() {
    const box = $('#recFiles');
    try {
      const data = await api('/api/record/files');
      if (!data.files || !data.files.length) {
        box.innerHTML = '<p class="empty">还没有保存的脚本</p>';
        return;
      }
      box.innerHTML = data.files
        .map(
          (f) => `<div class="rec-file" data-name="${esc(f.name)}">
            <div class="rec-file-main">
              <span class="rec-file-name" title="${esc(f.name)}">${esc(f.name)}</span>
              <span class="muted">${f.steps} 步 · ${esc(f.mtime)}</span>
            </div>
            <div class="rec-file-acts">
              <button class="btn ghost sm" data-act="play">重放</button>
              <button class="btn ghost sm" data-act="get">下载</button>
              <button class="btn ghost sm" data-act="del">删除</button>
            </div>
          </div>`
        )
        .join('');
    } catch (e) {
      box.textContent = '读取脚本列表失败：' + e.message;
    }
  }

  function initRecordUI() {
    $('#btnRecStart').onclick = recStart;
    $('#btnRecStop').onclick = recStop;
    $('#btnRecClear').onclick = recReset;
    $('#btnRecSave').onclick = recSave;
    $('#btnRecReplay').onclick = () => recReplay({});
    $('#btnRecDownload').onclick = () => {
      location.href = '/api/record/script?download=1';
    };
    $('#recFiles').addEventListener('click', async (ev) => {
      const btn = ev.target.closest('button[data-act]');
      if (!btn) return;
      const row = btn.closest('.rec-file');
      const name = row && row.dataset.name;
      if (!name) return;
      if (btn.dataset.act === 'play') recReplay({ file: name });
      else if (btn.dataset.act === 'get') location.href = '/api/record/script?download=1&file=' + encodeURIComponent(name);
      else if (btn.dataset.act === 'del') {
        if (!confirm(`删除脚本 ${name}.sh？`)) return;
        try {
          await postJSON('/api/record/delete', { name });
          toast('已删除 ' + name, 'ok');
          loadRecFiles();
        } catch (e) {
          toast('删除失败：' + e.message, 'err');
        }
      }
    });
    recUpdateUI();
  }

  function castScreenshot() {
    if (!state.current) return toast('请先连接设备', 'err');
    const a = document.createElement('a');
    a.href = '/api/device/screenshot?download=1&t=' + Date.now();
    a.download = '';
    document.body.appendChild(a);
    a.click();
    a.remove();
  }

  // ---------- 启动 ----------
  (async function init() {
    await loadState();
    state.loaded.overview = true;
    loadOverview();
    setInterval(loadState, 20000);
  })();
})();
