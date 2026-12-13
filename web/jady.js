// JADY: фронт, подключённый к бэкенду. Все данные — с сервера (/api/*), правильных ответов на клиенте нет.
'use strict';

/* ---------- помощники ---------- */
const $ = id => document.getElementById(id);
const app = $('app');
// всё, что пришло с сервера (логины, тексты вопросов), вставляем только через esc — защита от XSS
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const num = n => Number(n || 0).toLocaleString(typeof uiLocale === 'function' ? uiLocale() : 'ru-RU');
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

$('reportBtn').addEventListener('click', () => {
  $('reportForm').reset();
  $('reportTargetField').hidden = $('reportKind').value !== 'cheater';
  $('reportModal').hidden = false;
});
$('reportKind').addEventListener('change', () => { $('reportTargetField').hidden = $('reportKind').value !== 'cheater'; });
$('reportCancel').addEventListener('click', () => { $('reportModal').hidden = true; });
$('reportModal').addEventListener('click', e => { if (e.target === $('reportModal')) $('reportModal').hidden = true; });
$('reportForm').addEventListener('submit', async e => {
  e.preventDefault();
  const send = $('reportSend');
  send.disabled = true;
  try {
    await api('POST', '/api/reports', {
      kind: $('reportKind').value,
      target: $('reportTarget').value.trim(),
      message: $('reportMessage').value.trim(),
    });
    $('reportModal').hidden = true;
    toast('Сообщение отправлено администраторам');
  } catch (err) { toast(err.message); }
  finally { send.disabled = false; }
});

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
  if (!me.ent_date && !localStorage.getItem('jady.entAsked.' + me.id)) askEntDate();
}
async function refreshMe() { me = await api('GET', '/api/me'); shell(); }
async function loadStats() { stats = await api('GET', '/api/me/stats'); $('topStreak').textContent = days(stats.day_streak); return stats; }
function shell() {
  $('sideAvatar').innerHTML = $('topAvatar').innerHTML = initial(me.username);
  $('sideName').textContent = me.username;
  $('sideRank').textContent = `${me.rank.icon} ${me.rank.name} · ${num(me.rating)}`;
  $('adminBtn').hidden = $('navAdmin').hidden = me.role !== 'admin';
}

/* ---------- главная ---------- */
async function home() {
  const [st, hist] = await Promise.all([loadStats(), api('GET', '/api/quiz/history')]);
  const now = new Date();
  const dateLine = now.toLocaleDateString(uiLocale(), { weekday: 'long', day: 'numeric', month: 'long' }).toUpperCase();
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
  ${entBanner()}
  <div class="section-head"><h2>Выбери свой способ обучения</h2><a class="text-link" href="#eras">Все разделы&nbsp; →</a></div>
  <div class="quick-grid">${quick('Тесты', 'Вопросы ЕНТ, уровни A–D', '▤', 'tests')}${quick('Соревнования', 'Ранговый матч и лидеры', '♧', 'competition')}${quick('Исторические эпохи', 'От древности до наших дней', '◷', 'eras')}${quick('Историческая карта', 'События на карте', '⌖', 'map')}${quick('Режим ЕНТ', 'Пробный экзамен под контролем', '✎', 'exam')}</div>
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
    if (g === 'ui') { if (v !== uiLang) setUiLang(v); return; }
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

const MODE = {
  practice: ['ТРЕНИРОВКА', 'Тест', 'Очки идут в профиль, рейтинг не меняется.', 'Можно бросить и начать новый тест в любой момент.'],
  ranked: ['РАНГОВЫЙ МАТЧ', 'Ранговый матч', 'Рейтинг изменится по итогам матча. Не уходи со вкладки.', 'Третий уход со вкладки — поражение. Брошенный матч засчитывается поражением.'],
  exam: ['РЕЖИМ ЕНТ', 'Пробный ЕНТ', '20 вопросов, A→D. Правильные ответы — после экзамена.', 'Нельзя выходить из полного экрана, переключать окна и отводить взгляд. Третье нарушение — экзамен аннулирован.'],
  duel: ['ДУЭЛЬ 1 НА 1', 'Дуэль', 'Одинаковые вопросы у тебя и соперника. Больше верных — победа.', 'При равенстве побеждает тот, кто ответил быстрее. Третий уход со вкладки — поражение.'],
  tournament: ['ТУРНИР ДНЯ', 'Турнир дня', '15 вопросов, один раз в день. Верно или нет — узнаешь завтра.', 'Место считается по верным ответам, при равенстве — по времени. Третий уход со вкладки — результат не засчитан.'],
};
const blindMode = m => m === 'exam' || m === 'tournament';

function enterQuiz(id, mode, total, extra = {}) {
  Object.assign(Q, { id, mode, total, results: {}, busy: false, finished: false, duel: null, ...extra });
  location.hash = 'quiz';
}

async function startQuiz(mode, opt = {}) {
  try {
    const st = await api('POST', '/api/quiz/start', { mode, lang: prefs.lang, section: opt.section || '', level: opt.level || 0 });
    if (st.resumed) toast('У тебя есть незаконченный ранговый матч — продолжаем его');
    enterQuiz(st.id, mode, st.total);
    return true;
  } catch (err) { toast(err.message); return false; }
}

async function quiz() {
  if (!Q.id) { location.hash = 'tests'; return ''; }
  setTimeout(loadQuestion, 0);
  guardOn();
  const m = MODE[Q.mode] || MODE.practice;
  return `${pageHead(m[0], m[1], m[2], `<span class="date-chip" id="qScore">${blindMode(Q.mode) ? 'ответы скрыты' : '0 очков'}</span>`)}
  <div class="quiz-wrap">
    <section class="quiz-card card ${Q.mode !== 'practice' ? 'no-copy' : ''}">
      <div class="question-meta"><span class="question-label"><i>▤</i> <span id="qType"></span></span><span id="qMeta"></span></div>
      <h3 id="qText" data-raw>Загружаем вопрос…</h3>
      <div class="small muted" id="qHint"></div>
      <div class="answers" id="qOpts"></div>
      <div id="qMapWrap" hidden><div id="qMap" class="qmap"></div><div class="demo-caption">Нажми на карту, чтобы поставить точку, потом «Ответить».</div></div>
      <div class="feedback" id="qFeedback" hidden></div>
      <div class="row between" style="margin-top:16px"><span class="small muted" id="qStreak"></span><span class="row"><button class="primary-btn gold-btn" id="qSubmit" hidden disabled>Ответить</button><button class="primary-btn" id="qNext" hidden>Дальше →</button></span></div>
    </section>
    <aside class="side-card card"><small class="muted">Осталось времени</small><div class="timer" id="qTimer">—</div>${bar(100).replace('<span', '<span id="qTimerBar"')}
      <div class="dots" id="qDots"></div>
      ${Q.mode === 'exam' ? '<div class="exam-viol" id="examViol">Нарушения: 0 из 3</div>' : ''}
      ${Q.mode === 'duel' ? '<div id="qOpp" class="opp-box"><small class="muted">Соперник</small><b>…</b></div>' : ''}
      <p class="tiny muted" style="margin-top:14px;line-height:1.6">${m[3]}</p>
    </aside>
  </div>`;
}

async function loadQuestion() {
  if (!Q.id || location.hash !== '#quiz') return;
  clearInterval(Q.timer);
  let q;
  try { q = await api('GET', `/api/quiz/${Q.id}/question`); } catch (err) { toast(err.message); return; }
  for (const t of q.timed_out || []) { Q.results[t.index] = t.hidden ? 'done' : false; toast('Время вышло — вопрос засчитан без ответа'); }
  if (q.finished) return showResult();
  if (!$('qText')) return;
  if (q.waiting) {
    // дуэль: следующий вопрос откроется обоим одновременно
    $('qMeta').textContent = `Вопрос ${String(q.index + 1).padStart(2, '0')} / ${Q.total}`;
    $('qText').textContent = 'Ждём соперника…';
    $('qHint').textContent = 'Следующий вопрос появится у вас обоих одновременно, когда соперник ответит или выйдет его время.';
    $('qOpts').innerHTML = '<div class="spinner small"></div>';
    $('qFeedback').hidden = true; $('qNext').hidden = true; $('qMapWrap').hidden = true; $('qSubmit').hidden = true;
    $('qTimer').textContent = '…';
    clearTimeout(Q.waitT); Q.waitT = setTimeout(loadQuestion, 700);
    return;
  }
  Q.cur = q.question; Q.pin = null; Q.busy = false;
  if (q.score != null) $('qScore').textContent = `${num(q.score)} очков`;
  $('qStreak').textContent = q.streak > 1 ? `✳ серия: ${q.streak}` : '';
  $('qMeta').textContent = `Вопрос ${String(Q.cur.index + 1).padStart(2, '0')} / ${Q.cur.total}`;
  $('qType').innerHTML = Q.cur.type === 'ent' ? `${lvDot(Q.cur.level)}ЕНТ · ${esc(SEC_NAME[Q.cur.section] || '')}` : esc(TYPE_LABEL[Q.cur.type] || '').toUpperCase();
  $('qText').textContent = Q.cur.prompt;
  $('qHint').textContent = Q.cur.hint ? `Дата: ${Q.cur.hint}` : '';
  $('qFeedback').hidden = true; $('qNext').hidden = true;
  dots();
  const isMap = Q.cur.type === 'map';
  $('qMapWrap').hidden = !isMap; $('qSubmit').hidden = !isMap; $('qSubmit').disabled = true;
  $('qOpts').innerHTML = isMap ? '' : Q.cur.options.map((o, k) => `<button class="answer answer-btn" data-id="${esc(o.id)}"><span>${'ABCD'[k]}</span><i data-raw style="font-style:normal">${esc(o.text)}</i></button>`).join('');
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
    return `<i class="${Q.cur && k === Q.cur.index ? 'cur' : ''} ${r === true ? 'ok' : r === false ? 'bad' : r === 'done' ? 'done' : ''}">${k + 1}</i>`;
  }).join('');
}

function setupMap() {
  if (Q.map) { Q.map.remove(); Q.map = null; }
  Q.map = L.map('qMap', { worldCopyJump: true }).setView([48, 68], 4);
  L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 10, referrerPolicy: 'strict-origin-when-cross-origin', attribution: '© OpenStreetMap' }).addTo(Q.map);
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
  if (a.hidden) {
    // режим ЕНТ и турнир: верно или нет — только в конце, как на экзамене
    Q.results[Q.cur.index] = 'done'; dots();
    if (btn) btn.classList.add('chosen');
    document.querySelectorAll('#qOpts .answer-btn').forEach(o => o.disabled = true);
    if (a.rejected) toast(a.rejected);
    Q.finished = a.finished; Q.lastResult = a.result;
    setTimeout(() => Q.finished ? showResult(a.result) : loadQuestion(), a.timeout ? 1200 : 450);
    return;
  }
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
  if (Q.mode === 'duel' && !a.finished) { const idx = Q.cur.index; setTimeout(() => { if (Q.cur && Q.cur.index === idx && quizLive()) loadQuestion(); }, 1800); } // в дуэли — дальше сами
}

function beep(ok) { try { const c = new AudioContext(), o = c.createOscillator(), g = c.createGain(); o.frequency.value = ok ? 880 : 220; g.gain.value = .05; o.connect(g).connect(c.destination); o.start(); o.stop(c.currentTime + .12); } catch { } }

/* ---------- защита от списывания ----------
   Сервер считает нарушения сам; здесь — датчики браузера. В тренировке ничего не считаем.
   Ранговый, дуэль, турнир: уход со вкладки. Режим ЕНТ — строго:
   - без полного экрана экзамен не начинается и не продолжается (экран блокировки);
   - клавиатура заблокирована (Keyboard Lock в Chrome/Edge перехватывает даже Alt+Tab и Esc), работают только 1–4 / A–D;
   - уход со вкладки, переключение окна, выход из полного экрана, копирование, снимок экрана — нарушения;
   - камера: поворот головы (по 3D-углам с калибровкой) и взгляд глазами в сторону. Видео не покидает браузер. */
const guard = { on: false, last: {}, ending: false };
const quizLive = () => Q.id && !Q.finished && location.hash === '#quiz';
const examLive = () => guard.on && Q.mode === 'exam' && quizLive();

async function report(kind) {
  if (!guard.on || !quizLive() || Q.mode === 'practice') return;
  if (Date.now() - (guard.last.t || 0) < 2000) return; // вкладка и окно срабатывают вместе — это одно нарушение
  guard.last = { t: Date.now(), kind };
  flashViolation();
  try {
    const r = await api('POST', `/api/quiz/${Q.id}/focus-lost`, { kind });
    if (r.message) setTimeout(() => toast(r.message, 6000), 300);
    const box = $('examViol'); if (box) box.textContent = `Нарушения: ${r.focus_lost} из ${r.limit}`;
    if (r.finished) { Q.finished = true; showResult(r.result); }
  } catch { }
}
function flashViolation() { document.body.classList.add('viol'); setTimeout(() => document.body.classList.remove('viol'), 900); }
function guardOn() {
  guard.on = Q.mode !== 'practice';
  document.body.classList.toggle('exam-on', Q.mode === 'exam');
  if (Q.mode === 'exam') {
    if (!document.fullscreenElement) showLock('fullscreen');
    lockKeys();
  }
}
function guardOff() {
  guard.on = false; document.body.classList.remove('exam-on');
  $('examLock').hidden = true;
  stopCamera();
  if (navigator.keyboard?.unlock) navigator.keyboard.unlock();
  if (document.fullscreenElement) document.exitFullscreen().catch(() => { });
}
function lockKeys() { if (navigator.keyboard?.lock && document.fullscreenElement) navigator.keyboard.lock().catch(() => { }); }
function showLock(why) {
  const t = { fullscreen: ['Вернись в полноэкранный режим', 'Экзамен идёт только во весь экран. Выход засчитан как нарушение.'], focus: ['Вернись к экзамену', 'Ты переключился на другое окно — это нарушение. Таймер вопроса идёт.'] }[why];
  $('examLockTitle').textContent = t[0]; $('examLockText').textContent = t[1];
  $('examLock').hidden = false;
}
async function enterFullscreen() {
  const el = document.documentElement;
  if (!el.requestFullscreen) return false;
  try { await Promise.race([el.requestFullscreen({ navigationUI: 'hide' }), new Promise((_, no) => setTimeout(no, 2500))]); } catch { }
  if (document.fullscreenElement) lockKeys();
  return !!document.fullscreenElement;
}
document.addEventListener('visibilitychange', () => { if (document.hidden) report('tab'); });
window.addEventListener('blur', () => { if (examLive()) { showLock('focus'); report('blur'); } });
window.addEventListener('focus', () => { if (examLive() && document.fullscreenElement) $('examLock').hidden = true; });
document.addEventListener('fullscreenchange', () => {
  if (!examLive()) return;
  if (!document.fullscreenElement) { showLock('fullscreen'); report('fullscreen'); }
  else { $('examLock').hidden = true; lockKeys(); }
});
window.addEventListener('beforeunload', e => { if (guard.on && quizLive()) { e.preventDefault(); e.returnValue = ''; } });
['copy', 'cut', 'paste', 'contextmenu', 'selectstart', 'dragstart'].forEach(t => document.addEventListener(t, e => {
  if (!guard.on || !quizLive()) return;
  e.preventDefault();
  if ((t === 'copy' || t === 'cut') && Q.mode === 'exam') report('copy');
}));
document.addEventListener('keydown', e => {
  if (!guard.on || !quizLive()) return;
  const k = e.key.toLowerCase();
  if (Q.mode === 'exam') {
    // в экзамене работают только ответы: 1–4 или A–D (и Enter для «Ответить»)
    const idx = { '1': 0, '2': 1, '3': 2, '4': 3, a: 0, b: 1, c: 2, d: 3, 'ф': 0, 'и': 1, 'с': 2, 'в': 3 }[k];
    e.preventDefault(); e.stopPropagation();
    if (idx != null && !e.ctrlKey && !e.altKey && !e.metaKey) document.querySelectorAll('#qOpts .answer-btn:not([disabled])')[idx]?.click();
    if (k === 'printscreen' || (e.metaKey && e.shiftKey) || k === 'f12' || ((e.ctrlKey || e.metaKey) && e.shiftKey && ['i', 'j', 'c'].includes(k))) report('copy');
    return;
  }
  if ((e.ctrlKey || e.metaKey) && ['c', 'x', 'p', 's', 'u', 'a'].includes(k)) e.preventDefault();
}, true);
document.addEventListener('keyup', e => { if (examLive() && e.key === 'PrintScreen') { navigator.clipboard?.writeText('').catch(() => { }); report('copy'); } }, true);
$('examLockBtn').addEventListener('click', async () => {
  if (!document.fullscreenElement && !(await enterFullscreen())) return toast('Браузер не включил полный экран. Открой сайт в Chrome, Edge или Firefox на компьютере.', 6000);
  $('examLock').hidden = true;
});

/* ---------- камера в режиме ЕНТ ----------
   Распознавание лица работает прямо в браузере (MediaPipe). Кадры не сохраняются и не уходят
   на сервер — только факт нарушения. Углы головы считаются по 3D-матрице лица; первые ~2 секунды —
   калибровка (как ученик сидит перед экраном), дальше сравниваем с ней. */
const CAM = { yaw: 20, pitch: 17, eyes: 0.55, holdMs: 2000 };
const cam = { stream: null, landmarker: null, timer: null, awaySince: 0, reported: false, base: null, calib: [] };
async function startCamera() {
  try {
    cam.stream = await navigator.mediaDevices.getUserMedia({ video: { width: 320, height: 240, facingMode: 'user' }, audio: false });
  } catch { cam.stream = null; return false; }
  const v = $('camVideo'); v.srcObject = cam.stream; await v.play().catch(() => { });
  $('camBox').hidden = false; camStatus('Камера включена, загружаем распознавание…', '');
  cam.base = null; cam.calib = [];
  const ok = await loadLandmarker();
  if (!ok) { camStatus('Камера включена (распознавание недоступно)', ''); return true; }
  camStatus('Калибровка: смотри в экран…', '');
  cam.timer = setInterval(camTick, 200);
  return true;
}
async function loadLandmarker() {
  if (cam.landmarker) return true;
  try {
    const base = 'https://cdn.jsdelivr.net/npm/@mediapipe/tasks-vision@0.10.14';
    const { FaceLandmarker, FilesetResolver } = await import(`${base}/vision_bundle.mjs`);
    const files = await FilesetResolver.forVisionTasks(`${base}/wasm`);
    cam.landmarker = await FaceLandmarker.createFromOptions(files, {
      baseOptions: { modelAssetPath: 'https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task' },
      runningMode: 'VIDEO', numFaces: 2, outputFacialTransformationMatrixes: true, outputFaceBlendshapes: true,
    });
    return true;
  } catch (err) { console.warn('камера:', err); return false; }
}
// углы головы из матрицы 4×4 (по столбцам): поворот влево-вправо (yaw) и вверх-вниз (pitch), в градусах
function headAngles(m) {
  const d = m.data, deg = 180 / Math.PI;
  return { yaw: Math.asin(Math.max(-1, Math.min(1, -d[2]))) * deg, pitch: Math.atan2(d[6], d[10]) * deg };
}
const median = a => { const s = [...a].sort((x, y) => x - y); return s[Math.floor(s.length / 2)]; };
function camTick() {
  const v = $('camVideo');
  if (!cam.landmarker || !cam.stream || v.readyState < 2) return;
  let r;
  try { r = cam.landmarker.detectForVideo(v, performance.now()); } catch { return; }
  const faces = r.faceLandmarks || [];
  let kind = '', text = '';
  if (faces.length === 0) { kind = 'face'; text = 'Лица не видно'; }
  else if (faces.length > 1) { kind = 'faces'; text = 'В кадре несколько человек'; }
  else {
    const a = r.facialTransformationMatrixes?.[0] ? headAngles(r.facialTransformationMatrixes[0]) : null;
    if (a && !cam.base) {
      cam.calib.push(a);
      if (cam.calib.length < 10) return camStatus('Калибровка: смотри в экран…', '');
      cam.base = { yaw: median(cam.calib.map(x => x.yaw)), pitch: median(cam.calib.map(x => x.pitch)) };
    }
    const bs = Object.fromEntries((r.faceBlendshapes?.[0]?.categories || []).map(c => [c.categoryName, c.score]));
    const dy = a ? a.yaw - cam.base.yaw : 0, dp = a ? a.pitch - cam.base.pitch : 0;
    const eyesSide = Math.max((bs.eyeLookOutLeft + bs.eyeLookInRight) / 2 || 0, (bs.eyeLookInLeft + bs.eyeLookOutRight) / 2 || 0);
    const eyesDown = (bs.eyeLookDownLeft + bs.eyeLookDownRight) / 2 || 0;
    if (Math.abs(dy) > CAM.yaw) { kind = 'camera'; text = `Голова повёрнута ${dy > 0 ? 'влево' : 'вправо'} (${Math.round(Math.abs(dy))}°)`; }
    else if (Math.abs(dp) > CAM.pitch) { kind = 'camera'; text = `Голова ${dp > 0 ? 'опущена' : 'поднята'} (${Math.round(Math.abs(dp))}°)`; }
    else if (eyesSide > CAM.eyes) { kind = 'camera'; text = 'Взгляд в сторону'; }
    else if (eyesDown > 0.7) { kind = 'camera'; text = 'Взгляд вниз'; }
    else text = `Смотришь в экран ✓ (${Math.round(dy)}°, ${Math.round(dp)}°)`;
  }
  if (!kind) { cam.awaySince = 0; cam.reported = false; return camStatus(text, 'ok'); }
  if (!cam.awaySince) cam.awaySince = Date.now();
  const ms = Date.now() - cam.awaySince;
  camStatus(`${text} — вернись к экрану`, 'warn');
  if (ms >= CAM.holdMs && !cam.reported) { cam.reported = true; report(kind); } // 2 секунды подряд — нарушение
}
function camStatus(text, cls) { const el = $('camStatus'); el.textContent = text; el.className = 'cam-status ' + cls; }
function stopCamera() {
  clearInterval(cam.timer); cam.timer = null; cam.awaySince = 0; cam.reported = false; cam.base = null; cam.calib = [];
  if (cam.stream) cam.stream.getTracks().forEach(t => t.stop());
  cam.stream = null; $('camBox').hidden = true;
}

async function showResult(res) {
  clearInterval(Q.timer);
  const id = Q.id, mode = Q.mode, duelId = Q.duel; Q.id = null; Q.finished = false;
  guardOff();
  if (Q.map) { Q.map.remove(); Q.map = null; }
  location.hash = mode === 'duel' && duelId ? `duel/${duelId}` : mode === 'tournament' ? 'tournament' : `result/${id}`;
  if (res?.new_achievements?.length) setTimeout(() => toast(`🏅 Новое достижение: ${res.new_achievements.map(a => a.title).join(', ')}`, 5000), 400);
  refreshMe().catch(() => { });
}

async function result(id) {
  let r;
  try { r = await api('GET', `/api/quiz/${encodeURIComponent(id)}/result`); }
  catch (err) { if (err.status !== 409) throw err; return `<section class="placeholder"><div class="placeholder-content"><div class="placeholder-icon">⏳</div><h2>Разбор пока закрыт</h2><p>${esc(err.message)}</p><a class="primary-btn" href="#competition" style="margin-top:16px">К соревнованиям</a></div></section>`; }
  const ranked = r.mode === 'ranked', d = r.rating_delta;
  if (r.mode === 'exam') return examResult(r);
  const titles = { duel: ['ДУЭЛЬ', 'Разбор дуэли'], tournament: ['ТУРНИР ДНЯ', 'Разбор турнира'] }[r.mode];
  return `${pageHead(titles ? titles[0] : ranked ? 'ИТОГИ МАТЧА' : 'ИТОГИ ТЕСТА', titles ? titles[1] : ranked ? (d > 0 ? 'Победа!' : d < 0 ? 'Поражение' : 'Ничья') : 'Тест пройден', r.status === 'abandoned' ? 'Тест был брошен: неотвеченные вопросы засчитаны неверными.' : 'Посмотри разбор — так ошибки запоминаются лучше.')}
  <div class="result-grid">
    ${stat('Верно', `${r.correct} / ${r.total}`, `${Math.round(r.correct / Math.max(1, r.total) * 100)}% точность`, '✓')}
    ${stat('Очки', num(r.score), 'добавлены в профиль', '◇')}
    ${stat('Лучшая серия', r.max_streak, 'верных подряд', '✳')}
    ${ranked ? stat('Рейтинг', `<span class="${d > 0 ? 'delta-up' : d < 0 ? 'delta-down' : ''}">${d > 0 ? '+' : ''}${d}</span>`, `${r.rating_before ?? '—'} → ${r.rating_after ?? '—'}`, '♧') : stat('Режим', 'Тренировка', 'рейтинг не меняется', '▤')}
  </div>
  ${r.flagged ? '<div class="note">Матч отправлен на проверку: рост рейтинга заморожен, пока администратор не посмотрит.</div>' : ''}
  ${titles ? '<div class="row wrap" style="margin:18px 0"><a href="#competition" class="primary-btn">К соревнованиям →</a></div>' : `<div class="row wrap" style="margin:18px 0"><button class="primary-btn" data-start="${ranked ? 'ranked' : 'practice'}">Ещё раз →</button><a href="#tests" class="secondary-btn">К тестам</a></div>`}
  ${reviewList(r)}`;
}

function reviewList(r) {
  return `<section class="card card-pad"><div class="card-title"><h3>Разбор</h3><small>${r.total} вопросов</small></div>
  ${r.review.map(q => {
    const g = q.given || {}, ok = g.correct;
    const right = q.type === 'map' ? '' : (q.options.find(o => o.id === q.correct_option) || {}).text || '';
    const mine = q.type === 'map' || !g.answer ? '' : (q.options.find(o => o.id === g.answer) || {}).text || '';
    return `<div class="review-item"><div class="question-meta"><span>${String(q.index + 1).padStart(2, '0')} · ${esc(TYPE_LABEL[q.type] || '')}</span><span class="${ok ? 'delta-up' : 'delta-down'}">${ok ? '✓ +' + g.points : g.answer === '' || !g.answer ? 'время вышло' : '✗ ' + (g.points ? '+' + g.points : '')}</span></div>
      <b data-raw>${esc(q.prompt)}</b>
      ${q.type !== 'map' ? `<div class="small">Верно: <b style="display:inline" data-raw>${esc(right)}</b>${mine && !ok ? ` · твой ответ: <span data-raw>${esc(mine)}</span>` : ''}</div>` : `<div class="small muted" data-raw>${esc(q.explain)}</div>`}
      ${q.type !== 'ent' && q.type !== 'map' ? `<div class="tiny muted" style="margin-top:4px" data-raw>${esc(q.explain)}</div>` : ''}</div>`;
  }).join('')}</section>`;
}

/* ---------- соревнования ---------- */
let lbBy = 'rating';
const LB_TABS = [['rating', 'Ранговый'], ['duel', 'Дуэли'], ['tournament', 'Турниры'], ['points', 'Очки'], ['week', 'Неделя']];
const winsTag = (g, w) => `${g} ${plural(g, 'ИГРА', 'ИГРЫ', 'ИГР')} · ${w} ${plural(w, 'ПОБЕДА', 'ПОБЕДЫ', 'ПОБЕД')}`;
async function competition() {
  await refreshMe();
  const lb = await api('GET', `/api/leaderboard?by=${lbBy}`);
  const nxt = nextRank(me.rating), unit = ['points', 'week'].includes(lbBy) ? ' оч.' : '';
  const row = x => `<div class="leader-row ${x.is_me ? 'me' : ''}"><span class="leader-rank">${String(x.place).padStart(2, '0')}</span><span class="leader-avatar">${initial(x.username)}</span><span class="leader-name">${esc(x.username)}${x.is_me ? ' (ты)' : ''}<small>${x.rank.icon} ${esc(x.rank.name)}</small></span><span class="leader-score">${num(x.value)}${unit}</span></div>`;
  const ratingCard = (title, r) => `<div class="mini-rating"><small>${title}</small><b>${r.rank.icon} ${num(r.rating ?? r.value)}</b><em>${esc(r.rank.name)}</em></div>`;
  return `${pageHead('ИГРАЙ И УЧИСЬ', 'Соревнования', 'Три режима — три рейтинга. Побеждаешь — растёшь, проигрываешь — опускаешься.')}
  <div class="rating-strip">${ratingCard('Ранговый', { rating: me.rating, rank: me.rank })}${ratingCard('Дуэли', me.duel)}${ratingCard('Турниры', me.tournament)}</div>
  <div class="mode-grid three">
    <a href="#" class="feature-card highlight card" data-start="ranked"><span class="quick-icon">♧</span><h3>Ранговый матч</h3><p>10 вопросов, сложность растёт от A до D. ${nxt ? `До «${esc(nxt.name)}» — ${nxt.min - me.rating}.` : 'Ты на вершине.'}</p><div class="card-bottom"><span class="tag">${winsTag(me.stats.ranked_games, me.stats.ranked_wins)}</span><span>Начать ↗</span></div></a>
    <a href="#duel" class="feature-card highlight card"><span class="quick-icon">⇄</span><h3>Дуэль 1 на 1</h3><p>Ищем живого соперника. Одинаковые вопросы — больше верных побеждает, при равенстве — кто быстрее.</p><div class="card-bottom"><span class="tag">${winsTag(me.duel.games, me.duel.wins)}</span><span>Найти ↗</span></div></a>
    <a href="#tournament" class="feature-card highlight card"><span class="quick-icon">✳</span><h3>Турнир дня</h3><p>Каждый день новый турнир: 15 вопросов для всех, одна попытка. Итоги и рейтинг — в полночь.</p><div class="card-bottom"><span class="tag">${winsTag(me.tournament.games, me.tournament.wins)}</span><span>Играть ↗</span></div></a>
  </div>
  <div class="section-head"><h2>Таблица лидеров</h2>${seg('lb', LB_TABS, lbBy)}</div>
  <section class="card leader-list">${lb.top.length ? lb.top.map(row).join('') : '<div class="empty">Пока никого — стань первым.</div>'}${lb.me && !lb.top.some(x => x.is_me) ? row(lb.me) : ''}</section>
  <section class="card card-pad" style="margin-top:14px"><div class="card-title"><h3>Ранги</h3><small>одинаковые для всех трёх рейтингов</small></div><div class="rank-row">${ranks.map(r => `<span>${r.icon} ${esc(r.name)}<small>от ${num(r.min)}</small></span>`).join('')}</div></section>`;
}
app.addEventListener('click', e => { const b = e.target.closest('[data-seg="lb"] button'); if (b) { lbBy = b.dataset.v; route(); } });

/* ---------- дуэль ---------- */
let duelPoll = null;
const duelKey = 'jady.duel';
async function duel(id) {
  clearInterval(duelPoll);
  if (id) return duelResult(id);
  const cur = sessionStorage.getItem(duelKey);
  if (cur) {
    try {
      const d = await api('GET', `/api/duel/${encodeURIComponent(cur)}`);
      if (d.status === 'waiting') return duelSearching(d);
      if (d.status === 'active' && !d.me.done) { enterQuiz(d.quiz_id, 'duel', d.total, { duel: d.id }); return; }
      if (d.status === 'active' || d.status === 'finished') { location.hash = `duel/${d.id}`; return; }
    } catch { }
    sessionStorage.removeItem(duelKey);
  }
  return `${pageHead('ДУЭЛЬ 1 НА 1', 'Дуэль', 'Сразись с живым соперником. Победа поднимает рейтинг дуэлей, поражение — опускает.')}
  <div class="daily-banner"><div><div class="eyebrow">ТВОЙ РЕЙТИНГ ДУЭЛЕЙ</div><h2>${me.duel.rank.icon} ${esc(me.duel.rank.name)}</h2><p>${winsTag(me.duel.games, me.duel.wins).toLowerCase()}</p></div><div class="daily-number">${num(me.duel.rating)}<small>ОЧКОВ ДУЭЛЕЙ</small></div></div>
  <section class="builder card"><h3>Найти соперника</h3><p class="small muted" style="margin:0">10 вопросов A→D. Каждый вопрос открывается у обоих одновременно, с общим таймером; следующий — когда оба ответили. Соперник подбирается с тем же языком.</p>
    <div class="opt-group"><small>ЯЗЫК ВОПРОСОВ</small>${seg('lang', LANGS, prefs.lang)}</div>
    <div class="row wrap" style="margin-top:18px"><button class="primary-btn" id="duelFind">Найти соперника →</button></div></section>
  <div class="section-head"><h2>Правила</h2></div>
  <div class="stats-grid">${stat('Победа', 'больше верных', 'при равенстве — быстрее', '✓')}${stat('Рейтинг', '±32', 'по Эло: сильнее соперник — больше за победу', '♧')}${stat('Нарушения', '3', 'ухода со вкладки — поражение', '⚠')}${stat('Ожидание', '∞', 'ищем, пока страница открыта', '⌛')}</div>`;
}
function duelSearching(d) {
  sessionStorage.setItem(duelKey, d.id);
  const seq = routeSeq;
  clearInterval(duelPoll);
  duelPoll = setInterval(async () => {
    if (seq !== routeSeq) return clearInterval(duelPoll);
    try {
      const x = await api('GET', `/api/duel/${encodeURIComponent(d.id)}`);
      if (x.status === 'active') { clearInterval(duelPoll); toast(`Соперник найден: ${x.opponent.username}`); enterQuiz(x.quiz_id, 'duel', x.total, { duel: x.id }); }
      else if (x.status === 'waiting') { const el = $('duelWait'); if (el) el.textContent = `${x.waited_sec} с · в поиске: ${x.in_queue}`; }
      else { clearInterval(duelPoll); sessionStorage.removeItem(duelKey); route(); }
    } catch { }
  }, 1500);
  return `${pageHead('ДУЭЛЬ 1 НА 1', 'Ищем соперника…', `Язык вопросов: ${esc((LANGS.find(l => l[0] === prefs.lang) || LANGS[1])[1])}. Соперник будет с тем же языком — у вас одинаковые вопросы в одно время.`)}
  <section class="placeholder"><div class="placeholder-content"><div class="spinner"></div><h2>Поиск соперника</h2><p id="duelWait">${d.waited_sec || 0} с</p><button class="secondary-btn" id="duelCancel" style="margin-top:16px">Отменить поиск</button></div></section>
  <p class="demo-caption">Подсказка: открой сайт со второго аккаунта или позови друга — и нажмите «Найти соперника» одновременно.</p>`;
}
async function duelResult(id) {
  const d = await api('GET', `/api/duel/${encodeURIComponent(id)}`);
  if (d.status === 'active' && !d.me.done) { enterQuiz(d.quiz_id, 'duel', d.total, { duel: d.id }); return; }
  if (d.status === 'active') {
    const seq = routeSeq;
    duelPoll = setInterval(() => { if (seq !== routeSeq) return clearInterval(duelPoll); api('GET', `/api/duel/${encodeURIComponent(id)}`).then(x => { if (x.status !== 'active' || x.opponent.answered !== d.opponent.answered) route(); }).catch(() => { }); }, 2000);
  } else sessionStorage.removeItem(duelKey);
  const side = (x, label) => `<div class="vs-side card"><span class="profile-avatar">${initial(x.username)}</span><b>${esc(x.username)}</b><small>${label} · ${x.rank.icon} ${num(x.duel_rating)}</small><div class="vs-score">${x.correct}<small> / ${d.total}</small></div>${x.delta != null ? `<span class="${x.delta > 0 ? 'delta-up' : x.delta < 0 ? 'delta-down' : ''}">${x.delta > 0 ? '+' : ''}${x.delta}</span>` : `<small class="muted">${x.done ? 'закончил' : `отвечает: ${x.answered} / ${d.total}`}</small>`}</div>`;
  const title = d.status === 'active' ? 'Ждём соперника…' : { win: 'Победа!', lose: 'Поражение', draw: 'Ничья' }[d.result];
  return `${pageHead('ДУЭЛЬ 1 НА 1', title, d.status === 'active' ? 'Ты ответил на все вопросы. Итог — когда закончит соперник.' : 'Рейтинг дуэлей обновлён.')}
  <div class="vs">${side(d.me, 'ты')}<span class="vs-mark">VS</span>${side(d.opponent, 'соперник')}</div>
  <div class="row wrap" style="margin:18px 0">${d.status === 'finished' ? `<button class="primary-btn" id="duelAgain">Ещё дуэль →</button><a class="secondary-btn" href="#result/${esc(d.quiz_id)}">Разбор вопросов</a>` : '<div class="spinner small"></div>'}<a class="secondary-btn" href="#competition">К соревнованиям</a></div>`;
}
async function findDuel() {
  try {
    const d = await api('POST', '/api/duel/find', { lang: prefs.lang });
    sessionStorage.setItem(duelKey, d.id);
    if (location.hash === '#duel') route(); else location.hash = 'duel';
  } catch (err) { toast(err.message); }
}
app.addEventListener('click', async e => {
  if (e.target.closest('#duelFind') || e.target.closest('#duelAgain')) { sessionStorage.removeItem(duelKey); findDuel(); }
  if (e.target.closest('#duelCancel')) {
    const id = sessionStorage.getItem(duelKey);
    clearInterval(duelPoll); sessionStorage.removeItem(duelKey);
    if (id) await api('POST', `/api/duel/${encodeURIComponent(id)}/cancel`, {}).catch(err => { toast(err.message); });
    route();
  }
});
// во время дуэли — прогресс соперника сбоку
setInterval(async () => {
  if (Q.mode !== 'duel' || !Q.duel || !quizLive() || !$('qOpp')) return;
  try {
    const d = await api('GET', `/api/duel/${encodeURIComponent(Q.duel)}`);
    if (d.opponent) $('qOpp').innerHTML = `<small class="muted">Соперник</small><b>${esc(d.opponent.username)}</b><span>${d.opponent.correct} верно · ${d.opponent.answered} / ${d.total}</span>${bar(d.opponent.answered / d.total * 100)}`;
  } catch { }
}, 2000);

/* ---------- турнир дня ---------- */
async function tournament() {
  const t = await api('GET', '/api/tournament');
  const h = Math.floor(t.ends_in_sec / 3600), m = Math.floor(t.ends_in_sec % 3600 / 60);
  const my = t.me;
  const action = my.played
    ? `<div class="note">Ты уже сыграл сегодня: <b>${my.place}</b> место из ${t.players}. Верные ответы и рейтинг — после окончания турнира.</div>`
    : my.active ? `<button class="primary-btn" id="tourPlay">Продолжить турнир →</button>`
      : `<div class="opt-group"><small>ЯЗЫК ВОПРОСОВ</small>${seg('lang', LANGS, prefs.lang)}</div><div class="row wrap" style="margin-top:16px"><button class="primary-btn" id="tourPlay">Играть турнир →</button><span class="small muted">одна попытка в день</span></div>`;
  return `${pageHead('ТУРНИР ДНЯ', 'Турнир дня', 'Все играют одни и те же 15 вопросов. Чем выше место — тем больше прирост рейтинга турниров.')}
  <div class="daily-banner"><div><div class="eyebrow">${esc(new Date(t.day).toLocaleDateString(uiLocale(), { day: 'numeric', month: 'long' }).toUpperCase())}</div><h2>${t.players} ${plural(t.players, 'участник', 'участника', 'участников')}</h2><p>до конца турнира: ${h} ч ${m} мин · 1 место +40, последнее −40</p></div><div class="daily-number">${t.rating.rank.icon} ${num(t.rating.value)}<small>ТВОЙ РЕЙТИНГ ТУРНИРОВ</small></div></div>
  ${t.last ? `<div class="note">Прошлый турнир (${esc(t.last.day)}): ${t.last.place} место из ${t.last.players} · <span class="${t.last.delta > 0 ? 'delta-up' : t.last.delta < 0 ? 'delta-down' : ''}">${t.last.delta > 0 ? '+' : ''}${t.last.delta}</span></div>` : ''}
  <section class="builder card"><h3>Сегодняшний турнир</h3><p class="small muted" style="margin:0">15 вопросов от A до D. Во время игры не показываем, верен ли ответ, — иначе первые игроки могли бы подсказать остальным.</p>${action}</section>
  <div class="section-head"><h2>Таблица турнира</h2><small class="muted">верные · время</small></div>
  <section class="card leader-list">${t.table.length ? t.table.map(x => `<div class="leader-row ${x.is_me ? 'me' : ''}"><span class="leader-rank">${String(x.place).padStart(2, '0')}</span><span class="leader-avatar">${initial(x.username)}</span><span class="leader-name">${esc(x.username)}${x.is_me ? ' (ты)' : ''}<small>${x.time_sec} с</small></span><span class="leader-score">${x.correct} / ${t.questions}</span></div>`).join('') : '<div class="empty">Сегодня ещё никто не сыграл — стань первым.</div>'}</section>`;
}
app.addEventListener('click', async e => {
  if (!e.target.closest('#tourPlay')) return;
  try { const r = await api('POST', '/api/tournament/play', { lang: prefs.lang }); enterQuiz(r.id, 'tournament', r.total); }
  catch (err) { toast(err.message); }
});

/* ---------- режим ЕНТ ---------- */
// дата ЕНТ: спрашиваем сразу после регистрации, меняется прямо на главной
function entBanner() {
  const d = me.ent_date, n = d ? daysLeft(d) : null;
  const title = d ? esc(new Date(d + 'T00:00:00').toLocaleDateString(uiLocale(), { day: 'numeric', month: 'long', year: 'numeric' })) : 'Когда у тебя ЕНТ?';
  const sub = !d ? 'Укажи дату — покажем, сколько дней осталось, и напомним про пробный экзамен.' : n < 0 ? 'ЕНТ уже прошёл. Укажи новую дату, если сдаёшь снова.' : n === 0 ? 'ЕНТ сегодня. Удачи!' : 'Пробный экзамен в режиме ЕНТ — лучший способ проверить готовность.';
  return `<div class="daily-banner ent-banner" style="margin-top:18px"><div><div class="eyebrow">ДАТА ЕНТ</div><h2>${title}</h2><p>${sub}</p>
    <div class="row wrap" style="margin-top:10px"><input type="date" id="entDate" class="date-input" value="${esc(d || '')}" min="${new Date().toISOString().slice(0, 10)}"><button class="secondary-btn" id="entDateSave">${d ? 'Изменить' : 'Сохранить'}</button>${d ? '<a class="text-link" href="#exam">Пробный ЕНТ →</a>' : ''}</div></div>
    ${d && n >= 0 ? entCountdown() : '<div class="daily-number">✎<small>ПОДГОТОВКА</small></div>'}</div>`;
}
function askEntDate() {
  $('entModal').hidden = false;
  $('entModalDate').min = new Date().toISOString().slice(0, 10);
  setTimeout(() => $('entModalDate').focus(), 50);
}
$('entModalSave').addEventListener('click', async () => {
  const v = $('entModalDate').value;
  if (!v) return toast('Выбери дату или нажми «Пока не знаю»');
  try { await api('POST', '/api/me/ent-date', { date: v }); localStorage.setItem('jady.entAsked.' + me.id, '1'); $('entModal').hidden = true; await refreshMe(); route(); toast('Дата ЕНТ сохранена'); }
  catch (err) { toast(err.message); }
});
$('entModalSkip').addEventListener('click', () => { localStorage.setItem('jady.entAsked.' + me.id, '1'); $('entModal').hidden = true; });
const daysLeft = d => Math.ceil((new Date(d + 'T00:00:00') - new Date(new Date().toDateString())) / 86400000);
function entCountdown() {
  if (!me.ent_date) return '';
  const n = daysLeft(me.ent_date);
  return n >= 0 ? `<div class="daily-number">${n}<small>${plural(n, 'ДЕНЬ', 'ДНЯ', 'ДНЕЙ').toUpperCase()} ДО ЕНТ</small></div>` : '';
}
async function exam() {
  await refreshMe();
  return `${pageHead('ПРОБНЫЙ ЭКЗАМЕН', 'Режим ЕНТ', 'Как на настоящем ЕНТ: 20 вопросов по истории Казахстана, без подсказок и с контролем честности.')}
  <div class="daily-banner"><div><div class="eyebrow">ДАТА ТВОЕГО ЕНТ</div><h2>${me.ent_date ? esc(new Date(me.ent_date + 'T00:00:00').toLocaleDateString(uiLocale(), { day: 'numeric', month: 'long', year: 'numeric' })) : 'Не указана'}</h2>
    <p class="row wrap"><input type="date" id="entDate" class="date-input" value="${esc(me.ent_date || '')}"><button class="secondary-btn" id="entDateSave">Сохранить</button></p></div>${entCountdown()}</div>
  <section class="builder card"><h3>Перед началом</h3>
    <ul class="rules">
      <li><b>Полный экран.</b> Экзамен идёт во весь экран, меню сайта скрыто. Выход из полного экрана — нарушение.</li>
      <li><b>Никаких других окон.</b> Переключение вкладки или окна, копирование вопроса — нарушение.</li>
      <li><b>Камера (по желанию).</b> Распознавание лица работает только в твоём браузере: видео <u>не записывается и никуда не отправляется</u>. Если 4 секунды смотришь в сторону, лица нет или в кадре двое — нарушение.</li>
      <li><b>3 нарушения — экзамен аннулирован</b>, баллы не засчитываются. Правильные ответы покажем после экзамена.</li>
    </ul>
    <div class="opt-group"><small>ЯЗЫК ВОПРОСОВ</small>${seg('lang', LANGS, prefs.lang)}</div>
    <label class="check"><input type="checkbox" id="examCam" ${prefs.examCam !== false ? 'checked' : ''}> Включить камеру для контроля взгляда</label>
    <div class="row wrap" style="margin-top:18px"><button class="primary-btn" id="examStart">Начать экзамен →</button><span class="small muted">20 вопросов · ~10 минут</span></div>
  </section>`;
}
app.addEventListener('click', async e => {
  if (e.target.closest('#entDateSave')) {
    try { await api('POST', '/api/me/ent-date', { date: $('entDate').value }); await refreshMe(); toast($('entDate').value ? 'Дата ЕНТ сохранена' : 'Дата ЕНТ убрана'); route(); } catch (err) { toast(err.message); }
  }
  if (!e.target.closest('#examStart')) return;
  const useCam = $('examCam').checked; prefs.examCam = useCam; savePrefs();
  const problem = examBlocker();
  if (problem) return toast(problem, 7000);
  // полный экран и камеру браузер разрешает только прямо по нажатию
  const camOk = useCam ? startCamera() : Promise.resolve(false);
  if (!(await enterFullscreen())) {
    stopCamera();
    return toast('Без полного экрана экзамен не начнётся. Разреши полный экран или открой сайт в Chrome/Edge на компьютере.', 7000);
  }
  if (useCam && !(await Promise.race([camOk, new Promise(r => setTimeout(() => r(false), 20000))]))) toast('Камера недоступна — экзамен идёт без неё', 5000);
  const ok = await startQuiz('exam');
  if (!ok) guardOff();
});
// где строгий экзамен невозможен: телефоны и встроенные браузеры мессенджеров не дают полный экран
function examBlocker() {
  const ua = navigator.userAgent;
  if (/Telegram|Instagram|FBAN|FBAV|WhatsApp|; wv\)|Line\//i.test(ua) || window.TelegramWebview)
    return 'Ты открыл сайт во встроенном браузере мессенджера — там нет полного экрана. Открой ссылку в Chrome, Edge или Firefox.';
  if (!document.fullscreenEnabled) return 'Этот браузер не поддерживает полный экран. Режим ЕНТ работает в Chrome, Edge или Firefox на компьютере.';
  return '';
}
function examResult(r) {
  const annulled = r.status === 'abandoned' && r.violations >= 3;
  const pct = Math.round(r.correct / Math.max(1, r.total) * 100);
  return `${pageHead('ИТОГИ ПРОБНОГО ЕНТ', annulled ? 'Экзамен аннулирован' : `${r.correct} из ${r.total} баллов`, annulled ? 'Слишком много нарушений — результат не засчитан.' : pct >= 80 ? 'Отличный результат — так держать!' : pct >= 50 ? 'Хорошая база. Повтори ошибки ниже.' : 'Есть над чем поработать — разбор поможет.')}
  <div class="result-grid">
    ${stat('Балл', annulled ? '0' : `${r.correct} / ${r.total}`, `${pct}% верных`, '✎')}
    ${stat('Нарушения', r.violations, r.violations ? 'видно администратору' : 'честный экзамен', '⚠')}
    ${stat('Очки', num(r.score), 'добавлены в профиль', '◇')}
    ${stat('Лучшая серия', r.max_streak, 'верных подряд', '✳')}
  </div>
  <div class="row wrap" style="margin:18px 0"><a href="#exam" class="primary-btn">Ещё раз →</a><a href="#tests" class="secondary-btn">Потренироваться</a></div>
  ${reviewList(r)}`;
}

/* ---------- эпохи ---------- */
let eraCache = null, eraFilter = 'all';
const ERA_GROUPS = [['all', 'Все'], ['ancient', 'Древность'], ['medieval', 'Средние века'], ['khanate', 'Казахское ханство'], ['modern', 'Новое и новейшее время']];
const ERA_ART = { ancient: 'ancient', medieval: 'turkic', khanate: 'khanate', modern: 'modern' };
async function eras() {
  if (!eraCache) eraCache = await api('GET', '/api/eras');
  await loadLectures();
  const list = eraCache.filter(e => eraFilter === 'all' || e.group === eraFilter);
  const lects = lectures.filter(x => eraFilter === 'all' || x.era === eraFilter);
  return `${pageHead('ПУТЕШЕСТВИЕ ВО ВРЕМЕНИ', 'Исторические эпохи', 'Изучай историю Казахстана шаг за шагом.')}
  <div class="daily-banner"><div><div class="eyebrow">ТВОЙ МАРШРУТ ОБУЧЕНИЯ</div><h2>От древних племён до современности</h2><p>Читай лекции по порядку, а государства открывай, чтобы увидеть события и правителей.</p></div><div class="daily-number">${String(eraCache.length).padStart(2, '0')}<small>ГОСУДАРСТВ</small></div></div>
  <div class="chip-row">${ERA_GROUPS.map(([k, l]) => `<button class="chip ${k === eraFilter ? 'on' : ''}" data-era-g="${k}">${l}</button>`).join('')}</div>
  <div class="section-head"><h2>Лекции</h2><small class="muted">${lects.length} ${plural(lects.length, 'лекция', 'лекции', 'лекций')}</small></div>
  <div class="lect-list">${lects.map(x => lectRow(x, lectures.indexOf(x))).join('') || '<div class="empty">Нет лекций для этой эпохи.</div>'}</div>
  <div class="section-head"><h2>Государства</h2><small class="muted">${list.length}</small></div>
  <div class="era-grid">${list.map(eraCard).join('')}</div>`;
}
app.addEventListener('click', e => { const c = e.target.closest('[data-era-g]'); if (c) { eraFilter = c.dataset.eraG; route(); } });

async function era(id) {
  const e = await api('GET', `/api/eras/${encodeURIComponent(id)}`);
  return `<a class="text-link" href="#eras">← Все эпохи</a>
  ${pageHead(esc(e.date_label), esc(e.name), [esc(e.name_kk), e.capitals?.length ? 'столица: ' + esc(e.capitals.join(', ')) : ''].filter(Boolean).join(' · '), '<a href="#tests" class="primary-btn">Проверить себя →</a>')}
  <div class="columns">
    <section class="card card-pad"><div class="card-title"><h3>События</h3><small>${e.events.length}</small></div><div class="timeline">${e.events.length ? e.events.map(x => `<div><div class="date"><span data-raw>${esc(x.date_label)}</span>${x.ent100 ? ' · ЕНТ-100' : ''}</div><b data-raw>${esc(x.title)}</b><small data-raw>${esc(x.text)}</small></div>`).join('') : '<div class="empty">Отдельных событий в наборе нет.</div>'}</div></section>
    <section class="card card-pad"><div class="card-title"><h3>Правители</h3><small>${e.rulers.length}</small></div>${e.rulers.length ? e.rulers.map(r => `<div class="leader-row"><span class="leader-rank">♔</span><span class="leader-avatar">${initial(r.person)}</span><span class="leader-name" data-raw>${esc(r.person)}<small>${esc(r.title)}</small></span><span class="leader-score" data-raw>${esc(r.date_label)}</span></div>`).join('') : '<div class="empty">Правители в наборе не указаны.</div>'}</section>
  </div>`;
}

/* ---------- историческая карта ----------
   Подложка — рельеф без современных границ (Esri World Physical). Поверх — приблизительные
   территории государств выбранного периода и события этого времени. */
let bigMap = null, mapEvents = null, periods = null, mapPeriod = 'khanate', mapShowEvents = true, terrLayer = null, evLayer = null;
const RELIEF = ['https://server.arcgisonline.com/ArcGIS/rest/services/World_Physical_Map/MapServer/tile/{z}/{y}/{x}', { maxNativeZoom: 8, maxZoom: 10, minZoom: 3, attribution: 'Рельеф © Esri, US NPS · границы приблизительные' }];
async function map() {
  if (!periods) [periods, mapEvents] = await Promise.all([fetch('/geo/periods.json').then(r => r.json()), api('GET', '/api/map/events')]);
  const p = periods.find(x => x.id === mapPeriod) || periods[0];
  setTimeout(drawMap, 0);
  return `${pageHead('ИССЛЕДОВАНИЕ', 'Историческая карта', 'Выбери эпоху — увидишь государства того времени. Карту можно приближать и двигать, нажми на территорию или точку.')}
  <div class="timeline-bar">${periods.map(x => `<button class="era-step ${x.id === p.id ? 'on' : ''}" data-period="${x.id}"><b data-raw>${esc(x.name)}</b><small data-raw>${esc(x.years)}</small></button>`).join('')}</div>
  <div class="map-layout">
    <div id="map-root" class="bigmap tall"></div>
    <aside class="card card-pad map-side"><div class="eyebrow" data-raw>${esc(p.years)}</div><h3 class="map-title" data-raw>${esc(p.name)}</h3><p class="small" style="line-height:1.65" data-raw>${esc(p.text)}</p>
      <div class="legend">${p.states.map((st, i) => `<button class="legend-row" data-state="${i}"><i style="background:${st.color}"></i><span><b data-raw>${esc(st.name)}</b><small><span data-raw>${esc(st.years)}</span>${st.capital ? ' · столица: <span data-raw>' + esc(st.capital[0]) + '</span>' : ''}</small></span></button>`).join('')}</div>
      <label class="check"><input type="checkbox" id="mapEv" ${mapShowEvents ? 'checked' : ''}> События этого времени (<span id="mapEvN">0</span>)</label>
      <div class="row wrap" style="margin-top:12px"><button class="secondary-btn" data-period-step="-1">← Раньше</button><button class="secondary-btn" data-period-step="1">Позже →</button></div>
    </aside>
  </div>
  <p class="demo-caption">Границы показаны схематично: у кочевых государств не было чётких рубежей, а данные историков расходятся.</p>`;
}
function drawMap() {
  if (bigMap) { bigMap.remove(); bigMap = null; }
  if (!$('map-root')) return;
  const p = periods.find(x => x.id === mapPeriod) || periods[0];
  bigMap = L.map('map-root', { worldCopyJump: true, zoomSnap: 0.5 }).setView(p.center, p.zoom);
  L.tileLayer(...RELIEF).addTo(bigMap);
  terrLayer = L.featureGroup(p.states.map((st, i) => {
    const poly = L.polygon(st.poly, { color: st.color, weight: 2, fillColor: st.color, fillOpacity: .28, dashArray: '5 4' })
      .bindPopup(`<b>${esc(st.name)}</b><br><span style="color:#a1894f">${esc(st.years)}</span>${st.capital ? `<br>Столица: ${esc(st.capital[0])}` : ''}<br><small>${esc(st.info)}</small>`)
      .bindTooltip(esc(st.name), { permanent: true, direction: 'center', className: 'terr-label' });
    poly.on('mouseover', () => poly.setStyle({ fillOpacity: .45 })).on('mouseout', () => poly.setStyle({ fillOpacity: .28 }));
    poly._idx = i;
    const parts = [poly];
    if (st.capital) parts.push(L.circleMarker([st.capital[1], st.capital[2]], { radius: 5, color: '#282922', weight: 2, fillColor: '#fffefa', fillOpacity: 1 }).bindTooltip('★ ' + esc(st.capital[0]), { direction: 'top' }));
    return L.featureGroup(parts);
  })).addTo(bigMap);
  bigMap.fitBounds(terrLayer.getBounds().pad(.08), { maxZoom: 6 });
  const list = mapEvents.filter(e => e.start >= p.from && e.start < p.to);
  $('mapEvN').textContent = list.length;
  evLayer = L.layerGroup(list.map(e => L.circleMarker([e.lat, e.lng], { radius: e.ent100 ? 7 : 5, color: '#282922', weight: 1.5, fillColor: '#c6a75c', fillOpacity: .95 })
    .bindPopup(`<b>${esc(e.title)}</b><br><span style="color:#a1894f">${esc(e.date_label)}</span><br>${esc(e.place)}<br><small>${esc(e.text)}</small>`)));
  if (mapShowEvents) evLayer.addTo(bigMap);
}
app.addEventListener('click', e => {
  const b = e.target.closest('[data-period]');
  if (b) { mapPeriod = b.dataset.period; return route(); }
  const st = e.target.closest('[data-period-step]');
  if (st) { const i = periods.findIndex(x => x.id === mapPeriod) + +st.dataset.periodStep; if (periods[i]) { mapPeriod = periods[i].id; route(); } return; }
  const lg = e.target.closest('[data-state]');
  if (lg && terrLayer) { const g = terrLayer.getLayers()[+lg.dataset.state]; bigMap.fitBounds(g.getBounds().pad(.1)); g.getLayers()[0].openPopup(); }
});
app.addEventListener('change', e => { if (e.target.id === 'mapEv' && bigMap) { mapShowEvents = e.target.checked; mapShowEvents ? evLayer.addTo(bigMap) : evLayer.remove(); } });

/* ---------- лекции (часть раздела «Исторические эпохи») ---------- */
let lectures = null;
const loadLectures = async () => lectures || (lectures = await fetch('/lectures.json').then(r => r.json()));
const eraCard = e => `<a class="era-card card" href="#era/${esc(e.id)}"><div class="era-info"><span class="era-date">${String(e.n).padStart(2, '0')} · <span data-raw>${esc(e.date_label)}</span></span><h3 data-raw>${esc(e.name)}</h3><p><span data-raw>${esc(e.name_kk)}</span>${e.capitals?.length ? ' · столица: <span data-raw>' + esc(e.capitals.join(', ')) + '</span>' : ''}</p><small>${e.events} ${plural(e.events, 'событие', 'события', 'событий')} · ${e.rulers} ${plural(e.rulers, 'правитель', 'правителя', 'правителей')} &nbsp; →</small></div></a>`;
const lectRow = (x, i) => `<a class="lect-row card" href="#lecture/${esc(x.id)}"><span class="lect-n">${String(i + 1).padStart(2, '0')}</span><span class="lect-main"><small data-raw>${esc(x.years)}</small><b data-raw>${esc(x.title)}</b><span class="tiny muted" data-raw>${esc(x.intro)}</span></span><span class="lect-go">Лекция →</span></a>`;
async function lecture(id) {
  await loadLectures();
  if (!eraCache) eraCache = await api('GET', '/api/eras');
  const i = lectures.findIndex(x => x.id === id), l = lectures[i];
  if (!l) { location.hash = '#eras'; return ''; }
  const prev = lectures[i - 1], next = lectures[i + 1];
  const states = eraCache.filter(e => e.group === l.era);
  return `<a class="text-link" href="#eras">← Все эпохи</a>
  ${pageHead(`Лекция ${i + 1} из ${lectures.length} · <span data-raw>${esc(l.years)}</span>`, `<span data-raw>${esc(l.title)}</span>`, `<span data-raw>${esc(l.intro)}</span>`)}
  ${uiLang !== 'ru' ? '<div class="note">Тексты лекций — на русском языке.</div>' : ''}
  <div class="lect-layout">
    <article class="card card-pad lect-text" data-raw>${l.sections.map(x => `<h3>${esc(x.h)}</h3><p>${esc(x.t)}</p>`).join('')}</article>
    <aside class="lect-side">
      <section class="card card-pad"><h3>Ключевые даты</h3><div class="timeline">${l.dates.map(d => `<div data-raw><div class="date">${esc(d.d)}</div><small>${esc(d.t)}</small></div>`).join('')}</div></section>
      <section class="card card-pad"><h3>Личности</h3>${l.people.map(p => `<div class="lect-def" data-raw><b>${esc(p.n)}</b><small>${esc(p.t)}</small></div>`).join('')}</section>
      <section class="card card-pad"><h3>Термины</h3>${l.terms.map(p => `<div class="lect-def" data-raw><b>${esc(p.n)}</b><small>${esc(p.t)}</small></div>`).join('')}</section>
      <div class="row wrap"><a href="#map" class="secondary-btn" data-lect-map="${esc(l.period)}">На карте</a><a href="#tests" class="primary-btn">Проверить себя →</a></div>
    </aside>
  </div>
  ${states.length ? `<div class="section-head"><h2>Государства этой эпохи</h2></div><div class="era-grid">${states.map(eraCard).join('')}</div>` : ''}
  <div class="lect-nav">${prev ? `<a class="secondary-btn" href="#lecture/${esc(prev.id)}">← Предыдущая лекция</a>` : '<span></span>'}${next ? `<a class="primary-btn" href="#lecture/${esc(next.id)}">Следующая лекция →</a>` : ''}</div>`;
}
app.addEventListener('click', e => { const m = e.target.closest('[data-lect-map]'); if (m) mapPeriod = m.dataset.lectMap; });

/* ---------- админ-панель (только для role = admin; сервер всё равно проверяет роль) ---------- */
let admTab = 'users', admQ = '', admPick = { lang: 'ru', section: 'ancient', level: 1 };
const fmtDT = t => new Date(t).toLocaleString(uiLocale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
async function admin() {
  if (me.role !== 'admin') { location.hash = '#home'; return ''; }
  const [st, reports, flags] = await Promise.all([api('GET', '/api/admin/stats'), api('GET', '/api/admin/reports'), api('GET', '/api/admin/flags')]);
  const reqN = reports.length + flags.length;
  let body = '';
  if (admTab === 'users') {
    const users = await api('GET', '/api/admin/users?q=' + encodeURIComponent(admQ));
    body = `<div class="adm-search"><input id="admQ" class="date-input" placeholder="Поиск по логину" value="${esc(admQ)}"><button class="secondary-btn" id="admFind">Найти</button></div>
    <div class="adm-list">${users.map(u => `<div class="card adm-user ${u.banned ? 'banned' : ''}" data-uid="${u.id}">
      <div class="adm-user-head"><span class="leader-avatar">${initial(u.username)}</span><div><b>${esc(u.username)}</b>${u.role === 'admin' ? ' <span class="tag">АДМИН</span>' : ''}${u.banned ? ' <span class="tag bad">БАН</span>' : ''}${u.open_flags ? ` <span class="tag warn">⚠ ${u.open_flags}</span>` : ''}<small>с ${esc(new Date(u.created_at).toLocaleDateString(uiLocale()))} · игр: ${u.games}</small></div></div>
      <div class="adm-nums"><span>Ранговый<b>${num(u.rating)}</b></span><span>Дуэли<b>${num(u.duel_rating)}</b></span><span>Турниры<b>${num(u.tour_rating)}</b></span><span>Очки<b>${num(u.points)}</b></span></div>
      ${u.id === me.id ? '<small class="muted">Это ты</small>' : `<div class="adm-edit"><select class="date-input" data-f="kind"><option value="rating">Ранговый рейтинг</option><option value="duel">Рейтинг дуэлей</option><option value="tournament">Рейтинг турниров</option><option value="points">Очки</option></select><input class="date-input" data-f="delta" type="number" placeholder="+100 или −100"><button class="secondary-btn" data-adm="adjust">Применить</button></div>
      <div class="row wrap"><button class="secondary-btn" data-adm="kick">Выгнать</button><button class="${u.banned ? 'secondary-btn' : 'danger-btn'}" data-adm="${u.banned ? 'unban' : 'ban'}">${u.banned ? 'Разбанить' : 'Забанить'}</button><button class="secondary-btn" data-adm="role" data-role="${u.role === 'admin' ? 'player' : 'admin'}">${u.role === 'admin' ? 'Снять админа' : 'Сделать админом'}</button></div>`}
    </div>`).join('') || '<div class="empty">Никого не найдено.</div>'}</div>`;
  } else if (admTab === 'requests') {
    body = `<div class="section-head"><h2>Жалобы и баги</h2><small class="muted">${reports.length}</small></div>
    <div class="adm-list">${reports.map(r => `<div class="card adm-req" data-rid="${r.id}" ${r.target_id ? `data-uid="${r.target_id}"` : ''}><div class="adm-req-head"><span class="tag ${r.kind === 'cheater' ? 'bad' : 'warn'}">${r.kind === 'cheater' ? 'ЧИТЕР' : 'БАГ'}</span><small>от <b>${esc(r.reporter)}</b>${r.target ? ` на <b>${esc(r.target)}</b>` : ''} · ${fmtDT(r.created_at)}</small></div><p>${esc(r.message)}</p>
      <div class="row wrap">${r.target_id ? '<button class="danger-btn" data-adm="ban">Забанить</button><button class="secondary-btn" data-adm="kick">Выгнать</button>' : ''}<button class="primary-btn" data-adm="resolve-report">Разобрано</button></div></div>`).join('') || '<div class="empty">Новых жалоб нет.</div>'}</div>
    <div class="section-head"><h2>Античит</h2><small class="muted">${flags.length}</small></div>
    <div class="adm-list">${flags.map(f => `<div class="card adm-req" data-fid="${f.id}"><div class="adm-req-head"><span class="tag warn">АВТО</span><small><b>${esc(f.username)}</b> · ${esc(f.mode || '')} ${f.correct != null ? `· ${f.correct}/${f.total}` : ''} · ${fmtDT(f.created_at)}</small></div><p>${esc(f.reason)}</p>
      <div class="row wrap"><button class="secondary-btn" data-adm="flag" data-act="dismiss">Ложная тревога</button><button class="secondary-btn" data-adm="flag" data-act="revert">Отменить очки</button><button class="danger-btn" data-adm="flag" data-act="ban">Отменить и забанить</button></div></div>`).join('') || '<div class="empty">Подозрительных игр нет.</div>'}</div>`;
  } else {
    const qs = await api('GET', '/api/admin/questions');
    const secs = [['ancient', 'Древность'], ['medieval', 'Средние века'], ['modern', 'Новое время']];
    body = `<section class="card card-pad"><h3 class="adm-h">Куда добавить</h3>
      <div class="adm-picks"><div><small>ЯЗЫК</small>${seg('admLang', LANGS, admPick.lang)}</div><div><small>РАЗДЕЛ</small>${seg('admSec', secs, admPick.section)}</div><div><small>СЛОЖНОСТЬ</small>${seg('admLvl', [[1, 'A'], [2, 'B'], [3, 'C'], [4, 'D']], admPick.level)}</div></div></section>
    <div class="columns">
      <section class="card card-pad"><h3 class="adm-h">Написать вопрос</h3>
        <label class="field"><span>ВОПРОС</span><textarea id="aqQ" maxlength="500"></textarea></label>
        <label class="field"><span>ПРАВИЛЬНЫЙ ОТВЕТ</span><input id="aqA" maxlength="500"></label>
        <label class="field"><span>НЕПРАВИЛЬНЫЕ ВАРИАНТЫ</span><input id="aqW1" maxlength="500"><input id="aqW2" maxlength="500" style="margin-top:6px"><input id="aqW3" maxlength="500" style="margin-top:6px"></label>
        <button class="primary-btn" id="aqSave">Добавить вопрос</button></section>
      <section class="card card-pad"><h3 class="adm-h">Из TXT-файла</h3>
        <p class="small muted">Одна строка — один вопрос:<br><code>Вопрос | Правильный | Неверный 1 | Неверный 2 | Неверный 3</code><br>До 100 строк за раз. Строки с # пропускаются.</p>
        <input type="file" id="aqFile" accept=".txt,text/plain">
        <textarea id="aqText" class="adm-txt" placeholder="Или вставь строки сюда"></textarea>
        <button class="primary-btn" id="aqBulk">Загрузить вопросы</button></section>
    </div>
    <div class="section-head"><h2>Добавленные вопросы</h2><small class="muted">${qs.length}</small></div>
    <div class="adm-list">${qs.map(q => `<div class="card adm-req" data-qid="${q.id}"><div class="adm-req-head"><span class="tag">${esc(q.lang.toUpperCase())} · ${'ABCD'[q.level - 1]}</span><small>${esc((secs.find(x => x[0] === q.section) || [, ''])[1])} · ${esc(q.creator)} · ${fmtDT(q.created_at)}</small></div><p><b>${esc(q.question)}</b></p><small>✓ ${esc(q.answer)} · ✗ ${q.wrong.map(esc).join(' · ✗ ')}</small><div class="row wrap" style="margin-top:8px"><button class="secondary-btn" data-adm="del-q">Удалить</button></div></div>`).join('') || '<div class="empty">Пока ничего не добавлено.</div>'}</div>`;
  }
  return `<div data-raw>${pageHead('АДМИНИСТРАТОР', 'Админ-панель', 'Игроки, жалобы и вопросы. Все изменения сразу сохраняются в базе.')}
  <div class="stats-grid">${stat('Игроков', num(st.users), `${st.active_24h} за сутки`, '◉')}${stat('Реквесты', reqN, 'жалобы и античит', '⚑')}${stat('Забанено', st.banned, 'аккаунтов', '⛔')}${stat('Тестов', num(st.quizzes), `${num(st.ranked)} ранговых`, '▤')}</div>
  <div class="seg adm-tabs" data-seg="admTab">${[['users', 'Игроки'], ['requests', `Реквесты${reqN ? ` <i class="badge">${reqN}</i>` : ''}`], ['questions', 'Вопросы']].map(([v, l]) => `<button type="button" data-v="${v}" class="${v === admTab ? 'on' : ''}">${l}</button>`).join('')}</div>
  ${body}</div>`;
}
const admDo = async (fn, ok) => { try { await fn(); toast(ok); route(); } catch (err) { toast(err.message); } };
app.addEventListener('click', async e => {
  const tab = e.target.closest('[data-seg^="adm"] button');
  if (tab) {
    const g = tab.parentElement.dataset.seg, v = tab.dataset.v;
    if (g === 'admTab') { admTab = v; return route(); }
    if (g === 'admLang') admPick.lang = v; else if (g === 'admSec') admPick.section = v; else if (g === 'admLvl') admPick.level = +v;
    return;
  }
  if (e.target.closest('#admFind')) { admQ = $('admQ').value.trim(); return route(); }
  const b = e.target.closest('[data-adm]');
  if (!b) {
    if (e.target.closest('#aqSave')) admDo(() => api('POST', '/api/admin/questions', { ...admPick, question: $('aqQ').value, answer: $('aqA').value, wrong: [$('aqW1').value, $('aqW2').value, $('aqW3').value] }), 'Вопрос добавлен');
    if (e.target.closest('#aqBulk')) admDo(async () => { const r = await api('POST', '/api/admin/questions', { ...admPick, text: $('aqText').value }); toast(`Добавлено вопросов: ${r.created}`); }, 'Готово');
    return;
  }
  const card = b.closest('[data-uid],[data-rid],[data-fid],[data-qid]'), uid = b.closest('[data-uid]')?.dataset.uid, a = b.dataset.adm;
  const name = card?.querySelector('b')?.textContent || '';
  if (a === 'ban' && !confirm(`Забанить ${name}? Игрок сразу выйдет из аккаунта.`)) return;
  if (a === 'kick') return admDo(() => api('POST', `/api/admin/users/${uid}/kick`, {}), 'Игрок выгнан из аккаунта');
  if (a === 'ban' || a === 'unban') return admDo(() => api('POST', `/api/admin/users/${uid}/ban`, { banned: a === 'ban' }), a === 'ban' ? 'Аккаунт заблокирован' : 'Бан снят');
  if (a === 'role') return admDo(() => api('POST', `/api/admin/users/${uid}/role`, { role: b.dataset.role }), 'Роль изменена');
  if (a === 'adjust') {
    const kind = card.querySelector('[data-f="kind"]').value, delta = parseInt(card.querySelector('[data-f="delta"]').value, 10);
    if (!delta) return toast('Введи число, например 100 или -100');
    return admDo(() => kind === 'points' ? api('POST', `/api/admin/users/${uid}/points`, { delta }) : api('POST', `/api/admin/users/${uid}/rating`, { delta, kind }), `${delta > 0 ? '+' : ''}${delta} начислено`);
  }
  if (a === 'resolve-report') return admDo(() => api('POST', `/api/admin/reports/${card.dataset.rid}/resolve`, {}), 'Отмечено как разобранное');
  if (a === 'flag') return admDo(() => api('POST', `/api/admin/flags/${card.dataset.fid}/resolve`, { action: b.dataset.act }), 'Готово');
  if (a === 'del-q' && confirm('Удалить вопрос?')) return admDo(() => api('DELETE', `/api/admin/questions/${card.dataset.qid}`, {}), 'Вопрос удалён');
});
app.addEventListener('keydown', e => { if (e.key === 'Enter' && e.target.id === 'admQ') { admQ = e.target.value.trim(); route(); } });
app.addEventListener('change', e => {
  if (e.target.id !== 'aqFile' || !e.target.files[0]) return;
  const f = e.target.files[0];
  if (f.size > 200000) return toast('Файл больше 200 КБ');
  f.text().then(t => { $('aqText').value = t; toast('Файл загружен — проверь и нажми «Загрузить вопросы»'); });
});

/* ---------- профиль ---------- */
async function profile() {
  await refreshMe();
  const [st, ach, hist] = await Promise.all([loadStats(), api('GET', '/api/achievements'), api('GET', '/api/quiz/history')]);
  const since = new Date(me.created_at).toLocaleDateString(uiLocale(), { month: 'long', year: 'numeric' });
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
    <div class="settings-row"><div><b>Дата ЕНТ</b><small>Обратный отсчёт на главной и в режиме ЕНТ</small></div><span class="row"><input type="date" id="entDate" class="date-input" value="${esc(me.ent_date || '')}"><button class="secondary-btn" id="entDateSave">OK</button></span></div>
    <div class="settings-row"><div><b>Показывать таймер</b><small>Обратный отсчёт во время вопроса</small></div>${sw('timer')}</div>
    <div class="settings-row"><div><b>Звук ответа</b><small>Короткий сигнал: верно или нет</small></div>${sw('sound')}</div>
    <div class="settings-row"><div><b>Язык интерфейса</b><small>Меню, кнопки и подсказки сайта</small></div><div class="seg" data-seg="ui" data-raw>${UI_LANGS.map(([v, l]) => `<button type="button" data-v="${v}" class="${v === uiLang ? 'on' : ''}">${l}</button>`).join('')}</div></div>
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
  map: ['Историческая карта', map], lecture: ['Лекция', lecture], exam: ['Режим ЕНТ', exam], duel: ['Дуэль', duel], tournament: ['Турнир дня', tournament], profile: ['Профиль', profile], settings: ['Настройки', settings], admin: ['Админ-панель', admin],
};
const navOf = { quiz: 'tests', result: 'tests', era: 'eras', lecture: 'eras', duel: 'competition', tournament: 'competition' };
let routeSeq = 0;
async function route() {
  if (!me) return;
  let [key, arg] = (location.hash.slice(1) || 'home').split('/');
  if (key === 'lectures') { key = 'eras'; history.replaceState(null, '', '#eras'); }
  if (!routes[key]) key = 'home';
  if (key !== 'quiz') {
    clearInterval(Q.timer);
    if (Q.id && guard.on) guardOff(); // ушёл со страницы теста через меню
  }
  clearInterval(duelPoll);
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
$('mobileBrand').addEventListener('click', () => { location.hash = 'home'; });
$('topAvatar').addEventListener('click', () => { location.hash = 'profile'; });
boot().then(() => { if (!me) showAuth(); });
