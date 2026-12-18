<template>
  <slot :busy="busy" />
  <MessageCenter v-if="messages.api && messages.opened" :key="messages.openKey" :host="messages" />
  <BaseDialog
    v-else-if="prompt"
    :show="true"
    width="narrow"
    :title="t('userMessages.inbox')"
    @close="prompt = false"
  >
    <p class="text-sm leading-relaxed text-ink" role="status">
      {{ t('userMessages.notice', { count: messages.unread.count }) }}
    </p>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="btn btn-secondary" @click="prompt = false">
          {{ t('userMessages.later') }}
        </button>
        <button type="button" class="btn btn-primary" @click="messages.open(undefined, messages.unread.thread_id)">
          {{ t('userMessages.view') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAnnouncementStore } from '@/stores/announcements'
import { useUserMessagesStore } from '@/stores/userMessages'
import MessageCenter from './MessageCenter.vue'

const { t } = useI18n()
const messages = useUserMessagesStore()
const announcements = useAnnouncementStore()
const prompt = ref(false)
const busy = computed(() => prompt.value || messages.opened)
const visible = ref(!document.hidden)
const visibilityChanged = () => { visible.value = !document.hidden }

// Keep late announcements queued while a user is reading or composing.
watch(busy, value => announcements.pausePopups(value), { flush: 'sync' })
watch([() => messages.api, () => messages.opened, () => messages.unread.count], ([api, opened, count], old) => {
  if (api !== old[0] || opened || !count) prompt.value = false
}, { flush: 'sync' })

watch(
  () => visible.value && messages.pending && !messages.opened &&
    !announcements.loading && !announcements.hasPopup,
  (ready, _, onCleanup) => {
    if (!ready) return
    // Wait for any existing dialog (including a reset card) and the exit transition.
    const show = () => {
      if (!messages.pending || messages.opened || document.hidden || announcements.hasPopup) return
      if (!prompt.value && document.querySelector('[role="dialog"], [aria-modal="true"]')) {
        observer.observe(document.body, { childList: true })
        return
      }
      prompt.value = true
      // Remember the batch when actually presented, even if the tab reloads.
      messages.dismiss()
    }
    const observer = new MutationObserver(show)
    const timer = setTimeout(show, 350)
    onCleanup(() => {
      clearTimeout(timer)
      observer.disconnect()
    })
  },
  { flush: 'post' }
)

onMounted(() => {
  document.addEventListener('visibilitychange', visibilityChanged)
  messages.start()
})
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', visibilityChanged)
  messages.stop()
  announcements.pausePopups(false)
})
</script>
