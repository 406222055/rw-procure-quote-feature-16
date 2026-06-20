const state = {
  requests: [],
  quotes: [],
  orders: [],
};

const money = new Intl.NumberFormat('zh-CN', {
  style: 'currency',
  currency: 'CNY',
});

const $ = (selector) => document.querySelector(selector);

document.addEventListener('DOMContentLoaded', () => {
  const requiredDate = new Date();
  requiredDate.setDate(requiredDate.getDate() + 21);
  $('#request-form').requiredDate.value = requiredDate.toISOString().slice(0, 10);

  const validUntil = new Date();
  validUntil.setDate(validUntil.getDate() + 10);
  $('#quote-form').validUntil.value = validUntil.toISOString().slice(0, 10);

  document.querySelectorAll('.nav-item').forEach((button) => {
    button.addEventListener('click', () => {
      document.querySelectorAll('.nav-item').forEach((item) => item.classList.remove('active'));
      button.classList.add('active');
      document.getElementById(button.dataset.target)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
  });

  $('#refresh-btn').addEventListener('click', loadOverview);
  $('#request-form').addEventListener('submit', createRequest);
  $('#quote-form').addEventListener('submit', createQuote);
  loadOverview();
});

async function loadOverview() {
  const data = await api('/api/overview');
  applyState(data);
  toast('数据已刷新');
}

async function createRequest(event) {
  event.preventDefault();
  const form = event.currentTarget;
  const payload = {
    itemName: form.itemName.value.trim(),
    quantity: Number(form.quantity.value),
    unit: form.unit.value.trim(),
    budgetCents: toCents(form.budget.value),
    requiredDate: form.requiredDate.value,
    requester: form.requester.value.trim(),
    note: form.note.value.trim(),
  };
  const data = await api('/api/requests', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
  applyState(data);
  form.reset();
  toast('询价单已创建');
}

async function createQuote(event) {
  event.preventDefault();
  const form = event.currentTarget;
  const requestId = form.requestId.value;
  if (!requestId) {
    toast('请先选择询价单');
    return;
  }
  const payload = {
    supplierName: form.supplierName.value.trim(),
    unitPriceCents: toCents(form.unitPrice.value),
    freightCents: toCents(form.freight.value),
    leadDays: Number(form.leadDays.value),
    paymentTerms: form.paymentTerms.value.trim(),
    validUntil: form.validUntil.value,
    remark: form.remark.value.trim(),
  };
  const data = await api(`/api/requests/${requestId}/quotes`, {
    method: 'POST',
    body: JSON.stringify(payload),
  });
  applyState(data);
  toast('报价已保存');
}

async function createOrder(requestId, quoteId) {
  const data = await api(`/api/requests/${requestId}/orders`, {
    method: 'POST',
    body: JSON.stringify({ quoteId }),
  });
  applyState(data);
  toast('采购订单已生成');
}

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { 'Content-Type': 'application/json' },
    ...options,
  });
  const data = await response.json();
  if (!response.ok) {
    throw new Error(data.error || 'request failed');
  }
  return data;
}

function applyState(data) {
  state.requests = data.requests || [];
  state.quotes = data.quotes || [];
  state.orders = data.orders || [];
  renderMetrics();
  renderSelects();
  renderRequests();
}

function renderMetrics() {
  const openRequests = state.requests.filter((item) => item.status === 'quoting').length;
  const quoteCount = state.quotes.length;
  const orderCount = state.orders.length;
  const totalSpend = state.orders.reduce((sum, order) => sum + order.totalCents, 0);
  $('#metrics').innerHTML = [
    metric('待比价询价单', openRequests),
    metric('已收报价', quoteCount),
    metric('已生成订单', orderCount),
    metric('订单金额', formatCents(totalSpend)),
  ].join('');
}

function metric(label, value) {
  return `<div class="metric"><span>${escapeHTML(label)}</span><strong>${escapeHTML(String(value))}</strong></div>`;
}

function renderSelects() {
  const quoting = state.requests.filter((item) => item.status === 'quoting');
  $('#quote-request-select').innerHTML = quoting.length
    ? quoting.map((request) => `<option value="${request.id}">${escapeHTML(request.itemName)} · ${request.quantity}${escapeHTML(request.unit)}</option>`).join('')
    : '<option value="">暂无可报价询价单</option>';
}

function renderRequests() {
  if (!state.requests.length) {
    $('#request-list').innerHTML = '<div class="empty">暂无询价单。</div>';
    return;
  }
  $('#request-list').innerHTML = state.requests.map(renderRequestCard).join('');
  document.querySelectorAll('[data-order]').forEach((button) => {
    button.addEventListener('click', () => {
      createOrder(button.dataset.requestId, button.dataset.quoteId).catch((error) => toast(error.message));
    });
  });
  document.querySelectorAll('.detail-toggle').forEach((button) => {
    button.addEventListener('click', () => {
      const quoteId = button.dataset.quoteId;
      const row = document.querySelector(`.score-detail-row[data-detail-for="${quoteId}"]`);
      if (row) {
        const isHidden = row.style.display === 'none';
        row.style.display = isHidden ? 'table-row' : 'none';
        button.textContent = isHidden ? '收起详情' : '评分详情';
      }
    });
  });
}

function renderRequestCard(request) {
  const quotes = state.quotes.filter((quote) => quote.requestId === request.id);
  const order = state.orders.find((item) => item.requestId === request.id);
  const statusBadge = order
    ? `<span class="badge done">已下单 ${escapeHTML(order.orderNo)}</span>`
    : '<span class="badge warn">报价中</span>';
  return `
    <article class="request-card">
      <div class="request-head">
        <div>
          <h3>${escapeHTML(request.itemName)}</h3>
          <div class="request-meta">
            <span class="badge">${request.quantity}${escapeHTML(request.unit)}</span>
            <span class="badge">预算 ${formatCents(request.budgetCents)}</span>
            <span class="badge">需求 ${escapeHTML(request.requiredDate)}</span>
            <span class="badge">申请 ${escapeHTML(request.requester)}</span>
            ${statusBadge}
          </div>
        </div>
        <div>${quotes.length} 家报价</div>
      </div>
      ${quotes.length ? renderQuoteTable(request, quotes, order) : '<div class="empty">尚未录入供应商报价。</div>'}
    </article>
  `;
}

function renderQuoteTable(request, quotes, order) {
  return `
    <div class="quote-score-legend">
      <span class="legend-title">评分权重说明：</span>
      <span class="legend-item"><span class="legend-dot price"></span>总价 50%</span>
      <span class="legend-item"><span class="legend-dot lead"></span>交期 30%</span>
      <span class="legend-item"><span class="legend-dot payment"></span>付款账期 20%</span>
    </div>
    <table class="quote-table">
      <thead>
        <tr>
          <th>供应商</th>
          <th>单价</th>
          <th>运费</th>
          <th>总价</th>
          <th>交期</th>
          <th>付款</th>
          <th>综合评分</th>
          <th>操作</th>
        </tr>
      </thead>
      <tbody>
        ${quotes.map((quote) => `
          <tr class="${quote.isBestComposite ? 'row-best-composite' : ''}">
            <td>
              ${escapeHTML(quote.supplierName)}
              <div class="badges">
                ${quote.isRecommended ? '<span class="badge done">最低价</span>' : ''}
                ${quote.isBestComposite ? '<span class="badge star">综合最优</span>' : ''}
              </div>
            </td>
            <td>${formatCents(quote.unitPriceCents)}</td>
            <td>${formatCents(quote.freightCents)}</td>
            <td><strong>${formatCents(quote.totalCents)}</strong></td>
            <td>${quote.leadDays} 天</td>
            <td>${escapeHTML(quote.paymentTerms)}</td>
            <td>
              <div class="composite-score">
                <strong class="score-value">${quote.score.composite.toFixed(1)}</strong>
                <div class="score-bar">
                  <div class="score-bar-fill price" style="width:${quote.score.priceScore * 0.5}%"></div>
                  <div class="score-bar-fill lead" style="width:${quote.score.leadScore * 0.3}%"></div>
                  <div class="score-bar-fill payment" style="width:${quote.score.paymentScore * 0.2}%"></div>
                </div>
              </div>
            </td>
            <td>
              <button class="order-button" data-order data-request-id="${request.id}" data-quote-id="${quote.id}" ${order ? 'disabled' : ''}>
                ${order ? '已下单' : '生成订单'}
              </button>
              <button class="ghost-button detail-toggle" data-quote-id="${quote.id}" style="margin-top:6px;min-height:30px;padding:0 10px;font-size:12px;">
                评分详情
              </button>
            </td>
          </tr>
          <tr class="score-detail-row" data-detail-for="${quote.id}" style="display:none;">
            <td colspan="8">
              <div class="score-detail">
                <div class="score-detail-grid">
                  <div class="score-detail-item">
                    <div class="score-detail-label"><span class="legend-dot price"></span>总价得分</div>
                    <div class="score-detail-value">${quote.score.priceScore.toFixed(1)} <span class="score-detail-sub">/ 100 × 50%</span></div>
                    <div class="score-detail-bar"><div class="score-detail-bar-fill price" style="width:${quote.score.priceScore}%"></div></div>
                    <div class="score-detail-note">实际总价 ${formatCents(quote.totalCents)}（越低越好）</div>
                  </div>
                  <div class="score-detail-item">
                    <div class="score-detail-label"><span class="legend-dot lead"></span>交期得分</div>
                    <div class="score-detail-value">${quote.score.leadScore.toFixed(1)} <span class="score-detail-sub">/ 100 × 30%</span></div>
                    <div class="score-detail-bar"><div class="score-detail-bar-fill lead" style="width:${quote.score.leadScore}%"></div></div>
                    <div class="score-detail-note">交期 ${quote.leadDays} 天（越短越好）</div>
                  </div>
                  <div class="score-detail-item">
                    <div class="score-detail-label"><span class="legend-dot payment"></span>付款账期得分</div>
                    <div class="score-detail-value">${quote.score.paymentScore.toFixed(1)} <span class="score-detail-sub">/ 100 × 20%</span></div>
                    <div class="score-detail-bar"><div class="score-detail-bar-fill payment" style="width:${quote.score.paymentScore}%"></div></div>
                    <div class="score-detail-note">付款条件 ${escapeHTML(quote.paymentTerms)}（账期越长越好）</div>
                  </div>
                </div>
                <div class="score-detail-summary">
                  <strong>综合评分 = ${quote.score.priceScore.toFixed(1)} × 50% + ${quote.score.leadScore.toFixed(1)} × 30% + ${quote.score.paymentScore.toFixed(1)} × 20% = ${quote.score.composite.toFixed(1)}</strong>
                </div>
              </div>
            </td>
          </tr>
        `).join('')}
      </tbody>
    </table>
  `;
}

function formatCents(cents) {
  return money.format((Number(cents) || 0) / 100);
}

function toCents(value) {
  return Math.round(Number(value || 0) * 100);
}

function toast(message) {
  const el = $('#toast');
  el.textContent = message;
  el.classList.add('show');
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => el.classList.remove('show'), 1800);
}

function escapeHTML(value) {
  return String(value)
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#039;');
}
