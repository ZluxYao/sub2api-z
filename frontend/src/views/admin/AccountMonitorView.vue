<template>
  <AppLayout>
    <div class="flex h-[calc(100vh-5.5rem)] min-h-[680px] flex-col overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-900">
      <iframe
        ref="frameRef"
        src="/account-monitor/"
        :title="t('admin.accountMonitor.title')"
        class="h-full w-full flex-1 border-0 bg-transparent"
        allow="fullscreen; clipboard-write"
        allowfullscreen
      />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'

const { t } = useI18n()
const frameRef = ref<HTMLIFrameElement | null>(null)
</script>
