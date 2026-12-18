import { apiClient } from './client'

export interface MessageRecipient {
  id: number
  email: string
  username: string
}

export interface MessageThread {
  id: number
  title: string
  user?: MessageRecipient
  last_message_id: number
  updated_at: string
  unread: number
}

export interface ThreadMessage {
  id: number
  from_admin: boolean
  body: string
  created_at: string
  read_at: string | null
}

export interface MessageUnread {
  count: number
  latest_id: number
  thread_id: number
}

interface Page<T> {
  items: T[]
  has_more: boolean
}

interface MessageSent {
  id: number
  thread_id: number
}

export const TITLE_LIMIT = 100
export const BODY_LIMIT = 4000
export const MESSAGE_PAGE_SIZE = 30

// Bind every request (including automatic retries) to the original account.
// The server checks expected_user_id against the authenticated subject.
export function createMessageAPI(actorId: number, admin: boolean, signal: AbortSignal) {
  const base = admin ? '/admin/user-messages' : '/user-messages'
  const config = (params = {}) => ({ signal, params: { expected_user_id: actorId, ...params } })
  return {
    async unread() {
      return (await apiClient.get<MessageUnread>(base + '/unread', config())).data
    },
    async list(userId?: number, before?: number) {
      return (await apiClient.get<Page<MessageThread>>(base, config({ user_id: userId, before }))).data
    },
    async detail(threadId: number, before?: number) {
      return (await apiClient.get<Page<ThreadMessage> & { thread: MessageThread }>(
        base + '/' + threadId, config({ before })
      )).data
    },
    async create(userId: number, title: string, body: string, requestId: string) {
      return (await apiClient.post<MessageSent>(base, {
        user_id: userId, title, body, request_id: requestId
      }, config())).data
    },
    async reply(threadId: number, body: string, requestId: string) {
      return (await apiClient.post<MessageSent>(base + '/' + threadId + '/reply', {
        body, request_id: requestId
      }, config())).data
    },
    async read(threadId: number, messageIds: number[]) {
      await apiClient.post(base + '/' + threadId + '/read', { message_ids: messageIds }, config())
    }
  }
}

// The host mounts a fresh dialog per opening. tick changes on a visible poll or tab return.
export interface MessageHost {
  api: ReturnType<typeof createMessageAPI> | null
  admin: boolean
  tick: number
  openKey: number
  opened: boolean
  recipient: MessageRecipient | null
  initialThreadId: number | null
  unread: MessageUnread
  pending: boolean
  open(recipient?: MessageRecipient, threadId?: number): void
  close(): void
  dismiss(): void
  refresh(): Promise<void>
}
