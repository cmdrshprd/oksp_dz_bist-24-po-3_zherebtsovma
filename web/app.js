'use strict';

// Credentials and current user live strictly in memory (no persistent web storage, no API caching).
let authHeader = null;
let currentUser = null;

let currentPage = 1;
const pageSize = 20;
let currentTicketId = null;

const el = {
  loginForm: document.getElementById('login-form'),
  loginEmail: document.getElementById('login-email'),
  loginPassword: document.getElementById('login-password'),
  userBadge: document.getElementById('user-badge'),
  logoutBtn: document.getElementById('logout-btn'),
  navTabs: document.getElementById('nav-tabs'),
  tabTickets: document.getElementById('tab-tickets'),
  tabSummary: document.getElementById('tab-summary'),
  globalMessage: document.getElementById('global-message'),
  loginPlaceholder: document.getElementById('login-placeholder'),
  screenTickets: document.getElementById('screen-tickets'),
  screenDetail: document.getElementById('screen-detail'),
  screenSummary: document.getElementById('screen-summary'),
  filterStatus: document.getElementById('filter-status'),
  filterCategory: document.getElementById('filter-category'),
  refreshTicketsBtn: document.getElementById('refresh-tickets-btn'),
  ticketsTbody: document.getElementById('tickets-tbody'),
  prevPageBtn: document.getElementById('prev-page-btn'),
  nextPageBtn: document.getElementById('next-page-btn'),
  paginationInfo: document.getElementById('pagination-info'),
  createTicketForm: document.getElementById('create-ticket-form'),
  newTicketTitle: document.getElementById('new-ticket-title'),
  newTicketCategory: document.getElementById('new-ticket-category'),
  newTicketDescription: document.getElementById('new-ticket-description'),
  backToListBtn: document.getElementById('back-to-list-btn'),
  detailActions: document.getElementById('detail-actions'),
  detailTitle: document.getElementById('detail-title'),
  detailMeta: document.getElementById('detail-meta'),
  detailDescription: document.getElementById('detail-description'),
  detailComments: document.getElementById('detail-comments'),
  addCommentForm: document.getElementById('add-comment-form'),
  commentBody: document.getElementById('comment-body'),
  refreshSummaryBtn: document.getElementById('refresh-summary-btn'),
  summaryTbody: document.getElementById('summary-tbody'),
  summaryTfoot: document.getElementById('summary-tfoot'),
};

function encodeBasicAuth(email, password) {
  const bytes = new TextEncoder().encode(email + ':' + password);
  let binary = '';
  for (const b of bytes) {
    binary += String.fromCharCode(b);
  }
  return 'Basic ' + btoa(binary);
}

function showMessage(text, kind) {
  if (!text) {
    el.globalMessage.textContent = '';
    el.globalMessage.className = 'banner hidden';
    return;
  }
  el.globalMessage.textContent = text;
  el.globalMessage.className = 'banner ' + (kind === 'success' ? 'success' : 'error');
}

function formatDate(isoStr) {
  if (!isoStr) {
    return '—';
  }
  const d = new Date(isoStr);
  if (Number.isNaN(d.getTime())) {
    return isoStr;
  }
  return d.toLocaleString('ru-RU');
}

function makeBadge(text, className) {
  const span = document.createElement('span');
  span.className = 'badge ' + className;
  span.textContent = text;
  return span;
}

function makeCell(content) {
  const td = document.createElement('td');
  if (content instanceof Node) {
    td.appendChild(content);
  } else {
    td.textContent = String(content);
  }
  return td;
}

function setLoggedOutUI() {
  authHeader = null;
  currentUser = null;
  currentTicketId = null;
  currentPage = 1;

  el.userBadge.textContent = '';
  el.userBadge.classList.add('hidden');
  el.logoutBtn.classList.add('hidden');
  el.navTabs.classList.add('hidden');
  el.tabSummary.classList.add('hidden');

  el.screenTickets.classList.add('hidden');
  el.screenDetail.classList.add('hidden');
  el.screenSummary.classList.add('hidden');
  el.loginPlaceholder.classList.remove('hidden');
}

function setLoggedInUI(user) {
  currentUser = user;
  el.userBadge.textContent = user.full_name + ' (' + user.role + ')';
  el.userBadge.classList.remove('hidden');
  el.logoutBtn.classList.remove('hidden');
  el.navTabs.classList.remove('hidden');
  el.loginPlaceholder.classList.add('hidden');

  if (user.role === 'agent') {
    el.tabSummary.classList.remove('hidden');
  } else {
    el.tabSummary.classList.add('hidden');
  }
}

function setActiveScreen(name) {
  el.screenTickets.classList.toggle('hidden', name !== 'tickets');
  el.screenDetail.classList.toggle('hidden', name !== 'detail');
  el.screenSummary.classList.toggle('hidden', name !== 'summary');

  el.tabTickets.classList.toggle('active', name === 'tickets' || name === 'detail');
  el.tabSummary.classList.toggle('active', name === 'summary');
}

async function apiFetch(path, options, overrideAuthHeader) {
  const header = overrideAuthHeader || authHeader;
  if (!header) {
    throw new Error('Требуется вход в систему');
  }

  const opts = Object.assign({ method: 'GET', cache: 'no-store' }, options || {});
  const headers = new Headers(opts.headers || {});
  headers.set('Authorization', header);
  if (opts.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  opts.headers = headers;

  const response = await fetch(path, opts);
  let data = null;
  const text = await response.text();
  if (text) {
    try {
      data = JSON.parse(text);
    } catch (_) {
      data = null;
    }
  }

  if (!response.ok) {
    if (response.status === 401 && !overrideAuthHeader) {
      setLoggedOutUI();
    }
    const errMsg = (data && data.error) ? data.error : ('Ошибка HTTP ' + response.status);
    throw new Error(errMsg);
  }

  return data;
}

async function loadCategories() {
  const data = await apiFetch('/api/categories');
  const items = Array.isArray(data && data.items) ? data.items : [];

  const prevFilterValue = el.filterCategory.value;
  const filterOptions = [];
  const allOpt = document.createElement('option');
  allOpt.value = '';
  allOpt.textContent = 'Все категории';
  filterOptions.push(allOpt);

  const createOptions = [];
  for (const cat of items) {
    const opt1 = document.createElement('option');
    opt1.value = String(cat.id);
    opt1.textContent = cat.name;
    filterOptions.push(opt1);

    const opt2 = document.createElement('option');
    opt2.value = String(cat.id);
    opt2.textContent = cat.name + ' (SLA ' + cat.sla_minutes + ' мин)';
    createOptions.push(opt2);
  }

  el.filterCategory.replaceChildren(...filterOptions);
  if (prevFilterValue && items.some((c) => String(c.id) === prevFilterValue)) {
    el.filterCategory.value = prevFilterValue;
  }

  const prevCreateValue = el.newTicketCategory.value;
  el.newTicketCategory.replaceChildren(...createOptions);
  if (prevCreateValue && items.some((c) => String(c.id) === prevCreateValue)) {
    el.newTicketCategory.value = prevCreateValue;
  }
}

async function loadTickets() {
  const params = new URLSearchParams();
  params.set('page', String(currentPage));
  params.set('size', String(pageSize));
  if (el.filterStatus.value) {
    params.set('status', el.filterStatus.value);
  }
  if (el.filterCategory.value) {
    params.set('category_id', el.filterCategory.value);
  }

  const data = await apiFetch('/api/tickets?' + params.toString());
  const items = Array.isArray(data && data.items) ? data.items : [];
  const total = typeof (data && data.total) === 'number' ? data.total : 0;
  const page = typeof (data && data.page) === 'number' ? data.page : currentPage;
  const size = typeof (data && data.size) === 'number' ? data.size : pageSize;
  const totalPages = Math.max(1, Math.ceil(total / size));

  currentPage = page;

  const rows = [];
  if (items.length === 0) {
    const tr = document.createElement('tr');
    const td = document.createElement('td');
    td.colSpan = 6;
    td.className = 'muted';
    td.textContent = 'Заявки не найдены';
    tr.appendChild(td);
    rows.push(tr);
  } else {
    for (const item of items) {
      const tr = document.createElement('tr');
      tr.appendChild(makeCell(item.id));
      tr.appendChild(makeCell(item.title));
      tr.appendChild(makeCell(makeBadge(item.status, 'badge-' + item.status)));
      tr.appendChild(makeCell(item.category_name));
      tr.appendChild(makeCell(formatDate(item.created_at)));

      const openBtn = document.createElement('button');
      openBtn.type = 'button';
      openBtn.textContent = 'Открыть';
      openBtn.addEventListener('click', () => {
        openTicketDetail(item.id);
      });
      tr.appendChild(makeCell(openBtn));
      rows.push(tr);
    }
  }

  el.ticketsTbody.replaceChildren(...rows);
  el.paginationInfo.textContent =
    'Страница ' + page + ' из ' + totalPages + ' (всего ' + total + ')';
  el.prevPageBtn.disabled = page <= 1;
  el.nextPageBtn.disabled = page >= totalPages;
}

async function showTicketsScreen() {
  showMessage('', 'error');
  setActiveScreen('tickets');
  try {
    await loadCategories();
    await loadTickets();
  } catch (err) {
    showMessage(err.message, 'error');
  }
}

function addMetaField(container, label, valueNodeOrText) {
  const box = document.createElement('div');
  const strong = document.createElement('div');
  strong.className = 'muted';
  strong.style.fontSize = '12px';
  strong.textContent = label;
  box.appendChild(strong);

  const val = document.createElement('div');
  if (valueNodeOrText instanceof Node) {
    val.appendChild(valueNodeOrText);
  } else {
    val.textContent = String(valueNodeOrText);
  }
  box.appendChild(val);
  container.appendChild(box);
}

function renderTicketDetail(ticket) {
  currentTicketId = ticket.id;
  el.detailTitle.textContent = '#' + ticket.id + ' — ' + ticket.title;
  el.detailDescription.textContent = ticket.description;

  const metaNodes = document.createDocumentFragment();
  addMetaField(metaNodes, 'Статус', makeBadge(ticket.status, 'badge-' + ticket.status));

  const catText = ticket.category
    ? ticket.category.name + ' (SLA: ' + ticket.category.sla_minutes + ' мин)'
    : '—';
  addMetaField(metaNodes, 'Категория и SLA', catText);

  const authorText = ticket.author
    ? ticket.author.full_name + ' (' + ticket.author.role + ')'
    : '—';
  addMetaField(metaNodes, 'Автор', authorText);

  const reactionText =
    ticket.reaction_minutes !== null && ticket.reaction_minutes !== undefined
      ? Number(ticket.reaction_minutes).toFixed(2) + ' мин'
      : 'ожидает ответа';
  addMetaField(metaNodes, 'Время реакции', reactionText);

  const slaBadge = ticket.sla_breached
    ? makeBadge('Нарушен SLA', 'badge-breach')
    : makeBadge('В рамках SLA', 'badge-ok');
  addMetaField(metaNodes, 'Соблюдение SLA', slaBadge);

  addMetaField(metaNodes, 'Создана', formatDate(ticket.created_at));
  addMetaField(metaNodes, 'Обновлена', formatDate(ticket.updated_at));
  if (ticket.closed_at) {
    addMetaField(metaNodes, 'Закрыта', formatDate(ticket.closed_at));
  }

  el.detailMeta.replaceChildren(metaNodes);

  // Status transition button is strictly restricted to agents.
  const actionButtons = [];
  if (currentUser && currentUser.role === 'agent') {
    if (ticket.status === 'new') {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'primary';
      btn.textContent = 'Взять в работу';
      btn.addEventListener('click', () => changeTicketStatus(ticket.id, 'in_progress'));
      actionButtons.push(btn);
    } else if (ticket.status === 'in_progress') {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'primary';
      btn.textContent = 'Закрыть заявку';
      btn.addEventListener('click', () => changeTicketStatus(ticket.id, 'closed'));
      actionButtons.push(btn);
    }
  }
  el.detailActions.replaceChildren(...actionButtons);

  // Chronological comments list.
  const comments = Array.isArray(ticket.comments) ? ticket.comments : [];
  if (comments.length === 0) {
    const empty = document.createElement('p');
    empty.className = 'muted';
    empty.textContent = 'Комментариев пока нет';
    el.detailComments.replaceChildren(empty);
  } else {
    const nodes = comments.map((cm) => {
      const wrap = document.createElement('div');
      wrap.className = 'comment-item';

      const hdr = document.createElement('div');
      hdr.className = 'comment-header';

      const who = document.createElement('span');
      who.textContent = cm.author_name + ' (' + cm.author_role + ')';
      const when = document.createElement('span');
      when.textContent = formatDate(cm.created_at);
      hdr.appendChild(who);
      hdr.appendChild(when);

      const body = document.createElement('div');
      body.className = 'comment-body';
      body.textContent = cm.body;

      wrap.appendChild(hdr);
      wrap.appendChild(body);
      return wrap;
    });
    el.detailComments.replaceChildren(...nodes);
  }

  // Comment creation is allowed only when status === 'in_progress'.
  if (ticket.status === 'in_progress') {
    el.addCommentForm.classList.remove('hidden');
  } else {
    el.addCommentForm.classList.add('hidden');
    el.commentBody.value = '';
  }
}

async function openTicketDetail(ticketId) {
  showMessage('', 'error');
  try {
    const ticket = await apiFetch('/api/tickets/' + encodeURIComponent(String(ticketId)));
    renderTicketDetail(ticket);
    setActiveScreen('detail');
  } catch (err) {
    showMessage(err.message, 'error');
  }
}

async function changeTicketStatus(ticketId, nextStatus) {
  showMessage('', 'error');
  try {
    await apiFetch('/api/tickets/' + encodeURIComponent(String(ticketId)) + '/status', {
      method: 'PATCH',
      body: JSON.stringify({ status: nextStatus }),
    });
    const updated = await apiFetch('/api/tickets/' + encodeURIComponent(String(ticketId)));
    renderTicketDetail(updated);
    showMessage('Статус заявки обновлён на ' + nextStatus, 'success');
  } catch (err) {
    showMessage(err.message, 'error');
  }
}

async function loadSummary() {
  const data = await apiFetch('/api/summary');
  const categories = Array.isArray(data && data.categories) ? data.categories : [];

  const bodyRows = categories.map((cat) => {
    const tr = document.createElement('tr');
    tr.appendChild(makeCell(cat.category_name));
    tr.appendChild(makeCell(cat.sla_minutes));
    tr.appendChild(makeCell(cat.open_count));
    tr.appendChild(makeCell(cat.total_count));
    tr.appendChild(makeCell(cat.breached_count));
    tr.appendChild(makeCell((Number(cat.breach_rate || 0) * 100).toFixed(2) + '%'));
    return tr;
  });
  el.summaryTbody.replaceChildren(...bodyRows);

  const totalRow = document.createElement('tr');
  totalRow.appendChild(makeCell('Итого'));
  totalRow.appendChild(makeCell('—'));
  totalRow.appendChild(makeCell(data.total_open_count ?? 0));
  totalRow.appendChild(makeCell(data.total_tickets ?? 0));
  totalRow.appendChild(makeCell(data.total_breached_count ?? 0));
  totalRow.appendChild(makeCell((Number(data.total_breach_rate || 0) * 100).toFixed(2) + '%'));
  el.summaryTfoot.replaceChildren(totalRow);
}

async function showSummaryScreen() {
  if (!currentUser || currentUser.role !== 'agent') {
    showMessage('Раздел «Сводка» доступен только сотрудникам', 'error');
    return;
  }
  showMessage('', 'error');
  try {
    await loadSummary();
    setActiveScreen('summary');
  } catch (err) {
    showMessage(err.message, 'error');
  }
}

el.loginForm.addEventListener('submit', async (event) => {
  event.preventDefault();
  showMessage('', 'error');
  const email = el.loginEmail.value.trim();
  const password = el.loginPassword.value;
  if (!email || !password) {
    showMessage('Введите email и пароль', 'error');
    return;
  }

  const candidateAuth = encodeBasicAuth(email, password);
  try {
    const user = await apiFetch('/api/me', { method: 'GET' }, candidateAuth);
    authHeader = candidateAuth;
    currentPage = 1;
    currentTicketId = null;
    setLoggedInUI(user);
    await showTicketsScreen();
  } catch (err) {
    setLoggedOutUI();
    showMessage(err.message, 'error');
  }
});

el.logoutBtn.addEventListener('click', () => {
  el.loginPassword.value = '';
  setLoggedOutUI();
  showMessage('', 'error');
});

el.tabTickets.addEventListener('click', () => {
  showTicketsScreen();
});

el.tabSummary.addEventListener('click', () => {
  showSummaryScreen();
});

el.filterStatus.addEventListener('change', () => {
  currentPage = 1;
  showMessage('', 'error');
  loadTickets().catch((err) => showMessage(err.message, 'error'));
});

el.filterCategory.addEventListener('change', () => {
  currentPage = 1;
  showMessage('', 'error');
  loadTickets().catch((err) => showMessage(err.message, 'error'));
});

el.refreshTicketsBtn.addEventListener('click', () => {
  showMessage('', 'error');
  loadTickets().catch((err) => showMessage(err.message, 'error'));
});

el.prevPageBtn.addEventListener('click', () => {
  if (currentPage > 1) {
    currentPage -= 1;
    showMessage('', 'error');
    loadTickets().catch((err) => showMessage(err.message, 'error'));
  }
});

el.nextPageBtn.addEventListener('click', () => {
  currentPage += 1;
  showMessage('', 'error');
  loadTickets().catch((err) => showMessage(err.message, 'error'));
});

el.createTicketForm.addEventListener('submit', async (event) => {
  event.preventDefault();
  showMessage('', 'error');

  const title = el.newTicketTitle.value.trim();
  const description = el.newTicketDescription.value.trim();
  const categoryId = Number(el.newTicketCategory.value);

  if (!title || !description || !Number.isInteger(categoryId) || categoryId <= 0) {
    showMessage('Заполните заголовок, категорию и описание', 'error');
    return;
  }

  try {
    const created = await apiFetch('/api/tickets', {
      method: 'POST',
      body: JSON.stringify({
        title: title,
        description: description,
        category_id: categoryId,
      }),
    });
    el.newTicketTitle.value = '';
    el.newTicketDescription.value = '';
    currentPage = 1;
    await loadTickets();
    showMessage('Заявка #' + created.id + ' создана', 'success');
  } catch (err) {
    showMessage(err.message, 'error');
  }
});

el.backToListBtn.addEventListener('click', () => {
  currentTicketId = null;
  showTicketsScreen();
});

el.addCommentForm.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (!currentTicketId) {
    return;
  }
  showMessage('', 'error');

  const body = el.commentBody.value.trim();
  if (!body) {
    showMessage('Введите текст комментария', 'error');
    return;
  }

  try {
    await apiFetch('/api/tickets/' + encodeURIComponent(String(currentTicketId)) + '/comments', {
      method: 'POST',
      body: JSON.stringify({ body: body }),
    });
    el.commentBody.value = '';
    const updated = await apiFetch('/api/tickets/' + encodeURIComponent(String(currentTicketId)));
    renderTicketDetail(updated);
    showMessage('Комментарий добавлен', 'success');
  } catch (err) {
    showMessage(err.message, 'error');
  }
});

el.refreshSummaryBtn.addEventListener('click', () => {
  showMessage('', 'error');
  loadSummary().catch((err) => showMessage(err.message, 'error'));
});
