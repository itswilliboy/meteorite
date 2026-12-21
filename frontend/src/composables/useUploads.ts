import { computed, reactive, ref } from "vue"
import useClient from "@/composables/useClient"
import { HTTPException, type Client } from "@/utils/client"

export type UploadStatus = "queued" | "uploading" | "processing" | "done" | "failed"

export type UploadItem = {
  id: number
  name: string
  size: number
  sent: number
  status: UploadStatus
  error?: string
}

export type UploadResult = { name: string; url: string | null }

type Job = {
  item: UploadItem
  file: File
  folderId: string | null
  resolve: (result: UploadResult) => void
}

const CONCURRENCY = 3

const items = reactive<UploadItem[]>([])
const queue: Job[] = []
const speed = ref(0)
let nextId = 0
let workers = 0
let sampleTime = 0
let sampleBytes = 0
let client: Client | null = null

const isActive = (item: UploadItem) =>
  item.status === "queued" || item.status === "uploading" || item.status === "processing"

const active = computed(() => items.some(isActive))
const finished = computed(() => items.filter(item => !isActive(item)).length)
const failed = computed(() => items.filter(item => item.status === "failed").length)
const totalBytes = computed(() => items.reduce((sum, item) => sum + item.size, 0))
const sentBytes = computed(() => items.reduce((sum, item) => sum + (isActive(item) ? item.sent : item.size), 0))
const secondsLeft = computed(() =>
  active.value && speed.value > 0 ? (totalBytes.value - sentBytes.value) / speed.value : null
)

const errorMessage = (e: unknown) => {
  if (e instanceof HTTPException) return e.message.replace(/^HTTPException \d+: /, "")
  if (e instanceof Error) return e.message
  return "Upload failed"
}

const clearFinished = () => {
  for (let i = items.length - 1; i >= 0; i--) {
    if (!isActive(items[i])) items.splice(i, 1)
  }
}

const sampleSpeed = () => {
  const now = performance.now()
  const elapsed = (now - sampleTime) / 1000
  if (elapsed < 0.25) return

  const current = Math.max(0, sentBytes.value - sampleBytes) / elapsed
  speed.value = speed.value > 0 ? speed.value * 0.7 + current * 0.3 : current
  sampleTime = now
  sampleBytes = sentBytes.value
}

const work = async (client: Client) => {
  workers++

  while (queue.length > 0) {
    const job = queue.shift()!
    const { item } = job
    item.status = "uploading"

    try {
      const { url } = await client.uploadImage(job.file, job.folderId, (loaded, total) => {
        item.sent = Math.min(item.size, Math.round((loaded / total) * item.size))
        if (loaded >= total) item.status = "processing"
        sampleSpeed()
      })
      item.sent = item.size
      item.status = "done"
      job.resolve({ name: item.name, url })
    } catch (e) {
      item.status = "failed"
      item.error = errorMessage(e)
      job.resolve({ name: item.name, url: null })
    }
  }

  workers--
  if (workers === 0) speed.value = 0
}

const run = () => {
  if (!client) return

  if (workers === 0) {
    sampleTime = performance.now()
    sampleBytes = sentBytes.value
  }

  const toStart = Math.min(CONCURRENCY - workers, queue.length)
  for (let i = 0; i < toStart; i++) work(client)
}

const enqueue = (files: File[], folderId: string | null): Promise<UploadResult[]> => {
  if (!active.value) clearFinished()

  const results = files.map(
    file =>
      new Promise<UploadResult>(resolve => {
        const item = reactive<UploadItem>({ id: nextId++, name: file.name, size: file.size, sent: 0, status: "queued" })
        items.push(item)
        queue.push({ item, file, folderId, resolve })
      })
  )

  run()
  return Promise.all(results)
}

const dismiss = () => {
  if (!active.value) items.splice(0)
}

window.addEventListener("beforeunload", e => {
  if (active.value) e.preventDefault()
})

export default function useUploads() {
  client ??= useClient()

  return {
    items,
    active,
    finished,
    failed,
    totalBytes,
    sentBytes,
    speed,
    secondsLeft,
    enqueue,
    dismiss
  }
}
