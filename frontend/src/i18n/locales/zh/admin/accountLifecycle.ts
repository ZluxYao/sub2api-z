export default {
  accountLifecycle: {
    title: '账号生命周期',
    description: '查看在役与历史归档账号的全周期产出、Token、成功率、错误分布与复盘档案',
    tabs: {
      active: '当前使用',
      archived: '历史账号',
      all: '全部账号'
    },
    ranges: {
      today: '今日',
      '7d': '近 7 天',
      '30d': '近 30 天',
      all: '全生命周期',
      custom: '自定义'
    },
    actions: {
      syncRecent: '刷新聚合',
      fullBackfill: '全量回填历史',
      syncing: '同步中...',
      syncSuccess: '生命周期数据已同步（耗时 {ms}ms）',
      syncFailed: '同步失败',
      viewDetail: '生命周期档案',
      editProfile: '编辑复盘档案',
      saveProfile: '保存并完成',
      cancel: '取消',
      applyCustomRange: '应用'
    },
    meta: {
      lastSynced: '最近聚合：{time}',
      notSyncedYet: '尚未同步',
      daysUnit: '{days} 天',
      activeDaysHint: '活跃 {days} 天',
      autoInferred: '自动推断',
      noEmail: '未识别邮箱',
      directProxy: '直连'
    },
    overview: {
      accountsCount: '覆盖账号数',
      activeArchivedSplit: '在役 {active} · 历史 {archived}',
      totalStandardCost: '官方标准产额',
      userAndAccountCost: '用户实扣 ${user} · 账号折算 ${account}',
      totalTokens: '累计 Token',
      cacheHitRate: '缓存命中率 {rate}',
      effectiveSuccessRate: '有效成功率（不含 429）',
      totalSuccessRate: '总成功率 {rate} · 非 429 报错 {errors}',
      avgSurvival: '平均存活 / 均产',
      avgCostPerAccount: '单号均产 ${cost}'
    },
    filters: {
      searchPlaceholder: '搜索账号名、ID、邮箱、批次或复盘备注...',
      allPlatforms: '全部平台',
      allArchiveReasons: '全部归档原因',
      allStatuses: '全部状态',
      sortBy: '排序',
      startDate: '开始日期',
      endDate: '结束日期',
      sortOptions: {
        standard_cost: '按官方产额',
        user_cost: '按用户实扣',
        total_tokens: '按总 Token',
        success_requests: '按成功请求数',
        effective_success_rate: '按有效成功率',
        error_total: '按报错总数',
        error_403: '按 403 次数',
        error_503: '按 503/529 次数',
        survival_days: '按存活天数',
        archived_at: '按归档时间',
        created_at: '按入库时间'
      }
    },
    columns: {
      account: '账号与档案',
      stageAndStatus: '阶段 / 状态',
      survival: '服役与活跃',
      cost: '产额（标准 / 实扣）',
      tokens: 'Token 与缓存率',
      successRate: '成功率',
      errors: '错误分布',
      latency: '平均首字 / 耗时',
      actions: '操作'
    },
    archiveReasons: {
      none: '未分类',
      banned_403: '封号 / 403',
      auth_invalid: '认证失效 / 401',
      degraded: '严重降智',
      expired: '套餐 / 账号过期',
      manual: '手动淘汰',
      other: '其他原因'
    },
    archiveDistribution: '历史归档死因分布',
    empty: {
      active: '当前筛选条件下暂无在役账号数据',
      archived: '暂无历史归档账号（删除账号后会自动保留完整历史与分组快照）',
      all: '暂无账号生命周期数据'
    },
    detail: {
      title: '账号生命周期档案',
      lifetimeStrip: '全生命周期累计',
      selectedRangeSummary: '当前区间统计',
      milestones: {
        registered: '注册时间',
        created: '入库时间',
        firstUsed: '首次产出',
        lastUsed: '最近使用',
        expires: '到期时间',
        archived: '归档时间',
        unset: '未记录'
      },
      cards: {
        standardCost: '官方标准产额',
        accountCost: '账号折算成本',
        userCost: '用户实扣金额',
        roiMultiple: '回本倍数（标准产额 ÷ 月费）',
        roiHint: '月费 {cost} {currency}',
        totalTokens: 'Token 构成',
        inputTokens: '输入 Input',
        outputTokens: '输出 Output',
        cacheRead: '缓存读取',
        cacheCreate: '缓存写入',
        cacheHitRate: '缓存命中率',
        reliability: '成功率与性能',
        effectiveRate: '有效成功率（不含 429）',
        totalRate: '总成功率（含 429）',
        successRequests: '成功请求',
        avgTtft: '平均首字 TTFT',
        avgDuration: '平均总耗时',
        modelMismatch: '模型名不一致',
        errorBreakdown: '上游错误拆解'
      },
      snapshot: {
        proxy: '代理',
        groups: '分组快照',
        lastError: '最后错误信息',
        noGroups: '无分组'
      },
      trendTitle: '每日产出与稳定性趋势',
      trendCostSeries: '官方产额 (USD)',
      trendRequestsSeries: '成功请求',
      trendErrorsSeries: '上游报错',
      noTrendData: '该时间区间暂无每日聚合数据',
      relatedTitle: '同邮箱历史服役记录（{email}）',
      relatedHint: '点击可切换查看该邮箱的其他服役周期',
      eventsTitle: '生命周期事件时间线',
      eventsEmpty: '暂无记录的生命周期事件（后续状态变化、换代理、401/403/429/503 与归档会自动留痕）',
      degradationSlotHint: '已预留降智/恢复事件槽位，后续内置检测模块后自动汇入本时间线',
      profileSection: '复盘与扩展档案（预留资产对接字段）',
      profileSaved: '复盘档案已保存',
      profileSaveFailed: '保存复盘档案失败',
      fields: {
        archiveReason: '淘汰 / 归档原因',
        registeredAt: '注册日期',
        upgradeStatus: '升级状态 / 套餐备注',
        upgradeStatusPlaceholder: '如：Plus 续订中 / Pro / 已降级',
        sourceBatch: '号源 / 批次标签',
        sourceBatchPlaceholder: '如：2026-12-A批 / 土耳其卡',
        monthlyCost: '采购 / 月费成本',
        monthlyCostPlaceholder: '用于计算回本倍数，如 20',
        accountEmail: '关联邮箱（同邮箱复盘键）',
        accountEmailPlaceholder: '自动识别，可手工修正',
        reviewNotes: '复盘备注',
        reviewNotesPlaceholder: '记录该号存活表现、异常现象、代理或卡段经验...'
      },
      eventTypes: {
        created: '接入建号',
        updated: '配置更新',
        proxy_changed: '代理变更',
        groups_changed: '分组变更',
        status_changed: '状态变更',
        schedulable_changed: '调度开关',
        reauthorized: '重新授权',
        oauth_401_recovered: '401 自愈成功',
        oauth_401_failed: '认证失效',
        error_403: '403 异常',
        rate_limited_429: '429 限流',
        overloaded_503: '503/529 过载',
        temp_unschedulable: '临时不可调度',
        error_cleared: '清除错误',
        expired: '已过期',
        archived: '归档删除',
        profile_updated: '更新复盘',
        degradation_changed: '降智变化'
      }
    }
  }
}
