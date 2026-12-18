<template>
  <div class="space-y-3">
    <div v-if="details" class="space-y-1 [overflow-wrap:anywhere]">
      <h4 class="text-base font-semibold" dir="auto">{{ details.title }}</h4>
      <p v-if="host.admin && !host.recipient && details.user" class="flex flex-wrap gap-x-2 text-ink-2">
        <span>{{ t('userMessages.recipient') }}</span>
        <bdi v-if="details.user.username">{{ details.user.username }}</bdi>
        <bdi>{{ details.user.email }}</bdi>
      </p>
    </div>
    <p v-else-if="loading" role="status" class="py-8 text-center text-ink-2">{{ t('userMessages.loading') }}</p>
    <div v-if="failed" role="alert" class="flex flex-wrap items-center gap-2">
      <span class="inline-flex items-center gap-1 text-bad">
        <Icon name="exclamationCircle" size="sm" /> {{ t('userMessages.failed') }}
      </span>
      <button type="button" class="btn btn-secondary" :disabled="loading" @click="load(failed === 'older')">
        {{ t('userMessages.retry') }}
      </button>
    </div>
    <template v-if="details">
      <div
        ref="history"
        role="region"
        :aria-label="t('userMessages.history')"
        tabindex="0"
        class="relative max-h-[clamp(9rem,38dvh,24rem)] overflow-y-auto overscroll-contain [overflow-anchor:none]"
        @scroll.passive="onScroll"
      >
        <button v-if="hasMore" type="button" class="btn btn-ghost w-full" :disabled="loading" @click="load(true)">
          <Icon name="arrowUp" size="sm" />
          {{ loading ? t('userMessages.loading') : t('userMessages.older') }}
          <span v-if="olderUnread" class="text-money-text">{{ t('userMessages.unreadCount', { count: olderUnread }) }}</span>
        </button>
        <ol class="space-y-2">
          <li
            v-for="message in messages"
            :key="message.id"
            :data-message="message.id"
            :data-awaiting-receipt="host.admin && message.from_admin && !message.read_at ? message.id : undefined"
            class="rounded-xl px-3 py-2.5"
            :class="{ 'bg-surface-tile': message.from_admin === host.admin }"
          >
            <div class="mb-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px] text-ink-2">
              <strong class="font-semibold text-ink">
                {{ message.from_admin ? t('userMessages.admin') : host.admin ? t('userMessages.user') : t('userMessages.me') }}
              </strong>
              <time :datetime="message.created_at">{{ formatDateTimeToMinute(message.created_at) }}</time>
              <span
                v-if="host.admin && message.from_admin"
                class="inline-flex items-center gap-1"
                :class="{ 'text-ok': message.read_at }"
              >
                <Icon :name="message.read_at ? 'check' : 'mail'" size="sm" />
                {{ message.read_at ? t('userMessages.read') : t('userMessages.unread') }}
              </span>
            </div>
            <p
              :data-unread="isUnread(message) ? message.id : undefined"
              dir="auto"
              class="whitespace-pre-wrap text-[15px] leading-relaxed [overflow-wrap:anywhere]"
            >{{ message.body }}</p>
          </li>
        </ol>
      </div>
      <button v-if="newMessages" type="button" class="btn btn-secondary w-full" @click="jumpToLatest">
        <Icon name="arrowDown" size="sm" /> {{ t('userMessages.newMessages') }} · {{ t('userMessages.latest') }}
      </button>
      <div v-if="readFailed" role="alert" class="flex flex-wrap items-center gap-2">
        <span class="inline-flex items-center gap-1 text-bad">
          <Icon name="exclamationCircle" size="sm" /> {{ t('userMessages.readFailed') }}
        </span>
        <button type="button" class="btn btn-secondary" @click="observeUnread">{{ t('userMessages.retry') }}</button>
      </div>
      <slot />
    </template>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MESSAGE_PAGE_SIZE, type MessageHost, type MessageThread, type ThreadMessage } from '@/api/userMessages'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTimeToMinute } from '@/utils/format'

const props = defineProps<{
  host: MessageHost
  threadId: number
  markRead: (id: number, ids: number[]) => Promise<void>
}>()
const { t } = useI18n()
const { api, admin, openKey } = props.host
const details = ref<MessageThread>()
const messages = ref<ThreadMessage[]>([])
const hasMore = ref(false)
const olderUnread = ref(0)
const loading = ref(false)
const failed = ref<'older' | 'latest'>()
const newMessages = ref(false)
const history = ref<HTMLElement>()
let disposed = false
let refreshQueued = false
let followAfterSend = false

function active() {
  return !disposed && props.host.opened && props.host.api === api && props.host.openKey === openKey && !document.hidden
}

function atBottom() {
  const pane = history.value
  return !pane || pane.scrollHeight - pane.scrollTop - pane.clientHeight <= 8
}

function jumpToLatest() {
  if (history.value) history.value.scrollTop = history.value.scrollHeight
  newMessages.value = false
}

function onScroll() {
  if (atBottom()) newMessages.value = false
}

// Poll at most one extra page for outstanding receipts in the visible older history.
async function refreshReceipts(newestPageStart: number) {
  const pane = history.value
  if (!admin || !api || !pane) return
  const visible = Array.from(pane.querySelectorAll<HTMLElement>('[data-awaiting-receipt]'))
    .filter(row => row.offsetTop < pane.scrollTop + pane.clientHeight &&
      row.offsetTop + row.offsetHeight > pane.scrollTop)
    .map(row => Number(row.dataset.awaitingReceipt))
    .filter(id => id < newestPageStart)
  if (!visible.length) return
  const page = await api.detail(props.threadId, visible[visible.length - 1] + 1)
  if (!active()) return
  const receipts = new Map(page.items.map(item => [item.id, item.read_at]))
  for (const item of messages.value) {
    if (item.from_admin && !item.read_at) item.read_at = receipts.get(item.id) ?? null
  }
}

async function load(older = false) {
  if (!api || !active()) return
  if (loading.value) {
    refreshQueued = true
    return
  }
  loading.value = true
  try {
    const current = messages.value
    const lastId = current[current.length - 1]?.id
    const first = await api.detail(props.threadId, older ? current[0]?.id : undefined)
    if (!active()) return
    if (first.thread.id !== props.threadId || (props.host.recipient && first.thread.user?.id !== props.host.recipient.id)) {
      failed.value = 'latest'
      return
    }
    let page = first
    const incoming = [...first.items]
    // More than a page may have arrived since our last poll. Join at an
    // overlapping ID before publishing anything or advancing the cursor.
    while (!older && lastId && page.has_more && incoming[0]?.id > lastId) {
      page = await api.detail(props.threadId, incoming[0].id)
      if (!active()) return
      if (!page.items.length || page.items[page.items.length - 1].id >= incoming[0].id) {
        failed.value = 'latest'
        return
      }
      incoming.unshift(...page.items)
    }

    const pane = history.value
    const distanceFromEnd = pane ? pane.scrollHeight - pane.scrollTop : 0
    const arrived = !older && first.items.some(item => item.id > lastId)
    const follow = !lastId || (arrived && atBottom())
    const retained = incoming.length ? current.filter(item => item.id < incoming[0].id) : current
    messages.value = older ? [...incoming, ...current] : [...retained, ...incoming]
    if (older || !retained.length) hasMore.value = page.has_more
    details.value = first.thread
    if (older && first.thread.last_message_id > lastId) refreshQueued = true
    olderUnread.value = Math.max(0, first.thread.unread - messages.value.filter(isUnread).length)
    failed.value = undefined
    await nextTick()
    if (!active() || !history.value) return
    if (older) {
      history.value.scrollTop = history.value.scrollHeight - distanceFromEnd
      history.value.focus({ preventScroll: true })
    } else if (followAfterSend && !refreshQueued) {
      followAfterSend = false
      jumpToLatest()
    } else if (follow) {
      // Start at the first new message, even when it is taller than the pane.
      const unread = incoming.find(item => isUnread(item) && (!lastId || item.id > lastId))
      const target = unread ?? incoming[incoming.length - 1]
      const row = history.value.querySelector<HTMLElement>(`[data-message="${target?.id}"]`)
      if (row) history.value.scrollTop = row.offsetTop
    } else if (arrived) {
      newMessages.value = true
    }
    observeUnread()
    if (!older && retained.length && incoming.length) {
      // A failed receipt refresh should not hide a successfully loaded conversation.
      await refreshReceipts(incoming[0].id).catch(() => {})
    }
  } catch {
    if (active()) failed.value = older ? 'older' : 'latest'
  } finally {
    loading.value = false
    if (refreshQueued) {
      refreshQueued = false
      void load()
    }
  }
}

function refreshAfterSend() {
  followAfterSend = true
  void load()
}
defineExpose({ refreshAfterSend })

// Only observe the body, not its header. A visible timestamp alone isn't a read.
const acknowledged = ref(new Set<number>())
const readFailed = ref(false)
let observer: IntersectionObserver | undefined
let reading = false

function isUnread(message: ThreadMessage) {
  return message.from_admin !== admin && !message.read_at && !acknowledged.value.has(message.id)
}

function observeUnread() {
  observer?.disconnect()
  if (!active() || !history.value || reading) return
  readFailed.value = false
  observer = new IntersectionObserver((entries, source) => {
    if (source !== observer || reading || !active()) return
    const ids = entries
      .filter(entry => entry.isIntersecting && (entry.intersectionRatio >= 0.5 || entry.intersectionRect.height >= 48))
      .map(entry => Number((entry.target as HTMLElement).dataset.unread))
      .filter(id => id > 0 && !acknowledged.value.has(id))
    if (ids.length) void read([...new Set(ids)].slice(0, MESSAGE_PAGE_SIZE))
  }, { threshold: [0, 0.001, 0.002, 0.005, 0.01, 0.02, 0.05, 0.1, 0.25, 0.5] })
  for (const body of history.value.querySelectorAll('[data-unread]')) observer.observe(body)
}

async function read(ids: number[]) {
  reading = true
  observer?.disconnect()
  try {
    await props.markRead(props.threadId, ids)
    if (disposed) return
    for (const id of ids) acknowledged.value.add(id)
    await nextTick()
  } catch {
    if (!disposed) readFailed.value = true
  } finally {
    reading = false
    if (!readFailed.value) observeUnread()
  }
}

onMounted(() => { void load() })
watch(() => props.host.tick, () => { void load() })
onBeforeUnmount(() => {
  disposed = true
  observer?.disconnect()
})
</script>
