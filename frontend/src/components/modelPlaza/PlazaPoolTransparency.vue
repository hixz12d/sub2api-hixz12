<template>
  <section
    class="rounded-none bg-surface-tile text-ink"
    :aria-label="t('modelPlaza.poolTransparency.title')"
  >
    <!-- Mobile (<768px): one-line summary, tap to expand the per-account list -->
    <button
      type="button"
      class="flex w-full items-center justify-between gap-2 px-4 py-2.5 text-left transition-colors duration-150 hover:bg-surface-tile-2 md:hidden"
      :aria-expanded="expanded"
      :aria-controls="bodyId"
      :title="
        expanded
          ? t('modelPlaza.poolTransparency.collapse')
          : t('modelPlaza.poolTransparency.expand')
      "
      @click="expanded = !expanded"
    >
      <span class="flex min-w-0 items-center gap-2 text-xs">
        <Icon name="chart" size="xs" class="h-3.5 w-3.5 shrink-0 text-ink-3" aria-hidden="true" />
        <span class="shrink-0 font-medium text-ink-2">
          {{ t('modelPlaza.poolTransparency.title') }}
        </span>
        <span class="min-w-0 truncate tabular-nums text-ink-3">
          <span>{{ t('modelPlaza.poolTransparency.fiveHourShort') }} </span>
          <span class="font-semibold" :class="pctToneClass(data.five_hour_remaining_pct)">
            {{ pctText(data.five_hour_remaining_pct) }}
          </span>
          <span aria-hidden="true"> · </span>
          <span>{{ t('modelPlaza.poolTransparency.weeklyShort') }} </span>
          <span class="font-semibold" :class="pctToneClass(data.weekly_remaining_pct)">
            {{ pctText(data.weekly_remaining_pct) }}
          </span>
          <span aria-hidden="true"> · </span>
          <span class="text-ink-2">
            {{
              t('modelPlaza.poolTransparency.availableShort', {
                available: data.available_accounts,
                total: data.total_accounts
              })
            }}
          </span>
        </span>
      </span>
      <Icon
        name="chevronDown"
        size="xs"
        class="h-3.5 w-3.5 shrink-0 text-ink-3 transition-transform duration-150"
        :class="{ 'rotate-180': expanded }"
        aria-hidden="true"
      />
    </button>

    <!-- Body: always visible on md+, toggled on mobile -->
    <div
      :id="bodyId"
      :class="expanded ? 'block border-t border-rule md:border-t-0' : 'hidden md:block'"
    >
      <!-- Group summary -->
      <div
        class="flex flex-col gap-2 px-4 py-3 md:flex-row md:flex-wrap md:items-center md:justify-between md:gap-x-5 md:px-5"
      >
        <div class="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1.5 text-xs md:gap-x-5">
          <span class="hidden items-center gap-1.5 text-[13px] font-semibold text-ink md:inline-flex">
            <Icon name="chart" size="xs" class="h-3.5 w-3.5 shrink-0 text-ink-3" aria-hidden="true" />
            <span>{{ t('modelPlaza.poolTransparency.title') }}</span>
          </span>

          <span class="inline-flex items-center gap-1.5 whitespace-nowrap">
            <span class="text-ink-3">{{ t('modelPlaza.poolTransparency.fiveHour') }}</span>
            <span
              class="font-semibold tabular-nums"
              :class="pctToneClass(data.five_hour_remaining_pct)"
            >
              {{ pctText(data.five_hour_remaining_pct) }}
            </span>
          </span>

          <span class="inline-flex items-center gap-1.5 whitespace-nowrap">
            <span class="text-ink-3">{{ t('modelPlaza.poolTransparency.weekly') }}</span>
            <span
              class="font-semibold tabular-nums"
              :class="pctToneClass(data.weekly_remaining_pct)"
            >
              {{ pctText(data.weekly_remaining_pct) }}
            </span>
          </span>

          <span class="whitespace-nowrap font-medium tabular-nums text-ink-2">
            {{
              t('modelPlaza.poolTransparency.available', {
                available: data.available_accounts,
                total: data.total_accounts
              })
            }}
          </span>

          <span
            v-if="nextRecoverText"
            class="inline-flex items-center gap-1 whitespace-nowrap tabular-nums text-ink-2"
          >
            <Icon name="clock" size="xs" class="h-3.5 w-3.5 shrink-0 text-warn" aria-hidden="true" />
            <span>{{ t('modelPlaza.poolTransparency.nextRecover', { time: nextRecoverText }) }}</span>
          </span>
        </div>

        <span class="whitespace-nowrap text-xs tabular-nums text-ink-3">
          {{ updatedLabel }}
        </span>
      </div>

      <!-- Per-account anonymous quota bars -->
      <div class="border-t border-rule px-4 py-3 md:px-5">
        <ul
          class="grid grid-cols-1 gap-2 md:grid-cols-2"
          :aria-label="t('modelPlaza.poolTransparency.accountsLabel')"
        >
          <li
            v-for="row in rows"
            :key="row.index"
            class="bg-surface px-3 py-2.5"
            :class="{ 'opacity-60': row.status === 'unavailable' }"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="shrink-0 text-xs font-semibold tabular-nums text-ink">
                {{ t('modelPlaza.poolTransparency.accountIndex', { index: row.index }) }}
              </span>
              <span
                class="min-w-0 truncate px-1.5 py-0.5 text-[11px] font-medium tabular-nums"
                :class="statusChipClass(row.status)"
                :title="row.statusText"
              >
                {{ row.statusText }}
              </span>
            </div>

            <div
              class="mt-2 grid grid-cols-[auto_minmax(0,1fr)_auto_auto] items-center gap-x-2 gap-y-1.5 text-[11px]"
            >
              <template v-for="win in row.windows" :key="win.key">
                <span class="whitespace-nowrap text-ink-3">{{ win.label }}</span>
                <div
                  class="h-1.5 w-full overflow-hidden bg-surface-tile-2"
                  role="progressbar"
                  :aria-label="win.ariaLabel"
                  aria-valuemin="0"
                  aria-valuemax="100"
                  :aria-valuenow="win.pct ?? undefined"
                  :aria-valuetext="win.pct == null ? t('modelPlaza.poolTransparency.status.noData') : undefined"
                >
                  <div
                    v-if="win.pct != null"
                    class="h-full"
                    :class="pctBarClass(win.pct)"
                    :style="{ width: `${win.pct}%` }"
                  />
                </div>
                <span
                  class="min-w-[2.25rem] text-right font-semibold tabular-nums"
                  :class="pctToneClass(win.pct)"
                >
                  {{ pctText(win.pct) }}
                </span>
                <span class="whitespace-nowrap tabular-nums text-ink-3">{{ win.resetText }}</span>
              </template>
            </div>
          </li>
        </ul>

        <p class="mt-3 text-[11px] leading-relaxed text-ink-3">
          {{ t('modelPlaza.poolTransparency.note') }}
        </p>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import {
  PLAZA_EMPTY_TEXT,
  formatRelativeUpdatedAt,
  plazaToneTextClass,
  type PlazaMetricTone
} from '@/utils/plazaFormat'
import type {
  PlazaPoolAccountSlot,
  PlazaPoolAccountStatus,
  PlazaPoolTransparency
} from '@/api/modelPlaza'

interface Props {
  data: PlazaPoolTransparency
}

interface WindowRow {
  key: 'five_hour' | 'weekly'
  label: string
  ariaLabel: string
  pct: number | null
  resetText: string
}

interface AccountRow {
  index: number
  status: PlazaPoolAccountStatus
  statusText: string
  windows: WindowRow[]
}

const props = defineProps<Props>()

const { t } = useI18n()

const bodyId = useId()
/** Mobile only: per-account list collapsed by default; md+ always shows it via `md:block`. */
const expanded = ref(false)

// Re-render every minute so "today / tomorrow" and "x minutes ago" stay current.
const nowMs = ref(Date.now())
let tickTimer: ReturnType<typeof setInterval> | null = null
onMounted(() => {
  tickTimer = setInterval(() => {
    nowMs.value = Date.now()
  }, 60_000)
})
onBeforeUnmount(() => {
  if (tickTimer) clearInterval(tickTimer)
  tickTimer = null
})

function normalizePct(pct: number | null | undefined): number | null {
  if (pct == null || !Number.isFinite(pct)) return null
  return Math.max(0, Math.min(100, Math.round(pct)))
}

function pctText(pct: number | null | undefined): string {
  const value = normalizePct(pct)
  return value == null ? PLAZA_EMPTY_TEXT : `${value}%`
}

/** Remaining quota tone: >=50% ok, 20%~<50% warn, <20% bad, missing muted. */
function pctTone(pct: number | null | undefined): PlazaMetricTone {
  const value = normalizePct(pct)
  if (value == null) return 'muted'
  if (value >= 50) return 'ok'
  if (value >= 20) return 'warn'
  return 'bad'
}

function pctToneClass(pct: number | null | undefined): string {
  return plazaToneTextClass(pctTone(pct))
}

function pctBarClass(pct: number | null | undefined): string {
  switch (pctTone(pct)) {
    case 'ok':
      return 'bg-ok'
    case 'warn':
      return 'bg-warn'
    case 'bad':
      return 'bg-bad'
    default:
      return 'bg-ink-3'
  }
}

function statusChipClass(status: PlazaPoolAccountStatus): string {
  switch (status) {
    case 'available':
      return 'bg-ok/15 text-ok'
    case 'cooling':
      return 'bg-warn/15 text-warn'
    case 'unavailable':
      return 'bg-bad/10 text-bad'
    case 'no_data':
    default:
      return 'bg-surface-tile-2 text-ink-3'
  }
}

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

function startOfLocalDay(ms: number): number {
  const d = new Date(ms)
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

/** Local-timezone short time: "今天 17:30" / "明天 09:00" / "12-09 08:00". */
function formatShortTime(iso: string | null | undefined): string {
  if (!iso) return ''
  const ms = Date.parse(iso)
  if (!Number.isFinite(ms)) return ''
  const d = new Date(ms)
  const clock = `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
  const dayDiff = Math.round((startOfLocalDay(ms) - startOfLocalDay(nowMs.value)) / 86_400_000)
  if (dayDiff === 0) return t('modelPlaza.poolTransparency.todayAt', { time: clock })
  if (dayDiff === 1) return t('modelPlaza.poolTransparency.tomorrowAt', { time: clock })
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${clock}`
}

function statusText(slot: PlazaPoolAccountSlot): string {
  switch (slot.status) {
    case 'available':
      return t('modelPlaza.poolTransparency.status.available')
    case 'cooling': {
      const time = formatShortTime(slot.recover_at)
      return time
        ? t('modelPlaza.poolTransparency.status.coolingUntil', { time })
        : t('modelPlaza.poolTransparency.status.cooling')
    }
    case 'unavailable':
      return t('modelPlaza.poolTransparency.status.unavailable')
    case 'no_data':
    default:
      return t('modelPlaza.poolTransparency.status.noData')
  }
}

function buildWindow(
  key: WindowRow['key'],
  label: string,
  ariaName: string,
  index: number,
  pct: number | undefined,
  resetAt: string | undefined
): WindowRow {
  const value = normalizePct(pct)
  const reset = value == null ? '' : formatShortTime(resetAt)
  return {
    key,
    label,
    ariaLabel: `${t('modelPlaza.poolTransparency.accountIndex', { index })} · ${ariaName}`,
    pct: value,
    resetText: reset ? t('modelPlaza.poolTransparency.resetAt', { time: reset }) : ''
  }
}

const rows = computed<AccountRow[]>(() =>
  (props.data.accounts ?? []).map((slot) => ({
    index: slot.index,
    status: slot.status,
    statusText: statusText(slot),
    windows: [
      buildWindow(
        'five_hour',
        t('modelPlaza.poolTransparency.fiveHourShort'),
        t('modelPlaza.poolTransparency.fiveHour'),
        slot.index,
        slot.five_hour_remaining_pct,
        slot.five_hour_reset_at
      ),
      buildWindow(
        'weekly',
        t('modelPlaza.poolTransparency.weeklyShort'),
        t('modelPlaza.poolTransparency.weekly'),
        slot.index,
        slot.weekly_remaining_pct,
        slot.weekly_reset_at
      )
    ]
  }))
)

const nextRecoverText = computed(() => formatShortTime(props.data.next_recover_at))

const updatedLabel = computed(() => {
  const rel = formatRelativeUpdatedAt(props.data.updated_at, t, nowMs.value)
  if (!rel) return t('modelPlaza.poolTransparency.noSample')
  return t('modelPlaza.poolTransparency.updatedAt', { time: rel })
})
</script>
