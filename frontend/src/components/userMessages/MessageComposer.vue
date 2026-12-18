<template>
  <form class="space-y-3" @submit.prevent="submit">
    <div v-if="newTopic">
      <div class="flex items-baseline justify-between gap-2">
        <label for="message-subject" class="input-label">{{ t('userMessages.subject') }}</label>
        <span class="text-xs tabular-nums text-ink-3">{{ titleLength }} / {{ TITLE_LIMIT }}</span>
      </div>
      <input
        id="message-subject"
        ref="subjectInput"
        v-model="title"
        class="input"
        :class="{ 'input-error': invalidTitle }"
        :aria-invalid="invalidTitle"
        :aria-describedby="invalidTitle ? 'message-subject-error' : undefined"
        :placeholder="t('userMessages.subjectHint')"
        :disabled="sending"
        autocomplete="off"
      />
      <p v-if="invalidTitle" id="message-subject-error" class="input-error-text flex items-center gap-1" role="alert">
        <Icon name="xCircle" size="sm" /> {{ t('userMessages.invalidTitle') }}
      </p>
    </div>

    <div>
      <div class="flex items-baseline justify-between gap-2">
        <label for="message-body" class="input-label">
          {{ newTopic ? t('userMessages.body') : t('userMessages.reply') }}
        </label>
        <span class="text-xs tabular-nums text-ink-3">{{ bodyLength }} / {{ BODY_LIMIT }}</span>
      </div>
      <textarea
        id="message-body"
        ref="bodyInput"
        v-model="body"
        class="input block max-h-[40dvh] resize-y"
        :class="{ 'input-error': invalidBody }"
        :rows="newTopic ? 6 : 2"
        :aria-invalid="invalidBody"
        :aria-describedby="invalidBody ? 'message-body-error' : undefined"
        :placeholder="newTopic ? t('userMessages.bodyHint') : t('userMessages.replyHint')"
        :disabled="sending"
      ></textarea>
      <p v-if="invalidBody" id="message-body-error" class="input-error-text flex items-center gap-1" role="alert">
        <Icon name="xCircle" size="sm" /> {{ t('userMessages.invalidBody') }}
      </p>
    </div>
    <p v-if="failed" role="alert" class="flex items-center gap-1 text-sm text-bad">
      <Icon name="exclamationCircle" class="shrink-0" size="sm" /> {{ t('userMessages.sendFailed') }}
    </p>
    <div class="flex justify-end gap-2">
      <button v-if="newTopic" type="button" class="btn btn-secondary" :disabled="sending" @click="emit('cancel')">
        {{ t('userMessages.cancel') }}
      </button>
      <button type="submit" class="btn btn-primary" :disabled="sending">
        <template v-if="sending">{{ t('userMessages.sending') }}</template>
        <template v-else-if="failed">{{ t('userMessages.retry') }}</template>
        <template v-else>{{ newTopic ? t('userMessages.send') : t('userMessages.sendReply') }}</template>
      </button>
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { BODY_LIMIT, TITLE_LIMIT } from '@/api/userMessages'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ newTopic?: boolean; sending: boolean; failed: boolean }>()
const emit = defineEmits<{ send: []; cancel: [] }>()
const title = defineModel<string>('title', { default: '' })
const body = defineModel<string>('body', { default: '' })
const { t } = useI18n()
const subjectInput = ref<HTMLInputElement>()
const bodyInput = ref<HTMLTextAreaElement>()
const submitted = ref(false)

// Count code points just as the server does, including supplementary characters.
const titleLength = computed(() => Array.from(title.value).length)
const bodyLength = computed(() => Array.from(body.value).length)
const invalidTitle = computed(() =>
  !!props.newTopic && (titleLength.value > TITLE_LIMIT || invalidText(title.value))
)
const invalidBody = computed(() =>
  bodyLength.value > BODY_LIMIT || invalidText(body.value)
)

function invalidText(text: string) {
  return text.includes('\0') || (submitted.value && !/[^\p{White_Space}\p{Cc}\p{Cf}]/u.test(text))
}

function submit() {
  if (props.sending) return
  submitted.value = true
  if (invalidTitle.value) return subjectInput.value?.focus()
  if (invalidBody.value) return bodyInput.value?.focus()
  submitted.value = false
  emit('send')
}

onMounted(() => subjectInput.value?.focus())
</script>
