export default {
  accountLifecycle: {
    title: 'Account Lifecycle',
    description: 'Track full-lifetime output, tokens, success rates, error profiles, and post-mortem archives for active and historical accounts',
    tabs: {
      active: 'Active',
      archived: 'Historical',
      all: 'All Accounts'
    },
    ranges: {
      today: 'Today',
      '7d': 'Last 7d',
      '30d': 'Last 30d',
      all: 'All Time',
      custom: 'Custom'
    },
    actions: {
      syncRecent: 'Refresh Rollup',
      fullBackfill: 'Full Backfill',
      syncing: 'Syncing...',
      syncSuccess: 'Lifecycle data synced ({ms}ms)',
      syncFailed: 'Sync failed',
      viewDetail: 'Lifecycle Dossier',
      editProfile: 'Edit Review Profile',
      saveProfile: 'Save & Finish',
      cancel: 'Cancel',
      applyCustomRange: 'Apply'
    },
    meta: {
      lastSynced: 'Last rollup: {time}',
      notSyncedYet: 'Not synced yet',
      daysUnit: '{days}d',
      activeDaysHint: 'Active {days}d',
      autoInferred: 'Auto',
      noEmail: 'No email detected',
      directProxy: 'Direct'
    },
    overview: {
      accountsCount: 'Accounts in Scope',
      activeArchivedSplit: 'Active {active} · Historical {archived}',
      totalStandardCost: 'Standard Cost Output',
      userAndAccountCost: 'User ${user} · Account ${account}',
      totalTokens: 'Total Tokens',
      cacheHitRate: 'Cache hit {rate}',
      effectiveSuccessRate: 'Effective Success (excl. 429)',
      totalSuccessRate: 'Total {rate} · Non-429 errors {errors}',
      avgSurvival: 'Avg Survival / Output',
      avgCostPerAccount: '${cost} / account'
    },
    filters: {
      searchPlaceholder: 'Search name, ID, email, batch, or notes...',
      allPlatforms: 'All Platforms',
      allArchiveReasons: 'All Archive Reasons',
      allStatuses: 'All Statuses',
      sortBy: 'Sort',
      startDate: 'Start date',
      endDate: 'End date',
      sortOptions: {
        standard_cost: 'By Standard Cost',
        user_cost: 'By User Cost',
        total_tokens: 'By Total Tokens',
        success_requests: 'By Success Requests',
        effective_success_rate: 'By Effective Success Rate',
        error_total: 'By Total Errors',
        error_403: 'By 403 Errors',
        error_503: 'By 503/529 Errors',
        survival_days: 'By Survival Days',
        archived_at: 'By Archived Time',
        created_at: 'By Created Time'
      }
    },
    columns: {
      account: 'Account & Profile',
      stageAndStatus: 'Stage / Status',
      survival: 'Survival & Active',
      cost: 'Cost (Std / User)',
      tokens: 'Tokens & Cache Hit',
      successRate: 'Success Rate',
      errors: 'Error Breakdown',
      latency: 'Avg TTFT / Latency',
      actions: 'Actions'
    },
    archiveReasons: {
      none: 'Uncategorized',
      banned_403: 'Banned / 403',
      auth_invalid: 'Auth Invalid / 401',
      degraded: 'Degraded',
      expired: 'Expired',
      manual: 'Manual Retirement',
      other: 'Other'
    },
    archiveDistribution: 'Historical Archive Reasons',
    empty: {
      active: 'No active accounts match the current filters',
      archived: 'No archived historical accounts yet (deleted accounts automatically preserve history and group snapshots)',
      all: 'No account lifecycle records available'
    },
    detail: {
      title: 'Account Lifecycle Dossier',
      lifetimeStrip: 'All-Time Totals',
      selectedRangeSummary: 'Selected Range',
      milestones: {
        registered: 'Registered',
        created: 'Onboarded',
        firstUsed: 'First Traffic',
        lastUsed: 'Last Used',
        expires: 'Expires',
        archived: 'Archived',
        unset: 'Not set'
      },
      cards: {
        standardCost: 'Standard Cost',
        accountCost: 'Account Cost',
        userCost: 'User Billed',
        roiMultiple: 'ROI Multiple (Std ÷ Cost)',
        roiHint: 'Cost {cost} {currency}',
        totalTokens: 'Token Breakdown',
        inputTokens: 'Input',
        outputTokens: 'Output',
        cacheRead: 'Cache Read',
        cacheCreate: 'Cache Write',
        cacheHitRate: 'Cache Hit Rate',
        reliability: 'Reliability & Latency',
        effectiveRate: 'Effective Success (excl. 429)',
        totalRate: 'Total Success (incl. 429)',
        successRequests: 'Success Requests',
        avgTtft: 'Avg TTFT',
        avgDuration: 'Avg Duration',
        modelMismatch: 'Model Mismatch',
        errorBreakdown: 'Upstream Error Breakdown'
      },
      snapshot: {
        proxy: 'Proxy',
        groups: 'Group Snapshot',
        lastError: 'Last Error Message',
        noGroups: 'No groups'
      },
      trendTitle: 'Daily Output & Stability Trend',
      trendCostSeries: 'Standard Cost (USD)',
      trendRequestsSeries: 'Success Requests',
      trendErrorsSeries: 'Upstream Errors',
      noTrendData: 'No daily rollup data in this range',
      relatedTitle: 'Same-Email Service History ({email})',
      relatedHint: 'Click to inspect another service cycle for this email',
      eventsTitle: 'Lifecycle Event Timeline',
      eventsEmpty: 'No lifecycle events recorded yet (status, proxy/group, 401/403/429/503, and archive events are recorded automatically)',
      degradationSlotHint: 'Degradation/recovery event slot is reserved for native detection integration in Phase 3',
      profileSection: 'Post-Mortem & Asset Metadata',
      profileSaved: 'Lifecycle profile saved',
      profileSaveFailed: 'Failed to save lifecycle profile',
      fields: {
        archiveReason: 'Archive Reason',
        registeredAt: 'Registered Date',
        upgradeStatus: 'Upgrade / Plan Status',
        upgradeStatusPlaceholder: 'e.g. Plus renewing / Pro / Downgraded',
        sourceBatch: 'Source / Batch Tag',
        sourceBatchPlaceholder: 'e.g. 2026-12-BatchA / TR-Card',
        monthlyCost: 'Monthly / Acquisition Cost',
        monthlyCostPlaceholder: 'Used for ROI multiple, e.g. 20',
        accountEmail: 'Correlated Email',
        accountEmailPlaceholder: 'Auto-detected, editable',
        reviewNotes: 'Review Notes',
        reviewNotesPlaceholder: 'Record survival observations, anomalies, proxy or billing notes...'
      },
      eventTypes: {
        created: 'Created',
        updated: 'Updated',
        proxy_changed: 'Proxy Changed',
        groups_changed: 'Groups Changed',
        status_changed: 'Status Changed',
        schedulable_changed: 'Schedulable Changed',
        reauthorized: 'Reauthorized',
        oauth_401_recovered: '401 Recovered',
        oauth_401_failed: 'Auth Failed',
        error_403: '403 Error',
        rate_limited_429: '429 Rate Limit',
        overloaded_503: '503/529 Overload',
        temp_unschedulable: 'Temp Unschedulable',
        error_cleared: 'Error Cleared',
        expired: 'Expired',
        archived: 'Archived',
        profile_updated: 'Profile Updated',
        degradation_changed: 'Degradation Changed'
      }
    }
  }
}
