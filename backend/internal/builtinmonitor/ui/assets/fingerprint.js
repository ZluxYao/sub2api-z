"use strict";
(() => {
  const defaults = {
    enabled: false,
    platform: "linux",
    template_id: "",
    originator: "auto",
    version: "auto",
    user_agent: "",
    tls_profile: "rustls",
    client_features: false,
    purify_on_switch: true,
    templates: [],
    accounts: {},
  };

  const VERSION_RE = /^[0-9]+(\.[0-9]+){1,3}(-[0-9A-Za-z.]+)?$/;
  const TEMPLATE_ID_RE = /^[A-Za-z0-9_-]{1,64}$/;
  const MIN_VERSION = "0.144.0";
  const LINUX_BASELINE_VERSION = "0.180.0";
  const DESKTOP_BASELINE_VERSION = "0.179.0-alpha.5.1";
  const MACOS_APP_VERSION = "26.1215.41732";
  const WINDOWS_APP_VERSION = "26.1215.41732";
  const UA_OS_CLAUSE_RE = /\(([^()]+;\s*[^()]+)\)/;
  const VALID_ORIGINATORS = ["auto", "Codex Desktop", "codex_work_desktop", "codex-tui", "codex_cli_rs"];
  const VALID_PLATFORMS = ["linux", "macos", "windows"];
  const VALID_TLS = ["rustls", "chrome", "off"];

  const node = (tag, text, cls) => {
    const e = document.createElement(tag);
    if (text !== undefined) e.textContent = text;
    if (cls) e.className = cls;
    return e;
  };

  function compareSemver(a, b) {
    const parts = s => String(s || "").split("-")[0].split(".").map(x => parseInt(x, 10) || 0);
    const pa = parts(a), pb = parts(b);
    for (let i = 0; i < 4; i++) {
      const da = pa[i] || 0, db = pb[i] || 0;
      if (da !== db) return da < db ? -1 : 1;
    }
    return 0;
  }

  function splitProductToken(ua) {
    const s = String(ua || "").trim();
    if (!s) return null;
    const paren = s.indexOf("(");
    const head = (paren >= 0 ? s.slice(0, paren) : s).trim();
    const slash = head.indexOf("/");
    if (slash <= 0 || slash >= head.length - 1) return null;
    const name = head.slice(0, slash).trim();
    const ver = head.slice(slash + 1).trim().split(/\s+/)[0] || "";
    if (!name || !ver) return null;
    return { name, version: ver };
  }

  function normalizePlatform(raw) {
    const v = String(raw || "").trim().toLowerCase();
    if (v === "macos" || v === "mac" || v === "darwin") return "macos";
    if (v === "windows" || v === "win" || v === "win32") return "windows";
    return "linux";
  }

  function normalizeRule(raw) {
    const r = raw || {};
    const mode = String(r.mode || "inherit").trim().toLowerCase() || "inherit";
    const platform = String(r.platform || "").trim().toLowerCase();
    const template_id = String(r.template_id || "").trim();
    const originator = String(r.originator || "").trim();
    const tls_profile = String(r.tls_profile || "").trim().toLowerCase();
    const out = { mode };
    if (platform) out.platform = platform;
    if (template_id) out.template_id = template_id;
    if (originator) out.originator = originator;
    if (tls_profile) out.tls_profile = tls_profile;
    return out;
  }

  function isRuleEmpty(rule) {
    const r = normalizeRule(rule);
    return r.mode === "inherit" && !r.platform && !r.template_id && !r.originator && !r.tls_profile;
  }

  function normalized(raw) {
    const src = raw || {};
    const c = { ...defaults, ...src };
    c.enabled = Boolean(c.enabled);
    c.platform = normalizePlatform(c.platform || defaults.platform);
    c.template_id = String(c.template_id || "").trim();
    c.originator = String(c.originator || defaults.originator).trim() || defaults.originator;
    const v = String(c.version || "").trim();
    c.version = !v || v.toLowerCase() === "auto" ? "auto" : v;
    const ua = String(c.user_agent || "").trim();
    c.user_agent = ua.toLowerCase() === "auto" ? "" : ua;
    c.tls_profile = String(c.tls_profile || defaults.tls_profile).trim().toLowerCase() || defaults.tls_profile;
    c.client_features = Boolean(c.client_features);
    c.purify_on_switch = src && Object.hasOwn(src, "purify_on_switch") ? Boolean(src.purify_on_switch) : defaults.purify_on_switch;
    c.templates = Array.isArray(src.templates)
      ? src.templates.map(t => ({
          id: String(t?.id || "").trim(),
          name: String(t?.name || "").trim(),
          platform: String(t?.platform || "linux").trim().toLowerCase() || "linux",
          originator: String(t?.originator || "").trim(),
          version: String(t?.version || "").trim(),
          user_agent: String(t?.user_agent || "").trim(),
          app_version: String(t?.app_version || "").trim(),
          vary_by_account: t && Object.hasOwn(t, "vary_by_account") ? Boolean(t.vary_by_account) : true,
          tls_profile: String(t?.tls_profile || "").trim().toLowerCase(),
          beta_features: String(t?.beta_features || "").trim(),
          exclude: String(t?.exclude || "").trim(),
          exclude_stream_fields: String(t?.exclude_stream_fields || "").trim(),
          accept_encoding: String(t?.accept_encoding || "").trim(),
          extra_headers: t?.extra_headers && typeof t.extra_headers === "object" ? { ...t.extra_headers } : undefined,
          source_key_label: String(t?.source_key_label || "").trim(),
          captured_at: String(t?.captured_at || "").trim(),
        }))
      : [];
    const accounts = {};
    if (src.accounts && typeof src.accounts === "object") {
      for (const [id, rule] of Object.entries(src.accounts)) {
        const nr = normalizeRule(rule);
        if (!isRuleEmpty(nr)) accounts[String(id).trim()] = nr;
      }
    }
    c.accounts = accounts;
    return c;
  }

  function compactForSave(raw) {
    const c = normalized(raw);
    const out = {
      enabled: c.enabled,
      platform: c.platform,
      originator: c.originator,
      version: c.version,
      tls_profile: c.tls_profile,
      client_features: c.client_features,
      purify_on_switch: c.purify_on_switch,
    };
    if (c.template_id) out.template_id = c.template_id;
    if (c.user_agent) out.user_agent = c.user_agent;
    if (c.templates.length) {
      out.templates = c.templates.map(t => {
        const item = { id: t.id, name: t.name, platform: t.platform, user_agent: t.user_agent, vary_by_account: t.vary_by_account !== false };
        for (const k of ["originator", "version", "app_version", "tls_profile", "beta_features", "exclude", "exclude_stream_fields", "accept_encoding", "source_key_label", "captured_at"]) {
          if (t[k]) item[k] = t[k];
        }
        if (t.extra_headers && Object.keys(t.extra_headers).length) item.extra_headers = t.extra_headers;
        return item;
      });
    }
    if (Object.keys(c.accounts).length) out.accounts = c.accounts;
    return out;
  }

  function checkSafeHeaderVal(label, v, maxLen) {
    if (v.length > maxLen) throw Error(`请求指纹：${label}不能超过 ${maxLen} 字符`);
    for (let i = 0; i < v.length; i++) {
      const code = v.charCodeAt(i);
      if (code < 0x20 || code === 0x7f) throw Error(`请求指纹：${label}包含非法控制字符`);
    }
  }

  function validate(raw) {
    if (!raw) return;
    if (raw.platform !== undefined && String(raw.platform).trim() !== "") {
      const p = String(raw.platform).trim().toLowerCase();
      if (!VALID_PLATFORMS.includes(p)) {
        throw Error("请求指纹：默认模拟平台仅支持 linux、macos 或 windows");
      }
    }
    const c = normalized(raw);
    if (!VALID_PLATFORMS.includes(c.platform)) {
      throw Error("请求指纹：默认模拟平台仅支持 linux、macos 或 windows");
    }
    if (!VALID_ORIGINATORS.includes(c.originator)) {
      throw Error("请求指纹：客户端身份无效（支持 auto、Codex Desktop、codex_work_desktop、codex-tui、codex_cli_rs）");
    }
    if (c.version !== "auto") {
      if (c.version.length > 64 || !VERSION_RE.test(c.version)) {
        throw Error("请求指纹：版本号格式无效（留空或填 auto 跟随宿主，或填写如 0.179.0-alpha.5.1 / 0.180.0）");
      }
      if (compareSemver(c.version, MIN_VERSION) < 0) {
        throw Error("请求指纹：版本号不能低于 " + MIN_VERSION);
      }
    }
    if (c.user_agent) checkSafeHeaderVal("自定义 User-Agent", c.user_agent, 256);
    if (!VALID_TLS.includes(c.tls_profile)) throw Error("请求指纹：TLS 指纹模式无效");
    if (c.templates.length > 32) throw Error("请求指纹：自定义指纹模板最多保留 32 个");
    const ids = new Set();
    for (const t of c.templates) {
      if (!TEMPLATE_ID_RE.test(t.id)) throw Error("请求指纹：模板 ID 格式无效");
      if (ids.has(t.id)) throw Error(`请求指纹：存在重复的模板 ID「${t.id}」`);
      ids.add(t.id);
      if (!t.name || [...t.name].length > 48) throw Error("请求指纹：模板名称须为 1–48 个字符");
      if (!t.user_agent) throw Error(`请求指纹：模板「${t.name}」缺少 User-Agent`);
      checkSafeHeaderVal("模板 User-Agent", t.user_agent, 256);
      if (t.tls_profile && !VALID_TLS.includes(t.tls_profile)) throw Error(`请求指纹：模板「${t.name}」TLS 模式无效`);
    }
    if (c.template_id && !ids.has(c.template_id)) throw Error("请求指纹：全局所选模板不存在");
    for (const [idStr, rule] of Object.entries(c.accounts)) {
      if (!/^[1-9][0-9]*$/.test(idStr)) throw Error("请求指纹：单账号规则包含无效账号 ID");
      if (!["inherit", "on", "off"].includes(rule.mode)) throw Error(`请求指纹：账号 #${idStr} 的启用模式无效`);
      if (rule.platform && !VALID_PLATFORMS.includes(rule.platform)) throw Error(`请求指纹：账号 #${idStr} 的模拟平台无效`);
      if (rule.template_id && !ids.has(rule.template_id)) throw Error(`请求指纹：账号 #${idStr} 引用的指纹模板不存在`);
      if (rule.originator && !VALID_ORIGINATORS.includes(rule.originator)) throw Error(`请求指纹：账号 #${idStr} 的客户端身份无效`);
      if (rule.tls_profile && !VALID_TLS.includes(rule.tls_profile)) throw Error(`请求指纹：账号 #${idStr} 的 TLS 模式无效`);
    }
  }

  const platformLabel = p => ({
    macos: "macOS（Codex Desktop）",
    windows: "Windows（Codex Desktop）",
    linux: "Linux（vm2api）",
    custom: "自定义",
  }[p] || p);

  const platformShort = p => ({
    macos: "macOS",
    windows: "Windows",
    linux: "Linux",
    custom: "自定义",
  }[p] || p);

  const tlsLabel = mode => ({
    rustls: "官方 Codex（rustls 0.23）",
    chrome: "Chrome（uTLS）",
    off: "关闭（Go 默认 TLS）",
  }[mode] || mode);

  function defaultOriginator(platform) {
    return platform === "macos" || platform === "windows" ? "Codex Desktop" : "codex-tui";
  }

  function defaultVersion(platform) {
    return platform === "macos" || platform === "windows" ? DESKTOP_BASELINE_VERSION : LINUX_BASELINE_VERSION;
  }

  function resolveForAccount(rawConfig, accountID, overrideRule) {
    const c = normalized(rawConfig);
    const rule = normalizeRule(overrideRule !== undefined ? overrideRule : c.accounts[String(accountID)] || {});
    const active = rule.mode === "on" ? true : rule.mode === "off" ? false : c.enabled;
    const source = rule.mode === "on" ? "account_on" : rule.mode === "off" ? "account_off" : (c.enabled ? "global_on" : "global_off");
    let template = null;
    let platform = c.platform;
    if (rule.template_id) {
      template = c.templates.find(t => t.id === rule.template_id) || null;
      if (template) platform = normalizePlatform(template.platform);
    } else if (rule.platform) {
      platform = normalizePlatform(rule.platform);
    } else if (c.template_id) {
      template = c.templates.find(t => t.id === c.template_id) || null;
      if (template) platform = normalizePlatform(template.platform);
    }
    const eff = { ...c, platform, template_id: template ? template.id : "" };
    if (template) {
      eff.user_agent = template.user_agent;
      if (template.originator) eff.originator = template.originator;
      if (template.version) eff.version = template.version;
      if (template.tls_profile) eff.tls_profile = template.tls_profile;
    } else if (rule.platform && rule.platform !== c.platform && !rule.originator) {
      eff.user_agent = "";
      eff.originator = "auto";
    }
    if (rule.originator) eff.originator = rule.originator;
    if (rule.tls_profile) eff.tls_profile = rule.tls_profile;
    return { active, source, platform, template, config: eff, rule };
  }

  function varyTemplateUA(rawUA, profile, tplPlatform) {
    if (!rawUA || !profile || tplPlatform === "custom") return rawUA;
    if (!profile.os_name || !profile.os_version || !profile.machine) return rawUA;
    if (!UA_OS_CLAUSE_RE.test(rawUA)) return rawUA;
    return rawUA.replace(UA_OS_CLAUSE_RE, `(${profile.os_name} ${profile.os_version}; ${profile.machine})`);
  }

  function previewIdentity(raw, profile) {
    const c = normalized(raw);
    const tpl = c.template_id ? c.templates.find(t => t.id === c.template_id) : null;
    const platform = tpl ? normalizePlatform(tpl.platform) : normalizePlatform(profile?.platform || c.platform);
    let uaOverride = tpl?.user_agent || c.user_agent;
    if (tpl && tpl.vary_by_account !== false && profile) {
      uaOverride = varyTemplateUA(uaOverride, profile, tpl.platform);
    }
    const rawVer = (tpl?.version || c.version || "auto").trim();
    const ver = !rawVer || rawVer.toLowerCase() === "auto" ? defaultVersion(platform) : rawVer;
    const rawOrig = (tpl?.originator || c.originator || "auto").trim();
    const origFallback = rawOrig === "auto" || !rawOrig ? defaultOriginator(platform) : rawOrig;

    if (uaOverride) {
      const tok = splitProductToken(uaOverride);
      if (tok) {
        const orig = (tpl && rawOrig && rawOrig !== "auto") ? rawOrig : tok.name;
        return { ua: uaOverride, originator: orig, version: tok.version || ver, platform, templateName: tpl?.name || "" };
      }
      return { ua: uaOverride, originator: origFallback, version: ver, platform, templateName: tpl?.name || "" };
    }

    const uaProduct = origFallback === "codex_work_desktop" ? "Codex Desktop" : origFallback;

    if (platform === "macos") {
      const osVer = profile?.os_version || "27.2.1";
      const arch = profile?.machine || "arm64";
      const term = profile?.term || "unknown";
      const appVer = profile?.app_version || MACOS_APP_VERSION;
      const base = `${uaProduct}/${ver} (Mac OS ${osVer}; ${arch}) ${term}`;
      const ua = origFallback === "Codex Desktop" || origFallback === "codex_work_desktop"
        ? `${base} (Codex Desktop; ${appVer})`
        : origFallback === "codex-tui" ? `${base} (${origFallback}; ${ver})` : base;
      return { ua, originator: origFallback, version: ver, platform, templateName: "" };
    }
    if (platform === "windows") {
      const osVer = profile?.os_version || "10.0.26300";
      const arch = profile?.machine || "x86_64";
      const term = profile?.term || "unknown";
      const appVer = profile?.app_version || WINDOWS_APP_VERSION;
      const base = `${uaProduct}/${ver} (Windows ${osVer}; ${arch}) ${term}`;
      const ua = origFallback === "Codex Desktop" || origFallback === "codex_work_desktop"
        ? `${base} (Codex Desktop; ${appVer})`
        : origFallback === "codex-tui" ? `${base} (${origFallback}; ${ver})` : base;
      return { ua, originator: origFallback, version: ver, platform, templateName: "" };
    }
    const osName = profile?.os_name || "Ubuntu";
    const osVer = profile?.os_version || "24.04.2";
    const arch = profile?.machine || "x86_64";
    const term = profile?.term || "xterm-256color";
    const base = `${uaProduct}/${ver} (${osName} ${osVer}; ${arch}) ${term}`;
    const ua = origFallback === "codex-tui"
      ? `${base} (${origFallback}; ${ver})`
      : (origFallback === "Codex Desktop" || origFallback === "codex_work_desktop")
        ? `${base} (Codex Desktop; ${MACOS_APP_VERSION})`
        : base;
    return { ua, originator: origFallback, version: ver, platform, templateName: "" };
  }

  // Unified preset selector options for「添加账号」and「添加账号默认参数」.
  function presetOptions(rawConfig) {
    const c = normalized(rawConfig);
    const globalDesc = c.enabled
      ? (c.template_id
          ? `全局已启用 · ${c.templates.find(t => t.id === c.template_id)?.name || "模板"}`
          : `全局已启用 · ${platformShort(c.platform)}`)
      : "全局未启用";
    const opts = [
      ["inherit", `跟随全局（${globalDesc}）`],
      ["on:macos", "单独开启 · macOS（Codex Desktop）"],
      ["on:windows", "单独开启 · Windows（Codex Desktop）"],
      ["on:linux", "单独开启 · Linux（vm2api）"],
    ];
    for (const t of c.templates) {
      opts.push([`on:tpl:${t.id}`, `单独开启 · 模板「${t.name}」`]);
    }
    opts.push(["off", "单独关闭（不使用指纹）"]);
    return opts;
  }

  function formatPresetValue(rule) {
    const r = normalizeRule(rule);
    if (r.mode === "off") return "off";
    if (r.mode === "on") {
      if (r.template_id) return `on:tpl:${r.template_id}`;
      return `on:${normalizePlatform(r.platform || "linux")}`;
    }
    return "inherit";
  }

  function parsePresetValue(val) {
    const s = String(val || "inherit").trim();
    if (s === "off") return { mode: "off", platform: "", template_id: "" };
    if (s.startsWith("on:tpl:")) return { mode: "on", platform: "", template_id: s.slice("on:tpl:".length) };
    if (s.startsWith("on:")) return { mode: "on", platform: normalizePlatform(s.slice(3)), template_id: "" };
    return { mode: "inherit", platform: "", template_id: "" };
  }

  function ruleSummary(rawConfig, rule) {
    const c = normalized(rawConfig);
    const r = normalizeRule(rule);
    if (r.mode === "off") return "单独关闭";
    if (r.mode === "on") {
      if (r.template_id) {
        const tpl = c.templates.find(t => t.id === r.template_id);
        return `单独开启 · 模板「${tpl?.name || r.template_id}」`;
      }
      return `单独开启 · ${platformShort(r.platform || c.platform)}`;
    }
    if (r.template_id) {
      const tpl = c.templates.find(t => t.id === r.template_id);
      return `跟随全局（覆盖模板「${tpl?.name || r.template_id}」）`;
    }
    if (r.platform) return `跟随全局（覆盖 ${platformShort(r.platform)}）`;
    return c.enabled ? `跟随全局（已启用 · ${platformShort(c.platform)}）` : "跟随全局（未启用）";
  }

  function formatTime(iso) {
    if (!iso) return "";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const p = n => String(n).padStart(2, "0");
    return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
  }

  function templateRefs(c, tplID, accountsList) {
    const refs = [];
    if (c.template_id === tplID) refs.push("全局默认指纹");
    for (const [idStr, rule] of Object.entries(c.accounts || {})) {
      if (rule?.template_id === tplID) {
        const acct = (accountsList || []).find(a => String(a.id) === idStr);
        refs.push(acct ? `账号 #${acct.id}「${acct.name}」` : `账号 #${idStr}`);
      }
    }
    return refs;
  }

  function editor(container, draft, changed, opts = {}) {
    const bridge = opts.bridge;
    const accountsList = opts.accounts || [];
    const read = () => normalized(draft.fingerprint);
    const write = nextObj => {
      draft.fingerprint = compactForSave(nextObj);
      paintDynamic();
      changed();
    };
    const update = patch => write({ ...read(), ...patch });
    const c = read();

    container.replaceChildren();
    const head = node("div", undefined, "section-heading");
    const headText = node("div");
    headText.append(
      node("h3", "Codex 请求指纹与多平台模拟"),
      node("p", "同时支持 macOS / Windows（Codex Desktop）、Linux（vm2api）与捕捉模板。全局默认关闭，关闭时仍可在「添加账号」或「账号设置」里只对指定账号单独开启。")
    );
    head.append(headText);
    container.append(head);

    const mainToggle = node("label", undefined, "fp-toggle fp-main-toggle");
    const enabledInput = node("input");
    enabledInput.id = "fp-enabled";
    enabledInput.type = "checkbox";
    enabledInput.checked = c.enabled;
    enabledInput.setAttribute("aria-label", "启用全局 Codex 请求指纹对齐");
    mainToggle.append(enabledInput, node("span", "启用全局 Codex 请求指纹对齐（未单独配置的 OAuth 账号均跟随此处）"));
    container.append(mainToggle);

    const grid = node("div", undefined, "form-grid fp-grid");

    const platLabel = node("label", "默认模拟平台 / 模板");
    const platSelect = node("select");
    platSelect.id = "fp-platform";
    platSelect.setAttribute("aria-label", "默认模拟平台或模板");
    platLabel.append(platSelect, node("small", "每个账号按所选平台独立持久化硬件特征与 installation_id，换代理不变。", "meta"));

    const origLabel = node("label", "客户端身份（originator）");
    const origSelect = node("select");
    origSelect.id = "fp-originator";
    origSelect.setAttribute("aria-label", "客户端身份");
    origSelect.append(
      new Option("按平台自动（macOS/Win 用 Codex Desktop，Linux 用 codex-tui）", "auto"),
      new Option("Codex Desktop（桌面版标准）", "Codex Desktop"),
      new Option("codex_work_desktop（新版桌面）", "codex_work_desktop"),
      new Option("codex-tui（官方交互式 TUI）", "codex-tui"),
      new Option("codex_cli_rs（官方 CLI 默认）", "codex_cli_rs")
    );
    origSelect.value = c.originator;
    origLabel.append(origSelect, node("small", "User-Agent 首段、originator 与 version 头自动保持同源自洽。", "meta"));

    const verLabel = node("label", "客户端版本（version）");
    const verInput = node("input");
    verInput.id = "fp-version";
    verInput.type = "text";
    verInput.value = c.version;
    verInput.placeholder = "auto（桌面兜底 0.179.0-alpha.5.1 / Linux 0.180.0）";
    verInput.setAttribute("aria-label", "客户端版本");
    verLabel.append(verInput, node("small", "填 auto 自动跟随宿主最新版本；也可手动锁定如 0.179.0-alpha.5.1。", "meta"));

    const tlsLabelEl = node("label", "TLS 指纹（uTLS）");
    const tlsSelect = node("select");
    tlsSelect.id = "fp-tls";
    tlsSelect.setAttribute("aria-label", "TLS 指纹模式");
    tlsSelect.append(
      new Option("官方 Codex（rustls 0.23，推荐）", "rustls"),
      new Option("Chrome（uTLS）", "chrome"),
      new Option("关闭（Go 默认 TLS，保留独立连接池）", "off")
    );
    tlsSelect.value = c.tls_profile;
    tlsLabelEl.append(tlsSelect, node("small", "逐账号隔离连接池，并强制 socks5h 远端 DNS 防泄漏。", "meta"));

    const uaLabel = node("label", "自定义 User-Agent（可选）", "fp-span2");
    const uaInput = node("input");
    uaInput.id = "fp-ua";
    uaInput.type = "text";
    uaInput.maxLength = 256;
    uaInput.value = c.user_agent;
    uaInput.placeholder = "留空按所选平台或模板自动生成";
    uaInput.setAttribute("aria-label", "自定义 User-Agent");
    uaLabel.append(uaInput, node("small", "手动填写时覆盖默认 UA（已选自定义模板时以模板为准）。", "meta"));

    grid.append(platLabel, origLabel, verLabel, tlsLabelEl, uaLabel);
    container.append(grid);

    const optsBox = node("div", undefined, "fp-options");
    const purifyToggle = node("label", undefined, "fp-toggle");
    const purifyInput = node("input");
    purifyInput.id = "fp-purify";
    purifyInput.type = "checkbox";
    purifyInput.checked = c.purify_on_switch;
    purifyInput.setAttribute("aria-label", "换号自动净化会话与回合头");
    purifyToggle.append(purifyInput, node("span", "换号自动净化：检测到跨账号 x-codex-turn-state 时剥离旧回合与链路头，防串味"));

    const cfToggle = node("label", undefined, "fp-toggle");
    const cfInput = node("input");
    cfInput.id = "fp-client-features";
    cfInput.type = "checkbox";
    cfInput.checked = c.client_features;
    cfInput.setAttribute("aria-label", "请求体注入 client_metadata");
    cfToggle.append(cfInput, node("span", "请求体注入 client_metadata 与平台 sandbox（默认关闭以保持零缓冲流式转发）"));

    optsBox.append(purifyToggle, cfToggle);
    container.append(optsBox);

    const previewBox = node("div", undefined, "info-box fp-preview");
    const previewHead = node("div", undefined, "fp-preview-head");
    const previewTitle = node("strong", "全局出站指纹示例");
    const previewBadge = node("span", "", "badge");
    previewHead.append(previewTitle, previewBadge);
    const previewBody = node("dl", undefined, "fp-dl");
    previewBox.append(previewHead, previewBody);
    container.append(previewBox);

    // Saved custom/captured templates section
    const tplSection = node("section", undefined, "fp-subsection");
    const tplHead = node("div", undefined, "fp-subhead");
    tplHead.append(node("h4", "已保存的指纹模板"), node("span", "", "meta"));
    const tplList = node("div", undefined, "fp-template-list");
    tplSection.append(tplHead, tplList);
    container.append(tplSection);

    // Capture probe module section
    const capSection = node("section", undefined, "fp-subsection");
    container.append(capSection);

    container.append(
      node("p", "仅覆盖经本插件转发的 OpenAI OAuth 业务流量与插件检测（需在宿主插件管理将转发比例设为 100%）。添加账号时可选平台并在建号后立即写入规则；原版 OAuth 浏览器换票仍由宿主发起。", "field-hint")
    );

    let deletingTplID = "";

    function rebuildPlatformSelect(cur) {
      const val = cur.template_id ? `tpl:${cur.template_id}` : cur.platform;
      platSelect.replaceChildren(
        new Option("Linux（vm2api 风格 · 12 套真机）", "linux"),
        new Option("macOS（Codex Desktop · Apple Silicon）", "macos"),
        new Option("Windows（Codex Desktop · x86_64）", "windows")
      );
      for (const t of cur.templates) {
        platSelect.append(new Option(`模板：${t.name}（${platformShort(t.platform)}）`, `tpl:${t.id}`));
      }
      platSelect.value = [...platSelect.options].some(o => o.value === val) ? val : cur.platform;
    }

    function renderTemplates(cur) {
      tplHead.lastChild.textContent = `${cur.templates.length} / 32`;
      tplList.replaceChildren();
      if (!cur.templates.length) {
        tplList.append(node("p", "暂无自定义模板。可使用下方「指纹捕捉模块」直接抓取真实客户端指纹并一键存为模板。", "field-hint"));
        return;
      }
      for (const t of cur.templates) {
        const card = node("div", undefined, "fp-tpl-card");
        const top = node("div", undefined, "fp-tpl-top");
        const left = node("div", undefined, "fp-tpl-title");
        left.append(
          node("strong", t.name),
          node("span", platformShort(t.platform), "badge")
        );
        if (t.source_key_label) left.append(node("span", `Key ${t.source_key_label}`, "meta"));
        const refs = templateRefs(cur, t.id, accountsList);
        const btns = node("div", undefined, "fp-tpl-actions");
        if (deletingTplID === t.id) {
          const cancelDel = node("button", "取消");
          cancelDel.type = "button";
          cancelDel.addEventListener("click", () => { deletingTplID = ""; renderTemplates(read()); });
          const confirmDel = node("button", refs.length ? "解绑并删除" : "确认删除", "fp-danger-btn");
          confirmDel.type = "button";
          confirmDel.addEventListener("click", () => {
            const latest = read();
            const nextTpls = latest.templates.filter(x => x.id !== t.id);
            const nextAccounts = { ...latest.accounts };
            for (const [aid, rule] of Object.entries(nextAccounts)) {
              if (rule.template_id === t.id) {
                const nr = { ...rule };
                delete nr.template_id;
                if (isRuleEmpty(nr)) delete nextAccounts[aid];
                else nextAccounts[aid] = nr;
              }
            }
            deletingTplID = "";
            write({
              ...latest,
              template_id: latest.template_id === t.id ? "" : latest.template_id,
              templates: nextTpls,
              accounts: nextAccounts,
            });
          });
          btns.append(cancelDel, confirmDel);
        } else {
          const useBtn = node("button", cur.template_id === t.id ? "当前全局" : "设为全局");
          useBtn.type = "button";
          useBtn.disabled = cur.template_id === t.id;
          useBtn.addEventListener("click", () => update({ template_id: t.id, platform: normalizePlatform(t.platform) }));
          const delBtn = node("button", "删除");
          delBtn.type = "button";
          delBtn.addEventListener("click", () => { deletingTplID = t.id; renderTemplates(read()); });
          btns.append(useBtn, delBtn);
        }
        top.append(left, btns);
        card.append(top);
        card.append(node("div", t.user_agent, "fp-mono fp-tpl-ua"));
        const varyLabel = node("label", undefined, "fp-toggle");
        const varyInput = node("input");
        varyInput.type = "checkbox";
        varyInput.checked = t.vary_by_account !== false;
        varyInput.setAttribute("aria-label", `模板 ${t.name} 按账号自动派生系统版本`);
        varyInput.addEventListener("change", () => {
          const latest = read();
          const nextTpls = latest.templates.map(x => x.id === t.id ? { ...x, vary_by_account: varyInput.checked } : x);
          write({ ...latest, templates: nextTpls });
        });
        varyLabel.append(varyInput, node("span", "按账号自动派生 OS 小版本与设备差异（每个账号独立 installation_id、UUIDv7 会话与硬件档案；取消勾选则严格锁定原 UA）"));
        card.append(varyLabel);
        const metaParts = [];
        if (t.originator) metaParts.push(`originator: ${t.originator}`);
        if (t.version) metaParts.push(`version: ${t.version}`);
        if (t.beta_features) metaParts.push(`beta: ${t.beta_features}`);
        if (t.extra_headers && Object.keys(t.extra_headers).length) {
          for (const [hk, hv] of Object.entries(t.extra_headers)) {
            metaParts.push(`${hk}: ${hv}`);
          }
        }
        if (refs.length) metaParts.push(`已绑定：${refs.join("、")}`);
        if (metaParts.length) card.append(node("p", metaParts.join(" · "), "meta"));
        if (deletingTplID === t.id && refs.length) {
          card.append(node("p", `此模板正被以下对象使用：${refs.join("、")}。点「解绑并删除」将同时把上述绑定恢复为默认，保存设置后生效。`, "field-hint danger-text"));
        }
        tplList.append(card);
      }
    }

    function paintDynamic() {
      const cur = read();
      rebuildPlatformSelect(cur);
      const pv = previewIdentity(cur);
      const acctCount = Object.keys(cur.accounts || {}).length;
      const acctOnCount = Object.values(cur.accounts || {}).filter(r => r.mode === "on").length;
      previewBadge.textContent = cur.enabled
        ? `保存后生效 · 全局启用（${platformShort(pv.platform)}）`
        : (acctOnCount ? `全局关闭 · ${acctOnCount} 个账号单独启用` : "全局未启用");
      previewBadge.className = "badge " + (cur.enabled || acctOnCount ? "teal" : "");
      previewBody.replaceChildren();
      const rows = [
        ["生效平台 / 身份", `${pv.templateName ? `模板「${pv.templateName}」 · ` : ""}${platformLabel(pv.platform)} · ${pv.originator} · ${pv.version}${cur.version === "auto" && !pv.templateName ? "（auto）" : ""}`],
        ["User-Agent", pv.ua],
        ["TLS / 传输", `${tlsLabel(cur.tls_profile)} · 每账号独立连接池 · HTTP/2`],
        ["协议头与范围", `x-codex-installation-id（每账号独立）· ${cur.purify_on_switch ? "换号净化开" : "换号净化关"} · ${cur.client_features ? "client_metadata 开" : "零缓冲流式"}${acctCount ? ` · 单账号独立规则 ${acctCount} 个` : ""}`],
      ];
      for (const [k, v] of rows) {
        previewBody.append(node("dt", k), node("dd", v, k === "User-Agent" ? "fp-mono" : ""));
      }
      grid.classList.toggle("fp-dimmed", !cur.enabled && !acctOnCount);
      optsBox.classList.toggle("fp-dimmed", !cur.enabled && !acctOnCount);
      uaInput.disabled = Boolean(cur.template_id);
      renderTemplates(cur);
    }

    // --- Capture Probe Module ---
    function renderCaptureModule() {
      capSection.replaceChildren();
      const capHead = node("div", undefined, "fp-subhead");
      capHead.append(node("h4", "指纹捕捉模块（指定 Key / 客户端探针）"));
      capSection.append(capHead);

      if (!bridge?.manual) {
        capSection.append(node("p", "请在独立管理页面（/account-monitor/）打开「检测设置 → 请求指纹」使用指纹捕捉探针。", "field-hint"));
        return;
      }

      capSection.append(node("p", "创建一次性捕捉地址，把真实 Mac / Windows / Linux Codex 客户端的 base_url 临时指到该地址发一条请求，插件即自动抓取完整协议头并一键存为模板（零消耗额度、不转发上游、不保存明文 Key 与对话正文）。", "field-hint"));

      const form = node("div", undefined, "fp-capture-form");
      const labelInput = node("input");
      labelInput.id = "fp-cap-label";
      labelInput.type = "text";
      labelInput.maxLength = 48;
      labelInput.placeholder = "任务名称（如 Mac 本机 Codex）";
      labelInput.setAttribute("aria-label", "捕捉任务名称");

      const keyInput = node("input");
      keyInput.id = "fp-cap-key";
      keyInput.type = "password";
      keyInput.autocomplete = "off";
      keyInput.placeholder = "指定目标 Key（可选，仅存 SHA-256 与脱敏后缀）";
      keyInput.setAttribute("aria-label", "指定目标 Key");

      const startBtn = node("button", "创建捕捉地址", "primary");
      startBtn.id = "fp-cap-start";
      startBtn.type = "button";

      const refreshBtn = node("button", "刷新记录");
      refreshBtn.id = "fp-cap-refresh";
      refreshBtn.type = "button";

      form.append(labelInput, keyInput, startBtn, refreshBtn);
      const capMsg = node("p", "", "field-hint");
      capMsg.hidden = true;
      const sessionsBox = node("div", undefined, "fp-capture-list");
      capSection.append(form, capMsg, sessionsBox);

      const showMsg = (text, isErr) => {
        capMsg.textContent = text || "";
        capMsg.hidden = !text;
        capMsg.className = "field-hint " + (isErr ? "danger-text" : "fp-ok-text");
      };

      const baseOrigin = typeof window !== "undefined" && window.location?.origin ? window.location.origin : "";

      function paintSessions(sessions) {
        sessionsBox.replaceChildren();
        if (!sessions || !sessions.length) {
          sessionsBox.append(node("p", "当前没有捕捉任务。点击「创建捕捉地址」生成专属探针 URL。", "field-hint"));
          return;
        }
        for (const sess of sessions) {
          const card = node("div", undefined, "fp-cap-card");
          const top = node("div", undefined, "fp-tpl-top");
          const title = node("div", undefined, "fp-tpl-title");
          title.append(
            node("strong", sess.label),
            node("span", sess.active ? "等待捕捉中" : "已停止/过期", "badge " + (sess.active ? "teal" : "")),
            sess.target_key_mask ? node("span", `目标 Key ${sess.target_key_mask}`, "meta") : node("span", "不限 Key", "meta"),
            node("span", `已抓 ${sess.hits?.length || 0}/${sess.max_hits} 条`, "meta")
          );
          const acts = node("div", undefined, "fp-tpl-actions");
          const stopBtn = node("button", sess.active ? "停止" : "移除");
          stopBtn.type = "button";
          stopBtn.addEventListener("click", async () => {
            try {
              const r = await bridge.request("fingerprint.capture-stop", { id: sess.id, remove: !sess.active });
              paintSessions(r.sessions || []);
            } catch (e) { showMsg("操作失败：" + e.message, true); }
          });
          acts.append(stopBtn);
          top.append(title, acts);
          card.append(top);

          const probeURL = `${baseOrigin}/account-monitor/api/fp-capture/${sess.token}`;
          const urlRow = node("div", undefined, "fp-cap-url-row");
          const urlInput = node("input");
          urlInput.readOnly = true;
          urlInput.value = probeURL;
          urlInput.setAttribute("aria-label", "捕捉探针地址");
          const copyUrlBtn = node("button", "复制地址");
          copyUrlBtn.type = "button";
          copyUrlBtn.addEventListener("click", async () => {
            try { await navigator.clipboard.writeText(probeURL); copyUrlBtn.textContent = "已复制"; setTimeout(() => { copyUrlBtn.textContent = "复制地址"; }, 1200); }
            catch { urlInput.select(); }
          });
          const copyTomlBtn = node("button", "复制 config.toml");
          copyTomlBtn.type = "button";
          copyTomlBtn.addEventListener("click", async () => {
            const snippet = `[model_providers.fp_capture]\nname = "FP Capture"\nbase_url = "${probeURL}"\nwire_api = "responses"`;
            try { await navigator.clipboard.writeText(snippet); copyTomlBtn.textContent = "已复制"; setTimeout(() => { copyTomlBtn.textContent = "复制 config.toml"; }, 1200); }
            catch { showMsg("复制失败，请手动复制地址。", true); }
          });
          urlRow.append(urlInput, copyUrlBtn, copyTomlBtn);
          card.append(urlRow);

          if (sess.hits && sess.hits.length) {
            for (const hit of sess.hits) {
              const hitBox = node("div", undefined, "fp-hit-card");
              const hitTop = node("div", undefined, "fp-tpl-top");
              const keyMatchText = hit.key_match === "matched"
                ? "已验证目标 Key"
                : hit.key_match === "token_only"
                  ? "探针令牌隔离（代理已剥离 Authorization）"
                  : "探针令牌隔离";
              const hitTitle = node("div", undefined, "fp-tpl-title");
              const kindBadgeText = hit.request_kind === "websocket"
                ? (hit.subagent ? `WebSocket · ${hit.subagent}` : "WebSocket 握手")
                : hit.request_kind === "subagent"
                  ? `子请求 · ${hit.subagent || "subagent"}`
                  : hit.request_kind === "thread_title"
                    ? "标题生成"
                    : hit.request_kind === "models"
                      ? "模型列表"
                      : "正式对话";
              hitTitle.append(
                node("strong", `${hit.method} ${hit.path}`),
                node("span", platformShort(hit.detected_platform), "badge teal"),
                node("span", kindBadgeText, "badge"),
                node("span", `${formatTime(hit.captured_at)} · ${keyMatchText}`, "meta")
              );
              const hitActs = node("div", undefined, "fp-tpl-actions");
              if (hit.suggested_template) {
                const saveBtn = node("button", "存为指纹模板", hit.request_kind === "chat_turn" || !hit.request_kind ? "primary" : "");
                saveBtn.type = "button";
                saveBtn.addEventListener("click", () => {
                  const latest = read();
                  if (latest.templates.length >= 32) {
                    showMsg("自定义模板已达上限（32 个），请先删除不用的模板。", true);
                    return;
                  }
                  const tpl = { ...hit.suggested_template };
                  // Ensure unique template ID within draft
                  while (latest.templates.some(x => x.id === tpl.id)) {
                    tpl.id = "tpl_" + Math.random().toString(16).slice(2, 10);
                  }
                  write({ ...latest, templates: [tpl, ...latest.templates] });
                  showMsg(`已将「${tpl.name}」加入模板草稿，请点右下角「保存并完成」生效。`, false);
                });
                hitActs.append(saveBtn);
              }
              hitTop.append(hitTitle, hitActs);
              hitBox.append(hitTop);
              hitBox.append(node("div", hit.user_agent || "（无 User-Agent）", "fp-mono fp-tpl-ua"));
              if (hit.request_kind === "websocket" || hit.request_kind === "subagent" || hit.request_kind === "thread_title") {
                const warnMsg = hit.request_kind === "websocket"
                  ? "这是 WebSocket 握手请求（无 HTTP SSE 的 X-Codex-Beta-Features / X-Codex-Exclude 头）；保存时已自动过滤 WebSocket 与子请求头，建议优先用同任务的 POST /responses 正式对话记录建模板。"
                  : hit.request_kind === "subagent"
                    ? `这是后台子请求（X-Openai-Subagent: ${hit.subagent || "subagent"}）；保存时已自动剥离该子请求头，不会污染普通用户对话。`
                    : "这是后台标题生成请求（thread_source: thread_title），Originator 可能与主对话不同；建议优先选用正式对话记录。";
                hitBox.append(node("p", warnMsg, "field-hint"));
              }
              const summaryParts = [];
              if (hit.originator) summaryParts.push(`Originator: ${hit.originator}`);
              if (hit.version) summaryParts.push(`Version: ${hit.version}`);
              if (hit.app_version) summaryParts.push(`Desktop: ${hit.app_version}`);
              if (hit.beta_features) summaryParts.push(`Beta: ${hit.beta_features}`);
              if (hit.turn_metadata_sandbox) summaryParts.push(`Sandbox: ${hit.turn_metadata_sandbox}`);
              if (summaryParts.length) hitBox.append(node("p", summaryParts.join(" · "), "meta"));

              if (hit.headers && hit.headers.length) {
                const details = node("details", undefined, "fp-headers-details");
                details.append(node("summary", `查看完整脱敏请求头（${hit.headers.length} 项）`));
                const pre = node("pre", hit.headers.map(h => `${h.name}: ${h.value}`).join("\n"), "fp-headers-pre");
                details.append(pre);
                hitBox.append(details);
              }
              card.append(hitBox);
            }
          }
          sessionsBox.append(card);
        }
      }

      async function loadSessions() {
        try {
          const r = await bridge.request("fingerprint.capture-list");
          paintSessions(r.sessions || []);
        } catch (e) {
          sessionsBox.replaceChildren(node("p", "读取捕捉记录失败：" + e.message, "field-hint danger-text"));
        }
      }

      startBtn.addEventListener("click", async () => {
        startBtn.disabled = true;
        showMsg("", false);
        try {
          const r = await bridge.request("fingerprint.capture-start", {
            label: labelInput.value.trim(),
            target_key: keyInput.value.trim(),
            ttl_minutes: 30,
            max_hits: 5,
          });
          keyInput.value = "";
          paintSessions(r.sessions || []);
          showMsg("已生成专属捕捉地址。把客户端 base_url 指向该地址发一条请求后点「刷新记录」即可看到指纹。", false);
        } catch (e) {
          showMsg("创建捕捉任务失败：" + e.message, true);
        } finally {
          startBtn.disabled = false;
        }
      });

      refreshBtn.addEventListener("click", async () => {
        refreshBtn.disabled = true;
        await loadSessions();
        refreshBtn.disabled = false;
      });

      loadSessions();
    }

    enabledInput.addEventListener("change", () => update({ enabled: enabledInput.checked }));
    platSelect.addEventListener("change", () => {
      const v = platSelect.value;
      if (v.startsWith("tpl:")) {
        const id = v.slice(4);
        const tpl = read().templates.find(t => t.id === id);
        update({ template_id: id, platform: normalizePlatform(tpl?.platform || "linux") });
      } else {
        update({ template_id: "", platform: normalizePlatform(v) });
      }
    });
    origSelect.addEventListener("change", () => update({ originator: origSelect.value }));
    verInput.addEventListener("input", () => update({ version: verInput.value }));
    tlsSelect.addEventListener("change", () => update({ tls_profile: tlsSelect.value }));
    uaInput.addEventListener("input", () => update({ user_agent: uaInput.value }));
    purifyInput.addEventListener("change", () => update({ purify_on_switch: purifyInput.checked }));
    cfInput.addEventListener("change", () => update({ client_features: cfInput.checked }));

    paintDynamic();
    renderCaptureModule();
  }

  let accountLoadSeq = 0;

  async function renderAccountSection(section, accountID, bridge, opts = {}) {
    if (!section) return;
    if (opts.account?.account_type === "apikey") {
      section.hidden = false;
      section.replaceChildren();
      const head = node("div", undefined, "section-heading fp-section-head");
      const titleRow = node("div", undefined, "fp-title-row");
      titleRow.append(node("h3", "设备指纹"), node("span", "API Key 不适用", "badge"));
      head.append(titleRow);
      section.append(head, node("p", "API Key 账号的业务流量由原版 sub2api 直连配置的上游地址（如 codexproxy / vm2api），不经过本插件出站转发，因此不由本插件改写指纹；如需设备伪装请在对应上游侧配置。", "field-hint"));
      return;
    }
    if (!bridge?.manual || !accountID || accountID <= 0) {
      section.hidden = true;
      return;
    }
    const seq = ++accountLoadSeq;
    const savedFP = normalized(opts.savedConfig?.fingerprint);
    const panel = opts.panel || null;
    const originalRule = normalizeRule(savedFP.accounts[String(accountID)] || {});
    let draftRule = { ...originalRule };
    if (panel) {
      panel.fpRuleOriginal = { ...originalRule };
      panel.fpRule = { ...draftRule };
    }

    section.hidden = false;
    section.replaceChildren(
      node("div", undefined, "section-heading"),
      node("p", "正在读取模拟设备档案…", "field-hint")
    );
    section.firstChild.append(node("h3", "设备指纹"));

    let confirming = false;
    let resetting = false;
    let togglingCapture = false;

    function syncPanelRule() {
      if (panel) panel.fpRule = normalizeRule(draftRule);
    }

    function paint(data, message, isError) {
      section.replaceChildren();
      const resolved = resolveForAccount(savedFP, accountID, draftRule);
      const dirty = JSON.stringify(normalizeRule(draftRule)) !== JSON.stringify(originalRule);

      const head = node("div", undefined, "section-heading fp-section-head");
      const left = node("div");
      const titleRow = node("div", undefined, "fp-title-row");
      const badgeText = resolved.source === "account_on"
        ? `单独开启 · ${platformShort(resolved.platform)}`
        : resolved.source === "account_off"
          ? "单独关闭"
          : resolved.active
            ? `跟随全局 · ${platformShort(resolved.platform)}`
            : "全局未启用";
      titleRow.append(
        node("h3", "设备指纹"),
        node("span", badgeText, "badge " + (resolved.active ? "teal" : ""))
      );
      if (dirty) titleRow.append(node("span", "未保存（点底部保存并完成生效）", "meta"));
      left.append(titleRow, node("p", "可单独为本账号开启/关闭并选择 macOS、Windows、Linux 或捕捉模板；换代理不变，点「保存并完成」提交。"));

      const actions = node("div", undefined, "fp-head-actions");
      const capBtn = node("button", data.outbound_capture_armed ? "取消出站捕捉" : "捕捉下次出站");
      capBtn.type = "button";
      capBtn.id = "account-fp-capture";
      capBtn.disabled = togglingCapture || resetting;
      capBtn.addEventListener("click", async () => {
        togglingCapture = true;
        paint(data);
        try {
          const next = await bridge.request("fingerprint.outbound-capture", {
            account_id: accountID,
            enabled: !data.outbound_capture_armed,
          });
          if (seq !== accountLoadSeq) return;
          togglingCapture = false;
          paint(next, next.outbound_capture_armed ? "已开启出站捕捉（15 分钟内最多抓 5 次）：该账号下次转发或测题时将自动记录实际出站指纹。" : "已停止出站捕捉。", false);
        } catch (e) {
          if (seq !== accountLoadSeq) return;
          togglingCapture = false;
          paint(data, "出站捕捉操作失败：" + (e?.message || "未知错误"), true);
        }
      });

      if (!confirming) {
        const resetBtn = node("button", "重置设备指纹");
        resetBtn.type = "button";
        resetBtn.id = "account-fp-reset";
        resetBtn.disabled = resetting || togglingCapture;
        resetBtn.addEventListener("click", () => {
          confirming = true;
          paint(data);
        });
        actions.append(capBtn, resetBtn);
      } else {
        const cancelBtn = node("button", "取消");
        cancelBtn.type = "button";
        cancelBtn.disabled = resetting;
        cancelBtn.addEventListener("click", () => {
          confirming = false;
          paint(data);
        });
        const confirmBtn = node("button", resetting ? "正在重置…" : "确认重置", "fp-danger-btn");
        confirmBtn.type = "button";
        confirmBtn.id = "account-fp-confirm";
        confirmBtn.disabled = resetting;
        confirmBtn.addEventListener("click", async () => {
          resetting = true;
          paint(data);
          try {
            const next = await bridge.request("fingerprint.reset", { account_id: accountID });
            if (seq !== accountLoadSeq) return;
            confirming = false;
            resetting = false;
            paint(next, `已轮换至第 ${next.profile?.fingerprint_rev || 2} 代设备指纹，旧连接已断开。`, false);
          } catch (e) {
            if (seq !== accountLoadSeq) return;
            resetting = false;
            paint(data, "重置失败：" + (e?.message || "未知错误"), true);
          }
        });
        actions.append(cancelBtn, confirmBtn);
      }
      head.append(left, actions);
      section.append(head);

      // Per-account override controls (saved on account-dialog「保存并完成」)
      const overrideGrid = node("div", undefined, "form-grid fp-account-controls");

      const modeWrap = node("label", "单账号启用方式");
      const modeSel = node("select");
      modeSel.id = "account-fp-mode";
      modeSel.setAttribute("aria-label", "单账号指纹启用方式");
      modeSel.append(
        new Option(`跟随全局（当前：${savedFP.enabled ? "已启用" : "未启用"}）`, "inherit"),
        new Option("单独开启（即使全局关闭也启用）", "on"),
        new Option("单独关闭（不伪装此账号）", "off")
      );
      modeSel.value = draftRule.mode || "inherit";
      modeSel.addEventListener("change", () => {
        draftRule = normalizeRule({ ...draftRule, mode: modeSel.value });
        syncPanelRule();
        paint(data);
      });
      modeWrap.append(modeSel);

      const platWrap = node("label", "模拟平台 / 模板");
      const platSel = node("select");
      platSel.id = "account-fp-platform";
      platSel.setAttribute("aria-label", "单账号模拟平台或模板");
      platSel.append(
        new Option(`跟随全局（${savedFP.template_id ? "模板" : platformShort(savedFP.platform)}）`, ""),
        new Option("macOS（Codex Desktop）", "macos"),
        new Option("Windows（Codex Desktop）", "windows"),
        new Option("Linux（vm2api）", "linux")
      );
      for (const t of savedFP.templates) {
        platSel.append(new Option(`模板：${t.name}（${platformShort(t.platform)}）`, `tpl:${t.id}`));
      }
      const curPlatVal = draftRule.template_id ? `tpl:${draftRule.template_id}` : (draftRule.platform || "");
      platSel.value = [...platSel.options].some(o => o.value === curPlatVal) ? curPlatVal : "";
      platSel.disabled = draftRule.mode === "off";
      platSel.addEventListener("change", () => {
        const v = platSel.value;
        if (v.startsWith("tpl:")) {
          draftRule = normalizeRule({ ...draftRule, platform: "", template_id: v.slice(4) });
        } else {
          draftRule = normalizeRule({ ...draftRule, platform: v, template_id: "" });
        }
        syncPanelRule();
        paint(data);
      });
      platWrap.append(platSel);

      const tlsWrap = node("label", "TLS 覆盖");
      const tlsSel = node("select");
      tlsSel.id = "account-fp-tls";
      tlsSel.setAttribute("aria-label", "单账号 TLS 覆盖");
      tlsSel.append(
        new Option(`跟随全局（${tlsLabel(savedFP.tls_profile)}）`, ""),
        new Option("官方 Codex（rustls 0.23）", "rustls"),
        new Option("Chrome（uTLS）", "chrome"),
        new Option("关闭（Go 默认 TLS）", "off")
      );
      tlsSel.value = draftRule.tls_profile || "";
      tlsSel.disabled = draftRule.mode === "off";
      tlsSel.addEventListener("change", () => {
        draftRule = normalizeRule({ ...draftRule, tls_profile: tlsSel.value });
        syncPanelRule();
        paint(data);
      });
      tlsWrap.append(tlsSel);

      overrideGrid.append(modeWrap, platWrap, tlsWrap);
      section.append(overrideGrid);

      if (confirming) {
        section.append(node("p", "确认重置将生成新的硬件档案与 installation_id，并立即关闭该账号的空闲连接；不影响分组、策略和代理。", "field-hint danger-text"));
      }
      if (message) {
        section.append(node("p", message, "field-hint " + (isError ? "danger-text" : "fp-ok-text")));
      }

      const p = data.profile;
      const pv = previewIdentity(resolved.config, p && normalizePlatform(p.platform) === resolved.platform ? p : null);
      const dl = node("dl", undefined, "fp-dl fp-account-dl");
      const addRow = (k, v, cls, copyVal) => {
        dl.append(node("dt", k));
        const dd = node("dd", undefined, cls || "");
        dd.append(node("span", v));
        if (copyVal) {
          const copy = node("button", "复制", "text-button fp-copy");
          copy.type = "button";
          copy.addEventListener("click", async () => {
            try {
              await navigator.clipboard.writeText(copyVal);
              copy.textContent = "已复制";
              setTimeout(() => { copy.textContent = "复制"; }, 1200);
            } catch {
              copy.textContent = "复制失败";
            }
          });
          dd.append(copy);
        }
        dl.append(dd);
      };
      if (p && (!dirty || normalizePlatform(p.platform) === resolved.platform)) {
        addRow("模拟系统", `${p.os_name} ${p.os_version} · ${p.machine} · ${p.term}`);
        addRow("模拟硬件", `${p.sys_vendor} ${p.product_name}（${p.cpu_brand}）`);
        addRow("主机 / 网卡", `${p.hostname} · ${p.mac_address} · 第 ${p.fingerprint_rev} 代`, "fp-mono");
        addRow("installation_id", p.installation_id, "fp-mono fp-copy-row", p.installation_id);
      } else {
        addRow("目标平台", `${platformLabel(resolved.platform)}（保存后将生成对应平台的独立硬件档案与 installation_id）`);
      }
      addRow("出站 UA", dirty ? pv.ua : (data.preview_user_agent || pv.ua), "fp-mono");
      addRow("TLS / 模式", `${tlsLabel(resolved.config.tls_profile)} · ${resolved.config.purify_on_switch ? "换号净化" : "不净化"} · ${resolved.config.client_features ? "client_metadata 开" : "零缓冲流式"}`);
      section.append(dl);

      // Outbound capture inspection panel
      if (data.outbound_capture_armed || (data.outbound_captures && data.outbound_captures.length)) {
        const outBox = node("div", undefined, "fp-outbound-box");
        const outHead = node("div", undefined, "fp-subhead");
        outHead.append(
          node("strong", "出站指纹核验记录"),
          node("span", data.outbound_capture_armed ? "正在监听下次出站请求…" : `最近 ${data.outbound_captures.length} 条`, "meta")
        );
        outBox.append(outHead);
        if (!data.outbound_captures || !data.outbound_captures.length) {
          outBox.append(node("p", "暂无记录。可先点该账号的「连接测试」或等待真实业务转发，再重新打开此处查看。", "field-hint"));
        } else {
          for (const rec of data.outbound_captures) {
            const item = node("div", undefined, "fp-hit-card");
            const top = node("div", undefined, "fp-tpl-title");
            top.append(
              node("strong", `${rec.source === "probe" ? "插件测题" : "业务转发"} · ${formatTime(rec.captured_at)}`),
              node("span", rec.fingerprint_active ? `已对齐 · ${platformShort(rec.platform)}` : "未启用指纹", "badge " + (rec.fingerprint_active ? "teal" : "")),
              node("span", `TLS: ${rec.tls_profile}${rec.switched ? " · 已换号净化" : ""}`, "meta")
            );
            item.append(top);
            item.append(node("div", rec.user_agent || "（无 User-Agent）", "fp-mono fp-tpl-ua"));
            if (rec.headers && rec.headers.length) {
              const det = node("details", undefined, "fp-headers-details");
              det.append(node("summary", `查看实际发出请求头（${rec.headers.length} 项，已脱敏凭据）`));
              det.append(node("pre", rec.headers.map(h => `${h.name}: ${h.value}`).join("\n"), "fp-headers-pre"));
              item.append(det);
            }
            outBox.append(item);
          }
        }
        section.append(outBox);
      }
    }

    try {
      const data = await bridge.request("fingerprint.get", { account_id: accountID });
      if (seq !== accountLoadSeq) return;
      paint(data);
    } catch (e) {
      if (seq !== accountLoadSeq) return;
      section.replaceChildren();
      const head = node("div", undefined, "section-heading fp-section-head");
      head.append(node("h3", "设备指纹"));
      section.append(head, node("p", "读取设备指纹失败：" + (e?.message || "未知错误"), "field-hint danger-text"));
    }
  }

  function accountBadge(rawConfig, accountID, account) {
    if (account?.account_type === "apikey" || !accountID || accountID <= 0) return null;
    const res = resolveForAccount(rawConfig, accountID);
    if (!res.active) {
      if (res.source === "account_off") {
        return {
          text: "指纹关",
          tone: "fp-row-badge fp-off-tag",
          title: "设备指纹：已为该账号单独关闭（全局已启用）",
          key: "off",
          active: false,
          platform: "",
          templateID: "",
        };
      }
      return null;
    }
    const pv = previewIdentity(res.config);
    const platShort = res.platform === "macos" ? "macOS" : res.platform === "windows" ? "Win" : "Linux";
    const tplName = res.template?.name || "";
    const shortLabel = tplName
      ? ([...tplName].length > 8 ? [...tplName].slice(0, 8).join("") + "…" : tplName)
      : platShort;
    const sourceText = res.source === "account_on" ? "单独开启" : "跟随全局";
    const titleLines = [
      `设备指纹：${sourceText} · ${tplName ? `模板「${tplName}」（${platformShort(res.platform)}）` : platformLabel(res.platform)}`,
      `身份：${pv.originator} · 版本：${pv.version} · TLS：${tlsLabel(res.config.tls_profile)}`,
      `出站 UA：${pv.ua}`,
    ];
    return {
      text: `指纹 · ${shortLabel}`,
      tone: "teal fp-row-badge" + (res.source === "account_on" ? " fp-own" : ""),
      title: titleLines.join("\n"),
      key: res.template ? `tpl:${res.template.id}` : res.platform,
      active: true,
      platform: res.platform,
      templateID: res.template?.id || "",
      templateName: tplName,
      source: res.source,
    };
  }

  function filterMatches(rawConfig, account, filterVal) {
    if (!filterVal || filterVal === "all") return true;
    const b = accountBadge(rawConfig, account?.id, account);
    if (filterVal === "enabled") return Boolean(b?.active);
    if (filterVal === "off") return b?.key === "off";
    if (filterVal === "none") return !b;
    if (filterVal.startsWith("tpl:")) return Boolean(b?.active && b.templateID === filterVal.slice(4));
    return Boolean(b?.active && b.platform === filterVal);
  }

  function invalidateAccount() {
    accountLoadSeq++;
  }

  const api = {
    defaults,
    normalized,
    compactForSave,
    validate,
    previewIdentity,
    resolveForAccount,
    presetOptions,
    formatPresetValue,
    parsePresetValue,
    ruleSummary,
    accountBadge,
    filterMatches,
    normalizeRule,
    isRuleEmpty,
    editor,
    renderAccountSection,
    invalidateAccount,
  };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else window.monitorFingerprint = api;
})();
