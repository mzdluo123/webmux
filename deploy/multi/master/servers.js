const el = id => document.getElementById(id);
const login = el('login'), search = el('search'), nodes = el('nodes'), statusText = el('status');
let servers = [];
function render() {
  nodes.replaceChildren();
  for (const [slug, label] of servers) {
    if (!label.toLowerCase().includes(search.value.trim().toLowerCase())) continue;
    const link = document.createElement('a');
    link.className = 'node';
    link.href = '/webmux/' + slug + '/';
    const icon = document.createElement('i'), name = document.createElement('strong'), action = document.createElement('span');
    icon.textContent = '>_';
    icon.setAttribute('aria-hidden', 'true');
    name.textContent = label;
    action.textContent = '打开终端 →';
    link.append(icon, name, action);
    nodes.append(link);
  }
  statusText.textContent = !servers.length ? '目前没有已授权且已部署 WebMux 的服务器。' :
    !nodes.childElementCount ? '没有匹配的服务器。' : '共 ' + nodes.childElementCount + ' 台可用服务器';
}
async function load() {
  if (el('refresh').disabled) return;
  el('refresh').disabled = search.disabled = true;
  login.hidden = true;
  nodes.replaceChildren();
  servers = [];
  statusText.textContent = '正在读取服务器列表…';
  try {
    const available = new Map();
    for (let page = 1; ; page++) {
      const response = await fetch('/api/v1/me/resources?page_size=100&page=' + page, {cache:'no-store', headers:{Accept:'application/json'}});
      if (response.status === 401) {
        login.hidden = false;
        statusText.textContent = '请在新窗口登录，返回后将自动显示你有权访问的服务器。';
        return;
      }
      if (!response.ok) throw Error();
      const {items, total} = await response.json();
      for (const item of items) {
        if (item.kind !== 'application' || item.active === false || !item.url) continue;
        const url = new URL(item.url,location.origin);
        const match = /^\/webmux\/([a-z0-9][a-z0-9-]{0,62})\/$/.exec(url.pathname);
        if (url.origin === location.origin && match) available.set(match[1],match[1].toUpperCase());
      }
      if (items.length < 100 || page*100 >= total) break;
    }
    servers = [...available].sort((a,b)=>a[1].localeCompare(b[1],'zh-CN',{numeric:true}));
    search.disabled = false;
    render();
  } catch {
    statusText.textContent = '无法读取服务器列表，请重新加载。';
  } finally { el('refresh').disabled = false; }
}
el('refresh').onclick = load;
search.oninput = render;
window.addEventListener('focus',()=>{if (!login.hidden) load()});
load();
