const $ = selector => document.querySelector(selector);
const status = $('#status'), nodes = $('#nodes'), login = $('#login'), dialog = $('dialog');
let servers = [], selected, canEdit = false;
function urlPath(slug) {
  return new URL('./' + slug + '/', location.href).pathname;
}
function render() {
  nodes.replaceChildren();
  const filter = $('#search').value.trim().toLowerCase();
  for (const item of servers) {
    const { slug, label, tags, description, online, samples } = item;
    if (![slug, label, tags, description].join(' ').toLowerCase().includes(filter)) continue;
    const card = $('#card').content.firstElementChild.cloneNode(true);
    const get = selector => card.querySelector(selector);
    get('strong').textContent = label;
    get('small').textContent = online == null ? '检测中' : online ? '● 在线' : '离线';
    get('small').classList.toggle('online', online === true);
    get('p').textContent = description || urlPath(slug);
    for (const text of tags.split(/[,，]/).map(t => t.trim()).filter(Boolean)) {
      const tag = document.createElement('span');
      tag.textContent = text;
      get('.tags').append(tag);
    }
    const chart = get('svg'), peak = Math.max(0, ...samples.filter(Number.isFinite));
    get('b').textContent = '当前 ' + (samples.at(-1) ?? '—') + ' · 峰值 ' + peak;
    samples.forEach((value, index) => {
      if (value == null) return;
      const bar = document.createElementNS(chart.namespaceURI, 'rect');
      const height = 2 + value * 60 / Math.max(1, peak);
      const title = document.createElementNS(chart.namespaceURI, 'title');
      title.textContent = (samples.length - 1 - index) + ' 分钟前 · ' + value + ' 个连接';
      bar.append(title);
      for (const [key, v] of Object.entries({x: (60 - samples.length + index) * 6, y: 64 - height, width: 4, height, rx: 2, fill: 'currentColor'})) bar.setAttribute(key, v);
      chart.append(bar);
    });
    const url = new URL(urlPath(slug), location.origin);
    get('a').href = url.href;
    get('.copy').onclick = async event => {
      const button = event.currentTarget;
      try { await navigator.clipboard.writeText(url.href); button.textContent = '已复制'; }
      catch { window.prompt('复制直达链接', url.href); }
    };
    get('.edit').hidden = !canEdit;
    get('.edit').onclick = () => {
      selected = slug;
      for (const key of ['label','description','tags']) $('form').elements[key].value = item[key];
      $('form p').textContent = '';
      dialog.showModal();
    };
    nodes.append(card);
  }
  status.textContent = !servers.length ? '暂无可访问的服务器' : !nodes.childElementCount ? '没有匹配的服务器' :
    nodes.childElementCount + ' 台服务器 · 每分钟采样一次，按网关到服务器的 TCP 连接数统计';
}
async function load() {
  if ($('#refresh').disabled) return;
  $('#refresh').disabled = true;
  try {
    const response = await fetch('./api/servers', {cache:'no-store'});
    const data = await response.json();
    $('#profile').textContent = data.provider + ' ↗';
    $('#profile').href = data.profile;
    $('#profile').hidden = false;
    login.hidden = response.status !== 401;
    if (!login.hidden) {
      login.href = data.login;
      login.textContent = '登录 ' + data.provider + ' ↗';
      nodes.replaceChildren();
      servers = [];
      status.textContent = '请在新窗口登录，返回后将自动显示可访问的服务器。';
      return;
    }
    if (!response.ok) throw Error();
    servers = data.servers.sort((a, b) => a.label.localeCompare(b.label, 'zh-CN', { numeric: true }));
    canEdit = data.admin;
    render();
  } catch {
    nodes.replaceChildren();
    servers = [];
    status.textContent = '无法读取服务器列表，请重新加载。';
  } finally { $('#refresh').disabled = false; }
}
$('form').onsubmit = async event => {
  event.preventDefault();
  const button = $('form .primary');
  button.disabled = true;
  try {
    const response = await fetch('./api/servers/' + selected, {method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify(Object.fromEntries(new FormData($('form'))))});
    if (!response.ok) throw Error();
    dialog.close();
    await load();
  } catch { $('form p').textContent = '保存失败，请检查登录状态和管理权限。'; }
  finally { button.disabled = false; }
};
$('form button').onclick = () => dialog.close();
$('#refresh').onclick = load;
$('#search').oninput = render;
window.addEventListener('focus', () => { if (!dialog.open) load(); });
setInterval(() => { if (!document.hidden && !dialog.open) load(); }, 60000);
load();
