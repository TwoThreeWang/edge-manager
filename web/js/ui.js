function notify(msg, error = false) {
  $("toast").hidden = false;
  $("toast").className = "toast" + (error ? " error" : "");
  $("toast").textContent = msg;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    $("toast").hidden = true;
  }, 4500);
}
function status(text, type = "") {
  return `<span class="state ${esc(type)}"><i class="dot"></i>${esc(text)}</span>`;
}
function action(label, kind, data = "", cls = "secondary") {
  const add = /^[+＋]/.test(label);
  return `<button class="${cls}" type="button" data-action="${esc(kind)}" data-id="${esc(data)}">${add ? icon("plus", 16) : kind === "switch" ? icon("swap", 16) : ""}${esc(add ? label.slice(1).trim() : label)}</button>`;
}
function header(title, desc, btn = "") {
  return `<div class="page-head"><div><h1>${esc(title)}</h1><p>${esc(desc)}</p></div>${btn}</div>`;
}
function panel(title, body, desc = "", button = "") {
  return `<section class="panel"><div class="panel-head"><div><h2>${esc(title)}</h2>${desc ? `<p>${esc(desc)}</p>` : ""}</div>${button}</div>${body}</section>`;
}
function table(cols, rows) {
  return `<div class="table-scroll"><table><thead><tr>${cols.map((c) => `<th>${esc(c)}</th>`).join("")}</tr></thead><tbody>${rows
    .map((row) => {
      let i = 0;
      return row.replace(
        /<td(?=[\s>])/g,
        () => `<td data-label="${esc(cols[i++] || "")}"`,
      );
    })
    .join("")}</tbody></table></div>`;
}
function empty(title, details) {
  return `<div class="empty"><strong>${esc(title)}</strong>${esc(details)}</div>`;
}
function fmtTime(s) {
  if (!s || s.startsWith("0001")) return "—";
  const d = new Date(s);
  return isNaN(d)
    ? "—"
    : d.toLocaleString("zh-CN", {
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
      });
}
