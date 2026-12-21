<script setup lang="ts">
import type { Image } from "@/utils/type"
import { formatBytes, formatShortAge, stripExtension } from "@/utils/format"
import ItemMenu from "./ItemMenu.vue"
import ImageCardFull from "./ImageCardFull.vue"
import useClient from "@/composables/useClient"
import { computed, ref, useTemplateRef } from "vue"
import useToaster from "@/composables/useToaster"
import ImageOrVideo from "./ImageOrVideo.vue"
import { CheckIcon, MoreVerticalIcon, Trash2Icon } from "lucide-vue-next"
import ConfirmDialogue from "./ConfirmDialogue.vue"

const {
  image,
  selectable = false,
  selected = false,
  fit = "cover",
  thumbnailWidth = 320,
  details = "always"
} = defineProps<{
  image: Image
  selectable?: boolean
  selected?: boolean
  fit?: "cover" | "contain"
  thumbnailWidth?: number
  details?: "hover" | "always"
}>()

const name = computed(() => image.filename ?? image.id)
const uploadedAt = computed(() => new Date(image.date))

const client = useClient()
const { push } = useToaster()

const imageOpen = ref<boolean>(false)
const confirmOpen = ref<boolean>(false)

const emit = defineEmits<{
  pop: [id: string]
  select: [id: string]
  move: [id: string]
  rename: [id: string]
}>()

const deleteImage = () => {
  client.deleteImage(image.id)
  emit("pop", image.id)
  push({ title: `Deleted ${image.id}`, delay: 4000, colour: "info" })
}

const onTileClick = () => {
  if (!selectable) imageOpen.value = true
}

const menuRef = useTemplateRef<InstanceType<typeof ItemMenu>>("menuRef")

const onMenuButtonClick = (e: MouseEvent) => {
  menuRef.value?.openAtElement(e.currentTarget as HTMLElement)
}

const onContextMenu = (e: MouseEvent) => {
  if (selectable) return
  e.preventDefault()
  menuRef.value?.openAt(e.clientX, e.clientY)
}
</script>

<template>
  <div
    @contextmenu="onContextMenu"
    :class="[
      'bg-surface-2 group relative aspect-square w-full overflow-hidden rounded-xl shadow-sm transition',
      selected && 'ring-primary ring-3 ring-offset-2'
    ]">
    <ImageCardFull
      v-if="imageOpen"
      :image="image"
      @dismiss="imageOpen = false"
      @pop="$emit('pop', image.id)"
      @rename="$emit('rename', image.id)"
      @move="$emit('move', image.id)" />
    <ConfirmDialogue
      v-if="confirmOpen"
      @dismiss="confirmOpen = false"
      title="Delete image?"
      description="This action is irreversible."
      confirm-text="Delete"
      confirm-colour="danger"
      :confirm-icon="Trash2Icon"
      :confirm-action="() => deleteImage()" />
    <ItemMenu
      ref="menuRef"
      :image="image"
      @select="$emit('select', image.id)"
      @move="$emit('move', image.id)"
      @rename="$emit('rename', image.id)"
      @delete="confirmOpen = true" />
    <button
      v-if="!selectable"
      @click.stop="onMenuButtonClick"
      class="absolute top-2 right-2 z-10 grid size-7 place-items-center rounded-full bg-black/40 text-white opacity-0 backdrop-blur-sm transition-opacity duration-200 group-hover:opacity-100 pointer-coarse:opacity-100 hover:cursor-pointer hover:bg-black/60">
      <MoreVerticalIcon :size="16" />
    </button>
    <div
      v-if="selectable"
      :class="[
        'absolute top-2 left-2 z-10 grid size-6 place-items-center rounded-full border-2 shadow-sm transition',
        selected ? 'bg-primary border-primary text-white' : 'border-white/80 bg-black/30'
      ]">
      <CheckIcon v-if="selected" :size="15" :stroke-width="3" />
    </div>
    <div
      @click="onTileClick"
      :class="['size-full cursor-pointer transition-all duration-200 hover:brightness-90', selectable && 'select-none']">
      <ImageOrVideo
        :image="image"
        :thumbnail="true"
        :fit="fit"
        :thumbnail-width="thumbnailWidth"
        class="block! size-full *:size-full! *:rounded-none!" />
    </div>

    <div
      :class="[
        'pointer-events-none absolute inset-x-0 bottom-0 bg-linear-to-t from-black/75 via-black/35 to-transparent p-2.5 pt-8 transition-transform duration-200 ease-out',
        details === 'hover' &&
          'translate-y-[18px] group-focus-within:translate-y-0 group-hover:translate-y-0 pointer-coarse:translate-y-0'
      ]">
      <a
        :href="image.url"
        target="_blank"
        :title="`${name}\nUploaded ${uploadedAt.toLocaleString()}`"
        class="pointer-events-auto block truncate text-sm font-semibold text-white hover:underline">
        {{ stripExtension(name) }}
      </a>
      <div
        :class="[
          'mt-0.5 flex h-4 items-center justify-between gap-2 text-[11px] leading-4 font-medium text-white/70 transition-opacity duration-200',
          details === 'hover' &&
            'opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 pointer-coarse:opacity-100'
        ]">
        <span class="truncate">{{ formatShortAge(uploadedAt) }}</span>
        <span class="shrink-0">
          <span class="hidden sm:inline">
            {{ image.views }} views &middot; {{ image.mimetype.split("/")[1].toUpperCase() }} &middot;
          </span>
          {{ formatBytes(image.size) }}
        </span>
      </div>
    </div>
  </div>
</template>
