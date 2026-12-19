package server

// webUIHTML returns the full 100% offline single-file DZ HARNESS Web Console.
// Zero external CDN requests; uses only local /logo.svg and /api/* endpoints.
func webUIHTML(ver, srvURL string) string {
	return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<meta name="viewport" content="width=device-width,initial-scale=1"/>
<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests"/>
<title>DZ HARNESS v` + ver + `</title>
<link rel="icon" type="image/svg+xml" href="/logo.svg"/>
<style>
  :root {
    --bg:#07090e; --panel:#0f131a; --elem:#171c26; --border:#272e3d;
    --text:#f0f2f5; --muted:#8691a4; --accent:#fa6700; --peach:#fab283;
    --blue:#5c9cf5; --purple:#a383e2; --green:#73d673; --red:#ef6c6c; --amber:#e5c07b;
  }
  * { box-sizing:border-box; }
  html, body { margin:0; height:100%; font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace; background:var(--bg); color:var(--text); }
  .app { display:grid; grid-template-columns:260px 1fr; height:100vh; overflow:hidden; }
  aside { background:var(--panel); border-right:1px solid var(--border); display:flex; flex-direction:column; min-height:0; }
  .brand { padding:12px 14px; border-bottom:1px solid var(--border); display:flex; align-items:center; gap:9px; }
  .brand img { width:24px; height:24px; border-radius:6px; }
  .badge { background:var(--accent); color:#fff; font-weight:700; font-size:12px; padding:2px 7px; border-radius:4px; }
  .ver { color:var(--muted); font-size:11px; margin-left:auto; }
  .side-actions { padding:10px; display:flex; flex-direction:column; gap:8px; border-bottom:1px solid var(--border); }
  button, select, input, textarea { font-family:inherit; font-size:12px; color:var(--text); background:var(--elem); border:1px solid var(--border); border-radius:6px; }
  button { cursor:pointer; padding:6px 10px; }
  button.primary { background:var(--accent); border-color:var(--accent); color:#fff; font-weight:700; }
  button:hover { border-color:var(--peach); }
  select, input { padding:6px 8px; width:100%; }
  .sessions { flex:1; overflow:auto; padding:8px; display:flex; flex-direction:column; gap:4px; }
  .ses-item { padding:7px 9px; border-radius:6px; cursor:pointer; display:flex; justify-content:space-between; align-items:center; gap:6px; color:var(--muted); border:1px solid transparent; }
  .ses-item:hover { background:var(--elem); color:var(--text); }
  .ses-item.active { background:var(--elem); color:var(--text); border-color:var(--accent); }
  .ses-title { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:12px; }
  .ses-del { padding:2px 5px; font-size:10px; opacity:.65; }
  main { display:flex; flex-direction:column; min-width:0; min-height:0; }
  nav.tabs { display:flex; gap:4px; padding:8px 14px; background:var(--panel); border-bottom:1px solid var(--border); align-items:center; }
  nav.tabs button { background:transparent; border:1px solid transparent; color:var(--muted); padding:5px 11px; }
  nav.tabs button.active { background:var(--elem); border-color:var(--border); color:var(--peach); font-weight:700; }
  .status-pill { margin-left:auto; font-size:11px; color:var(--muted); }
  .pane { flex:1; overflow:auto; padding:16px; display:none; flex-direction:column; gap:12px; min-height:0; }
  .pane.active { display:flex; }
  .msg { padding:10px 12px; border-radius:6px; background:var(--panel); border-left:3px solid var(--border); max-width:900px; width:100%; }
  .msg.user { border-left-color:var(--peach); background:var(--elem); }
  .msg.assistant { border-left-color:var(--blue); }
  .msg.error { border-left-color:var(--red); color:var(--red); }
  .msg-hdr { font-size:11px; color:var(--muted); margin-bottom:6px; display:flex; justify-content:space-between; }
  details.think { margin:6px 0; border-left:3px solid var(--purple); background:rgba(163,131,226,.07); padding:6px 10px; border-radius:4px; font-size:12px; color:var(--muted); }
  details.think summary { cursor:pointer; color:var(--purple); font-weight:600; }
  .tool-card { margin:6px 0; border:1px solid var(--border); border-radius:6px; padding:7px 10px; background:var(--bg); font-size:11px; }
  .tool-card pre { margin:5px 0 0; max-height:180px; overflow:auto; white-space:pre-wrap; word-break:break-word; color:var(--muted); }
  .msg-body { white-space:pre-wrap; word-break:break-word; line-height:1.5; font-size:13px; }
  .msg-body code { background:var(--elem); color:var(--amber); padding:1px 4px; border-radius:4px; }
  .msg-body pre { background:var(--bg); border:1px solid var(--border); border-radius:6px; padding:10px; overflow:auto; }
  .composer { padding:12px 16px; border-top:1px solid var(--border); background:var(--panel); display:flex; flex-direction:column; gap:8px; }
  .composer-row { display:flex; gap:8px; align-items:flex-end; }
  textarea#prompt { flex:1; resize:none; min-height:48px; max-height:160px; padding:10px; line-height:1.4; }
  .diff-line { white-space:pre-wrap; font-size:12px; padding:1px 6px; }
  .diff-add { color:var(--green); background:rgba(115,214,115,.1); }
  .diff-del { color:var(--red); background:rgba(239,108,108,.1); }
  .diff-hunk { color:var(--blue); font-weight:700; }
  .file-grid { display:grid; grid-template-columns:260px 1fr; gap:12px; flex:1; min-height:0; }
  .file-list { overflow:auto; border:1px solid var(--border); border-radius:6px; background:var(--panel); padding:6px; }
  .file-item { padding:4px 7px; font-size:12px; cursor:pointer; border-radius:4px; color:var(--muted); }
  .file-item:hover { background:var(--elem); color:var(--text); }
  pre#fileView { margin:0; padding:10px; border:1px solid var(--border); border-radius:6px; background:var(--panel); overflow:auto; font-size:12px; }
  .card { background:var(--panel); border:1px solid var(--border); border-radius:8px; padding:14px; max-width:720px; }
  .card h4 { margin:0 0 8px; color:var(--peach); }
  @media (max-width:760px) {
    .app { grid-template-columns:1fr; }
    aside { display:none; }
    aside.open { display:flex; position:fixed; inset:0 20% 0 0; z-index:20; }
    .file-grid { grid-template-columns:1fr; }
  }
</style>
</head>
<body>
<div class="app">
  <aside id="sidebar">
    <div class="brand">
      <img src="/logo.svg" alt="DZ HARNESS"/>
      <span class="badge">DZ HARNESS</span>
      <span class="ver">v` + ver + `</span>
    </div>
    <div class="side-actions">
      <button class="primary" onclick="newSession()">+ New Session</button>
      <select id="modelSel" onchange="saveModel()"></select>
      <select id="agentSel" onchange="saveAgent()"></select>
      <select id="variantSel" onchange="saveModel()">
        <option value="default">Thinking: default</option>
        <option value="off">Thinking: off</option>
        <option value="minimal">Thinking: minimal</option>
        <option value="low">Thinking: low</option>
        <option value="medium">Thinking: medium</option>
        <option value="high">Thinking: high</option>
        <option value="xhigh">Thinking: xhigh</option>
        <option value="max">Thinking: max</option>
      </select>
    </div>
    <div class="sessions" id="sessionList"></div>
  </aside>
  <main>
    <nav class="tabs">
      <button onclick="toggleSidebar()">☰</button>
      <button class="active" data-tab="chat" onclick="showTab('chat')">Chat</button>
      <button data-tab="diff" onclick="showTab('diff')">Diff</button>
      <button data-tab="files" onclick="showTab('files')">Files</button>
      <button data-tab="todos" onclick="showTab('todos')">Todos</button>
      <button data-tab="memory" onclick="showTab('memory')">Memory</button>
      <button data-tab="terminal" onclick="showTab('terminal')">Terminal</button>
      <button data-tab="lsp" onclick="showTab('lsp')">LSP</button>
      <button data-tab="providers" onclick="showTab('providers')">Providers</button>
      <span class="status-pill" id="statusPill">` + srvURL + `</span>
    </nav>
    <section class="pane active" id="pane-chat"></section>
    <section class="pane" id="pane-diff">
      <div><button onclick="loadDiff()">Refresh Diff</button></div>
      <div id="diffView" class="card">No diff loaded.</div>
    </section>
    <section class="pane" id="pane-files">
      <div style="display:flex;gap:8px;"><input id="fileQuery" placeholder="Filter workspace files..." oninput="loadFiles()"/><button onclick="loadFiles()">Find</button></div>
      <div class="file-grid"><div class="file-list" id="fileList"></div><pre id="fileView">Select a file to inspect.</pre></div>
    </section>
    <section class="pane" id="pane-todos">
      <div class="card"><h4>Session Tasks</h4><div id="todoList">No todos yet.</div></div>
    </section>
    <section class="pane" id="pane-memory">
      <div style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:8px;align-items:center;">
        <input id="memQuery" placeholder="Search persistent memories (BM25)..." style="flex:1;min-width:160px;" oninput="loadMemory()"/>
        <select id="memScope" onchange="loadMemory()"><option value="all">All</option><option value="project">Project</option><option value="global">Global</option></select>
        <button onclick="cleanupMemory()">Cleanup</button>
        <button onclick="exportMemory()">Export</button>
        <span id="memStats" style="font-size:11px;color:var(--muted);"></span>
      </div>
      <div class="card">
        <h4>+ Add Permanent Memory</h4>
        <div style="display:grid;gap:6px;">
          <textarea id="memText" rows="2" placeholder="Store architecture decision, user preference, or fact..."></textarea>
          <div style="display:flex;gap:8px;flex-wrap:wrap;">
            <input id="memTags" placeholder="tags (comma-separated)" style="flex:1;"/>
            <select id="memNewScope"><option value="project">Project</option><option value="global">Global</option></select>
            <button class="primary" onclick="addMemory()">Save Memory</button>
          </div>
        </div>
      </div>
      <div id="memList" style="display:grid;gap:8px;"></div>
    </section>
    <section class="pane" id="pane-terminal">
      <div style="display:flex;gap:8px;align-items:center;margin-bottom:8px;flex-wrap:wrap;">
        <span id="ptyBadge" style="font-size:11px;padding:2px 8px;border-radius:99px;background:#1e293b;color:var(--muted);">OFFLINE</span>
        <button onclick="startTerm(true)">New Shell</button>
        <button onclick="sendTermRaw('\x03')">Ctrl+C</button>
        <button onclick="sendTermRaw('\x04')">Ctrl+D</button>
        <button onclick="document.getElementById('termOut').textContent=''">Clear</button>
        <button onclick="killTerm()">Kill</button>
      </div>
      <pre id="termOut" style="background:#07080b;color:#e6edf3;padding:12px;border-radius:8px;border:1px solid var(--border);min-height:280px;max-height:58vh;overflow:auto;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;white-space:pre-wrap;word-break:break-word;">Click "New Shell" or open Terminal tab to launch /dev/ptmx.</pre>
      <div style="display:flex;gap:8px;margin-top:8px;">
        <input id="termIn" placeholder="$ type shell command and press Enter..." style="flex:1;font-family:ui-monospace,monospace;" onkeydown="if(event.key==='Enter'){sendTermCmd();}"/>
        <button class="primary" onclick="sendTermCmd()">Run</button>
      </div>
    </section>
    <section class="pane" id="pane-lsp">
      <div style="display:flex;gap:8px;margin-bottom:8px;"><button onclick="loadLSP()">Refresh LSP</button></div>
      <div class="card"><h4>Installed &amp; Warm LSP Servers</h4><pre id="lspServers" style="font-size:12px;white-space:pre-wrap;"></pre></div>
      <div class="card"><h4>Diagnostics</h4><pre id="lspDiags" style="font-size:12px;white-space:pre-wrap;"></pre></div>
    </section>
    <section class="pane" id="pane-providers">
      <div class="card">
        <h4>Add Custom Provider</h4>
        <div style="display:grid;gap:8px;">
          <input id="cpId" placeholder="ID (e.g. ollama, lmstudio, my-api)"/>
          <input id="cpUrl" placeholder="Base URL (e.g. http://127.0.0.1:11434/v1)"/>
          <input id="cpKey" type="password" placeholder="API Key (optional for local)"/>
          <input id="cpModels" placeholder="Models comma-separated (e.g. llama3.2,qwen2.5-coder)"/>
          <button class="primary" onclick="saveCustomProvider()">Save Custom Provider</button>
        </div>
      </div>
      <div class="card"><h4>Integrations</h4><pre id="integView" style="max-height:280px;overflow:auto;font-size:11px;color:var(--muted);"></pre></div>
    </section>
    <div class="composer">
      <div class="composer-row">
        <textarea id="prompt" placeholder="Ask anything... (Enter send, Shift+Enter newline)"></textarea>
        <button class="primary" onclick="sendPrompt()">Send</button>
        <button onclick="interrupt()">Stop</button>
      </div>
      <div style="font-size:11px;color:var(--muted);display:flex;justify-content:space-between;">
        <span id="metaLine">Ready</span>
        <span id="tpsLine"></span>
      </div>
    </div>
  </main>
</div>
<script>
let curSes = '';
let messages = [];
let busy = false;
let es = null;

function esc(s) {
  return String(s || '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}
function renderMD(text) {
  let out = esc(text);
  out = out.replace(/` + "```" + `([a-zA-Z0-9_-]*)\n([\s\S]*?)` + "```" + `/g, (_, l, c) => '<pre><code>' + c + '</code></pre>');
  out = out.replace(/` + "`([^`]+)`" + `/g, '<code>$1</code>');
  out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  return out;
}
function toggleSidebar() { document.getElementById('sidebar').classList.toggle('open'); }
function showTab(name) {
  document.querySelectorAll('nav.tabs button[data-tab]').forEach(b => b.classList.toggle('active', b.dataset.tab === name));
  document.querySelectorAll('section.pane').forEach(p => p.classList.toggle('active', p.id === 'pane-' + name));
  if (name === 'diff') loadDiff();
  if (name === 'files') loadFiles();
  if (name === 'todos') loadTodos();
  if (name === 'memory') loadMemory();
  if (name === 'terminal') { if (!curPty) startTerm(false); }
  if (name === 'lsp') loadLSP();
  if (name === 'providers') loadProviders();
}
async function api(url, opts) {
  const r = await fetch(url, opts);
  if (!r.ok) throw new Error('HTTP ' + r.status);
  return r.json();
}
async function bootstrap() {
  const [mods, ags, sess] = await Promise.all([
    api('/api/model').catch(() => ({data:[]})),
    api('/api/agent').catch(() => ({data:[]})),
    api('/api/session?parentID=null&limit=40').catch(() => ({data:[]})),
  ]);
  const ms = document.getElementById('modelSel');
  ms.innerHTML = (mods.data || []).map(m => '<option value="' + esc(m.providerID+'/'+m.id) + '">' + esc(m.providerID+'/'+m.id) + '</option>').join('');
  const as = document.getElementById('agentSel');
  as.innerHTML = (ags.data || []).filter(a => !a.hidden && a.mode !== 'subagent').map(a => '<option value="' + esc(a.id) + '">' + esc(a.id) + '</option>').join('');
  renderSessions(sess.data || []);
  if ((sess.data || []).length) await selectSession(sess.data[0].id);
  else await newSession();
  connectSSE();
}
function renderSessions(list) {
  const el = document.getElementById('sessionList');
  el.innerHTML = list.map(s =>
    '<div class="ses-item ' + (s.id===curSes?'active':'') + '" onclick="selectSession(\''+esc(s.id)+'\')">' +
    '<span class="ses-title">' + esc(s.title || s.id.slice(-8)) + '</span>' +
    '<button class="ses-del" onclick="event.stopPropagation();delSession(\''+esc(s.id)+'\')">×</button></div>'
  ).join('');
}
async function refreshSessions() {
  const res = await api('/api/session?parentID=null&limit=40').catch(() => ({data:[]}));
  renderSessions(res.data || []);
}
async function newSession() {
  const mRef = document.getElementById('modelSel').value;
  const parts = mRef.split('/');
  const variant = document.getElementById('variantSel').value;
  const model = parts.length > 1 ? {providerID:parts[0], id:parts.slice(1).join('/'), variant} : undefined;
  const ses = await api('/api/session', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({agent:document.getElementById('agentSel').value||'build', model})});
  curSes = ses.id;
  messages = [];
  renderChat();
  await refreshSessions();
}
async function delSession(id) {
  await api('/api/session/'+encodeURIComponent(id), {method:'DELETE'});
  if (id === curSes) curSes = '';
  await refreshSessions();
}
async function selectSession(id) {
  curSes = id;
  const res = await api('/api/session/'+encodeURIComponent(id)+'/message').catch(() => ({data:[]}));
  messages = (res.data || []).filter(m => m.type==='user' || m.type==='assistant').map(m => ({
    role: m.type,
    text: m.text || '',
    reasoning: (m.content||[]).filter(p=>p.type==='reasoning').map(p=>p.text).join(''),
    tools: (m.content||[]).filter(p=>p.type==='tool').map(p=>({id:p.id,name:p.name,status:(p.state&&p.state.status)||'completed',output:(p.state&&p.state.output)||''})),
    model: m.model ? (m.model.providerID+'/'+m.model.id) : '',
  }));
  renderChat();
  await refreshSessions();
  loadTodos();
}
function renderChat() {
  const el = document.getElementById('pane-chat');
  if (!messages.length) {
    el.innerHTML = '<div class="card"><h4>Welcome to DZ HARNESS</h4><p style="color:var(--muted);font-size:12px;">100% offline-capable local web console. Start chatting below or switch tabs for Diff, Files, Todos, and Providers.</p></div>';
    return;
  }
  el.innerHTML = messages.map(m => {
    const hdr = '<div class="msg-hdr"><span>' + esc(m.role==='user'?'You':'◇ '+(m.model||'Assistant')) + '</span></div>';
    const think = m.reasoning ? '<details class="think" open><summary>Thinking</summary><div style="white-space:pre-wrap;margin-top:4px;">' + esc(m.reasoning) + '</div></details>' : '';
    const tools = (m.tools||[]).map(t => '<div class="tool-card"><strong>' + esc(t.name) + '</strong> (' + esc(t.status) + ')' + (t.output?'<pre>'+esc(t.output.slice(0,1500))+'</pre>':'') + '</div>').join('');
    return '<div class="msg ' + esc(m.role) + '">' + hdr + think + tools + '<div class="msg-body">' + renderMD(m.text) + '</div></div>';
  }).join('');
  el.scrollTop = el.scrollHeight;
}
function connectSSE() {
  if (es) es.close();
  es = new EventSource('/api/event');
  es.onmessage = ev => {
    const evt = JSON.parse(ev.data);
    const d = evt.data || {};
    if (d.sessionID && d.sessionID !== curSes) return;
    if (evt.type === 'session.step.started') {
      const m = d.model ? d.model.providerID+'/'+d.model.id : '';
      messages.push({role:'assistant', text:'', reasoning:'', tools:[], model:m});
      busy = true;
      document.getElementById('metaLine').textContent = 'Thinking...';
    } else if (evt.type === 'session.reasoning.delta') {
      const last = messages[messages.length-1]; if (last && last.role==='assistant') last.reasoning += d.delta||'';
      if (d.tps) document.getElementById('tpsLine').textContent = d.tps.toFixed(1) + ' tok/s';
    } else if (evt.type === 'session.text.delta') {
      const last = messages[messages.length-1]; if (last && last.role==='assistant') last.text += d.delta||'';
      if (d.tps) document.getElementById('tpsLine').textContent = d.tps.toFixed(1) + ' tok/s';
    } else if (evt.type === 'session.reasoning.ended' && !d.streamed) {
      const last = messages[messages.length-1]; if (last && last.role==='assistant') last.reasoning += d.text||'';
    } else if (evt.type === 'session.text.ended' && !d.streamed) {
      const last = messages[messages.length-1]; if (last && last.role==='assistant') last.text += d.text||'';
    } else if (evt.type === 'session.tool.called') {
      const last = messages[messages.length-1]; if (last && last.role==='assistant') last.tools.push({id:d.id,name:d.name,status:'running',output:''});
    } else if (evt.type === 'session.tool.success' || evt.type === 'session.tool.failed') {
      const last = messages[messages.length-1];
      if (last) {
        const t = (last.tools||[]).find(x => x.id === d.id);
        if (t) { t.status = evt.type==='session.tool.success'?'completed':'error'; t.output = d.content || (d.error&&d.error.message) || ''; }
      }
    } else if (evt.type === 'session.execution.succeeded') {
      busy = false; document.getElementById('metaLine').textContent = 'Ready';
    } else if (evt.type === 'session.execution.failed') {
      busy = false; document.getElementById('metaLine').textContent = 'Error';
      messages.push({role:'error', text:(d.error&&d.error.message)||'Execution failed'});
    } else if (evt.type === 'session.updated' && d.title) {
      refreshSessions();
    } else if (evt.type === 'todo.updated') {
      renderTodos(d.todos || []);
    }
    renderChat();
  };
}
async function sendPrompt() {
  const ta = document.getElementById('prompt');
  const txt = ta.value.trim();
  if (!txt || !curSes) return;
  ta.value = '';
  messages.push({role:'user', text:txt});
  renderChat();
  const mRef = document.getElementById('modelSel').value;
  const parts = mRef.split('/');
  const variant = document.getElementById('variantSel').value;
  const model = parts.length > 1 ? {providerID:parts[0], id:parts.slice(1).join('/'), variant} : undefined;
  await api('/api/session/'+encodeURIComponent(curSes)+'/prompt', {
    method:'POST', headers:{'Content-Type':'application/json'},
    body: JSON.stringify({text:txt, agent:document.getElementById('agentSel').value||'build', model}),
  });
}
async function interrupt() {
  if (!curSes) return;
  await fetch('/api/session/'+encodeURIComponent(curSes)+'/interrupt', {method:'POST'});
}
async function saveModel() {
  if (!curSes) return;
  const parts = document.getElementById('modelSel').value.split('/');
  if (parts.length < 2) return;
  const variant = document.getElementById('variantSel').value;
  await api('/api/session/'+encodeURIComponent(curSes)+'/model', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({model:{providerID:parts[0], id:parts.slice(1).join('/'), variant}})});
}
async function saveAgent() {
  if (!curSes) return;
  await api('/api/session/'+encodeURIComponent(curSes)+'/agent', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({agent:document.getElementById('agentSel').value})});
}
async function loadDiff() {
  if (!curSes) return;
  const res = await api('/api/session/'+encodeURIComponent(curSes)+'/diff').catch(() => ({diff:''}));
  const el = document.getElementById('diffView');
  if (!res.diff) { el.textContent = 'No uncommitted changes.'; return; }
  el.innerHTML = res.diff.split('\n').map(l => {
    const cls = l.startsWith('@@')?'diff-hunk':l.startsWith('+')?'diff-add':l.startsWith('-')?'diff-del':'';
    return '<div class="diff-line '+cls+'">'+esc(l)+'</div>';
  }).join('');
}
async function loadFiles() {
  const q = document.getElementById('fileQuery').value;
  const list = await api('/api/fs/find?query='+encodeURIComponent(q)).catch(() => []);
  document.getElementById('fileList').innerHTML = (list||[]).map(f => '<div class="file-item" onclick="readFile(\''+esc(f)+'\')">'+esc(f)+'</div>').join('');
}
async function readFile(p) {
  const res = await api('/api/fs/read/'+encodeURIComponent(p)).catch(() => ({content:'Unable to read file.'}));
  document.getElementById('fileView').textContent = res.content || '';
}
function renderTodos(items) {
  const el = document.getElementById('todoList');
  if (!items || !items.length) { el.textContent = 'No todos yet.'; return; }
  el.innerHTML = items.map(it => '<div>' + (it.status==='completed'?'☑':it.status==='in_progress'?'◐':'☐') + ' ' + esc(it.content||'') + '</div>').join('');
}
async function loadTodos() {
  if (!curSes) return;
  const res = await api('/api/session/'+encodeURIComponent(curSes)+'/todo').catch(() => ({todos:[]}));
  renderTodos(res.todos || []);
}
async function loadProviders() {
  const list = await api('/api/integration').catch(() => []);
  document.getElementById('integView').textContent = JSON.stringify((list||[]).slice(0, 60), null, 2);
}
async function saveCustomProvider() {
  const id = document.getElementById('cpId').value.trim();
  const baseURL = document.getElementById('cpUrl').value.trim();
  const apiKey = document.getElementById('cpKey').value.trim();
  const models = document.getElementById('cpModels').value.split(',').map(s=>s.trim()).filter(Boolean);
  if (!id || !baseURL) return alert('ID and Base URL are required');
  await api('/api/provider/custom', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({id, name:id, baseURL, apiKey, models})});
  await bootstrap();
  loadProviders();
}
let curPty = '';
let ptyEs = null;
function stripAnsi(s) {
  return String(s || '').replace(/\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)/g, '');
}
function setPtyBadge(st) {
  const b = document.getElementById('ptyBadge');
  b.textContent = (st || 'offline').toUpperCase();
  b.style.color = st === 'running' ? '#22c55e' : '#94a3b8';
}
async function startTerm(forceNew) {
  if (forceNew && curPty) await killTerm();
  const cols = Math.max(40, Math.floor((document.getElementById('termOut').clientWidth || 640) / 8));
  const ps = await api('/api/pty', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({title:'web-sh', command:'sh', cols, rows:24})});
  curPty = ps.id;
  setPtyBadge(ps.status);
  const outEl = document.getElementById('termOut');
  outEl.textContent = stripAnsi(ps.output || '');
  if (ptyEs) ptyEs.close();
  ptyEs = new EventSource('/api/pty/' + encodeURIComponent(curPty) + '/stream');
  ptyEs.onmessage = ev => {
    const d = JSON.parse(ev.data);
    if (d.status) setPtyBadge(d.status);
    if (typeof d.output === 'string') outEl.textContent = stripAnsi(d.output);
    else if (typeof d.chunk === 'string') outEl.textContent += stripAnsi(d.chunk);
    outEl.scrollTop = outEl.scrollHeight;
  };
}
async function sendTermCmd() {
  const inp = document.getElementById('termIn');
  const val = inp.value;
  inp.value = '';
  if (!curPty) await startTerm(false);
  await api('/api/pty/' + encodeURIComponent(curPty), {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({input:val + '\n', raw:true})});
}
async function sendTermRaw(seq) {
  if (!curPty) return;
  await api('/api/pty/' + encodeURIComponent(curPty), {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({input:seq, raw:true})});
}
async function killTerm() {
  if (ptyEs) { ptyEs.close(); ptyEs = null; }
  if (curPty) {
    await fetch('/api/pty/' + encodeURIComponent(curPty), {method:'DELETE'});
    curPty = '';
  }
  setPtyBadge('exited');
}
async function loadLSP() {
  const [srvs, act, diags] = await Promise.all([
    api('/api/lsp').catch(() => []),
    api('/api/lsp/active').catch(() => ({clients:[]})),
    api('/api/lsp/diagnostics').catch(() => []),
  ]);
  const sLines = (srvs||[]).map(s => (s.installed ? '● ' : '○ ') + s.id + ' (' + s.language + ') [' + (s.extensions||[]).join(',') + ']');
  const aLines = (act.clients||[]).map(c => '  warm PID ' + c.pid + ' • ' + c.serverID + ' • open=' + c.openFiles);
  document.getElementById('lspServers').textContent = sLines.join('\n') + (aLines.length ? '\n\nActive warm sessions:\n' + aLines.join('\n') : '\n\nActive warm sessions: none yet');
  document.getElementById('lspDiags').textContent = (diags||[]).length ? diags.map(d => '[' + d.source + '] ' + d.severity + ' ' + d.file + (d.line?':'+d.line:'') + ' — ' + d.message).join('\n') : '✓ No diagnostics reported';
}
async function loadMemory() {
  const q = document.getElementById('memQuery').value.trim();
  const scope = document.getElementById('memScope').value || 'all';
  const [stats, data] = await Promise.all([
    api('/api/memory/stats').catch(() => ({total:0,project:0,global:0,links:0})),
    q ? api('/api/memory/query', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({query:q, scope, k:50})}).catch(() => ({results:[]}))
      : api('/api/memory?scope=' + encodeURIComponent(scope)).catch(() => ({memories:[]})),
  ]);
  document.getElementById('memStats').textContent = stats.total + ' total · ' + stats.project + ' proj · ' + stats.global + ' glob · ' + stats.links + ' links';
  const items = q ? (data.results || []) : (data.memories || []);
  const el = document.getElementById('memList');
  if (!items.length) { el.innerHTML = '<div class="card" style="color:var(--muted);">No memories stored yet.</div>'; return; }
  el.innerHTML = items.map(m =>
    '<div class="card"><div style="display:flex;justify-content:space-between;gap:8px;align-items:center;">' +
    '<span style="font-size:11px;color:var(--accent);">[' + esc(m.scope) + '] ' + (m.tags||[]).map(t=>'#'+esc(t)).join(' ') + (m.linkCount?' ⇄'+m.linkCount:'') + '</span>' +
    '<button onclick="delMemory(\'' + esc(m.id) + '\')">Delete</button></div>' +
    '<div style="white-space:pre-wrap;margin-top:6px;font-size:13px;">' + esc(m.content) + '</div></div>'
  ).join('');
}
async function addMemory() {
  const content = document.getElementById('memText').value.trim();
  if (!content) return;
  const tags = document.getElementById('memTags').value.split(',').map(s=>s.trim()).filter(Boolean);
  const scope = document.getElementById('memNewScope').value || 'project';
  await api('/api/memory', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({content, tags, scope})});
  document.getElementById('memText').value = '';
  document.getElementById('memTags').value = '';
  loadMemory();
}
async function delMemory(id) {
  await fetch('/api/memory/' + encodeURIComponent(id), {method:'DELETE'});
  loadMemory();
}
async function cleanupMemory() {
  await api('/api/memory/cleanup', {method:'POST'});
  loadMemory();
}
async function exportMemory() {
  const bundle = await api('/api/memory/export');
  const blob = new Blob([JSON.stringify(bundle, null, 2)], {type:'application/json'});
  const a = document.createElement('a'); a.href = URL.createObjectURL(blob); a.download = 'dz-harness-memory.json'; a.click();
}
document.getElementById('prompt').addEventListener('keydown', e => {
  if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendPrompt(); }
});
bootstrap();
</script>
</body>
</html>`
}
