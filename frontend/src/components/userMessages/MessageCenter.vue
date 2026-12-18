<template>
  <BaseDialog
    :show="host.opened"
    :title="recipient ? t('userMessages.sendMessage') : t('userMessages.inbox')"
    :close-on-escape="!sending"
    :show-close-button="!sending"
    @close="host.close()"
  >
    <div ref="body" tabindex="-1" class="space-y-3 text-sm text-ink">
      <p v-if="recipient" class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
        <span class="text-ink-2">{{ t('userMessages.recipient') }}</span>
        <bdi v-if="recipient.username" class="font-semibold [overflow-wrap:anywhere]">{{ recipient.username }}</bdi>
        <bdi class="[overflow-wrap:anywhere]">{{ recipient.email }}</bdi>
      </p>

      <MessageComposer
        v-if="composing"
        v-model:title="subject"
        v-model:body="drafts[0]"
        new-topic
        :sending="sending"
        :failed="sendFailed"
        @send="send"
        @cancel="cancelTopic"
      />
      <template v-else-if="threadId">
        <button ref="back" type="button" class="btn btn-ghost -ml-3 px-3" :disabled="sending" @click="showList">
          <Icon name="arrowLeft" size="sm" /> {{ t('userMessages.back') }}
        </button>
        <MessageThread
          :key="threadId"
          ref="thread"
          :host="host"
          :thread-id="threadId"
          :mark-read="markRead"
        >
          <MessageComposer
            v-model:body="drafts[threadId ?? 0]"
            :sending="sending"
            :failed="sendFailed"
            @send="send"
          />
        </MessageThread>
      </template>
      <template v-else>
        <div v-if="recipient && loaded" class="flex flex-wrap items-center justify-between gap-2">
          <h4 class="font-semibold">{{ t('userMessages.history') }}</h4>
          <button type="button" class="btn btn-primary" @click="composing = true">
            <Icon name="plus" size="sm" /> {{ t('userMessages.newTopic') }}
          </button>
        </div>
        <div v-if="rows.length" ref="list" class="max-h-[60dvh] overflow-y-auto overscroll-contain">
          <ul class="divide-y divide-rule">
            <li v-for="row in rows" :key="row.id">
              <button
                type="button"
                :data-thread="row.id"
                class="flex w-full items-center gap-2 px-2 py-3 text-left hover:bg-surface-tile focus-visible:-outline-offset-2"
                @click="openThread(row.id)"
              >
                <span class="min-w-0 flex-1 space-y-1">
                  <span v-if="host.admin && !recipient && row.user" class="block text-[13px] text-ink-2 [overflow-wrap:anywhere]">
                    <bdi v-if="row.user.username" class="mr-2 font-medium text-ink">{{ row.user.username }}</bdi>
                    <bdi>{{ row.user.email }}</bdi>
                  </span>
                  <span class="block [overflow-wrap:anywhere]" :class="{ 'font-semibold': row.unread }" dir="auto">
                    {{ row.title }}
                  </span>
                  <span class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-ink-2">
                    <time :datetime="row.updated_at">{{ formatDateTimeToMinute(row.updated_at) }}</time>
                    <span v-if="row.unread" class="inline-flex items-center gap-1 font-semibold text-money-text">
                      <Icon name="mail" size="sm" /> {{ t('userMessages.unreadCount', { count: row.unread }) }}
                    </span>
                  </span>
                </span>
                <Icon name="chevronRight" size="sm" class="shrink-0 text-ink-3" />
              </button>
            </li>
          </ul>
          <button v-if="hasMore && !listFailed" type="button" class="btn btn-ghost w-full" :disabled="loading" @click="loadList(true)">
            {{ loading ? t('userMessages.loading') : t('userMessages.more') }}
          </button>
        </div>
        <div v-if="listFailed" role="alert" class="flex flex-wrap items-center justify-center gap-2 py-4">
          <span class="inline-flex items-center gap-1 text-bad">
            <Icon name="exclamationCircle" size="sm" /> {{ t('userMessages.failed') }}
          </span>
          <button type="button" class="btn btn-secondary" :disabled="loading" @click="loadList(listFailed === 'more')">
            {{ t('userMessages.retry') }}
          </button>
        </div>
        <p v-else-if="!rows.length" role="status" class="py-8 text-center text-ink-2">
          {{ loading ? t('userMessages.loading') : host.admin ? t('userMessages.emptyAdmin') : t('userMessages.empty') }}
        </p>
      </template>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MessageHost, MessageThread as Thread } from '@/api/userMessages'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import MessageComposer from './MessageComposer.vue'
import MessageThread from './MessageThread.vue'

const props = defineProps<{ host: MessageHost }>()
const { t } = useI18n()
const app = useAppStore()
const { api, openKey, recipient } = props.host
const threadId = ref(props.host.initialThreadId)
const thread = ref<InstanceType<typeof MessageThread>>()
const body = ref<HTMLElement>()
const list = ref<HTMLElement>()
const back = ref<HTMLButtonElement>()
const rows = ref<Thread[]>([])
const composing = ref(false)
const loaded = ref(false)
const loading = ref(false)
const hasMore = ref(false)
const listFailed = ref<'load' | 'more'>()
let disposed = false
let refreshQueued = false

function active() {
  return !disposed && props.host.opened && props.host.openKey === openKey && props.host.api === api
}

async function loadList(more = false) {
  if (!active() || !api || document.hidden || threadId.value || composing.value) return
  if (loading.value) {
    refreshQueued = true
    return
  }
  loading.value = true
  try {
    // A reply can move an old thread to the top. Refresh the whole displayed
    // range from the newest cursor so the next page can't skip a block of rows.
    const next = more ? [...rows.value] : []
    let page
    do {
      page = await api.list(recipient?.id, next[next.length - 1]?.last_message_id)
      if (!active() || threadId.value || composing.value || document.hidden) return
      next.push(...page.items)
    } while (page.has_more && page.items.length && next.length < rows.value.length)
    rows.value = next
    hasMore.value = page.has_more
    listFailed.value = undefined
    if (!loaded.value && recipient && !next.length) composing.value = true
    loaded.value = true
  } catch {
    if (active()) listFailed.value = more ? 'more' : 'load'
  } finally {
    if (active()) {
      loading.value = false
      if (refreshQueued) {
        refreshQueued = false
        void loadList()
      }
    }
  }
}

async function openThread(id: number) {
  composing.value = false
  threadId.value = id
  await nextTick()
  back.value?.focus()
}

async function showList() {
  const previous = threadId.value
  threadId.value = null
  void loadList()
  await nextTick()
  const target = list.value?.querySelector<HTMLButtonElement>(`[data-thread="${previous}"]`)
  if (active()) (target ?? body.value)?.focus()
}

async function cancelTopic() {
  if (!rows.value.length) return props.host.close()
  composing.value = false
  void loadList()
  await nextTick()
  body.value?.querySelector('button')?.focus()
}

async function markRead(id: number, ids: number[]) {
  if (!active() || !api) return
  await api.read(id, ids)
  if (props.host.api === api) void props.host.refresh()
  if (active() && !threadId.value) void loadList()
}

// The dialog lives for one opening on one account. Key 0 is the new topic.
const drafts = ref<Record<number, string>>({})
const subject = ref('')
const sending = ref(false)
const attempts = ref<Record<number, { title: string; body: string; uuid: string }>>({})
const sendFailed = computed(() => {
  const key = threadId.value ?? 0
  const request = attempts.value[key]
  return !sending.value && !!request && request.body === drafts.value[key] &&
    request.title === (key ? '' : subject.value)
})

function requestId() {
  if (crypto.randomUUID) return crypto.randomUUID()
  // Some embedded browsers expose getRandomValues but not randomUUID.
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 15) | 64
  bytes[8] = (bytes[8] & 63) | 128
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}

async function send() {
  if (!active() || !api || sending.value) return
  const id = threadId.value
  const key = id ?? 0
  const body = drafts.value[key]
  const title = id ? '' : subject.value
  if (!id && (!props.host.admin || !recipient)) return
  if (!sendFailed.value) attempts.value[key] = { title, body, uuid: requestId() }
  const { uuid } = attempts.value[key]
  sending.value = true
  try {
    const result = id
      ? await api.reply(id, body, uuid)
      : await api.create(recipient!.id, title, body, uuid)
    if (props.host.api === api) void props.host.refresh()
    if (!active()) return
    delete attempts.value[key]
    drafts.value[key] = ''
    app.showSuccess(t('userMessages.sent'))
    if (id) {
      thread.value?.refreshAfterSend()
    } else {
      subject.value = ''
      void openThread(result.thread_id)
    }
  } catch {
    // Keep the same request UUID for a retry, including after list navigation.
  } finally {
    if (active()) sending.value = false
  }
}

// BaseDialog owns Escape and initial focus. Keep Tab inside this dialog and
// restore the trigger when the entire dialog is unmounted by its host.
const trigger = document.activeElement as HTMLElement | null
let panel: HTMLElement | null = null
function keepFocus(event: KeyboardEvent) {
  if (event.key !== 'Tab' || !panel) return
  const controls = panel.querySelectorAll<HTMLElement>('button:enabled, input:enabled, textarea:enabled, [tabindex="0"]')
  const first = controls[0]
  const last = controls[controls.length - 1]
  if (event.shiftKey ? event.target === first : event.target === last) {
    event.preventDefault()
    const target = event.shiftKey ? last : first
    target.focus()
  }
}

onMounted(() => {
  panel = body.value?.closest<HTMLElement>('[role="dialog"]') ?? null
  panel?.addEventListener('keydown', keepFocus)
  void loadList()
})
watch(() => props.host.tick, () => { void loadList() })
onBeforeUnmount(() => {
  disposed = true
  panel?.removeEventListener('keydown', keepFocus)
  if (!props.host.opened && trigger?.isConnected) trigger.focus({ preventScroll: true })
})
</script>
