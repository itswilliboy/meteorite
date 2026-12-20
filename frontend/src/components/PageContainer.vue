<script setup lang="ts">
import clsx from "clsx"
import { LayoutDashboard, Images, Link, Server, Settings, LogOut, Menu, X, History } from "lucide-vue-next"
import type { FunctionalComponent } from "vue"
import { computed, ref } from "vue"

import { useRouter } from "vue-router"
import useClient from "@/composables/useClient"
import useAuth from "@/composables/useAuth"
import ChangelogDialog from "./ChangelogDialog.vue"

const client = useClient()
const router = useRouter()

const { user: currentUser, setUser } = useAuth()

const logOut = async () => {
  await client.logout()
  setUser(null)
  router.push("/login")
}

type ButtonT = { name: string; to: string; icon: FunctionalComponent }
type LowerButtonT = { name: string; icon: FunctionalComponent; adminOnly: boolean } & (
  | { to: string; onClick?: never }
  | { to?: never; onClick: () => void }
)

const upperButtons = [
  {
    name: "Home",
    to: "/dash/home",
    icon: LayoutDashboard
  },
  {
    name: "Images",
    to: "/dash/images",
    icon: Images
  },
  {
    name: "Links",
    to: "/dash/links",
    icon: Link
  }
] satisfies ButtonT[]

const allLowerButtons: LowerButtonT[] = [
  {
    name: "Admin Dashboard",
    to: "/dash/admin",
    icon: Server,
    adminOnly: true
  },
  {
    name: "Changelog",
    icon: History,
    adminOnly: false,
    onClick: () => openChangelog()
  },
  {
    name: "Settings",
    to: "/dash/settings",
    icon: Settings,
    adminOnly: false
  }
]

const lowerButtons = computed(() => allLowerButtons.filter(b => !b.adminOnly || currentUser.value?.admin))

const mobileNavOpen = ref(false)
const changelogOpen = ref(false)

const openChangelog = () => {
  changelogOpen.value = true
  mobileNavOpen.value = false
}

defineProps<{ title: string; className?: string }>()
</script>

<template>
  <div class="flex">
    <ChangelogDialog v-if="changelogOpen" @dismiss="changelogOpen = false" />

    <div
      v-if="mobileNavOpen"
      @click="mobileNavOpen = false"
      class="fixed inset-0 z-40 bg-black/50 sm:hidden" />

    <aside>
      <nav
        :class="[
          'border-border bg-surface fixed top-0 left-0 z-50 flex h-dvh w-60 flex-col justify-between border-r px-2 py-6 transition-transform duration-200 sm:sticky sm:w-16 sm:translate-x-0 sm:items-center sm:px-0 sm:py-10',
          mobileNavOpen ? 'translate-x-0' : '-translate-x-full'
        ]">
        <div class="item">
          <router-link
            :to="item.to"
            v-for="item in upperButtons"
            :key="item.to"
            :title="item.name"
            @click="mobileNavOpen = false">
            <component :is="item.icon" :size="24" class="shrink-0" />
            <span class="sm:hidden">{{ item.name }}</span>
          </router-link>
        </div>

        <div class="item">
          <template v-for="item in lowerButtons" :key="item.name">
            <router-link v-if="item.to" :to="item.to" :title="item.name" @click="mobileNavOpen = false">
              <component :is="item.icon" :size="24" class="shrink-0" />
              <span class="sm:hidden">{{ item.name }}</span>
            </router-link>
            <div v-else @click="item.onClick" :title="item.name">
              <component :is="item.icon" :size="24" class="shrink-0" />
              <span class="sm:hidden">{{ item.name }}</span>
            </div>
          </template>

          <div @click="logOut" title="Log out">
            <LogOut :size="24" class="shrink-0 rotate-180 rounded-lg" />
            <span class="sm:hidden">Log out</span>
          </div>
        </div>
      </nav>
    </aside>

    <div class="w-full min-w-0 px-4 pt-6 sm:px-6 sm:pt-10">
      <div class="mb-4 flex items-center gap-3 sm:mb-5">
        <button
          @click="mobileNavOpen = !mobileNavOpen"
          class="border-border bg-surface text-muted hover:bg-surface-2 hover:text-foreground flex items-center justify-center rounded-lg border p-2 hover:cursor-pointer sm:hidden">
          <X v-if="mobileNavOpen" :size="20" />
          <Menu v-else :size="20" />
        </button>
        <h1 class="text-xl font-extrabold sm:text-2xl">{{ title }}</h1>
      </div>

      <main :class="clsx(className)">
        <slot />
      </main>
    </div>
  </div>
</template>

<style scoped>
@reference "../assets/main.css";

.router-link-active {
  @apply rounded-xl! bg-black/10! dark:bg-white/10!;
}

.item {
  @apply flex flex-col;

  a,
  div {
    @apply m-1 flex items-center justify-start gap-3 rounded-xl px-3 py-2.5 text-sm font-medium sm:justify-center sm:p-2;

    &:hover {
      @apply cursor-pointer bg-black/3 dark:bg-white/6;
    }
  }
}
</style>
