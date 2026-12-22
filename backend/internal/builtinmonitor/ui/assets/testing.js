"use strict";
(() => {
  const el = (tag, text, cls) => {
    const e = document.createElement(tag);
    if (text !== undefined) e.textContent = text;
    if (cls) e.className = cls;
    return e;
  };
  const button = (text, action, cls) => {
    const e = el("button", text, cls);
    e.type = "button";
    e.addEventListener("click", action);
    return e;
  };
  // Shared by manual/connection cards, saved results and account detection logs.
  function append503Label(parent, result) {
    if (result?.message !== "上游 HTTP 503") return;
    parent.append(el("span", result.kind503 === "overloaded" ? "过载 503" : "其他 503", "badge amber probe-503-kind"));
  }
  function appendDetail(parent, record, compact = false) {
    const response = record?.response_preview || "";
    const detail = record?.detail === response ? "" : record?.detail || "";
    if (!detail && !response) return;
    const combined = response && detail ? detail + "\n\n上游返回片段\n" + response : response || detail;
    const box = el("div", undefined, "probe-detail"),
      text = el("div", undefined, "probe-detail-body"),
      actions = el("div", undefined, "probe-detail-actions"),
      toggle = button("展开详情", () => {
        const expanded = toggle.getAttribute("aria-expanded") !== "true";
        toggle.setAttribute("aria-expanded", String(expanded));
        box.classList.toggle("expanded", expanded);
        toggle.textContent = expanded ? "收起详情" : "展开详情";
      }, "text-button"),
      copy = button("复制详情", async () => {
        try { await navigator.clipboard.writeText(combined); feedback.textContent = "已复制"; }
        catch { feedback.textContent = compact ? "请手动选择文字复制" : "复制失败，请展开后选择文字复制"; }
      }, "text-button"),
      feedback = el("span", "", "field-hint");
    box.id = "detail-" + randomID();
    toggle.setAttribute("aria-expanded", "false");
    toggle.setAttribute("aria-controls", box.id);
    feedback.setAttribute("role", "status");
    if (detail && !response) text.append(el("pre", detail, "probe-detail-text"));
    if (response) {
      if (detail) box.append(el("pre", detail, "probe-detail-text probe-diagnostic"));
      text.append(el("pre", response, "probe-detail-text probe-response"));
    }
    if (compact || response) {
      actions.append(el("span", response ? "上游返回片段" : "错误详情", "probe-detail-label"));
      if (!compact) actions.append(toggle);
      actions.append(copy, feedback);
      box.append(actions, text);
    } else {
      actions.append(toggle, copy, feedback);
      box.append(text, actions);
    }
    parent.append(box);
  }
  const statusNames = {
    pass: "正常",
    wrong: "答错",
    error: "错误",
    limited: "限流",
    timeout: "超时",
    skipped: "跳过",
  };
  // getRandomValues also works in the host's opaque-origin sandbox.
  const randomID = () =>
    Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
      b.toString(16).padStart(2, "0"),
    ).join("");
  function dialog(title) {
    const d = el("dialog", undefined, "testing-dialog"),
      head = el("div", undefined, "dialog-head"),
      h = el("h2", title),
      body = el("div", undefined, "dialog-scroll"),
      footer = el("div", undefined, "dialog-footer");
    h.id = "testing-" + randomID();
    d.setAttribute("aria-labelledby", h.id);
    head.append(h);
    d.append(head, body, footer);
    document.body.append(d);
    return { d, head, h, body, footer };
  }
  function enableQuestionDrag(list, handle, index, move) {
    let drag;
    const scroller = list.closest(".dialog-scroll");
    const dialog = list.closest("dialog");
    const rows = list.children;

    function markSlot(slot) {
      if (drag.slot === slot) return;
      drag.marker?.removeAttribute("data-drop");
      drag.marker = null;
      drag.slot = slot;
      if (slot == null || slot === index || slot === index + 1) return;
      drag.marker = rows[Math.min(slot, rows.length - 1)];
      drag.marker.dataset.drop = slot === rows.length ? "after" : "before";
    }

    function findSlot() {
      const bounds = list.getBoundingClientRect();
      const viewport = scroller?.getBoundingClientRect();
      const {x, y} = drag;
      if (x < bounds.left || x > bounds.right || y < bounds.top - 8 || y > bounds.bottom + 8 ||
          (viewport && (y < viewport.top || y > viewport.bottom))) {
        markSlot(null);
        return;
      }
      // Find the first card whose midpoint is below the pointer.
      let low = 0, high = rows.length;
      while (low < high) {
        const mid = (low + high) >>> 1;
        const rect = rows[mid].getBoundingClientRect();
        if (y < rect.top + rect.height / 2) high = mid;
        else low = mid + 1;
      }
      markSlot(low);
    }

    function scrollAtEdge() {
      if (!list.isConnected || (dialog && !dialog.open)) {
        finishDrag();
        return;
      }
      const {top, bottom, left, right} = scroller.getBoundingClientRect();
      const {x, y} = drag;
      if (x >= left && x <= right && y >= top && y <= bottom) {
        const edge = Math.min(40, (bottom - top) / 3);
        if (y < top + edge) scroller.scrollTop -= Math.ceil((top + edge - y) / 4);
        else if (y > bottom - edge) scroller.scrollTop += Math.ceil((y - bottom + edge) / 4);
      }
      findSlot();
      drag.frame = requestAnimationFrame(scrollAtEdge);
    }

    function finishDrag() {
      if (!drag) return;
      const {id, frame} = drag;
      if (frame) cancelAnimationFrame(frame);
      markSlot(null);
      rows[index].removeAttribute("data-dragging");
      drag = null;
      if (handle.hasPointerCapture(id)) handle.releasePointerCapture(id);
    }

    handle.addEventListener("pointerdown", event => {
      if (drag || !event.isPrimary || event.button !== 0) return;
      handle.setPointerCapture(event.pointerId);
      handle.focus({preventScroll: true});
      drag = {id: event.pointerId, startX: event.clientX, startY: event.clientY};
    });
    handle.addEventListener("pointermove", event => {
      if (drag?.id !== event.pointerId) return;
      drag.x = event.clientX;
      drag.y = event.clientY;
      if (!drag.started) {
        if (Math.hypot(drag.x - drag.startX, drag.y - drag.startY) < 5) return;
        drag.started = true;
        rows[index].dataset.dragging = "";
        if (scroller) drag.frame = requestAnimationFrame(scrollAtEdge);
      }
      findSlot();
    });
    handle.addEventListener("pointerup", event => {
      if (drag?.id !== event.pointerId) return;
      if (drag.started) {
        drag.x = event.clientX;
        drag.y = event.clientY;
        findSlot();
      }
      const slot = drag.slot;
      finishDrag();
      if (slot != null) move(slot > index ? slot - 1 : slot);
    });
    for (const type of ["pointercancel", "lostpointercapture"]) {
      handle.addEventListener(type, event => {
        if (drag?.id === event.pointerId) finishDrag();
      });
    }
    handle.addEventListener("keydown", event => {
      if (event.key === "Escape" && drag) {
        event.preventDefault();
        finishDrag();
      } else if (!drag && (event.key === "ArrowUp" || event.key === "ArrowDown")) {
        event.preventDefault();
        move(index + (event.key === "ArrowUp" ? -1 : 1), {scrollIntoView: true});
      }
    });
  }
  const models = el("datalist");
  models.id = "monitor-model-list";
  document.body.append(models);
  function field(title, value, tag = "input") {
    const label = el("label", title),
      input = el(tag);
    input.value = value || "";
    input.setAttribute("aria-label", title);
    label.append(input);
    return { label, input };
  }
  window.monitorTesting = {
 appendDetail, append503Label, enableDrag: enableQuestionDrag,
    create({
      bridge,
      model,
      defaults,
      getConfig,
      setConfig,
      getAccounts,
      refresh,
      notify,
      setBusy,
      isBusy,
    }) {
      let editor = null,
        run = null,
        pollTimer = null,
        alive = true;
      async function loadModels(id, feedback, picker) {
        feedback.textContent = "正在获取此账号可用模型…";
        try {
          const result = await bridge.request("account.models", {
            account_id: id,
          });
          models.replaceChildren(
            ...result.models.map((item) => new Option(item.id, item.id)),
          );
          if(picker){picker.replaceChildren(new Option("选择可用模型（全部）",""),...result.models.map(item=>new Option(item.id,item.id)));picker.hidden=!result.models.length;picker.value="";}
          feedback.textContent = result.models.length
            ? `已获取 ${result.models.length} 个模型，可从完整列表选择或手填模型 ID。`
            : "没有返回模型列表，可直接手填模型 ID。";
        } catch (error) {
          feedback.textContent = error.message + "；仍可手填模型 ID。";
        }
      }
      function renderEditor(container, tests, onChange, config) {
        container.replaceChildren();
        if (config && !config.policies && bridge.accounts) {
          const toolbar = el("div", undefined, "profile-add"), source = el("select"), feedback = el("p", "", "field-hint");
          source.setAttribute("aria-label", "获取模型的账号");
          for (const account of getAccounts()) if(account.id>0)source.append(new Option(account.name, String(account.id)));
          const load = button("获取模型列表", () => loadModels(Number(source.value),feedback));
          load.disabled = !source.options.length;
          toolbar.append(source,load); container.append(toolbar,feedback);
        }
        const questionList = el("div", undefined, "bank-question-list");
        container.append(questionList);
        tests.forEach((test, index) => {
          const card = el("details", undefined, "profile-card");
          card.open = false;
          const summary = el(
            "summary",
            config?.policies ? `${test.name} · ${test.enabled?"启用":"停用"} · ${model.isVerdict(test)?"判定降智":"仅观察"}` : `${test.name} · ${model.questionMode(test)} · ${test.model || "跟随策略模型"}`,
          );
          card.append(summary);
          const body = el("div", undefined, "test-card-body"),
            grid = el("div", undefined, "form-grid");
          const name = field(`题目 ${index + 1} 名称`, test.name),
            modelField = field(`题目 ${index + 1} 模型`, test.model);
          modelField.input.placeholder = "留空使用策略模型";
          modelField.input.setAttribute("list", models.id);
          name.input.maxLength = 60;
          modelField.input.maxLength = 128;
          grid.append(name.label);
          if(!config?.policies)grid.append(modelField.label);else if(test.model){const old=el("details",undefined,"advanced");old.append(el("summary","此题模型覆盖（旧设置）"),modelField.label);grid.append(old);}
          body.append(grid);
          const prompt = field(
            `题目 ${index + 1} 提示词`,
            test.prompt,
            "textarea",
          );
          prompt.input.maxLength = 16000;
          const expected = field(`题目 ${index + 1} 判定答案`, test.expected);
          expected.input.maxLength = 4000;
          const match = field(
            `题目 ${index + 1} 判定方式`,
            test.match_mode,
            "select",
          );
          for (const [value, text] of [
            ["number", "包含独立数字"],
            ["contains", "包含指定文本"],
            ["exact", "去掉首尾空白后完全一致"],
          ])
            match.input.append(new Option(text, value));
          match.input.value = test.match_mode;
          const reasoning = field(
            `题目 ${index + 1} 推理强度`,
            test.reasoning,
            "select",
          );
          for (const [value, text] of [
            ["", "跟随全局"],
            ["low", "low"],
            ["medium", "medium"],
            ["high", "high"],
            ["xhigh", "xhigh"],
          ])
            reasoning.input.append(new Option(text, value));
          reasoning.input.value = test.reasoning || "";
          const judge = field(`题目 ${index + 1} 答错时`, test.judge, "select");
          for (const [value, text] of [["verdict", "判定为降智"], ["observe", "仅观察（算波动）"]]) judge.input.append(new Option(text, value));
          judge.input.value = test.judge === "verdict" ? "verdict" : "observe";
          const lower = el("div", undefined, "form-grid");
          lower.append(expected.label, match.label, judge.label);if(!config?.policies||test.reasoning)lower.append(reasoning.label);
          const enabled = el("label", undefined, "check"),
            check = el("input");
          check.type = "checkbox";
          check.checked = test.enabled;
          check.setAttribute("aria-label", `启用题目 ${index + 1}`);
          enabled.append(check, el("span", "启用此题目"));
          lower.append(enabled);
          const scheduled = el("label", undefined, "check"), scheduleCheck = el("input");
          scheduleCheck.type = "checkbox"; scheduleCheck.checked = !test.manual_only;
          scheduleCheck.disabled = !test.enabled;
          scheduleCheck.setAttribute("aria-label", `题目 ${index + 1} 参与定时测试`);
          scheduled.append(scheduleCheck, el("span", "全局默认参与定时"));
          if(!config?.policies)lower.append(scheduled);
          const updateSummary = () => { summary.textContent = config?.policies ? `${test.name||"未命名题目"} · ${test.enabled?"启用":"停用"} · ${model.isVerdict(test)?"判定降智":"仅观察"}` : `${test.name || "未命名题目"} · ${model.questionMode(test)} · ${test.model || "跟随策略模型"}`; };
          scheduleCheck.addEventListener("change", () => { test.manual_only = !scheduleCheck.checked; updateSummary(); onChange(); });
          for (const [input, key] of [
            [name.input, "name"],
            [modelField.input, "model"],
            [prompt.input, "prompt"],
            [expected.input, "expected"],
            [match.input, "match_mode"],
            [reasoning.input, "reasoning"],
            [judge.input, "judge"],
          ])
            input.addEventListener("input", () => {
              test[key] = input.value;
              updateSummary();
              onChange();
            });
          check.addEventListener("change", () => {
            test.enabled = check.checked;
            scheduleCheck.disabled = !test.enabled;
            updateSummary(); onChange();
          });
          const remove = button(
            "删除此题目",
            () => {
              const refs = config ? model.questionReferences(config, test.id) : [];
              if (refs.length) { references.textContent = "此题仍被引用，请先取消选择：" + refs.join("、"); references.className = "field-hint danger-text"; return; }
              tests.splice(index, 1);
              renderEditor(container, tests, onChange, config);
              onChange();
            },
            "danger-text",
          );
          remove.disabled = tests.length <= 1;
          const refs = config ? model.questionReferences(config, test.id) : [];
          const references = el("p", refs.length ? "使用位置：" + refs.join("、") : "尚未分配；入库后请为分组或全局默认勾选此题。", "field-hint");
          body.append(prompt.label, lower, el("p", config?.policies ? "定时和模型在策略中设置。停用题目会停止该题的全部检测。" : "此开关控制全局默认定时；每个分组可在“自动测试题目”中单独覆盖。所有启用题目均可手动运行，停用题目才会停止全部方式。", "field-hint"), references, remove);
          card.append(body);
          const row = el("div", undefined, "bank-question");
          card.dataset.questionId = test.id;
          const handle = el("button", undefined, "bank-drag-handle");
          handle.type = "button";
          handle.disabled = tests.length < 2;
          handle.title = "拖动排序，也可用方向键上下移动";
          handle.setAttribute("aria-label", `调整题目顺序，第 ${index + 1} 题，${test.name}`);
          handle.setAttribute("aria-keyshortcuts", "ArrowUp ArrowDown");
          row.append(card, handle);
          questionList.append(row);
          enableQuestionDrag(questionList, handle, index, (target, {scrollIntoView = false} = {}) => {
            if (target < 0 || target >= tests.length || target === index) return;
            const openIDs = new Set(Array.from(questionList.querySelectorAll(".profile-card[open]"), c => c.dataset.questionId));
            const scrollBox = container.closest(".dialog-scroll");
            const scrollTop = scrollBox?.scrollTop;
            tests.splice(index, 1);
            tests.splice(target, 0, test);
            renderEditor(container, tests, onChange, config);
            for (const c of container.querySelectorAll(".bank-question > .profile-card")) c.open = openIDs.has(c.dataset.questionId);
            if (scrollBox) scrollBox.scrollTop = scrollTop;
            const moved = container.querySelectorAll(".bank-drag-handle")[target];
            moved.focus({preventScroll: true});
            if (scrollIntoView) moved.scrollIntoView?.({block: "nearest"});
            onChange();
          });
        });
        const addRow = el("div", undefined, "profile-add"),
          choice = el("select");
        choice.setAttribute("aria-label", "新题目模板");
        for (const [value, text] of [
          ["custom", "自定义题目"],
          ["candy", "糖果推理模板"],
          ["ciallo", "Ciallo 模板"],
        ])
          choice.append(new Option(text, value));
        const add = button("新增题目", () => {
          const template = (defaults.question_bank || defaults.tests).find((t) => t.id === choice.value);
          tests.push({
            ...structuredClone(
              template || {
                name: "自定义检测",
                enabled: true,
                prompt: "请回答以下问题：",
                expected: "",
                match_mode: "contains",
              },
            ),
            id: "p_" + randomID().replaceAll("-", "").slice(0, 20),
            model: "",
            judge: choice.value === "candy" ? "verdict" : "observe",
          });
          renderEditor(container, tests, onChange, config);
          container.querySelectorAll(".bank-question > details")[tests.length - 1].open = true;
          onChange();
        });
        add.disabled = tests.length >= 16008;
        addRow.append(
          choice,
          add,
          el("span", `${tests.length} 道题目 · 每组最多选择 8 道`, "field-hint"),
        );
        container.append(addRow);
      }
      function validate(tests, limit = 8) {
        if (!tests.length || tests.length > limit)
          throw Error("请配置 1–8 套检测方案。");
        for (const t of tests) {
          if (new TextEncoder().encode(t.name).length > 100)
            throw Error("方案名称过长，请缩短名称。");
          if (!t.name.trim() || !t.prompt.trim() || !t.expected.trim())
            throw Error("每套方案都需要名称、提示词和判定答案。");
          if (t.match_mode === "number" && !/^\d+$/.test(t.expected.trim()))
            throw Error("数字判定的答案须为整数。");
        }
      }
      function validateSelection(config, ids) {
        if (!ids?.length || ids.length > 8) throw Error("请从题库勾选 1–8 道题目。");
        if (new Set(ids).size !== ids.length || model.questions(config, ids).length !== ids.length) throw Error("选择了重复或已删除的题目，请重新选择。");
      }
      function validateBank(config) {
        validate(config.question_bank, 16008);
        if(config.policies) return;
        validateSelection(config, config.default_question_ids);
        for (const ids of Object.values(config.account_questions || {})) validateSelection(config, ids);
        for (const profile of Object.values(config.group_profiles || {})) { if (profile.schedule_override && !(profile.question_ids || []).length) continue; validateSelection(config, profile.question_ids); }
      }
      function renderSelector(container, config, ids, onChange, automatic = false) {
        container.replaceChildren();
        const count = el("p", "", "field-hint");
        const update = () => { count.textContent = `${automatic ? "本组自动测试" : "已选择"} ${ids.length}/8 道题目`; };
        update(); container.append(count);
        const search = field("搜索题库", "");
        search.input.type = "search";
        search.input.placeholder = "搜索题目名称、模型或提示词";
        container.append(search.label);
        const list = el("div", undefined, "question-options");
        const rows = [];
        for (const t of config.question_bank) {
          const row = el("label", undefined, "question-option"), check = el("input"), copy = el("span");
          check.type = "checkbox"; check.value = t.id; check.checked = ids.includes(t.id);
          check.setAttribute("aria-label", (automatic ? "自动测试：" : "选择题目：") + t.name);
          const title = el("strong");
          const setTitle = () => { title.textContent = t.name + " · " + (automatic ? (!t.enabled ? "已停用" : check.checked ? "本组自动 + 手动" : "本组仅手动") : model.questionMode(t)); };
          setTitle();
          copy.append(title, el("small",`${t.model || "跟随策略模型"} · 预期：${t.expected}`), el("small",t.prompt));
          row.append(check,copy); list.append(row); rows.push({row,text:[t.name,t.model,t.prompt].join(" ").toLowerCase()});
          check.addEventListener("change", () => {
            if (check.checked && ids.length >= 8) { check.checked = false; count.textContent = "每组最多选择 8 道题目，请先取消其他选择。"; return; }
            if (check.checked) ids.push(t.id); else ids.splice(ids.indexOf(t.id),1);
            update(); setTitle(); onChange();
          });
        }
        const empty = el("p", "没有匹配的题目，请调整搜索词。", "field-hint"); empty.hidden = true;
        search.input.addEventListener("input",()=>{ const query=search.input.value.trim().toLowerCase(); for(const item of rows) item.row.hidden=!item.text.includes(query); empty.hidden=rows.some(item=>!item.row.hidden); });
        container.append(list,empty,el("p",automatic ? "勾选 = 本组自动测试；不勾选 = 本组仅手动。所有启用题目均可在单账号的“立即智商检测”中选择。" : "题目内容统一在题库维护，手动测试可选择全部启用题目。", "field-hint"));
      }
      function openProfiles(id) {
        if (isBusy()) return;
        const account = getAccounts().find((a) => a.id === id);
        if (!account) return;
        if (editor) editor.d.remove();
        models.replaceChildren();
        const config = model.toBank(getConfig()),
          own = config.account_questions?.[String(id)],
          inherited = model.profiles(
            {
              ...config,
              account_questions: {
                ...config.account_questions,
                [String(id)]: undefined,
              },
            },
            id,
            account.group_ids,
          ).map(t => t.id);
        const box = dialog("智商检测方案 · " + account.name);
        editor = box;
        let tests = structuredClone(own || inherited),
          saving = false;
        const inheritLabel = el("label", undefined, "check"),
          inherit = el("input");
        inherit.type = "checkbox";
        inherit.checked = !own;
        inheritLabel.append(inherit, el("span", "继承分组 / 全局智商检测方案"));
        const hint = el(
            "p",
            "从统一题库勾选此账号要检测的题目；题目内容请到全局设置的题库中编辑。",
            "field-hint",
          ),
          container = el("div", undefined, "profile-editor");
        box.body.append(inheritLabel, hint, container);
        const draw = () => {
          container.inert = inherit.checked;
          container.classList.toggle("inherited", inherit.checked);
          renderSelector(container, config, tests, () => {});
        };
        inherit.addEventListener("change", () => {
          if (inherit.checked) tests = structuredClone(inherited);
          draw();
        });
        draw();
        const notice = el("span", "仅保存当前账号的方案", "muted"),
          actions = el("div");
        const close = () => {
          if (saving) return;
          box.d.close(); box.d.remove(); editor = null;
        };
        const cancel = button("取消", () => close()),
          save = button(
            "保存方案",
            async () => {
              if (saving) return;
              try {
                if (!inherit.checked) validateSelection(model.toBank(getConfig()), tests);
                saving = true;
                setBusy(true);
                box.body.inert = true;
                cancel.disabled = true;
                save.disabled = true;
                notice.textContent = "正在保存…";
                const latest = await bridge.request("config.load");
                const config = model.loadConfig(defaults, latest.config);
                config.account_questions = {...config.account_questions};
                if (!inherit.checked) validateSelection(config, tests);
                if (inherit.checked) delete config.account_questions[String(id)];
                else
                  config.account_questions[String(id)] = structuredClone(tests);
                const response = await bridge.request("config.save", {
                  config,
                });
                setConfig(response.config);
                saving = false;
                close(true);
                notify("此账号的智商检测方案已保存。", true);
              } catch (error) {
                notice.textContent = error.message;
                notice.className = "danger-text";
              } finally {
                saving = false;
                setBusy(false);
                box.body.inert = false;
                cancel.disabled = false;
                save.disabled = false;
              }
            },
            "primary",
          );
        actions.append(cancel, save);
        box.footer.append(notice, actions);
        box.head.append(button("×", () => close(), "close-button"));
        box.d.addEventListener("cancel", (e) => {
          e.preventDefault();
          close();
        });
        box.d.showModal();
      }
      function openGroupProfiles(group, draft, onApplied) {
        if (isBusy()) return;
        const original = draft.group_profiles?.[String(group.id)];
        const box = dialog("分组自动测试 · " + group.name);
        const selectedIDs = p => p?.schedule_override ? [...(p.question_ids || [])] : model.questions(draft,p ? p.question_ids : draft.default_question_ids).filter(t=>!t.manual_only).map(t=>t.id);
        let tests = selectedIDs(original);
        const inheritLabel = el("label", undefined, "check"),
          inherit = el("input");
        inherit.type = "checkbox";
        inherit.checked = !original;
        inheritLabel.append(inherit, el("span", "自动测试跟随全局默认"));
        const priority = field(
          "分组方案优先级",
          String(original?.priority || 100),
        );
        priority.input.type = "number";
        priority.input.min = "1";
        priority.input.max = "100000";
        const container = el("div", undefined, "profile-editor");
        const draw = () => {
          container.inert = inherit.checked;
          priority.input.disabled = inherit.checked;
          container.classList.toggle("inherited", inherit.checked);
          renderSelector(container, draft, tests, () => {}, true);
        };
        inherit.addEventListener("change", () => {
          if (inherit.checked) tests = selectedIDs();
          draw();
        });
        draw();
        const advanced = el("details", undefined, "question-advanced");
        advanced.append(el("summary", "多分组优先级（可选）"), priority.label, el("p", "账号属于多个已选题的分组时，采用优先级数值最小的一组；同值采用分组 ID 最小的一组，不合并题目。账号独立选题优先于分组。", "field-hint"));
        box.body.append(inheritLabel, el("p", "只设置这个分组每道题是否自动测试，不影响其他分组。全部取消即本组只手动；自动运行仍需开启全局定时并纳入检测范围。", "field-hint"), container, advanced);
        const notice = el("span", "应用后，还需在检测设置中保存", "muted");
        const close = () => { box.d.close(); box.d.remove(); };
        const apply = button(
          "应用到设置",
          () => {
            try {
              const value = Number(priority.input.value);
              if (!inherit.checked) {
                if (tests.length) validateSelection(draft, tests);
                if (!Number.isInteger(value) || value < 1 || value > 100000)
                  throw Error("优先级须为 1–100000 的整数。");
              }
              draft.group_profiles = { ...draft.group_profiles };
              if (inherit.checked)
                delete draft.group_profiles[String(group.id)];
              else
                draft.group_profiles[String(group.id)] = {
                  priority: value,
                  schedule_override: true,
                  question_ids: structuredClone(tests),
                };
              close(true);
              onApplied();
            } catch (error) {
              notice.textContent = error.message;
              notice.className = "danger-text";
            }
          },
          "primary",
        );
        const actions = el("div");
        actions.append(
          button("取消", () => close()),
          apply,
        );
        box.footer.append(notice, actions);
        box.head.append(button("×", () => close(), "close-button"));
        box.d.addEventListener("cancel", (e) => {
          e.preventDefault();
          close();
        });
        box.d.showModal();
      }
      function renderRun(job) {
        if (!run) return;
        const wasPending = run.pending;
        run.reconnect.hidden = true;
        run.job = job;
        run.pending = ["running", "queued", "cancelling"].includes(job.status);
        run.submitting = false;
        run.retryPayload = null;
        run.progress.textContent = job.status === "queued" ? `排队中（第 ${job.queue_position} 位）${job.waiting_for_account ? " · 等待该账号当前检测结束" : ""}`
          : job.status === "running" ? `运行中（第 ${Math.min(job.completed + 1, job.total)} 题/共 ${job.total} 题）`
          : job.status === "cancelling" ? "正在取消该账号的测试…"
          : `空闲${job.status === "idle" ? " · 请选择题目开始测试" : ` · ${job.status === "completed" ? "上次已完成" : job.status === "cancelled" ? "上次已取消" : "上次执行失败"} ${job.completed}/${job.total}`}`;
        run.output.replaceChildren();
        if (!job.results.length)
          run.output.append(
            el(
              "p",
              job.status === "queued" ? "有空位后自动开始，关闭窗口不影响排队。" : run.pending ? "正在等待模型回答…" : "没有完成的回答。",
              "field-hint",
            ),
          );
        for (const item of job.results) {
          const card = el("section", undefined, "run-result"),
            r = item.result;
          card.append(
            el(
              "h3",
              `${item.name} · ${(item.mode || job.mode) === "connection" && r.status === "pass" ? "连接成功" : statusNames[r.status] || r.status}`,
            ),
            el(
              "p",
              `${r.model} · ${(r.duration_ms / 1000).toFixed(1)} 秒`,
              "field-hint",
            ),
            el(
              "pre",
              [r.message, r.answer].filter(Boolean).join("\n\n") || "没有回答",
            ),
          );
          append503Label(card.querySelector("h3"), r);
          appendDetail(card, r);
          run.output.append(card);
        }
        if (job.error) run.output.append(el("p", job.error, "danger-text"));
        run.start.disabled = job.status === "cancelling";
        run.start.textContent = run.pending && job.status !== "cancelling" ? "追加到队列" : "开始测试";
        run.cancel.disabled = !run.pending || job.status === "cancelling";
        run.inputs.inert = false;
        if (!run.pending && wasPending) refresh();
      }
      async function poll() {
        if (!alive || !run) return;
        clearTimeout(pollTimer);
        const current = run, revision = run.revision;
        try {
          const job = current.retryPayload
            ? await bridge.request("manual.start", current.retryPayload)
            : await bridge.request("manual.account", {account_id:current.accountID});
          if (!alive || run !== current || revision !== run.revision) return;
          renderRun(job);
          if (run.pending) pollTimer = setTimeout(poll, 1500);
        } catch (error) {
          if (!alive || run !== current || revision !== run.revision) return;
          run.progress.textContent = error.message + "（任务可能仍在后台执行，可点重新连接）";
          run.reconnect.hidden = false;
        }
      }
      function openRun(id, mode) {
        const site=id<0;
        if (!bridge.manual) {
          notify("请在独立页面使用单账号立即测试。");
          return;
        }
        if (run) {
          run.d.remove();
          clearTimeout(pollTimer);
        }
        const account = getAccounts().find((a) => a.id === id);
        if (!account) return;
        models.replaceChildren();
        const box = dialog(
            mode === "connection" ? (site?"本站 Key 连接测试":"测试账号连接") : "立即智商检测",
          ),
          config = getConfig().policies ? model.policyConfig(getConfig(),id,model.owners(account)) : getConfig(),
          inputs = el("div"),
          info = el("p", site ? "本站 Key · "+account.name : `${account.name} · #${id}`, "run-account");
        inputs.append(info);
        if (site) inputs.append(el("p", "按 Key 当前绑定的通道发起真实请求，可能消耗额度。只记录检测结果，不触发插件调度或熔断。", "field-hint"));
        const choice = config.policies && model.policyChoice(config, id, model.owners(account));
        if (choice && !choice.selected) {
          inputs.append(el("p", `未分配检测策略。可直接手动测试，默认模型取自「${choice.policy.name}」。`, "field-hint"));
        }
        if (account.schedule_enabled === false) {
          inputs.append(el("p", "账号已暂停调度。手动测试只请求这个账号，测试后仍保持暂停。", "field-hint"));
        }
        const modelField = field("测试模型", config.model);
        const modelPicker=el("select");modelPicker.hidden=true;modelPicker.setAttribute("aria-label","可用模型（完整列表）");modelPicker.addEventListener("change",()=>{if(modelPicker.value){modelField.input.value=modelPicker.value;modelField.input.dispatchEvent(new Event("input",{bubbles:true}));}});
        modelField.input.placeholder = "选择模型或手填模型 ID";
        modelField.input.maxLength = 128;
        const prompt = field(
          "自定义提示词",
          "请简短回复：连接正常。",
          "textarea",
        );
        prompt.input.maxLength = 16000;
        const feedback = el(
          "p",
          site ? "请填写该 Key 可用的模型。" : "可直接填写模型，也可从账号的模型列表选择。",
          "field-hint",
        );
        const selected = [];
        if (mode === "connection")
          inputs.append(
            modelField.label,
            modelPicker,
            ...(site ? [] : [button("获取模型列表", () => loadModels(id, feedback, modelPicker))]),
            feedback,
            prompt.label,
          );
        else {
          inputs.append(
            el(
              "p",
              site ? "勾选要测的题目，每次最多 8 道。" : "所有启用的题库题目均可手动选择，与本组自动测试开关无关；每次最多 8 道，仅检测当前账号。",
              "field-hint",
            ),
          );
          const preset = new Set(!site && choice && !choice.selected ? [] : model.profiles(config,id,model.owners(account)).filter(t=>t.enabled).map(t=>t.id));
          for (const test of model.manualProfiles(config,id,model.owners(account))) {
            const label = el("label", undefined, "run-profile"),
              check = el("input");
            check.type = "checkbox";
            check.checked = preset.has(test.id);
            check.addEventListener("change",()=>{ if (selected.filter(e=>e.checked).length>8) { check.checked=false; feedback.textContent="每次最多选择 8 道题目。"; } });
            check.value = test.id;
            label.append(
              check,
              el(
                "span",
                `${test.name} · ${test.model || config.model || "未设置模型"} · 手动可用`,
              ),
            );
            selected.push(check);
            inputs.append(label);
          }
          feedback.textContent="勾选本次要测的题目；运行中可继续追加，重复题目自动去重。";
          inputs.append(feedback);
        }
        const progress = el("p", "正在读取测试状态…", "field-hint run-progress"),
          output = el("div", undefined, "run-output"),
          actions = el("div");
        const reconnect = button("重新连接", () => {
          reconnect.hidden = true;
          poll();
        });
        reconnect.hidden = true;
        const cancel = button("取消测试", async () => {
          const current = run,
            jobID = run.job.id;
          run.revision++;
          clearTimeout(pollTimer);
          cancel.disabled = true;
          start.disabled = true;
          try {
            const job = await bridge.request("manual.cancel", {
              request_id: jobID,
            });
            if (alive && run === current && run.job.id === jobID) {
              renderRun(job);
              feedback.textContent = "已取消该账号的运行任务和等待项。";
              if (run.pending) pollTimer = setTimeout(poll, 500);
            }
          } catch (error) {
            progress.textContent = error.message;
          } finally {
            if (run === current) { cancel.disabled = !run.pending || run.job?.status === "cancelling"; start.disabled = run.job?.status === "cancelling"; if (run.pending) pollTimer = setTimeout(poll, 500); }
          }
        });
        cancel.disabled = true;
        const start = button(
          "开始测试",
          async () => {
            if (run.submitting || isBusy()) return;
            const payload = {
              request_id: randomID(),
              account_id: id,
              mode,
            };
            if (mode === "connection") {
              payload.model = modelField.input.value.trim();
              payload.prompt = prompt.input.value.trim();
              if (!payload.model || !payload.prompt) {
                progress.textContent = "请填写模型和提示词。";
                return;
              }
            } else {
              payload.profile_ids = selected
                .filter((e) => e.checked)
                .map((e) => e.value);
              if (!payload.profile_ids.length || payload.profile_ids.length > 8) {
                progress.textContent = "请从题库选择 1–8 道题目。";
                return;
              }
            }
            clearTimeout(pollTimer);
            run.revision++;
            run.submitting = true;
            run.pending = true;
            start.disabled = true;
            inputs.inert = true;
            output.replaceChildren();
            progress.textContent = "正在提交测试…";
            cancel.disabled = true;
            const previousJob = run.job;
            run.job = { id: payload.request_id };
            const current = run;
            try {
              const job = await bridge.request("manual.start", payload);
              if (!alive || run !== current) return;
              renderRun(job);
              feedback.textContent = job.added === 0 ? "所选题目已在运行或等待队列中，无需重复添加。"
                : job.status === "queued" ? `已加入队列 · ${job.added} 道题`
                : `已追加 ${job.added} 道题到${site?"通道":"该账号"}队列`;
              if (run.pending) pollTimer = setTimeout(poll, 1000);
            } catch (error) {
              if (!alive || run !== current) return;
              const rejected =
                Number.isInteger(error.status) &&
                error.status >= 400 &&
                error.status < 500;
              if (rejected && previousJob?.status) renderRun(previousJob);
              else {
                run.pending = !rejected;
                run.submitting = !rejected;
                start.disabled = !rejected;
                inputs.inert = !rejected;
              }
              run.retryPayload = rejected ? null : payload;
              feedback.textContent = error.message;
              progress.textContent = error.message + (rejected ? "" : "；提交结果未知，请重新连接确认，避免重复测试。");
              if (rejected && run.pending) pollTimer = setTimeout(poll, 1500);
              reconnect.hidden = rejected;
            }
          },
          "primary",
        );
        const close = () => {
          box.d.close();
        };
        box.head.append(button("×", close, "close-button"));
        progress.setAttribute("role", "status");
        const management = el("details", undefined, "question-advanced");
        const cancelAll = button("取消全部手动测试", async () => {
          const current = run;
          cancelAll.disabled = true;
          try {
            await bridge.request("manual.cancelAll");
            if (run === current) { feedback.textContent = "已取消全部账号的手动任务及排队项。"; current.revision++; poll(); }
          } catch (error) { if (run === current) feedback.textContent = error.message; }
          finally { cancelAll.disabled = false; }
        }, "danger-text");
        management.append(el("summary", "全部手动任务"), el("p", "取消所有账号的手动测试和等待项。自动检测继续执行。", "field-hint"), cancelAll);
        box.body.append(inputs, progress, output, reconnect);
        if (!site) box.body.append(management);
        actions.append(button("关闭", close), cancel, start);
        box.footer.append(
          el(
            "span",
            "每题超时 300 秒 · 关闭窗口后任务继续",
            "muted",
          ),
          actions,
        );
        run = {
          ...box,
          inputs,
          progress,
          output,
          start,
          cancel,
          reconnect,
          pending: false,
          submitting: false,
          accountID: id,
          revision: 0,
          job: null,
        };
        box.d.showModal();
        poll();
      }
      function showResults(account) {
        const box = dialog("智商检测 · " + account.name);
        for (const test of model.resultProfiles(getConfig(), account)) {
          const assessment = account.tests?.find((a) => a.id === test.id),
            last = assessment?.last,
            card = el("section", undefined, "run-result");
          card.append(
            el(
              "h3",
              `${test.name} · ${!test.enabled ? "未启用" : last ? statusNames[last.status] + (last.status === "wrong" ? (model.isVerdict(test) ? "（判定降智）" : "（波动）") : "") : "待检测"}`,
            ),
            el(
              "p",
              `模型：${test.model || getConfig().model || "未设置"} · 正常 ${assessment?.passed || 0}/${assessment?.answered || 0} 次`,
              "field-hint",
            ),
          );
          const bars = el("div", undefined, "bars");
          for (const status of assessment?.history || []) {
            const bar = el(
              "span",
              undefined,
              "bar " + (Object.hasOwn(statusNames, status) ? status : "error"),
            );
            bar.title = statusNames[status] || "错误";
            bars.append(bar);
          }
          card.append(bars);
          if (last)
            card.append(
              el(
                "p",
                `${last.model} · ${(last.duration_ms / 1000).toFixed(1)} 秒 · ${new Date(last.at).toLocaleString("zh-CN")}`,
                "field-hint",
              ),
              el(
                "pre",
                [last.message, last.answer].filter(Boolean).join("\n\n") ||
                  "无回答预览",
              ),
            );
          append503Label(card.querySelector("h3"), last);
          appendDetail(card, last);
          box.body.append(card);
        }
        box.footer.append(
          el("span", "每套方案独立判定与统计", "muted"),
          button("关闭", () => {
            box.d.close();
            box.d.remove();
          }),
        );
        box.d.addEventListener("close", () => box.d.remove());
        box.d.showModal();
      }
      addEventListener("pagehide", () => {
        alive = false;
        clearTimeout(pollTimer);
      });
      addEventListener("monitor.auth-lost", () => {
        alive = false;
        clearTimeout(pollTimer);
      });
      return {
        renderEditor,
        renderSelector,
        validateBank,
        validate,
        openProfiles,
        openGroupProfiles,
        openRun,
        showResults,
      };
    },
  };
})();
