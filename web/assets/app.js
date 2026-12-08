/* CDA Coop Compliance & Surplus Ledger — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file sends what the
 * treasurer typed, as text, and draws the answers; it does no peso arithmetic
 * of its own. Amounts arrive as whole centavos and are only formatted here.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * member's name is whatever was typed, and it goes into the page as text. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function byId(id) { return document.getElementById(id); }
  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function td(text, className) { return el("td", className, text); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  // Centavos (an integer) to "₱1,234.56". Integer division only.
  function peso(c) {
    var neg = c < 0; if (neg) c = -c;
    var whole = Math.floor(c / 100), cents = c % 100;
    var s = String(whole).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    return (neg ? "-" : "") + "₱" + s + "." + (cents < 10 ? "0" : "") + cents;
  }
  function plain(c) {
    if (!c) return "";
    var whole = Math.floor(c / 100), cents = c % 100;
    return whole + "." + (cents < 10 ? "0" : "") + cents;
  }
  // Basis points (an integer) to "12.5".
  function pct(b) {
    var whole = Math.floor(b / 100), frac = b % 100;
    if (!frac) return String(whole);
    var f = (frac < 10 ? "0" : "") + frac;
    return whole + "." + f.replace(/0$/, "");
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (k) {
      if (params[k] === undefined || params[k] === null || params[k] === "") return;
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(params[k]));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err.message || String(err), "bad"); }

  function counts(container, items) {
    clear(container);
    items.forEach(function (it) {
      var box = el("div", "c " + (it.cls || ""));
      box.appendChild(el("div", "n", it.n));
      box.appendChild(el("div", "l", it.l));
      container.appendChild(box);
    });
  }

  function button(label, onClick, className) {
    var b = el("button", className || "", label);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  /* ---------- state ---------- */

  var state = null;
  var currentTab = "calendar";

  function fy() { return byId("fy").value; }

  function loadState() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      var line = byId("coop-line");
      clear(line);
      line.appendChild(document.createTextNode(s.coop.name || "Name not set — see Cooperative & settings"));
      if (s.coop.cdaRegNo) line.appendChild(el("span", "sub2", "CDA reg. " + s.coop.cdaRegNo));
      if (!byId("fy").value) byId("fy").value = s.currentFiscalYear;
      if (!byId("asof").value) byId("asof").value = s.today;
      if (!byId("cap-asof").value) byId("cap-asof").value = s.today;
      if (!byId("t-date").value) byId("t-date").value = s.today;
      fillMemberSelect();
      fillSettings();
    });
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    currentTab = name;
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    refresh();
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  function refresh() {
    var p = { calendar: loadCalendar, members: loadCapital, surplus: loadYear, settings: function () { return Promise.resolve(); } }[currentTab];
    return p().catch(fail);
  }

  byId("fy").addEventListener("change", refresh);

  /* ---------- calendar ---------- */

  var statusText = { overdue: "Overdue", urgent: "Due very soon", "due-soon": "Due soon", upcoming: "Upcoming", filed: "Filed", "no-date": "No date" };
  var statusClass = { overdue: "red", urgent: "red", "due-soon": "amber", "no-date": "amber", upcoming: "green", filed: "green" };

  function loadCalendar() {
    var params = { fy: fy(), asOf: byId("asof").value };
    byId("ics-link").href = "/api/calendar.ics" + query(params);
    return api("GET", "/api/calendar" + query(params)).then(function (cal) {
      var c = cal.counts;
      counts(byId("cal-counts"), [
        { n: c.overdue, l: "Overdue", cls: "red" }, { n: c.urgent, l: "Due very soon", cls: "red" },
        { n: c.dueSoon + c.noDate, l: "Due soon / no date", cls: "amber" }, { n: c.upcoming, l: "Upcoming" },
        { n: c.filed, l: "Filed", cls: "green" }
      ]);
      var body = byId("cal-table").querySelector("tbody");
      clear(body);
      cal.rows.forEach(function (row) {
        var o = row.obligation;
        var tr = el("tr", row.status === "overdue" ? "gone" : "");
        var st = td(""); st.appendChild(el("span", "chip " + statusClass[row.status], statusText[row.status])); tr.appendChild(st);
        var what = td(o.title);
        if (o.basis) what.appendChild(el("span", "sub2", o.basis));
        if (!o.checked) { var b = el("span", "basis convention", "check current rules"); what.appendChild(b); }
        tr.appendChild(what);
        tr.appendChild(td(o.authority, "auth"));
        tr.appendChild(td(row.dueOn || "—", "due"));
        tr.appendChild(td(row.status === "filed" || !row.dueOn ? "" : String(row.daysLeft), "num"));
        var filed = td(row.filing ? row.filing.filedOn : "");
        if (row.filing && row.filing.ref) filed.appendChild(el("span", "sub2", row.filing.ref));
        tr.appendChild(filed);
        var acts = td("", "acts");
        if (row.filing) {
          acts.appendChild(button("Reopen", function () {
            api("DELETE", "/api/filing" + query({ id: o.id, fy: row.fiscalYear })).then(loadCalendar).catch(fail);
          }));
        } else {
          acts.appendChild(button("Mark filed", function () { markFiled(o, row.fiscalYear); }));
        }
        acts.appendChild(button("Edit", function () { editObligation(o); }));
        acts.appendChild(button("Delete", function () {
          if (!window.confirm("Delete “" + o.title + "” and its filing records?")) return;
          api("DELETE", "/api/obligation" + query({ id: o.id })).then(loadState).then(loadCalendar).catch(fail);
        }, "danger"));
        tr.appendChild(acts);
        body.appendChild(tr);
      });
    });
  }

  function markFiled(o, fiscalYear) {
    var on = window.prompt("Date filed or done (YYYY-MM-DD) for “" + o.title + "”:", state.today);
    if (on === null) return;
    var ref = window.prompt("Reference — receipt, CDA acknowledgement or note (optional):", "") || "";
    api("PUT", "/api/filing", { obligationId: o.id, fiscalYear: fiscalYear, filedOn: on.trim(), ref: ref })
      .then(function () { flash("Marked filed.", "ok"); return loadCalendar(); }).catch(fail);
  }

  function editObligation(o) {
    byId("ob-id").value = o.id; byId("ob-title").value = o.title; byId("ob-auth").value = o.authority || "";
    byId("ob-kind").value = o.kind; byId("ob-offset").value = o.offsetDays; byId("ob-due").value = o.dueOn || "";
    byId("ob-basis").value = o.basis || "";
    obKind();
    byId("ob-form").scrollIntoView({ behavior: "smooth" });
    byId("ob-title").focus();
  }

  function obKind() {
    var dated = byId("ob-kind").value === "dated";
    byId("ob-offset-field").hidden = dated;
    byId("ob-due-field").hidden = !dated;
  }
  byId("ob-kind").addEventListener("change", obKind);
  byId("asof").addEventListener("change", function () { loadCalendar().catch(fail); });

  byId("ob-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var id = byId("ob-id").value.trim();
    var existing = (state.obligations || []).filter(function (o) { return o.id === id; })[0];
    var body = {
      id: id, title: byId("ob-title").value, authority: byId("ob-auth").value, kind: byId("ob-kind").value,
      offsetDays: parseInt(byId("ob-offset").value || "0", 10), dueOn: byId("ob-due").value,
      basis: byId("ob-basis").value, checked: existing ? existing.checked && existing.offsetDays === parseInt(byId("ob-offset").value || "0", 10) : false,
      note: existing ? existing.note : ""
    };
    api("PUT", "/api/obligation", body).then(function () {
      flash("Saved “" + body.title + "”.", "ok");
      byId("ob-form").reset(); obKind();
      return loadState().then(loadCalendar);
    }).catch(fail);
  });

  /* ---------- members and capital ---------- */

  function fillMemberSelect() {
    var sel = byId("t-member");
    var keep = sel.value;
    clear(sel);
    state.members.forEach(function (m) {
      var opt = el("option", "", m.id + " · " + m.name);
      opt.value = m.id;
      sel.appendChild(opt);
    });
    if (keep) sel.value = keep;
  }

  function loadCapital() {
    return api("GET", "/api/capital" + query({ asOf: byId("cap-asof").value })).then(function (cap) {
      counts(byId("cap-counts"), [
        { n: cap.holdings.length, l: "Members" },
        { n: peso(cap.totalSubscribed), l: "Subscribed" },
        { n: peso(cap.totalPaidUp), l: "Paid up", cls: "green" },
        { n: pct(cap.paidUpRatioBps) + "%", l: "Paid-up ratio" }
      ]);
      var list = byId("cap-findings");
      clear(list);
      cap.findings.forEach(function (f) { list.appendChild(el("li", "", f)); });
      var body = byId("cap-table").querySelector("tbody");
      clear(body);
      cap.holdings.forEach(function (h) {
        var tr = el("tr", h.overCap ? "over" : (h.active ? "" : "left"));
        tr.appendChild(td(h.memberId));
        var name = td(h.name);
        if (!h.active) name.appendChild(el("span", "sub2", "left the cooperative"));
        tr.appendChild(name);
        tr.appendChild(td(peso(h.subscribed), "num"));
        tr.appendChild(td(peso(h.paidUp), "num"));
        tr.appendChild(td(peso(h.unpaid), "num"));
        tr.appendChild(td(pct(h.shareBps) + "%", "num"));
        var acts = td("", "acts");
        acts.appendChild(button("Ledger", function () { loadStatement(h.memberId); }));
        acts.appendChild(button("Edit", function () { editMember(h.memberId); }));
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      byId("cap-empty").hidden = cap.holdings.length > 0;
    });
  }
  byId("cap-asof").addEventListener("change", function () { loadCapital().catch(fail); });

  function editMember(id) {
    var m = state.members.filter(function (x) { return x.id === id; })[0];
    if (!m) return;
    byId("m-id").value = m.id; byId("m-name").value = m.name;
    byId("m-joined").value = m.joinedOn || ""; byId("m-left").value = m.leftOn || "";
    byId("m-name").focus();
  }

  var kindText = { subscription: "Subscription", payment: "Payment", withdrawal: "Withdrawal" };

  function loadStatement(id) {
    return api("GET", "/api/member-ledger" + query({ id: id })).then(function (st) {
      byId("statement").hidden = false;
      byId("statement-title").textContent = "Statement of share capital — " + st.member.id + " · " + st.member.name;
      var body = byId("statement-table").querySelector("tbody");
      clear(body);
      st.lines.forEach(function (l) {
        var tr = el("tr");
        tr.appendChild(td(l.id));
        tr.appendChild(td(l.date));
        tr.appendChild(td(kindText[l.kind]));
        tr.appendChild(td((l.kind === "withdrawal" ? "−" : "") + peso(l.amount), "num"));
        tr.appendChild(td(l.ref));
        tr.appendChild(td(peso(l.after.subscribed), "num"));
        tr.appendChild(td(peso(l.after.paidUp), "num"));
        var acts = td("", "acts");
        acts.appendChild(button("Remove", function () {
          if (!window.confirm("Remove ledger entry " + l.id + "?")) return;
          api("DELETE", "/api/txn" + query({ id: l.id })).then(function () {
            return Promise.all([loadCapital(), loadStatement(id)]);
          }).catch(fail);
        }, "danger"));
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      if (!st.lines.length) {
        var tr = el("tr"); var cell = td("No entries yet."); cell.colSpan = 8; tr.appendChild(cell); body.appendChild(tr);
      }
    });
  }

  byId("member-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = { id: byId("m-id").value, name: byId("m-name").value, joinedOn: byId("m-joined").value, leftOn: byId("m-left").value, note: "" };
    var existing = state.members.filter(function (x) { return x.id === body.id.trim(); })[0];
    if (existing) body.note = existing.note;
    api("PUT", "/api/member", body).then(function (m) {
      flash("Saved member " + m.id + ".", "ok");
      byId("member-form").reset();
      return loadState().then(function () { byId("t-member").value = m.id; return loadCapital(); });
    }).catch(fail);
  });

  byId("txn-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = { memberId: byId("t-member").value, date: byId("t-date").value, kind: byId("t-kind").value, amount: byId("t-amount").value, ref: byId("t-ref").value };
    api("POST", "/api/txn", body).then(function (t) {
      flash("Recorded entry " + t.id + ": " + kindText[t.kind] + " of " + peso(t.amount) + ".", "ok");
      byId("t-amount").value = ""; byId("t-ref").value = "";
      return Promise.all([loadCapital(), loadStatement(t.memberId)]);
    }).catch(fail);
  });

  /* ---------- surplus ---------- */

  var ruleKeys = ["reserve", "etf", "cdf", "optional", "iscShare", "iscRateCap", "reserveMin", "reserveMinFirst5", "etfMax", "cdfMin", "optionalMax", "etfFederation"];
  var bpsField = { reserve: "reserveBps", etf: "etfBps", cdf: "cdfBps", optional: "optionalBps", iscShare: "iscShareBps", iscRateCap: "iscRateCapBps",
    reserveMin: "reserveMinBps", reserveMinFirst5: "reserveMinFirst5Bps", etfMax: "etfMaxBps", cdfMin: "cdfMinBps", optionalMax: "optionalMaxBps", etfFederation: "etfFederationBps" };

  function loadYear() {
    return api("GET", "/api/year" + query({ fy: fy() })).then(function (y) {
      var year = y.year;
      byId("y-net").value = plain(year.netSurplus);
      byId("y-nonmember").value = plain(year.nonMemberPatronage);
      ruleKeys.forEach(function (k) { byId("r-" + k).value = pct(year.rules[bpsField[k]]); });
      byId("r-nonmember").checked = !!year.rules.nonMemberToReserve;
      byId("y-five").textContent = "Fiscal year " + y.fiscalYear.start + " to " + y.fiscalYear.end + ". " +
        (y.firstFiveYears ? "This year falls within the first five years after registration, so the higher reserve floor applies."
          : (state.coop.registeredOn ? "Past the first five years after registration." : "Set the registration date under settings to check the first-five-years reserve floor."));

      var basis = {};
      y.basis.forEach(function (b) { basis[b.memberId] = b; });
      var body = byId("pat-table").querySelector("tbody");
      clear(body);
      state.members.forEach(function (m) {
        var tr = el("tr");
        tr.appendChild(td(m.id));
        tr.appendChild(td(m.name));
        var sm = basis[m.id] ? basis[m.id].shareMonths : 0;
        tr.appendChild(td(peso(Math.round(sm / 12)), "num")); // display only; the server allocates on exact share-months
        var cell = td("");
        var input = el("input");
        input.type = "text"; input.inputMode = "decimal"; input.setAttribute("data-member", m.id);
        input.setAttribute("aria-label", "Patronage for " + m.name);
        input.value = plain((year.patronage || {})[m.id] || 0);
        cell.appendChild(input);
        tr.appendChild(cell);
        body.appendChild(tr);
      });
      if (!state.members.length) {
        var tr = el("tr"); var c = td("Add members under Members & share capital first."); c.colSpan = 4; tr.appendChild(c); body.appendChild(tr);
      }
      return loadAllocation();
    });
  }

  function loadAllocation() {
    return api("GET", "/api/allocation" + query({ fy: fy() })).then(drawAllocation);
  }

  function drawAllocation(res) {
    var out = byId("alloc-out");
    clear(out);
    if (!res.allocation) {
      var ul = el("ul", "findings problems");
      res.problems.forEach(function (p) { ul.appendChild(el("li", "", p)); });
      out.appendChild(ul);
      return;
    }
    var a = res.allocation;
    var wrap = el("div", "alloc");
    var head = el("div", "result-primary");
    head.appendChild(el("div", "k", "Net surplus, fiscal year " + res.fiscalYear.label));
    head.appendChild(el("div", "v", peso(a.netSurplus)));
    head.appendChild(el("div", "sub", "Interest on share capital " + peso(a.iscPool) + " (" + pct(a.impliedIscRateBps) +
      "% a year on average paid-up capital) · Patronage refund " + peso(a.memberPrPool) + " (" + peso(a.refundPerHundred) + " per ₱100 of patronage)"));
    wrap.appendChild(head);

    var t = el("table", "breakdown");
    var thead = el("thead"); var hr = el("tr");
    ["Where it goes", "Rate", "Bound", "Amount"].forEach(function (h, i) { hr.appendChild(el("th", i === 3 ? "num" : "", h)); });
    thead.appendChild(hr); t.appendChild(thead);
    var tb = el("tbody");
    a.funds.forEach(function (f) {
      var tr = el("tr");
      tr.appendChild(td(f.fund)); tr.appendChild(td(pct(f.rate) + "%")); tr.appendChild(td(f.basis, "auth")); tr.appendChild(td(peso(f.amount), "num"));
      tb.appendChild(tr);
    });
    var sub = el("tr", "sub");
    sub.appendChild(td("of which training fund that may be remitted to a federation")); sub.appendChild(td("")); sub.appendChild(td("")); sub.appendChild(td(peso(a.etfFederation), "num"));
    tb.appendChild(sub);
    [["Interest on share capital", a.iscPool], ["Patronage refund to members", a.memberPrPool]].forEach(function (pair) {
      var tr = el("tr"); tr.appendChild(td(pair[0])); tr.appendChild(td("")); tr.appendChild(td("")); tr.appendChild(td(peso(pair[1]), "num")); tb.appendChild(tr);
    });
    var tot = el("tr", "total");
    tot.appendChild(td("Total")); tot.appendChild(td("")); tot.appendChild(td("")); tot.appendChild(td(peso(a.netSurplus), "num"));
    tb.appendChild(tot);
    t.appendChild(tb);
    wrap.appendChild(t);

    if (a.notes.length) {
      var notes = el("ul", "alloc-notes");
      a.notes.forEach(function (n) { notes.appendChild(el("li", "", n)); });
      wrap.appendChild(notes);
    }

    wrap.appendChild(el("h3", "", "Each member's share"));
    var tw = el("div", "tablewrap");
    var mt = el("table", "breakdown board");
    var mh = el("thead"); var mhr = el("tr");
    ["No.", "Member", "Average capital", "Patronage", "Interest on capital", "Patronage refund", "Total"].forEach(function (h, i) {
      mhr.appendChild(el("th", i >= 2 ? "num" : "", h));
    });
    mh.appendChild(mhr); mt.appendChild(mh);
    var mb = el("tbody");
    a.members.forEach(function (m) {
      var tr = el("tr");
      tr.appendChild(td(m.memberId)); tr.appendChild(td(m.name));
      [m.averageCapital, m.patronage, m.interestOnCapital, m.patronageRefund, m.total].forEach(function (v) { tr.appendChild(td(peso(v), "num")); });
      mb.appendChild(tr);
    });
    mt.appendChild(mb); tw.appendChild(mt); wrap.appendChild(tw);

    var row = el("div", "btnrow");
    var csv = el("a", "btn ghost", "Download as CSV");
    csv.href = "/api/allocation.csv" + query({ fy: res.fiscalYear.label });
    csv.setAttribute("download", "");
    row.appendChild(csv);
    row.appendChild(button("Print", function () { window.print(); }, "btn ghost"));
    wrap.appendChild(row);
    out.appendChild(wrap);
  }

  byId("year-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var rules = {};
    ruleKeys.forEach(function (k) { rules[k] = byId("r-" + k).value; });
    var patronage = {};
    Array.prototype.forEach.call(document.querySelectorAll("#pat-table input[data-member]"), function (input) {
      if (input.value.trim()) patronage[input.getAttribute("data-member")] = input.value;
    });
    var body = {
      fiscalYear: parseInt(fy(), 10), netSurplus: byId("y-net").value, nonMemberPatronage: byId("y-nonmember").value,
      patronage: patronage, rules: rules, nonMemberToReserve: byId("r-nonmember").checked
    };
    api("PUT", "/api/year", body).then(function () {
      return loadAllocation().then(function () { flash("Saved fiscal year " + body.fiscalYear + ".", "ok"); });
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  var months = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
  (function () {
    var sel = byId("s-fyend");
    months.forEach(function (m, i) { var o = el("option", "", m); o.value = String(i + 1); sel.appendChild(o); });
  })();

  function fillSettings() {
    byId("s-name").value = state.coop.name || "";
    byId("s-reg").value = state.coop.cdaRegNo || "";
    byId("s-registered").value = state.coop.registeredOn || "";
    byId("s-fyend").value = String(state.coop.fyEndMonth);
    byId("s-tiers").value = state.tiers.join(", ");
    byId("s-maxhold").value = pct(state.limits.maxHoldingBps);
    byId("s-minratio").value = pct(state.limits.minPaidUpOfSubscribedBps);
    byId("s-minpaid").value = plain(state.limits.minPaidUp);
  }

  byId("settings-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var tiers = byId("s-tiers").value.split(",").map(function (s) { return parseInt(s.trim(), 10); }).filter(function (n) { return !isNaN(n); });
    var body = {
      coop: { name: byId("s-name").value, cdaRegNo: byId("s-reg").value, registeredOn: byId("s-registered").value, fyEndMonth: parseInt(byId("s-fyend").value, 10) },
      tiers: tiers,
      limits: { maxHolding: byId("s-maxhold").value, minPaidUpOfSubscribed: byId("s-minratio").value, minPaidUp: byId("s-minpaid").value }
    };
    api("PUT", "/api/settings", body).then(function () { flash("Settings saved.", "ok"); return loadState(); }).catch(fail);
  });

  /* ---------- start ---------- */

  loadState().then(refresh).catch(fail);
})();
