export type APIResponse<T> = {
  status: number
  data: T
}

export type PaginatedResponse<T> = {
  status: number
  data: T
  page: number
  pageSize: number
  hasNext: boolean
  hasPrev: boolean
}

export type DashboardStats = {
  total_images: number
  storage_usage: number
  monthly_uploads: number
  user_bandwidth: number
}

export type DailyStat = {
  date: string
  uploads: number
  deletes: number
  bytes: number
}

export type DashboardTimeseries = {
  days: DailyStat[]
  baseline_bytes: number
}

export type User = {
  id: number
  name: string
  created_at: Date
  enabled: boolean
  admin: boolean
}

export type AdminStats = {
  total_users: number
  active_users: number
  total_media: number
  total_storage: number
}

export type AdminUser = User & {
  total_images: number
  storage_usage: number
}

export type AdminUserDetail = AdminUser & {
  bandwidth: number
  media_types: {
    images: number
    videos: number
    audio: number
    other: number
  }
}

export type Folder = {
  id: string
  name: string
  parent_id: string | null
  created_at: string
}

export type BreadcrumbEntry = {
  id: string
  name: string
}

export type FolderListing = {
  folders: Folder[]
  breadcrumb: BreadcrumbEntry[]
}

export type Image = {
  id: string
  date: string
  mimetype: string
  views: number
  url: string
  filename: string | null
  size: number
  width: number | null
  height: number | null
  duration_ms: number | null
  bitrate: number | null
  codec: string | null
  framerate: number | null
  sample_rate: number | null
  channels: number | null
  has_cover: boolean
  taken_at: string | null
  camera: string | null
  lens: string | null
  focal_length: number | null
  aperture: number | null
  exposure_time: number | null
  iso: number | null
}

export type Passkey = {
  id: string
  name: string
  created_at: Date
}

export type Colour = "info" | "success" | "warning" | "danger"

export type Toast = {
  id: number
  title: string
  desc?: string
  colour: Colour
  delay: number
  popped: boolean
  action?: { label: string; run: () => void }
}
