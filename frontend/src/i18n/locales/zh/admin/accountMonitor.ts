export default {
  accountMonitor: {
    title: '账号管理',
    description: '内置自有账号管理面板：包含 OAuth / SIWC 授权、保号护栏、智商检测、额度统计、自动调度、供应商与 503 统计',
    dispatchModes: {
      off: '关闭（仅手动检测）',
      shadow: '影子模式（仅检测与模拟记录，不挪组）',
      active: '自动调度生效'
    },
    statuses: {
      normal: '正常',
      mild_degraded: '微降智',
      degraded: '降智',
      unknown: '未判定'
    },
    roundResults: {
      normal: '正常',
      wobble: '有波动',
      degraded: '降智',
      error: '出错',
      skipped: '跳过'
    },
    matchModes: {
      contains: '包含指定文本',
      number: '包含独立数字',
      exact: '精确匹配',
      regex: '正则表达式'
    },
    roles: {
      judge: '判定为降智',
      observe: '仅观察（算波动）'
    },
    policySources: {
      account: '账号指定',
      status: '状态策略',
      default: '默认策略',
      disabled: '已停用',
      none: '未分配'
    },
    tabs: {
      oauth: 'OAuth 主账号',
      apikey: 'API Key（仅测智商）',
      all: '全部账号'
    },
    filters: {
      all: '全部状态',
      unbound: '未绑定健康分组',
      upgradeReady: '可升级',
      expiringSoon: '快到期',
      stopped: '停调待处理',
      allRegions: '全部地区',
      searchPlaceholder: '搜索账号名、ID、代理或地区...'
    },
    actions: {
      refresh: '刷新',
      settings: '检测与调度设置',
      probeNow: '立即检测',
      probing: '检测中...',
      accountSettings: '账号设置',
      resume: '恢复调度',
      batchProbe: '批量检测 ({count})',
      batchSetHealthy: '批量设健康分组',
      useCurrentAsHealthy: '一键当前分组设为健康分组',
      saveAndFinish: '保存并完成',
      cancel: '取消',
      exportJson: '导出 JSON',
      importJson: '导入 JSON',
      addQuestion: '新增题目',
      addPolicy: '新增策略',
      unbindAndDelete: '解绑并删除',
      importLegacyPlugin: '从旧插件导入'
    },
    summary: {
      normal: '正常',
      mildDegraded: '微降智',
      degraded: '降智',
      unknown: '未判定',
      healthyBound: '健康分组绑定',
      boundSplit: '已绑 {bound} · 未绑 {unbound}',
      paidNormalRate: '付费账号正常率',
      paidSplit: '正常 {normal} / {total}',
      regionPanelTitle: '按充值地区正常率与可升级存活率'
    },
    columns: {
      account: '账号 / 套餐 / 地区',
      status: '监控状态 / 连续正常',
      groups: '健康分组 / 当前分组',
      policy: '生效策略',
      bars: '智商色条（点击查回复）',
      actions: '操作'
    },
    labels: {
      healthyGroups: '健康分组',
      currentGroups: '当前分组',
      unboundHint: '未绑定（只检测，不自动调组）',
      apiKeyNoMove: 'API Key · 不挪组（仅监控智商）',
      mildGroupSlot: '微降智分组',
      degradedGroupSlot: '降智分组',
      notConfigured: '未设置（仅标记不挪组）',
      streakDays: '连续正常 {days} 天',
      cooldownUntil: '冷却至 {time}',
      stopBadge: 'HTTP {code} 停调待处理',
      noRunsYet: '暂无检测记录',
      usedBy: '使用位置：{names}',
      selectedCount: '已选 {count} 个账号',
      emptyAccounts: '当前筛选条件下暂无账号'
    },
    rulesCard: {
      title: '分组自动调度 3 条固定规则（零黑盒）',
      ruleNormal: '正常：移出「微降智分组」「降智分组」→ 放回该账号的「健康分组」',
      ruleMild: '微降智：移出「健康分组」「降智分组」→ 放入「微降智分组」（未设则仅标记不挪组）',
      ruleDegraded: '降智：移出「健康分组」「微降智分组」→ 放入「降智分组」',
      ruleSafety: '安全保护：未绑定健康分组的号、API Key 账号永不挪组；账号上其他无关分组保持不动。'
    },
    settingsModal: {
      title: '降智监控与调度设置',
      tabs: {
        dispatch: '调度与分组',
        questions: '题库管理',
        policies: '检测策略',
        logs: '调度日志'
      },
      fields: {
        dispatchMode: '运行模式',
        mildGroup: '全局微降智分组（可选）',
        degradedGroup: '全局降智分组',
        defaultPolicy: '全局默认策略',
        normalPolicy: '正常状态策略（可选）',
        mildPolicy: '微降智复查策略（可选）',
        degradedPolicy: '降智冷却复测策略（可选）',
        degradeRounds: '连续答错判降智轮数',
        recoverRounds: '连续答对恢复轮数',
        mildReviewInterval: '微降智复查间隔（分钟）',
        degradedCooldown: '降智冷却时长（小时）',
        upgradeDays: '可升级连续正常天数',
        expiryDays: '快到期提醒天数',
        minNormalReserve: '正常池最低保留数（熔断）',
        maxConcurrent: '最大并发检测数',
        obs503Enabled: '启用 503 观察转微降智',
        obs503Window: '503 统计窗口（分钟）',
        obs503Threshold: '503 触发阈值（次）',
        obs503CountRetry: '微降智/冷却复测连续 503 从第 2 轮起计错',
        stopCodes: '命中状态码立即停调（逗号分隔，如 401,403）'
      },
      questionForm: {
        name: '题目名称',
        prompt: '提示词',
        expectedAnswer: '判定答案',
        matchMode: '判定方式',
        role: '答错时',
        enabled: '启用此题目'
      },
      policyForm: {
        name: '策略名称',
        model: '检测模型',
        reasoningEffort: '推理强度',
        timeoutSeconds: '超时（秒）',
        scheduleEnabled: '开启定时检测',
        intervalMinutes: '检测间隔（分钟）',
        jitterPercent: '随机抖动（%）',
        questions: '选用题目'
      },
      importTitle: '导入题库 JSON',
      importPlaceholder: '粘贴题库 JSON 数组...',
      importReplace: '替换现有全部题目（勾选前会先解绑旧题）',
      importConfirm: '确认导入',
      deleteConflictTitle: '该对象正在被引用',
      deleteConflictHint: '以下位置正在引用它：{names}。你可以取消，或点击「解绑并删除」。',
      noLogs: '暂无调度或影子模拟记录'
    },
    accountModal: {
      title: '单账号监控与健康分组设置',
      healthyGroups: '健康分组（多选）',
      healthyGroupsHint: '恢复正常时将自动放回所选分组；留空表示仅检测不调组（已自动排除微降智/降智分组）。',
      apiKeyReadonlyHint: 'API Key 账号不参与分组挪动，仅支持智商检测与色条监控。',
      policyOverride: '检测策略',
      followDefault: '跟随状态 / 默认策略',
      disableSchedule: '停用该账号定时检测',
      autoDispatch: '参与自动调组',
      manualStatus: '当前监控状态',
      region: '充值地区',
      regionPlaceholder: '如：美区 / 土区 / 菲区',
      renewalOff: '标记为「取消续订」'
    },
    batchModal: {
      title: '批量设置健康分组（已选 {count} 个账号）',
      hint: '仅对所选 OAuth 主账号生效，API Key 账号自动跳过。',
      clearHint: '不勾选任何分组即清空健康分组（改为仅检测不调组）。'
    },
    runModal: {
      title: '检测详情与上游返回',
      answer: '模型回复',
      expected: '判定规则',
      preview: '上游返回片段（已脱敏）',
      copy: '复制详情',
      copied: '已复制'
    },
    messages: {
      saved: '设置已保存',
      probeDone: '检测完成：{result}',
      batchProbeDone: '批量检测完成（共 {count} 个账号）',
      batchHealthyDone: '已更新 {updated} 个账号健康分组（跳过 {skipped} 个）',
      resumed: '已解除停调并恢复调度',
      imported: '成功导入 {count} 道题目',
      exported: '已复制题库 JSON 到剪贴板',
      deleted: '已删除',
      legacyImportDone: '导入完成：账号状态 {states}、检测记录 {runs}、题目 {questions}、策略 {policies}、生命周期事件 {events}'
    },
    legacyImport: {
      title: '从旧插件（local.account-monitor）一键导入',
      safetyNotice: '只读导入：绝不修改或删除旧插件的原有配置与 KV，且不会自动开启 active 自动挪组。可重复执行，已存在记录自动去重跳过。',
      notFound: '未在当前数据库或 Redis 中检测到旧插件（local.account-monitor）的配置或历史数据。',
      detectedVersion: '检测到旧插件版本 {version}（当前状态：{state}）',
      statQuestions: '题库题目',
      statPolicies: '检测策略',
      statRegions: '地区 / 续订标记',
      statStates: '账号状态 / 停调',
      statRuns: '历史检测轮次',
      statLogs: '调度日志',
      detectedGroups: '识别到的旧插件通道分组：正常 {healthy} · 微降智 {mild} · 降智 {degraded}',
      optionsTitle: '选择要导入的内容',
      optConfig: '全局配置（微降智/降智分组槽、503 阈值、停调状态码、连续轮数，保持当前运行模式）',
      optQuestions: '题库题目（按名称与提示词自动去重）',
      optPolicies: '检测策略（按名称自动去重并关联题目）',
      optAccountStates: '账号状态、地区、取消续订、停调记录与历史降智时间线（同步写入账号生命周期事件）',
      optHealthyGroups: '用旧插件「正常通道」分组为未绑定的 OAuth 主账号初始化健康分组',
      optHistory: '历史智商检测记录（填充主表色条与详情，按时间自动去重）',
      optLogs: '历史调度事件日志',
      startImport: '开始导入',
      importing: '导入中...'
    }
  }
}
