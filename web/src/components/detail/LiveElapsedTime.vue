<template>
  <span v-if="elapsedText" class="live-stage-time">{{ elapsedText }}</span>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'

const props = defineProps<{
  since?: string
}>()

const nowTick = ref(Date.now())
let timer: ReturnType<typeof setInterval> | null = null

const elapsedText = computed(() => {
  if (!props.since) return ''
  const start = new Date(props.since).getTime()
  if (Number.isNaN(start)) return ''
  const diff = Math.max(1, Math.floor((nowTick.value - start) / 1000))
  if (diff < 60) return `${diff}s`
  return `${Math.floor(diff / 60)}m ${diff % 60}s`
})

onMounted(() => {
  timer = setInterval(() => {
    nowTick.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
})
</script>

<style scoped>
.live-stage-time {
  font-size: 12.5px;
  color: var(--agent-text-quiet, #94a3b8);
}
</style>
