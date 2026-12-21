<script setup lang="ts">
import type { Toast } from "@/utils/type.ts"
import { X } from "lucide-vue-next"

const { toast } = defineProps<{ toast: Toast }>()
const stripeColour = `bg-${toast.colour ?? "info"}`

defineEmits<{
  dismiss: [id: number]
}>()
</script>

<template>
  <div class="w-full sm:w-auto">
    <div
      class="border-border bg-surface relative min-h-10 w-full sm:w-80 overflow-hidden rounded-md border p-4 shadow-xl"
      :style="`--duration: ${toast.delay}ms`">
      <span class="flex justify-between">
        <span :id="toast.delay ? 'stripe' : ''" class="absolute bottom-0 left-0 h-full w-1" :class="`${stripeColour}`" />
        <h1 class="line-clamp-1 font-medium">{{ toast.title }}</h1>
        <button @click="$emit('dismiss', toast.id)" class="cursor-pointer">
          <X :size="16" />
        </button>
      </span>
      <p>{{ toast.desc }}</p>
      <button
        v-if="toast.action"
        @click="
          () => {
            toast.action?.run()
            $emit('dismiss', toast.id)
          }
        "
        class="text-primary mt-2 cursor-pointer text-sm font-semibold hover:underline">
        {{ toast.action.label }}
      </button>
    </div>
  </div>
</template>

<style scoped>
@keyframes stripe {
  from {
    height: 100%;
  }

  to {
    height: 0%;
  }
}

#stripe {
  animation-name: stripe;
  animation-timing-function: linear;
  animation-fill-mode: forwards;
  transform-origin: bottom;
  animation-duration: var(--duration);
}
</style>
