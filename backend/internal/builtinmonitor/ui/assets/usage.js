"use strict";
(() => {
  const node = (tag, text, cls) => {
    const element = document.createElement(tag);
    if (text !== undefined) element.textContent = text;
    if (cls) element.className = cls;
    return element;
  };
  function windowView(window, now = Date.now()) {
    const known =
      !!window &&
      !window.utilization_unknown &&
      typeof window.utilization === "number" &&
      Number.isFinite(window.utilization) &&
      window.utilization >= 0;
    const used = known ? window.utilization : 0;
    const resetAt = window?.resets_at ? Date.parse(window.resets_at) : NaN;
    let reset = "";
    if (known && Number.isFinite(resetAt)) {
      const minutes = Math.floor((resetAt - now) / 60000);
      reset =
        minutes <= 0
          ? used > 0
            ? "待刷新"
            : "现在"
          : minutes >= 1440
            ? `${Math.floor(minutes / 1440)}天 ${Math.floor(minutes / 60) % 24}时`
            : minutes >= 60
              ? `${Math.floor(minutes / 60)}时 ${minutes % 60}分`
              : `${minutes}分`;
    } else if (known && used === 0) reset = "现在";
    return {
      known,
      width: known ? Math.min(100, used) : 0,
      percent: known
        ? Math.round(used) > 999
          ? ">999%"
          : `${Math.round(used)}%`
        : "—",
      tone: !known
        ? "unknown"
        : used >= 90
          ? "red"
          : used >= 75
            ? "amber"
            : "green",
      reset,
    };
  }
  function compact(value = 0, allowBillions = true) {
    if (allowBillions && value >= 1e9) return (value / 1e9).toFixed(1) + "B";
    if (value >= 1e6) return (value / 1e6).toFixed(1) + "M";
    if (value >= 1e3) return (value / 1e3).toFixed(1) + "K";
    return String(value);
  }
  function hasStats(window) {
    return window?.window_stats?.requests > 0 || window?.window_stats?.tokens > 0;
  }
  function appendStats(td, window, key) {
    if (!hasStats(window)) return;
    const stats = window.window_stats;
    const line = node("div", undefined, "quota-stats");
    const chip = (text, title) => {
      const tag = node("span", text);
      tag.title = title;
      line.append(tag);
    };
    chip(compact(stats.requests, false) + " req", "请求数");
    chip(compact(stats.tokens), "Token 数");
    if (Number.isFinite(stats.cost)) chip("A $" + stats.cost.toFixed(2), "账号计费");
    if (Number.isFinite(stats.user_cost)) chip("U $" + stats.user_cost.toFixed(2), "用户计费");
    if (key === "seven_day" && !window.utilization_unknown && window.utilization > 0 && stats.cost > 0) {
      const estimate = (stats.cost * 100) / window.utilization;
      if (Number.isFinite(estimate)) chip("预计总费用 $" + estimate.toFixed(2), "按当前费用和使用率估算用满 7 天窗口的总费用");
    }
    td.append(line);
  }
  window.monitorUsage = {
    windowView,
    create({ bridge, onChange, limits, saveLimit }) {
      const cache = new Map();
      let alive = true;
      // Auto-pause limit markers: drafts while dragging or saving, keyed "id:window".
      const drafts = new Map();
      const windowKey = { five_hour: "5h", seven_day: "7d" };
      function limitView(id, w) {
        const info = limits?.(id);
        if (!info?.pause?.[w]) return null;
        const { own, off } = info.pause[w],
          def = Number(info.defaults?.[`default_threshold_${w}`]) || 0,
          draft = drafts.get(id + ":" + w);
        const value = draft ? draft.value : own || def;
        return { own, off, def, value, draft, defaultsKnown: !!info.defaults };
      }
      function paintLimit(el) {
        const id = Number(el.dataset.limitId), w = el.dataset.limitWindow,
          v = limitView(id, w);
        el.hidden = !v || v.off;
        if (el.hidden) return;
        const pct = Math.round((v.value || 1) * 100);
        el.style.left = (v.value ? Math.min(100, pct) : 100) + "%";
        el.dataset.unset = String(!v.value);
        el.dataset.saving = String(!!v.draft?.saving);
        el.dataset.own = String(!!(v.draft ? true : v.own));
        el.setAttribute("aria-valuenow", String(v.value ? pct : 100));
        el.setAttribute("aria-valuetext", v.value ? `停调 ${pct}%` : "未设置停调");
        el.querySelector(".quota-limit-tip").textContent = v.value ? pct + "%" : "—";
        el.title = v.value
          ? `${w} 用到 ${pct}% 自动停调（${v.draft ? "未保存" : v.own ? "账号自设" : "跟随原版默认"}）\n拖动调整，松开立即保存到原版账号；方向键微调`
          : `${w} 未设置停调${v.defaultsKnown ? "（原版默认为 0）" : "（默认值未读到）"}\n拖动设置这个账号的停调阈值`;
      }
      function paint() {
        document.querySelectorAll("[data-limit-id]").forEach(paintLimit);
      }
      async function commit(id, w) {
        const key = id + ":" + w, d = drafts.get(key);
        if (!d || d.saving) return;
        clearTimeout(d.timer);
        d.timer = null;
        const v = limitView(id, w);
        if (!d.dragging && Math.abs(d.value - (v.own || v.def)) < 0.0005) { drafts.delete(key); paint(); return; }
        if (d.dragging) return;
        d.saving = true;
        paint();
        try { await saveLimit(id, w, d.value, v.own); } catch { /* saveLimit reports the error; the marker returns to the saved value. */ }
        drafts.delete(key);
        paint();
      }
      function limitMarker(id, key, track) {
        const w = windowKey[key],
          el = node("span", undefined, "quota-limit");
        el.append(node("span", "", "quota-limit-tip"));
        el.dataset.limitId = String(id);
        el.dataset.limitWindow = w;
        el.tabIndex = 0;
        el.setAttribute("role", "slider");
        el.setAttribute("aria-label", `${w} 停调阈值`);
        el.setAttribute("aria-valuemin", "1");
        el.setAttribute("aria-valuemax", "100");
        const set = (value, dragging) => {
          const key2 = id + ":" + w, old = drafts.get(key2) || {};
          if (old.saving) return;
          drafts.set(key2, { ...old, value: Math.min(1, Math.max(0.01, Math.round(value * 100) / 100)), dragging });
          paint();
        };
        const at = (x) => { const r = track.getBoundingClientRect(); return r.width ? (x - r.left) / r.width : 0; };
        el.addEventListener("pointerdown", (ev) => {
          if (drafts.get(id + ":" + w)?.saving || ev.button > 0) return;
          ev.preventDefault();
          el.setPointerCapture?.(ev.pointerId);
          el.focus({ preventScroll: true });
          set(at(ev.clientX), true);
        });
        el.addEventListener("pointermove", (ev) => {
          if (drafts.get(id + ":" + w)?.dragging) set(at(ev.clientX), true);
        });
        const end = () => {
          const d = drafts.get(id + ":" + w);
          if (!d?.dragging) return;
          d.dragging = false;
          commit(id, w);
        };
        el.addEventListener("pointerup", end);
        el.addEventListener("pointercancel", end);
        el.addEventListener("lostpointercapture", end);
        el.addEventListener("keydown", (ev) => {
          const step = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1 }[ev.key];
          if (!step) return;
          ev.preventDefault();
          const v = limitView(id, w);
          if (!v || v.draft?.saving) return;
          set((v.value || 1) + step * (ev.shiftKey ? 0.05 : 0.01), false);
          const d = drafts.get(id + ":" + w);
          clearTimeout(d.timer);
          d.timer = setTimeout(() => commit(id, w), 700);
        });
        paintLimit(el);
        return el;
      }
      function cell(account) {
        const td = node("td", undefined, "usage-cell");
        if (!bridge.accounts) {
          td.append(node("span", "独立页面可查看", "meta"));
          return td;
        }
        const entry = cache.get(account.id),
          data = entry?.data;
        for (const [key, label] of [
          ["five_hour", "5h"],
          ["seven_day", "7d"],
        ]) {
          const view = windowView(data?.[key]),
            row = node("div", undefined, "quota-row");
          const track = node("span", undefined, "quota-track"),
            fill = node("span", undefined, "quota-fill " + view.tone);
          fill.style.width = view.width + "%";
          track.append(fill);
          if (limits) track.append(limitMarker(account.id, key, track));
          track.setAttribute("role", "img");
          track.setAttribute(
            "aria-label",
            `${label}已用额度 ${view.known ? view.percent : "未知"}`,
          );
          row.append(
            node("span", label, "quota-label " + key),
            track,
            node("span", view.percent, "quota-percent"),
            node("span", view.reset, "quota-reset"),
          );
          row.title = view.known
            ? `${label}已用 ${view.percent}${data[key].resets_at ? "；重置时间 " + new Date(data[key].resets_at).toLocaleString("zh-CN") : ""}`
            : `${label}额度未知`;
          appendStats(td, data?.[key], key);
          td.append(row);
        }
        const footer = node("div", undefined, "quota-footer");
        const observed =
          data?.updated_at && Number.isFinite(Date.parse(data.updated_at));
        const hasObservation = [data?.five_hour, data?.seven_day].some(
          (w) => windowView(w).known,
        );
        const caption =
          !entry || entry.pending
            ? "读取中…"
            : entry?.error
              ? hasObservation
                ? "刷新失败 · 保留旧值"
                : "额度读取失败"
              : !hasObservation
                ? "暂无额度观测"
                : observed
                  ? "观测 " +
                    new Date(data.updated_at).toLocaleTimeString("zh-CN", {
                      hour12: false,
                      hour: "2-digit",
                      minute: "2-digit",
                    })
                  : "观测时间未知";
        const hint = node(
          "span",
          caption,
          "meta" + (entry?.error ? " quota-warning" : ""),
        );
        hint.title =
          entry?.error ||
          (observed
            ? new Date(data.updated_at).toLocaleString("zh-CN")
            : "已用比例与原版账号管理一致");
        const button = node("button", "↻", "text-button quota-refresh");
        button.type = "button";
        button.setAttribute("aria-label", "刷新额度 " + account.name);
        button.title = "重新查询此账号额度";
        button.disabled = !!entry?.pending;
        button.addEventListener("click", () => {
          ensure([account.id], true);
          onChange();
        });
        footer.append(hint, button);
        td.append(footer);
        return td;
      }
      // Mark every queued ID immediately so status polling cannot duplicate a request.
      async function ensure(ids, force = false) {
        if (!alive || !bridge.accounts) return;
        const now = Date.now();
        const needed = [...new Set(ids)].filter((id) => {
          const old = cache.get(id);
          return !old?.pending && (force || !old || old.next <= now);
        });
        for (const id of needed)
          cache.set(id, { ...cache.get(id), pending: true });
        for (let offset = 0; alive && offset < needed.length; offset += 20) {
          const batch = needed.slice(offset, offset + 20);
          try {
            const response = await bridge.request("account.usage", {
              account_ids: batch,
              force,
            });
            if (!alive) return;
            for (const id of batch) {
              const data = response.usage?.[String(id)],
                old = cache.get(id);
              const error =
                response.errors?.[String(id)] ||
                data?.error ||
                (!data ? "未返回额度数据" : "");
              const useful = [data?.five_hour, data?.seven_day].some(
                (w) => windowView(w).known || hasStats(w),
              );
              cache.set(id, {
                data: useful || !error ? data : old?.data,
                error,
                pending: false,
                next: Date.now() + (error ? 60000 : 300000),
              });
            }
          } catch (error) {
            if (!alive) return;
            for (const id of batch)
              cache.set(id, {
                ...cache.get(id),
                error: error.message,
                pending: false,
                next: Date.now() + 60000,
              });
          }
          if (alive) onChange();
        }
      }
      const stop = () => {
        alive = false;
        cache.clear();
      };
      addEventListener("pagehide", stop);
      addEventListener("monitor.auth-lost", stop);
      return { cell, ensure, data: (id) => cache.get(id)?.data, paint,
        busy: () => [...drafts.values()].some((d) => d.dragging || d.saving || d.timer) };
    },
  };
})();
