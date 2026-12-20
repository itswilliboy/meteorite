import { ref } from "vue"

export function useModalClose(dismiss: () => void) {
  const open = ref(true)

  const close = () => {
    open.value = false
  }

  return { open, close, afterLeave: dismiss }
}
