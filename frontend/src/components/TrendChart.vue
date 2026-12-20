<script setup lang="ts">
import { computed, ref } from "vue"
import { format, parseISO } from "date-fns"

const {
  labels,
  values,
  downValues = [],
  valueLabel = "",
  downLabel = "",
  variant = "area",
  formatValue = (v: number) => v.toLocaleString("en-GB")
} = defineProps<{
  labels: string[]
  values: number[]
  downValues?: number[]
  valueLabel?: string
  downLabel?: string
  variant?: "area" | "bar"
  formatValue?: (v: number) => string
}>()

const width = 600
const height = 160
const padding = 4

const max = computed(() => Math.max(...values, 1))

const points = computed(() =>
  values.map((v, i) => {
    const inner = width - padding * 2
    const x =
      variant === "bar"
        ? padding + ((i + 0.5) * inner) / values.length
        : values.length > 1
          ? (i / (values.length - 1)) * inner + padding
          : width / 2
    const y = height - padding - (v / max.value) * (height - padding * 2)
    return { x, y, v, label: labels[i] }
  })
)

// control points sit halfway between neighbours at each point's own height, so the curve is smooth and never overshoots
const linePath = computed(() =>
  points.value
    .map((p, i, all) => {
      if (i === 0) return `M ${p.x} ${p.y}`
      const prev = all[i - 1]
      const mid = (prev.x + p.x) / 2
      return `C ${mid} ${prev.y}, ${mid} ${p.y}, ${p.x} ${p.y}`
    })
    .join(" ")
)

const areaPath = computed(() => {
  if (points.value.length === 0) return ""
  const first = points.value[0]
  const last = points.value[points.value.length - 1]
  return `${linePath.value} L ${last.x} ${height - padding} L ${first.x} ${height - padding} Z`
})

const barWidth = computed(() => (width - padding * 2) / values.length)

const hitAreas = computed(() =>
  points.value.map((p, i, all) => {
    const left = i === 0 ? 0 : (all[i - 1].x + p.x) / 2
    const right = i === all.length - 1 ? width : (p.x + all[i + 1].x) / 2
    return { x: left, width: right - left }
  })
)

const maxDown = computed(() => Math.max(...downValues, 0))
const barUnit = computed(() => (height - padding * 2) / (max.value + maxDown.value))
const zeroY = computed(() => padding + max.value * barUnit.value)
const downAt = (i: number) => downValues[i] ?? 0

const hovered = ref<number | null>(null)
const active = computed(() => (hovered.value === null ? null : points.value[hovered.value]))

const formatLabel = (iso: string) => format(parseISO(iso), "MMM d")
</script>

<template>
  <div class="relative w-full">
    <svg :viewBox="`0 0 ${width} ${height}`" preserveAspectRatio="none" class="h-40 w-full overflow-visible">
      <defs>
        <linearGradient id="trend-fill" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" class="[stop-color:var(--color-primary)]" stop-opacity="0.35" />
          <stop offset="100%" class="[stop-color:var(--color-primary)]" stop-opacity="0" />
        </linearGradient>
      </defs>

      <template v-if="variant === 'area'">
        <path :d="areaPath" fill="url(#trend-fill)" />
        <path
          :d="linePath"
          fill="none"
          class="stroke-primary"
          stroke-width="2"
          stroke-linejoin="round"
          stroke-linecap="round" />
      </template>

      <template v-else>
        <line
          v-if="maxDown > 0"
          :x1="padding"
          :y1="zeroY"
          :x2="width - padding"
          :y2="zeroY"
          class="stroke-border"
          stroke-width="1" />
        <template v-for="(p, i) in points" :key="i">
          <rect
            :x="p.x - barWidth / 2 + 1"
            :y="p.v === 0 ? zeroY - 1 : zeroY - p.v * barUnit"
            :width="Math.max(barWidth - 2, 1)"
            :height="p.v === 0 ? 1 : p.v * barUnit"
            rx="1.5"
            :class="hovered === i ? 'fill-primary' : 'fill-primary/40'" />
          <rect
            v-if="downAt(i) > 0"
            :x="p.x - barWidth / 2 + 1"
            :y="zeroY"
            :width="Math.max(barWidth - 2, 1)"
            :height="downAt(i) * barUnit"
            rx="1.5"
            :class="hovered === i ? 'fill-danger' : 'fill-danger/40'" />
        </template>
      </template>

      <!-- Hover targets -->
      <rect
        v-for="(area, i) in hitAreas"
        :key="`hit-${i}`"
        :x="area.x"
        y="0"
        :width="area.width"
        :height="height"
        fill="transparent"
        @mouseenter="hovered = i"
        @mouseleave="hovered = null" />

      <line
        v-if="active"
        :x1="active.x"
        y1="0"
        :x2="active.x"
        :y2="height - padding"
        class="stroke-border"
        stroke-width="1"
        stroke-dasharray="3 3" />
      <circle
        v-if="active && variant === 'area'"
        :cx="active.x"
        :cy="active.y"
        r="3.5"
        class="fill-primary stroke-surface"
        stroke-width="2" />
    </svg>

    <div
      v-if="active"
      class="bg-surface border-border pointer-events-none absolute top-0 -translate-x-1/2 rounded-lg border px-2.5 py-1.5 text-xs shadow-lg"
      :style="{ left: `${(active.x / width) * 100}%` }">
      <p class="text-muted font-medium">{{ formatLabel(active.label) }}</p>
      <p class="font-semibold whitespace-nowrap">{{ formatValue(active.v) }} {{ valueLabel }}</p>
      <p v-if="downAt(hovered!) > 0" class="text-danger font-semibold whitespace-nowrap">
        {{ formatValue(downAt(hovered!)) }} {{ downLabel }}
      </p>
    </div>
  </div>
</template>
