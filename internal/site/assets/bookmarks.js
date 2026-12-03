let activeMode = "fragments";
let bookmarkContext = {items: null, overlaps: [], error: "", pending: null};
let bookmarkSelection = null;
let sharedBookmark = null;
let editedBookmark = null;
let removedBookmark = null;
let shareItem = null;
const modeButtons = Array.from(document.querySelectorAll("[data-mode]"));
const accountDialog = document.getElementById("account-dialog");
const bookmarkDialog = document.getElementById("bookmark-dialog");
const bookmarkShareDialog = document.getElementById("bookmark-share-dialog");
const bookmarkRemoveDialog = document.getElementById("bookmark-remove-dialog");

function personalBookmarks() {
  return state.user?.role === "viewer" && state.user.personal_account;
}

function resetBookmarkContext() {
  bookmarkContext = {items: null, overlaps: [], error: "", pending: null};
  bookmarkSelection = null;
  for (const dialog of [bookmarkDialog, bookmarkShareDialog, bookmarkRemoveDialog]) {
    if (dialog.open) dialog.close();
  }
  bookmarkDialog.querySelector("form").reset();
  clearBookmarkShare();
}

function renderMode() {
  const isBookmarks = activeMode === "bookmarks";
  const editor = state.user?.role === "editor";
  for (const mode of modeButtons) {
    mode.setAttribute("aria-pressed", String(mode.dataset.mode === activeMode));
  }
  byId("timeline-title").textContent = isBookmarks ?
    editor && !sharedBookmark ? "Шкала вопросов" : "Шкала закладок" : "Шкала фрагментов";
  byId("timeline").setAttribute("aria-label", byId("timeline-title").textContent);
  byId("fragment-title").textContent = !isBookmarks ? "Фрагменты" :
    sharedBookmark ? "Закладка по ссылке" : editor ? "Вопросы преподавателю" : "Закладки";
  byId("fragment-tabs").hidden = isBookmarks;
  if (isBookmarks) byId("search").hidden = true;
  byId("submit-open").hidden = isBookmarks && editor && !sharedBookmark;
  byId("submit-open").disabled = isBookmarks && personalBookmarks() && !sharedBookmark && !state.meta;
  byId("submit-icon").hidden = isBookmarks && (sharedBookmark || !personalBookmarks());
  byId("submit-label").textContent = !isBookmarks ? "Предложить" :
    sharedBookmark ? "К закладкам" : personalBookmarks() ? "Добавить закладку" : "Войти лично";
}

function switchTimelineMode(mode) {
  if (mode === activeMode && !sharedBookmark) return;
  leaveSharedBookmark();
  activeMode = mode;
  renderTimeline();
  renderList();
  refreshBookmarks();
}

function rangeLabel(item) {
  return timecode(item.start_seconds) + "–" + timecode(item.end_seconds);
}

function bookmarkItems() {
  if (sharedBookmark) return sharedBookmark.item ? [sharedBookmark.item] : [];
  return bookmarkContext.items || [];
}

function updateBookmarkSelection() {
  const selected = sharedBookmark?.item?.id ?? bookmarkSelection;
  for (const element of document.querySelectorAll("[data-bookmark-id]")) {
    if (element.dataset.bookmarkId === selected) element.setAttribute("aria-current", "true");
    else element.removeAttribute("aria-current");
  }
}

function cueBookmark(item, playRange = false) {
  if (!sharedBookmark) bookmarkSelection = item.id ?? null;
  seek(item.start_seconds, state.selected, !sharedBookmark);
  updateBookmarkSelection();
  if (playRange) {
    playbackEnd = item.end_seconds;
    video.play().catch(() => {
      if (playbackEnd === item.end_seconds) playbackEnd = null;
      showMessage("Плеер не смог запустить отрезок.", true);
    });
  }
}

function renderBookmarkTimeline(segments) {
  segments.replaceChildren();
  if (!state.meta) return;
  const total = state.meta.duration_seconds;
  for (const item of bookmarkItems()) {
    const segment = button("", "segment bookmark-segment", () => cueBookmark(item));
    segment.dataset.bookmarkId = item.id;
    segment.style.setProperty("--start", 100 * item.start_seconds / total + "%");
    segment.style.setProperty("--width", 100 * (item.end_seconds - item.start_seconds) / total + "%");
    segment.title = rangeLabel(item) + " · " + (item.title || item.text.slice(0, 120));
    segment.setAttribute("aria-label", segment.title);
    segments.append(segment);
  }
  if (!sharedBookmark) {
    const overlaps = bookmarkContext.overlaps;
    for (const range of overlaps) {
      const marker = button("", "segment bookmark-overlap", () => cueBookmark(range));
      marker.classList.toggle("bookmark-overlap-peak", range.count === overlaps[0].count);
      marker.style.setProperty("--start", 100 * range.start_seconds / total + "%");
      marker.style.setProperty("--width", 100 * (range.end_seconds - range.start_seconds) / total + "%");
      marker.title = overlapLabel(range);
      marker.setAttribute("aria-label", marker.title);
      segments.append(marker);
    }
  }
  updateBookmarkSelection();
}

function classText(tag, className, value) {
  const element = document.createElement(tag);
  element.className = className;
  element.textContent = value;
  return element;
}

function bookmarkAction(actions, id, label, action, style = "secondary") {
  const control = button(label, "button compact " + style, action);
  control.dataset.bookmarkAction = id;
  actions.append(control);
  return control;
}

function bookmarkRow(item, editor) {
  const row = classText("article", "fragment bookmark-row", "");
  row.dataset.bookmarkId = item.id;
  const preview = button("", "fragment-preview", () => cueBookmark(item));
  preview.dataset.bookmarkAction = "seek";
  preview.append(
    classText("span", "fragment-time", rangeLabel(item)),
    classText("span", "fragment-title", item.title || item.text)
  );
  row.append(preview);
  if (item.title && item.text) row.append(classText("p", "bookmark-text", item.text));
  const actions = classText("div", "fragment-actions", "");
  if (sharedBookmark) {
    bookmarkAction(actions, "play", "Смотреть отрезок", () => cueBookmark(item, true));
  } else if (editor) {
    row.append(classText("p", "bookmark-thread-label", "Ученик · " + item.author_id));
    if (item.answer) {
      row.append(classText("p", "bookmark-thread-label", "Ответ преподавателя"));
      row.append(classText("p", "bookmark-text", item.answer));
    }
    bookmarkAction(actions, "answer", item.answer ? "Изменить ответ" : "Ответить", () => openBookmarkForm("answer", item));
  } else {
    if (item.question) {
      row.append(classText("p", "bookmark-thread-label", "Вопрос преподавателю · " + rangeLabel(item.question)));
      row.append(classText("p", "bookmark-text", item.question.text));
      if (item.question.answer) {
        row.append(classText("p", "bookmark-thread-label", "Ответ преподавателя"));
        row.append(classText("p", "bookmark-text", item.question.answer));
      } else {
        row.append(classText("p", "bookmark-thread-label", "Ожидает ответа"));
      }
    }
    bookmarkAction(actions, "edit", "Редактировать", () => openBookmarkForm("edit", item));
    bookmarkAction(actions, "share", "Поделиться", () => openBookmarkShare(item));
    if (item.question) {
      bookmarkAction(actions, "withdraw", "Отозвать вопрос", () => openBookmarkRemove(item, true));
    } else {
      bookmarkAction(actions, "ask", "Спросить преподавателя", () => openBookmarkForm("ask", item));
    }
    bookmarkAction(actions, "remove", "Удалить", () => openBookmarkRemove(item, false));
  }
  row.append(actions);
  return row;
}

function recurringRanges(items) {
  const points = new Map();
  for (const item of items) {
    for (const [at, delta] of [[item.start_seconds, 1], [item.end_seconds, -1]]) {
      if (!points.has(at)) points.set(at, new Map());
      const updates = points.get(at);
      updates.set(item.author_id, (updates.get(item.author_id) || 0) + delta);
    }
  }
  const times = Array.from(points.keys()).sort((a, b) => a - b);
  const active = new Map();
  const result = [];
  for (let i = 0; i + 1 < times.length; i++) {
    const start = times[i];
    let changed = false;
    for (const [author, delta] of points.get(start)) {
      const before = active.get(author) || 0;
      const after = before + delta;
      if (after > 0) active.set(author, after);
      else active.delete(author);
      if (Boolean(before) !== Boolean(after)) changed = true;
    }
    if (active.size < 2) continue;
    const end = times[i + 1];
    const previous = result.at(-1);
    if (!changed && previous?.end_seconds === start) {
      previous.end_seconds = end;
    } else {
      result.push({start_seconds: start, end_seconds: end, count: active.size});
    }
  }
  return result;
}

function overlapLabel(range) {
  const last = range.count % 10;
  const students = range.count % 100 >= 11 && range.count % 100 <= 14 ? "студентов" :
    last === 1 ? "студент" : last >= 2 && last <= 4 ? "студента" : "студентов";
  return rangeLabel(range) + " · " + range.count + " " + students;
}

function recurringSummary(ranges) {
  if (!ranges.length) return null;
  const summary = classText("section", "recurring-spots", "");
  summary.setAttribute("aria-labelledby", "recurring-title");
  const heading = classText("h3", "", "Сложные места");
  heading.id = "recurring-title";
  summary.append(heading);
  for (const range of ranges) {
    summary.append(button(overlapLabel(range), "button secondary compact", () => cueBookmark(range)));
  }
  return summary;
}

function renderBookmarkList() {
  const list = byId("fragment-list");
  const focus = document.activeElement;
  const focusedRow = focus?.closest("[data-bookmark-id]");
  const focusedAction = focus?.dataset.bookmarkAction;
  list.replaceChildren();
  const editor = state.user?.role === "editor";
  const items = bookmarkItems();
  if (!items.length) {
    const error = sharedBookmark ? sharedBookmark.error : bookmarkContext.error;
    const message = sharedBookmark ? error || "Загрузка закладки…" :
      !editor && !personalBookmarks() ? "Войди с личным аккаунтом, чтобы сохранять закладки." :
      error || (bookmarkContext.items === null ? "Загрузка…" :
        editor ? "На этом видео пока нет вопросов." : "На этом видео пока нет твоих закладок.");
    list.append(classText("p", "empty", message));
    if (error && !sharedBookmark) {
      list.append(button("Повторить", "button secondary", () => refreshBookmarks(true)));
    }
    return;
  }
  if (editor && !sharedBookmark) {
    const summary = recurringSummary(bookmarkContext.overlaps);
    if (summary) list.append(summary);
  }
  for (const item of items) {
    const row = bookmarkRow(item, editor);
    list.append(row);
    if (focusedRow?.dataset.bookmarkId === item.id && focusedAction) {
      row.querySelector('[data-bookmark-action="' + focusedAction + '"]')?.focus({preventScroll: true});
    }
  }
  updateBookmarkSelection();
}

function refreshBookmarks(force = false) {
  const editor = state.user?.role === "editor";
  if (activeMode !== "bookmarks" || sharedBookmark || !state.meta || (!editor && !personalBookmarks())) return;
  const current = bookmarkContext;
  if (current.pending && !force) return current.pending;
  const path = videoPath() + (editor ? "/bookmark-questions" : "/bookmarks");
  const pending = request(path).then((items) => {
    if (bookmarkContext !== current || current.pending !== pending) return;
    const changed = current.error || JSON.stringify(items) !== JSON.stringify(current.items);
    current.items = items;
    current.error = "";
    if (!changed) return;
    current.overlaps = editor ? recurringRanges(items).sort((a, b) => b.count - a.count || a.start_seconds - b.start_seconds) : [];
    if (activeMode === "bookmarks" && !sharedBookmark) {
      renderTimeline();
      renderList();
    }
  }).catch((error) => {
    if (bookmarkContext !== current || current.pending !== pending) return;
    if ((error.status === 401 || error.status === 403) && current.items !== null) {
      current.items = null;
      current.overlaps = [];
      bookmarkSelection = null;
      if (activeMode === "bookmarks" && !sharedBookmark) renderTimeline();
    }
    if (current.items === null && current.error !== error.message) {
      current.error = error.message;
      if (activeMode === "bookmarks" && !sharedBookmark) renderList();
    }
  }).finally(() => {
    if (current.pending === pending) current.pending = null;
  });
  current.pending = pending;
  return pending;
}

function leaveSharedBookmark() {
  if (!sharedBookmark) return;
  sharedBookmark = null;
  const url = new URL(window.location.href);
  url.hash = "";
  history.replaceState(null, "", url);
}

async function loadSharedBookmark() {
  const token = new URLSearchParams(location.hash.slice(1)).get("bookmark");
  if (token === null) {
    if (sharedBookmark) switchTimelineMode("fragments");
    return;
  }
  if (sharedBookmark?.token === token) return;
  const shared = {token, item: null, error: ""};
  sharedBookmark = shared;
  activeMode = "bookmarks";
  renderTimeline();
  renderList();
  try {
    if (!token) throw new Error("Ссылка на закладку недоступна.");
    const snapshot = await request("/shared-bookmarks/" + encodeURIComponent(token));
    if (sharedBookmark !== shared) return;
    if (!state.videos.some((item) => item.id === snapshot.video_id)) await loadVideos();
    if (sharedBookmark !== shared) return;
    const selected = state.videos.find((item) => item.id === snapshot.video_id);
    if (!selected) throw new Error("Видео для этой закладки недоступно.");
    selectVideo(selected, true);
    shared.item = {...snapshot, id: "shared"};
    cueBookmark(shared.item);
    renderTimeline();
    renderList();
  } catch (error) {
    if (sharedBookmark !== shared) return;
    shared.error = error.status === 404 ? "Ссылка на закладку недоступна." : error.message;
    renderList();
  }
}

function openBookmarkForm(action, item = null) {
  if (!state.meta) return;
  const form = byId("bookmark-form");
  const isEdit = action === "edit";
  const isAnswer = action === "answer";
  editedBookmark = {action, item};
  form.reset();
  byId("bookmark-fields").hidden = !isEdit;
  for (const input of byId("bookmark-fields").querySelectorAll("input")) input.disabled = !isEdit;
  const text = form.elements.text;
  text.required = !isEdit;
  text.maxLength = action === "ask" ? 500 : 1000;
  text.value = isEdit ? item?.text ?? "" : isAnswer ? item.answer ?? "" : "";
  byId("bookmark-dialog-title").textContent = isEdit ?
    item ? "Редактировать закладку" : "Добавить закладку" : isAnswer ? "Ответить ученику" : "Спросить преподавателя";
  byId("bookmark-text-label").textContent = isEdit ? "Личная заметка" : isAnswer ? "Ответ" : "Текст вопроса";
  byId("bookmark-save").textContent = isEdit ? "Сохранить закладку" : isAnswer ? "Сохранить ответ" : "Отправить вопрос";
  const detail = byId("bookmark-dialog-detail");
  detail.hidden = isEdit;
  detail.textContent = isEdit ? "" : isAnswer ?
    rangeLabel(item) + " · " + item.text : "Преподаватель получит текст вопроса и границы отрезка " + rangeLabel(item) + ".";
  if (isEdit) {
    const total = state.meta.duration_seconds;
    const start = item?.start_seconds ?? Math.min(Math.floor(video.currentTime), total - 1);
    form.elements.start_seconds.max = total - 1;
    form.elements.end_seconds.max = total;
    form.elements.start_seconds.value = start;
    form.elements.end_seconds.value = item?.end_seconds ?? Math.min(start + 10, total);
    form.elements.title.value = item?.title ?? "";
  }
  showFormError("bookmark-error");
  bookmarkDialog.showModal();
  (isEdit ? form.elements.title : text).focus();
}

function bookmarkPath(id) {
  return "/bookmarks/" + encodeURIComponent(id);
}

function dialogBusy(dialog, busy) {
  for (const control of dialog.querySelectorAll("button")) control.disabled = busy;
  dialog.dataset.busy = String(busy);
}

async function saveBookmark(event) {
  event.preventDefault();
  if (bookmarkDialog.dataset.busy === "true") return;
  const context = bookmarkContext;
  const {action, item} = editedBookmark;
  const {start_seconds, end_seconds, title, text} = Object.fromEntries(new FormData(event.currentTarget));
  showFormError("bookmark-error");
  if (action === "edit" && Number(start_seconds) >= Number(end_seconds)) {
    showFormError("bookmark-error", "Конец отрезка должен быть позже начала.");
    event.currentTarget.elements.end_seconds.focus();
    return;
  }
  dialogBusy(bookmarkDialog, true);
  try {
    if (action === "edit") {
      const saved = await request(item ? bookmarkPath(item.id) : videoPath() + "/bookmarks", item ? "PUT" : "POST", {
        start_seconds: Number(start_seconds), end_seconds: Number(end_seconds), title, text
      });
      if (context !== bookmarkContext) return;
      bookmarkSelection = saved.id;
    } else if (action === "ask") {
      await request(bookmarkPath(item.id) + "/question", "POST", {text});
    } else {
      await request("/bookmark-questions/" + encodeURIComponent(item.id) + "/answer", "PUT", {text});
    }
    if (context !== bookmarkContext) return;
    bookmarkDialog.close();
    showMessage(action === "edit" ? "Закладка сохранена." : action === "ask" ? "Вопрос отправлен." : "Ответ сохранён.");
    await refreshBookmarks(true);
  } catch (error) {
    if (context === bookmarkContext) showFormError("bookmark-error", error.message);
  } finally {
    dialogBusy(bookmarkDialog, false);
  }
}

function openBookmarkRemove(item, question) {
  removedBookmark = {item, question};
  byId("bookmark-remove-title").textContent = question ? "Отозвать вопрос?" : "Удалить закладку?";
  byId("bookmark-remove-action").textContent = question ? "Отозвать вопрос" : "Удалить закладку";
  const detail = byId("bookmark-remove-detail");
  detail.textContent = question ? item.question.text : "«" + item.title + "»";
  if (!question && item.shared && item.question) detail.textContent += ". Общая ссылка и вопрос будут отозваны.";
  else if (!question && item.shared) detail.textContent += ". Общая ссылка будет отозвана.";
  else if (!question && item.question) detail.textContent += ". Вопрос будет отозван.";
  showFormError("bookmark-remove-error");
  bookmarkRemoveDialog.showModal();
}

async function removeBookmark(event) {
  event.preventDefault();
  if (bookmarkRemoveDialog.dataset.busy === "true") return;
  const context = bookmarkContext;
  const {item, question} = removedBookmark;
  showFormError("bookmark-remove-error");
  dialogBusy(bookmarkRemoveDialog, true);
  try {
    await request(bookmarkPath(item.id) + (question ? "/question" : ""), "DELETE");
    if (context !== bookmarkContext) return;
    if (!question && bookmarkSelection === item.id) bookmarkSelection = null;
    bookmarkRemoveDialog.close();
    showMessage(question ? "Вопрос отозван." : "Закладка удалена.");
    await refreshBookmarks(true);
  } catch (error) {
    if (context === bookmarkContext) showFormError("bookmark-remove-error", error.message);
  } finally {
    dialogBusy(bookmarkRemoveDialog, false);
  }
}

function clearBookmarkShare() {
  shareItem = null;
  byId("bookmark-share-url").value = "";
  byId("bookmark-copy-text").value = "";
  byId("bookmark-share-result").hidden = true;
  byId("bookmark-copy-fallback").hidden = true;
  showFormError("bookmark-share-status");
  showFormError("bookmark-share-error");
}

function updateBookmarkShareControls(shared) {
  byId("bookmark-share-create").textContent = shared ? "Заменить ссылку" : "Создать ссылку";
  byId("bookmark-share-revoke").hidden = !shared;
}

function openBookmarkShare(item) {
  clearBookmarkShare();
  shareItem = item;
  updateBookmarkShareControls(item.shared);
  bookmarkShareDialog.showModal();
}

async function copyBookmarkText() {
  const item = shareItem;
  const text = [item.title, item.text, rangeLabel(item), timeLink(item.start_seconds)].filter(Boolean).join("\n");
  try {
    await navigator.clipboard.writeText(text);
    if (shareItem === item) showFormError("bookmark-share-status", "Текст и таймкод скопированы.");
  } catch {
    if (shareItem !== item) return;
    byId("bookmark-copy-fallback").hidden = false;
    byId("bookmark-copy-text").value = text;
    byId("bookmark-copy-text").select();
  }
}

async function updateBookmarkShare(method) {
  if (bookmarkShareDialog.dataset.busy === "true") return;
  const item = shareItem;
  dialogBusy(bookmarkShareDialog, true);
  showFormError("bookmark-share-error");
  showFormError("bookmark-share-status");
  try {
    const result = await request(bookmarkPath(item.id) + "/share", method);
    if (item !== shareItem) return;
    const shared = method === "POST";
    updateBookmarkShareControls(shared);
    byId("bookmark-share-result").hidden = !shared;
    byId("bookmark-share-url").value = shared ? new URL(result.url, location.origin).href : "";
    if (shared) byId("bookmark-share-url").focus();
    else showFormError("bookmark-share-status", "Ссылка отозвана.");
    await refreshBookmarks(true);
  } catch (error) {
    if (item === shareItem) showFormError("bookmark-share-error", error.message);
  } finally {
    dialogBusy(bookmarkShareDialog, false);
  }
}

async function copyField(input, status, message) {
  const value = input.value;
  try {
    await navigator.clipboard.writeText(value);
    if (input.value === value) showFormError(status, message);
  } catch {
    if (input.value === value) input.select();
  }
}

function clearAccountDialog() {
  byId("account-form").reset();
  byId("created-login").value = byId("created-password").value = "";
  byId("account-fields").hidden = false;
  byId("account-credentials").hidden = true;
  showFormError("account-status");
  showFormError("account-error");
}

async function createPersonalAccount(event) {
  event.preventDefault();
  if (accountDialog.dataset.busy === "true" || !byId("account-fields").contains(event.submitter)) return;
  const user = state.user;
  const input = Object.fromEntries(new FormData(event.currentTarget));
  dialogBusy(accountDialog, true);
  showFormError("account-error");
  try {
    const account = await request("/accounts", "POST", input);
    if (state.user !== user || !accountDialog.open) return;
    byId("account-fields").hidden = true;
    byId("account-credentials").hidden = false;
    byId("created-login").value = account.login;
    byId("created-password").value = account.password;
    byId("created-password").focus();
  } catch (error) {
    if (state.user === user) showFormError("account-error", error.message);
  } finally {
    dialogBusy(accountDialog, false);
  }
}

function initializeBookmarks() {
  for (const mode of modeButtons) {
    mode.addEventListener("click", () => switchTimelineMode(mode.dataset.mode));
  }
  for (const dialog of [bookmarkDialog, bookmarkShareDialog, bookmarkRemoveDialog, accountDialog]) {
    dialog.addEventListener("cancel", (event) => {
      if (dialog.dataset.busy === "true") event.preventDefault();
    });
  }
  byId("bookmark-form").addEventListener("submit", saveBookmark);
  bookmarkDialog.addEventListener("close", () => {
    editedBookmark = null;
    byId("bookmark-form").reset();
    byId("bookmark-dialog-detail").textContent = "";
  });
  byId("bookmark-remove-form").addEventListener("submit", removeBookmark);
  bookmarkRemoveDialog.addEventListener("close", () => {
    removedBookmark = null;
    byId("bookmark-remove-detail").textContent = "";
  });
  bookmarkShareDialog.addEventListener("close", clearBookmarkShare);
  byId("bookmark-copy").addEventListener("click", copyBookmarkText);
  byId("bookmark-share-create").addEventListener("click", () => updateBookmarkShare("POST"));
  byId("bookmark-share-revoke").addEventListener("click", () => updateBookmarkShare("DELETE"));
  byId("bookmark-share-copy").addEventListener("click", () =>
    copyField(byId("bookmark-share-url"), "bookmark-share-status", "Ссылка скопирована."));

  byId("account-open").addEventListener("click", () => {
    clearAccountDialog();
    accountDialog.showModal();
  });
  accountDialog.addEventListener("close", clearAccountDialog);
  byId("account-form").addEventListener("submit", createPersonalAccount);
  byId("account-copy").addEventListener("click", async () => {
    const login = byId("created-login").value;
    const password = byId("created-password");
    try {
      await navigator.clipboard.writeText("Логин: " + login + "\nПароль: " + password.value);
      if (accountDialog.open) showFormError("account-status", "Логин и пароль скопированы.");
    } catch {
      if (accountDialog.open) password.select();
    }
  });
  window.addEventListener("hashchange", loadSharedBookmark);
  loadSharedBookmark();
}
