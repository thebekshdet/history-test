// JADY: фронт, подключённый к бэкенду. Все данные — с сервера (/api/*), ответов на клиенте нет.
'use strict';

/* ---------- Иконки ---------- */
const ICONS = {
  home:'<path d="M3 11l9-7 9 7v9a1 1 0 0 1-1 1h-5v-6h-6v6H4a1 1 0 0 1-1-1z"/>',
  test:'<rect x="5" y="3" width="14" height="18" rx="2"/><path d="M9 8h6M9 12h6M9 16h3"/>',
  trophy:'<path d="M8 4h8v5a4 4 0 0 1-8 0zM8 6H5a3 3 0 0 0 3 4M16 6h3a3 3 0 0 1-3 4M12 13v4M8 21h8M10 17h4"/>',
  book:'<path d="M4 5a2 2 0 0 1 2-2h13v16H6a2 2 0 0 0-2 2zM4 19V5"/>',
  map:'<path d="M9 4L3 6v14l6-2 6 2 6-2V4l-6 2zM9 4v14M15 6v14"/>',
  cube:'<path d="M12 3l8 4.5v9L12 21l-8-4.5v-9zM12 12l8-4.5M12 12L4 7.5M12 12v9"/>',
  user:'<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  gear:'<circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M4.2 4.2l2.1 2.1M17.7 17.7l2.1 2.1M2 12h3M19 12h3M4.2 19.8l2.1-2.1M17.7 6.3l2.1-2.1"/>',
  clock:'<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
};
const svg = n => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">${ICONS[n]||''}</svg>`;
document.querySelectorAll('[data-icon]').forEach(el => el.outerHTML = svg(el.dataset.icon));

/* ---------- Помощники ---------- */
const $ = id => document.getElementById(id);
// esc: всё, что пришло с сервера (логины, тексты), вставляем только через него — защита от XSS
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const fmtNum = n => Number(n || 0).toLocaleString('ru-RU');
const plural = (n, one, few, many) => { const m10 = n % 10, m100 = n % 100; return m10 === 1 && m100 !== 11 ? one : m10 >= 2 && m10 <= 4 && (m100 < 10 || m100 >= 20) ? few : many; };
const ago = t => { const d = (Date.now() - new Date(t)) / 1000; if (d < 60) return 'только что'; if (d < 3600) return `${Math.floor(d/60)} мин назад`; if (d < 86400) return `${Math.floor(d/3600)} ч назад`; const days = Math.floor(d/86400); return days === 1 ? 'вчера' : `${days} ${plural(days,'день','дня','дней')} назад`; };

async function api(method, url, body) {
  const opt = { method, headers: {} };
  if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
  const res = await fetch(url, opt);
  const data = await res.json().catch(() => ({}));
  if (res.status === 401 && !url.startsWith('/api/auth/')) { showAuth(); throw new Error('нужно войти'); }
  if (!res.ok) { const e = new Error(data.error || `ошибка ${res.status}`); e.status = res.status; throw e; }
  return data;
}

let toastTimer;
function toast(msg, ms = 2600) { const t = $('toast'); t.textContent = msg; t.classList.add('show'); clearTimeout(toastTimer); toastTimer = setTimeout(() => t.classList.remove('show'), ms); }

const prefs = JSON.parse(localStorage.getItem('jady.prefs') || '{"timer":true,"sound":false}');
const savePrefs = () => localStorage.setItem('jady.prefs', JSON.stringify(prefs));

/* ---------- Состояние ---------- */
let me = null, ranks = [], eras = null;

/* ---------- Вход ---------- */
let authMode = 'login';
function showAuth() { $('app').hidden = true; $('auth').hidden = false; $('authUser').focus(); }
$('authTabs').addEventListener('click', e => {
  const b = e.target.closest('button'); if (!b) return;
  authMode = b.dataset.mode;
  $('authTabs').querySelectorAll('button').forEach(x => x.classList.toggle('on', x === b));
  $('authBtn').textContent = authMode === 'login' ? 'Войти' : 'Создать аккаунт';
  $('authHint').hidden = authMode === 'login';
  $('authPass').autocomplete = authMode === 'login' ? 'current-password' : 'new-password';
  $('authErr').textContent = '';
});
$('authForm').addEventListener('submit', async e => {
  e.preventDefault();
  $('authBtn').disabled = true; $('authErr').textContent = '';
  try {
    await api('POST', `/api/auth/${authMode}`, { username: $('authUser').value.trim(), password: $('authPass').value });
    $('authPass').value = '';
    await boot();
  } catch (err) { $('authErr').textContent = err.message; }
  finally { $('authBtn').disabled = false; }
});
$('logout').onclick = async () => { await api('POST', '/api/auth/logout', {}).catch(() => {}); me = null; showAuth(); };

/* ---------- Запуск ---------- */
async function boot() {
  try { me = await api('GET', '/api/me'); } catch { return; }
  if (!ranks.length) ranks = await api('GET', '/api/ranks');
  $('auth').hidden = true; $('app').hidden = false;
  renderShell();
  route();
}

function nextRank(rating) { return ranks.find(r => r.min > rating); }
function rankProgress(rating) {
  const cur = [...ranks].reverse().find(r => rating >= r.min) || ranks[0];
  const nxt = nextRank(rating);
  if (!nxt) return 100;
  const base = cur.min === 0 ? 900 : cur.min; // Бронза начинается с нуля, но стартуют все с 1000
  return Math.max(0, Math.min(100, Math.round((rating - base) / (nxt.min - base) * 100)));
}

function renderShell() {
  $('sideRank').textContent = `${me.rank.icon} ${me.rank.name}`;
  $('sideRating').textContent = `рейтинг ${fmtNum(me.rating)}`;
}

/* ---------- Главная ---------- */
async function pageHome() {
  const hour = new Date().getHours();
  const hi = hour < 12 ? 'Доброе утро' : hour < 18 ? 'Добрый день' : 'Добрый вечер';
  $('hello').textContent = `${hi}, ${me.username}`;
  const nxt = nextRank(me.rating), p = rankProgress(me.rating);
  $('heroRank').textContent = `${me.rank.icon} ${me.rank.name} · ${fmtNum(me.rating)}`;
  $('heroNext').textContent = nxt ? `До ранга «${nxt.name}» — ${nxt.min - me.rating} очков рейтинга.` : 'Высший ранг. Удержи его!';
  $('heroBar').style.width = p + '%';
  $('heroRing').style.setProperty('--p', p); $('heroRingTxt').textContent = p + '%';

  const [st, hist] = await Promise.all([api('GET', '/api/me/stats'), api('GET', '/api/quiz/history')]);
  $('stAvg').textContent = st.avg_correct_last5 ? `${st.avg_correct_last5.toFixed(1)} / 10` : '—';
  $('stStreak').textContent = `${st.day_streak} ${plural(st.day_streak,'день','дня','дней')}`;
  $('stStreakBest').textContent = `рекорд: ${st.best_day_streak}`;
  $('stGames').textContent = fmtNum(me.stats.games);
  $('stWeek').textContent = `+${st.games_week} за неделю`;
  $('stRating').textContent = fmtNum(me.rating);
  $('stPlace').textContent = st.rating_place ? `#${st.rating_place} в рейтинге` : 'сыграй ранговый матч';

  $('weakTopics').innerHTML = st.by_type.length
    ? st.by_type.slice(0, 4).map(t => `<div><div class="row between small"><span>${esc(t.name)}</span><span class="muted">${t.accuracy}% · ${t.answers} отв.</span></div><div class="bar"><i style="width:${t.accuracy}%"></i></div></div>`).join('')
    : '<div class="empty">Пройди первый тест — здесь появятся слабые места.</div>';
  $('recent').innerHTML = historyRows(hist.slice(0, 4)) || '<div class="empty">Пока нет тестов.</div>';
}

function historyRows(list) {
  return list.filter(h => h.status !== 'active').map(h => {
    const d = h.rating_before != null && h.rating_after != null ? h.rating_after - h.rating_before : null;
    const tag = h.mode === 'ranked'
      ? `<span class="tag ${d > 0 ? 'gold' : ''}">${d > 0 ? 'Победа +' + d : d < 0 ? 'Поражение ' + d : '±0'}</span>`
      : `<span class="tag">${h.correct} / ${h.total}</span>`;
    return `<a href="#result/${esc(h.id)}" class="row between"><div><div>${h.mode === 'ranked' ? 'Ранговый матч' : 'Тренировка'}${h.status === 'abandoned' ? ' · брошен' : ''}</div><div class="tiny muted">${ago(h.started_at)} · ${fmtNum(h.score)} очков</div></div>${tag}</a>`;
  }).join('');
}

/* ---------- Квиз ---------- */
const TYPE_LABEL = { order: 'Хронология', year: 'Даты', ruler: 'Правители', map: 'География' };
const Q = { id: null, mode: null, total: 10, cur: null, timer: null, deadline: 0, results: {}, map: null, marker: null, pick: null, busy: false };

document.addEventListener('click', e => { const s = e.target.closest('[data-start]'); if (s) { e.preventDefault(); startQuiz(s.dataset.start); } });

async function startQuiz(mode) {
  try {
    const st = await api('POST', '/api/quiz/start', { mode });
    Object.assign(Q, { id: st.id, mode, total: st.total, results: {}, busy: false });
    if (st.resumed) toast('У тебя есть незаконченный ранговый матч — продолжаем его');
    location.hash = 'quiz';
  } catch (err) { toast(err.message); }
}

async function pageQuiz() {
  if (!Q.id) { location.hash = 'tests'; return; }
  $('qTitle').textContent = Q.mode === 'ranked' ? 'Ранговый матч' : 'Тренировка';
  $('qSub').textContent = Q.mode === 'ranked' ? 'Рейтинг изменится по итогам матча. Не уходи со вкладки.' : 'Очки идут в профиль, рейтинг не меняется.';
  $('qRule').textContent = Q.mode === 'ranked' ? 'Третий уход со вкладки — поражение. Брошенный матч засчитывается поражением.' : 'Можно закрыть и начать новую тренировку в любой момент.';
  $('qBox').hidden = false; $('qResult').hidden = true;
  await loadQuestion();
}

async function loadQuestion() {
  clearInterval(Q.timer);
  let q;
  try { q = await api('GET', `/api/quiz/${Q.id}/question`); } catch (err) { toast(err.message); return; }
  for (const t of q.timed_out || []) { Q.results[t.index] = false; toast('Время вышло — вопрос засчитан неверным'); }
  if (q.finished) { return showResult(); }
  Q.cur = q.question; Q.pick = null; Q.busy = false;
  $('qScore').textContent = `${fmtNum(q.score)} очков`;
  $('qStreak').textContent = q.streak > 1 ? `🔥 серия: ${q.streak}` : '';
  $('qMeta').textContent = `Вопрос ${Q.cur.index + 1} из ${Q.cur.total}`;
  $('qType').textContent = TYPE_LABEL[Q.cur.type] || '';
  $('qText').textContent = Q.cur.prompt;
  $('qHint').textContent = Q.cur.hint ? `Дата: ${Q.cur.hint}` : '';
  $('qFeedback').hidden = true; $('qNext').hidden = true;
  renderDots();

  const isMap = Q.cur.type === 'map';
  $('qMapWrap').hidden = !isMap; $('qSubmit').hidden = !isMap; $('qSubmit').disabled = true;
  $('qOpts').innerHTML = isMap ? '' : Q.cur.options.map((o, k) =>
    `<button class="opt" data-id="${esc(o.id)}"><b>${'ABCD'[k]}</b><span>${esc(o.text)}</span></button>`).join('');
  if (isMap) setupQuizMap();

  Q.deadline = Date.now() + q.remaining_ms;
  tick(); Q.timer = setInterval(tick, 250);
}

function tick() {
  const left = Math.max(0, Q.deadline - Date.now()), limit = (Q.cur?.limit_sec || 20) * 1000;
  $('qTimer').textContent = prefs.timer ? `0:${String(Math.ceil(left / 1000)).padStart(2, '0')}` : '—';
  $('qTimerBar').style.width = (left / limit * 100) + '%';
  if (left <= 0 && !Q.busy) {
    clearInterval(Q.timer);
    // сервер сам засчитает просроченный вопрос; ждём запас сети и берём следующий
    setTimeout(loadQuestion, 2300);
  }
}

function renderDots() {
  $('qDots').innerHTML = Array.from({ length: Q.total }, (_, k) => {
    const r = Q.results[k], cur = Q.cur && k === Q.cur.index;
    return `<div class="dot ${cur ? 'cur' : ''} ${r === true ? 'ok' : r === false ? 'bad' : ''}">${k + 1}</div>`;
  }).join('');
}

function setupQuizMap() {
  if (!Q.map) {
    Q.map = L.map('qMap', { worldCopyJump: true }).setView([48, 68], 4);
    L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 10, attribution: '© OpenStreetMap' }).addTo(Q.map);
    Q.map.on('click', e => {
      if (Q.busy || Q.cur?.type !== 'map') return;
      Q.pick = e.latlng;
      if (Q.marker) Q.marker.setLatLng(e.latlng); else Q.marker = L.marker(e.latlng).addTo(Q.map);
      $('qSubmit').disabled = false;
    });
  }
  Q.map.eachLayer(l => { if (!(l instanceof L.TileLayer)) Q.map.removeLayer(l); });
  Q.marker = null;
  Q.map.setView([48, 68], 4);
  setTimeout(() => Q.map.invalidateSize(), 50);
}

$('qOpts').addEventListener('click', e => { const b = e.target.closest('.opt'); if (b && !Q.busy) answer({ option_id: b.dataset.id }, b); });
$('qSubmit').onclick = () => { if (Q.pick && !Q.busy) answer({ lat: Q.pick.lat, lng: Q.pick.lng }); };
$('qNext').onclick = () => (Q.finished ? showResult(Q.lastResult) : loadQuestion());

async function answer(body, btn) {
  Q.busy = true; clearInterval(Q.timer);
  let a;
  try { a = await api('POST', `/api/quiz/${Q.id}/answer`, { index: Q.cur.index, ...body }); }
  catch (err) { toast(err.message); Q.busy = false; if (err.status === 409) loadQuestion(); return; }
  Q.results[Q.cur.index] = a.correct; renderDots();
  if (prefs.sound) beep(a.correct);

  document.querySelectorAll('#qOpts .opt').forEach(o => {
    o.disabled = true;
    if (o.dataset.id === a.correct_option) o.classList.add('right');
    else if (o === btn) o.classList.add('wrong');
  });
  if (Q.cur.type === 'map' && a.lat != null) {
    $('qSubmit').hidden = true;
    const real = L.circleMarker([a.lat, a.lng], { radius: 9, color: '#5E9B5A', fillOpacity: .8 }).addTo(Q.map);
    if (Q.pick) { L.polyline([Q.pick, [a.lat, a.lng]], { color: '#B8923A', dashArray: '6 6' }).addTo(Q.map); Q.map.fitBounds(L.latLngBounds([Q.pick, real.getLatLng()]).pad(0.4)); }
  }
  const fb = $('qFeedback');
  fb.className = 'feedback ' + (a.correct ? 'ok' : 'bad');
  const head = a.rejected ? `⚠️ ${esc(a.rejected)}` : a.timeout ? '⏱ Время вышло' : a.correct ? `✓ Верно! +${a.points}` : `✗ Неверно${a.points ? ` · +${a.points}` : ''}`;
  fb.innerHTML = `<b>${head}</b>${a.km != null ? ` · промах ${fmtNum(a.km)} км` : ''}<div class="small" style="margin-top:6px">${esc(a.explain)}</div>`;
  fb.hidden = false;
  $('qScore').textContent = `${fmtNum(a.score)} очков`;
  $('qStreak').textContent = a.streak > 1 ? `🔥 серия: ${a.streak}` : '';
  Q.finished = a.finished; Q.lastResult = a.result;
  $('qNext').textContent = a.finished ? 'Итоги' : 'Дальше';
  $('qNext').hidden = false; $('qNext').focus();
}

function beep(ok) {
  try { const c = new AudioContext(), o = c.createOscillator(), g = c.createGain(); o.frequency.value = ok ? 880 : 220; g.gain.value = .05; o.connect(g).connect(c.destination); o.start(); o.stop(c.currentTime + .12); } catch {}
}

// уход со вкладки во время рангового матча
document.addEventListener('visibilitychange', async () => {
  if (document.hidden && Q.id && Q.mode === 'ranked' && location.hash === '#quiz' && !Q.finished) {
    try { const r = await api('POST', `/api/quiz/${Q.id}/focus-lost`, {}); if (r.message) setTimeout(() => toast(r.message, 5000), 300); } catch {}
  }
});

async function showResult(res) {
  clearInterval(Q.timer);
  const id = Q.id;
  Q.id = null; Q.finished = false;
  location.hash = `result/${id}`;
  if (res?.new_achievements?.length) setTimeout(() => toast(`🏅 Новое достижение: ${res.new_achievements.map(a => a.title).join(', ')}`, 5000), 400);
  me = await api('GET', '/api/me'); renderShell();
}

async function pageResult(id) {
  $('qBox').hidden = true; $('qResult').hidden = false;
  const r = await api('GET', `/api/quiz/${id}/result`);
  $('qTitle').textContent = r.mode === 'ranked' ? 'Итоги рангового матча' : 'Итоги тренировки';
  $('qSub').textContent = r.status === 'abandoned' ? 'Тест был брошен: неотвеченные вопросы засчитаны неверными.' : '';
  $('qScore').textContent = `${fmtNum(r.score)} очков`;
  const delta = r.rating_delta, ranked = r.mode === 'ranked';
  $('qResult').innerHTML = `
    <div class="grid g4">
      <div class="card"><div class="muted small">Верно</div><div class="stat-num">${r.correct} / ${r.total}</div></div>
      <div class="card"><div class="muted small">Очки</div><div class="stat-num">${fmtNum(r.score)}</div></div>
      <div class="card"><div class="muted small">Лучшая серия</div><div class="stat-num">${r.max_streak}</div></div>
      <div class="card"><div class="muted small">${ranked ? 'Рейтинг' : 'Режим'}</div><div class="stat-num ${delta > 0 ? 'delta-up' : delta < 0 ? 'delta-down' : ''}">${ranked ? (delta > 0 ? '+' : '') + delta : 'тренировка'}</div>${ranked ? `<div class="tiny muted">${r.rating_before} → ${r.rating_after}</div>` : ''}</div>
    </div>
    ${r.flagged ? '<div class="note">Матч отправлен на проверку: рост рейтинга заморожен, пока администратор не посмотрит.</div>' : ''}
    <div class="row section" style="flex-wrap:wrap"><button class="btn gold" data-start="${esc(r.mode)}">Ещё раз</button><a href="#home" class="btn ghost">На главную</a></div>
    <div class="card section"><h2>Разбор</h2><div class="list">${r.review.map(q => {
      const g = q.given || {}, ok = g.correct;
      let right = '';
      if (q.type === 'map') right = 'Место показано на карте в вопросе';
      else right = (q.options.find(o => o.id === q.correct_option) || {}).text || '';
      const mine = q.type === 'map' || !g.answer ? '' : (q.options.find(o => o.id === g.answer) || {}).text || '';
      return `<div><div class="row between"><div class="small muted">${q.index + 1}. ${esc(TYPE_LABEL[q.type])}</div><span class="tag ${ok ? 'gold' : ''}">${ok ? '✓ +' + g.points : g.answer === '' ? 'время вышло' : '✗'}</span></div>
        <div style="margin:4px 0">${esc(q.prompt)}</div>
        ${q.type !== 'map' ? `<div class="small">Верно: <b>${esc(right)}</b>${mine && !ok ? ` · твой ответ: ${esc(mine)}` : ''}</div>` : ''}
        <div class="tiny muted" style="margin-top:4px">${esc(q.explain)}</div></div>`;
    }).join('')}</div></div>`;
}

/* ---------- Соревнование ---------- */
async function pageCompete() {
  $('cmpRating').textContent = `Твой рейтинг: ${fmtNum(me.rating)}`;
  $('cmpRankName').textContent = `${me.rank.icon} ${me.rank.name}`;
  const nxt = nextRank(me.rating);
  $('cmpNeed').textContent = nxt ? `До «${nxt.name}»: ${nxt.min - me.rating} очков рейтинга` : 'Ты на вершине';
  $('cmpGames').textContent = me.stats.ranked_games; $('cmpWins').textContent = me.stats.ranked_wins;
  $('rankLadder').innerHTML = [...ranks].reverse().map(r => `<div class="row between ${r.code === me.rank.code ? 'me' : ''}"><span>${r.icon} ${esc(r.name)}${r.code === me.rank.code ? ' · <b>ты здесь</b>' : ''}</span><span class="small muted">от ${fmtNum(r.min)}</span></div>`).join('');
  api('GET', '/api/me/stats').then(s => $('cmpPlace').textContent = s.rating_place ? '#' + s.rating_place : '—').catch(() => {});
  loadLeaderboard();
}

async function loadLeaderboard() {
  const by = $('lbBy').value;
  const lb = await api('GET', `/api/leaderboard?by=${by}`);
  const unit = by === 'rating' ? '' : ' оч.';
  const row = x => `<div class="lb-row ${x.is_me ? 'me' : ''}"><div class="rank ${x.place <= 3 ? 'top' : ''}">${x.place}</div><div class="row"><div class="avatar">${esc(x.username[0].toUpperCase())}</div><div>${esc(x.username)}${x.is_me ? ' (ты)' : ''}</div></div><div class="small muted hide-sm">${x.rank.icon} ${esc(x.rank.name)}</div><div style="text-align:right;font-family:var(--serif);font-size:16px">${fmtNum(x.value)}${unit}</div></div>`;
  $('lbList').innerHTML = lb.top.length ? lb.top.map(row).join('') : '<div class="empty">Пока никого — стань первым.</div>';
  $('lbMe').innerHTML = lb.me && !lb.top.some(x => x.is_me) ? `<div class="list" style="margin-top:10px">${row(lb.me)}</div>` : '';
}
$('lbBy').onchange = loadLeaderboard;

/* ---------- Эпохи ---------- */
const ERA_GROUPS = [['all', 'Все'], ['ancient', 'Древность'], ['medieval', 'Средние века'], ['khanate', 'Казахское ханство'], ['modern', 'Новое и новейшее время']];
let eraFilter = 'all';
async function loadEras() { if (!eras) eras = await api('GET', '/api/eras'); return eras; }

async function pageEras() {
  await loadEras();
  $('eraChips').innerHTML = ERA_GROUPS.map(([k, l]) => `<button class="chip ${k === eraFilter ? 'on' : ''}" data-g="${k}">${l}</button>`).join('');
  $('eraGrid').innerHTML = eras.filter(e => eraFilter === 'all' || e.group === eraFilter).map(e => `
    <a class="card era" href="#era/${esc(e.id)}">
      <div class="era-cover"><span class="era-num">${String(e.n).padStart(2, '0')}</span></div>
      <span class="tiny muted">${esc(e.date_label)}</span>
      <h3>${esc(e.name)}</h3>
      <p class="small muted">${esc(e.name_kk)}${e.capitals?.length ? ' · столица: ' + esc(e.capitals.join(', ')) : ''}</p>
      <div class="row between tiny muted" style="margin-top:auto"><span>${e.events} ${plural(e.events, 'событие', 'события', 'событий')} · ${e.rulers} ${plural(e.rulers, 'правитель', 'правителя', 'правителей')}</span><span>Открыть →</span></div>
    </a>`).join('');
}
$('eraChips').addEventListener('click', e => { const c = e.target.closest('.chip'); if (c) { eraFilter = c.dataset.g; pageEras(); } });

async function pageEra(id) {
  const e = await api('GET', `/api/eras/${encodeURIComponent(id)}`);
  $('eraName').textContent = e.name;
  $('eraMeta').textContent = [e.date_label, e.name_kk, e.capitals?.length ? 'столица: ' + e.capitals.join(', ') : ''].filter(Boolean).join(' · ');
  $('eraEvents').innerHTML = e.events.length ? e.events.map(x => `<div><div class="date">${esc(x.date_label)}${x.ent100 ? ' · ⭐ ЕНТ-100' : ''}</div><div>${esc(x.title)}</div><div class="small muted">${esc(x.text)}</div></div>`).join('') : '<div class="empty">Отдельных событий в наборе нет.</div>';
  $('eraRulers').innerHTML = e.rulers.length ? e.rulers.map(r => `<div class="row between"><div>${esc(r.person)}<div class="tiny muted">${esc(r.title)}</div></div><span class="small muted">${esc(r.date_label)}</span></div>`).join('') : '<div class="empty">Правители в наборе не указаны.</div>';
}

/* ---------- Карта ---------- */
let bigMap = null, mapEvents = null, mapLayer = null, mapFilter = 'all';
const yearGroup = y => y < 500 ? 'ancient' : y < 1465 ? 'medieval' : y < 1850 ? 'khanate' : 'modern';
const GROUP_COLOR = { ancient: '#8C6D3F', medieval: '#B8923A', khanate: '#2F7F75', modern: '#7A4E8C' };
async function pageMap() {
  if (!mapEvents) mapEvents = await api('GET', '/api/map/events');
  if (!bigMap) {
    bigMap = L.map('map-root', { worldCopyJump: true }).setView([48, 67], 4);
    L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 12, attribution: '© OpenStreetMap' }).addTo(bigMap);
  }
  $('mapChips').innerHTML = ERA_GROUPS.map(([k, l]) => `<button class="chip ${k === mapFilter ? 'on' : ''}" data-g="${k}">${l}</button>`).join('');
  if (mapLayer) bigMap.removeLayer(mapLayer);
  const list = mapEvents.filter(e => mapFilter === 'all' || yearGroup(e.start) === mapFilter);
  mapLayer = L.layerGroup(list.map(e => L.circleMarker([e.lat, e.lng], { radius: e.ent100 ? 8 : 6, color: GROUP_COLOR[yearGroup(e.start)], fillOpacity: .75, weight: 2 })
    .bindPopup(`<b>${esc(e.title)}</b><br><span style="color:#B8923A">${esc(e.date_label)}</span><br>${esc(e.place)}<br><small>${esc(e.text)}</small>`))).addTo(bigMap);
  $('mapCount').textContent = `${list.length} ${plural(list.length, 'событие', 'события', 'событий')} на карте · крупные точки — ЕНТ-100`;
  setTimeout(() => bigMap.invalidateSize(), 50);
}
$('mapChips').addEventListener('click', e => { const c = e.target.closest('.chip'); if (c) { mapFilter = c.dataset.g; pageMap(); } });

/* ---------- Профиль ---------- */
async function pageProfile() {
  me = await api('GET', '/api/me'); renderShell();
  $('pAvatar').textContent = me.username[0].toUpperCase();
  $('pName').textContent = me.username;
  $('pMeta').textContent = `${me.rank.icon} ${me.rank.name} · ${me.role === 'admin' ? 'администратор' : 'игрок'}`;
  $('pRating').textContent = fmtNum(me.rating);
  $('pWins').textContent = `${me.stats.ranked_wins} / ${me.stats.ranked_games}`;
  $('pStreak').textContent = me.stats.best_streak;
  $('pPoints').textContent = fmtNum(me.points);
  const [st, ach, hist] = await Promise.all([api('GET', '/api/me/stats'), api('GET', '/api/achievements'), api('GET', '/api/quiz/history')]);
  $('pByType').innerHTML = st.by_type.length ? st.by_type.map(t => `<div style="margin-bottom:14px"><div class="row between small"><span>${esc(t.name)}</span><span class="muted">${t.accuracy}%</span></div><div class="bar"><i style="width:${t.accuracy}%"></i></div></div>`).join('') : '<div class="empty">Пока нет ответов.</div>';
  $('pAchCount').textContent = `${ach.filter(a => a.unlocked).length} из ${ach.length}`;
  $('achList').innerHTML = ach.map(a => `<div class="ach ${a.unlocked ? '' : 'locked'}" title="${esc(a.description)} · есть у ${a.players_percent}% игроков"><div class="icon-box">${esc(a.icon)}</div><div class="tiny">${esc(a.title)}</div></div>`).join('');
  $('pHistory').innerHTML = historyRows(hist) || '<div class="empty">Пока нет тестов.</div>';
}

/* ---------- Настройки ---------- */
function pageSettings() {
  $('sUser').textContent = me.username;
  $('sRole').textContent = me.role === 'admin' ? 'администратор' : 'игрок';
  document.querySelectorAll('[data-pref]').forEach(t => t.classList.toggle('on', !!prefs[t.dataset.pref]));
}
document.querySelectorAll('[data-pref]').forEach(t => t.onclick = () => { prefs[t.dataset.pref] = !prefs[t.dataset.pref]; savePrefs(); t.classList.toggle('on'); });

/* ---------- Вкладки ---------- */
document.querySelectorAll('[data-tabs]').forEach(tabs => {
  const page = tabs.closest('[data-page]');
  tabs.addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b) return;
    tabs.querySelectorAll('button').forEach(x => x.classList.toggle('on', x === b));
    page.querySelectorAll('[data-panel]').forEach(p => p.hidden = p.dataset.panel !== b.dataset.tab);
  });
});

/* ---------- Маршруты ---------- */
const PAGES = {
  home: ['Главная', pageHome], tests: ['Тесты', () => loadEras().then(e => $('erasCount').textContent = `${e.length} государств`)],
  quiz: ['Тест', pageQuiz], result: ['Итоги', pageResult], compete: ['Соревнование', pageCompete],
  eras: ['Эпохи', pageEras], era: ['Эпоха', pageEra], map: ['Карта', pageMap], study3d: ['3D', null],
  profile: ['Профиль', pageProfile], settings: ['Настройки', pageSettings],
};
async function route() {
  if (!me) return;
  let [id, arg] = (location.hash.slice(1) || 'home').split('/');
  if (!PAGES[id]) id = 'home';
  if (id !== 'quiz' && id !== 'result') clearInterval(Q.timer);
  const sectionId = id === 'result' ? 'quiz' : id;
  document.querySelectorAll('[data-page]').forEach(s => s.hidden = s.dataset.page !== sectionId);
  const nav = id === 'quiz' || id === 'result' ? 'tests' : id === 'era' ? 'eras' : id;
  document.querySelectorAll('[data-nav]').forEach(a => a.classList.toggle('active', a.dataset.nav === nav));
  document.title = `JADY — ${PAGES[id][0]}`;
  const active = document.querySelector('.menu a.active');
  if (active && window.innerWidth <= 860) active.scrollIntoView({ inline: 'center', block: 'nearest' });
  window.scrollTo(0, 0);
  try { if (PAGES[id][1]) await PAGES[id][1](arg && decodeURIComponent(arg)); }
  catch (err) { if (err.message !== 'нужно войти') toast(err.message); }
}
window.addEventListener('hashchange', route);
boot();
