const $ = (id) => document.getElementById(id);
const selected = new Map();
function icon(key) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  const use = document.createElementNS(ns, "use");
  svg.classList.add(key);
  svg.setAttribute("aria-hidden", "true");
  use.setAttribute("href", "/icons.svg#" + key);
  svg.append(use);
  return svg;
}
document
  .querySelectorAll("[data-icon]")
  .forEach((i) => i.replaceWith(icon(i.dataset.icon)));
let path = "",
  recent = false,
  version = 0;
let kind = "",
  activeTag = "",
  sort = "Name",
  direction = 1,
  items = [];
const pinKey = window.minicloudRTC?.room
  ? "minicloud.categoryPins." + window.minicloudRTC.room
  : "minicloud.categoryPins";
function readCategoryPins() {
  try {
    const saved = JSON.parse(localStorage.getItem(pinKey));
    return new Set(
      Array.isArray(saved)
        ? saved.filter((tag) => typeof tag === "string")
        : [],
    );
  } catch {
    return new Set();
  }
}
let categoryPins = readCategoryPins();
let categoryNames;
function saveCategoryPins() {
  try {
    localStorage.setItem(pinKey, JSON.stringify([...categoryPins]));
  } catch {
    // Keep shortcuts available in the current tab if storage is disabled.
  }
}
function showCategoryNav() {
  $("categoryNav").classList.toggle("active", categoryCatalog());
  const nav = $("pinnedCategories");
  const tags = [...categoryPins].filter((tag) => categoryNames?.has(tag));
  if (
    tags.length !== nav.children.length ||
    tags.some((tag, i) => nav.children[i].title !== tag)
  ) {
    nav.replaceChildren(
      ...tags.map((tag) => {
        const button = node("button", "");
        button.append(icon("tag"), node("span", tag));
        button.title = tag;
        button.onclick = () => go("", false, "categories", tag);
        return button;
      }),
    );
  }
  for (const button of nav.children)
    button.classList.toggle(
      "active",
      kind === "categories" && activeTag === button.title,
    );
}
function categoryCatalog() {
  return kind === "categories" && !activeTag;
}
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
let noticeTimer;
function dismissError() {
  clearTimeout(noticeTimer);
  $("notice").hidden = true;
  $("error").textContent = "";
}
$("dismissError").onclick = dismissError;
function fail(e, persistent = false) {
  dismissError();
  $("notice").hidden = false;
  $("error").textContent = e.message;
  if (!persistent) noticeTimer = setTimeout(dismissError, 7000);
}
async function request(url, body, signal) {
  const res = await secure.request("/api/"+url, body, signal);
  if (!res.ok) {
    const message = await res.text();

    const error = Error(message);
    error.status = res.status;
    throw error;
  }
  return res;
}
// Move the existing controls so both layouts share selection, pins and actions.
const mobile = matchMedia("(max-width: 900px)");
const sidebar = document.querySelector("aside");
const brand = sidebar.querySelector(".brand");
const primaryTabs = [$("home"), $("favorites"), $("recent")];
const header = document.querySelector("main header");
const createActions = header.querySelector(".actions");
if (!/Mac|iPhone|iPad/.test(navigator.platform))
  header.querySelector("kbd").textContent = "Ctrl K";
function arrangeNavigation() {
  $("moreMenu").close();
  if (mobile.matches) {
    $("mobileTop").append(brand, createActions);
    $("mobileTabs").prepend(...primaryTabs);
    $("moreMenu").append(sidebar);
  } else {
    $("app").prepend(sidebar);
    sidebar.prepend(brand);
    sidebar.querySelector("nav").prepend(...primaryTabs);
    header.append(createActions);
    leaveMobile();
  }
}
arrangeNavigation();
mobile.addEventListener("change", arrangeNavigation);
$("more").onclick = () => $("moreMenu").showModal();
$("moreMenu").onclick = (event) => {
  if (event.target === $("moreMenu") && event.clientY < event.target.getBoundingClientRect().top)
    $("moreMenu").close();
};
$("clearSelection").onclick = () => {
  selected.clear();
  render();
};
function go(p, r = false, k = "", tag = "", state) {
  if (!detail.hidden && !closeDetails()) return;
  $("moreMenu").close();
  window.scrollTo(0, 0);
  clearTimeout(timer);
  timer = null;
  selected.clear();
  items = [];
  $("list").replaceChildren();
  kind = k;
  activeTag = tag;
  syncSelection();
  const trash = kind === "trash";
  const catalog = categoryCatalog();
  $("app").classList.toggle("category-catalog", catalog);
  $("renameCategory").hidden = $("deleteCategories").hidden = !catalog;
  $("unlinkCategory").hidden = kind !== "categories" || !activeTag;
  document.querySelector('.heading [data-sort="Name"]').textContent =
    categoryCatalog() ? "카테고리" : "이름";
  for (const id of ["download", "copy", "delete", "new", "upload"])
    $(id).hidden = trash || catalog;
  for (const id of ["restore", "purge"]) $(id).hidden = !trash;
  $("trash").classList.toggle("active", trash);
  showCategoryNav();
  const date = document.querySelector(".heading .date");
  date.dataset.sort = trash ? "Deleted" : "Modified";
  date.textContent = trash ? "삭제일" : "수정일";
  sort = trash ? "Deleted" : r ? "Modified" : "Name";
  direction = r || trash ? -1 : 1;
  path = p;
  recent = r;
  leaveMobile();
  resetSearch(state);
  refresh();
}
$("trash").onclick = () => go("", false, "trash");
$("categoryNav").onclick = () => go("", false, "categories");
window.addEventListener("storage", (e) => {
  if (e.key !== pinKey) return;
  categoryPins = readCategoryPins();
  showCategoryNav();
  if (categoryCatalog()) render();
  else if (categoryPins.size) refresh(true);
});
$("home").onclick = () => go("");
$("recent").onclick = () => go("", true);
$("refresh").onclick = () => refresh();
for (const b of document.querySelectorAll("[data-kind]"))
  b.onclick = () => go("", false, b.dataset.kind);
for (const b of document.querySelectorAll("[data-sort]"))
  b.onclick = () => {
    direction = sort === b.dataset.sort ? -direction : 1;
    sort = b.dataset.sort;
    if (paged) {
      page = 0;
      refresh();
    } else render();
  };
function setView(view) {
  $("app").classList.toggle("grid", view === "tiles");
  for (const key of ["tiles", "rows"])
    $(key).setAttribute("aria-pressed", key === view);
}
try {
  if (localStorage.getItem("minicloud.view") === "tiles") setView("tiles");
} catch {
  // Keep the default layout when this browser blocks site storage.
}
for (const id of ["tiles", "rows"])
  $(id).onclick = () => {
    setView(id);
    try {
      localStorage.setItem("minicloud.view", id);
    } catch {
      // Switching views still works for this tab.
    }
  };
document.addEventListener("keydown", (e) => {
  if (
    ((e.key === "/" && !e.metaKey && !e.ctrlKey) ||
      (e.key.toLowerCase() === "k" && (e.metaKey || e.ctrlKey))) &&
    !document.querySelector("dialog[open]") &&
    !e.target.matches("input,textarea") &&
    detail.hidden
  ) {
    e.preventDefault();
    $("search").focus();
    $("search").select();
  }
});
let timer;
$("search").oninput = (e) => {
  if (!e.isComposing) scheduleSearch();
};
$("search").oncompositionend = scheduleSearch;
function scheduleSearch() {
  controller?.abort();
  page = 0;
  if (kind !== "trash" && kind !== "categories") {
    sort = $("search").value.trim() ? "Rank" : recent ? "Modified" : "Name";
    direction = sort === "Name" ? 1 : -1;
  }
  version++;
  clearTimeout(timer);
  timer = setTimeout(() => {
    timer = null;
    refresh();
  }, 180);
}
function node(tag, value, cls = "") {
  const n = document.createElement(tag);
  n.className = cls;
  n.textContent = value;
  return n;
}
function bread() {
  $("home").classList.toggle("active", !recent && !kind);
  $("recent").classList.toggle("active", recent);
  $("favorites").classList.toggle("active", kind === "favorites");
  const moreActive = !!kind && kind !== "favorites";
  $("more").classList.toggle("active", moreActive);
  for (const tab of [...primaryTabs, $("more")]) {
    if (tab.classList.contains("active")) tab.setAttribute("aria-current", "page");
    else tab.removeAttribute("aria-current");
  }
  let title =
    kind === "favorites"
      ? "즐겨찾기"
      : kind === "trash"
        ? "휴지통"
        : kind === "categories"
          ? "카테고리"
          : "";
  for (const b of document.querySelectorAll("[data-kind]")) {
    b.classList.toggle("active", kind === b.dataset.kind);
    if (kind === b.dataset.kind) title = b.textContent;
  }
  $("new").disabled = !!(recent || kind);
  $("upload").disabled = !!(recent || kind);
  $("search").placeholder =
    kind === "categories"
      ? categoryCatalog()
        ? "카테고리 이름 검색"
        : "카테고리에서 파일명 검색"
      : kind
        ? title + " 검색"
        : recent
          ? "전체 파일 검색"
          : "전체 파일 및 폴더 검색";
  $("search").setAttribute(
    "aria-label",
    categoryCatalog() ? "카테고리 이름 검색" : "파일명 검색",
  );
  const parts =
    kind === "categories"
      ? [title, activeTag || "전체"]
      : kind
        ? [title]
        : recent
          ? ["최근 파일"]
          : ["내 파일", ...(path ? path.split("/") : [])];
  const bar = $("crumbs");
  bar.replaceChildren();
  parts.forEach((name, i) => {
    if (i) bar.append(icon("right"));
    if (i === parts.length - 1) bar.append(node("span", name));
    else {
      const b = node("button", name);
      b.onclick = () =>
        kind === "categories"
          ? go("", false, "categories")
          : go(parts.slice(1, i + 1).join("/"));
      bar.append(b);
    }
    if (!recent && !kind) {
      dropFolders.set(bar.lastElementChild, {
        Name: name,
        Path: parts.slice(1, i + 1).join("/"),
      });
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
// The same silhouettes identify files in the list, grid, inspector and drag preview.
function fileGlyph(file) {
  if (file.Dir) return icon("folder-open");
  const ext = file.Name.match(/\.([^.]+)$/)?.[1].toLowerCase();
  const types = {
    pdf: "pdf", xls: "xls", xlsx: "xls", csv: "xls", numbers: "xls",
    ppt: "ppt", pptx: "ppt", key: "ppt",
    zip: "archive", gz: "archive", tar: "archive", rar: "archive", "7z": "archive",
    html: "code", js: "code", css: "code", json: "code",
  };
  const kind = category(file.Name);
  const type = Object.hasOwn(types, ext) ? types[ext] : kind === "document" ? "text" : kind;
  return icon(type ? "file-" + type : "other");
}
// A range is local to the currently rendered page and sort order.
let rangeAnchor;
function selectionBox(item, row, label) {
  const check = node("input", "");
  check.type = "checkbox";
  check.setAttribute("aria-label", label);
  check.checked = selected.has(item.Path);
  row.classList.toggle("selected", check.checked);
  check.onclick = (event) => {
    const end = items.indexOf(item);
    const start = event.shiftKey && rangeAnchor !== undefined ? rangeAnchor : end;
    for (let i = Math.min(start, end); i <= Math.max(start, end); i++) {
      const f = items[i];
      const target = $("list").children[i];
      if (check.checked) selected.set(f.Path, f);
      else selected.delete(f.Path);
      target.querySelector("input").checked = check.checked;
      target.classList.toggle("selected", check.checked);
    }
    rangeAnchor = end;
    syncSelection();
  };
  return check;
}
function row(f, details) {
  const div = node("div", "", "row");
  const link = node("button", "", "item");
  const trashedCategoryFile = kind === "categories" && !!f.Deleted;
  const name = node("span", trashedCategoryFile ? "" : f.Name);
  if (trashedCategoryFile) {
    name.append(node("s", f.Name));
    div.classList.add("category-trashed");
    link.disabled = true;
  }
  if (renderedQuery && !trashedCategoryFile) markMatches(name);
  if (details)
    name.append(
      node(
        "small",
        [
          trashedCategoryFile ? "휴지통 · 내 파일" : "내 파일",
          ...f.Path.split("/").slice(0, -1),
        ].join(" / "),
      ),
    );
  if (details && renderedQuery) markMatches(name.querySelector("small"));
  link.title = f.Deleted ? f.Path : f.Name;
  if (f.EncryptionWarning) {
    const warning = node("span", "", "encryption-warning");
    warning.title =
      "이 파일은 호스트에 암호화되지 않은 상태로 저장되어 있습니다.";
    warning.setAttribute("role", "img");
    warning.setAttribute("aria-label", warning.title);
    warning.append(icon("warning"));
    link.append(warning);
  }
  link.append(fileGlyph(f), name);
  const timestamp = dateLabel(kind === "trash" ? f.Deleted : f.Modified);
  name.dataset.meta = timestamp.slice(0, 10) + (f.Dir ? "" : " · " + size(f.Size));
  div.append(
    link,
    node("span", timestamp, "date"),
    node("span", f.Dir ? "—" : size(f.Size), "size"),
  );
  if (!f.Deleted) rowTools(div, f, details);
  if (f.Deleted) {
    link.onclick = () => check.click();
  } else if (f.Dir) {
    link.onclick = () => visitFolder(f.Path);
    dropFolders.set(div, f);
  } else {
    link.onclick = () => showDetails(f, link);
    div.classList.toggle("inspected", current?.Path === f.Path);
  }
  const check = selectionBox(f, div, f.Name + " 선택");
  div.prepend(check);
  div.onclick = (event) => {
    if (event.target === div || event.target.matches(".date, .size")) link.click();
  };
  if (f.Deleted) return div;
  div.classList.add("movable");
  div.onpointerdown = (event) => {
    if (!event.isPrimary || event.button !== 0 || event.pointerType === "touch") return;
    if (event.target.closest("input, .rowTools")) return;
    movePointer = {
      id: event.pointerId, x: event.clientX, y: event.clientY, row: div, file: f,
    };
  };
  return div;
}
function categoryRow(item) {
  const { Name, Count } = item;
  const row = node("div", "", "row category-row");
  const check = selectionBox(item, row, Name + " 카테고리 선택");
  const pin = node("button", "", "category-pin");
  pin.append(icon("pin"));
  const renderPin = () => {
    const pinned = categoryPins.has(Name);
    pin.setAttribute("aria-pressed", String(pinned));
    pin.setAttribute("aria-label", Name + (pinned ? " 고정 해제" : " 고정"));
    pin.title = pinned ? "내비게이션에서 고정 해제" : "내비게이션에 고정";
  };
  renderPin();
  pin.onclick = () => {
    if (categoryPins.has(Name)) categoryPins.delete(Name);
    else categoryPins.add(Name);
    saveCategoryPins();
    renderPin();
    showCategoryNav();
  };
  const open = node("button", "", "item");
  open.append(icon("tag"), node("span", Name));
  open.onclick = () => go("", false, "categories", Name);
  row.append(
    check,
    pin,
    open,
    node("span", Count + "개 파일", "category-count"),
  );
  return row;
}
const dropFolders = new WeakMap();
const preview = $("dragPreview");
let dragged = [];
let targetRow = null;
let openFolderTimer;
const hoverDelay = 2000;

// Internal moves use pointer capture. Native drag images are drawn outside
// the page by some browsers, even when setDragImage uses a blank canvas.
const fileList = $("list");
let movePointer = null;
let scrollFrame = 0;
fileList.ondragstart = (event) => event.preventDefault();

function beginMove() {
  const { file, row, id } = movePointer;
  dismissError();
  dragged = selected.has(file.Path) ? [...selected.values()] : [file];
  if (dragged.some((item) => item.Deleted)) {
    endMove();
    return fail(Error("휴지통에 있는 파일은 복원한 뒤 옮길 수 있습니다."));
  }
  fileList.setPointerCapture(id);
  fileList.classList.add("movingFiles");
  $("dragIcon").replaceChildren(fileGlyph(file));
  $("dragName").textContent = file.Name;
  $("dragCount").hidden = dragged.length === 1;
  $("dragCount").textContent = dragged.length;
  $("dragHint").textContent = "폴더에 놓아 이동";
  if (selected.has(file.Path)) {
    for (const row of $("list").querySelectorAll(".selected"))
      row.classList.add("moving");
  } else row.classList.add("moving");
}

function folderAt(x, y) {
  const hit = document.elementFromPoint(x, y);
  const current = $("crumbs").lastElementChild;
  // Opening a folder can put a different row under a stationary pointer.
  // Keep the opened folder as the destination until the user moves away.
  const anchor = movePointer.anchor;
  if (anchor && Math.hypot(x - anchor.x, y - anchor.y) < 6) return current;
  movePointer.anchor = null;
  const target = hit?.closest("#crumbs > *, #list .row");
  if (dropFolders.has(target) && (target !== current || movePointer.navigated))
    return target;
  if (movePointer.navigated && hit?.closest("#list, .heading, #crumbs"))
    return current;
  return null;
}

function openDragFolder(target, folder) {
  if (!movePointer || !target.isConnected || target !== targetRow) return;
  const { x, y } = movePointer;
  if (folderAt(x, y) !== target) return;
  highlightFolder(null);
  movePointer.navigated = true;
  movePointer.anchor = { x, y };
  visitFolder(folder.Path);
  highlightFolder($("crumbs").lastElementChild);
}

function trackMove() {
  scrollFrame = 0;
  const { x, y } = movePointer;
  const edge = 48;
  const dy = y < edge ? y - edge : Math.max(0, y - innerHeight + edge);
  if (dy && x >= 0 && x < innerWidth && y >= 0 && y < innerHeight) {
    const before = scrollY;
    window.scrollBy(0, Math.sign(dy) * Math.ceil(Math.abs(dy) / 4));
    if (scrollY !== before) scrollFrame = requestAnimationFrame(trackMove);
  }
  highlightFolder(folderAt(x, y));
  positionPreview(x, y);
}

window.addEventListener("pointermove", (event) => {
  if (event.pointerId !== movePointer?.id) return;
  if (!(event.buttons & 1)) return endMove();
  const { x, y } = movePointer;
  if (!dragged.length) {
    if (Math.hypot(event.clientX - x, event.clientY - y) < 5) return;
    beginMove();
    if (!movePointer) return;
  }
  movePointer.x = event.clientX;
  movePointer.y = event.clientY;
  if (!scrollFrame) scrollFrame = requestAnimationFrame(trackMove);
});
window.addEventListener("pointerup", (event) => {
  if (event.pointerId !== movePointer?.id) return;
  if (!dragged.length) {
    movePointer = null;
    return;
  }
  const row = folderAt(event.clientX, event.clientY);
  dropMove(dropFolders.get(row)).catch(fail);
});
function cancelPointer(event) {
  if (event.pointerId === movePointer?.id) endMove();
}
window.addEventListener("pointercancel", cancelPointer);
fileList.addEventListener("lostpointercapture", cancelPointer);
window.addEventListener("blur", () => {
  if (movePointer) endMove();
});
window.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && movePointer) {
    event.stopPropagation();
    endMove();
  }
}, true);

function positionPreview(clientX, clientY) {
  preview.hidden = false;
  const x = Math.max(
    6,
    Math.min(clientX + 16, innerWidth - preview.offsetWidth - 6),
  );
  const y = clientY + preview.offsetHeight + 20 > innerHeight
    ? clientY - preview.offsetHeight - 12
    : clientY + 14;
  preview.style.transform = `translate3d(${x}px, ${Math.max(0, y)}px, 0)`;
}

function highlightFolder(row) {
  if (row === targetRow) return;
  clearTimeout(openFolderTimer);
  targetRow?.classList.remove("target", "blocked", "opening");
  targetRow = row;
  const folder = dropFolders.get(row);
  const blocked = folder && insideSelection(dragged, folder.Path);
  preview.classList.toggle("blocked", !!blocked);
  $("dragHint").textContent = !folder
    ? "폴더에 놓아 이동"
    : blocked
      ? "자기 자신이나 하위 폴더로 이동할 수 없습니다"
      : "→ " + folder.Name + " 폴더로 이동";
  if (!folder) return;
  row.classList.add(blocked ? "blocked" : "target");
  if (!blocked && row !== $("crumbs").lastElementChild) {
    row.classList.add("opening");
    openFolderTimer = setTimeout(() => openDragFolder(row, folder), hoverDelay);
  }
}

function endMove() {
  cancelAnimationFrame(scrollFrame);
  scrollFrame = 0;
  const id = movePointer?.id;
  movePointer = null;
  if (id !== undefined && fileList.hasPointerCapture(id))
    fileList.releasePointerCapture(id);
  fileList.classList.remove("movingFiles");
  dragged = [];
  highlightFolder(null);
  preview.hidden = true;
  for (const row of $("list").querySelectorAll(".moving"))
    row.classList.remove("moving");
}

async function dropMove(folder) {
  const files = dragged;
  endMove();
  if (!folder) return;
  if (files.every((file) => file.Path.split("/").slice(0, -1).join("/") === folder.Path))
    return;
  await change("move", files, folder.Path);
  const destination = [...$("list").children].find(
    (row) => dropFolders.get(row)?.Path === folder.Path,
  );
  destination?.classList.add("received");
}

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
function emptyState() {
  const empty = node("div", "", "empty");
  const searching = renderedQuery || (paged && hasFilters());
  const [glyph, title, hint] = searching
    ? ["search", "검색 결과가 없습니다", "검색어나 필터를 바꿔 보세요."]
    : kind === "trash"
      ? ["trash", "휴지통이 비어 있습니다", "삭제한 항목은 여기에 보관됩니다."]
      : kind === "favorites"
        ? ["star", "즐겨찾기가 비어 있습니다", "자주 쓰는 파일이나 폴더에 별표를 눌러 보세요."]
        : categoryCatalog()
          ? ["tag", "등록된 카테고리가 없습니다", "파일 상세에서 수정을 눌러 카테고리를 추가하세요."]
          : recent || kind
            ? [kind === "document" ? "file" : kind === "categories" ? "tag" : kind || "clock",
               "표시할 파일이 없습니다", "내 파일에서 파일을 업로드하세요."]
            : ["folder-open", "폴더가 비어 있습니다", "파일을 여기로 끌어 놓거나 기기에서 선택하세요."];
  empty.append(icon(glyph), node("strong", title), node("p", hint));
  if (browsing && !searching && !recent && !kind) {
    const choose = node("button", "파일 선택");
    choose.onclick = () => $("upload").click();
    empty.append(choose);
  } else if (searching && paged && (kind || recent || hasFilters())) {
    const reset = node("button", "전체 파일에서 다시 검색");
    reset.onclick = () => {
      const query = $("search").value;
      go("");
      $("search").value = query;
      scheduleSearch();
      $("search").focus();
    };
    empty.append(reset);
  }
  return empty;
}
function render() {
  const q = renderedQuery;
  rangeAnchor = undefined;
  if ($("itemActions").open) $("itemActions").close();
  if (movePointer && !movePointer.navigated) endMove();
  $("list").replaceChildren();
  for (const b of document.querySelectorAll("[data-sort]")) {
    if (b.dataset.sort === sort) {
      b.dataset.order = direction > 0 ? "asc" : "desc";
      b.title = direction > 0 ? "오름차순 정렬됨" : "내림차순 정렬됨";
    } else {
      delete b.dataset.order;
      b.removeAttribute("title");
    }
  }
  if (!paged || (browsing && total <= 50))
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
  $("count").textContent =
    (q ? "검색 결과 " : "") + (paged ? total : items.length) + "개";
  if (!items.length) $("list").append(emptyState());
  for (const f of items)
    $("list").append(
      categoryCatalog()
        ? categoryRow(f)
        : row(f, !browsing && (paged || q || recent || kind)),
    );
  updatePager();
}
let storageVersion = 0;
async function refreshStorage() {
  const v = ++storageVersion;
  try {
    const response = await request("storage");
    const { Total, Free } = await response.json();
    if (v !== storageVersion) return;
    loadStars(response.headers.get("X-Storage-ID"));
    const remaining = (Free / Total) * 100;
    $("used").textContent = size(Total - Free);
    $("total").textContent = " / " + size(Total) + " 사용";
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
  if (secure.connected() && !document.hidden) refreshStorage();
}, 15000);
function setConnection(message, online = false) {
  if ($("connection").textContent !== message) $("connection").textContent = message;
  $("connection").classList.toggle("online", online);
}
let renderedQuery = "";
async function refresh(live = false) {
  if (live && timer) return;
  clearTimeout(timer);
  timer = null;
  controller?.abort();
  controller = new AbortController();
  const v = ++version,
    q = $("search").value.trim();
  if (!live) {
    dismissError();
    $("count").textContent = "불러오는 중…";
    bread();
  }
  try {
    const options = searchOptions(q);
    $("new").disabled = $("upload").disabled = !!(
      (options && !options.has("browse")) ||
      recent ||
      kind
    );
    const tagged = kind === "categories";
    const catalog = categoryCatalog();
    if (!tagged && categoryPins.size && (live || !categoryNames)) {
      request("categories?summary=1")
        .then((response) => response.json())
        .then(({ Categories }) => {
          if (v === version) updateCategoryNav(Categories);
        })
        .catch(() => {});
    }
    const data = await (
      options
        ? await request(
            "search?" + options,
            kind === "favorites" ? JSON.stringify([...favorites]) : undefined,
            controller.signal,
          )
        : await request(
            (tagged ? "categories?" : kind === "trash" ? "trash?" : "files?") +
              new URLSearchParams({
                path,
                q,
                tag: activeTag,
                summary: catalog ? "1" : "0",
                recursive: recent || kind ? "1" : "0",
              }),
            undefined,
            controller.signal,
          )
    ).json();
    if (v !== version) return;
    if (tagged) {
      updateCategoryNav(data.Categories);
      if (activeTag && !categoryNames.has(activeTag) && detail.hidden)
        return go("", false, "categories");
    }
    const previousTotal = total;
    browsing = !!options?.has("browse");
    paged = !!options;
    page = data.Page ?? 0;
    total = data.Total ?? 0;
    const files = tagged || paged ? data.Files : data;
    setConnection(window.minicloudRTC ? "WebRTC 연결됨" : "호스트 연결됨", true);
    renderedQuery = q;
    const next = catalog
      ? data.Categories.filter(({ Name }) =>
          Name.normalize("NFC")
            .toLowerCase()
            .includes(q.normalize("NFC").toLowerCase()),
        ).map((item) => ({
          ...item,
          Dir: false,
          Path: item.Name,
          Version: String(item.Count),
        }))
      : files;
    if (
      live &&
      previousTotal === total &&
      $("count").textContent !== "불러오는 중…" &&
      $("list").childElementCount &&
      items.length === next.length
    ) {
      const previous = new Map(items.map((f) => [f.Path, f]));
      if (
        next.every(
          (f, i) =>
            (!paged || items[i].Path === f.Path) &&
            previous.get(f.Path)?.Version === f.Version &&
            previous.get(f.Path)?.Deleted === f.Deleted,
        )
      )
        return;
    }
    items = next;
    render();
  } catch (e) {
    if (v === version) {
      $("count").textContent = "";
      fail(e, true);
      $("pager").hidden = true;
      items = [];
      selected.clear();
      syncSelection();
      $("list").replaceChildren();
      setConnection("연결 확인 필요");
    }
  }
}
function updateCategoryNav(categories) {
  categoryNames = new Set(categories.map(({ Name }) => Name));
  const validPins = new Set([...categoryPins].filter((tag) => categoryNames.has(tag)));
  if (validPins.size !== categoryPins.size) {
    categoryPins = validPins;
    saveCategoryPins();
  }
  showCategoryNav();
}
const dialog = $("folderDialog");
const createButton = $("create").querySelector(".primary");
let folderSession = 0;
$("new").onclick = () => {
  folderSession++;
  createButton.disabled = $("name").readOnly = false;
  $("name").value = "";
  $("folderError").textContent = "";
  dialog.showModal();
  $("name").focus();
};
$("name").oninput = () => $("folderError").textContent = "";
$("cancel").onclick = () => dialog.close();
$("create").onsubmit = async (e) => {
  e.preventDefault();
  if (createButton.disabled) return;
  const session = folderSession;
  createButton.disabled = $("name").readOnly = true;
  try {
    await request(
      "folder?" + new URLSearchParams({ path, name: $("name").value }),
      "",
    );
    if (dialog.open && session === folderSession) {
      dialog.close();
      go(path);
    }
  } catch (e) {
    if (!dialog.open || session !== folderSession) return fail(e);
    $("folderError").textContent = e.message;
    $("name").select();
  } finally {
    if (session === folderSession)
      createButton.disabled = $("name").readOnly = false;
  }
};
$("upload").onclick = () => $("picker").click();
function syncSelection() {
  const n = selected.size,
    total = items.length;
  $("app").classList.toggle("selecting", n > 0);
  $("all").checked = n > 0 && n === total;
  $("all").indeterminate = n > 0 && n < total;
  $("all").disabled = !total;
  $("selection").textContent = n ? n + "개 선택" : "";
  const hasTrashedFile = kind === "categories" && [...selected.values()].some((file) => file.Deleted);
  for (const id of ["download", "copy", "delete"])
    $(id).disabled = !n || hasTrashedFile;
  for (const id of ["restore", "purge", "unlinkCategory"]) $(id).disabled = !n;
  $("renameCategory").disabled = n !== 1 || categoryUpdatePending;
  $("deleteCategories").disabled = !n || categoryUpdatePending;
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
  const target = (single ? "download" : "archive") + "?" + q;
  if (secure.save("/api/" + target, single ? files[0].Name : "minicloud.zip")) return;
  const link = node("a", "");
  link.href = secure.url(target);
  link.click();
}
$("download").onclick = () => download([...selected.values()]);
async function change(action, files, dest = "", name = "") {
  if (action !== "restore" && action !== "purge") files = selectedRoots(files);
  if (insideSelection(files, dest))
    throw Error("자기 자신이나 하위 폴더에는 복사하거나 이동할 수 없습니다.");
  const inspected = current;
  const affectsPreview = (action === "move" || action === "delete") && current &&
    (files.some((f) => f.Path === current.Path) || insideSelection(files, current.Path));
  if (affectsPreview && (dirty() || saving))
    throw Error("파일을 먼저 저장하거나 수정을 취소하세요.");
  if (affectsPreview) detail.inert = true;
  try {
    await request(
      "change",
      JSON.stringify({
        action,
        files: files.map(({ Path, Version }) => ({ Path, Version })),
        dest,
        name,
      }),
    );
    if (affectsPreview && current === inspected) closeDetails();
  } finally {
    if (affectsPreview) detail.inert = false;
  }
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
let categoryUpdatePending = false;
let categoryToRename;
const renameCategoryDialog = $("renameCategoryDialog");
$("renameCategory").onclick = () => {
  if (!categoryCatalog() || selected.size !== 1 || categoryUpdatePending) return;
  categoryToRename = selected.values().next().value.Name;
  $("newCategoryName").value = categoryToRename;
  $("categoryRenameError").textContent = "";
  renameCategoryDialog.showModal();
  $("newCategoryName").select();
};
$("renameCategoryForm").onsubmit = async (event) => {
  event.preventDefault();
  if (categoryUpdatePending) return;
  const input = $("newCategoryName");
  const error = $("categoryRenameError");
  const name = input.value.trim();
  if (!name || [...name].length > 40 || /[,，\p{Cc}]/u.test(name)) {
    error.textContent = "쉼표 없이 카테고리 이름을 1~40자로 입력하세요.";
    return;
  }
  const oldName = categoryToRename;
  if (name === oldName) {
    renameCategoryDialog.close();
    return;
  }
  const pinsBeforeRename = [...categoryPins];
  categoryUpdatePending = input.disabled = $("saveCategoryName").disabled = true;
  syncSelection();
  try {
    await request("categories/manage", JSON.stringify({ tags: [oldName], name }));
    if (pinsBeforeRename.includes(oldName)) {
      categoryPins = new Set(pinsBeforeRename
        .filter((tag) => tag === oldName || categoryPins.has(tag))
        .map((tag) => tag === oldName ? name : tag)
        .concat([...categoryPins].filter((tag) => tag !== oldName)));
      saveCategoryPins();
    }
    renameCategoryDialog.close();
    selected.clear();
    await refresh();
  } catch (e) {
    error.textContent = e.message;
    if (!renameCategoryDialog.open) fail(e);
  } finally {
    categoryUpdatePending = input.disabled = $("saveCategoryName").disabled = false;
    syncSelection();
  }
};
$("deleteCategories").onclick = () => {
  const tags = [...selected.values()].map(({ Name }) => Name);
  if (!categoryCatalog() || !tags.length || categoryUpdatePending) return;
  ask(
    "선택한 카테고리를 삭제할까요?",
    `카테고리 ${tags.length}개를 모든 관련 파일에서 해제합니다. 파일과 메모는 유지됩니다.`,
    "카테고리 삭제",
    async () => {
      categoryUpdatePending = true;
      syncSelection();
      try {
        await request("categories/manage", JSON.stringify({ tags }));
        if (categoryCatalog()) selected.clear();
        await refresh();
      } catch (e) {
        await refresh();
        fail(e);
      } finally {
        categoryUpdatePending = false;
        syncSelection();
      }
    },
  );
};
$("unlinkCategory").onclick = () => {
  const tag = activeTag;
  const files = [...selected.values()].map(({ Path, Version }) => ({ Path, Version }));
  if (!tag || !files.length || (!detail.hidden && !closeDetails())) return;
  ask(
    "카테고리를 해제할까요?",
    `선택한 ${files.length}개 파일에서 ‘${tag}’ 카테고리만 해제합니다.`,
    "카테고리 해제",
    async () => {
      $("unlinkCategory").disabled = true;
      try {
        await request("categories/unlink", JSON.stringify({ tag, files }));
        if (kind === "categories" && activeTag === tag) selected.clear();
        await refresh();
      } catch (e) {
        await refresh();
        fail(e);
      }
    },
  );
};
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
      } catch (e) {
        dialogError(e);
      }
    },
  );
}
function dialogError(e) {
  const out =
    document.querySelector("dialog[open] output") ||
    (!detail.hidden && detail.querySelector("output"));
  if (out) out.textContent = e.message;
  else fail(e);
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

// Single-item actions never substitute a different item into the bulk selection.
const actionDialog = $("itemActions");
function openItemActions(button, file, openParent) {
  const link = button.closest(".row").querySelector(".item");
  $("actionName").textContent = file.Name;
  $("itemOpen").replaceChildren(
    icon(file.Dir ? "folder" : "file"), file.Dir ? "폴더 열기" : "파일 상세",
  );
  $("itemParent").hidden = !openParent;
  const actions = {
    itemOpen: () => link.click(),
    itemParent: openParent,
    itemDownload: () => download([file]),
    itemCopy: () => openDestination([file]),
    itemMove: () => openDestination([file], true),
    itemDelete: () => removeFiles([file]),
  };
  for (const [id, run] of Object.entries(actions))
    $(id).onclick = () => {
      actionDialog.close();
      run?.();
    };
  button.focus({ preventScroll: true });
  actionDialog.showModal();
  if (mobile.matches) return;
  const { right, top, bottom } = button.getBoundingClientRect();
  const { width, height } = actionDialog.getBoundingClientRect();
  actionDialog.style.left = Math.max(8, right - width) + "px";
  actionDialog.style.top = Math.max(8, Math.min(
    bottom + height + 12 < innerHeight ? bottom + 4 : top - height - 4,
    innerHeight - height - 8,
  )) + "px";
}
actionDialog.onclick = (event) => {
  if (event.target !== actionDialog) return;
  const rect = actionDialog.getBoundingClientRect();
  if (event.clientX < rect.left || event.clientX > rect.right ||
      event.clientY < rect.top || event.clientY > rect.bottom)
    actionDialog.close();
};
window.addEventListener("resize", () => actionDialog.close());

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
      await request("files?" + new URLSearchParams({ path: p,folders:"1" }))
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
function openDestination(files, move = false) {
  chosen = selectedRoots(files);
  $("move").checked = move;
  $("move").onchange();
  $("destination").querySelector("output").textContent = "";
  $("destination").showModal();
  folders(path);
}
$("copy").onclick = () => openDestination([...selected.values()]);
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
  annotationStatus = $("annotationStatus");
let annotation, tagInputTimer;
function annotationsDirty() {
  return (
    annotation?.saved &&
    (memo.value !== annotation.saved.memo ||
      annotation.tags.length !== annotation.saved.tags.length ||
      annotation.tags.some((tag, i) => tag !== annotation.saved.tags[i]))
  );
}
function renderAnnotations() {
  const editing = !editForm.hidden && !!annotation?.saved;
  const tags = (editing ? annotation.tags : annotation?.saved?.tags) ?? [];
  const text = annotation?.saved?.memo ?? "";
  $("categoryField").hidden = !editing && !tags.length;
  $("memoField").hidden = !editing && !text;
  tagInput.hidden = memo.hidden = !editing;
  $("memoDisplay").hidden = editing;
  $("memoDisplay").textContent = text;
  $("tagList").replaceChildren(
    ...tags.map((tag) => {
      const chip = node("li", "");
      chip.append(node("span", tag));
      if (editing) {
        const remove = node("button", "×");
        remove.type = "button";
        remove.setAttribute("aria-label", `${tag} 카테고리 삭제`);
        remove.onclick = () => {
          annotation.tags = annotation.tags.filter((value) => value !== tag);
          annotationStatus.textContent = "";
          renderAnnotations();
          tagInput.focus();
        };
        chip.append(remove);
      }
      return chip;
    }),
  );
}
async function openAnnotations(file) {
  const url = "annotations?" + new URLSearchParams({ path: file.Path, v: file.Version });
  const state = (annotation = { url });
  tagInput.value = memo.value = "";
  renderAnnotations();
  annotationStatus.textContent = "불러오는 중…";
  try {
    const saved = await (await request(url)).json();
    if (annotation !== state) return;
    memo.value = saved.memo;
    state.saved = { ...saved, memo: memo.value };
    state.tags = saved.tags;
    renderAnnotations();
    annotationStatus.textContent = "";
  } catch (e) {
    if (annotation === state) annotationStatus.textContent = e.message;
  }
}
async function saveAnnotations() {
  const state = annotation;
  const next = { memo: memo.value, tags: state.tags, revision: state.saved.revision };
  const saved = await (await request(state.url, JSON.stringify(next))).json();
  state.saved = { ...saved, memo: next.memo };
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
    renderAnnotations();
  }
  annotationStatus.textContent = "";
  return true;
}
function splitTags(finalize = false) {
  const parts = tagInput.value.split(/[,，]/);
  const rest = finalize ? "" : parts.pop();
  if (!parts.length) return true;
  if (!addTags(parts)) return false;
  tagInput.value = rest;
  return true;
}
function settleTagInput() {
  clearTimeout(tagInputTimer);
  tagInputTimer = setTimeout(() => {
    if (!tagInput.hidden && !saving) splitTags();
  }, 0);
}
// The comma can arrive as composing input or after compositionend.
tagInput.oninput = (e) => {
  if (e.isComposing) settleTagInput();
  else splitTags();
};
tagInput.oncompositionend = settleTagInput;
tagInput.onkeydown = (e) => {
  if (e.key !== "Enter" || e.isComposing || e.keyCode === 229) return;
  e.preventDefault();
  splitTags(true);
};
window.addEventListener("beforeunload", (e) => {
  if (!dirty()) return;
  e.preventDefault();
  e.returnValue = true;
});
let current,
  opener,
  originalText,
  loadingEdit = false,
  saving = false;
const encryptionToggle = $("fileEncryptionToggle");
function renderEncryption() {
  const encrypted = current?.Encrypted;
  $("encryptionState").textContent = typeof encrypted !== "boolean"
    ? "확인 불가"
    : encrypted ? "켜짐" : "꺼짐";
  encryptionToggle.disabled = typeof encrypted !== "boolean" || saving || !editForm.hidden;
  encryptionToggle.setAttribute("aria-checked", String(encrypted === true));
}
function dirty() {
  return (
    !editForm.hidden &&
    ($("filename").value !== current.Name ||
      (!$("editor").hidden && $("editor").value !== originalText) ||
      annotationsDirty() ||
      tagInput.value.trim() !== "")
  );
}
function resetEdit() {
  editForm.hidden = true;
  $("edit").hidden = false;
  $("displayName").hidden = false;
  $("filename").hidden = true;
  $("content").hidden = false;
  $("editor").hidden = true;
  $("editor").value = "";
  clearTimeout(tagInputTimer);
  tagInput.value = "";
  if (annotation?.saved) annotationStatus.textContent = "";
  renderAnnotations();
  renderEncryption();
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
const compact = window.matchMedia("(max-width:679px), (min-width:901px) and (max-width:1239px)");
function setDrawerAccess() {
  const covered = compact.matches && !detail.hidden;
  $("app").inert = covered;
  $("queue").inert = covered;
}
compact.addEventListener("change", setDrawerAccess);
function clearDetailContent(force = false) {
  if (saving && !force) return false;
  if (
    !force &&
    dirty() &&
    !window.confirm("저장하지 않은 수정 내용을 버릴까요?")
  )
    return false;
  resetEdit();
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
$("closeDetails").onclick = $("shade").onclick = () => closeDetails();
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || e.isComposing || document.querySelector("dialog[open]")) return;
  if (!detail.hidden) {
    e.preventDefault();
    closeDetails();
  } else if (e.target === $("search")) {
    if (!$("search").value) {
      $("search").blur();
      leaveMobile();
    }
  } else if (selected.size) {
    $("clearSelection").click();
    $("all").focus({ preventScroll: true });
  }
});
function showDetails(f, link) {
  const opening = detail.hidden;
  if (!clearDetailContent()) return;
  opener = link;
  current = f;
  renderEncryption();
  openAnnotations(f);
  link.closest(".row").classList.add("inspected");
  $("displayName").textContent = f.Name;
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
      secure.url("preview?" + new URLSearchParams({ path: f.Path, v: f.Version }));
    $("media").append(media);
  } else $("media").append(fileGlyph(f));
  const dot = f.Name.lastIndexOf(".");
  const extension =
    dot > 0 && dot < f.Name.length - 1 ? f.Name.slice(dot) : "없음";
  const parent = f.Path.split("/").slice(0, -1);
  $("fileExtension").textContent = extension;
  $("fileSize").textContent = size(f.Size);
  $("fileModified").textContent = dateLabel(f.Modified);
  $("fileLocation").textContent = ["내 파일", ...parent].join(" / ");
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
encryptionToggle.onclick = () => {
  const file = current;
  if (!file || encryptionToggle.disabled) return;
  const encrypted = !file.Encrypted;
  const change = async () => {
    if (current !== file || saving || !editForm.hidden) return;
    saving = true;
    $("edit").disabled = $("removeOne").disabled = true;
    renderEncryption();
    let updated;
    try {
      const body = JSON.stringify({ Path: file.Path, Version: file.Version, Encrypted: encrypted });
      updated = await (await request("encryption", body)).json();
    } catch (e) {
      dialogError(e);
    } finally {
      saving = false;
      $("edit").disabled = !!loadingEdit;
      $("removeOne").disabled = false;
      renderEncryption();
    }
    if (updated && current === file) {
      preserveStar(file, updated.Version);
      showDetails(updated, opener);
      encryptionToggle.focus({ preventScroll: true });
      await refresh();
    }
  };
  if (encrypted) change();
  else ask(
    "호스트 암호화를 해제할까요?",
    "해제하면 이 파일이 원본 형식으로 저장되어 Mac의 저장 폴더에서 직접 열 수 있습니다.",
    "암호화 해제",
    change,
  );
};
$("undoEdit").onclick = () => {
  resetEdit();
  $("edit").focus();
};
$("edit").onclick = () => {
  const f = current;
  $("edit").hidden = true;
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
  renderEncryption();
  if (annotation?.saved) {
    annotation.tags = annotation.saved.tags;
    memo.value = annotation.saved.memo;
  }
  renderAnnotations();
  $("filename").focus({ preventScroll: true });
  $("filename").setSelectionRange(
    0,
    f.Name.lastIndexOf(".") > 0 ? f.Name.lastIndexOf(".") : f.Name.length,
  );
};
editForm.onsubmit = (e) => {
  e.preventDefault();
  if (saving || loadingEdit) return;
  if (!tagInput.hidden && !splitTags(true)) {
    tagInput.focus();
    return;
  }
  if (!dirty()) {
    resetEdit();
    $("edit").focus();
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
    detail.querySelector(".annotations").inert = true;
    for (const el of editForm.elements) el.disabled = true;
    try {
      if (annotationsDirty()) await saveAnnotations();
      if (text === undefined && name === file.Name) {
        resetEdit();
        $("edit").focus();
        return;
      }
      const response=await request(
        "change",
        JSON.stringify({
          action: text === undefined ? "rename" : "edit",
          files: [{ Path: file.Path, Version: file.Version }],
          name,
          text,
        }),
      );
      preserveStar(file,response.headers.get("X-File-Version"));
      closeDetails(true);
      await refresh();
    } catch (e) {
      dialogError(e);
    } finally {
      saving = false;
      detail.querySelector(".annotations").inert = false;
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
async function send(j) {
  const controller = (j.xhr = new AbortController());
  const file = j.file;
  state(j, "업로드 중");
  const block = 1024 * 1024;
  for (let offset = 0; ; offset += block) {
    const bytes = new Uint8Array(await file.slice(offset, offset + block).arrayBuffer());
    const end = offset + bytes.length;
    const last = end === file.size;
    if (j.canceled) throw Error("전송 중단");
    if (last) j.status.textContent = "저장 중";
    const response = await request("upload?id=" + j.id + "&offset=" + offset, bytes, controller.signal);
    if (response.status !== (last ? 201 : 202)) throw Error("업로드 순서를 확인하세요.");
    if (last) return;
    j.bar.value = Math.floor(100 * end / file.size);
    j.status.textContent = j.bar.value + "%";
  }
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
  if (e.dataTransfer.types.includes("Files") && !recent && !kind && browsing)
    main.classList.add("dragging");
});
window.addEventListener("dragleave", (e) => {
  if (!e.relatedTarget) main.classList.remove("dragging");
});
window.addEventListener("drop", (e) => {
  e.preventDefault();
  main.classList.remove("dragging");
  if (!recent && !kind && browsing && !document.querySelector("dialog[open]"))
    enqueue([...e.dataTransfer.files], path);
});
window.addEventListener("beforeunload", (e) => {
  if (secure.connected() && (pendingUploads || dirty())) {
    e.preventDefault();
    e.returnValue = true;
  }
});

let updateTimer;
function changed() {
  if (updateTimer) return;
  updateTimer = setTimeout(() => {
    updateTimer = null;
    refresh(true);
    if ($("destination").open) folders(dest);
  }, 80);
}
function disconnected() {
  setConnection("다시 연결 중…");
}
secure.start(() => {
  setupSearch();
  refreshStorage();
  refresh();
  secure.events(changed, disconnected);
});

// Android's system Back follows the same dismissal and unsaved-edit rules.
function androidBack() {
  const modal = document.querySelector("dialog[open]");
  if (modal) modal.close();
  else if (!detail.hidden) closeDetails();
  else if (selected.size) $("clearSelection").click();
  else if ($("app").classList.contains("finding") || $("search").value)
    $("exitSearch").click();
  else if (path) go(path.split("/").slice(0, -1).join("/"));
  else if (recent || kind) go("");
  else return false;
  return true;
}
