import { defineStore } from 'pinia'
import { computed, ref, shallowRef, watch } from 'vue'
import {
  createMessageAPI,
  type MessageHost,
  type MessageRecipient,
  type MessageUnread
} from '@/api/userMessages'
import { useAuthStore } from './auth'

const POLL_MS = 45_000
const DISMISSED_KEY = 'user_messages_dismissed'
const emptyUnread = (): MessageUnread => ({ count: 0, latest_id: 0, thread_id: 0 })

interface Session {
  loginId: string
  actorId: number
  controller: AbortController
  request: Promise<void> | null
  refreshAgain: boolean
}

export const useUserMessagesStore = defineStore('userMessages', () => {
  const auth = useAuthStore()
  const api = shallowRef<MessageHost['api']>(null)
  const admin = ref(false)
  const tick = ref(0)
  const openKey = ref(0)
  const opened = ref(false)
  const recipient = ref<MessageRecipient | null>(null)
  const initialThreadId = ref<number | null>(null)
  const unread = ref(emptyUnread())
  const dismissed = ref(0)
  const pending = computed(() =>
    !admin.value && unread.value.count > 0 && unread.value.latest_id > dismissed.value
  )

  let session: Session | null = null
  let unwatch: (() => void) | null = null
  let pollTimer: ReturnType<typeof setInterval> | null = null

  function isActive(owner: Session | null): owner is Session {
    if (!owner || owner !== session) return false
    if (auth.isCurrentLogin()) return true
    reset()
    return false
  }

  // Only persist the login marker and highest dismissed message ID. Reading newer
  // messages can lower latest_id, which must not cause an older batch to reappear.
  function storedDismissal(loginId: string): number {
    const [login, id] = (localStorage.getItem(DISMISSED_KEY) ?? '').split(':')
    return login === loginId ? Number(id) || 0 : 0
  }

  function dismiss(): void {
    if (!isActive(session) || !pending.value) return
    dismissed.value = Math.max(unread.value.latest_id, storedDismissal(session.loginId))
    localStorage.setItem(DISMISSED_KEY, session.loginId + ':' + dismissed.value)
  }

  function open(target?: MessageRecipient, threadId?: number): void {
    if (!isActive(session)) return
    dismiss()
    recipient.value = admin.value && target
      ? { id: target.id, email: target.email, username: target.username }
      : null
    initialThreadId.value = threadId ?? null
    openKey.value++
    opened.value = true
    void refresh()
  }

  function close(): void {
    opened.value = false
    recipient.value = null
    initialThreadId.value = null
  }

  async function fetchUnread(owner: Session, client: NonNullable<MessageHost['api']>): Promise<void> {
    do {
      owner.refreshAgain = false
      // Keep the last known count on a transient failure. The next visible poll retries.
      const summary = await client.unread().catch(() => null)
      if (!isActive(owner)) return
      if (summary && !owner.refreshAgain) unread.value = summary
    } while (owner.refreshAgain && !document.hidden)
    owner.request = null
  }

  async function refresh(): Promise<void> {
    const owner = session
    if (!isActive(owner) || !api.value || document.hidden) return
    // A read or send can finish while the prior summary is in flight. Coalesce
    // those updates into one trailing request without a second concurrent poll.
    if (owner.request) {
      owner.refreshAgain = true
      return owner.request
    }
    owner.request = fetchUnread(owner, api.value)
    return owner.request
  }

  function poll(): void {
    if (document.hidden || !session) return
    void refresh()
    if (opened.value) tick.value++
  }

  function stopPolling(): void {
    if (pollTimer !== null) clearInterval(pollTimer)
    pollTimer = null
  }

  function onVisibilityChange(): void {
    stopPolling()
    if (!session || document.hidden) return
    pollTimer = setInterval(poll, POLL_MS)
    poll()
  }

  function reset(): void {
    stopPolling()
    session?.controller.abort()
    session = null
    api.value = null
    close()
    unread.value = emptyUnread()
    dismissed.value = 0
    admin.value = false
  }

  function syncSession(): void {
    if (!auth.user || !auth.loginId || !auth.isCurrentLogin()) {
      reset()
      return
    }
    if (
      session?.loginId === auth.loginId &&
      session.actorId === auth.user.id &&
      admin.value === auth.isAdmin
    ) return

    reset()
    const controller = new AbortController()
    session = {
      loginId: auth.loginId,
      actorId: auth.user.id,
      controller,
      request: null,
      refreshAgain: false
    }
    admin.value = auth.isAdmin
    api.value = createMessageAPI(session.actorId, admin.value, controller.signal)
    dismissed.value = storedDismissal(session.loginId)
    onVisibilityChange()
  }

  function onStorage(event: StorageEvent): void {
    if (event.key === DISMISSED_KEY && session) {
      dismissed.value = Math.max(dismissed.value, storedDismissal(session.loginId))
    } else if (!event.key || event.key.startsWith('auth_')) {
      syncSession()
    }
  }

  function start(): void {
    if (unwatch) return
    window.addEventListener('storage', onStorage)
    document.addEventListener('visibilitychange', onVisibilityChange)
    unwatch = watch(
      [() => auth.loginId, () => auth.isAuthenticated, () => auth.user?.id, () => auth.user?.role],
      syncSession,
      { immediate: true, flush: 'sync' }
    )
  }

  function stop(): void {
    unwatch?.()
    unwatch = null
    window.removeEventListener('storage', onStorage)
    document.removeEventListener('visibilitychange', onVisibilityChange)
    reset()
  }

  return {
    api, admin, tick, openKey, opened, recipient, initialThreadId, unread, pending,
    open, close, dismiss, refresh, start, stop
  }
})
