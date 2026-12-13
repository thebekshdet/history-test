// JADY: фронт, подключённый к бэкенду. Все данные — с сервера (/api/*), правильных ответов на клиенте нет.
'use strict';

/* ---------- помощники ---------- */
const $ = id => document.getElementById(id);
const app = $('app');
// всё, что пришло с сервера (логины, тексты вопросов), вставляем только через esc — защита от XSS
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const num = n => Number(n || 0).toLocaleString('ru-RU');
const plural = (n, one, few, many) => { const a = n % 10, b = n % 100; return a === 1 && b !== 11 ? one : a >= 2 && a <= 4 && (b < 10 || b >= 20) ? few : many; };
const days = n => `${n} ${plural(n, 'день', 'дня', 'дней')}`;
const ago = t => { const d = (Date.now() - new Date(t)) / 1000; if (d < 60) return 'только что'; if (d < 3600) return `${Math.floor(d / 60)} мин назад`; if (d < 86400) return `${Math.floor(d / 3600)} ч назад`; const n = Math.floor(d / 86400); return n === 1 ? 'вчера' : `${days(n)} назад`; };
const initial = s => esc((s || '?')[0].toUpperCase());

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
function toast(msg, ms = 2800) { const t = $('toast'); t.textContent = msg; t.classList.add('show'); clearTimeout(toastTimer); toastTimer = setTimeout(() => t.classList.remove('show'), ms); }

const prefs = Object.assign({ timer: true, sound: false, lang: 'ru' }, JSON.parse(localStorage.getItem('jady.prefs') || '{}'));
const savePrefs = () => localStorage.setItem('jady.prefs', JSON.stringify(prefs));

const LANGS = [['kk', 'Қазақша'], ['ru', 'Русский'], ['en', 'English']];
const SECTIONS = [['', 'Все разделы'], ['ancient', 'Древность'], ['medieval', 'Средние века'], ['modern', 'Новое и новейшее время']];
const LEVELS = [[0, 'Смесь'], [1, 'A — лёгкий'], [2, 'B — средний'], [3, 'C — сложный'], [4, 'D — очень сложный']];
const LV = ['', 'A', 'B', 'C', 'D'];
const SEC_NAME = { ancient: 'Древность', medieval: 'Средние века', modern: 'Новое время' };
const TYPE_LABEL = { order: 'Хронология', year: 'Даты', ruler: 'Правители', map: 'География', ent: 'ЕНТ' };

/* ---------- общие куски разметки ---------- */
const pageHead = (kicker, title, desc, extra = '') => `<div class="page-head"><div><div class="eyebrow">${kicker}</div><h1>${title}</h1><p>${desc}</p></div>${extra}</div>`;
const stat = (label, value, note, icon) => `<div class="stat-card"><div><small>${label}</small><b>${value}</b><em>${note}</em></div><span class="stat-icon">${icon}</span></div>`;
const quick = (title, desc, icon, href) => `<a class="quick-card card" href="#${href}"><span class="quick-top"><span class="quick-icon">${icon}</span><span class="quick-arrow">↗</span></span><span><b>${title}</b><small>${desc}</small></span></a>`;
const bar = p => `<div class="bar"><span style="width:${Math.max(0, Math.min(100, p))}%"></span></div>`;
const lvDot = lv => lv ? `<span class="level-dot lv${lv}">${LV[lv]}</span>` : '';
const seg = (name, items, cur) => `<div class="seg" data-seg="${name}">${items.map(([v, l]) => `<button type="button" data-v="${v}" class="${String(v) === String(cur) ? 'on' : ''}">${l}</button>`).join('')}</div>`;

/* ---------- состояние ---------- */
let me = null, ranks = [], stats = null;
const nextRank = r => ranks.find(x => x.min > r);
function rankProgress(r) {
  const cur = [...ranks].reverse().find(x => r >= x.min) || ranks[0], nxt = nextRank(r);
  if (!nxt) return 100;
  const base = cur.min === 0 ? 900 : cur.min; // все стартуют с 1000, поэтому у Бронзы отсчёт от 900
  return Math.max(0, Math.min(100, Math.round((r - base) / (nxt.min - base) * 100)));
}

/* ---------- вход ---------- */
let authMode = 'login';
function showAuth() { $('shell').hidden = true; $('auth').hidden = false; me = null; setTimeout(() => $('authUser').focus(), 0); }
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

async function boot() {
  try { me = await api('GET', '/api/me'); } catch { return; }
  if (!ranks.length) ranks = await api('GET', '/api/ranks');
  $('auth').hidden = true; $('shell').hidden = false;
  shell();
  route();
}
async function refreshMe() { me = await api('GET', '/api/me'); shell(); }
async function loadStats() { stats = await api('GET', '/api/me/stats'); $('topStreak').textContent = days(stats.day_streak); return stats; }
function shell() {
  $('sideAvatar').innerHTML = $('topAvatar').innerHTML = initial(me.username);
  $('sideName').textContent = me.username;
  $('sideRank').textContent = `${me.rank.icon} ${me.rank.name} · ${num(me.rating)}`;
}

/* ---------- главная ---------- */
async function home() {
  const [st, hist] = await Promise.all([loadStats(), api('GET', '/api/quiz/history')]);
  const now = new Date();
  const dateLine = now.toLocaleDateString('ru-RU', { weekday: 'long', day: 'numeric', month: 'long' }).toUpperCase();
  const hi = now.getHours() < 12 ? 'Доброе утро' : now.getHours() < 18 ? 'Добрый день' : 'Добрый вечер';
  const nxt = nextRank(me.rating);
  const wd = ['Вс', 'Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб'];
  const maxG = Math.max(1, ...st.activity.map(a => a.games));
  const activeDays = st.activity.filter(a => a.games).length;
  const weak = st.by_type.slice(0, 4);
  return `${pageHead(esc(dateLine), `${hi}, ${esc(me.username)}`, 'Продолжим путь к уверенной подготовке к ЕНТ?', `<span class="date-chip">${me.rank.icon} &nbsp;${esc(me.rank.name)} · ${num(me.rating)}</span>`)}
  <section class="hero"><div class="hero-copy"><div class="eyebrow">ТВОЯ ИСТОРИЯ. ТВОЁ БУДУЩЕЕ.</div><h1>Узнай историю Казахстана лучше.</h1>
    <p>597 вопросов ЕНТ на казахском, русском и английском — от уровня A до D. Проверяй знания и поднимайся в рейтинге.</p>
    <a href="#tests" class="primary-btn">Начать тест <span>→</span></a></div>
    <div class="hero-art"><div class="hero-orbit"></div><div class="hero-stat"><small>Текущий ранг</small><b>${me.rank.icon} ${esc(me.rank.name)}</b><span>${nxt ? `до «${esc(nxt.name)}»: ${nxt.min - me.rating}` : 'высший ранг'}&nbsp; ↗</span></div></div></section>
  <div class="stats-grid">
    ${stat('Пройдено тестов', num(me.stats.games), `+${st.games_week} за неделю`, '▤')}
    ${stat('Точность ответов', st.answers ? st.accuracy + '%' : '—', st.answers ? `${num(st.answers)} ответов` : 'пройди первый тест', '↗')}
    ${stat('Дней подряд', st.day_streak, `рекорд: ${days(st.best_day_streak)}`, '✳')}
    ${stat('Очки опыта', num(me.points), st.rating_place ? `#${st.rating_place} в рейтинге` : `рейтинг ${num(me.rating)}`, '◇')}
  </div>
  <div class="section-head"><h2>Выбери свой способ обучения</h2><a class="text-link" href="#eras">Все разделы&nbsp; →</a></div>
  <div class="quick-grid">${quick('Тесты', 'Вопросы ЕНТ, уровни A–D', '▤', 'tests')}${quick('Соревнования', 'Ранговый матч и лидеры', '♧', 'competition')}${quick('Исторические эпохи', 'От древности до наших дней', '◷', 'eras')}${quick('Историческая карта', 'События на карте', '⌖', 'map')}${quick('3D-изучение', 'Откроется в будущем модуле', '◇', 'study3d')}</div>
  <div class="columns">
    <section class="card card-pad"><div class="card-title"><h3>Что повторить</h3><a class="text-link" href="#tests">К тестам&nbsp; →</a></div>
      ${weak.length ? weak.map(t => `<div class="progress-row"><div class="progress-cover">${t.type.startsWith('ent') ? 'Е' : '✧'}</div><div class="progress-copy"><b>${esc(t.name)}</b><small>${t.answers} ${plural(t.answers, 'ответ', 'ответа', 'ответов')}</small>${bar(t.accuracy)}</div><span class="progress-pct">${t.accuracy}%</span></div>`).join('') : '<div class="empty">Пройди первый тест — здесь появятся темы, которые стоит повторить.</div>'}
    </section>
    <section class="card card-pad"><div class="card-title"><h3>Твоя активность</h3><small>за неделю</small></div>
      <div class="activity">${st.activity.map((a, i) => `<div class="activity-column" title="${a.games} ${plural(a.games, 'тест', 'теста', 'тестов')}"><div class="activity-bar ${i === 6 ? 'gold' : ''}" style="height:${a.games ? Math.max(8, a.games / maxG * 100) : 4}%"></div><small>${wd[a.weekday]}</small></div>`).join('')}</div>
      <div class="activity-summary"><b>${days(activeDays)}</b> активности на этой неделе</div>
    </section>
  </div>
  <div class="section-head"><h2>Последние тесты</h2><a class="text-link" href="#profile">Вся история&nbsp; →</a></div>
  <section class="card leader-list">${historyRows(hist.slice(0, 5)) || '<div class="empty">Пока нет тестов.</div>'}</section>`;
}

function historyRows(list) {
  return list.filter(h => h.status !== 'active').map(h => {
    const d = h.rating_before != null && h.rating_after != null ? h.rating_after - h.rating_before : null;
    const right = h.mode === 'ranked' ? `<span class="leader-score ${d > 0 ? 'delta-up' : d < 0 ? 'delta-down' : ''}">${d > 0 ? '+' : ''}${d ?? 0}</span>` : `<span class="leader-score">${h.correct} / ${h.total}</span>`;
    return `<a class="leader-row" href="#result/${esc(h.id)}"><span class="leader-rank">${h.mode === 'ranked' ? '♧' : '▤'}</span><span class="leader-avatar">${h.correct}</span><span class="leader-name">${h.mode === 'ranked' ? 'Ранговый матч' : 'Тренировка'}${h.status === 'abandoned' ? ' · брошен' : ''}<small>${ago(h.started_at)} · ${num(h.score)} очков</small></span>${right}</a>`;
  }).join('');
}

/* ---------- тесты: конструктор ---------- */
const pick = { section: '', level: 0 };
async function tests() {
  const bank = await api('GET', '/api/bank');
  const count = (s, lv) => bank.cells.filter(c => (!s || c.section === s) && (!lv || c.level === LV[lv])).reduce((a, c) => a + c.count, 0);
  const cards = [
    ['Случайный тест', 'Вопросы из всех эпох и всех уровней вперемешку.', '10 вопросов · все уровни', '⤨', '', 0],
    ['Лёгкий старт', 'Только уровень A: базовые факты, даты и имена.', `${count('', 1)} вопросов уровня A`, '▤', '', 1],
    ['Как на ЕНТ', 'Уровни C и D: сложные вопросы для высокого балла.', `${count('', 3) + count('', 4)} вопросов C–D`, '◷', '', 3],
    ['Ранговый матч', 'Сложность растёт от A до D, рейтинг меняется по итогам.', '10 вопросов · рейтинг', '♧', 'ranked', 0],
  ];
  return `${pageHead('ПОДГОТОВКА К ЕНТ', 'Тестирование', `${bank.total} вопросов по истории Казахстана · уровни A–D · казахский, русский, английский.`)}
  <div class="test-grid">${cards.map(c => `<a href="#" class="test-card card" ${c[4] === 'ranked' ? 'data-start="ranked"' : `data-quick="${c[5]}"`}><span class="arrow-float">↗</span><span class="quick-icon">${c[3]}</span><h3>${c[0]}</h3><p>${c[1]}</p><div class="test-meta"><span>${c[2]}</span></div></a>`).join('')}</div>
  <section class="builder card"><h3>Свой тест</h3><p class="small muted" style="margin:0">Выбери раздел, сложность и язык вопросов — 10 вопросов, очки идут в профиль.</p>
    <div class="opt-group"><small>РАЗДЕЛ</small>${seg('section', SECTIONS.map(([v, l]) => [v, `${l} · ${count(v, 0)}`]), pick.section)}</div>
    <div class="opt-group"><small>СЛОЖНОСТЬ</small>${seg('level', LEVELS, pick.level)}</div>
    <div class="opt-group"><small>ЯЗЫК ВОПРОСОВ</small>${seg('lang', LANGS, prefs.lang)}</div>
    <div class="row wrap" style="margin-top:18px"><button class="primary-btn" data-start="practice">Начать тест →</button><span class="small muted" id="builderCount">Доступно: ${count(pick.section, pick.level)} вопросов</span></div>
  </section>
  <div class="section-head"><h2>Как начисляются очки</h2></div>
  <div class="stats-grid">${stat('Уровень A / B', '100 / 120', 'за верный ответ', 'A')}${stat('Уровень C / D', '150 / 200', 'за верный ответ', 'D')}${stat('Скорость', '+50', 'максимум за быстрый ответ', '⏱')}${stat('Серия', '+50', 'максимум за серию верных', '✳')}</div>`;
}
app.addEventListener('click', e => {
  const s = e.target.closest('[data-seg] button');
  if (s) {
    const g = s.parentElement.dataset.seg, v = s.dataset.v;
    if (g === 'lang') { prefs.lang = v; savePrefs(); } else if (g === 'level') pick.level = +v; else if (g === 'section') pick.section = v;
    s.parentElement.querySelectorAll('button').forEach(b => b.classList.toggle('on', b === s));
    if (g === 'theme' || g === 'deflang') return;
    if (location.hash === '#tests' && g !== 'lang') route();
    return;
  }
  const q = e.target.closest('[data-quick]');
  if (q) { e.preventDefault(); startQuiz('practice', { level: +q.dataset.quick, section: '' }); return; }
  const st = e.target.closest('[data-start]');
  if (st) { e.preventDefault(); startQuiz(st.dataset.start, st.dataset.start === 'practice' ? pick : {}); }
});

/* ---------- квиз ---------- */
const Q = { id: null, mode: null, total: 10, cur: null, timer: null, deadline: 0, results: {}, map: null, marker: null, pin: null, busy: false, finished: false };

async function startQuiz(mode, opt = {}) {
  try {
    const st = await api('POST', '/api/quiz/start', { mode, lang: prefs.lang, section: opt.section || '', level: opt.level || 0 });
    Object.assign(Q, { id: st.id, mode, total: st.total, results: {}, busy: false, finished: false });
    if (st.resumed) toast('У тебя есть незаконченный ранговый матч — продолжаем его');
    location.hash = 'quiz';
  } catch (err) { toast(err.message); }
}

async function quiz() {
  if (!Q.id) { location.hash = 'tests'; return ''; }
  setTimeout(loadQuestion, 0);
  const ranked = Q.mode === 'ranked';
  return `${pageHead(ranked ? 'РАНГОВЫЙ МАТЧ' : 'ТРЕНИРОВКА', ranked ? 'Ранговый матч' : 'Тест', ranked ? 'Рейтинг изменится по итогам матча. Не уходи со вкладки.' : 'Очки идут в профиль, рейтинг не меняется.', '<span class="date-chip" id="qScore">0 очков</span>')}
  <div class="quiz-wrap">
    <section class="quiz-card card">
      <div class="question-meta"><span class="question-label"><i>▤</i> <span id="qType"></span></span><span id="qMeta"></span></div>
      <h3 id="qText">Загружаем вопрос…</h3>
      <div class="small muted" id="qHint"></div>
      <div class="answers" id="qOpts"></div>
      <div id="qMapWrap" hidden><div id="qMap" class="qmap"></div><div class="demo-caption">Нажми на карту, чтобы поставить точку, потом «Ответить».</div></div>
      <div class="feedback" id="qFeedback" hidden></div>
      <div class="row between" style="margin-top:16px"><span class="small muted" id="qStreak"></span><span class="row"><button class="primary-btn gold-btn" id="qSubmit" hidden disabled>Ответить</button><button class="primary-btn" id="qNext" hidden>Дальше →</button></span></div>
    </section>
    <aside class="side-card card"><small class="muted">Осталось времени</small><div class="timer" id="qTimer">—</div>${bar(100).replace('<span', '<span id="qTimerBar"')}
      <div class="dots" id="qDots"></div>
      <p class="tiny muted" style="margin-top:14px;line-height:1.6">${ranked ? 'Третий уход со вкладки — поражение. Брошенный матч засчитывается поражением.' : 'Можно бросить и начать новый тест в любой момент.'}</p>
    </aside>
  </div>`;
}

async function loadQuestion() {
  clearInterval(Q.timer);
  let q;
  try { q = await api('GET', `/api/quiz/${Q.id}/question`); } catch (err) { toast(err.message); return; }
  for (const t of q.timed_out || []) { Q.results[t.index] = false; toast('Время вышло — вопрос засчитан неверным'); }
  if (q.finished) return showResult();
  if (!$('qText')) return;
  Q.cur = q.question; Q.pin = null; Q.busy = false;
  $('qScore').textContent = `${num(q.score)} очков`;
  $('qStreak').textContent = q.streak > 1 ? `✳ серия: ${q.streak}` : '';
  $('qMeta').textContent = `Вопрос ${String(Q.cur.index + 1).padStart(2, '0')} / ${Q.cur.total}`;
  $('qType').innerHTML = Q.cur.type === 'ent' ? `${lvDot(Q.cur.level)}ЕНТ · ${esc(SEC_NAME[Q.cur.section] || '')}` : esc(TYPE_LABEL[Q.cur.type] || '').toUpperCase();
  $('qText').textContent = Q.cur.prompt;
  $('qHint').textContent = Q.cur.hint ? `Дата: ${Q.cur.hint}` : '';
  $('qFeedback').hidden = true; $('qNext').hidden = true;
  dots();
  const isMap = Q.cur.type === 'map';
  $('qMapWrap').hidden = !isMap; $('qSubmit').hidden = !isMap; $('qSubmit').disabled = true;
  $('qOpts').innerHTML = isMap ? '' : Q.cur.options.map((o, k) => `<button class="answer answer-btn" data-id="${esc(o.id)}"><span>${'ABCD'[k]}</span>${esc(o.text)}</button>`).join('');
  if (isMap) setupMap();
  Q.deadline = Date.now() + q.remaining_ms;
  tick(); Q.timer = setInterval(tick, 250);
}

function tick() {
  if (!$('qTimer')) return clearInterval(Q.timer);
  const left = Math.max(0, Q.deadline - Date.now()), limit = (Q.cur?.limit_sec || 20) * 1000;
  const s = Math.ceil(left / 1000);
  $('qTimer').textContent = prefs.timer ? `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}` : '—';
  $('qTimerBar').style.width = (left / limit * 100) + '%';
  if (left <= 0 && !Q.busy) { clearInterval(Q.timer); setTimeout(loadQuestion, 2300); } // сервер сам засчитает просрочку
}

function dots() {
  $('qDots').innerHTML = Array.from({ length: Q.total }, (_, k) => {
    const r = Q.results[k];
    return `<i class="${Q.cur && k === Q.cur.index ? 'cur' : ''} ${r === true ? 'ok' : r === false ? 'bad' : ''}">${k + 1}</i>`;
  }).join('');
}

function setupMap() {
  if (Q.map) { Q.map.remove(); Q.map = null; }
  Q.map = L.map('qMap', { worldCopyJump: true }).setView([48, 68], 4);
  L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 10, attribution: '© OpenStreetMap' }).addTo(Q.map);
  Q.marker = null;
  Q.map.on('click', e => {
    if (Q.busy) return;
    Q.pin = e.latlng;
    if (Q.marker) Q.marker.setLatLng(e.latlng); else Q.marker = L.marker(e.latlng).addTo(Q.map);
    $('qSubmit').disabled = false;
  });
  setTimeout(() => Q.map && Q.map.invalidateSize(), 60);
}

app.addEventListener('click', e => {
  const b = e.target.closest('#qOpts .answer-btn');
  if (b && !Q.busy) answer({ option_id: b.dataset.id }, b);
  if (e.target.closest('#qSubmit') && Q.pin && !Q.busy) answer({ lat: Q.pin.lat, lng: Q.pin.lng });
  if (e.target.closest('#qNext')) Q.finished ? showResult(Q.lastResult) : loadQuestion();
});

async function answer(body, btn) {
  Q.busy = true; clearInterval(Q.timer);
  let a;
  try { a = await api('POST', `/api/quiz/${Q.id}/answer`, { index: Q.cur.index, ...body }); }
  catch (err) { toast(err.message); Q.busy = false; if (err.status === 409) loadQuestion(); return; }
  Q.results[Q.cur.index] = a.correct; dots();
  if (prefs.sound) beep(a.correct);
  document.querySelectorAll('#qOpts .answer-btn').forEach(o => {
    o.disabled = true;
    if (o.dataset.id === a.correct_option) o.classList.add('right'); else if (o === btn) o.classList.add('wrong');
  });
  if (Q.cur.type === 'map' && a.lat != null) {
    $('qSubmit').hidden = true;
    const real = L.circleMarker([a.lat, a.lng], { radius: 9, color: '#829078', fillOpacity: .85 }).addTo(Q.map);
    if (Q.pin) { L.polyline([Q.pin, [a.lat, a.lng]], { color: '#c6a75c', dashArray: '6 6' }).addTo(Q.map); Q.map.fitBounds(L.latLngBounds([Q.pin, real.getLatLng()]).pad(.4)); }
  }
  const fb = $('qFeedback');
  fb.className = 'feedback ' + (a.correct ? 'ok' : 'bad');
  const head = a.rejected ? `⚠ ${esc(a.rejected)}` : a.timeout ? '⏱ Время вышло' : a.correct ? `✓ Верно! +${a.points}` : `✗ Неверно${a.points ? ` · +${a.points}` : ''}`;
  const body2 = Q.cur.type === 'ent' ? (a.correct ? '' : `Правильный ответ: <b>${esc(a.explain)}</b>`) : esc(a.explain);
  fb.innerHTML = `<b>${head}</b>${a.km != null ? ` · промах ${num(a.km)} км` : ''}${body2 ? `<div style="margin-top:5px">${body2}</div>` : ''}`;
  fb.hidden = false;
  $('qScore').textContent = `${num(a.score)} очков`;
  $('qStreak').textContent = a.streak > 1 ? `✳ серия: ${a.streak}` : '';
  Q.finished = a.finished; Q.lastResult = a.result;
  $('qNext').textContent = a.finished ? 'Итоги →' : 'Дальше →';
  $('qNext').hidden = false; $('qNext').focus();
}

function beep(ok) { try { const c = new AudioContext(), o = c.createOscillator(), g = c.createGain(); o.frequency.value = ok ? 880 : 220; g.gain.value = .05; o.connect(g).connect(c.destination); o.start(); o.stop(c.currentTime + .12); } catch { } }

// уход со вкладки во время рангового матча — сервер считает
document.addEventListener('visibilitychange', async () => {
  if (document.hidden && Q.id && Q.mode === 'ranked' && location.hash === '#quiz' && !Q.finished) {
    try { const r = await api('POST', `/api/quiz/${Q.id}/focus-lost`, {}); if (r.message) setTimeout(() => toast(r.message, 5000), 300); } catch { }
  }
});

async function showResult(res) {
  clearInterval(Q.timer);
  const id = Q.id; Q.id = null; Q.finished = false;
  if (Q.map) { Q.map.remove(); Q.map = null; }
  location.hash = `result/${id}`;
  if (res?.new_achievements?.length) setTimeout(() => toast(`🏅 Новое достижение: ${res.new_achievements.map(a => a.title).join(', ')}`, 5000), 400);
  refreshMe().catch(() => { });
}

async function result(id) {
  const r = await api('GET', `/api/quiz/${encodeURIComponent(id)}/result`);
  const ranked = r.mode === 'ranked', d = r.rating_delta;
  return `${pageHead(ranked ? 'ИТОГИ МАТЧА' : 'ИТОГИ ТЕСТА', ranked ? (d > 0 ? 'Победа!' : d < 0 ? 'Поражение' : 'Ничья') : 'Тест пройден', r.status === 'abandoned' ? 'Тест был брошен: неотвеченные вопросы засчитаны неверными.' : 'Посмотри разбор — так ошибки запоминаются лучше.')}
  <div class="result-grid">
    ${stat('Верно', `${r.correct} / ${r.total}`, `${Math.round(r.correct / Math.max(1, r.total) * 100)}% точность`, '✓')}
    ${stat('Очки', num(r.score), 'добавлены в профиль', '◇')}
    ${stat('Лучшая серия', r.max_streak, 'верных подряд', '✳')}
    ${ranked ? stat('Рейтинг', `<span class="${d > 0 ? 'delta-up' : d < 0 ? 'delta-down' : ''}">${d > 0 ? '+' : ''}${d}</span>`, `${r.rating_before ?? '—'} → ${r.rating_after ?? '—'}`, '♧') : stat('Режим', 'Тренировка', 'рейтинг не меняется', '▤')}
  </div>
  ${r.flagged ? '<div class="note">Матч отправлен на проверку: рост рейтинга заморожен, пока администратор не посмотрит.</div>' : ''}
  <div class="row wrap" style="margin:18px 0"><button class="primary-btn" data-start="${ranked ? 'ranked' : 'practice'}">Ещё раз →</button><a href="#tests" class="secondary-btn">К тестам</a></div>
  <section class="card card-pad"><div class="card-title"><h3>Разбор</h3><small>${r.total} вопросов</small></div>
  ${r.review.map(q => {
    const g = q.given || {}, ok = g.correct;
    const right = q.type === 'map' ? '' : (q.options.find(o => o.id === q.correct_option) || {}).text || '';
    const mine = q.type === 'map' || !g.answer ? '' : (q.options.find(o => o.id === g.answer) || {}).text || '';
    return `<div class="review-item"><div class="question-meta"><span>${String(q.index + 1).padStart(2, '0')} · ${esc(TYPE_LABEL[q.type] || '')}</span><span class="${ok ? 'delta-up' : 'delta-down'}">${ok ? '✓ +' + g.points : g.answer === '' || !g.answer ? 'время вышло' : '✗ ' + (g.points ? '+' + g.points : '')}</span></div>
      <b>${esc(q.prompt)}</b>
      ${q.type !== 'map' ? `<div class="small">Верно: <b style="display:inline">${esc(right)}</b>${mine && !ok ? ` · твой ответ: ${esc(mine)}` : ''}</div>` : `<div class="small muted">${esc(q.explain)}</div>`}
      ${q.type !== 'ent' && q.type !== 'map' ? `<div class="tiny muted" style="margin-top:4px">${esc(q.explain)}</div>` : ''}</div>`;
  }).join('')}</section>`;
}

/* ---------- соревнования ---------- */
let lbBy = 'rating';
async function competition() {
  const [st, lb] = await Promise.all([loadStats(), api('GET', `/api/leaderboard?by=${lbBy}`)]);
  const nxt = nextRank(me.rating), unit = lbBy === 'rating' ? '' : ' оч.';
  const row = x => `<div class="leader-row ${x.is_me ? 'me' : ''}"><span class="leader-rank">${String(x.place).padStart(2, '0')}</span><span class="leader-avatar">${initial(x.username)}</span><span class="leader-name">${esc(x.username)}${x.is_me ? ' (ты)' : ''}<small>${x.rank.icon} ${esc(x.rank.name)}</small></span><span class="leader-score">${num(x.value)}${unit}</span></div>`;
  return `${pageHead('ИГРАЙ И УЧИСЬ', 'Соревнования', 'Покажи свои знания и поднимись в рейтинге.')}
  <div class="daily-banner"><div><div class="eyebrow">РАНГОВЫЙ МАТЧ</div><h2>10 вопросов · сложность от A до D</h2><p>Рейтинг меняется по итогам · ${nxt ? `до «${esc(nxt.name)}» осталось ${nxt.min - me.rating}` : 'ты на вершине'}</p></div><div class="daily-number">${num(me.rating)}<small>${me.rank.icon} ${esc(me.rank.name).toUpperCase()}</small></div></div>
  <div class="mode-grid">
    <a href="#" class="feature-card highlight card" data-start="ranked"><span class="quick-icon">♧</span><h3>Ранговый матч</h3><p>Честная игра: ответы проверяет сервер, быстрые подозрительные матчи смотрит администратор.</p><div class="card-bottom"><span class="tag">${me.stats.ranked_games} ${plural(me.stats.ranked_games, 'МАТЧ', 'МАТЧА', 'МАТЧЕЙ')} · ${me.stats.ranked_wins} ${plural(me.stats.ranked_wins, 'ПОБЕДА', 'ПОБЕДЫ', 'ПОБЕД')}</span><span>Начать ↗</span></div></a>
    <section class="feature-card card"><span class="quick-icon">♜</span><h3>Ранги</h3><div class="small" style="display:grid;gap:5px">${[...ranks].reverse().map(r => `<div class="row between"><span>${r.icon} ${esc(r.name)}${r.code === me.rank.code ? ' · <b>ты здесь</b>' : ''}</span><span class="muted">от ${num(r.min)}</span></div>`).join('')}</div></section>
    <div class="feature-card card"><span class="quick-icon">⇄</span><h3>Дуэль 1 на 1</h3><p>Сравни знания в дружеском состязании на скорость.</p><div class="card-bottom"><span class="tag">СКОРО</span><span>↗</span></div></div>
    <div class="feature-card card"><span class="quick-icon">✳</span><h3>Турниры</h3><p>Соревнования с вопросами по разным историческим периодам.</p><div class="card-bottom"><span class="tag">СКОРО</span><span>↗</span></div></div>
  </div>
  <div class="section-head"><h2>Таблица лидеров</h2>${seg('lb', [['rating', 'Рейтинг'], ['points', 'Очки'], ['week', 'Неделя']], lbBy)}</div>
  <section class="card leader-list">${lb.top.length ? lb.top.map(row).join('') : '<div class="empty">Пока никого — стань первым.</div>'}${lb.me && !lb.top.some(x => x.is_me) ? row(lb.me) : ''}</section>
  ${st.rating_place ? '' : '<p class="demo-caption">В рейтинг попадают игроки, сыгравшие хотя бы один ранговый матч.</p>'}`;
}
app.addEventListener('click', e => { const b = e.target.closest('[data-seg="lb"] button'); if (b) { lbBy = b.dataset.v; route(); } });

/* ---------- эпохи ---------- */
let eraCache = null, eraFilter = 'all';
const ERA_GROUPS = [['all', 'Все'], ['ancient', 'Древность'], ['medieval', 'Средние века'], ['khanate', 'Казахское ханство'], ['modern', 'Новое и новейшее время']];
const ERA_ART = { ancient: 'ancient', medieval: 'turkic', khanate: 'khanate', modern: 'modern' };
async function eras() {
  if (!eraCache) eraCache = await api('GET', '/api/eras');
  const list = eraCache.filter(e => eraFilter === 'all' || e.group === eraFilter);
  return `${pageHead('ПУТЕШЕСТВИЕ ВО ВРЕМЕНИ', 'Исторические эпохи', 'Изучай историю Казахстана шаг за шагом.')}
  <div class="daily-banner"><div><div class="eyebrow">ТВОЙ МАРШРУТ ОБУЧЕНИЯ</div><h2>От древних племён до современности</h2><p>Выбирай государство, чтобы увидеть ключевые события и правителей.</p></div><div class="daily-number">${String(eraCache.length).padStart(2, '0')}<small>ГОСУДАРСТВ</small></div></div>
  <div class="chip-row">${ERA_GROUPS.map(([k, l]) => `<button class="chip ${k === eraFilter ? 'on' : ''}" data-era-g="${k}">${l}</button>`).join('')}</div>
  <div class="era-grid">${list.map(e => `<a class="era-card card" href="#era/${esc(e.id)}"><div class="era-art ${ERA_ART[e.group] || 'empire'}"><span>${String(e.n).padStart(2, '0')} · ${esc(e.date_label)}</span></div><div class="era-info"><h3>${esc(e.name)}</h3><p>${esc(e.name_kk)}${e.capitals?.length ? ' · столица: ' + esc(e.capitals.join(', ')) : ''}</p><small>${e.events} ${plural(e.events, 'событие', 'события', 'событий')} · ${e.rulers} ${plural(e.rulers, 'правитель', 'правителя', 'правителей')} &nbsp; →</small></div></a>`).join('')}</div>`;
}
app.addEventListener('click', e => { const c = e.target.closest('[data-era-g]'); if (c) { eraFilter = c.dataset.eraG; route(); } });

async function era(id) {
  const e = await api('GET', `/api/eras/${encodeURIComponent(id)}`);
  return `<a class="text-link" href="#eras">← Все эпохи</a>
  ${pageHead(esc(e.date_label), esc(e.name), [esc(e.name_kk), e.capitals?.length ? 'столица: ' + esc(e.capitals.join(', ')) : ''].filter(Boolean).join(' · '), '<a href="#tests" class="primary-btn">Проверить себя →</a>')}
  <div class="columns">
    <section class="card card-pad"><div class="card-title"><h3>События</h3><small>${e.events.length}</small></div><div class="timeline">${e.events.length ? e.events.map(x => `<div><div class="date">${esc(x.date_label)}${x.ent100 ? ' · ЕНТ-100' : ''}</div><b>${esc(x.title)}</b><small>${esc(x.text)}</small></div>`).join('') : '<div class="empty">Отдельных событий в наборе нет.</div>'}</div></section>
    <section class="card card-pad"><div class="card-title"><h3>Правители</h3><small>${e.rulers.length}</small></div>${e.rulers.length ? e.rulers.map(r => `<div class="leader-row"><span class="leader-rank">♔</span><span class="leader-avatar">${initial(r.person)}</span><span class="leader-name">${esc(r.person)}<small>${esc(r.title)}</small></span><span class="leader-score">${esc(r.date_label)}</span></div>`).join('') : '<div class="empty">Правители в наборе не указаны.</div>'}</section>
  </div>`;
}

/* ---------- карта ---------- */
let bigMap = null, mapEvents = null, mapLayer = null, mapFilter = 'all';
const yearGroup = y => y < 500 ? 'ancient' : y < 1465 ? 'medieval' : y < 1850 ? 'khanate' : 'modern';
const GROUP_COLOR = { ancient: '#a1894f', medieval: '#c6a75c', khanate: '#829078', modern: '#7a6b8c' };
async function map() {
  if (!mapEvents) mapEvents = await api('GET', '/api/map/events');
  setTimeout(drawMap, 0);
  return `${pageHead('ИССЛЕДОВАНИЕ', 'Историческая карта', 'События истории Казахстана на карте. Нажми на точку, чтобы прочитать.', '<span class="date-chip" id="mapCount"></span>')}
  <div class="chip-row">${ERA_GROUPS.map(([k, l]) => `<button class="chip ${k === mapFilter ? 'on' : ''}" data-map-g="${k}">${l}</button>`).join('')}</div>
  <div id="map-root" class="bigmap"></div><p class="demo-caption">Крупные точки — события из списка ЕНТ-100.</p>`;
}
function drawMap() {
  if (bigMap) { bigMap.remove(); bigMap = null; }
  if (!$('map-root')) return;
  bigMap = L.map('map-root', { worldCopyJump: true }).setView([48, 67], 4);
  L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 12, attribution: '© OpenStreetMap' }).addTo(bigMap);
  const list = mapEvents.filter(e => mapFilter === 'all' || yearGroup(e.start) === mapFilter);
  mapLayer = L.layerGroup(list.map(e => L.circleMarker([e.lat, e.lng], { radius: e.ent100 ? 8 : 6, color: GROUP_COLOR[yearGroup(e.start)], fillOpacity: .75, weight: 2 })
    .bindPopup(`<b>${esc(e.title)}</b><br><span style="color:#a1894f">${esc(e.date_label)}</span><br>${esc(e.place)}<br><small>${esc(e.text)}</small>`))).addTo(bigMap);
  $('mapCount').textContent = `${list.length} ${plural(list.length, 'событие', 'события', 'событий')}`;
}
app.addEventListener('click', e => { const c = e.target.closest('[data-map-g]'); if (c) { mapFilter = c.dataset.mapG; route(); } });

function study3d() {
  return `${pageHead('БУДУЩИЙ МОДУЛЬ', '3D-изучение', 'Новый способ изучать историю Казахстана.')}<section class="placeholder"><div class="placeholder-content"><div class="placeholder-icon">◇</div><h2>Исследуй историю в объёме</h2><p>Здесь появится пространство для изучения исторических объектов и памятников в 3D.</p><span class="tag">СКОРО В JADY</span></div></section>`;
}

/* ---------- профиль ---------- */
async function profile() {
  await refreshMe();
  const [st, ach, hist] = await Promise.all([loadStats(), api('GET', '/api/achievements'), api('GET', '/api/quiz/history')]);
  const since = new Date(me.created_at).toLocaleDateString('ru-RU', { month: 'long', year: 'numeric' });
  const got = ach.filter(a => a.unlocked).length;
  return `${pageHead('ТВОЙ ПУТЬ', 'Профиль', 'Твоя учебная активность и достижения.')}
  <section class="profile-top card"><div class="profile-avatar">${initial(me.username)}</div><div><h2>${esc(me.username)}</h2><p>${me.role === 'admin' ? 'Администратор' : 'Ученик'} · в JADY с ${esc(since)}</p></div><span class="tag">${me.rank.icon} ${esc(me.rank.name).toUpperCase()} · ${num(me.rating)}</span></section>
  <div class="stats-grid">${stat('Пройдено тестов', num(me.stats.games), `${me.stats.ranked_games} ранговых`, '▤')}${stat('Точность ответов', st.answers ? st.accuracy + '%' : '—', 'за всё время', '↗')}${stat('Дней подряд', st.day_streak, `рекорд: ${days(st.best_day_streak)}`, '✳')}${stat('Очки опыта', num(me.points), `лучшая серия: ${me.stats.best_streak}`, '◇')}</div>
  <div class="columns">
    <section class="card card-pad"><div class="card-title"><h3>Точность по уровням ЕНТ</h3><small>A–D</small></div>
      ${[1, 2, 3, 4].map(lv => { const x = st.by_level.find(l => l.level === LV[lv]); return `<div class="progress-row"><div class="progress-cover">${lvDot(lv)}</div><div class="progress-copy"><b>Уровень ${LV[lv]}</b><small>${x ? `${x.answers} ${plural(x.answers, 'ответ', 'ответа', 'ответов')}` : 'ещё нет ответов'}</small>${bar(x ? x.accuracy : 0)}</div><span class="progress-pct">${x ? x.accuracy + '%' : '—'}</span></div>`; }).join('')}
    </section>
    <section class="card card-pad"><div class="card-title"><h3>По темам</h3><small>от слабых к сильным</small></div>
      ${st.by_type.length ? st.by_type.map(t => `<div style="margin:11px 0"><div class="row between small"><span>${esc(t.name)}</span><span class="muted">${t.accuracy}%</span></div>${bar(t.accuracy)}</div>`).join('') : '<div class="empty">Пока нет ответов.</div>'}
    </section>
  </div>
  <div class="section-head"><h2>Достижения</h2><span class="text-link">${got} из ${ach.length} получено</span></div>
  <div class="achievement-grid">${ach.map(a => `<div class="achievement card ${a.unlocked ? '' : 'locked'}" title="есть у ${a.players_percent}% игроков"><span class="achievement-icon">${esc(a.icon)}</span><b>${esc(a.title)}</b><small>${esc(a.description)}</small></div>`).join('')}</div>
  <div class="section-head"><h2>История тестов</h2></div>
  <section class="card leader-list">${historyRows(hist) || '<div class="empty">Пока нет тестов.</div>'}</section>`;
}

/* ---------- настройки ---------- */
function settings() {
  const sw = k => `<button class="switch ${prefs[k] ? 'on' : ''}" data-pref="${k}" aria-label="переключить"></button>`;
  return `${pageHead('ПЕРСОНАЛЬНЫЕ ПАРАМЕТРЫ', 'Настройки', 'Настрой учебное пространство под себя.')}
  <section class="card settings-list">
    <div class="settings-row"><div><b>Аккаунт</b><small>${esc(me.username)} · ${me.role === 'admin' ? 'администратор' : 'ученик'}</small></div><button class="secondary-btn" id="logout">Выйти</button></div>
    <div class="settings-row"><div><b>Язык вопросов</b><small>Казахский, русский или английский — для всех тестов</small></div>${seg('lang', LANGS, prefs.lang)}</div>
    <div class="settings-row"><div><b>Показывать таймер</b><small>Обратный отсчёт во время вопроса</small></div>${sw('timer')}</div>
    <div class="settings-row"><div><b>Звук ответа</b><small>Короткий сигнал: верно или нет</small></div>${sw('sound')}</div>
    <div class="settings-row"><div><b>Язык интерфейса</b><small>Русский</small></div><span class="setting-value">Русский</span></div>
  </section>
  <div class="demo-caption">Настройки сохраняются в этом браузере.</div>`;
}
app.addEventListener('click', async e => {
  const t = e.target.closest('[data-pref]');
  if (t) { prefs[t.dataset.pref] = !prefs[t.dataset.pref]; savePrefs(); t.classList.toggle('on'); }
  if (e.target.closest('#logout')) { await api('POST', '/api/auth/logout', {}).catch(() => { }); showAuth(); }
});

/* ---------- маршруты ---------- */
const routes = {
  home: ['Главная', home], tests: ['Тесты', tests], quiz: ['Тест', quiz], result: ['Итоги', result],
  competition: ['Соревнования', competition], eras: ['Исторические эпохи', eras], era: ['Эпоха', era],
  map: ['Историческая карта', map], study3d: ['3D-изучение', study3d], profile: ['Профиль', profile], settings: ['Настройки', settings],
};
const navOf = { quiz: 'tests', result: 'tests', era: 'eras' };
let routeSeq = 0;
async function route() {
  if (!me) return;
  let [key, arg] = (location.hash.slice(1) || 'home').split('/');
  if (!routes[key]) key = 'home';
  if (key !== 'quiz') clearInterval(Q.timer);
  if (key !== 'map' && bigMap) { bigMap.remove(); bigMap = null; }
  const seq = ++routeSeq;
  const [title, view] = routes[key];
  document.title = `${title} — JADY`;
  $('crumb-title').textContent = title;
  const nav = navOf[key] || key;
  document.querySelectorAll('[data-route]').forEach(a => a.classList.toggle('active', a.dataset.route === nav));
  try {
    const html = await view(arg && decodeURIComponent(arg));
    if (seq !== routeSeq) return; // пока грузили, пользователь ушёл на другую страницу
    if (html !== undefined && (html !== '' || key !== 'quiz')) { app.innerHTML = html; window.scrollTo(0, 0); }
  } catch (err) { if (err.message !== 'нужно войти') { app.innerHTML = `<div class="placeholder"><div class="placeholder-content"><h2>Не получилось загрузить</h2><p>${esc(err.message)}</p><a class="primary-btn" href="#home" style="margin-top:16px">На главную</a></div></div>`; } }
}
window.addEventListener('hashchange', route);
boot().then(() => { if (!me) showAuth(); });
