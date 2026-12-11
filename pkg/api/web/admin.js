"use strict";

(() => {
  let section = "users";
  let subject = null;
  let directoryOffset = 0;
  let rosterOffset = 0;

  function focusAfterAction(id) {
    requestAnimationFrame(() => {
      if (!busy && !$("issued").open) $(id).focus({preventScroll: true});
    });
  }
  function panel(id) {
    for (const name of ["directory", "profile", "createObject"]) show(name, name === id);
    show("backDirectory", id !== "directory");
    $("backDirectory").textContent = section === "users" ? "← All users" : "← All teams";
    $("showUsers").setAttribute("aria-current", section === "users" ? "page" : "false");
    $("showTeams").setAttribute("aria-current", section === "teams" ? "page" : "false");
  }
  function pager(id, position, more) {
    show(id + "Pager", position > 0 || more);
    $(id + "Prev").disabled = position === 0;
    $(id + "Next").disabled = !more || position >= 100000;
    $(id + "Page").textContent = "Page " + (1 + position / pageSize);
  }
  function userPage(position, team) {
    const query = new URLSearchParams({offset: position, limit: pageSize + 1});
    if (team) query.set("team_id", numberID(team.id));
    return api("/admin/users?" + query);
  }
  function element(tag, className, content) {
    const node = document.createElement(tag);
    node.className = className;
    node.textContent = content;
    return node;
  }
  function initials(name) {
    return Array.from(name.trim()).slice(0, 2).join("").toUpperCase();
  }
  function role(user) { return user.admin ? "Administrator" : "User"; }

  async function directory() {
    subject = null;
    panel("directory");
    const users = section === "users";
    $("directoryTitle").textContent = users ? "Users" : "Teams";
    $("newObject").textContent = users ? "+ New user" : "+ New team";
    $("directoryRows").replaceChildren();
    show("directoryPager", false);
    let items;
    if (users) {
      items = await userPage(directoryOffset);
    } else {
      await loadTeams();
      items = teams.slice(directoryOffset, directoryOffset + pageSize + 1);
    }
    for (const item of items.slice(0, pageSize)) {
      const name = users ? item.id : item.name;
      const button = element("button", "directory-entry", "");
      const tile = element("span", "object-tile", initials(name));
      tile.setAttribute("aria-hidden", "true");
      const label = element("span", "entry-label", "");
      label.append(element("strong", "", name));
      if (users) label.append(element("small", "", item.email));
      button.append(tile, label);
      if (users) button.append(element("span", item.admin ? "role is-admin" : "role", role(item)));
      button.dataset.key = String(item.id);
      button.onclick = () => act(() => openProfile(item));
      $("directoryRows").append(button);
    }
    if (!items.length) {
      $("directoryRows").append(element("p", "empty-message", users ? "No users on this page." : "No teams yet."));
    }
    pager("directory", directoryOffset, items.length > pageSize);
    focusAfterAction("directoryTitle");
  }
  function openDirectory(kind) {
    section = kind;
    directoryOffset = 0;
    return directory();
  }

  async function openProfile(item) {
    subject = item;
    rosterOffset = 0;
    const users = section === "users";
    const name = users ? item.id : item.name;
    panel("profile");
    $("profileIcon").textContent = initials(name);
    $("profileTitle").textContent = name;
    $("profileEmail").textContent = users ? item.email : "Team";
    show("profileRole", users);
    if (users) {
      $("profileRole").textContent = role(item);
      $("profileRole").classList.toggle("is-admin", item.admin);
    }
    $("relationshipTitle").textContent = users ? "Team memberships" : "Team members";
    show("credentialSection", users);
    $("addRelationship").reset();
    await relationships();
    focusAfterAction("profileTitle");
  }
  async function relationships() {
    const users = section === "users";
    $("relationships").replaceChildren();
    show("relationEmpty", false);
    show("addRelationship", false);
    show("rosterPager", false);
    let items;
    if (users) {
      const [joined] = await Promise.all([
        api("/admin/memberships?" + new URLSearchParams({email: subject.email})), loadTeams(),
      ]);
      items = joined;
      const current = new Set(joined.map(team => team.id));
      const available = teams.filter(team => !current.has(team.id));
      options("memberTeam", [["", "Choose a team…"], ...available.map(t => [numberID(t.id), t.name])]);
      $("memberTeam").value = "";
      $("addMembership").disabled = true;
      show("addRelationship", available.length > 0);
    } else {
      const page = await userPage(rosterOffset, subject);
      if (!page.length && rosterOffset) {
        rosterOffset -= pageSize;
        return relationships();
      }
      items = page.slice(0, pageSize);
      pager("roster", rosterOffset, page.length > pageSize);
      $("addMembership").disabled = false;
      show("addRelationship", true);
    }
    show("teamField", users);
    show("memberField", !users);
    $("memberEmail").disabled = users;
    $("memberEmail").required = !users;
    $("memberTeam").disabled = !users;
    $("addMembership").textContent = users ? "Add to team" : "Add member";
    if (!items.length) {
      $("relationEmpty").textContent = users ? "No team memberships." : "No members yet.";
      show("relationEmpty", true);
    }
    for (const row of items) {
      const team = users ? row : subject;
      const email = users ? subject.email : row.email;
      const li = document.createElement("li");
      const remove = element("button", "", "Remove");
      remove.setAttribute("aria-label", "Remove " + email + " from " + team.name);
      remove.onclick = () => act(() => membership("DELETE", team, email));
      li.append(element("span", "", users ? team.name : email), remove);
      $("relationships").append(li);
    }
  }
  async function membership(method, team, email) {
    await api("/admin/teams/" + numberID(team.id) + "/members", method, {email});
    $("addRelationship").reset();
    await relationships();
    message(method === "PUT" ? email + " is a member of " + team.name + "." : "Removed " + email + " from " + team.name + ".");
  }
  submit("addRelationship", () => {
    if (section === "teams") return membership("PUT", subject, $("memberEmail").value.trim());
    const team = teams.find(t => String(t.id) === $("memberTeam").value);
    if (team) return membership("PUT", team, subject.email);
  });
  $("memberTeam").onchange = () => { $("addMembership").disabled = !$("memberTeam").value; };

  click("toAdmin", async () => {
    screen("admin");
    const domain = me.email.split("@")[1];
    $("orgDomain").textContent = domain;
    $("userEmail").placeholder = $("memberEmail").placeholder = "name@" + domain;
    await openDirectory("users");
  });
  click("showUsers", () => openDirectory("users"));
  click("showTeams", () => openDirectory("teams"));
  click("backDirectory", directory);
  click("directoryPrev", () => { directoryOffset -= pageSize; return directory(); });
  click("directoryNext", () => { directoryOffset += pageSize; return directory(); });
  click("rosterPrev", () => { rosterOffset -= pageSize; return relationships(); });
  click("rosterNext", () => { rosterOffset += pageSize; return relationships(); });

  click("newObject", () => {
    const users = section === "users";
    panel("createObject");
    $("createTitle").textContent = users ? "New user" : "New team";
    show("userForm", users);
    show("teamForm", !users);
    $(users ? "userForm" : "teamForm").reset();
    focusAfterAction(users ? "userEmail" : "teamName");
  });
  click("cancelUser", directory);
  click("cancelTeam", directory);
  submit("userForm", async () => {
    const email = $("userEmail").value.trim().toLowerCase();
    const admin = $("makeAdmin").checked;
    const result = await api("/admin/users", "POST", {email, admin});
    issue(email, result.credential);
    await openProfile({id: email.split("@")[0], email, admin});
  });
  submit("teamForm", async () => {
    const team = await api("/admin/teams", "POST", {name: $("teamName").value});
    await openProfile(team);
    message("Created " + team.name + ".");
  });
  click("rotate", async () => {
    const email = subject.email;
    if (!confirm("Replace the current credential for " + email + "?")) return;
    const result = await api("/admin/credentials/rotate", "POST", {email});
    if (email === me.email) bearer = result.credential;
    issue(email, result.credential);
  });
})();
