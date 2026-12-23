<template>
  <!-- 图片放在 frontend/public/tutorial-assets/ 下（不能叫 tutorial，会和页面地址撞名）；还没放时整块不显示 -->
  <img v-if="!failed" :src="`/tutorial-assets/${file}`" :alt="alt" loading="lazy" class="h-auto w-full self-start border border-rule" :style="{ maxWidth: `${maxWidth}px` }" @error="failed = true" />
</template>

<script setup lang="ts">
import { ref } from 'vue'

defineProps<{ file: string; alt: string; maxWidth: number }>()

const failed = ref(false)
</script>
