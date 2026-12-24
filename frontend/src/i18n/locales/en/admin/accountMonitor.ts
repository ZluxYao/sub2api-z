export default {
  accountMonitor: {
    title: 'Account Manager',
    description: 'Built-in custom account management panel with OAuth/SIWC auth, protection guardrails, IQ probing, quota stats, auto dispatch, and 503 stats',
    dispatchModes: {
      off: 'Off (Manual Only)',
      shadow: 'Shadow Mode (Probe & Dry-Run Only)',
      active: 'Auto Dispatch Active'
    },
    statuses: {
      normal: 'Normal',
      mild_degraded: 'Mild Degraded',
      degraded: 'Degraded',
      unknown: 'Unknown'
    },
    roundResults: {
      normal: 'Normal',
      wobble: 'Wobble',
      degraded: 'Degraded',
      error: 'Error',
      skipped: 'Skipped'
    },
    matchModes: {
      contains: 'Contains Text',
      number: 'Standalone Number',
      exact: 'Exact Match',
      regex: 'Regex'
    },
    roles: {
      judge: 'Judge (Marks Degraded)',
      observe: 'Observe Only (Wobble)'
    },
    policySources: {
      account: 'Account Override',
      status: 'Status Policy',
      default: 'Default Policy',
      disabled: 'Disabled',
      none: 'Unassigned'
    },
    tabs: {
      oauth: 'OAuth Primary',
      apikey: 'API Key (Monitor Only)',
      all: 'All Accounts'
    },
    filters: {
      all: 'All Statuses',
      unbound: 'Unbound Healthy Groups',
      upgradeReady: 'Upgrade Ready',
      expiringSoon: 'Expiring Soon',
      stopped: 'Stopped by Code',
      allRegions: 'All Regions',
      searchPlaceholder: 'Search account name, ID, proxy, or region...'
    },
    actions: {
      refresh: 'Refresh',
      settings: 'Monitor & Dispatch Settings',
      probeNow: 'Probe Now',
      probing: 'Probing...',
      accountSettings: 'Settings',
      resume: 'Resume',
      batchProbe: 'Batch Probe ({count})',
      batchSetHealthy: 'Set Healthy Groups',
      useCurrentAsHealthy: 'Use Current Groups as Healthy',
      saveAndFinish: 'Save & Finish',
      cancel: 'Cancel',
      exportJson: 'Export JSON',
      importJson: 'Import JSON',
      addQuestion: 'Add Question',
      addPolicy: 'Add Policy',
      unbindAndDelete: 'Unbind & Delete',
      importLegacyPlugin: 'Import Legacy Plugin'
    },
    summary: {
      normal: 'Normal',
      mildDegraded: 'Mild Degraded',
      degraded: 'Degraded',
      unknown: 'Unknown',
      healthyBound: 'Healthy Groups Bound',
      boundSplit: 'Bound {bound} · Unbound {unbound}',
      paidNormalRate: 'Paid Normal Rate',
      paidSplit: 'Normal {normal} / {total}',
      regionPanelTitle: 'Normal & Upgrade Survival Rate by Region'
    },
    columns: {
      account: 'Account / Plan / Region',
      status: 'Status / Streak',
      groups: 'Healthy / Current Groups',
      policy: 'Effective Policy',
      bars: 'IQ History (Click to Inspect)',
      actions: 'Actions'
    },
    labels: {
      healthyGroups: 'Healthy',
      currentGroups: 'Current',
      unboundHint: 'Unbound (Probe only, no auto move)',
      apiKeyNoMove: 'API Key · No Group Move (IQ Monitor Only)',
      mildGroupSlot: 'Mild Group',
      degradedGroupSlot: 'Degraded Group',
      notConfigured: 'Not set (mark only)',
      streakDays: 'Normal streak {days}d',
      cooldownUntil: 'Cooldown until {time}',
      stopBadge: 'Stopped by HTTP {code}',
      noRunsYet: 'No runs yet',
      usedBy: 'Used by: {names}',
      selectedCount: '{count} selected',
      emptyAccounts: 'No accounts match the current filter'
    },
    rulesCard: {
      title: '3 Fixed Group Dispatch Rules (Zero Black-Box)',
      ruleNormal: 'Normal: Remove [Mild, Degraded] → Restore account Healthy Groups',
      ruleMild: 'Mild Degraded: Remove [Healthy, Degraded] → Move to Mild Group (mark only if unset)',
      ruleDegraded: 'Degraded: Remove [Healthy, Mild] → Move to Degraded Group',
      ruleSafety: 'Safety: Unbound accounts and API Key accounts are never moved; unrelated groups are preserved untouched.'
    },
    settingsModal: {
      title: 'Monitor & Auto-Dispatch Settings',
      tabs: {
        dispatch: 'Dispatch & Groups',
        questions: 'Question Bank',
        policies: 'Policies',
        logs: 'Dispatch Logs'
      },
      fields: {
        dispatchMode: 'Dispatch Mode',
        mildGroup: 'Global Mild Degraded Group (Optional)',
        degradedGroup: 'Global Degraded Group',
        defaultPolicy: 'Global Default Policy',
        normalPolicy: 'Normal Status Policy (Optional)',
        mildPolicy: 'Mild Review Policy (Optional)',
        degradedPolicy: 'Degraded Cooldown Policy (Optional)',
        degradeRounds: 'Fail Rounds to Degrade',
        recoverRounds: 'Pass Rounds to Recover',
        mildReviewInterval: 'Mild Review Interval (min)',
        degradedCooldown: 'Degraded Cooldown (hours)',
        upgradeDays: 'Upgrade Streak Days',
        expiryDays: 'Expiring Soon Days',
        minNormalReserve: 'Min Normal Reserve (Circuit Breaker)',
        maxConcurrent: 'Max Concurrent Probes',
        obs503Enabled: 'Enable 503 Observation to Mild',
        obs503Window: '503 Window (min)',
        obs503Threshold: '503 Threshold (count)',
        obs503CountRetry: 'Count Consecutive Review 503 from 2nd Round',
        stopCodes: 'Stop Scheduling on HTTP Codes (comma-separated, e.g. 401,403)'
      },
      questionForm: {
        name: 'Question Name',
        prompt: 'Prompt',
        expectedAnswer: 'Expected Answer',
        matchMode: 'Match Mode',
        role: 'On Mismatch',
        enabled: 'Enable Question'
      },
      policyForm: {
        name: 'Policy Name',
        model: 'Model',
        reasoningEffort: 'Reasoning Effort',
        timeoutSeconds: 'Timeout (sec)',
        scheduleEnabled: 'Enable Schedule',
        intervalMinutes: 'Interval (min)',
        jitterPercent: 'Jitter (%)',
        questions: 'Questions'
      },
      importTitle: 'Import Questions JSON',
      importPlaceholder: 'Paste JSON array of questions...',
      importReplace: 'Replace all existing questions (unbinds old references)',
      importConfirm: 'Import',
      deleteConflictTitle: 'Item Is In Use',
      deleteConflictHint: 'Currently referenced by: {names}. You can cancel or unbind & delete.',
      noLogs: 'No dispatch or shadow dry-run logs yet'
    },
    accountModal: {
      title: 'Account Monitor & Healthy Groups',
      healthyGroups: 'Healthy Groups (Multi-select)',
      healthyGroupsHint: 'Account returns to these groups when normal. Leave empty to monitor without moving groups.',
      apiKeyReadonlyHint: 'API Key accounts never move groups and only run intelligence monitoring.',
      policyOverride: 'Probe Policy',
      followDefault: 'Follow Status / Default Policy',
      disableSchedule: 'Disable scheduled probes for this account',
      autoDispatch: 'Participate in auto group dispatch',
      manualStatus: 'Monitor Status',
      region: 'Billing Region',
      regionPlaceholder: 'e.g. US / TR / PH',
      renewalOff: 'Mark as Cancel Renewal'
    },
    batchModal: {
      title: 'Batch Set Healthy Groups ({count} selected)',
      hint: 'Applies to OAuth primary accounts only; API Key accounts are skipped automatically.',
      clearHint: 'Leave all unchecked to clear healthy groups (probe only, no auto move).'
    },
    runModal: {
      title: 'Probe Details & Upstream Preview',
      answer: 'Model Answer',
      expected: 'Match Rule',
      preview: 'Sanitized Upstream Preview',
      copy: 'Copy Details',
      copied: 'Copied'
    },
    messages: {
      saved: 'Settings saved',
      probeDone: 'Probe completed: {result}',
      batchProbeDone: 'Batch probe completed ({count} accounts)',
      batchHealthyDone: 'Updated {updated} accounts (skipped {skipped})',
      resumed: 'Stop cleared and scheduling resumed',
      imported: 'Imported {count} questions',
      exported: 'Questions JSON copied to clipboard',
      deleted: 'Deleted',
      legacyImportDone: 'Imported: {states} account states, {runs} probe runs, {questions} questions, {policies} policies, {events} lifecycle events'
    },
    legacyImport: {
      title: 'Import from Legacy Plugin (local.account-monitor)',
      safetyNotice: 'Read-only & idempotent: never modifies or deletes legacy plugin data, never auto-enables active dispatch, and skips already imported entries.',
      notFound: 'No local.account-monitor plugin installation or KV history was found in the current database/Redis.',
      detectedVersion: 'Detected legacy plugin v{version} (state: {state})',
      statQuestions: 'Questions',
      statPolicies: 'Policies',
      statRegions: 'Regions / Renewal',
      statStates: 'States / Stops',
      statRuns: 'Probe Runs',
      statLogs: 'Dispatch Logs',
      detectedGroups: 'Detected legacy channel groups: Normal {healthy} · Mild {mild} · Degraded {degraded}',
      optionsTitle: 'Select data to import',
      optConfig: 'Global config (mild/degraded slots, 503 thresholds, stop codes, thresholds — keeps current dispatch mode)',
      optQuestions: 'Question bank (deduplicated by name/prompt)',
      optPolicies: 'Probe policies (deduplicated by name)',
      optAccountStates: 'Account statuses, regions, renewal-off flags, stops & timelines (also backfills lifecycle events)',
      optHealthyGroups: 'Initialize unbound OAuth healthy groups from legacy Normal channel groups',
      optHistory: 'Historical IQ probe runs (populates color bars, deduplicated by timestamp)',
      optLogs: 'Historical dispatch event logs',
      startImport: 'Start Import',
      importing: 'Importing...'
    }
  }
}
