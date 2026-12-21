import { $fetch, type FetchOptions, type FetchRequest } from "ofetch"
import { type Router } from "vue-router"
import type {
  AuthenticationResponseJSON,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  RegistrationResponseJSON
} from "@simplewebauthn/browser"

import { setCurrentUser } from "@/composables/useAuth"
import type {
  AdminStats,
  AdminUser,
  AdminUserDetail,
  APIResponse,
  DashboardStats,
  DashboardTimeseries,
  Folder,
  FolderListing,
  Image,
  PaginatedResponse,
  Passkey,
  User
} from "./type"

export class HTTPException extends Error {
  status: number

  constructor(status: number, message: APIResponse<unknown> | { status: number; message: string }) {
    super(
      `HTTPException ${status}: ${("data" in message && message.data) || ("message" in message && message.message) || status}`
    )
    this.status = status
  }
}

export class Client {
  constructor(private router: Router) {}

  async request<T>(request: FetchRequest, options?: FetchOptions<"json">): Promise<T> {
    const resp = await $fetch<APIResponse<T>>(request, {
      ...options,
      ignoreResponseError: true
    })

    if (resp.status >= 200 && resp.status < 300) return resp.data

    if (resp.status === 401) {
      setCurrentUser(null)
      if (this.router.currentRoute.value.name !== "login") {
        this.router.push("/login")
      }
    }

    throw new HTTPException(resp.status, resp)
  }

  async requestPaginated<T>(request: FetchRequest, options?: FetchOptions<"json">): Promise<PaginatedResponse<T>> {
    const resp = await $fetch<PaginatedResponse<T>>(request, {
      ...options,
      ignoreResponseError: true
    })

    if (resp.status >= 200 && resp.status < 300) return resp

    if (resp.status === 401) {
      setCurrentUser(null)
      if (this.router.currentRoute.value.name !== "login") {
        this.router.push("/login")
      }
    }

    throw new HTTPException(resp.status, resp)
  }

  async login(username: string, password: string): Promise<User> {
    const resp = await this.request<User>("/api/login", {
      method: "POST",
      body: { username, password }
    })

    return {
      ...resp,
      created_at: new Date(resp.created_at)
    }
  }

  async logout() {
    return this.request("/api/logout", { method: "POST" })
  }

  async changePassword(oldPass: string, newPass: string) {
    const body = {
      old_password: oldPass,
      new_password: newPass
    }
    return this.request("/api/change-password", { method: "POST", body })
  }

  async ping() {
    return this.request("/api/ping")
  }

  async dashboardStats(): Promise<DashboardStats> {
    return this.request<DashboardStats>("/api/stats")
  }

  async dashboardTimeseries(): Promise<DashboardTimeseries> {
    return this.request<DashboardTimeseries>("/api/stats/timeseries")
  }

  async resetToken(): Promise<string> {
    return this.request<string>("/api/reset-token", { method: "POST" })
  }

  async getImages(page: number = 0, sort: string = "date_desc", folderId: string | null = null) {
    const query = new URLSearchParams({ page: String(page), sort })
    if (folderId) query.set("folder_id", folderId)
    return this.requestPaginated<Image[]>(`/api/get-images?${query.toString()}`)
  }

  async deleteImage(imageId: string): Promise<void> {
    return this.request<void>("/api/delete-image", { query: { id: imageId }, method: "POST" })
  }

  async bulkDeleteImages(ids: string[]): Promise<string[]> {
    return this.request<string[]>("/api/bulk-delete-images", { method: "POST", body: { ids } })
  }

  async bulkMoveImages(ids: string[], folderId: string | null): Promise<string[]> {
    return this.request<string[]>("/api/bulk-move-images", { method: "POST", body: { ids, folder_id: folderId } })
  }

  async bulkDownloadCheck(ids: string[]): Promise<{ files: number; size: number }> {
    return this.request<{ files: number; size: number }>("/api/bulk-download/check", { method: "POST", body: { ids } })
  }

  bulkDownload(ids: string[]) {
    const target = "bulk-download-frame"
    if (!document.querySelector(`iframe[name="${target}"]`)) {
      const frame = document.createElement("iframe")
      frame.name = target
      frame.hidden = true
      document.body.appendChild(frame)
    }

    const form = document.createElement("form")
    form.method = "POST"
    form.action = "/api/bulk-download"
    form.target = target
    form.hidden = true

    const input = document.createElement("input")
    input.type = "hidden"
    input.name = "ids"
    input.value = ids.join(",")
    form.appendChild(input)

    document.body.appendChild(form)
    form.submit()
    form.remove()
  }

  async renameImage(id: string, filename: string): Promise<{ id: string; filename: string }> {
    return this.request<{ id: string; filename: string }>(`/api/images/${id}/rename`, {
      method: "POST",
      body: { filename }
    })
  }

  async getFolders(parentId: string | null = null): Promise<FolderListing> {
    const query = parentId ? `?parent_id=${encodeURIComponent(parentId)}` : ""
    return this.request<FolderListing>(`/api/folders${query}`)
  }

  async createFolder(name: string, parentId: string | null = null): Promise<Folder> {
    return this.request<Folder>("/api/folders", { method: "POST", body: { name, parent_id: parentId } })
  }

  async renameFolder(id: string, name: string): Promise<Folder> {
    return this.request<Folder>(`/api/folders/${id}/rename`, { method: "POST", body: { name } })
  }

  async moveFolder(id: string, parentId: string | null): Promise<Folder> {
    return this.request<Folder>(`/api/folders/${id}/move`, { method: "POST", body: { parent_id: parentId } })
  }

  async deleteFolder(id: string): Promise<void> {
    return this.request<void>(`/api/folders/${id}/delete`, { method: "POST" })
  }

  async adminStats(): Promise<AdminStats> {
    return this.request<AdminStats>("/api/admin/stats")
  }

  async adminListUsers(page: number = 0) {
    const resp = await this.requestPaginated<AdminUser[]>(`/api/admin/users?page=${page}`)
    return { ...resp, data: resp.data.map(u => ({ ...u, created_at: new Date(u.created_at) })) }
  }

  async adminCreateUser(username: string, password: string, admin: boolean = false): Promise<AdminUser> {
    const resp = await this.request<AdminUser>("/api/admin/users", { method: "POST", body: { username, password, admin } })
    return { ...resp, created_at: new Date(resp.created_at) }
  }

  async adminGetUser(id: number): Promise<AdminUserDetail> {
    const resp = await this.request<AdminUserDetail>(`/api/admin/users/${id}`)
    return { ...resp, created_at: new Date(resp.created_at) }
  }

  async adminSetUserEnabled(id: number, enabled: boolean): Promise<User> {
    return this.request<User>(`/api/admin/users/${id}/enabled`, { method: "POST", body: { enabled } })
  }

  async adminSetUserAdmin(id: number, admin: boolean): Promise<User> {
    return this.request<User>(`/api/admin/users/${id}/admin`, { method: "POST", body: { admin } })
  }

  async webauthnRegisterBegin(): Promise<PublicKeyCredentialCreationOptionsJSON> {
    return this.request<PublicKeyCredentialCreationOptionsJSON>("/api/webauthn/register/begin", { method: "POST" })
  }

  async webauthnRegisterFinish(response: RegistrationResponseJSON, name: string): Promise<void> {
    return this.request<void>(`/api/webauthn/register/finish?name=${encodeURIComponent(name)}`, {
      method: "POST",
      body: response
    })
  }

  async webauthnLoginBegin(): Promise<PublicKeyCredentialRequestOptionsJSON> {
    return this.request<PublicKeyCredentialRequestOptionsJSON>("/api/webauthn/login/begin", { method: "POST" })
  }

  async webauthnLoginFinish(response: AuthenticationResponseJSON): Promise<User> {
    const resp = await this.request<User>("/api/webauthn/login/finish", { method: "POST", body: response })
    return { ...resp, created_at: new Date(resp.created_at) }
  }

  async webauthnListCredentials(): Promise<Passkey[]> {
    const list = await this.request<Passkey[]>("/api/webauthn/credentials")
    return list.map(p => ({ ...p, created_at: new Date(p.created_at) }))
  }

  async webauthnDeleteCredential(id: string): Promise<void> {
    return this.request<void>(`/api/webauthn/credentials/${id}/delete`, { method: "POST" })
  }

  uploadImage(
    file: Blob,
    folderId?: string | null,
    onProgress?: (loaded: number, total: number) => void
  ): Promise<{ url: string }> {
    if (file.size > CHUNKED_UPLOAD_THRESHOLD) return this.uploadChunked(file, folderId, onProgress)

    const formData = new FormData()
    formData.append("file", file)
    if (folderId) formData.append("folder_id", folderId)

    return sendWithProgress<{ url: string }>("POST", "/api/upload", formData, onProgress)
  }

  private async uploadChunked(
    file: Blob,
    folderId?: string | null,
    onProgress?: (loaded: number, total: number) => void
  ): Promise<{ url: string }> {
    const { id, chunk_size } = await this.request<{ id: string; chunk_size: number }>("/api/upload/start", {
      method: "POST",
      body: { filename: file instanceof File ? file.name : "", size: file.size, folder_id: folderId ?? "" }
    })

    try {
      for (let offset = 0; offset < file.size; offset += chunk_size) {
        const chunk = file.slice(offset, offset + chunk_size)
        await withRetries(() =>
          sendWithProgress("PUT", `/api/upload/${id}?offset=${offset}`, chunk, loaded =>
            onProgress?.(offset + loaded, file.size)
          )
        )
      }
      return await this.request<{ url: string }>(`/api/upload/${id}/complete`, { method: "POST" })
    } catch (e) {
      $fetch(`/api/upload/${id}`, { method: "DELETE" }).catch(() => {})
      throw e
    }
  }
}

const CHUNKED_UPLOAD_THRESHOLD = 50 * 1024 * 1024

function sendWithProgress<T>(
  method: string,
  url: string,
  body: XMLHttpRequestBodyInit,
  onProgress?: (loaded: number, total: number) => void
): Promise<T> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(method, url)
    xhr.responseType = "json"

    if (onProgress) {
      xhr.upload.onprogress = e => {
        if (e.lengthComputable) onProgress(e.loaded, e.total)
      }
    }

    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(xhr.response)
      } else {
        const body = xhr.response
        reject(new HTTPException(xhr.status, { status: xhr.status, data: body?.message ?? body?.data ?? xhr.statusText }))
      }
    }
    xhr.onerror = () => reject(new Error("Network error"))
    xhr.onabort = () => reject(new Error("Upload cancelled"))

    xhr.send(body)
  })
}

async function withRetries<T>(attempt: () => Promise<T>, retries = 3): Promise<T> {
  for (let i = 0; ; i++) {
    try {
      return await attempt()
    } catch (e) {
      const retryable = !(e instanceof HTTPException) || e.status >= 500
      if (!retryable || i >= retries) throw e
      await new Promise(resolve => setTimeout(resolve, 1000 * 2 ** i))
    }
  }
}
