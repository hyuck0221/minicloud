// Query state stays in this tab. Browser history receives only a navigation marker.
let page = 0,
  total = 0,
  paged = false,
  browsing = true,
  controller,
  returnPoint,
  restoreY,
  appliedFilters = {},
  favoriteKey;
let favorites = new Set();
const filterIDs = [
  "scope",
  "fileType",
  "extension",
  "period",
  "fromDate",
  "toDate",
  "sizeMin",
  "sizeMax",
];
function loadStars(id) {
  if (!id || favoriteKey === "minicloud.stars." + id) return;
  favoriteKey = "minicloud.stars." + id;
  try {
    favorites = new Set(JSON.parse(localStorage.getItem(favoriteKey) || "[]"));
  } catch {
    favorites = new Set();
  }
  if (kind === "favorites") refresh();
  else if (items.length) render();
}
function preserveStar(file, version) {
  if (!version || !favorites.delete(file.Version.split("-")[0])) return;
  favorites.add(version.split("-")[0]);
  saveStars();
}
function saveStars() {
  try {
    localStorage.setItem(favoriteKey, JSON.stringify([...favorites]));
  } catch {
    fail(Error("즐겨찾기는 현재 탭에서만 유지됩니다."));
  }
}
function rowTools(div, f, details) {
  const tools = node("div", "", "rowTools");
  const star = node("button", "");
  const id = f.Version.split("-")[0];
  function update() {
    star.setAttribute("aria-pressed", favorites.has(id));
    star.title = favorites.has(id) ? "즐겨찾기 해제" : "즐겨찾기 추가";
    star.setAttribute("aria-label", f.Name + " " + star.title);
    star.replaceChildren(icon(favorites.has(id) ? "filledStar" : "star"));
  }
  update();
  star.onclick = () => {
    if (!favoriteKey) return fail(Error("저장소 연결을 확인하세요."));
    if (favorites.has(id)) favorites.delete(id);
    else favorites.add(id);
    saveStars();
    update();
    if (kind === "favorites") refresh();
  };
  tools.append(star);
  const parent = () => visitFolder(f.Path.split("/").slice(0, -1).join("/"));
  if (details) {
    const open = node("button", "", "openParent");
    open.title = "원본 폴더 열기";
    open.setAttribute("aria-label", f.Name + " 원본 폴더 열기");
    open.append(icon("folder"));
    open.onclick = parent;
    tools.append(open);
  }
  const menu = node("button", "", "rowMenuButton");
  menu.title = "추가 작업";
  menu.setAttribute("aria-label", f.Name + " 추가 작업");
  menu.setAttribute("aria-haspopup", "dialog");
  menu.setAttribute("aria-controls", "itemActions");
  menu.append(icon("more"));
  menu.onclick = () => openItemActions(menu, f, details ? parent : null);
  tools.append(menu);
  div.append(tools);
}
function markMatches(el) {
  const text = el.textContent.normalize("NFC");
  const initials = text.replace(
    /[가-힣]/g,
    (c) =>
      "ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ"[
        Math.floor((c.charCodeAt(0) - 44032) / 588)
      ],
  );
  const matches = [];
  for (const token of renderedQuery
    .normalize("NFC")
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)) {
    const source = (/^[ㄱ-ㅎ]+$/.test(token) ? initials : text).toLowerCase();
    for (
      let pos = source.indexOf(token);
      pos >= 0;
      pos = source.indexOf(token, pos + token.length)
    )
      matches.push([pos, pos + token.length]);
  }
  if (!matches.length) return;
  el.replaceChildren();
  let end = 0;
  for (const [i, j] of matches.sort((a, b) => a[0] - b[0])) {
    if (j <= end) continue;
    if (i > end) el.append(text.slice(end, i));
    el.append(node("mark", text.slice(Math.max(i, end), j)));
    end = j;
  }
  el.append(text.slice(end));
}
function visitFolder(p) {
  if (!detail.hidden && !closeDetails()) return;
  if (!browsing) {
    returnPoint = {
      path,
      recent,
      kind,
      activeTag,
      sort,
      direction,
      page,
      filters: appliedFilters,
      y: scrollY,
      query: $("search").value,
      mobile: $("app").classList.contains("finding"),
    };
    history.pushState({ folder: true }, "");
  }
  go(p);
  window.scrollTo(0, 0);
}
function restoreResults() {
  if (!returnPoint || (!detail.hidden && !closeDetails())) return;
  const state = returnPoint;
  returnPoint = null;
  go(state.path, state.recent, state.kind, state.activeTag, state);
}
function hasFilters() {
  return filterIDs.some((id) => appliedFilters[id]);
}
function setFolderOption(folder) {
  const option = $("scope").querySelector('[value="custom"]');
  option.hidden = !folder;
  option.textContent = folder;
}
const unitBytes = {
  B: 1,
  KB: 1024,
  MB: 1024 ** 2,
  GB: 1024 ** 3,
  TB: 1024 ** 4,
};
function validateSize() {
  const low = $("sizeMin"),
    high = $("sizeMax");
  const scale = unitBytes[$("sizeUnit").value];
  const min = low.valueAsNumber,
    max = high.valueAsNumber;
  low.setCustomValidity("");
  high.setCustomValidity("");
  let message = "";
  let field = high;
  if (low.validity.badInput || high.validity.badInput || min < 0 || max < 0) {
    message = "0 이상의 숫자를 입력하세요.";
    if (!low.validity.valid) field = low;
  } else if (low.value || high.value) {
    if (!low.value || !high.value) {
      message = "최소 크기와 최대 크기를 모두 입력하세요.";
      if (!low.value) field = low;
    } else if (min >= max) {
      message = "최소 크기는 최대 크기보다 작아야 합니다.";
    } else if (!Number.isSafeInteger(Math.ceil(max * scale))) {
      message = "최대 크기가 너무 큽니다.";
    } else if (Math.ceil(min * scale) === Math.ceil(max * scale)) {
      message = "범위에 포함되는 바이트가 없습니다.";
    }
  }
  field.setCustomValidity(message);
  $("sizeHint").textContent =
    message || "최소 이상, 최대 미만 · 양쪽에 같은 단위가 적용됩니다.";
}
function fillFilters(values) {
  setFolderOption(values.folder || "");
  for (const id of filterIDs) $(id).value = values[id] || "";
  $("sizeUnit").value = values.sizeUnit || "MB";
  validateSize();
  $("dates").hidden = values.period !== "custom";
  $("toDate").min = values.fromDate || "";
}
function resetSearch(state) {
  page = 0;
  total = 0;
  paged = false;
  browsing = true;
  renderedQuery = "";
  restoreY = undefined;
  appliedFilters = state?.filters || {};
  $("search").value = "";
  $("pager").hidden = true;
  if (state) {
    $("search").value = state.query;
    page = state.page;
    sort = state.sort;
    direction = state.direction;

    restoreY = state.y;

    if (state.mobile) {
      $("app").classList.add("finding");
      $("exitSearch").hidden = false;
    }
  }
}
function searchOptions(q) {
  const special = kind === "categories" || kind === "trash";
  const filtered = hasFilters();
  const searching = !special && !!(q || filtered);
  const useIndex = !special && !!(searching || kind || recent);
  $("app").classList.toggle("searching", useIndex);
  $("filterButton").hidden = special;
  $("filterButton").classList.toggle("active", filtered);

  const myFiles = !kind && !recent;
  const showOrder = myFiles && searching;
  $("searchSummary").hidden = !showOrder && !returnPoint && !filtered;
  $("resetResults").hidden = !filtered;
  $("backResults").hidden = !returnPoint;
  $("order").hidden = !showOrder;
  for (const button of document.querySelectorAll(".heading [data-sort]"))
    button.hidden = !myFiles;
  $("order").value =
    sort === "Rank" ? sort : sort + (direction < 0 ? "Desc" : "Asc");
  const {
    scope = "",
    fileType = "",
    extension = "",
    period,
    sizeMin,
    sizeMax,
    sizeUnit,
    folder,
  } = appliedFilters;
  const root = scope === "custom" ? folder : scope ? path : "";
  // Summarize applied values, even when the filter dialog has unsaved edits.
  const labels = [];
  if (showOrder) {
    labels.push(scope
      ? "내 파일 / " + (root || "루트") + (scope === "direct" ? " (이 폴더만)" : " (하위 포함)")
      : "전체 파일에서 검색");
  }
  const optionLabel = (id, value) =>
    Array.from($(id).options).find((option) => option.value === value)?.label;
  if (fileType) labels.push(optionLabel("fileType", fileType));
  if (extension) labels.push(extension);
  if (period === "custom") {
    const { fromDate, toDate } = appliedFilters;
    if (fromDate && toDate) labels.push(fromDate + " ~ " + toDate);
    else if (fromDate) labels.push(fromDate + "부터");
    else if (toDate) labels.push(toDate + "까지");
    else labels.push("모든 수정일");
  } else if (period) labels.push(optionLabel("period", period));
  if (sizeMin && sizeMax) labels.push(sizeMin + " ~ " + sizeMax + " " + sizeUnit);
  $("searchScope").textContent = labels.join(" · ");
  if (special) return;
  if (!useIndex)
    return new URLSearchParams({
      browse: "1",
      path,
      scope: "direct",
      page,
      sort,
      desc: direction < 0 ? "1" : "0",
    });
  const params = new URLSearchParams({
    q,
    path: root,
    scope,
    page,
    sort,
    desc: direction < 0 ? "1" : "0",
    type: kind && kind !== "favorites" ? kind : fileType,
    ext: extension,
    recent: recent && !searching ? "1" : "0",
  });

  if (period === "custom") {
    for (const [id, key] of [
      ["fromDate", "since"],
      ["toDate", "before"],
    ]) {
      if (!appliedFilters[id]) continue;
      const date = new Date(appliedFilters[id] + "T00:00:00");
      if (key === "before") date.setDate(date.getDate() + 1);
      params.set(key, date.getTime());
    }
  } else if (period) {
    const date = new Date();
    date.setHours(0, 0, 0, 0);
    if (period === "year") date.setMonth(0, 1);
    else date.setDate(date.getDate() - Number(period) + 1);
    params.set("since", date.getTime());
  }
  if (sizeMin && sizeMax) {
    // Integer byte sizes with an inclusive lower and exclusive upper bound.
    params.set("min", Math.ceil(Number(sizeMin) * unitBytes[sizeUnit]));
    params.set("max", Math.ceil(Number(sizeMax) * unitBytes[sizeUnit]));
  }
  return params;
}
function updatePager() {
  $("pager").hidden = !paged || total <= 50;
  $("prevPage").disabled = !page;
  $("nextPage").disabled = (page + 1) * 50 >= total;
  $("pageLabel").textContent = page + 1 + " / " + Math.ceil(total / 50);
  $("all").title = paged && total > 50 ? "현재 페이지 전체 선택" : "전체 선택";
  $("all").setAttribute("aria-label", $("all").title);
  document.querySelector(".heading label").textContent = $("all").title;
  if (restoreY !== undefined) {
    window.scrollTo(0, restoreY);
    restoreY = undefined;
  }
}
function setupSearch() {
  window.addEventListener("storage", (e) => {
    if (!favoriteKey || e.key !== favoriteKey) return;
    try {
      favorites = new Set(JSON.parse(e.newValue || "[]"));
    } catch {
      return;
    }
    if (kind === "favorites") refresh();
    else render();
  });
  $("favorites").onclick = () => go("", false, "favorites");
  let previousScope;
  $("filterButton").onclick = () => {
    previousScope = appliedFilters.scope || "";
    fillFilters(appliedFilters);
    $("scope").parentElement.hidden = !!kind || recent;
    $("scope").children[1].disabled = !path;
    $("fileType").parentElement.hidden = !!kind && kind !== "favorites";
    $("filterDialog").showModal();
  };
  $("sizeRange").oninput = validateSize;
  $("filters").onsubmit = (e) => {
    e.preventDefault();
    const next = Object.fromEntries(
      filterIDs.map((id) => [id, $(id).value.trim()]),
    );
    next.sizeUnit = $("sizeUnit").value;
    if (next.scope === "custom")
      next.folder = $("scope").selectedOptions[0].textContent;
    appliedFilters = next;
    $("filterDialog").close();
    page = 0;
    refresh();
  };
  $("resetResults").onclick = $("clearFilters").onclick = () => {
    fillFilters({});
    $("filters").requestSubmit();
    $("filterButton").focus({ preventScroll: true });
  };
  $("order").onchange = () => {
    sort = $("order").value.replace(/(Asc|Desc)$/, "");
    direction = $("order").value.endsWith("Asc") ? 1 : -1;
    page = 0;
    refresh();
  };
  $("backResults").onclick = () =>
    history.state?.folder ? history.back() : restoreResults();
  window.addEventListener("popstate", restoreResults);
  for (const [id, delta] of [
    ["prevPage", -1],
    ["nextPage", 1],
  ])
    $(id).onclick = () => {
      page += delta;
      $("nextPage").disabled = $("prevPage").disabled = true;
      selected.clear();
      refresh();
      window.scrollTo(0, 0);
    };
  $("period").onchange = () => {
    $("fromDate").value = $("toDate").value = $("toDate").min = "";
    $("dates").hidden = $("period").value !== "custom";
  };
  $("fromDate").oninput = () => {
    $("toDate").min = $("fromDate").value;
  };
  $("scope").onchange = () => {
    if ($("scope").value !== "pick") {
      previousScope = $("scope").value;
      return;
    }
    $("scope").value = previousScope;
    $("scopePicker").showModal();
    pickFolder("");
  };
  $("cancelScope").onclick = () => $("scopePicker").close();
  $("useScope").onclick = () => {
    setFolderOption(picked);
    previousScope = $("scope").value = picked ? "custom" : "";
    $("scopePicker").close();
  };
  $("search").onfocus = () => {
    if (matchMedia("(max-width: 900px)").matches) {
      $("app").classList.add("finding");
      $("exitSearch").hidden = false;
      window.scrollTo(0, 0);
    }
  };
  $("exitSearch").onclick = () => {
    leaveMobile();
    go(path, recent, kind, activeTag);
  };
}
function leaveMobile() {
  $("app").classList.remove("finding");
  $("exitSearch").hidden = true;
}
let picked,
  pickVersion = 0;
async function pickFolder(p) {
  const v = ++pickVersion;
  $("useScope").disabled = true;
  $("pickedPath").textContent = "내 파일 / " + p;
  const list = $("scopeFolders");
  list.replaceChildren();
  try {
    const data = await (
      await request("files?" + new URLSearchParams({ path: p, folders: "1" }))
    ).json();
    if (v !== pickVersion) return;
    picked = p;
    $("useScope").disabled = false;
    function add(name, target) {
      const b = node("button", name);
      b.prepend(icon("folder"));
      b.onclick = () => pickFolder(target);
      list.append(b);
    }
    if (p) add("상위 폴더", p.split("/").slice(0, -1).join("/"));
    for (const f of data) if (f.Dir) add(f.Name, f.Path);
  } catch (e) {
    list.textContent = e.message;
  }
}
