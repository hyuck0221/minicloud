const $ = (id) => document.getElementById(id);
const selected = new Map();
const paths = {
  close: "M6 6l12 12M18 6 6 18",
  pencil: "M4 16 16 4a2.83 2.83 0 0 1 4 4L8 20l-5 1ZM14 6l4 4",
  copy: "M8 8h12v13H8ZM4 16H3V3h12v1",
  restore: "M3 4v6h6M3 10a9 9 0 1 1 2 8",
  trash: "M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7",
  image: "M3 3h18v18H3ZM3 17l5-5 4 4 4-5 5 6M15 7h.1",
  video: "M3 5h13v14H3ZM16 10l5-3v10l-5-3",
  audio:
    "M9 17V5l11-2v12M9 17a3 3 0 1 1-6 0 3 3 0 1 1 6 0M20 15a3 3 0 1 1-6 0 3 3 0 1 1 6 0",
  rows: "M4 6h1m4 0h11M4 12h1m4 0h11M4 18h1m4 0h11",
  tiles: "M4 4h6v6H4ZM14 4h6v6h-6ZM4 14h6v6H4ZM14 14h6v6h-6Z",
  drive: "M3 14l3-10h12l3 10v6H3ZM3 14h18M16 17h1",
  folder: "M2 7V5q0-1 2-1h5l3 3h8q2 0 2 2v9q0 2-2 2H4q-2 0-2-2ZM2 9h20",
  clock: "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 7v5l3 2",

  search: "M17 10A7 7 0 1 1 3 10a7 7 0 1 1 14 0M15 15l6 6",
  new: "M2 7V4h7l3 3h10v13H2ZM12 10v7m-3-3.5h6",
  up: "M12 16V3m-5 5 5-5 5 5M4 15v5h16v-5",
  down: "M12 3v13m-5-5 5 5 5-5M4 16v5h16v-5",
  refresh: "M20 10a8 8 0 1 0-1 6M20 4v6h-6",
  file: "M5 3h9l5 5v13H5ZM14 3v6h5M9 13h6m-6 4h4",
};
function icon(key) {
  const i = document.createElement("i");
  i.innerHTML = `<svg class="${key}" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${paths[key]}"/></svg>`;
  return i.firstChild;
}
document
  .querySelectorAll("[data-icon]")
  .forEach((i) => i.replaceWith(icon(i.dataset.icon)));
let path = "",
  recent = false,
  version = 0;
let kind = "",
  sort = "Name",
  direction = 1,
  items = [];
const categories = {
  image: /\.(png|webp|heic|avif|gif|jpe?g|bmp|tiff?|svg)$/i,
  document:
    /\.(pdf|docx?|xlsx?|pptx?|hwp[x]?|txt|md|csv|rtf|pages|numbers|key|odt)$/i,
  video: /\.(mov|mp4|webm|avi|mkv|m4v)$/i,
  audio: /\.(mp3|wav|flac|m4a|ogg|aac)$/i,
};
function category(name) {
  return Object.keys(categories).find((k) => categories[k].test(name));
}
function fail(e) {
  $("error").textContent = e.message;
}
async function request(url, body) {
  const res = await fetch(
    "/api/" + url,
    body === undefined
      ? {}
      : { method: "POST", headers: { "X-Minicloud": "1" }, body },
  );
  if (!res.ok) {
    const message = await res.text();

    const error = Error(message);
    error.status = res.status;
    throw error;
  }
  return res;
}
function go(p, r = false, k = "") {
  if (!detail.hidden && !closeDetails()) return;
  clearTimeout(timer);
  timer = null;
  selected.clear();
  items = [];
  syncSelection();
  $("list").replaceChildren();
  kind = k;
  const trash = kind === "trash";
  for (const id of ["download", "copy", "delete", "new", "upload"])
    $(id).hidden = trash;
  for (const id of ["restore", "purge"]) $(id).hidden = !trash;
  $("trash").classList.toggle("active", trash);
  const date = document.querySelector(".heading .date");
  date.dataset.sort = trash ? "Deleted" : "Modified";
  date.textContent = trash ? "삭제일" : "수정일";
  sort = trash ? "Deleted" : r ? "Modified" : "Name";
  direction = r || trash ? -1 : 1;
  path = p;
  recent = r;
  $("search").value = "";
  refresh();
}
$("trash").onclick = () => go("", false, "trash");
$("home").onclick = () => go("");
$("recent").onclick = () => go("", true);
$("refresh").onclick = () => refresh();
for (const b of document.querySelectorAll("[data-kind]"))
  b.onclick = () => go("", false, b.dataset.kind);
for (const b of document.querySelectorAll("[data-sort]"))
  b.onclick = () => {
    direction = sort === b.dataset.sort ? -direction : 1;
    sort = b.dataset.sort;
    render();
  };
for (const id of ["tiles", "rows"])
  $(id).onclick = () => {
    $("app").classList.toggle("grid", id === "tiles");
    for (const key of ["tiles", "rows"])
      $(key).setAttribute("aria-pressed", key === id);
  };
document.addEventListener("keydown", (e) => {
  if (
    e.key === "/" &&
    !e.metaKey &&
    !e.ctrlKey &&
    !document.querySelector("dialog[open]") &&
    !e.target.matches("input,textarea") &&
    detail.hidden
  ) {
    e.preventDefault();
    $("search").focus();
  }
});
let timer;
$("search").oninput = () => {
  version++;
  clearTimeout(timer);
  timer = setTimeout(() => {
    timer = null;
    refresh();
  }, 180);
};
function node(tag, value, cls = "") {
  const n = document.createElement(tag);
  n.className = cls;
  n.textContent = value;
  return n;
}
function bread() {
  $("home").classList.toggle("active", !recent && !kind);
  $("recent").classList.toggle("active", recent);
  let title = kind === "trash" ? "휴지통" : "";
  for (const b of document.querySelectorAll("[data-kind]")) {
    b.classList.toggle("active", kind === b.dataset.kind);
    if (kind === b.dataset.kind) title = b.textContent;
  }
  $("new").disabled = !!(recent || kind);
  $("upload").disabled = !!(recent || kind);
  $("search").placeholder = kind
    ? title + " 검색"
    : recent
      ? "최근 파일 검색"
      : "파일 및 폴더 검색";
  const parts = kind
    ? [title]
    : recent
      ? ["최근 파일"]
      : ["내 파일", ...(path ? path.split("/") : [])];
  const bar = $("crumbs");
  bar.replaceChildren();
  parts.forEach((name, i) => {
    if (i) bar.append("›");
    if (i === parts.length - 1) bar.append(node("span", name));
    else {
      const b = node("button", name);
      b.onclick = () => go(parts.slice(1, i + 1).join("/"));
      bar.append(b);
    }
  });
}
function size(n) {
  let i = 0;
  while (n >= 1024 && i < 4) {
    i++;
    n /= 1024;
  }
  return (
    n.toLocaleString("ko", { maximumFractionDigits: 1 }) +
    " " +
    ["B", "KB", "MB", "GB", "TB"][i]
  );
}
function row(f, details) {
  const div = node("div", "", "row");
  const link = node("button", "", "item");
  const name = node("span", f.Name);
  if (details)
    name.append(
      node("small", "내 파일 / " + f.Path.split("/").slice(0, -1).join(" / ")),
    );
  link.title = f.Deleted ? f.Path : f.Name;
  const type = category(f.Name);
  link.append(
    icon(f.Dir ? "folder" : !type || type === "document" ? "file" : type),
    name,
  );
  div.append(
    link,
    node("span", f.Dir ? "—" : size(f.Size), "size"),
    node("span", dateLabel(f.Deleted ?? f.Modified), "date"),
  );
  if (f.Deleted) {
    link.onclick = () => check.click();
  } else if (f.Dir) {
    link.onclick = () => go(f.Path);
    div.ondragover = (e) => {
      if (dragged.length && !insideSelection(dragged, f.Path)) {
        e.preventDefault();
        div.classList.add("target");
      }
    };
    div.ondragleave = (e) => {
      if (!div.contains(e.relatedTarget)) div.classList.remove("target");
    };
    div.ondrop = (e) => {
      if (!dragged.length) return;
      e.preventDefault();
      e.stopPropagation();
      div.classList.remove("target");
      change("move", dragged, f.Path).catch(fail);
      dragged = [];
    };
  } else {
    link.onclick = () => showDetails(f, link);
    div.classList.toggle("inspected", current?.Path === f.Path);
  }
  const check = node("input", "");
  check.type = "checkbox";
  check.setAttribute("aria-label", f.Name + " 선택");
  check.checked = selected.has(f.Path);
  div.classList.toggle("selected", check.checked);
  check.onchange = () => {
    if (check.checked) selected.set(f.Path, f);
    else selected.delete(f.Path);
    div.classList.toggle("selected", check.checked);
    syncSelection();
  };
  div.prepend(check);
  if (f.Deleted) return div;
  div.draggable = true;
  div.ondragstart = (e) => {
    dragged = selected.has(f.Path) ? [...selected.values()] : [f];
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("application/x-minicloud", "move");
  };
  div.ondragend = () => {
    dragged = [];
    document
      .querySelectorAll(".target")
      .forEach((el) => el.classList.remove("target"));
  };
  return div;
}
let dragged = [];
function dateLabel(ms) {
  const d = new Date(ms);
  const pad = (n) => String(n).padStart(2, "0");
  return (
    [d.getFullYear(), pad(d.getMonth() + 1), pad(d.getDate())].join(".") +
    " " +
    pad(d.getHours()) +
    ":" +
    pad(d.getMinutes())
  );
}
function render() {
  const q = renderedQuery;
  $("list").replaceChildren();
  for (const b of document.querySelectorAll("[data-sort]")) {
    if (b.dataset.sort === sort)
      b.dataset.order = direction > 0 ? "asc" : "desc";
    else delete b.dataset.order;
  }
  items.sort(
    (a, b) =>
      Number(b.Dir) - Number(a.Dir) ||
      direction *
        (sort === "Name"
          ? a.Name.localeCompare(b.Name, "ko", { numeric: true })
          : a[sort] - b[sort]),
  );
  const visible = new Map(items.map((f) => [f.Path, f.Version]));
  for (const [key, item] of selected)
    if (visible.get(key) !== item.Version) selected.delete(key);
  syncSelection();
  $("count").textContent = (q ? "검색 결과 " : "") + items.length + "개";
  if (!items.length) {
    const empty = node("div", "", "empty");
    empty.append(
      icon(q ? "search" : kind === "document" ? "file" : kind || "folder"),
      node(
        "strong",
        q
          ? "검색 결과가 없습니다"
          : kind === "trash"
            ? "휴지통이 비어 있습니다"
            : recent || kind
              ? "표시할 파일이 없습니다"
              : "폴더가 비어 있습니다",
      ),
    );
    if (!q && !recent && !kind)
      empty.append("여기에 파일을 놓거나 업로드 버튼을 누르세요.");
    $("list").append(empty);
  }
  for (const f of items) $("list").append(row(f, q || recent || kind));
}
let storageVersion = 0;
async function refreshStorage() {
  const v = ++storageVersion;
  try {
    const { Total, Free } = await (await request("storage")).json();
    if (v !== storageVersion) return;
    const remaining = (Free / Total) * 100;
    $("used").textContent = size(Total - Free).replace(" ", "");
    $("total").textContent = " / " + size(Total).replace(" ", "");
    $("remaining").textContent = Math.round(remaining) + "% 남음";
    $("storage").title = "저장 볼륨 가용 공간 " + size(Free);
    $("usage").value = 100 - remaining;
  } catch {
    if (v !== storageVersion) return;
    $("used").textContent = $("total").textContent = $("storage").title = "";
    $("remaining").textContent = "공간 확인 불가";
    $("usage").value = 0;
  }
}
setInterval(() => {
  if (!document.hidden) refreshStorage();
}, 15000);
let renderedQuery = "";
async function refresh(live = false) {
  if (live && timer) return;
  refreshStorage();
  const v = ++version,
    q = $("search").value.trim();
  if (!live) {
    $("error").textContent = "";
    $("count").textContent = "불러오는 중…";
    bread();
  }
  try {
    let files = await (
      await request(
        (kind === "trash" ? "trash?" : "files?") +
          new URLSearchParams({
            path,
            q,
            recursive: recent || kind ? "1" : "0",
          }),
      )
    ).json();
    if (v !== version) return;
    $("connection").textContent = "호스트 연결됨";
    renderedQuery = q;
    const next = recent
      ? files
          .filter((f) => !f.Dir)
          .sort((a, b) => b.Modified - a.Modified)
          .slice(0, 50)
      : kind && kind !== "trash"
        ? files.filter((f) => !f.Dir && category(f.Name) === kind)
        : files;
    if (
      live &&
      $("count").textContent !== "불러오는 중…" &&
      $("list").childElementCount &&
      items.length === next.length
    ) {
      const versions = new Map(items.map((f) => [f.Path, f.Version]));
      if (next.every((f) => versions.get(f.Path) === f.Version)) return;
    }
    items = next;
    render();
  } catch (e) {
    if (v === version) {
      $("count").textContent = "";
      fail(e);
      items = [];
      selected.clear();
      syncSelection();
      $("list").replaceChildren();
      $("connection").textContent = "연결 확인 필요";
    }
  }
}
const dialog = document.querySelector("dialog");
$("new").onclick = () => {
  $("name").value = "";
  dialog.showModal();
  $("name").focus();
};
$("cancel").onclick = () => dialog.close();
$("create").onsubmit = async (e) => {
  e.preventDefault();
  dialog.close();
  try {
    await request(
      "folder?" + new URLSearchParams({ path, name: $("name").value }),
      "",
    );
    go(path);
  } catch (e) {
    fail(e);
  }
};
$("upload").onclick = () => $("picker").click();
function syncSelection() {
  const n = selected.size,
    total = items.length;
  $("all").checked = n > 0 && n === total;
  $("all").indeterminate = n > 0 && n < total;
  $("all").disabled = !total;
  $("selection").textContent = n ? n + "개 선택" : "";
  for (const id of ["download", "copy", "delete", "restore", "purge"])
    $(id).disabled = !n;
}
$("all").onchange = () => {
  selected.clear();
  if ($("all").checked) for (const f of items) selected.set(f.Path, f);
  render();
};
function selectedRoots(files) {
  const dirs = new Set(files.filter((f) => f.Dir).map((f) => f.Path));
  return files.filter((f) => {
    let p = f.Path;
    while (p.includes("/")) {
      p = p.slice(0, p.lastIndexOf("/"));
      if (dirs.has(p)) return false;
    }
    return true;
  });
}
function insideSelection(files, p) {
  return files.some(
    (f) => f.Dir && (p === f.Path || p.startsWith(f.Path + "/")),
  );
}
function download(files) {
  files = selectedRoots(files);
  const single = files.length === 1 && !files[0].Dir;

  if (!files.length) return;
  const q = new URLSearchParams();
  for (const f of files) q.append(single ? "path" : "item", f.Path);
  const link = node("a", "");
  link.href = "/api/" + (single ? "download" : "archive") + "?" + q;
  link.click();
}
$("download").onclick = () => download([...selected.values()]);
async function change(action, files, dest = "", name = "") {
  if (action !== "restore" && action !== "purge") files = selectedRoots(files);
  if (insideSelection(files, dest))
    throw Error("자기 자신이나 하위 폴더에는 복사하거나 이동할 수 없습니다.");
  await request(
    "change",
    JSON.stringify({
      action,
      files: files.map(({ Path, Version }) => ({ Path, Version })),
      dest,
      name,
    }),
  );
  selected.clear();
  await refresh();
}
for (const b of document.querySelectorAll("[data-close]"))
  b.onclick = () => b.closest("dialog").close();
function ask(title, warning, verb, fn) {
  $("confirmTitle").textContent = title;
  $("warning").textContent = warning;
  $("yes").textContent = verb;
  $("yes").onclick = () => {
    $("confirm").close();
    fn();
  };
  $("confirm").showModal();
}
function removeFiles(files) {
  files = selectedRoots(files);
  ask(
    files.length === 1
      ? files[0].Name + " 삭제"
      : files.length + "개 항목 삭제",
    files.some((f) => f.Dir)
      ? "선택한 항목과 하위 폴더, 파일이 모두 휴지통으로 이동합니다. 완전 삭제 전까지 언제든 복구할 수 있습니다."
      : "선택한 파일이 휴지통으로 이동합니다. 완전 삭제 전까지 언제든 복구할 수 있습니다.",
    "휴지통으로 이동",
    async () => {
      try {
        await change("delete", files);
        if (
          current &&
          (files.some((f) => f.Path === current.Path) ||
            insideSelection(files, current.Path))
        )
          closeDetails(true);
      } catch (e) {
        dialogError(e);
      }
    },
  );
}
function dialogError(e) {
  const out =
    document.querySelector("dialog[open] output") ||
    (!detail.hidden ? detail.querySelector("output") : $("error"));
  out.textContent = e.message;
}
$("restore").onclick = () =>
  change("restore", [...selected.values()]).catch(fail);
$("purge").onclick = () => {
  const files = [...selected.values()];
  ask(
    files.length === 1
      ? files[0].Name + " 완전 삭제"
      : files.length + "개 항목 완전 삭제",
    files.some((f) => f.Dir)
      ? "선택한 폴더 안의 모든 파일과 이전에 삭제한 하위 항목도 영구 삭제됩니다. 되돌릴 수 없습니다."
      : "원본 파일을 영구 삭제합니다. 되돌릴 수 없습니다.",
    "완전 삭제",
    () => change("purge", files).catch(fail),
  );
};
$("delete").onclick = () => removeFiles([...selected.values()]);
let dest = "",
  destVersion = 0,
  chosen = [];
async function folders(p) {
  const version = ++destVersion;
  $("apply").disabled = true;
  const bar = $("targetPath"),
    list = $("folders");
  list.replaceChildren();
  bar.replaceChildren();
  if (p) {
    const up = node("button", "↑ 상위");
    up.onclick = () => folders(p.split("/").slice(0, -1).join("/"));
    bar.append(up);
  }
  bar.append(
    node("span", "내 파일" + (p ? " / " + p.split("/").join(" / ") : "")),
  );
  try {
    const data = await (
      await request("files?" + new URLSearchParams({ path: p }))
    ).json();
    if (version !== destVersion) return;
    dest = p;
    for (const f of data.filter((f) => f.Dir)) {
      const b = node("button", f.Name);
      b.prepend(icon("folder"));
      b.disabled = insideSelection(chosen, f.Path);
      b.onclick = () => folders(f.Path);
      list.append(b);
    }
    if (!list.childElementCount)
      list.append(node("p", "하위 폴더가 없습니다."));
    $("apply").disabled = false;
  } catch (e) {
    dialogError(e);
  }
}
$("copy").onclick = () => {
  chosen = selectedRoots([...selected.values()]);
  $("move").checked = false;
  $("move").onchange();
  $("destination").querySelector("output").textContent = "";
  $("destination").showModal();
  folders(path);
};
$("move").onchange = () => {
  const verb = $("move").checked ? "이동" : "복사";
  $("apply").textContent = verb;
  $("destination").querySelector("h2").textContent =
    verb + "할 위치 · " + chosen.length + "개";
};
$("apply").onclick = async () => {
  $("apply").disabled = true;
  try {
    await change($("move").checked ? "move" : "copy", chosen, dest);
    $("destination").close();
  } catch (e) {
    dialogError(e);
  } finally {
    $("apply").disabled = false;
  }
};
const detail = $("details"),
  editForm = $("editForm");
const tagInput = $("tagInput"),
  memo = $("memo"),
  annotationStatus = $("annotationStatus"),
  saveAnnotations = $("saveAnnotations");
let annotation;
function annotationsDirty(state = annotation) {
  return (
    state?.saved &&
    (memo.value !== state.saved.memo || state.tags !== state.saved.tags)
  );
}
function renderTags() {
  $("tagList").replaceChildren(...annotation.tags.map((tag) => {
    const chip = node("li", "");
    const remove = node("button", "×");
    remove.type = "button";
    remove.setAttribute("aria-label", `${tag} 카테고리 삭제`);
    remove.onclick = () => {
      annotation.tags = annotation.tags.filter((value) => value !== tag);
      renderTags();
      tagInput.focus();
      persistAnnotations(annotation);
    };
    chip.append(node("span", tag), remove);
    return chip;
  }));
}
async function openAnnotations(file) {
  const url = "annotations?" + new URLSearchParams({ path: file.Path, v: file.Version });
  const state = (annotation = { url });
  tagInput.value = memo.value = "";
  tagInput.disabled = memo.disabled = saveAnnotations.disabled = true;
  $("tagList").replaceChildren();
  annotationStatus.textContent = "불러오는 중…";
  try {
    const saved = await (await request(url)).json();
    if (annotation !== state) return;
    memo.value = saved.memo;
    state.saved = { ...saved, memo: memo.value };
    state.tags = saved.tags;
    renderTags();
    tagInput.disabled = memo.disabled = false;
    annotationStatus.textContent = "";
  } catch (e) {
    if (annotation === state) annotationStatus.textContent = e.message;
  }
}
function persistAnnotations(state) {
  clearTimeout(state.timer);
  state.pending ??= writeAnnotations(state).finally(() => {
    state.pending = null;
  });
  return state.pending;
}
async function writeAnnotations(state) {
  while (annotation === state && annotationsDirty(state)) {
    const next = { memo: memo.value, tags: state.tags, revision: state.saved.revision };
    annotationStatus.textContent = "저장 중…";
    saveAnnotations.disabled = true;
    try {
      const response = await request(state.url, JSON.stringify(next));
      const { revision } = await response.json();
      state.saved = { ...next, revision };
    } catch (e) {
      if (annotation === state) {
        annotationStatus.textContent = e.message;
        saveAnnotations.disabled = false;
      }
      return false;
    }
  }
  if (annotation === state) {
    annotationStatus.textContent = "저장됨";
    saveAnnotations.disabled = true;
  }
  return true;
}
function addTags(values) {
  const entered = values.map((tag) => tag.trim()).filter(Boolean);
  const tags = [...new Set([...annotation.tags, ...entered])];
  if (
    tags.length > 20 ||
    tags.some((tag) => [...tag].length > 40 || /\p{Cc}/u.test(tag))
  ) {
    annotationStatus.textContent = "카테고리는 최대 20개까지, 각각 40자까지 입력할 수 있습니다.";
    return false;
  }
  if (tags.length !== annotation.tags.length) {
    annotation.tags = tags;
    renderTags();
    persistAnnotations(annotation);
  }
  return true;
}
function splitTags() {
  const parts = tagInput.value.split(/[,，]/);
  const rest = parts.pop();
  if (parts.length && addTags(parts)) tagInput.value = rest;
}
tagInput.oninput = (e) => {
  if (!e.isComposing) splitTags();
};
tagInput.oncompositionend = splitTags;
tagInput.onkeydown = (e) => {
  if (e.key !== "Enter" || e.isComposing || e.keyCode === 229) return;
  e.preventDefault();
  if (addTags(tagInput.value.split(/[,，]/))) tagInput.value = "";
};
memo.oninput = () => {
  const state = annotation;
  clearTimeout(state.timer);
  saveAnnotations.disabled = !annotationsDirty(state);
  annotationStatus.textContent = saveAnnotations.disabled ? "" : "저장 대기 중…";
  if (!saveAnnotations.disabled)
    state.timer = setTimeout(() => persistAnnotations(state), 600);
};
saveAnnotations.onclick = () => persistAnnotations(annotation);
window.addEventListener("beforeunload", (e) => {
  if (!annotationsDirty()) return;
  e.preventDefault();
  e.returnValue = true;
});
let current,
  opener,
  originalText,
  loadingEdit = false,
  saving = false;
function dirty() {
  return (
    !editForm.hidden &&
    ($("filename").value !== current.Name ||
      (!$("editor").hidden && $("editor").value !== originalText))
  );
}
function resetEdit() {
  editForm.hidden = true;
  $("edit").hidden = false;
  $("undoEdit").hidden = true;
  $("displayName").hidden = false;
  $("filename").hidden = true;
  $("content").hidden = false;
  $("editor").hidden = true;
  $("editor").value = "";
  detail.querySelector("output").textContent = "";
}
async function previewText(f) {
  const token = (loadingEdit = {});
  $("edit").disabled = true;
  try {
    const response = await request(
      "preview?" + new URLSearchParams({ path: f.Path, v: f.Version }),
    );
    const text = new TextDecoder("utf-8", { fatal: true }).decode(
      await response.arrayBuffer(),
    );
    if (loadingEdit !== token || text.includes("\0")) return;
    originalText = text.replace(/\r\n?/g, "\n");
    $("content").textContent = originalText;
    $("textPreview").hidden = false;
    $("media").hidden = true;
  } catch {
    // A non-UTF-8 file can still be renamed.
  } finally {
    if (loadingEdit === token) {
      loadingEdit = false;
      $("edit").disabled = false;
    }
  }
}
const compact = window.matchMedia("(max-width:1239px)");
function setDrawerAccess() {
  const covered = compact.matches && !detail.hidden;
  $("app").inert = covered;
  $("queue").inert = covered;
}
compact.addEventListener("change", setDrawerAccess);
function clearDetailContent(force = false) {
  if ((saving || annotation?.pending) && !force) return false;
  if (
    !force &&
    (dirty() || annotationsDirty()) &&
    !window.confirm("저장하지 않은 수정 내용을 버릴까요?")
  )
    return false;
  resetEdit();
  clearTimeout(annotation?.timer);
  annotation = null;
  loadingEdit = false;
  originalText = undefined;
  $("content").textContent = "";
  $("edit").disabled = false;
  $("media").replaceChildren();
  document.querySelector(".inspected")?.classList.remove("inspected");
  current = null;
  return true;
}
function closeDetails(force = false) {
  if (!clearDetailContent(force)) return false;
  detail.hidden = true;
  setDrawerAccess();
  $("shade").hidden = true;
  document.body.classList.remove("inspecting");
  if (opener?.isConnected) opener.focus({ preventScroll: true });
  return true;
}
async function dismissDetails() {
  const state = annotation;
  if (annotationsDirty(state)) await persistAnnotations(state);
  if (annotation === state) closeDetails();
}
$("closeDetails").onclick = $("shade").onclick = dismissDetails;
document.addEventListener("keydown", (e) => {
  if (
    e.key === "Escape" &&
    !detail.hidden &&
    !document.querySelector("dialog[open]")
  ) {
    e.preventDefault();
    dismissDetails();
  }
});
function showDetails(f, link) {
  const opening = detail.hidden;
  if (!clearDetailContent()) return;
  opener = link;
  current = f;
  openAnnotations(f);
  link.closest(".row").classList.add("inspected");
  $("displayName").textContent = f.Name;
  $("info").replaceChildren();
  $("media").hidden = false;
  $("textPreview").hidden = true;
  if (/\.(txt|md|csv|json|log)$/i.test(f.Name) && f.Size <= 1048576)
    previewText(f);
  const type = category(f.Name);
  if (["image", "audio", "video"].includes(type)) {
    const media = node(type === "image" ? "img" : type, "");
    media.controls = true;
    media.alt = f.Name;
    media.onerror = () => {
      if (media.isConnected)
        $("media").textContent = "이 브라우저에서 미리 볼 수 없습니다.";
    };
    media.src =
      "/api/preview?" + new URLSearchParams({ path: f.Path, v: f.Version });
    $("media").append(media);
  } else $("media").append(icon("file"));
  const dot = f.Name.lastIndexOf(".");
  const extension =
    dot > 0 && dot < f.Name.length - 1 ? f.Name.slice(dot) : "없음";
  const parent = f.Path.split("/").slice(0, -1);
  for (const [k, v] of [
    ["확장자", extension],
    ["저장 크기", size(f.Size)],
    ["수정일", dateLabel(f.Modified)],
    ["저장 위치", ["내 파일", ...parent].join(" / ")],
  ])
    $("info").append(node("dt", k), node("dd", v));
  detail.querySelector(".drawerBody").scrollTop = 0;
  if (!opening) return;
  document.body.classList.add("inspecting");
  detail.hidden = false;
  setDrawerAccess();
  $("shade").hidden = false;
  $("closeDetails").focus({ preventScroll: true });
}
$("getOne").onclick = () => download([current]);
$("removeOne").onclick = () => removeFiles([current]);
$("undoEdit").onclick = () => {
  resetEdit();
  $("edit").focus();
};
$("edit").onclick = () => {
  const f = current;
  $("edit").hidden = true;
  $("undoEdit").hidden = false;
  $("displayName").hidden = true;
  $("filename").hidden = false;
  $("filename").value = f.Name;
  if (originalText !== undefined) {
    $("content").hidden = true;
    $("editor").hidden = false;
    $("editor").value = originalText;
    $("editor").scrollTop = $("content").scrollTop;
  }
  editForm.hidden = false;
  $("filename").focus({ preventScroll: true });
  $("filename").setSelectionRange(
    0,
    f.Name.lastIndexOf(".") > 0 ? f.Name.lastIndexOf(".") : f.Name.length,
  );
};
editForm.onsubmit = (e) => {
  e.preventDefault();
  if (saving || loadingEdit) return;
  if (!dirty()) {
    resetEdit();
    return;
  }
  const file = current,
    name = $("filename").value;
  const text =
    !$("editor").hidden && $("editor").value !== originalText
      ? $("editor").value
      : undefined;
  async function save() {
    saving = true;
    for (const el of editForm.elements) el.disabled = true;
    try {
      if (annotationsDirty() && !(await persistAnnotations(annotation))) return;
      await request(
        "change",
        JSON.stringify({
          action: text === undefined ? "rename" : "edit",
          files: [{ Path: file.Path, Version: file.Version }],
          name,
          text,
        }),
      );
      closeDetails(true);
      await refresh();
    } catch (e) {
      dialogError(e);
    } finally {
      saving = false;
      for (const el of editForm.elements) el.disabled = false;
    }
  }
  if (text !== undefined)
    ask(
      "수정 내용을 저장할까요?",
      "저장하면 이전 내용은 복구할 수 없습니다.",
      "저장",
      save,
    );
  else save();
};
const jobs = new Set();
let completed = 0,
  pendingUploads = 0;
function summary() {
  const done = completed;
  $("queue").hidden = !jobs.size;
  $("uploadNotice").hidden = !pendingUploads;
  $("summary").textContent = done + " / " + jobs.size;
  $("clear").disabled = !done;
}
function state(j, status, error = "") {
  if (status === "완료") completed++;
  j.state = status;
  j.row.dataset.state = status;
  j.status.textContent = status;
  j.error.textContent = error;
  j.finished = ["완료", "중지됨", "실패"].includes(status);
  if (j.finished) {
    pendingUploads--;
    j.file = null;
    j.xhr = null;
    j.action.disabled = false;
    j.action.textContent = "지우기";
    if (status === "완료") j.bar.value = 100;
  }
  summary();
}
function dismiss(j) {
  if (j.state === "완료") completed--;
  j.row.remove();
  jobs.delete(j);
  summary();
}
$("clear").onclick = () => {
  for (const j of jobs) if (j.state === "완료") dismiss(j);
};
$("fold").onclick = () => {
  $("jobs").hidden = !$("jobs").hidden;
  $("fold").setAttribute("aria-expanded", String(!$("jobs").hidden));
};
async function stop(j) {
  if (j.finished) {
    dismiss(j);
    return;
  }
  j.canceled = true;
  j.action.disabled = true;
  if (!j.id) return;
  try {
    await request("cancel?id=" + j.id, "");
    j.xhr?.abort();
    if (!j.finished) state(j, "중지됨");
  } catch (e) {
    if (!j.finished && !j.xhr) state(j, "실패", e.message);
    else if (j.xhr && ![409, 410].includes(e.status)) {
      j.xhr.abort();
    }
  }
}
function createJob(file, dest) {
  const name = file.name;
  const j = {
    file,
    dest,
    name,
    row: node("div", "", "job"),
    bar: node("progress", ""),
    status: node("span", ""),
    action: node("button", "중지"),
    error: node("small", ""),
  };
  j.bar.max = 100;
  j.bar.value = 0;
  j.bar.setAttribute("aria-label", name + " 진행률");
  j.action.onclick = () => stop(j);
  const title = node("strong", name);
  title.title = [dest, name].filter(Boolean).join("/");
  j.row.append(title, j.status, j.action, j.bar, j.error);
  $("jobs").append(j.row);
  jobs.add(j);
  pendingUploads++;
  state(j, "대기 중");
  return j;
}
function send(j) {
  return new Promise((resolve, reject) => {
    const xhr = (j.xhr = new XMLHttpRequest());
    xhr.open("POST", "/api/upload?id=" + j.id);
    xhr.setRequestHeader("X-Minicloud", "1");
    state(j, "업로드 중");
    xhr.upload.onprogress = (e) => {
      if (j.finished) return;
      const percent = e.total ? Math.floor((100 * e.loaded) / e.total) : 0;
      j.bar.value = percent;
      j.status.textContent = percent === 100 ? "저장 중" : percent + "%";
    };
    xhr.onload = () =>
      xhr.status === 201 ? resolve() : reject(Error(xhr.responseText));
    xhr.onerror = () => reject(Error("서버 연결을 확인하세요."));
    xhr.onabort = () => reject(Error("전송 중단"));
    xhr.send(j.file);
  });
}
async function enqueue(files, dest) {
  if (!files.length) return;
  const batch = files.map((file) => createJob(file, dest));
  $("jobs").hidden = false;
  $("fold").setAttribute("aria-expanded", "true");
  try {
    const specs = batch.map((j) => ({
      Name: j.name,
      Size: j.file.size,
      Path: j.dest,
    }));
    const ids = await (await request("queue", JSON.stringify(specs))).json();
    batch.forEach((j, i) => {
      j.id = ids[i];
      if (j.canceled) stop(j);
    });
  } catch (e) {
    for (const j of batch) state(j, "실패", e.message);
    return;
  }
  for (const j of batch) {
    if (j.canceled) continue;
    try {
      while (!j.canceled && (await request("turn?id=" + j.id)).status === 202)
        await new Promise((resolve) => setTimeout(resolve, 350));
      if (j.canceled) continue;
      await send(j);
      state(j, "완료");
    } catch (e) {
      if (!j.finished)
        state(j, j.canceled ? "중지됨" : "실패", j.canceled ? "" : e.message);
      if (!j.canceled) request("cancel?id=" + j.id, "").catch(() => {});
    }
  }
}
$("picker").onchange = (e) => {
  enqueue([...e.target.files], path);
  e.target.value = "";
};
const main = document.querySelector("main");
window.addEventListener("dragover", (e) => {
  e.preventDefault();
  if (!dragged.length && !recent && !kind) main.classList.add("dragging");
});
window.addEventListener("dragleave", (e) => {
  if (!e.relatedTarget) main.classList.remove("dragging");
});
window.addEventListener("drop", (e) => {
  e.preventDefault();
  main.classList.remove("dragging");
  if (!recent && !kind && !document.querySelector("dialog[open]"))
    enqueue([...e.dataTransfer.files], path);
});
window.addEventListener("beforeunload", (e) => {
  if (pendingUploads || dirty()) {
    e.preventDefault();
    e.returnValue = true;
  }
});
const events = new EventSource("/api/events");
let updateTimer;
events.onmessage = () => {
  if (updateTimer) return;
  updateTimer = setTimeout(() => {
    updateTimer = null;
    refresh(true);
    if ($("destination").open) folders(dest);
  }, 80);
};
events.onerror = () => {
  $("connection").textContent = "다시 연결 중…";
};
refresh();
