<script setup lang="ts">
import useUploads, { type UploadItem } from "@/composables/useUploads"
import { formatBytes } from "@/utils/format"
import { CheckIcon, ChevronDownIcon, ChevronUpIcon, LucideLoader2, XIcon, CircleAlertIcon } from "lucide-vue-next"
import { computed, nextTick, ref, watch } from "vue"

const { items, active, finished, failed, totalBytes, sentBytes, speed, secondsLeft, dismiss } = useUploads()

const MINIMISE_DELAY_MS = 2_000
const AUTO_CLOSE_MS = 5_000

const collapsed = ref(false)
const countdown = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined

const stopCountdown = () => {
  clearTimeout(timer)
  countdown.value = false
}

const close = () => {
  stopCountdown()
  dismiss()
}

watch(active, isActive => {
  stopCountdown()
  if (isActive) {
    collapsed.value = false
    return
  }
  if (items.length === 0) return

  timer = setTimeout(() => {
    collapsed.value = true
    if (failed.value > 0) return

    countdown.value = true
    timer = setTimeout(close, AUTO_CLOSE_MS)
  }, MINIMISE_DELAY_MS)
})

const title = computed(() => {
  if (active.value) return `Uploaded ${finished.value} of ${items.length}`
  if (failed.value > 0) return `${items.length - failed.value} uploaded, ${failed.value} failed`
  return `${items.length} ${items.length === 1 ? "upload" : "uploads"} complete`
})

const formatDuration = (seconds: number) => {
  const s = Math.max(1, Math.round(seconds))
  if (s < 60) return `${s}s`
  return `${Math.floor(s / 60)}m ${s % 60}s`
}

const summary = computed(() => {
  const parts = [`${formatBytes(sentBytes.value)} / ${formatBytes(totalBytes.value)}`]
  if (active.value && speed.value > 0) parts.push(`${formatBytes(speed.value)}/s`)
  if (secondsLeft.value !== null) parts.push(`~${formatDuration(secondsLeft.value)} left`)
  return parts.join(" · ")
})

const list = ref<HTMLUListElement | null>(null)
const clip = ref<HTMLDivElement | null>(null)

watch(collapsed, isCollapsed => {
  const el = clip.value
  if (!el || !list.value) return
  el.style.height = `${el.offsetHeight}px`
  void el.offsetHeight
  el.style.height = isCollapsed ? "0px" : `${list.value.offsetHeight}px`
})

const onClipTransitionEnd = (e: TransitionEvent) => {
  const el = clip.value
  if (el && e.target === el && !collapsed.value) el.style.height = ""
}
const listHovered = ref(false)

const current = computed(() => items.find(item => item.status === "uploading" || item.status === "processing")?.id)

const followCurrent = () => {
  if (listHovered.value || current.value === undefined || !list.value) return
  const row = list.value.querySelector<HTMLElement>(`[data-id="${current.value}"]`)
  if (row) list.value.scrollTo({ top: row.offsetTop, behavior: "smooth" })
}

watch(current, () => nextTick(followCurrent))

const onListLeave = () => {
  listHovered.value = false
  followCurrent()
}

const percent = (item: UploadItem) => (item.size > 0 ? Math.round((item.sent / item.size) * 100) : 100)
</script>

<template>
  <Transition name="upload-panel">
    <div
      v-if="items.length > 0"
      class="bg-surface border-border fixed inset-x-4 bottom-4 z-[900] overflow-hidden rounded-xl border shadow-2xl sm:inset-x-auto sm:right-4 sm:w-96"
      @mouseenter="stopCountdown"
      @touchstart.passive="stopCountdown">
      <div class="relative flex items-center gap-3 px-4 py-3">
        <LucideLoader2 v-if="active" class="text-primary size-5 shrink-0 animate-spin" />
        <CircleAlertIcon v-else-if="failed > 0" class="text-danger size-5 shrink-0" />
        <CheckIcon v-else class="text-success size-5 shrink-0" />

        <div class="min-w-0 flex-1">
          <p class="truncate text-sm font-semibold">{{ title }}</p>
          <p class="text-muted truncate text-xs tabular-nums">{{ summary }}</p>
        </div>

        <button
          :title="collapsed ? 'Expand' : 'Collapse'"
          class="text-muted hover:text-foreground rounded-md p-1 hover:cursor-pointer"
          @click="collapsed = !collapsed">
          <ChevronUpIcon v-if="collapsed" class="size-4" />
          <ChevronDownIcon v-else class="size-4" />
        </button>
        <button
          v-if="!active"
          title="Close"
          class="text-muted hover:text-foreground rounded-md p-1 hover:cursor-pointer"
          @click="close">
          <XIcon class="size-4" />
        </button>

        <div v-if="active && collapsed" class="bg-primary/15 absolute inset-x-0 bottom-0 h-1">
          <div class="bg-primary h-full transition-[width]" :style="{ width: `${(sentBytes / totalBytes) * 100}%` }" />
        </div>

        <div v-if="countdown" class="bg-success/15 absolute inset-x-0 bottom-0 h-1">
          <div class="countdown bg-success h-full" :style="{ animationDuration: `${AUTO_CLOSE_MS}ms` }" />
        </div>
      </div>

      <div
        ref="clip"
        class="flex flex-col justify-end overflow-hidden transition-[height] duration-1000 ease-in-out"
        :inert="collapsed"
        @transitionend="onClipTransitionEnd">
        <ul
          ref="list"
          class="border-border divide-border relative max-h-72 shrink-0 divide-y overflow-y-auto border-t"
          @mouseenter="listHovered = true"
          @mouseleave="onListLeave">
          <li v-for="item in items" :key="item.id" :data-id="item.id" class="px-4 py-2.5">
            <div class="flex items-center gap-2 text-sm">
              <CheckIcon v-if="item.status === 'done'" class="text-success size-4 shrink-0" />
              <CircleAlertIcon v-else-if="item.status === 'failed'" class="text-danger size-4 shrink-0" />
              <LucideLoader2
                v-else-if="item.status === 'uploading' || item.status === 'processing'"
                class="text-primary size-4 shrink-0 animate-spin" />
              <span v-else class="border-border size-4 shrink-0 rounded-full border-2" />

              <span class="min-w-0 flex-1 truncate" :title="item.name">{{ item.name }}</span>
              <span class="text-muted shrink-0 text-xs tabular-nums">
                <template v-if="item.status === 'uploading'">
                  {{ formatBytes(item.sent) }} / {{ formatBytes(item.size) }}
                </template>
                <template v-else>{{ formatBytes(item.size) }}</template>
              </span>
            </div>

            <div v-if="item.status === 'uploading'" class="mt-1.5 flex items-center gap-2">
              <div class="bg-primary/15 h-1.5 flex-1 overflow-hidden rounded-full">
                <div class="bg-primary h-full rounded-full transition-[width]" :style="{ width: `${percent(item)}%` }" />
              </div>
              <span class="text-muted w-9 text-right text-xs tabular-nums">{{ percent(item) }}%</span>
            </div>
            <p v-else-if="item.status === 'processing'" class="text-muted mt-1 pl-6 text-xs">Processing…</p>
            <p v-else-if="item.status === 'failed'" class="text-danger mt-1 truncate pl-6 text-xs" :title="item.error">
              {{ item.error }}
            </p>
          </li>
        </ul>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.countdown {
  animation: countdown ease-out forwards;
}

@keyframes countdown {
  from {
    width: 100%;
  }
  to {
    width: 0;
  }
}

.upload-panel-enter-active {
  transition:
    opacity 0.22s ease-out,
    transform 0.22s cubic-bezier(0.16, 1, 0.3, 1);
}

.upload-panel-leave-active {
  transition:
    opacity 0.5s ease-in,
    transform 0.5s ease-in;
}

.upload-panel-enter-from,
.upload-panel-leave-to {
  opacity: 0;
  transform: translateY(8px);
}
</style>
