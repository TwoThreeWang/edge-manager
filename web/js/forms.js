function input(label, name, value = "", opts = {}) {
  return `<div class="form-group ${opts.full ? "full" : ""}"><label for="f_${esc(name)}">${esc(label)}</label><input id="f_${esc(name)}" name="${esc(name)}" type="${opts.type || "text"}" value="${esc(value ?? "")}" ${opts.req ? "required" : ""} ${opts.placeholder ? `placeholder="${esc(opts.placeholder)}"` : ""}>${opts.hint ? `<small>${esc(opts.hint)}</small>` : ""}</div>`;
}
function select(label, name, items, value = "", full = false) {
  return `<div class="form-group ${full ? "full" : ""}"><label for="f_${esc(name)}">${esc(label)}</label><select required name="${esc(name)}" id="f_${esc(name)}"><option value="">请选择</option>${items.map(([v, t]) => `<option value="${esc(v)}" ${v === value ? "selected" : ""}>${esc(t)}</option>`).join("")}</select></div>`;
}
function open(title, sub, body, fn, button = "保存", drawer = false) {
  $("modal").classList.toggle("drawer", drawer);
  $("modalTitle").textContent = title;
  $("modalSubtitle").textContent = sub;
  $("modalBody").innerHTML = body;
  $("formError").hidden = true;
  $("modalSubmit").textContent = button;
  $("modalSubmit").disabled = false;
  $("modalSubmit").hidden = !fn;
  $("modalCancel").textContent = fn ? "取消" : "关闭";
  submitAction = fn;
  $("modal").showModal();
}
function formFields(items) {
  return `<div class="form-grid">${items.join("")}</div>`;
}
