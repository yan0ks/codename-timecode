const byId = (id) => document.getElementById(id);
const video = byId("video");
const loginForm = byId("login-form");
const loginSubmit = byId("login-submit");
const loginSwitch = byId("login-switch");
const submitForm = byId("submit-form");
const loginDialog = byId("login-dialog");
const passwordForm = byId("password-form");
const passwordDialog = byId("password-dialog");
const passwordSave = byId("password-save");
const submitDialog = byId("submit-dialog");
const withdrawForm = byId("withdraw-form");
const withdrawDialog = byId("withdraw-dialog");
const videoSelect = byId("video-select");
const uploadForm = byId("upload-form");
const uploadDialog = byId("upload-dialog");
const uploadAction = byId("upload-action");
const maxUploadSize = 100 * 1024 * 1024;
const tabs = Array.from(document.querySelectorAll("[data-view]"));
const statuses = {pending: "На рассмотрении", published: "Опубликован", rejected: "Отклонён", withdrawn: "Снят с публикации"};
const emptyTexts = {
  published: "В подборке пока нет фрагментов.",
  mine: "Здесь появятся твои заявки и решения редактора.",
  pending: "Все заявки рассмотрены."
};
const state = {
  user: null,
  view: "published",
  selected: null,
  meta: null,
  videos: [],
  lists: {published: [], mine: [], pending: []}
};
const reviewing = new Set();
let refreshVersion = 0;
let catalogVersion = 0;
let activeRefresh;
let updatingPage = false;
let noticeTimer;
let queuedSeek = null;
let playbackEnd = null;

async function request(path, method = "GET", payload, rawFile = false) {
  const options = {method, credentials: "same-origin", signal: AbortSignal.timeout(rawFile ? 190000 : 12000)};
  if (payload !== undefined) {
    options.headers = {"Content-Type": rawFile ? "video/mp4" : "application/json"};
    options.body = rawFile ? payload : JSON.stringify(payload);
  }
  const res = await fetch(path, options);
  if (res.status === 204) return null;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    const error = new Error(data?.error?.message || "Не удалось выполнить запрос.");
    error.status = res.status;
    throw error;
  }
  if (data === null) throw new Error("Сервер вернул ответ в неожиданном формате.");
  return data;
}

function timecode(seconds) {
  const value = Math.max(0, Math.floor(seconds));
  return String(Math.floor(value / 60)).padStart(2, "0") + ":" + String(value % 60).padStart(2, "0");
}

function showMessage(message, isError = false) {
  const notice = byId("notice");
  clearTimeout(noticeTimer);
  notice.textContent = message;
  notice.dataset.error = String(isError);
  notice.hidden = false;
  noticeTimer = setTimeout(() => { notice.hidden = true; }, isError ? 7000 : 4000);
}

function showFormError(id, message = "") {
  const target = byId(id);
  target.textContent = message;
  target.hidden = !message;
}

function setUser(user) {
  refreshVersion++;
  if (state.user?.id !== user?.id || state.user?.role !== user?.role ||
      state.user?.personal_account !== user?.personal_account) {
    state.lists.mine = [];
    state.lists.pending = [];
    state.view = "published";
    if (submitDialog.open) submitDialog.close();
    if (withdrawDialog.open) withdrawDialog.close();
    resetBookmarkContext();
    if (accountDialog.open) accountDialog.close();
    clearAccountDialog();
  }
  state.user = user;
  byId("identity").textContent = user?.role === "editor" ? "Редактор" : user?.personal_account ? "Ученик" : "Зритель";
  byId("identity").hidden = !user;
  byId("login-open").hidden = Boolean(user);
  byId("password-open").hidden = !user?.password_change_enabled;
  if (!user?.password_change_enabled && passwordDialog.open) passwordDialog.close();
  byId("logout").hidden = !user;
  byId("upload-open").hidden = user?.role !== "editor";
  byId("account-open").hidden = user?.role !== "editor";
  if (user?.role !== "editor" && uploadDialog.open && !uploadAction.disabled) uploadDialog.close();
  byId("pending-count").textContent = state.lists.pending.length;
  for (const tab of tabs) {
    tab.hidden = (tab.dataset.view === "mine" && !user) ||
      (tab.dataset.view === "pending" && user?.role !== "editor");
  }
  renderTimeline();
  renderList();
}

async function syncUser() {
  const previous = state.user;
  let user = null;
  try {
    user = await request("/me");
  } catch (error) {
    if (error.status !== 401) throw error;
  }
  if (previous !== state.user ||
    (previous?.id === user?.id && previous?.role === user?.role &&
      previous?.personal_account === user?.personal_account &&
      previous?.password_change_enabled === user?.password_change_enabled)) return false;
  setUser(user);
  return true;
}

function seek(seconds, id = null, updateURL = true) {
  if (!state.meta || !Number.isInteger(seconds) || seconds < 0 || seconds >= state.meta.duration_seconds) return;
  state.selected = id;
  playbackEnd = null;
  queuedSeek = seconds;
  if (video.readyState >= 1) {
    video.currentTime = seconds;
    queuedSeek = null;
  }
  if (updateURL) {
    const url = new URL(window.location.href);
    url.searchParams.set("t", String(seconds));
    history.replaceState(null, "", url);
  }
  updateSelection();
}

function updateSelection() {
  for (const element of document.querySelectorAll("[data-fragment-id]")) {
    if (element.dataset.fragmentId === state.selected) element.setAttribute("aria-current", "true");
    else element.removeAttribute("aria-current");
  }
}

function renderClock() {
  if (playbackEnd !== null && video.currentTime >= playbackEnd) {
    const end = playbackEnd;
    playbackEnd = null;
    video.pause();
    video.currentTime = end;
  }
  const total = state.meta?.duration_seconds || 1;
  byId("playhead-time").textContent = timecode(video.currentTime);
  byId("playhead").style.setProperty("--position", Math.min(100, 100 * video.currentTime / total) + "%");
}

function renderTimeline() {
  const segments = byId("timeline-segments");
  if (activeMode === "bookmarks") {
    renderBookmarkTimeline(segments);
    return;
  }
  segments.replaceChildren();
  if (!state.meta) return;
  const total = state.meta.duration_seconds;
  for (const item of state.lists.published) {
    const segment = document.createElement("button");
    segment.type = "button";
    segment.className = "segment";
    segment.dataset.fragmentId = item.id;
    segment.style.setProperty("--start", 100 * item.start_seconds / total + "%");
    segment.style.setProperty("--width", 100 * (item.end_seconds - item.start_seconds) / total + "%");
    segment.title = timecode(item.start_seconds) + " · " + item.title;
    segment.setAttribute("aria-label", segment.title);
    segment.addEventListener("click", () => seek(item.start_seconds, item.id));
    segments.append(segment);
  }
  updateSelection();
}

function button(label, classes, action) {
  const element = document.createElement("button");
  element.type = "button";
  element.className = classes;
  element.textContent = label;
  element.addEventListener("click", action);
  return element;
}

function renderList() {
  renderMode();
  if (activeMode === "bookmarks") {
    renderBookmarkList();
    return;
  }
  for (const tab of tabs) tab.setAttribute("aria-pressed", String(tab.dataset.view === state.view));
  const list = byId("fragment-list");
  const isPublished = state.view === "published";
  byId("search").hidden = !isPublished || state.lists.published.length === 0;
  const filter = isPublished ? byId("fragment-search").value.trim().toLocaleLowerCase("ru") : "";
  const items = state.lists[state.view].filter((item) => item.title.toLocaleLowerCase("ru").includes(filter));
  list.replaceChildren();
  if (!items.length) {
    const empty = document.createElement("p");
    empty.className = "empty";
    empty.textContent = filter ? "По этому запросу ничего не найдено." : emptyTexts[state.view];
    list.append(empty);
    return;
  }
  for (const item of items) {
    const row = document.createElement("div");
    row.className = "fragment";
    row.dataset.fragmentId = item.id;
    const preview = button("", "fragment-preview", () => seek(item.start_seconds, item.id, item.status === "published"));
    const time = document.createElement("span");
    time.className = "fragment-time";
    time.textContent = timecode(item.start_seconds) + "–" + timecode(item.end_seconds);
    const title = document.createElement("span");
    title.className = "fragment-title";
    title.textContent = item.title;
    preview.append(time, title);
    row.append(preview);
    if (state.view === "mine") {
      const status = document.createElement("span");
      status.className = "status";
      status.dataset.state = item.status;
      status.textContent = statuses[item.status] || item.status;
      row.append(status);
    } else if (state.view === "published") {
      const copy = button("Ссылка", "button copy compact", () => copyLink(item.start_seconds));
      copy.setAttribute("aria-label", "Скопировать ссылку на " + item.title);
      row.append(copy);
      if (state.user?.role === "editor") {
        const actions = document.createElement("div");
        actions.className = "fragment-actions";
        actions.append(
          button("Редактировать", "button secondary compact", () => openFragmentForm(item)),
          button("Снять с публикации", "button secondary compact", () => openWithdraw(item))
        );
        row.append(actions);
      }
    } else {
      const actions = document.createElement("div");
      actions.className = "fragment-actions";
      const approve = button("Принять", "button primary compact", () => review(item.id, "approve"));
      const reject = button("Отклонить", "button secondary compact", () => review(item.id, "reject"));
      approve.disabled = reject.disabled = reviewing.has(item.id);
      actions.append(approve, reject);
      row.append(actions);
    }
    list.append(row);
  }
  updateSelection();
}

function timeLink(seconds) {
  const link = new URL(window.location.href);
  link.searchParams.set("t", String(seconds));
  link.hash = "";
  return link.href;
}

async function copyLink(seconds) {
  const link = timeLink(seconds);
  try {
    await navigator.clipboard.writeText(link);
    showMessage("Ссылка на " + timecode(seconds) + " скопирована.");
  } catch {
    showMessage(link);
  }
}

async function refresh(retry = true) {
  const version = ++refreshVersion;
  const user = state.user;
  const base = videoPath() + "/fragments?status=";
  try {
    const [published, mine, pending] = await Promise.all([
      request(base + "published"),
      user ? request(base + "mine") : [],
      user?.role === "editor" ? request(base + "pending") : []
    ]);
    if (version !== refreshVersion) return;
    const next = {published, mine, pending};
    const timelineChanged = JSON.stringify(next.published) !== JSON.stringify(state.lists.published);
    const listChanged = JSON.stringify(next[state.view]) !== JSON.stringify(state.lists[state.view]);
    state.lists = next;
    byId("pending-count").textContent = pending.length;
    if (timelineChanged) renderTimeline();
    if (listChanged) renderList();
  } catch (error) {
    if (version !== refreshVersion) return;
    if (retry && user && (error.status === 401 || error.status === 403) && await syncUser()) {
      return refresh(false);
    }
    throw error;
  }
}

async function refreshQuietly(force = false) {
  const bookmarks = refreshBookmarks(force);
  if (!state.meta || (activeRefresh && !force)) return bookmarks;
  const current = refresh();
  activeRefresh = current;
  try {
    await current;
  } catch (error) {
    showMessage(error.message, true);
  } finally {
    if (activeRefresh === current) activeRefresh = null;
  }
  await bookmarks;
}

async function review(id, decision) {
  if (reviewing.has(id)) return;
  reviewing.add(id);
  renderList();
  try {
    await request("/fragments/" + encodeURIComponent(id) + "/review", "PATCH", {decision});
    showMessage(decision === "approve" ? "Фрагмент опубликован." : "Заявка отклонена.");
  } catch (error) {
    showMessage(error.message, true);
  } finally {
    reviewing.delete(id);
    renderList();
    await refreshQuietly(true);
  }
}

function setLoginMode(registering) {
  const {login, password} = loginForm.elements;
  loginForm.dataset.mode = registering ? "register" : "login";
  byId("login-title").textContent = registering ? "Регистрация в Timecode" : "Войти в Timecode";
  byId("registration-help").hidden = !registering;
  loginSubmit.textContent = registering ? "Создать аккаунт" : "Войти";
  loginSwitch.textContent = registering ? "Уже есть аккаунт? Войти" : "Зарегистрироваться";
  loginSwitch.href = registering ? "#login" : "#register";
  password.value = "";
  password.autocomplete = registering ? "new-password" : "current-password";
  if (registering) {
    login.pattern = "[a-z0-9][a-z0-9._\\-]{2,31}";
  } else {
    login.removeAttribute("pattern");
  }
  showFormError("login-error");
}

function openLogin() {
  setLoginMode(false);
  loginDialog.showModal();
}

function openFragmentForm(item = null) {
  if (!state.user) {
    openLogin();
    return;
  }
  if (!state.meta) return;
  const total = state.meta.duration_seconds;
  const start = item?.start_seconds ?? Math.min(Math.floor(video.currentTime), total - 1);
  submitForm.reset();
  submitForm.dataset.fragmentId = item?.id ?? "";
  byId("submit-title").textContent = item ? "Редактировать фрагмент" : "Предложить фрагмент";
  byId("submit-action").textContent = item ? "Сохранить изменения" : "Отправить редактору";
  submitForm.elements.start_seconds.max = total - 1;
  submitForm.elements.end_seconds.max = total;
  submitForm.elements.start_seconds.value = start;
  submitForm.elements.end_seconds.value = item?.end_seconds ?? Math.min(start + 10, total);
  submitForm.elements.title.value = item?.title ?? "";
  showFormError("submit-error");
  submitDialog.showModal();
}

function openWithdraw(item) {
  withdrawForm.dataset.fragmentId = item.id;
  byId("withdraw-fragment").textContent = "«" + item.title + "»";
  showFormError("withdraw-error");
  withdrawDialog.showModal();
}

byId("login-open").addEventListener("click", openLogin);
loginSwitch.addEventListener("click", (event) => {
  event.preventDefault();
  if (loginSubmit.disabled) return;
  setLoginMode(loginForm.dataset.mode !== "register");
  loginForm.elements.login.focus();
});
loginDialog.addEventListener("cancel", (event) => {
  if (loginSubmit.disabled) event.preventDefault();
});
loginDialog.addEventListener("close", () => loginForm.reset());
byId("password-open").addEventListener("click", () => {
  showFormError("password-error");
  passwordDialog.showModal();
});
passwordDialog.addEventListener("close", () => passwordForm.reset());
byId("fragment-search").addEventListener("input", renderList);
byId("logout").addEventListener("click", async () => {
  try {
    await request("/logout", "POST");
    setUser(null);
    await refreshQuietly(true);
  } catch (error) {
    showMessage(error.message, true);
  }
});
byId("submit-open").addEventListener("click", () => {
  if (activeMode === "fragments") openFragmentForm();
  else if (sharedBookmark) switchTimelineMode("bookmarks");
  else if (personalBookmarks()) openBookmarkForm("edit");
  else openLogin();
});
videoSelect.addEventListener("change", () => {
  const selected = state.videos.find((item) => item.id === videoSelect.value);
  if (selected) {
    leaveSharedBookmark();
    selectVideo(selected);
  }
});
byId("upload-open").addEventListener("click", () => {
  uploadForm.reset();
  showFormError("upload-error");
  uploadDialog.showModal();
});
uploadDialog.addEventListener("cancel", (event) => {
  if (uploadAction.disabled) event.preventDefault();
});
for (const tab of tabs) {
  tab.addEventListener("click", () => {
    state.view = tab.dataset.view;
    renderList();
  });
}
for (const close of document.querySelectorAll("[data-close]")) {
  close.addEventListener("click", () => close.closest("dialog").close());
}

loginForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (loginSubmit.disabled) return;
  const registering = loginForm.dataset.mode === "register";
  const input = Object.fromEntries(new FormData(loginForm));
  const close = loginDialog.querySelector("[data-close]");
  loginSubmit.disabled = close.disabled = true;
  loginSwitch.setAttribute("aria-disabled", "true");
  showFormError("login-error");
  let created = false;
  try {
    if (registering) {
      await request("/register", "POST", input);
      created = true;
    }
    setUser(await request("/login", "POST", input));
    loginDialog.close();
    if (created) {
      switchTimelineMode("bookmarks");
      showMessage("Аккаунт создан. Можно добавлять закладки.");
      byId("submit-open").focus();
    }
    await refreshQuietly(true);
  } catch (error) {
    if (created) {
      setLoginMode(false);
      showFormError("login-error", "Аккаунт создан. Войди с выбранным паролем.");
      loginForm.elements.password.focus();
    } else {
      showFormError("login-error", error.message);
    }
  } finally {
    loginSubmit.disabled = close.disabled = false;
    loginSwitch.removeAttribute("aria-disabled");
  }
});

passwordForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (passwordSave.disabled) return;
  showFormError("password-error");
  const {current_password, new_password, confirmation} = Object.fromEntries(new FormData(passwordForm));
  if (new_password !== confirmation) {
    showFormError("password-error", "Новые пароли не совпадают.");
    passwordForm.elements.confirmation.focus();
    return;
  }
  passwordSave.disabled = true;
  try {
    await request("/me/password", "PUT", {current_password, new_password});
    setUser(null);
    showMessage("Пароль изменён. Войди с новым паролем.");
    byId("login-open").focus();
    await refreshQuietly(true);
  } catch (error) {
    if (error.status === 401) {
      setUser(null);
      showMessage("Сессия завершилась. Войди заново.", true);
      byId("login-open").focus();
      await refreshQuietly(true);
    } else {
      showFormError("password-error", error.message);
    }
  } finally {
    passwordSave.disabled = false;
  }
});

uploadForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (uploadAction.disabled) return;
  const input = new FormData(uploadForm);
  const file = input.get("media");
  if (file.size > maxUploadSize) {
    showFormError("upload-error", "Файл превышает 100 МиБ.");
    return;
  }
  uploadAction.disabled = byId("upload-close").disabled = true;
  byId("upload-progress").hidden = false;
  showFormError("upload-error");
  try {
    const query = new URLSearchParams({title: input.get("title")});
    const uploaded = await request("/videos?" + query, "POST", file, true);
    catalogVersion++;
    renderVideos([...state.videos.filter((item) => item.id !== uploaded.id), uploaded]);
    uploadDialog.close();
    leaveSharedBookmark();
    selectVideo(uploaded);
    showMessage("Видео добавлено в каталог.");
  } catch (error) {
    showFormError("upload-error", error.name === "TimeoutError" ? "Загрузка заняла слишком много времени." : error.message);
  } finally {
    byId("upload-progress").hidden = true;
    uploadAction.disabled = byId("upload-close").disabled = false;
  }
});

submitForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const submit = event.submitter;
  submit.disabled = true;
  showFormError("submit-error");
  try {
    const input = Object.fromEntries(new FormData(submitForm));
    const id = submitForm.dataset.fragmentId;
    const data = {
      start_seconds: Number(input.start_seconds),
      end_seconds: Number(input.end_seconds),
      title: input.title
    };
    if (id) await request("/fragments/" + encodeURIComponent(id), "PATCH", data);
    else await request(videoPath() + "/fragments", "POST", data);
    submitDialog.close();
    if (!id && state.user) {
      state.view = "mine";
      renderList();
    }
    showMessage(id ? "Изменения сохранены." : "Заявка отправлена редактору.");
    await refreshQuietly(true);
  } catch (error) {
    showFormError("submit-error", error.message);
  } finally {
    submit.disabled = false;
  }
});

withdrawForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const submit = event.submitter;
  submit.disabled = true;
  showFormError("withdraw-error");
  const id = withdrawForm.dataset.fragmentId;
  try {
    await request("/fragments/" + encodeURIComponent(id), "DELETE");
    withdrawDialog.close();
    if (state.selected === id) state.selected = null;
    showMessage("Фрагмент снят с публикации.");
    await refreshQuietly(true);
  } catch (error) {
    showFormError("withdraw-error", error.message);
  } finally {
    submit.disabled = false;
  }
});

video.addEventListener("error", () => { byId("media-error").hidden = false; });
video.addEventListener("timeupdate", renderClock);
video.addEventListener("loadedmetadata", () => {
  if (queuedSeek !== null) {
    video.currentTime = queuedSeek;
    queuedSeek = null;
  }
  renderClock();
});

function videoPath() {
  return "/videos/" + encodeURIComponent(state.meta.id);
}

function renderVideos(videos) {
  if (JSON.stringify(videos) === JSON.stringify(state.videos)) return;
  state.videos = videos;
  videoSelect.replaceChildren();
  for (const item of videos) {
    const option = document.createElement("option");
    option.value = item.id;
    option.textContent = item.title;
    videoSelect.append(option);
  }
  videoSelect.disabled = videos.length < 2;
  if (state.meta) videoSelect.value = state.meta.id;
}

function selectVideo(selected, initial = false) {
  if (state.meta?.id === selected.id) return;
  refreshVersion++;
  state.meta = selected;
  state.selected = queuedSeek = playbackEnd = null;
  resetBookmarkContext();
  state.lists = {published: [], mine: [], pending: []};
  byId("fragment-search").value = "";
  byId("pending-count").textContent = 0;
  byId("media-error").hidden = true;
  videoSelect.value = selected.id;
  byId("video-title").textContent = state.meta.title;
  byId("video-duration").textContent = timecode(state.meta.duration_seconds);
  video.src = state.meta.url;
  byId("ticks").replaceChildren();
  for (let i = 0; i <= 4; i++) {
    const tick = document.createElement("span");
    tick.textContent = timecode(i * state.meta.duration_seconds / 4);
    byId("ticks").append(tick);
  }
  const url = new URL(window.location.href);
  const requested = url.searchParams.get("video") || "1";
  const time = url.searchParams.get("t");
  if (!initial || selected.id !== requested) url.searchParams.delete("t");
  if (selected.id !== "1") url.searchParams.set("video", selected.id);
  else url.searchParams.delete("video");
  if (url.href !== window.location.href) history.replaceState(null, "", url);
  if (initial && requested === selected.id && time !== null) seek(Number(time), null, false);
  renderClock();
  renderTimeline();
  renderList();
  if (!initial) refreshQuietly(true);
}

async function loadVideos() {
  const version = catalogVersion;
  const videos = await request("/videos");
  if (version !== catalogVersion) return;
  renderVideos(videos);
  if (!state.meta && videos.length) {
    const requested = new URLSearchParams(window.location.search).get("video") || "1";
    selectVideo(videos.find((item) => item.id === requested) || videos[0], true);
  }
}

async function updatePage() {
  if (updatingPage) return;
  updatingPage = true;
  try {
    await loadVideos();
    const userChanged = await syncUser();
    await refreshQuietly(userChanged);
  } catch (error) {
    showMessage(error.message, true);
  } finally {
    updatingPage = false;
  }
}

document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") updatePage();
});
setInterval(() => {
  if (document.visibilityState === "visible") updatePage();
}, 5000);
initializeBookmarks();
renderList();
updatePage();
