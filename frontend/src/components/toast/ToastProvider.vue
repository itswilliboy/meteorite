<script setup lang="ts">
import Toast from "./Toast.vue"
import useToaster from "@/composables/useToaster"

const { toasts, pop } = useToaster()
</script>

<template>
  <TransitionGroup name="list" tag="div" class="pointer-events-none fixed inset-x-4 top-4 z-[999] flex flex-col items-center gap-2 *:pointer-events-auto sm:inset-x-auto sm:right-4 sm:items-end">
    <Toast v-for="toast in toasts" :toast="toast" :key="toast.id" @dismiss="id => pop(id)" />
  </TransitionGroup>
  <slot />
</template>

<style scoped>
.list-move,
.list-enter-active,
.list-leave-active {
  transition: all 0.3s ease;
}

.list-enter-from,
.list-leave-to {
  opacity: 0;
  transform: translateX(60px);
}

.list-leave-active {
  position: absolute;
}
</style>
