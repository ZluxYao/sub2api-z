"use strict";
// Read-only counterpart of the host's OpenAI quota scheduling checks.
(function(root) {
  const number = value => (typeof value === "number" || typeof value === "string" && value.trim()) && Number.isFinite(Number(value)) ? Number(value) : 0;
  const bool = value => typeof value === "number" ? value !== 0 : value === true || ["1","t","T","TRUE","true","True"].includes(typeof value === "string" ? value.trim() : "");
  const threshold = value => Math.max(0, Math.min(1, number(value)));
  function utilization(extra, window, now) {
    const used = number(extra[`codex_${window}_used_percent`]);
    if (used <= 0) return 0;
    const updated = Date.parse(extra.codex_usage_updated_at);
    let reset = Date.parse(extra[`codex_${window}_reset_at`]);
    const seconds = Math.trunc(number(extra[`codex_${window}_reset_after_seconds`]));
    if (!Number.isFinite(reset) && seconds > 0 && Number.isFinite(updated)) reset = updated + seconds * 1000;
    if (reset <= now || now - updated >= 2 * 3600000 && !(reset > now)) return 0;
    return used / 100;
  }
  function quotaState(row, defaults, now = Date.now()) {
    const extra = row.extra || {}, used = {}, reached = [], unknown = [];
    for (const window of ["5h", "7d"]) {
      used[window] = utilization(extra, window, now);
      if (!used[window] || bool(extra[`auto_pause_${window}_disabled`])) continue;
      const own = threshold(extra[`auto_pause_${window}_threshold`]);
      if (!own && !defaults) { unknown.push(window); continue; }
      const limit = own || threshold(defaults?.[`default_threshold_${window}`]);
      if (limit > 0 && used[window] >= limit) reached.push(window);
    }
    // When automatic reset credits are enabled, the host may allow usage until
    // its reset threshold, but only with a fresh confirmed available credit.
    if (!row.is_shadow && bool(extra.auto_reset_credit_enabled)) {
      const resetReached = ["5h", "7d"].filter(window => {
        const raw = number(extra[`auto_reset_credit_${window}_threshold`]);
        return used[window] >= (raw >= 0.001 && raw <= 1 ? raw : 1);
      });
      if (resetReached.length) return {blocked:true, unknown:false, windows:resetReached};
      const credit = extra.codex_auto_reset_credit_state;
      const checked = Date.parse(credit?.checked_at);
      if (credit?.status === "available" && number(credit.available_count) > 0 && Number.isFinite(checked) && now - checked < 10 * 60000)
        return {blocked:false, unknown:false, windows:[]};
    }
    return {blocked:reached.length > 0, unknown:!reached.length && unknown.length > 0, windows:reached};
  }
  // 7-day used share and the share at which the host stops scheduling (1 = no stop).
  function sevenDay(row, defaults, now = Date.now()) {
    const extra = row.extra || {}, used = utilization(extra, "7d", now);
    if (bool(extra.auto_pause_7d_disabled)) return {used, limit:1, limit_known:true};
    const own = threshold(extra.auto_pause_7d_threshold);
    if (own) return {used, limit:own, limit_known:true};
    if (!defaults) return {used, limit:1, limit_known:false};
    return {used, limit:threshold(defaults.default_threshold_7d) || 1, limit_known:true};
  }
  // The account's own auto-pause thresholds (0 = follow the ops default) and per-window off switches.
  function pauseOf(row) {
    const extra = row?.extra || {}, out = {};
    for (const window of ["5h", "7d"]) out[window] = {own:threshold(extra[`auto_pause_${window}_threshold`]), off:bool(extra[`auto_pause_${window}_disabled`])};
    return out;
  }
  const api = {quotaState, sevenDay, pauseOf};
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.monitorConcurrency = api;
})(typeof window !== "undefined" ? window : globalThis);
