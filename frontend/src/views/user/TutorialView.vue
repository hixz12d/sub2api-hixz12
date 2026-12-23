<template>
  <AppLayout>
    <div class="mx-auto flex max-w-[1000px] flex-col gap-12">
      <header class="flex flex-col gap-2">
        <h1 class="text-[40px] font-light leading-tight text-ink md:text-[54px]">{{ t('tutorial.title') }}</h1>
        <p class="text-ink-2">{{ t('tutorial.intro') }}</p>
      </header>

      <section class="flex flex-col gap-2">
        <div class="text-[13px] text-ink-3">{{ t('tutorial.chooseApp') }}</div>
        <div class="flex flex-wrap gap-2 pb-3">
          <button
            v-for="item in APPS"
            :key="item.id"
            type="button"
            class="min-h-11 px-6"
            :class="item.id === app ? 'bg-money text-money-ink' : 'bg-surface-tile text-ink hover:bg-surface-tile-2'"
            :aria-pressed="item.id === app"
            @click="app = item.id"
          >
            {{ item.id === 'ccswitch' ? t('tutorial.recommended', { name: item.name }) : item.name }}
          </button>
        </div>
        <template v-if="lines.length > 1">
          <div class="text-[13px] text-ink-3">{{ t('tutorial.chooseLine') }}</div>
          <div class="grid gap-2 sm:grid-cols-2">
            <button
              v-for="(line, index) in lines"
              :key="line.url"
              type="button"
              class="px-5 py-[18px] text-left"
              :class="index === lineIndex ? 'bg-money text-money-ink' : 'bg-surface-tile text-ink hover:bg-surface-tile-2'"
              :aria-pressed="index === lineIndex"
              @click="lineIndex = index"
            >
              <span class="block text-[17px] font-semibold">{{ line.name }}</span>
              <span class="block text-[13px]">{{ line.hint }}</span>
              <span class="block break-all pt-2 font-mono text-sm">{{ line.url }}</span>
            </button>
          </div>
        </template>
        <div v-if="!isMagpie" class="pt-3 text-[13px] text-ink-3">{{ t('tutorial.chooseTool') }}</div>
        <div v-if="!isMagpie" class="flex flex-wrap gap-2">
          <button
            v-for="item in TOOLS"
            :key="item.id"
            type="button"
            class="min-h-11 px-6"
            :class="item.id === tool.id ? 'bg-money text-money-ink' : 'bg-surface-tile text-ink hover:bg-surface-tile-2'"
            :aria-pressed="item.id === tool.id"
            @click="toolId = item.id"
          >
            {{ item.name }}
          </button>
        </div>
      </section>

      <template v-if="isMagpie">
        <section class="flex flex-col gap-3">
          <h2 class="text-[26px] font-light text-ink md:text-[30px]">1　{{ t('tutorial.magpie.installTitle') }}</h2>
          <p class="text-ink-2">{{ t('tutorial.magpie.installText') }}</p>
          <div>
            <a class="btn btn-secondary" :href="MAGPIE_DOWNLOAD_URL" target="_blank" rel="noopener noreferrer">
              {{ t('tutorial.magpie.download') }}
            </a>
          </div>
        </section>

        <section class="flex flex-col gap-3">
          <h2 class="text-[26px] font-light text-ink md:text-[30px]">2　{{ t('tutorial.key.title') }}</h2>
          <p class="text-ink-2">{{ t('tutorial.magpie.keyText') }}</p>
          <div>
            <router-link class="btn btn-secondary" to="/keys">{{ t('tutorial.key.create') }}</router-link>
          </div>
        </section>

        <section class="flex flex-col gap-3">
          <h2 class="text-[26px] font-light text-ink md:text-[30px]">3　{{ t('tutorial.import.title') }}</h2>
          <p v-if="loading" class="text-ink-3">{{ t('common.loading') }}</p>
          <div v-else-if="loadFailed" class="flex flex-wrap items-center gap-3">
            <span class="text-bad">{{ t('tutorial.import.loadFailed') }}</span>
            <button type="button" class="btn btn-secondary" @click="load">{{ t('tutorial.import.retry') }}</button>
          </div>
          <div v-else-if="!magpieKey" class="flex flex-wrap items-center gap-3 bg-surface-tile px-5 py-4">
            <span class="text-ink-2">{{ t('tutorial.magpie.noKey') }}</span>
            <router-link class="btn btn-primary" to="/keys">{{ t('tutorial.key.create') }}</router-link>
          </div>
          <div v-else class="flex flex-wrap items-center gap-2">
            <label for="tutorial-magpie-key" class="text-[13px] text-ink-3">{{ t('tutorial.import.useKey') }}</label>
            <select id="tutorial-magpie-key" v-model="magpieKeyId" class="input w-auto max-w-full">
              <option v-for="key in keys" :key="key.id" :value="key.id">
                {{ key.name }}{{ key.group ? ` · ${key.group.name}` : '' }}
              </option>
            </select>
            <button type="button" class="btn btn-primary" @click="importToMagpie">{{ t('keys.importToMagpie') }}</button>
          </div>
          <p class="text-ink-2">{{ t('tutorial.magpie.importText') }}</p>
          <TutorialImage file="magpie.gif" :max-width="900" :alt="t('tutorial.magpie.imageAlt')" />
        </section>

        <section class="flex flex-col gap-3">
          <h2 class="text-[26px] font-light text-ink md:text-[30px]">4　{{ t('tutorial.magpie.useTitle') }}</h2>
          <p class="text-ink-2">{{ t('tutorial.magpie.useText') }}</p>
          <div v-if="magpieCommand" class="flex flex-wrap items-center gap-3 bg-surface-tile px-4 py-2">
            <span class="min-w-0 flex-1 basis-60 break-all font-mono text-sm text-ink">{{ magpieCommand }}</span>
            <button type="button" class="btn btn-secondary btn-sm" @click="copyToClipboard(magpieCommand)">
              {{ t('tutorial.manual.copy') }}
            </button>
          </div>
        </section>
      </template>

      <template v-else>
      <section class="flex flex-col gap-3">
        <h2 class="text-[26px] font-light text-ink md:text-[30px]">1　{{ t('tutorial.install.title') }}</h2>
        <p class="text-ink-2">{{ t('tutorial.install.text') }}</p>
        <div>
          <a class="btn btn-secondary" :href="CC_SWITCH_DOWNLOAD_URL" target="_blank" rel="noopener noreferrer">
            {{ t('tutorial.install.download') }}
          </a>
        </div>
      </section>

      <section class="flex flex-col gap-3">
        <h2 class="text-[26px] font-light text-ink md:text-[30px]">2　{{ t('tutorial.key.title') }}</h2>
        <p class="text-ink-2">{{ t('tutorial.key.text', { tool: tool.name }) }}</p>
        <div>
          <router-link class="btn btn-secondary" to="/keys">{{ t('tutorial.key.create') }}</router-link>
        </div>
        <TutorialImage file="create-key.png" :max-width="480" :alt="t('tutorial.key.imageAlt')" />
      </section>

      <section class="flex flex-col gap-3">
        <h2 class="text-[26px] font-light text-ink md:text-[30px]">3　{{ t('tutorial.import.title') }}</h2>

        <p v-if="loading" class="text-ink-3">{{ t('common.loading') }}</p>
        <div v-else-if="loadFailed" class="flex flex-wrap items-center gap-3">
          <span class="text-bad">{{ t('tutorial.import.loadFailed') }}</span>
          <button type="button" class="btn btn-secondary" @click="load">{{ t('tutorial.import.retry') }}</button>
        </div>
        <div v-else-if="!selectedKey" class="flex flex-wrap items-center gap-3 bg-surface-tile px-5 py-4">
          <span class="text-ink-2">{{ t('tutorial.import.noKey', { tool: tool.name }) }}</span>
          <router-link class="btn btn-primary" to="/keys">{{ t('tutorial.key.create') }}</router-link>
        </div>
        <template v-else>
          <div class="flex flex-wrap items-center gap-2">
            <label for="tutorial-key" class="text-[13px] text-ink-3">{{ t('tutorial.import.useKey') }}</label>
            <select id="tutorial-key" v-model="keyId" class="input w-auto max-w-full">
              <option v-for="key in usableKeys" :key="key.id" :value="key.id">
                {{ key.name }}{{ key.group ? ` · ${key.group.name}` : '' }}
              </option>
            </select>
            <button v-if="canImport" type="button" class="btn btn-primary" @click="importToCcSwitch">
              {{ t('keys.importToCcSwitch') }}
            </button>
          </div>
          <div v-if="showTransport" class="flex flex-wrap items-center gap-2">
            <span class="text-[13px] text-ink-3">{{ t('tutorial.import.transport') }}</span>
            <button
              v-for="option in TRANSPORTS"
              :key="option.id"
              type="button"
              class="min-h-9 px-4 text-sm"
              :class="option.id === transport ? 'bg-money text-money-ink' : 'bg-surface-tile text-ink hover:bg-surface-tile-2'"
              :aria-pressed="option.id === transport"
              @click="transport = option.id"
            >
              {{ t(`tutorial.import.${option.label}`) }}
            </button>
          </div>
          <p v-if="canImport" class="text-ink-2">{{ t('tutorial.import.text') }}</p>
          <TutorialImage v-if="toolId === 'claude'" file="import.gif" :max-width="900" :alt="t('tutorial.import.imageAlt')" />

          <div v-if="canImport">
            <button type="button" class="btn btn-secondary" :aria-expanded="manualOpen" @click="manualOpen = !manualOpen">
              {{ t(manualOpen ? 'tutorial.manual.hide' : 'tutorial.manual.show') }}
            </button>
          </div>
          <div v-if="manualOpen || !canImport" class="flex flex-col gap-1">
            <p class="text-ink-2">{{ t('tutorial.manual.text', { tool: tool.name }) }}</p>
            <div v-for="field in manualFields" :key="field.label" class="flex flex-wrap items-center gap-3 bg-surface-tile px-4 py-2">
              <span class="w-20 flex-none text-[13px] text-ink-2">{{ field.label }}</span>
              <span class="min-w-0 flex-1 basis-60 break-all font-mono text-sm text-ink">{{ field.display }}</span>
              <button type="button" class="btn btn-secondary btn-sm" @click="copyToClipboard(field.value)">
                {{ t('tutorial.manual.copy') }}
              </button>
            </div>
          </div>
        </template>
      </section>

      <section class="flex flex-col gap-3">
        <h2 class="text-[26px] font-light text-ink md:text-[30px]">4　{{ t('tutorial.test.title') }}</h2>
        <p class="text-ink-2">{{ t('tutorial.test.text', { command: tool.command }) }}</p>
        <TutorialImage v-if="toolId === 'claude'" file="success.png" :max-width="900" :alt="t('tutorial.test.imageAlt')" />
      </section>
      </template>

      <section class="flex flex-col gap-1">
        <h2 class="mb-2 text-[26px] font-light text-ink md:text-[30px]">{{ t('tutorial.faq.title') }}</h2>
        <details v-for="item in faqItems" :key="item" class="bg-surface-tile px-[18px] py-3.5">
          <summary class="cursor-pointer text-ink">{{ t(`tutorial.faq.${item}.q`) }}</summary>
          <p class="pt-2 text-ink-2">{{ t(`tutorial.faq.${item}.a`) }}</p>
        </details>
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keysAPI } from '@/api'
import AppLayout from '@/components/layout/AppLayout.vue'
import TutorialImage from '@/components/tutorial/TutorialImage.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'
import type { ApiKey, GroupPlatform, PublicSettings } from '@/types'
import {
  CC_SWITCH_USAGE_SCRIPT,
  buildCcSwitchImportDeeplink,
  resolveCcSwitchImportConfig,
  type CcSwitchClientType
} from '@/utils/ccswitchImport'
import { buildMagpieImportLink } from '@/utils/magpieImport'

const CC_SWITCH_DOWNLOAD_URL = 'https://github.com/farion1231/cc-switch/releases/latest'

const MAGPIE_DOWNLOAD_URL = 'https://usemagpie.ai/download'

const APPS = [
  { id: 'ccswitch', name: 'CC Switch' },
  { id: 'magpie', name: 'Magpie' }
] as const

type ToolId = 'claude' | 'codex' | 'gemini'

// platforms：哪些分组的密钥能导入到这个工具，和密钥页的导入规则一致
const TOOLS: Array<{ id: ToolId; name: string; command: string; platforms: GroupPlatform[] }> = [
  { id: 'claude', name: 'Claude Code', command: 'claude', platforms: ['anthropic', 'antigravity', 'composite'] },
  { id: 'codex', name: 'Codex', command: 'codex', platforms: ['openai', 'composite'] },
  { id: 'gemini', name: 'Gemini CLI', command: 'gemini', platforms: ['gemini', 'antigravity', 'composite'] }
]

const TRANSPORTS = [
  { id: 'codex-websocket', label: 'websocket' },
  { id: 'codex-http', label: 'http' }
] as const

const { t } = useI18n()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const settings = ref<PublicSettings | null>(null)
const keys = ref<ApiKey[]>([])
const loading = ref(true)
const loadFailed = ref(false)
const lineIndex = ref(0)
const toolId = ref<ToolId>('claude')
const keyId = ref<number | null>(null)
const transport = ref<(typeof TRANSPORTS)[number]['id']>('codex-websocket')
const manualOpen = ref(false)
const app = ref<(typeof APPS)[number]['id']>('ccswitch')
const magpieKeyId = ref<number | null>(null)
const isMagpie = computed(() => app.value === 'magpie')

// 线路来自后台设置：第一条是 API 端点地址，其余是自定义端点（名称和说明由管理员填写）
const lines = computed(() => [
  {
    name: t('tutorial.mainLine'),
    hint: t('tutorial.mainLineHint'),
    url: settings.value?.api_base_url || window.location.origin
  },
  ...(settings.value?.custom_endpoints ?? []).map((item) => ({
    name: item.name,
    hint: item.description,
    url: item.endpoint
  }))
])
const baseUrl = computed(() => (lines.value[lineIndex.value] ?? lines.value[0]).url)

const tool = computed(() => TOOLS.find((item) => item.id === toolId.value) ?? TOOLS[0])
const platformOf = (key: ApiKey): GroupPlatform => key.group?.platform || 'anthropic'
const usableKeys = computed(() => keys.value.filter((key) => tool.value.platforms.includes(platformOf(key))))
const selectedKey = computed(() => usableKeys.value.find((key) => key.id === keyId.value) ?? null)

// 换工具后原来选的密钥可能不适用，改选第一把能用的
watch(usableKeys, (list) => {
  if (!list.some((key) => key.id === keyId.value)) keyId.value = list[0]?.id ?? null
})

const canImport = computed(() => !settings.value?.hide_ccs_import_button)
// 只有 OpenAI 分组能走 WebSocket；composite 分组的 Codex 固定用 HTTP
const showTransport = computed(
  () => toolId.value === 'codex' && selectedKey.value !== null && platformOf(selectedKey.value) === 'openai'
)
const clientType = computed<CcSwitchClientType>(() => {
  if (toolId.value !== 'codex') return toolId.value
  return showTransport.value ? transport.value : 'codex-http'
})

const providerName = computed(() => (settings.value?.site_name || 'sub2api').trim() || 'sub2api')

const manualFields = computed(() => {
  const key = selectedKey.value
  if (!key) return []
  const config = resolveCcSwitchImportConfig(platformOf(key), clientType.value, baseUrl.value)
  const fields = [
    { label: t('tutorial.manual.name'), value: providerName.value, display: providerName.value },
    { label: 'API Key', value: key.key, display: `${key.key.slice(0, 6)}••••••${key.key.slice(-4)}` },
    { label: t('tutorial.manual.endpoint'), value: config.endpoint, display: config.endpoint }
  ]
  if (config.model) {
    fields.push({ label: t('tutorial.manual.model'), value: config.model, display: config.model })
  }
  return fields
})

// Magpie 任何分组的密钥都能导入，所以不按工具筛选
const magpieKey = computed(() => keys.value.find((key) => key.id === magpieKeyId.value) ?? null)
const magpieLink = computed(() => {
  const key = magpieKey.value
  if (!key) return ''
  return buildMagpieImportLink({
    baseUrl: baseUrl.value,
    platform: key.group?.platform,
    providerName: providerName.value,
    apiKey: key.key
  })
})
// Magpie 里用 `id/模型名` 指定模型，id 以导入链接里的为准
const magpieCommand = computed(() => {
  if (!magpieLink.value || !magpieKey.value) return ''
  const id = new URLSearchParams(magpieLink.value.split('#')[1]).get('id')
  const platform = platformOf(magpieKey.value)
  const agent = platform === 'openai' ? 'codex' : platform === 'gemini' ? 'gemini' : 'claude'
  return `magpie ${agent} ${id}/${t('tutorial.magpie.modelPlaceholder')}`
})

function importToMagpie() {
  if (magpieLink.value) window.open(magpieLink.value, '_blank', 'noopener,noreferrer')
}

const faqItems = computed(() => [
  ...(lines.value.length > 1 ? ['slow'] : []),
  isMagpie.value ? 'magpieImport' : 'import',
  isMagpie.value ? 'magpieNotWorking' : 'notWorking',
  'unauthorized',
  'balance'
])

function importToCcSwitch() {
  const key = selectedKey.value
  if (!key) return
  const deeplink = buildCcSwitchImportDeeplink({
    baseUrl: baseUrl.value,
    platform: platformOf(key),
    clientType: clientType.value,
    providerName: providerName.value,
    apiKey: key.key,
    usageScript: CC_SWITCH_USAGE_SCRIPT
  })
  try {
    window.open(deeplink, '_self')
    // 和密钥页一样：页面仍有焦点说明系统没有接住 ccswitch:// 链接
    setTimeout(() => {
      if (document.hasFocus()) appStore.showError(t('keys.ccSwitchNotInstalled'))
    }, 100)
  } catch {
    appStore.showError(t('keys.ccSwitchNotInstalled'))
  }
}

async function load() {
  loading.value = true
  loadFailed.value = false
  try {
    const [publicSettings, page] = await Promise.all([
      appStore.fetchPublicSettings(),
      keysAPI.list(1, 100, { status: 'active' })
    ])
    settings.value = publicSettings
    keys.value = page.items
    magpieKeyId.value = page.items[0]?.id ?? null
    // 默认停在用户已经有密钥的工具上
    const first = TOOLS.find((item) => page.items.some((key) => item.platforms.includes(platformOf(key))))
    if (first) toolId.value = first.id
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
