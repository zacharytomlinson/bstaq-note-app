"use strict";

const $ = id => document.getElementById(id);
const pageSize = 20;
const date = value => new Date(value).toLocaleString(undefined, {dateStyle:"medium", timeStyle:"short"});
let bearer = null, me = null, teams = [], selected = null, editing = null;
let offset = 0, userOffset = 0, busy = false;
const setupKey = new URLSearchParams(location.hash.slice(1)).get("setup");
if (location.hash) history.replaceState(null, "", location.pathname);

function message(text = "", error = false) {
  $("status").textContent = text;
  $("status").hidden = !text;
  $("status").classList.toggle("error", error);
}
class APIError extends Error {
  constructor(status, code) {
    const messages = {
      invalid_input:"Check the fields and their length limits.",
      unauthorized:"The access credential is invalid or has been rotated.",
      forbidden:"You don't have permission for this operation.",
      not_found:"This resource is unavailable to your account.",
      already_exists:"That email address or team name is already in use.",
      lease_unavailable:"The lease is unavailable or has expired.",
      body_too_large:"This note is too large to send.",
      unavailable:"The database is busy. Try again.",
    };
    super(messages[code] || "The request failed. Try again.");
    this.status = status;
  }
}
async function api(path, method = "GET", data, extra = {}) {
  const headers = {...extra};
  if (bearer && !headers.Authorization) headers.Authorization = "Bearer " + bearer;
  if (data !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch(path, {method, headers, body:JSON.stringify(data), cache:"no-store", redirect:"error"});
  if (res.status === 204) return null;
  const json = await res.json();
  if (!res.ok) throw new APIError(res.status, json.error);
  return json;
}

// Every user action (including lease renewal and release) finishes before the
// next one starts. Freezing the form also preserves exactly which text was sent.
async function act(fn) {
  if (busy) return;
  busy = true;
  const main = document.querySelector("main"), header = document.querySelector("header");
  main.inert = header.inert = true;
  message();
  try { await fn(); }
  catch (e) { message(e.message || "Could not reach the service.", true); }
  finally { main.inert = header.inert = false; busy = false; }
}
function click(id, fn) { $(id).onclick = () => act(fn); }
function submit(id, fn) {
  $(id).onsubmit = event => { event.preventDefault(); act(fn); };
}
function change(id, fn) { $(id).onchange = () => act(fn); }
function show(id, visible) { $(id).hidden = !visible; }
function screen(id) {
  for (const name of ["gate","notebook","admin"]) show(name, name === id);
  $("toNotes").setAttribute("aria-current",id === "notebook" ? "page" : "false");
  $("toAdmin").setAttribute("aria-current",id === "admin" ? "page" : "false");
}
function issue(email, token) {
  $("issuedFor").textContent = email;
  $("issuedValue").value = token;
  $("issued").showModal();
}
$("dismiss").onclick = () => $("issued").close();
$("issued").onclose = () => { $("issuedValue").value = ""; };
function options(id, entries) {
  const select = $(id), previous = select.value;
  select.replaceChildren(...entries.map(([value, text]) => new Option(text, value)));
  if (entries.some(([value]) => String(value) === previous)) select.value = previous;
}
function numberID(value) {
  if (!Number.isSafeInteger(value) || value < 1) throw Error("This identifier exceeds the browser's supported range.");
  return value;
}
async function loadTeams() {
  teams = await api("/teams");
  const items = teams.map(t => [numberID(t.id), t.name]);
  options("filterTeam", [["","All teams"], ...items]);
  for (const select of ["memberTeam","shareTeam"]) options(select, items);
}
async function signIn(email, token) {
  let identity;
  try {
    identity = await api("/me", "GET", undefined, {
      Authorization: "Bearer " + token,
      "X-Expected-Email": email.trim(),
    });
  } catch (e) {
    if (e.status !== 401) throw e;
    $("credential").value = "";
    throw Error("The email address and access credential do not match. Check both and try again.");
  }
  bearer = token;
  me = identity;
  $("loginForm").reset();
  $("who").textContent = me.email;
  show("navigation", true); show("toAdmin", me.admin); show("account",true);
  screen("notebook");
  detail(null);
  await loadTeams(); await list();
}
submit("loginForm", () => signIn($("loginEmail").value, $("credential").value.trim()));
submit("setupForm", async () => {
  const email = $("firstEmail").value;
  const result = await api("/setup","POST",{domain:$("domain").value,email},
    {"X-Setup-Code":$("setupCode").value.trim()});
  $("setupForm").reset();
  show("setupForm",false); show("loginForm",true);
  issue(email,result.credential);
  await signIn(email, result.credential);
});
function dirty() {
  return editing && ($("title").value !== editing.title || $("content").value !== editing.content);
}
window.addEventListener("beforeunload", event => {
  if (dirty()) { event.preventDefault(); event.returnValue = ""; }
});
function detail(note) {
  selected = note;
  show("empty",!note); show("reader",!!note); show("editor",false); show("shareForm",false);
  if (note) {
    $("viewTitle").textContent = note.title;
    $("viewContent").textContent = note.content;
    $("metadata").textContent = note.owner_id + " · Updated " + date(note.updated_at);
  }
  for (const b of $("noteList").children) b.setAttribute("aria-current",String(b.dataset.id === String(note?.id)));
}
async function list() {
  const params = new URLSearchParams({limit:pageSize,offset,sort:$("sort").value,order:$("order").value});
  if ($("owned").checked) params.set("owned_only","true");
  if ($("filterTeam").value) params.set("team_id",$("filterTeam").value);
  const notes = await api("/notes?"+params);
  $("noteList").replaceChildren();
  for (const n of notes) {
    const id = numberID(n.id);
    const button = document.createElement("button");
    button.className = "note-item"; button.dataset.id = id;
    button.setAttribute("aria-current",String(selected?.id === id));
    const title = document.createElement("strong"), time = document.createElement("small");
    title.textContent = n.title; time.textContent = n.owner_id + " · " + date(n.updated_at);
    button.append(title,time);
    button.onclick = () => act(async () => detail(await api("/notes/"+id)));
    $("noteList").append(button);
  }
  if (!notes.length) $("noteList").textContent = "No notes on this page.";
  $("prev").disabled = offset === 0;
  $("next").disabled = notes.length < pageSize || offset >= 100000;
  $("page").textContent = "Page " + (1 + offset/pageSize);
}
for (const id of ["filterTeam","owned","sort","order"]) change(id, async () => { offset=0; detail(null); await list(); });
click("prev",async () => { offset-=pageSize; detail(null); await list(); });
click("next",async () => { offset+=pageSize; detail(null); await list(); });
click("refresh",async () => { detail(null); await list(); });
function editingUI(on) {
  $("library").inert = on;
  $("navigation").inert = on;
  $("signout").disabled = on;
  show("editor",on); show("empty",false); show("reader",false);
}
function begin(snapshot, lease) {
  editing = {title:snapshot.title,content:snapshot.content,lease};
  editingUI(true);
  $("editorHeading").textContent = lease ? "Edit note" : "New private note";
  $("title").value = snapshot.title; $("content").value = snapshot.content;
  $("expiry").textContent = lease ? "Lease until " + date(lease.expires_at) : "";
  show("renew",!!lease);
  $("finish").textContent = lease ? "Finish editing" : "Cancel";
}
click("newNote", () => begin({title:"",content:""},null));
const notePath = () => "/notes/"+numberID(selected.id);
click("edit",async () => {
  try {
    const acquired = await api(notePath()+"/lock","POST");
    selected = acquired.note;
    begin(acquired.note,{token:acquired.token,expires_at:acquired.expires_at});
  } catch (e) {
    if (e.status === 423) throw Error("Another editing session holds the lease. Try again after release or expiry.");
    throw e;
  }
});
const editHeader = () => ({"X-Edit-Token":editing.lease.token});
submit("editor",async () => {
  const text = {title:$("title").value, content:$("content").value};
  if (!editing.lease) {
    const created = await api("/notes","POST",text);
    editing=null; editingUI(false); detail(created); offset=0; await list();
  } else {
    try { selected = await api(notePath(),"PUT",text,editHeader()); }
    catch(e) { throw Error(e.message+" Your draft is still in the editor. Copy it before leaving."); }
    editing.title=text.title; editing.content=text.content;
  }
  message("Note saved.");
});
click("renew",async () => {
  const result = await api(notePath()+"/lock","PUT",undefined,editHeader());
  editing.lease.expires_at=result.expires_at;
  $("expiry").textContent="Lease until " + date(result.expires_at);
  message("Lease renewed.");
});
click("finish",async () => {
  if (dirty() && !confirm("Discard your unsaved changes?")) return;
  if (editing.lease) {
    try { await api(notePath()+"/lock","DELETE",undefined,editHeader()); }
    catch(e) { if (![401,403,404,423].includes(e.status)) throw e; }
  }
  editing=null; editingUI(false); $("editor").reset();
  const previous=selected; detail(null);
  if (previous) detail(await api("/notes/"+numberID(previous.id)));
  await list();
});
click("deleteNote",async () => {
  if (!confirm("Permanently delete this note?")) return;
  await api(notePath(),"DELETE"); detail(null); offset=0; await list(); message("Note deleted.");
});
async function shares() {
  const grants = await api(notePath()+"/shares");
  $("shares").replaceChildren();
  for (const g of grants) {
    const row=document.createElement("li");
    const team=teams.find(t => t.id === g.team_id);
    row.textContent=(team?.name || "Team "+g.team_id)+" · "+(g.can_edit?"Can edit":"Can read");
    $("shares").append(row);
  }
  if (!grants.length) $("shares").textContent="Private to you";
  show("shareForm",true);
}
click("sharing",async () => {await loadTeams(); await shares();});
submit("shareForm",async () => {
  const path=notePath()+"/shares/"+$("shareTeam").value;
  if ($("grant").value === "none") await api(path,"DELETE");
  else await api(path,"PUT",{can_edit:$("grant").value==="edit"});
  await shares(); message("Sharing updated.");
});

async function memberships() {
  const email=$("userSelect").value;
  const joined=email ? await api("/admin/memberships?"+new URLSearchParams({email})) : [];
  $("memberOf").textContent=email ? email+" · "+(joined.map(t=>t.name).join(", ") || "No team memberships") : "Select a user.";
  $("rotate").disabled=!email;
  for(const id of ["addMember","removeMember"]) $(id).disabled=!email || !teams.length;
}
async function users() {
  const items=await api("/admin/users?"+new URLSearchParams({offset:userOffset,limit:pageSize}));
  options("userSelect",items.map(u=>[u.email,u.email+(u.admin?" · Admin":"")]));
  $("usersPrev").disabled=userOffset===0;
  $("usersNext").disabled=items.length<pageSize || userOffset>=100000;
  await memberships();
}
click("toAdmin",async () => {screen("admin"); await loadTeams(); await users();});
click("toNotes",async () => {screen("notebook"); detail(null); await loadTeams(); await list();});
click("usersPrev",async () => {userOffset-=pageSize; await users();});
click("usersNext",async () => {userOffset+=pageSize; await users();});
change("userSelect",memberships);
submit("userForm",async () => {
  const email=$("userEmail").value, admin=$("makeAdmin").checked;
  const result=await api("/admin/users","POST",{email,admin});
  issue(email,result.credential); $("userForm").reset(); userOffset=0; await users();
});
click("rotate",async () => {
  const email=$("userSelect").value;
  if (!confirm("Replace the current credential for "+email+"?")) return;
  const result=await api("/admin/credentials/rotate","POST",{email});
  if (email===me.email) bearer=result.credential;
  issue(email,result.credential);
});
submit("teamForm",async () => {
  const team=await api("/admin/teams","POST",{name:$("teamName").value});
  $("teamForm").reset(); await loadTeams(); $("memberTeam").value=team.id;
  await memberships(); message("Team created.");
});
for (const [id,method] of [["addMember","PUT"],["removeMember","DELETE"]]) {
  click(id,async () => {
    await api("/admin/teams/"+$("memberTeam").value+"/members",method,{email:$("userSelect").value});
    await memberships(); message("Membership updated.");
  });
}
click("signout",() => location.replace("/"));
act(async () => {
  screen("gate");
  try {
    const setup=await api("/setup");
    if (setup.domain) { $("domain").value=setup.domain; $("domain").readOnly=true; }
    $("setupCode").value=setupKey || ""; show("codeLabel",!setupKey);
    $("setupCode").required=true;
    show("setupForm",true);
  } catch(e) {
    if (e.status!==404) throw e;
    show("loginForm",true);
  }
});
