<script setup lang="ts">
import { useModalClose } from "@/composables/useModalClose"
import { useKeydown } from "@/composables/useKeydown"
import { formatDistance } from "date-fns"
import { ExternalLinkIcon, LucideLoader2, XIcon } from "lucide-vue-next"
import { onMounted, ref } from "vue"

const REPO = "itswilliboy/meteorite"

const typeColours: Record<string, string> = {
  feat: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300",
  fix: "bg-red-500/15 text-red-700 dark:text-red-300",
  docs: "bg-sky-500/15 text-sky-700 dark:text-sky-300",
  style: "bg-pink-500/15 text-pink-700 dark:text-pink-300",
  refactor: "bg-violet-500/15 text-violet-700 dark:text-violet-300",
  test: "bg-amber-500/15 text-amber-700 dark:text-amber-300",
  chore: "bg-zinc-500/15 text-zinc-700 dark:text-zinc-300",
  patch: "bg-orange-500/15 text-orange-700 dark:text-orange-300"
}
const fallbackColour = "bg-surface-2 text-muted"

const badgeLabel = (c: Commit) => `${c.type}${c.scope ? ` · ${c.scope}` : ""}${c.breaking ? "!" : ""}`

function parseTitle(line: string): Pick<Commit, "title" | "type" | "scope" | "breaking"> {
  const match = line.match(/^([a-z]+)(?:\(([^)]+)\))?(!)?:\s*(.+)$/i)
  if (!match) return { title: line, type: null, scope: null, breaking: false }
  const [, type, scope, bang, rest] = match
  return { title: rest, type: type.toLowerCase(), scope: scope ?? null, breaking: !!bang }
}

const emit = defineEmits<{
  dismiss: []
}>()

const { open, close, afterLeave } = useModalClose(() => emit("dismiss"))

const commits = ref<Commit[] | null>(cachedCommits)
const error = ref(false)

onMounted(async () => {
  if (commits.value) return

  try {
    const resp = await fetch(`https://api.github.com/repos/${REPO}/commits?per_page=20`, {
      headers: { Accept: "application/vnd.github+json" }
    })
    if (!resp.ok) throw new Error(`GitHub responded ${resp.status}`)

    const data: { sha: string; html_url: string; commit: { message: string; author: { date: string } } }[] =
      await resp.json()

    cachedCommits = data.map(c => ({
      sha: c.sha,
      ...parseTitle(c.commit.message.split("\n")[0]),
      date: c.commit.author.date,
      url: c.html_url
    }))
    commits.value = cachedCommits
  } catch {
    error.value = true
  }
})

useKeydown(e => {
  if (e.key === "Escape") close()
})
</script>

<script lang="ts">
type Commit = {
  sha: string
  title: string
  type: string | null
  scope: string | null
  breaking: boolean
  date: string
  url: string
}

let cachedCommits: Commit[] | null = null
</script>

<template>
  <Teleport to="body">
    <div class="fixed inset-0 z-999 flex items-center justify-center p-4">
      <Transition name="backdrop" appear @after-leave="afterLeave">
        <div v-if="open" class="absolute inset-0 bg-black/70 backdrop-blur-sm" @click="close()" />
      </Transition>

      <Transition name="panel" appear>
        <div
          v-if="open"
          class="bg-surface border-border/60 relative z-50 flex max-h-[80dvh] w-140 max-w-full flex-col rounded-2xl border p-6 shadow-2xl">
          <div class="flex items-center justify-between gap-4">
            <h1 class="text-2xl font-semibold">Changelog</h1>
            <button
              type="button"
              title="Close"
              class="text-muted hover:text-foreground rounded-lg p-1 hover:cursor-pointer"
              @click="close()">
              <XIcon class="size-5" />
            </button>
          </div>

          <div v-if="error" class="text-muted mt-4 text-sm">
            Couldn't load commits.
            <a :href="`https://github.com/${REPO}/commits`" target="_blank" rel="noopener" class="text-primary">
              View them on GitHub
            </a>
          </div>

          <div v-else-if="!commits" class="text-muted mt-6 flex justify-center">
            <LucideLoader2 class="size-6 animate-spin" />
          </div>

          <ul v-else class="divide-border mt-4 -mr-2 divide-y overflow-y-auto pr-2">
            <li v-for="c in commits" :key="c.sha" class="flex items-start justify-between gap-4 py-3">
              <div class="min-w-0">
                <p class="text-sm font-medium break-words">
                  <span
                    v-if="c.type"
                    :class="[
                      'mr-1.5 inline-block rounded-md px-1.5 py-0.5 align-[1px] text-[11px] leading-none font-semibold',
                      typeColours[c.type] ?? fallbackColour
                    ]">
                    {{ badgeLabel(c) }}
                  </span>
                  {{ c.title }}
                </p>
                <p class="text-muted mt-0.5 text-xs">{{ formatDistance(new Date(c.date), new Date()) }} ago</p>
              </div>
              <a
                :href="c.url"
                target="_blank"
                rel="noopener"
                :title="c.sha"
                class="bg-surface-2 text-muted hover:text-foreground flex shrink-0 items-center gap-1 rounded-md px-2 py-1 font-mono text-xs">
                {{ c.sha.slice(0, 7) }}
                <ExternalLinkIcon class="size-3" />
              </a>
            </li>
          </ul>
        </div>
      </Transition>
    </div>
  </Teleport>
</template>
